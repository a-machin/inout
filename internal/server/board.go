package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

var (
	// errNotItsCard is why a session's delete, restore or move is refused.
	errNotItsCard = errors.New("only the user, the harness, a main agent or the session that added the card can delete it, bring it back or move it to another project")
	// errNameTheProject is why the harness's op is refused without one.
	// board_update has made its own call of what can be done before it gets here.
	errAlone          = errors.New("nothing was changed: do is leave (not with take), clear-notes (not with notes), delete or restore, and delete, restore and moveTo each need a call of their own, though moveTo can have a column")
	errNameTheProject = errors.New("the main harness has no board of its own, so name the project (projects_list gives them), or give a card as project-id/b1")
)

// boardState is a project's card counts as a tabs message says them, with
// the file's time, size and mode when they were read, so the file is read
// again only when one of them changes. A chmod can change whether it can be
// read, and changes only the mode.
type boardState struct {
	todo, doing int
	done        int
	next        string              // the first card to do
	finished    []protocol.Finished // the cards done last, newest first
	none        bool                // no cards at all, done ones included
	mod         time.Time
	size        int64
	mode        os.FileMode
}

// boardFor is project's board, opened the first time it is asked for, so
// one lock covers every card written to it.
func (s *Server) boardFor(project string) (*board.Board, error) {
	if project == "" {
		return nil, errors.New("no project given")
	}
	s.boardMu.Lock()
	defer s.boardMu.Unlock()
	if b := s.boards[project]; b != nil {
		return b, nil
	}
	b, err := board.Open(paths.ProjectDir(project))
	if err != nil {
		return nil, err
	}
	s.boards[project] = b
	return b, nil
}

// boardFile is the file project's board is kept in.
func boardFile(project string) string {
	return filepath.Join(paths.ProjectDir(project), "board.json")
}

// boardFacts is how many cards project's board has to do and doing, as last
// read by refreshBoardFacts. It does no I/O, so a tabs message can ask for it.
func (s *Server) boardFacts(project string) (todo, doing int) {
	s.factsMu.Lock()
	defer s.factsMu.Unlock()
	st := s.boardState[project]
	return st.todo, st.doing
}

// refreshBoardFacts reads project's board again when its file's time, size
// or mode has changed (a card from another process, say), or when force is
// set, and reports whether its counts are now different. A file that can't be
// read counts as no cards.
func (s *Server) refreshBoardFacts(project string, force bool) bool {
	b, err := s.boardFor(project)
	if err != nil {
		return false
	}
	var next boardState
	if fi, err := os.Stat(boardFile(project)); err == nil {
		next.mod, next.size, next.mode = fi.ModTime(), fi.Size(), fi.Mode()
	}
	s.factsMu.Lock()
	old, known := s.boardState[project]
	s.factsMu.Unlock()
	// No cards in a file that has something in it may be one that couldn't be
	// read, and what stopped that can pass with the file just as it was.
	if old.none && next.size > 0 {
		force = true
	}
	if !force && known && old.mod.Equal(next.mod) && old.size == next.size && old.mode == next.mode {
		return false
	}
	cards, _ := b.List("", "") // none when it can't be read
	for _, c := range cards {
		switch c.Column {
		case board.Todo:
			if next.todo++; next.next == "" {
				next.next = c.Title
			}
		case board.Doing:
			next.doing++
		case board.Done:
			if next.done++; len(next.finished) < maxFinished {
				next.finished = append(next.finished, protocol.Finished{Text: c.Title, At: c.Moved})
			}
		}
	}
	next.none = len(cards) == 0
	s.factsMu.Lock()
	s.boardState[project] = next
	s.factsMu.Unlock()
	return old.todo != next.todo || old.doing != next.doing || old.done != next.done || old.next != next.next ||
		!slices.Equal(old.finished, next.finished)
}

// boardChanged re-reads project's counts after a change to its board and
// sends the windows the tab list when they differ.
func (s *Server) boardChanged(project string) {
	if s.refreshBoardFacts(project, true) {
		s.resendTabs()
	}
}

