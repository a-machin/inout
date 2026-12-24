package server

// This file is "Finish up and stop": every working session is asked to finish
// the step it's on, commit it, say where it got to and stop. Each is told in the
// answer to its next hook, so in the middle of a turn, and nothing is typed.
// Whether its work is committed is git's word, not the session's. Nothing is
// ever closed or stopped by InOut.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/gitstate"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// finishTime is how long a session is given.
	finishTime = 15 * time.Minute
	// finishReach is how long after it was asked a session can still be told:
	// one that has a question up is told when A answers, but not days later.
	finishReach = 2 * time.Hour
	// finishOld is when a row left from another day goes, as sessions are asked
	// again.
	finishOld = 12 * time.Hour
)

// What a session is told: one that's working, a main agent as well, and a main
// agent that wasn't, if something wakes it meanwhile.
const (
	finishText = `The user has asked every working session, through InOut, to finish up and stop. Finish the step you're on and don't start another. If it won't be done in about 15 minutes, stop at the nearest point that makes sense. Then, in this order:
1. Stop anything you left running in the background.
2. Commit your own changes on the branch you're on, the way this repo does it. This is the user asking for the commit, and one that says it's unfinished is fine. Leave changes that aren't yours, and don't push.
3. Say where you got to and what comes next in one line with session_notes, and in your record if you keep one.
4. End your turn. Don't ask the user anything unless you can't stop without the answer.
InOut checks with git whether it's committed. The user will say when to carry on.`

	finishMainText = `You're a main agent, and the sessions under you have been asked too. When one reports, take note of it and stop again. Start no session, card or new piece of work until the user says to carry on.`

	finishQuietText = `The user has asked every working session, through InOut, to finish up and stop. If this prompt is the user asking you for something, do that. If it's a session's report or a forum post, take note of it and stop again: start no session, card or new piece of work until the user says to carry on.`

	finishUndoText = `The user says to carry on: the request to finish up and stop no longer applies, so go on with your work as you were.`
)

// finishing is the sessions that were asked, and those still to be told that
// they can carry on.
type finishing struct {
	mu   sync.Mutex
	rows []*finishRow
	on   map[string]string // by tab, the session to tell

	sending, saving sync.Mutex
}

// finishRow is a session that was asked. Quiet is a main agent that wasn't
// working: it's only told, and only shows, if something wakes it. Held says it
// was about to stop and was kept going, so it hasn't stopped though its Claude
// says it's done. Cwd is where its last hook came from.
type finishRow struct {
	Tab, Session, Name, Project, Cwd string
	Main, Quiet, Held                bool
	Asked, Told, Stopped             time.Time
	Does, Git, Mid                   string
	Files                            int
}

// waiting reports whether r is a note that nothing has given yet.
func (r *finishRow) waiting() bool { return r.Quiet && r.Told.IsZero() }

func (r *finishRow) info() protocol.FinishRow {
	unix := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return t.Unix()
	}
	return protocol.FinishRow{Tab: r.Tab, Name: r.Name, Project: r.Project, Asked: unix(r.Asked), Until: r.Asked.Add(finishTime).Unix(),
		Told: unix(r.Told), Stopped: unix(r.Stopped), Does: r.Does, Git: r.Git, Files: r.Files, Mid: r.Mid}
}

// goes sets what r is doing, at now, and reports whether that's news and
// whether git is to be looked at, as it has just stopped.
func (r *finishRow) goes(does string, now time.Time) (news, look bool) {
	if does == r.Does {
		return false, false
	}
	r.Does = does
	if !r.info().Over() {
		return true, false
	}
	r.Stopped, r.Git, r.Files, r.Mid = now, "", 0, ""
	return true, true
}

// row is the row of tab, nil for none. f.mu must be held.
func (f *finishing) row(tab string) *finishRow {
	if i := slices.IndexFunc(f.rows, func(r *finishRow) bool { return r.Tab == tab }); i >= 0 {
		return f.rows[i]
	}
	return nil
}

// drop takes the rows that is is true of away. f.mu must be held.
func (f *finishing) drop(is func(*finishRow) bool) { f.rows = slices.DeleteFunc(f.rows, is) }

