package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// errOnlyBoardDeletes is why a delete from anywhere but the board tab is
// refused.
var errOnlyBoardDeletes = errors.New("Only A can delete cards, from the board.")

// boardState is a project's card counts as a tabs message says them, with
// the file's time and size when they were read, so the file is read again
// only when either changes.
type boardState struct {
	todo, doing int
	mod         time.Time
	size        int64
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

// refreshBoardFacts reads project's board again when its file's time or
// size has changed (a card from another process, say), or when force is
// set, and reports whether its counts are now different.
func (s *Server) refreshBoardFacts(project string, force bool) bool {
	b, err := s.boardFor(project)
	if err != nil {
		return false
	}
	var next boardState
	switch fi, err := os.Stat(boardFile(project)); {
	case err == nil:
		next.mod, next.size = fi.ModTime(), fi.Size()
	case !os.IsNotExist(err):
		return false
	}
	s.factsMu.Lock()
	old, known := s.boardState[project]
	s.factsMu.Unlock()
	if !force && known && old.mod.Equal(next.mod) && old.size == next.size {
		return false
	}
	next.todo, next.doing, _ = b.Counts()
	s.factsMu.Lock()
	s.boardState[project] = next
	s.factsMu.Unlock()
	return old.todo != next.todo || old.doing != next.doing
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
// key is refused.
func boardActor(caller string, r store.TabRecord) (board.From, error) {
	if r.Kind == "board" {
		if r.ID != caller {
			return board.From{}, errors.New("only the board itself acts from the board tab")
		}
		return board.From{Key: aKey}, nil
	}
	if strings.EqualFold(r.Key, aKey) {
		return board.From{}, errors.New("only A acts as A")
	}
	return board.From{Tab: r.ID, Key: r.Key, Title: r.Title}, nil
}

// boardArgs is what the board ops are sent. A nil field wasn't sent.
type boardArgs struct {
	ID     string  `json:"id"`
	Title  *string `json:"title"`
	Notes  *string `json:"notes"`
	Column *string `json:"column"`
	Take   *bool   `json:"take"`
	Search string  `json:"search"`
}

func (s *Server) registerBoardCalls() {
	// start decodes a board op's arguments and finds its project's board
	// and who is calling.
	start := func(op, caller string, raw json.RawMessage) (a boardArgs, b *board.Board, r store.TabRecord, err error) {
		if len(raw) > 0 {
			if err = json.Unmarshal(raw, &a); err != nil {
				return
			}
		}
		if r, err = s.projectCaller(op, caller); err != nil {
			return
		}
		b, err = s.boardFor(r.ProjectID)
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
		from, err := boardActor(caller, r)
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
		s.boardChanged(r.ProjectID)
		return card, nil
	}
	s.calls["board-list"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, _, err := start("board-list", caller, raw)
		if err != nil {
			return nil, err
		}
		if col := str(a.Column); col != "" && !slices.Contains(board.Columns, col) {
			return nil, fmt.Errorf("unknown column %q", col)
		}
		cards, err := b.List(a.Search, str(a.Column))
		if err != nil {
			return nil, err
		}
		if cards == nil {
			cards = []board.Card{}
		}
		return cards, nil
	}
	s.calls["board-update"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-update", caller, raw)
		if err != nil {
			return nil, err
		}
		who, err := boardActor(caller, r)
		if err != nil {
			return nil, err
		}
		ch := board.Change{Column: a.Column, Title: a.Title, Notes: a.Notes, Mover: who.Key}
		switch {
		case a.Take != nil && *a.Take:
			if who.Key == "" {
				return nil, errors.New("this tab has no key, so it can't be put on a card")
			}
			ch.On = &who.Key
		case a.Take != nil:
			none := ""
			ch.On = &none
		}
		card, err := b.Update(a.ID, ch, s.clock())
		if err != nil {
			return nil, err
		}
		s.boardChanged(r.ProjectID)
		return card, nil
	}
	s.calls["board-delete"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-delete", caller, raw)
		if err != nil {
			return nil, err
		}
		if r.Kind != "board" || r.ID != caller {
			return nil, errOnlyBoardDeletes
		}
		if err := b.Delete(a.ID); err != nil {
			return nil, err
		}
		s.boardChanged(r.ProjectID)
		return nil, nil
	}
	s.calls["board-send"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-send", caller, raw)
		if err != nil {
			return nil, err
		}
		if r.Kind != "board" || r.ID != caller {
			return nil, errOnlyBoardSends
		}
		main := s.mainOf(r.ProjectID)
		if main == "" {
			return nil, errNoMain
		}
		if err := s.typeCard(b, a.ID, main); err != nil {
			return nil, err
		}
		doing, on := board.Doing, "main"
		card, err := b.Update(a.ID, board.Change{Column: &doing, On: &on}, s.clock())
		if err != nil {
			return nil, fmt.Errorf("The card was sent to the main agent, but it couldn't be moved: %w", err)
		}
		s.boardChanged(r.ProjectID)
		return card, nil
	}
}

// Why a card isn't sent to the main agent, as the board's status line.
var (
	errOnlyBoardSends = errors.New("Only A can send cards, from the board.")
	errNoMain         = errors.New("No main agent is running in this project, so nothing was sent.")
	errMainNotClaude  = errors.New("The main agent isn't running Claude right now, so nothing was sent.")
	errMainNeedsYou   = errors.New("The main agent is waiting on you, so nothing was sent.")
	errMainDraft      = errors.New("You've started typing to the main agent, so nothing was sent.")
	// errSendUnknown is for a server stopping while the card is being typed.
	errSendUnknown = errors.New("InOut stopped while the card was being sent, so it may not have arrived.")
)

// sendWait is how long a send waits for its turn in the main agent's input
// queue before it is given up, under the 5 s the board waits for an answer.
// A var so tests can shorten it.
var sendWait = 2 * time.Second

// maySend says whether a card may be typed into target, its project's main
// agent, and why not when it may not. atPrompt is claudeAtPrompt of its tab,
// and draft whether A has typed something there and not sent it. Unlike a
// forum wake (mayWake), A asked for this, so a Claude that is working or
// showing in a window is sent it too: Claude queues what comes as it works.
func maySend(target store.TabRecord, atPrompt, draft bool) error {
	state := claudeState(target)
	switch {
	case target.Kind != "claude" || state == "" || !atPrompt:
		return errMainNotClaude
	case state == claude.NeedsYou:
		return errMainNeedsYou
	case draft:
		return errMainDraft
	}
	return nil
}

// claudeAtPrompt reports whether what is typed into tab reaches the Claude
// in its record: that Claude is still running and has the terminal. A record
// can say a Claude is done for a few seconds after it was killed, and for as
// long as it is suspended, when a shell would get the text and run it.
func claudeAtPrompt(tab *Tab) bool {
	c := tab.Record.Claude
	o := claudeOwner{program: tab.Term.ProgramPID(), asClaude: startedAsClaude(tab.Record.Argv)}
	if c == nil || !o.startedIn(c.PID) {
		return false
	}
	group, err := syscall.Getpgid(c.PID)
	foreground, _, _ := tab.Term.Info() // the terminal's foreground group
	return err == nil && group == foreground
}

// boardPrompt is what sending c types into the main agent's tab. A card is
// any session's text, so escape codes and control characters are taken out
// of it: one that ended the paste could press keys. The notes keep their
// line breaks.
func boardPrompt(c board.Card) string {
	text := claude.OneLineWhole(ansi.Strip(c.Title))
	if notes := claude.Lines(ansi.Strip(c.Notes), math.MaxInt); notes != "" {
		text += "\n" + notes
	}
	return fmt.Sprintf("A sent you card %s from the project board. It's now in doing, with you on it.\n\n%s\n\n"+
		"Act on it, and move it to done with board_update id %s when it's finished and checked.", c.ID, text, c.ID)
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

// typeCard types card id of b into tab main and presses Enter. The card and
// the tab are looked at on the tab's input goroutine, right before typing,
// so anything A typed ahead of it is seen and nothing typed after it lands
// in the middle. An error means nothing was typed, errSendUnknown apart.
func (s *Server) typeCard(b *board.Board, id, main string) error {
	var taken atomic.Bool // by the typing, or by giving up on it
	answer := make(chan error, 1)
	queued := s.input(main, "a board card", func(*tabInput) {
		if !taken.CompareAndSwap(false, true) {
			return
		}
		card, err := cardOn(b, id)
		if err != nil {
			answer <- err
			return
		}
		tab := s.tabs.Get(main)
		if tab == nil {
			answer <- errMainNotClaude
			return
		}
		atPrompt := claudeAtPrompt(tab)
		// Asking about the process can take a moment, so what Claude and A
		// are doing is read after it.
		now := s.tabs.Get(main)
		if now == nil || now.Term != tab.Term {
			answer <- errMainNotClaude // closed, or its program is starting again
			return
		}
		if err := maySend(now.Record, atPrompt, s.wakeFactsOf(main).Draft); err != nil {
			answer <- err
			return
		}
		tab.Term.Paste(boardPrompt(card))
		tab.Term.SendKey(uv.Key{Code: uv.KeyEnter})
		answer <- nil
	})
	if !queued {
		return errMainNotClaude
	}
	giveUp := time.NewTimer(sendWait)
	defer giveUp.Stop()
	for {
		select {
		case err := <-answer:
			return err
		case <-giveUp.C:
			if taken.CompareAndSwap(false, true) {
				return errMainNotClaude // still waiting its turn, and now never typed
			}
			// Being typed: wait to hear how it went.
		case <-s.done:
			return errSendUnknown
		}
	}
}