// boardActor is who a board op from tab caller, speaking for r (see
// projectCaller), is: the key a card it adds comes from, and its row. The
// board tab's program is A's, so it acts as A, with no tab. Nothing else
// acts as A: a float over the board tab isn't the board, and a tab with A's
// key is refused. On the board of a project that isn't its own a session's key
// says which project it is from, as the key alone is someone else there.
func boardActor(caller string, r store.TabRecord, project string) (board.From, error) {
	if r.Kind == "board" {
		if r.ID != caller {
			return board.From{}, errors.New("only the board itself acts from the board tab")
		}
		return board.From{Key: aKey}, nil
	}
	if r.Kind == "notes" {
		return board.From{}, errors.New("the notes don't act on the board")
	}
	if strings.EqualFold(r.Key, aKey) {
		return board.From{}, errors.New("only the user acts as A")
	}
	from := board.From{Tab: r.ID, Key: r.Key, Title: r.Title}
	if r.ProjectID == "" && r.Title == "" {
		from.Title = "Main harness"
	}
	if project != r.ProjectID && from.Key != "" {
		from.Key = board.Ref(r.ProjectID, from.Key)
	}
	return from, nil
}

// boardArgs is what the board ops are sent. A nil field wasn't sent. ID and
// Project say whose card it is (see boardTarget), and Repo asks board-list
// for every project of the repo, with Archived the archived ones too, or with
// Deleted the cards that can be brought back.
type boardArgs struct {
	Project  string  `json:"project"`
	Repo     bool    `json:"repo"`
	Archived bool    `json:"archived"`
	Deleted  bool    `json:"deleted"`
	ID       string  `json:"id"`
	Title    *string `json:"title"`
	Notes    *string `json:"notes"`
	Column   *string `json:"column"`
	Take     *bool   `json:"take"`
	Search   string  `json:"search"`
	Do       string  `json:"do"`
	MoveTo   string  `json:"moveTo"`
	// Was is what the card said when the change to it was begun.
	Was *board.Text `json:"was"`
}

// boardCaller is projectCaller, and the harness as well: it has no project,
// and names one (see boardTarget). A float over the harness isn't the harness.
func (s *Server) boardCaller(op, caller string) (store.TabRecord, error) {
	r, err := s.projectCaller(op, caller)
	if err == errNotInProject {
		if top, topErr := s.callerRecord(op, caller); topErr == nil && mainAgent(top, s.mainOf) {
			return top, nil
		}
	}
	return r, err
}

// anyCard reports whether an op from tab caller, speaking for r, may be on any
// card: the board tab's, the harness's or a main agent's own, and not that of
// a float over one of them.
func (s *Server) anyCard(caller string, r store.TabRecord) bool {
	return isBoardTab(caller, r) || caller == r.ID && mainAgent(r, s.mainOf)
}

// itsCard says why an op from tab caller, speaking for r, may not delete a
// card, bring it back or move it away: unless anyCard, it has to have added it.
func (s *Server) itsCard(caller string, r store.TabRecord) func(board.Card) error {
	return func(c board.Card) error {
		switch {
		case s.anyCard(caller, r):
			return nil
		case c.By.Tab == "" || c.By.Tab != r.ID && s.tabs.record.Now(c.By.Tab) != r.ID:
			return errNotItsCard
		}
		return nil
	}
}