// about reports whether anything is known of tab.
func (f *finishing) about(tab string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, on := f.on[tab]
	return on || f.row(tab) != nil
}

// finishDoes is what the Claude of r is doing, as a row has it. held is
// finishRow.Held.
func finishDoes(r store.TabRecord, held bool) string {
	c := r.Claude
	switch {
	case c == nil:
		return protocol.FinishStopped
	case c.State == claude.NeedsYou:
		return protocol.FinishNeedsYou
	case c.State == claude.Error:
		return protocol.FinishError
	case c.State == claude.Paused:
		return protocol.FinishPaused
	case held || c.State == claude.Working && !c.TurnOver():
		return protocol.FinishWorking
	case c.State == claude.Working && c.Background > 0:
		return protocol.FinishBackground
	}
	return protocol.FinishStopped
}

// finishBusy reports whether r is a Claude session to ask: one part way
// through a turn, whether or not it waits for A, or with work of its own in the
// background.
func finishBusy(r store.TabRecord) bool {
	if r.Claude == nil || r.PanelOf != "" || r.Kind == agentKind {
		return false
	}
	switch finishDoes(r, false) {
	case protocol.FinishWorking, protocol.FinishNeedsYou, protocol.FinishBackground:
		return true
	}
	return false
}

// toFinish is the sessions that would be asked now: those at work that haven't
// been, or that had stopped and were started again. f.mu must be held.
func (s *Server) toFinish() []*Tab {
	return s.tabsWhere(func(r store.TabRecord) bool {
		row := s.finish.row(r.ID)
		return finishBusy(r) && (row == nil || row.waiting() || !row.Stopped.IsZero())
	})
}

// finishUp asks every working session to finish up and stop, and says how many
// that was. Those asked already keep the time they were given.
func (s *Server) finishUp() int {
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	f.sweep(now)
	tabs := s.toFinish()
	if len(tabs) == 0 {
		f.mu.Unlock()
		return 0
	}
	f.drop(func(r *finishRow) bool { return now.Sub(r.Asked) > finishOld })
	ask := func(r store.TabRecord, quiet bool) {
		f.drop(func(o *finishRow) bool { return o.Tab == r.ID })
		f.rows = append(f.rows, &finishRow{Tab: r.ID, Session: currentSession(r), Name: claude.OneLine(r.Name), Project: r.ProjectID, Cwd: r.Cwd,
			Main: mainAgent(r, s.mainOf), Quiet: quiet, Asked: now, Does: finishDoes(r, false)})
		delete(f.on, r.ID)
	}
	for _, t := range tabs {
		ask(t.Record, false)
	}
	for _, t := range s.tabs.List() {
		if r := t.Record; r.Claude != nil && mainAgent(r, s.mainOf) && f.row(r.ID) == nil {
			ask(r, true)
		}
	}
	f.mu.Unlock()
	s.finishNews()
	return len(tabs)
}

// sweep takes away what can no longer be told. f.mu must be held.
func (f *finishing) sweep(now time.Time) {
	f.drop(func(r *finishRow) bool {
		late := now.Sub(r.Asked)
		return r.Told.IsZero() && (late > finishReach || r.Quiet && late > finishTime)
	})
}

// finishTell is what the session in tab is to be told in the answer to hook
// event, "" for nothing. It's told once.
func (s *Server) finishTell(tab, session, event string) string {
	if event == "SessionStart" || !s.finish.about(tab) {
		return ""
	}
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	defer f.mu.Unlock()
	if of, ok := f.on[tab]; ok {
		delete(f.on, tab)
		if of == "" || of == session {
			return finishUndoText
		}
	}
	r := f.row(tab)
	if r == nil || !r.Told.IsZero() || r.Session != "" && r.Session != session {
		return ""
	}
	late := now.Sub(r.Asked)
	if late > finishReach || r.Quiet && (event != "UserPromptSubmit" || late > finishTime) {
		return ""
	}
	r.Told = now
	switch {
	case r.Quiet:
		return finishQuietText
	case r.Main:
		return finishText + "\n\n" + finishMainText
	}
	return finishText
}