func (s *Server) registerBoardCalls() {
	s.registerLaneCalls()
	// start decodes a board op's arguments and finds the board it is about
	// and who is calling. In the arguments it gives, Project is that board's
	// project and ID the card's id on it.
	start := func(op, caller string, raw json.RawMessage) (a boardArgs, b *board.Board, r store.TabRecord, err error) {
		if len(raw) > 0 {
			if err = json.Unmarshal(raw, &a); err != nil {
				return
			}
		}
		if r, err = s.boardCaller(op, caller); err != nil {
			return
		}
		old := isBoardTab(caller, r) || op == "board-list"
		if a.Project, a.ID, err = s.boardTarget(r, a.Project, a.ID, old); err != nil {
			return
		}
		b, err = s.boardFor(a.Project)
		return
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	s.calls["board-add"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-add", caller, raw)
		if err != nil {
			return nil, err
		}
		from, err := boardActor(caller, r, a.Project)
		if err != nil {
			return nil, err
		}
		c := board.Card{Title: str(a.Title), Notes: str(a.Notes), Column: str(a.Column), By: from}
		if c.Column == board.Doing {
			c.On = from.Key
		}
		card, err := b.Add(c, s.clock())
		if err != nil {
			return nil, err
		}
		s.boardChanged(a.Project)
		return card, nil
	}
	s.calls["board-list"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, _, err := start("board-list", caller, raw)
		if err != nil {
			return nil, err
		}
		if col := str(a.Column); col != "" && !slices.Contains(board.Columns, col) {
			return nil, board.UnknownColumn(col)
		}
		if a.Deleted {
			if a.Repo || a.Archived {
				return nil, errors.New("deleted cards are listed one project at a time, so name it in project")
			}
			gone, err := b.Deleted(s.clock())
			if err != nil {
				return nil, err
			}
			return slices.DeleteFunc(append([]board.Gone{}, gone...), func(g board.Gone) bool {
				return !board.Matches(g.Card, a.Search) || str(a.Column) != "" && g.Column != str(a.Column)
			}), nil
		}
		if a.Repo || a.Archived {
			return s.boardLanes(a.Project, a.Search, str(a.Column), a.Archived).Lanes, nil
		}
		cards, err := b.List(a.Search, str(a.Column))
		if err != nil {
			return nil, err
		}
		if cards == nil {
			cards = []board.Card{}
		}
		for i, c := range cards {
			cards[i].Waiting = s.isHeld(a.Project, c)
		}
		return cards, nil
	}
	s.calls["board-update"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-update", caller, raw)
		if err != nil {
			return nil, err
		}
		who, err := boardActor(caller, r, a.Project)
		if err != nil {
			return nil, err
		}
		if a.Do != "" || a.MoveTo != "" {
			return nil, errAlone
		}
		ch := board.Change{Column: a.Column, Title: a.Title, Notes: a.Notes, Mover: who.Key, Was: a.Was}
		switch {
		case a.Take != nil && *a.Take:
			if who.Key == "" {
				return nil, errors.New("this tab has no key, so it can't be put on a card")
			}
			ch.On = &who.Key
		case a.Take != nil:
			none := ""
			ch.On = &none
			if !s.anyCard(caller, r) {
				if who.Key == "" {
					return nil, errors.New("this tab has no key, so it isn't on a card")
				}
				ch.Leaver = who.Key
			}
		}
		card, err := b.Update(a.ID, ch, s.clock())
		if err != nil {
			return nil, err
		}
		if card.Waiting = s.isHeld(a.Project, card); !card.Waiting {
			s.dropHeld(a.Project, card.ID) // moved or taken, so it waits no more
		}
		s.boardChanged(a.Project)
		return card, nil
	}
	s.calls["board-delete"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-delete", caller, raw)
		if err != nil {
			return nil, err
		}
		card, err := b.Delete(a.ID, s.itsCard(caller, r), s.clock())
		if err != nil {
			return nil, err
		}
		s.dropHeld(a.Project, a.ID)
		s.boardChanged(a.Project)
		return map[string]any{"deleted": card, "undo": fmt.Sprintf("board_update with id %s and do restore puts it back, for 30 days", board.Ref(a.Project, card.ID))}, nil
	}
	s.calls["board-restore"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-restore", caller, raw)
		if err != nil {
			return nil, err
		}
		card, err := b.Restore(a.ID, s.itsCard(caller, r), s.clock())
		if err != nil {
			return nil, err
		}
		s.boardChanged(a.Project)
		return card, nil
	}
	s.calls["board-send"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-send", caller, raw)
		if err != nil {
			return nil, err
		}
		if !isBoardTab(caller, r) {
			return nil, errOnlyBoardSends
		}
		main := s.mainOf(a.Project)
		if main == "" {
			return nil, errNoMain
		}
		card, err := s.sendCard(b, a.Project, a.ID, main, false)
		settling := errors.Is(err, errMainSettling)
		if settling || errors.Is(err, errMainWorking) {
			card, err = s.holdCard(b, a.Project, main, card)
		}
		if err != nil {
			return nil, err
		}
		// One behind another waits for main to have done that first.
		return board.Sent{Card: card, Cleared: settling && card.Waiting && s.firstHeld(a.Project) == card.ID}, nil
	}
}

// Why a card isn't sent to the main agent, as the board's status line.
var (
	errOnlyBoardSends = errors.New("Only the user can send cards, from the board.")
	errNoMain         = errors.New("No main agent is running in this project, so nothing was sent.")
	errMainNotClaude  = errors.New("The main agent isn't running Claude right now, so nothing was sent.")
	errMainNeedsYou   = errors.New("The main agent is waiting on you, so nothing was sent.")
	errMainStopped    = errors.New("The main agent has stopped part way through, so nothing was sent. Start it again first.")
	errMainNoPrompt   = errors.New("The main agent hasn't had a prompt since it started, so nothing was sent. Type to it first.")
	errMainDraft      = errors.New("You've started typing to the main agent, so nothing was sent.")
	// These two never reach the board: the card is held instead.
	errMainWorking  = errors.New("the main agent is working")
	errMainSettling = errors.New("the main agent has just been cleared")
	// errNotHeld is for a held card that stopped waiting before its turn.
	errNotHeld = errors.New("the card no longer waits for the main agent")
	// errSendUnknown is for a server stopping while the card is being typed.
	errSendUnknown = errors.New("InOut stopped while the card was being sent, so it may not have arrived.")
)

// sendWait is how long a send waits for its turn in the main agent's input
// queue before it is given up, under the 5 s the board waits for an answer.
// A var so tests can shorten it.
var sendWait = 2 * time.Second

// clearSettle is how long after A clears a main agent a card is first typed
// into it: Claude may not be reading input yet when its hook comes. A var so
// tests can change it.
var clearSettle = time.Second

// maySend says whether a card may be typed into target, its project's main
// agent, and why not when it may not. atPrompt is claudeAtPrompt of its tab.
// Unlike a forum wake (mayWake), A asked for this, so a window showing the
// tab doesn't stop it. It is only typed once Claude has finished its turn:
// Enter could answer a permission prompt, and one can be up while the state
// says working (a tool a subagent finished, or a key A typed, moves it on).
// One with no state yet may have a startup question up (a new MCP server,
// say), which no hook tells of, unless A has just cleared it.
func maySend(target store.TabRecord, atPrompt bool, f wakeFacts) error {
	state := claudeState(target)
	switch {
	case target.Kind != "claude" || target.Claude == nil || !atPrompt:
		return errMainNotClaude
	case state == "" && !finished(target, f):
		return errMainNoPrompt
	case state == claude.NeedsYou:
		return errMainNeedsYou
	case state == claude.Error || state == claude.Paused:
		return errMainStopped
	case f.Draft:
		return errMainDraft
	case !finished(target, f) || f.Starting:
		return errMainWorking
	case f.Cleared.settling():
		return errMainSettling
	}
	return nil
}

// finished reports whether r's Claude has nothing under way: its turn is
// over, or A has just cleared it, which leaves it with no state, or it hasn't
// been used since it was started again (Rested). The clear
// counts only for the process it was in: another Claude's start can be in
// the record a moment before claudeCleared is told of it.
func finished(r store.TabRecord, f wakeFacts) bool {
	switch claudeState(r) {
	case claude.Done, claude.Working:
		return r.Claude.TurnOver()
	case "":
		return r.Claude != nil && r.Claude.PID != 0 && (r.Claude.PID == f.Cleared.pid || r.Claude.TurnOver())
	}
	return false
}

// finishedAt is when r, a Claude that has finished, did: which stop, or
// which clear, it is at.
func finishedAt(r store.TabRecord, f wakeFacts) time.Time {
	if r.Said != nil {
		return r.Said.Since
	}
	switch claudeState(r) {
	case claude.Done:
		return r.Claude.Since
	case claude.Working:
		return r.Claude.TurnEnded
	case "":
		if r.Claude != nil && r.Claude.TurnOver() {
			return r.Claude.Rested
		}
	}
	return f.Cleared.at
}

// claudeCleared is told of every hook a tab's Claude sends, with the tab's
// record after it. A SessionStart that says A cleared it is kept until the
// next hook, but for the Notification that Claude is idle, which asks nothing.
// It counts only if the Claude was seen to finish first (Quiet): work in the
// background from before the clear can bring up a permission prompt with no
// hook before it, and a turn A interrupted may have left some going. What
// waited for the Claude to stop is sent once it has settled (stopped), away
// from the hook's goroutine. A session that ends takes with it what was typed
// to start it, so nothing is on its way any more.
func (s *Server) claudeCleared(tab string, e claude.Event, r store.TabRecord) {
	if e.Name == "Notification" && e.NotificationType == "idle_prompt" && e.AgentID == "" {
		return
	}
	pid := 0
	if r.Claude != nil {
		pid = r.Claude.PID
	}
	var cleared clearedAt
	s.setWakeFact(tab, func(f *wakeFacts) {
		switch state := claudeState(r); {
		case e.AgentID != "", state == claude.Working, state == claude.NeedsYou:
			f.Quiet = 0 // a Stop with work still running leaves it working
		case e.Name == "Stop":
			f.Quiet = pid
		}
		if e.Name == "SessionStart" && e.Source == "clear" && pid != 0 && f.Quiet == pid {
			now := time.Now()
			cleared = clearedAt{pid, now, now.Add(clearSettle)}
		}
		f.Cleared = cleared
		if e.Name == "SessionEnd" {
			f.Starting = false
		}
	})
	if cleared.pid == 0 {
		return
	}
	go func() {
		select {
		case <-time.After(time.Until(cleared.settled)):
			if s.wakeFactsOf(tab).Cleared == cleared {
				s.stopped(tab)
			}
		case <-s.done:
		}
	}()
}

// claudeAtPrompt reports whether what is typed into tab reaches the Claude
// in its record: that Claude is still running and has the terminal. A record
// can say a Claude is done for a few seconds after it was killed, and for as
// long as it is suspended, when a shell would get the text and run it. The
// kernel is asked now: the holder's answer (Info) can be seconds old.
func claudeAtPrompt(tab *Tab) bool {
	c := tab.Record.Claude
	o := claudeOwner{program: tab.Term.ProgramPID(), asClaude: startedAsClaude(tab.Record.Argv)}
	return c != nil && o.startedIn(c.PID) && proc.HasTerminal(c.PID)
}

// boardPrompt is what sending c types into the main agent's tab. A card is
// any session's text, so escape codes and control characters are taken out
// of it: one that ended the paste could press keys. The notes keep their
// line breaks.
func boardPrompt(c board.Card) string {
	line, whole := typedLine, typedWhole
	if c.By.Users() && c.Edited == 0 { // an edit could be anyone's
		line, whole = usersLine, usersWhole
	}
	text, id := line(c.Title), typedLine(c.ID)
	if notes := whole(c.Notes); notes != "" {
		text += "\n" + notes
	}
	return fmt.Sprintf("The user sent you card %s from the project board. It's now in doing, with you on it.\n\n%s\n\n"+
		"Act on it, and move it to done with board_update id %s when it's finished and checked.", id, text, id)
}

// cardOn is the card with id on b.
func cardOn(b *board.Board, id string) (board.Card, error) {
	cards, err := b.List("", "")
	if err != nil {
		return board.Card{}, err
	}
	if i := slices.IndexFunc(cards, func(c board.Card) bool { return c.ID == id }); i >= 0 {
		return cards[i], nil
	}
	return board.Card{}, board.ErrNoCard
}

// sendCard types card id of b into tab main, then puts it in doing with main
// on it. waiting is for a card sent because it was held, which only goes if
// it still is. With errMainWorking or errMainSettling the card is given back
// as it is.
func (s *Server) sendCard(b *board.Board, project, id, main string, waiting bool) (board.Card, error) {
	card, err := s.typeCard(b, project, id, main, waiting)
	if err != nil {
		return card, err
	}
	doing, on := board.Doing, "main"
	card, err = b.Update(id, board.Change{Column: &doing, On: &on}, s.clock())
	if err != nil {
		return card, fmt.Errorf("The card was sent to the main agent, but it couldn't be moved: %w", err)
	}
	s.boardChanged(project)
	return card, nil
}

// typeCard types card id of b into tab main and presses Enter, and gives the
// card it read. The card and the tab are looked at on the tab's input
// goroutine, right before typing, so anything A typed ahead of it is seen
// and nothing typed after it lands in the middle. An error means nothing was
// typed, errSendUnknown apart.
func (s *Server) typeCard(b *board.Board, project, id, main string, waiting bool) (board.Card, error) {
	type result struct {
		card board.Card
		err  error
	}
	try := func() (board.Card, error) {
		card, err := cardOn(b, id)
		if err != nil {
			return card, err
		}
		if waiting && !s.isHeld(project, card) {
			return card, errNotHeld
		}
		tab := s.tabs.Get(main)
		if tab == nil {
			return card, errMainNotClaude
		}
		if err := maySend(tab.Record, claudeAtPrompt(tab), s.wakeFactsOf(main)); err != nil {
			return card, err
		}
		if boxHeld(tab) {
			s.lookLater(main)
			return card, errMainWorking
		}
		if !waiting && s.cardFirst(tab.Record) {
			return card, errMainWorking // one that has waited longer goes first
		}
		if !s.claimStart(main) {
			return card, errMainWorking // a forum wake has this stop
		}
		// Main's next turn may have started since maySend looked, and its
		// hook has already come and gone: a claim made now would never be
		// cleared. Look again, and let go of it if main isn't done.
		if again := s.tabs.Get(main); again == nil || !finished(again.Record, s.wakeFactsOf(main)) {
			s.setWakeFact(main, func(f *wakeFacts) { f.Starting = false })
			return card, errMainWorking
		}
		if s.tabs.isClosed() {
			return card, errMainWorking // the next server types it, as the file still has it
		}
		s.dropHeld(project, id)
		s.tabs.typedByInOut(main, boardPrompt(card))
		tab.Term.Paste(boardPrompt(card))
		tab.Term.SendKey(uv.Key{Code: uv.KeyEnter})
		return card, nil
	}
	var taken atomic.Bool // by the typing, or by giving up on it
	answer := make(chan result, 1)
	queued := s.input(main, "a board card", func(*tabInput) {
		if taken.CompareAndSwap(false, true) {
			card, err := try()
			answer <- result{card, err}
		}
	})
	if !queued {
		return board.Card{}, errMainNotClaude
	}
	giveUp := time.NewTimer(sendWait)
	defer giveUp.Stop()
	for {
		select {
		case r := <-answer:
			return r.card, r.err
		case <-giveUp.C:
			if taken.CompareAndSwap(false, true) {
				return board.Card{}, errMainNotClaude // still waiting its turn, and now never typed
			}
			// Being typed: wait to hear how it went.
		case <-s.done:
			return board.Card{}, errSendUnknown
		}
	}
}

// heldCards is the cards waiting for a project's main agent to stop, the one
// that has waited longest first. They are the project's, so a new main agent
// gets them. tab and since are the last stop they had their turn at: whose,
// and when it was (finishedAt, so a clear counts as one).
type heldCards struct {
	cards []heldCard
	tab   string
	since time.Time
}

// heldCard is a card that waits, and where it was when A sent it.
type heldCard struct{ id, column, on string }

// waits reports whether c, the card as it is now, still waits: it is in the
// same column, and nobody else has gone on it.
func (h heldCard) waits(c board.Card) bool {
	return h.id == c.ID && h.column == c.Column && (c.On == "" || c.On == h.on)
}

// isHeld reports whether c, as it is now, waits for project's main agent.
func (s *Server) isHeld(project string, c board.Card) bool {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	h := s.held[project]
	return h != nil && slices.ContainsFunc(h.cards, func(x heldCard) bool { return x.waits(c) })
}

// dropHeld stops card id of project waiting, or all of them for "".
func (s *Server) dropHeld(project, id string) {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	h := s.held[project]
	if h == nil {
		return
	}
	had := len(h.cards)
	h.cards = slices.DeleteFunc(h.cards, func(x heldCard) bool { return id == "" || x.id == id })
	if len(h.cards) == had {
		return
	}
	if len(h.cards) == 0 {
		delete(s.held, project)
	}
	s.saveHeld()
}

// savedCard is heldCard in the file.
type savedCard struct {
	ID     string `json:"id"`
	Column string `json:"column"`
	On     string `json:"on,omitempty"`
}

// heldFile has the cards that wait, by project, each in their order.
func heldFile() string { return filepath.Join(paths.StateDir(), "held-cards.json") }

// saveHeld brings the file up to date before it returns, so a card that's
// about to be typed is never sent again after a restart. heldMu must be held.
func (s *Server) saveHeld() {
	all := map[string][]savedCard{}
	for project, h := range s.held {
		for _, c := range h.cards {
			all[project] = append(all[project], savedCard{c.id, c.column, c.on})
		}
	}
	var err error
	if len(all) == 0 {
		if err = os.Remove(heldFile()); errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	} else {
		var b []byte
		if b, err = json.Marshal(all); err == nil {
			err = store.WriteFile(heldFile(), b)
		}
	}
	if err != nil {
		log.Printf("server: can't save the cards waiting for main agents: %v", err)
	}
}

// loadHeld reads what the last server kept.
func (s *Server) loadHeld() {
	b, err := os.ReadFile(heldFile())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var all map[string][]savedCard
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err != nil {
		log.Printf("server: the cards waiting for main agents can't be read, so they have to be sent again: %v", err)
		return
	}
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	for project, cards := range all {
		if len(cards) == 0 {
			continue
		}
		h := &heldCards{}
		for _, c := range cards {
			h.cards = append(h.cards, heldCard{c.ID, c.Column, c.On})
		}
		s.held[project] = h
	}
}

// firstHeld is the id of the card that has waited longest for project's main
// agent, or "".
func (s *Server) firstHeld(project string) string {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	if h := s.held[project]; h != nil {
		return h.cards[0].id
	}
	return ""
}

// holdCard has card wait for project's main agent, in tab main, to stop, and
// gives it as it then is. One that waits already keeps its place. Main may
// have stopped since it was seen at work, with nothing held to send, so it
// is looked at again: the card may have gone by the time this returns.
func (s *Server) holdCard(b *board.Board, project, main string, card board.Card) (board.Card, error) {
	if !s.isHeld(project, card) {
		s.dropHeld(project, card.ID)
		s.heldMu.Lock()
		h := s.held[project]
		if h == nil {
			h = &heldCards{}
			s.held[project] = h
		}
		h.cards = append(h.cards, heldCard{card.ID, card.Column, card.On})
		s.saveHeld()
		s.heldMu.Unlock()
	}
	if t := s.tabs.Get(main); t != nil && finished(t.Record, s.wakeFactsOf(main)) {
		s.stopped(main)
	}
	card, err := cardOn(b, card.ID)
	if err != nil {
		return card, err
	}
	card.Waiting = s.isHeld(project, card)
	return card, nil
}

// sendHeld sends tab, when it is its project's main agent and has finished,
// the card that has waited longest. One that no longer waits is passed over;
// one that can't be typed now keeps its place for the next stop.
func (s *Server) sendHeld(tab string) {
	t, facts := s.tabs.Get(tab), s.wakeFactsOf(tab)
	if t == nil || !finished(t.Record, facts) || facts.Cleared.settling() {
		return // one just cleared is sent it once it has settled (claudeCleared)
	}
	project := t.Record.ProjectID
	if s.firstHeld(project) == "" || s.mainOf(project) != tab {
		return
	}
	b, err := s.boardFor(project)
	if err != nil {
		log.Printf("server: can't send the cards waiting in %s: %v", project, err)
		return
	}
	for id := s.firstHeld(project); id != ""; id = s.firstHeld(project) {
		_, err := s.sendCard(b, project, id, tab, true)
		if errors.Is(err, errNotHeld) || errors.Is(err, board.ErrNoCard) {
			s.dropHeld(project, id)
			continue
		}
		if err != nil && !errors.Is(err, errMainWorking) {
			log.Printf("server: card %s in %s, waiting for the main agent: %v", id, project, err)
		}
		break
	}
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	if h := s.held[project]; h != nil {
		h.tab, h.since = tab, finishedAt(t.Record, facts)
	}
}

// cardFirst reports whether r is a main agent whose stop a waiting card
// hasn't had its turn at yet, so a forum post has to wait for that.
func (s *Server) cardFirst(r store.TabRecord) bool {
	if r.Claude == nil || s.mainOf(r.ProjectID) != r.ID {
		return false
	}
	since := finishedAt(r, s.wakeFactsOf(r.ID))
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	h := s.held[r.ProjectID]
	return h != nil && (h.tab != r.ID || !h.since.Equal(since))
}