// finishMoved is told of each hook the Claude in tab sends, once it's
// answered, and of each change of its state with no hook (e.Name ""). kept says
// the answer to its Stop keeps it going.
func (s *Server) finishMoved(tab string, e claude.Event, kept bool) {
	if e.AgentID != "" || !s.finish.about(tab) {
		return
	}
	rec, ok := s.tabs.listedRecord(tab)
	if !ok {
		return
	}
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	r := f.row(tab)
	if r == nil {
		f.mu.Unlock()
		s.finishSave() // what it was told is no longer to come
		return
	}
	if r.waiting() {
		f.mu.Unlock()
		return
	}
	if e.Cwd != "" {
		r.Cwd = e.Cwd
	}
	if e.Name == "Stop" {
		r.Held = kept
	} else if rec.Claude != nil && rec.Claude.State == claude.Working && !rec.Claude.TurnOver() {
		r.Held = false
	}
	told := !r.Told.IsZero() && r.Told.Equal(now)
	stopped := r.Does == protocol.FinishStopped
	news, look := r.goes(finishDoes(rec, r.Held), now)
	switch other := currentSession(rec); {
	case r.Session != "" && other != "" && other != r.Session,
		// A has started it again since.
		news && stopped && !r.info().Over() && !r.Told.IsZero() && now.Sub(r.Asked) > finishTime:
		f.drop(func(o *finishRow) bool { return o == r })
		news, look = true, false
	}
	f.mu.Unlock()
	if look {
		go s.finishLook(tab)
	}
	if news || told {
		s.finishNews()
	}
}

// finishClosed is told that tab has closed.
func (s *Server) finishClosed(tab string) {
	if !s.finish.about(tab) {
		return
	}
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	r := f.row(tab)
	if r == nil {
		f.mu.Unlock()
		return
	}
	if r.waiting() {
		f.drop(func(o *finishRow) bool { return o == r })
		f.mu.Unlock()
		return
	}
	_, look := r.goes(protocol.FinishClosed, now)
	f.mu.Unlock()
	if look {
		go s.finishLook(tab)
	}
	s.finishNews()
}

// finishGits is how many gits look at once.
var finishGits = make(chan struct{}, 4)

// finishLook has git say whether the work of tab's session is committed.
func (s *Server) finishLook(tab string) {
	f := &s.finish
	f.mu.Lock()
	r := f.row(tab)
	if r == nil {
		f.mu.Unlock()
		return
	}
	dir, at := r.Cwd, r.Stopped
	f.mu.Unlock()
	finishGits <- struct{}{}
	home, _ := os.UserHomeDir()
	st, err := gitstate.Of(context.Background(), dir, home)
	<-finishGits
	f.mu.Lock()
	if f.row(tab) != r || !r.Stopped.Equal(at) || !r.info().Over() {
		f.mu.Unlock()
		return // it has moved on, and is looked at when it next stops
	}
	was := r.info()
	r.Git, r.Files, r.Mid = protocol.GitDirty, st.Files, st.Mid
	switch {
	case err != nil:
		r.Git = protocol.GitUnknown
	case !st.Repo:
		r.Git = protocol.GitNone
	case st.Clean():
		r.Git = protocol.GitClean
	}
	news := r.info() != was
	f.mu.Unlock()
	if news {
		s.finishNews()
	}
}

// finishAgain brings every row up to date, for the page that has opened: what
// was missed while InOut was down, and what git says now.
func (s *Server) finishAgain() {
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	f.sweep(now)
	var look []string
	for _, r := range f.rows {
		if r.waiting() {
			continue
		}
		does := protocol.FinishClosed
		if rec, ok := s.tabs.listedRecord(r.Tab); ok {
			does = finishDoes(rec, r.Held)
			r.Name, r.Project = claude.OneLine(rec.Name), rec.ProjectID
		}
		r.goes(does, now)
		if r.info().Over() {
			look = append(look, r.Tab)
		}
	}
	f.mu.Unlock()
	for _, tab := range look {
		go s.finishLook(tab)
	}
	s.finishNews()
}

// finishUndo lets every session that was asked carry on, and says how that
// went. One that has stopped is typed into, and the rest are told by their next
// hook. One that was never told isn't now.
func (s *Server) finishUndo() string {
	f := &s.finish
	f.mu.Lock()
	rows := f.rows
	f.rows = nil
	if f.on == nil {
		f.on = map[string]string{}
	}
	for tab := range f.on {
		if _, ok := s.tabs.listedRecord(tab); !ok {
			delete(f.on, tab)
		}
	}
	var stopped []*Tab
	going := 0
	for _, r := range rows {
		t := s.tabs.Get(r.Tab)
		if r.Told.IsZero() || t == nil || r.Session != "" && currentSession(t.Record) != r.Session {
			continue
		}
		if !r.Quiet && !r.Held && turnOver(t.Record) {
			stopped = append(stopped, t)
			continue
		}
		f.on[r.Tab] = r.Session
		if !r.Quiet {
			going++
		}
	}
	f.mu.Unlock()
	errs := make([]error, len(stopped))
	var all sync.WaitGroup
	for i, t := range stopped {
		all.Go(func() { errs[i] = s.carryOnFinished(t) })
	}
	all.Wait()
	f.mu.Lock()
	for i, t := range stopped {
		if errs[i] != nil { // then with whatever A sends it next
			f.on[t.Record.ID] = currentSession(t.Record)
		}
	}
	f.mu.Unlock()
	s.finishNews()
	switch {
	case len(rows) == 0:
		return "No session has been asked to finish up"
	case len(stopped) == 0 && going == 0:
		return "None had been told to stop yet, so they go on as they were"
	case len(stopped) == 0:
		return plural(going, "session") + " still working, and told to carry on"
	}
	said := s.saidCarriedOn(stopped, errs)
	if going > 0 {
		said += fmt.Sprintf(". %d still working, and told to carry on", going)
	}
	return said
}

// turnOver reports whether r's Claude has finished its turn.
func turnOver(r store.TabRecord) bool { return r.Claude != nil && r.Claude.TurnOver() }

// carryOnFinished starts t again, waking it first if it's asleep.
func (s *Server) carryOnFinished(t *Tab) error {
	if !t.Record.Asleep {
		return s.typeCarryOn(t, turnOver)
	}
	id := t.Record.ID
	_, _, err := s.queueDelivery(id, delivery{Plugin: "inout", ID: newID(), Text: carryOnText, Session: currentSession(t.Record), Visible: true, At: time.Now()})
	if err == nil {
		s.feed(id)
		s.wakeAsleep(id)
	}
	return err
}

// finishMessage is what the windows are sent, with no Finish when there's
// nobody to show.
func (s *Server) finishMessage() protocol.Message {
	f := &s.finish
	f.mu.Lock()
	defer f.mu.Unlock()
	m := protocol.Message{Type: protocol.TypeFinishUp}
	for _, r := range f.rows {
		if r.waiting() {
			continue
		}
		if m.Finish == nil {
			m.Finish = &protocol.Finish{}
		}
		m.Finish.Rows = append(m.Finish.Rows, r.info())
	}
	return m
}

// finishNews sends every window how it's going, and saves it.
func (s *Server) finishNews() {
	s.finish.sending.Lock()
	m := s.finishMessage()
	for _, w := range s.windows() {
		w.send(m)
	}
	s.finish.sending.Unlock()
	s.finishSave()
}

// sendFinishTo sends window c, which has just opened, how it's going.
func (s *Server) sendFinishTo(c *client) {
	if m := s.finishMessage(); m.Finish != nil {
		c.send(m)
	}
}

// savedFinishing is finishing in its file.
type savedFinishing struct {
	Rows []*finishRow      `json:"rows,omitempty"`
	On   map[string]string `json:"on,omitempty"`
}

func finishFile() string { return filepath.Join(paths.StateDir(), "finishing.json") }

// finishSave brings the file up to date, away from the caller's goroutine.
// There's none with nothing to keep.
func (s *Server) finishSave() {
	go func() {
		f := &s.finish
		f.saving.Lock()
		defer f.saving.Unlock()
		f.mu.Lock()
		empty := len(f.rows) == 0 && len(f.on) == 0
		b, err := json.Marshal(savedFinishing{f.rows, f.on})
		f.mu.Unlock()
		if empty {
			if err = os.Remove(finishFile()); errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		} else if err == nil {
			err = store.WriteFile(finishFile(), b)
		}
		if err != nil {
			log.Printf("server: can't save who was asked to finish up: %v", err)
		}
	}()
}

// loadFinish reads what the last server kept.
func (s *Server) loadFinish() {
	b, err := os.ReadFile(finishFile())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var saved savedFinishing
	if err == nil {
		err = json.Unmarshal(b, &saved)
	}
	if err != nil {
		log.Printf("server: who was asked to finish up can't be read, so nobody was: %v", err)
		return
	}
	saved.Rows = slices.DeleteFunc(saved.Rows, func(r *finishRow) bool { return r == nil })
	s.finish.mu.Lock()
	s.finish.rows, s.finish.on = saved.Rows, saved.On
	s.finish.mu.Unlock()
}

// finishUp does it for a window. The page says how it goes.
func (c *client) finishUp() {
	if c.srv.finishUp() == 0 {
		c.send(protocol.Message{Type: protocol.TypeInfo, Text: "No session is working that hasn't been asked"})
	}
}

// finishUndo does it for a window and tells it how that went.
func (c *client) finishUndo() {
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: c.srv.finishUndo()})
}

// actAsks reports whether the act call with args asks the user first.
func actAsks(args json.RawMessage) bool {
	var a actRequest
	if json.Unmarshal(args, &a) != nil {
		return false
	}
	what, _ := acts.Find(strings.TrimSpace(a.Action))
	return what.Asks
}

// callAct is the act call from c's program for an action that asks the user
// first, which can take minutes.
func (c *client) callAct(m protocol.Message) {
	c.answerLater(m, func() (any, error) {
		if err := c.srv.notItsTab(m, c.conn); err != nil {
			return nil, err
		}
		return c.srv.actAsking(m.Caller, m.Args, func(q questionArgs) (string, error) {
			raw, err := json.Marshal(q)
			if err != nil {
				return "", err
			}
			return c.srv.ask(protocol.Message{Args: raw}, proc.Peer(c.conn), c.ended)
		})
	})
}

// finishAct is finish-up or finish-up-undo for an agent, once the user has said
// yes in InOut's window.
func (s *Server) finishAct(name string, ask asker) (protocol.Act, error) {
	var got protocol.Act
	if ask == nil {
		return got, fmt.Errorf("%s asks the user first, and there's no way to here", name)
	}
	s.finish.mu.Lock()
	toAsk, asked := len(s.toFinish()), len(s.finish.rows)
	s.finish.mu.Unlock()
	q := questionArgs{Yes: "ask them"}
	q.Title, q.Body = acts.FinishQuestion(toAsk)
	switch {
	case name == acts.FinishUndo && asked == 0:
		return got, errors.New("no session has been asked to finish up")
	case name == acts.FinishUndo:
		q = questionArgs{Title: "Let the sessions that were asked to finish up carry on?", Yes: "carry on",
			Body: "\"carry on\" is typed into each one that has stopped, so they all start work again."}
	case toAsk == 0:
		return got, errors.New("no session is working that hasn't been asked")
	}
	switch answer, err := ask(q); {
	case err != nil:
		return got, err
	case answer == askNobody:
		return got, errors.New("nothing was done: open InOut's window, as only the user can say yes to this, there")
	case answer == askLate:
		return got, errors.New("nothing was done: nobody answered in InOut's window")
	case answer != askYes:
		return got, errors.New("nothing was done: the user said no")
	}
	if name == acts.FinishUndo {
		return protocol.Act{Said: s.finishUndo()}, nil
	}
	n := s.finishUp()
	if n == 0 {
		return got, errors.New("nothing was done: they had all stopped by the time the user said yes")
	}
	return protocol.Act{Said: "asked " + plural(n, "session") + " to finish up and stop, you too if you're one. \"Finish up and stop\" in the palette shows the user how it's going", Undo: "act " + acts.FinishUndo}, nil
}
