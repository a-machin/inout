package server

// This file is "Finish up and stop": every working session is asked to finish
// the step it's on, commit it, say where it got to and stop. Each is told in the
// answer to its next hook, so in the middle of a turn, and nothing is typed.
// An agent other than Claude is typed to instead (see finishagent.go).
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

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/gitstate"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	// finishTime is how long a session is given.
	finishTime = 15 * time.Minute
	// finishReach is how long after it was asked a session can still be told:
	// one that has a question up is told when A answers, but not days later.
	finishReach = 2 * time.Hour
	// finishAgentReach is that for another agent, which can only be told as its
	// turn ends, and a turn can be long.
	finishAgentReach = 12 * time.Hour
)

// What a session is told: one that's working, a main agent as well, and a main
// agent that wasn't, if something wakes it meanwhile.
const (
	finishText = `The user has asked every working session, through InOut, to finish up and stop. Finish the step you're on and don't start another. If it won't be done in about 15 minutes, stop at the nearest point that makes sense. Then, in this order:
1. Stop anything you left running in the background.
2. Commit your own changes on the branch you're on, the way this repo does it. This is the user asking for the commit, and one that says it's unfinished is fine. Leave changes that aren't yours, and don't push.
3. Say where you got to and what comes next in one line with session_notes, and in your record if you keep one.
4. End your turn with a short message a new agent who has seen none of this could carry on from: what the work is for, what's done and how it was checked, what isn't, what comes next, the branch, and what the user has decided. InOut keeps it as a file, so put no password, key or token in it. Don't ask the user anything unless you can't stop without the answer.
InOut checks with git whether it's committed. The user will say when to carry on.`

	finishMainText = `You're a main agent, and the sessions under you have been asked too. When one reports, take note of it and stop again. Start no session, card or new piece of work until the user says to carry on. Each session's last message is kept, for a new one to carry on from, in `

	finishQuietText = `The user has asked every working session, through InOut, to finish up and stop. If this prompt is the user asking you for something, do that. If it's a session's report or a forum post, take note of it and stop again: start no session, card or new piece of work until the user says to carry on.`

	finishUndoText = `The user says to carry on: the request to finish up and stop no longer applies, so go on with your work as you were.`
)

// finishing is the sessions that were asked, and those still to be told that
// they can carry on.
type finishing struct {
	mu   sync.Mutex
	rows []*finishRow
	on   map[string]string // by tab, the session to tell
	// soon is those of on that weren't typed into only because InOut couldn't
	// tell yet that they were idle: each is once it's found to be (carrySoon).
	soon map[string]bool
	// giving is what a hook in each tab has been handed and hasn't said it
	// printed: one that gave up on the server never does.
	giving map[string]*finishGiving
	// free is the projects let carry on by themselves since the user asked
	// every session to stop: the others' rows don't hold them ("" is the top level).
	free map[string]bool
	// missed is the sessions that couldn't be asked when the user last did.
	missed []protocol.FinishMissed

	sending, saving sync.Mutex
}

// finishGiving is one thing a hook was handed: to finish up, for row, or with
// row nil that the session of can carry on. atStop says it answered a Stop.
type finishGiving struct {
	row    *finishRow
	of     string
	atStop bool
}

// finishRow is a session that was asked. Quiet is a main agent that wasn't
// working: it's only told, and only shows, if something wakes it. Held says it
// was about to stop and was kept going, so it hasn't stopped though its Claude
// says it's done. CutOff says it stopped before it could be told, by A's esc or
// an error: what starts it again is A, with something else for it to do. Left
// says its last message has been kept. Cwd is where its last hook came from.
type finishRow struct {
	Tab, Session, Name, Project, Cwd string
	Main, Quiet, Held, CutOff, Left  bool
	His                              bool // A has started it again themselves since it stopped, or paused it themselves
	Budget, AtOnce                   bool // a project's budget asked it, and by pausing it
	Hand                             bool // and A has asked by hand since
	Asked, Told, Stopped             time.Time
	Enter                            time.Time // when A last pressed it there
	Does, Git, Mid                   string
	Cant                             string // why another agent couldn't be told
	Agent                            bool   // it's an agent other than Claude
	Files                            int

	sent protocol.FinishRow // what the windows were last sent
}

// waiting reports whether r is a note that nothing has given yet.
func (r *finishRow) waiting() bool { return r.Quiet && r.Told.IsZero() }

// reach is how long after it was asked r can still be told.
func (r *finishRow) reach() time.Duration {
	if r.Agent {
		return finishAgentReach
	}
	return finishReach
}

func (r *finishRow) info() protocol.FinishRow {
	unix := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return t.Unix()
	}
	return protocol.FinishRow{Tab: r.Tab, Name: r.Name, Project: r.Project, Asked: unix(r.Asked), Until: r.Asked.Add(finishTime).Unix(),
		Told: unix(r.Told), Stopped: unix(r.Stopped), Does: r.Does, Git: r.Git, Files: r.Files, Mid: r.Mid, Cant: r.Cant}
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
	if does == protocol.FinishPaused && r.Budget && !r.AtOnce {
		r.His = true // with esc
	}
	if r.Told.IsZero() && (does == protocol.FinishPaused || does == protocol.FinishError) {
		r.CutOff = true
	}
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

// finishDoes is what the agent of r is doing, as a row has it. held is
// finishRow.Held.
func finishDoes(r store.TabRecord, held bool) string {
	c := r.Claude
	if r.Kind == agentKind {
		c = doing(r)
	}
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
// been today, or that had stopped and were started again. agents has other
// agents than Claude as well. f.mu must be held.
func (s *Server) toFinish(now time.Time, agents bool) []*Tab {
	return s.tabsWhere(func(r store.TabRecord) bool {
		row := s.finish.row(r.ID)
		return (finishBusy(r) || agents && agentBusy(r)) && (row == nil || row.waiting() || !row.Stopped.IsZero() || row.info().Old(now))
	})
}

// finishUp asks every working session to finish up and stop, and says how many
// that was. Those asked already keep the time they were given.
func (s *Server) finishUp() int { return len(s.finishAsk(nil, false)) }

// finishAsk is finishUp for the projects that in is true of, nil for every
// session, and gives the tabs asked. With atOnce they're only put on the page:
// they're to be paused, not told (see budget.go), and one with a question up is
// left out. A budget is of the Claude plan, so in leaves other agents be.
func (s *Server) finishAsk(in func(project string) bool, atOnce bool) []string {
	now := s.now()
	var tabs []*Tab
	if atOnce { // those told to finish up already too
		tabs = slices.DeleteFunc(s.tabsWhere(func(r store.TabRecord) bool {
			return ofProject(in, r) && finishBusy(r) && finishDoes(r, false) == protocol.FinishWorking
		}), asking)
	}
	f := &s.finish
	f.mu.Lock()
	f.sweep(now)
	if !atOnce {
		tabs = slices.DeleteFunc(s.toFinish(now, in == nil), func(t *Tab) bool { return !ofProject(in, t.Record) })
	}
	if in == nil { // so a raised budget no longer starts them
		f.free, f.missed = nil, s.unaskable()
		for _, r := range f.rows {
			r.Hand = true
		}
	}
	for tab := range f.soon { // it's idle, so it isn't asked, and mustn't start now
		if r, ok := s.tabs.listedRecord(tab); !ok || in == nil || ofProject(in, r) {
			delete(f.soon, tab)
		}
	}
	if len(tabs) == 0 {
		f.mu.Unlock()
		s.finishSave()
		return nil
	}
	// One from another day stays while its tab does, so it can still be let
	// carry on.
	f.drop(func(r *finishRow) bool { return r.info().Old(now) && r.Does == protocol.FinishClosed })
	ask := func(r store.TabRecord, quiet bool) {
		// One A asked by hand and that hasn't stopped yet stays theirs.
		old := f.row(r.ID)
		his := old != nil && !old.Budget && !old.Quiet && old.Stopped.IsZero()
		hand := old != nil && old.Hand && old.Stopped.IsZero()
		f.drop(func(o *finishRow) bool { return o.Tab == r.ID })
		f.rows = append(f.rows, &finishRow{Tab: r.ID, Session: currentSession(r), Name: claude.OneLine(r.Name), Project: r.ProjectID, Cwd: r.Cwd,
			Main: mainAgent(r, s.mainOf), Quiet: quiet, Budget: in != nil && !his, AtOnce: atOnce, Hand: hand, Asked: now, Does: finishDoes(r, false)})
		if r.Kind == agentKind {
			f.row(r.ID).Agent = true
			f.row(r.ID).Session = "" // InOut may not know it, or only later
		}
		delete(f.on, r.ID)
		delete(f.soon, r.ID)
	}
	var ids []string
	for _, t := range tabs {
		ask(t.Record, false)
		ids = append(ids, t.Record.ID)
		if atOnce {
			r := f.row(t.Record.ID)
			r.Told, r.Left = now, true // nothing to say to it, or to keep
		}
	}
	for _, t := range s.tabs.List() {
		if r := t.Record; !atOnce && ofProject(in, r) && r.Kind != agentKind && r.Claude != nil && mainAgent(r, s.mainOf) && (f.row(r.ID) == nil || f.row(r.ID).His) {
			ask(r, true)
		}
	}
	f.mu.Unlock()
	if atOnce {
		s.finishAgain() // one may have stopped since it was picked
	} else {
		s.finishNews()
		s.finishTypeRested(ids) // one may have stopped since it was picked
	}
	return ids
}

// sweep takes away what can no longer be told. f.mu must be held.
func (f *finishing) sweep(now time.Time) {
	f.drop(func(r *finishRow) bool {
		late := now.Sub(r.Asked)
		return r.Told.IsZero() && !r.CutOff && (late > r.reach() || r.Quiet && late > finishTime)
	})
}

// withFinish is texts, for the answer to hook event, and what finishTell adds.
// told says it added something, which the hook is to say it printed.
func (s *Server) withFinish(texts []string, tab, session, event string) (with []string, told bool) {
	text := s.finishTell(tab, session, event)
	if text = s.spend.Text(spend.FinishUp, text, ""); text != "" {
		return append(texts, text), true
	}
	return texts, false
}

// finishGive notes that a hook in tab is on its way with g, and takes it back
// if the hook doesn't say it got there. f.mu must be held.
func (s *Server) finishGive(tab string, g *finishGiving) {
	f := &s.finish
	if f.giving == nil {
		f.giving = map[string]*finishGiving{}
	}
	f.giving[tab] = g
	wait := time.NewTimer(hookGives)
	go func() {
		defer wait.Stop()
		select {
		case <-s.done:
		case <-wait.C:
			s.finishLost(tab, g)
		}
	}()
}

// finishGiven is told by tab's hook that it has printed what it was handed.
func (s *Server) finishGiven(tab string) {
	f := &s.finish
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.giving, tab)
}

// finishTakeBack has what g was still be told, and reports whether there's
// anyone to tell. f.mu must be held.
func (s *Server) finishTakeBack(tab string, g *finishGiving) bool {
	f := &s.finish
	r := f.row(tab)
	switch {
	case g.row == nil && r == nil:
		if f.on == nil {
			f.on = map[string]string{}
		}
		f.on[tab] = g.of
	case g.row != nil && r == g.row:
		r.Told = time.Time{}
	default:
		return false
	}
	return true
}

// finishLost takes back g, which tab's hook never said it printed, so the next
// one is handed it again.
func (s *Server) finishLost(tab string, g *finishGiving) {
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	if f.giving[tab] != g {
		f.mu.Unlock()
		return
	}
	delete(f.giving, tab)
	look := false
	if s.finishTakeBack(tab, g) && g.row != nil {
		r := g.row
		if g.atStop {
			r.Held = false // nothing kept it going, so it has stopped
			if rec, ok := s.tabs.listedRecord(tab); ok {
				_, look = r.goes(finishDoes(rec, false), now)
			}
		}
		if (g.atStop || !r.Stopped.IsZero()) && !r.Quiet {
			r.CutOff = true // so what the user asks next isn't answered with it
		}
	}
	f.mu.Unlock()
	if look {
		go s.finishLook(tab)
	}
	s.finishNews()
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
	// Claude waits for a turn's hooks before the one for its stop, so what one
	// of them hasn't said it printed is lost, and this is the last chance.
	if g := f.giving[tab]; g != nil && event == "Stop" {
		delete(f.giving, tab)
		s.finishTakeBack(tab, g)
	}
	if of, ok := f.on[tab]; ok {
		delete(f.on, tab)
		delete(f.soon, tab)
		s.finishSave()
		if of == "" || of == session {
			s.finishGive(tab, &finishGiving{of: of, atStop: event == "Stop"})
			return finishUndoText
		}
	}
	r := f.row(tab)
	if r == nil || !r.Told.IsZero() || r.Session != "" && r.Session != session || r.CutOff {
		return ""
	}
	late := now.Sub(r.Asked)
	if late > finishReach || r.Quiet && (event != "UserPromptSubmit" || late > finishTime) {
		return ""
	}
	r.Told = now
	s.finishGive(tab, &finishGiving{row: r, atStop: event == "Stop"})
	switch {
	case r.Quiet:
		return finishQuietText
	case r.Main:
		return finishText + "\n\n" + finishMainText + leftDir(r.Project)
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
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	r := f.row(tab)
	rec, ok := s.tabs.listedRecord(tab) // with f.mu held, so an older state never lands last
	if r == nil || !ok || r.waiting() {
		f.mu.Unlock()
		return
	}
	if e.Cwd != "" {
		r.Cwd = e.Cwd
	}
	if g := f.giving[tab]; g != nil && g.atStop && (e.Name == "PreToolUse" || e.Name == "PostToolUse") {
		delete(f.giving, tab) // it went on after its stop, so it did get there
	}
	if e.Name == "Stop" {
		r.Held = kept
	} else if rec.Claude != nil && rec.Claude.State == claude.Working && !rec.Claude.TurnOver() {
		r.Held = false
	}
	if e.Name == "Stop" && !kept && e.Reply != "" && !r.Told.IsZero() && !r.Quiet && !r.Left && now.Sub(r.Asked) <= finishReach {
		r.Left = true
		cwd := r.Cwd
		s.finishLeft.Go(func() { keepLeft(rec, cwd, e.Reply, now) })
	}
	if e.Name == "UserPromptSubmit" && !r.Stopped.IsZero() && r.Enter.After(r.Stopped) {
		r.His = true // and not a prompt InOut typed, as for a session's report
	}
	news, look := r.goes(r.doing(rec), now)
	if other := currentSession(rec); r.Session != "" && other != "" && other != r.Session || r.CutOff && !r.info().Over() {
		f.drop(func(o *finishRow) bool { return o == r })
		news, look = true, false
	}
	news = news || r.sent != r.info() // it was told, say
	f.mu.Unlock()
	if look {
		go s.finishLook(tab)
	}
	if news {
		s.finishNews()
	}
}

// finishEnter is told that A pressed enter in tab.
func (s *Server) finishEnter(tab string) {
	f, saves := &s.finish, false
	defer func() {
		if saves {
			s.finishSave()
		}
	}()
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.row(tab); r != nil {
		r.Enter = time.Now()
	}
	if _, on := f.on[tab]; on {
		// Another agent can only be told to carry on in a turn of its own, after
		// what they have just sent it. A Claude is told along with that.
		if t := s.tabs.Get(tab); t != nil && t.Record.Kind == agentKind && (t.Record.Said == nil || t.Record.Said.State != claude.NeedsYou) {
			delete(f.on, tab)
			saves = true
		}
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
	var look, all []string
	for _, r := range f.rows {
		if r.waiting() {
			continue
		}
		does := protocol.FinishClosed
		if rec, ok := s.tabs.listedRecord(r.Tab); ok {
			does, all = r.doing(rec), append(all, r.Tab)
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
	s.finishTypeRested(all)
}

// stopsNow reports whether the user has asked project's sessions to stop and
// they haven't been let carry on, so nothing should wake one by itself. It reads
// no file, and takes f.mu.
func (s *Server) stopsNow(project string) bool {
	if project != "" && s.budgetStopped(project) {
		return true // though none of its sessions may have been working
	}
	now := s.now()
	f := &s.finish
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.free[project] && slices.ContainsFunc(f.rows, func(r *finishRow) bool { return r.holds(project, now) })
}

// stopHolds reports whether p mustn't wake r, as r or its project was asked to
// stop: a report to a main agent would start a turn there, and then the next
// piece of work. The user's own post does wake it, and r's next prompt brings
// the others. It's narrower than stopsNow, as posts are how sessions work
// together: one stopped session that's never started again mustn't keep them
// from every other. pf.mu may be held, and f.mu not.
func (s *Server) stopHolds(r store.TabRecord, p work.Post) bool {
	if r.ProjectID == "" || p.From.Tab == "" && p.From.Key == "A" {
		return false
	}
	stoppedAt, budget := s.budgetStoppedAt(r.ProjectID)
	now := s.now()
	ended := finishedAt(r, s.wakeFactsOf(r.ID))
	f := &s.finish
	f.mu.Lock()
	defer f.mu.Unlock()
	if row := f.row(r.ID); row != nil && !row.Quiet && !row.His {
		return budget || !f.free[r.ProjectID] && row.holds(r.ProjectID, now)
	}
	// One that wasn't working when its project was asked, as a main agent often
	// isn't, waits until a turn has ended there since: the user started it, as
	// no post does. A budget is of the Claude plan, so it leaves other agents be.
	if budget && r.Kind != agentKind && !ended.After(stoppedAt) {
		return true
	}
	if f.free[r.ProjectID] {
		return false
	}
	return slices.ContainsFunc(f.rows, func(o *finishRow) bool {
		return o.Project == r.ProjectID && o.holds(r.ProjectID, now) && !ended.After(o.Asked)
	})
}

// holds is stopsNow for one row. Asked by hand, it's every project that stops,
// and its own once a budget had. What a budget alone asked is budgetStopped's to
// say, as that ends with its week.
// One that has closed, that A started again themselves, or that was never told and
// now won't be, no longer holds the others.
func (r *finishRow) holds(project string, now time.Time) bool {
	return (!r.Budget || r.Hand && r.Project == project) && !r.waiting() && !r.His && r.Does != protocol.FinishClosed && (!r.Told.IsZero() || r.CutOff || now.Sub(r.Asked) <= r.reach())
}

// finishUndo lets every session that was asked carry on, and says how that
// went. One that has stopped is typed into, and the rest are told by their next
// hook. One that was never told isn't now.
func (s *Server) finishUndo() string { return s.finishLet(nil) }

// finishLet is finishUndo for the sessions that a budget asked in the projects
// that in is true of. nil is every session, whoever asked it.
func (s *Server) finishLet(in func(project string) bool) string {
	s.liftBudgets(in)
	if in == nil {
		s.finish.mu.Lock()
		s.finish.free = nil
		s.finish.mu.Unlock()
	}
	went := s.finishStart(func(r *finishRow) bool { return in == nil || r.Budget && !r.Hand && !r.His && in(r.Project) })
	switch {
	case went.asked == 0:
		return "No session has been asked to finish up"
	case len(went.tabs) == 0 && went.going == 0 && went.soon == 0 && went.back > 0:
		return plural(went.back, "session") + " still opening, to carry on with your next prompt there"
	case len(went.tabs) == 0 && went.going == 0 && went.soon == 0:
		return "None had been told to stop yet, so they go on as they were"
	}
	return s.saidStarted(went)
}

// saidStarted says how starting those of went again went. There must be some.
func (s *Server) saidStarted(went finishStarted) string {
	var said []string
	if len(went.tabs) > 0 {
		said = append(said, s.saidCarriedOn(went.tabs, went.errs))
	}
	count := func(n int, does string) {
		switch {
		case n > 0 && len(said) == 0:
			said = append(said, plural(n, "session")+does)
		case n > 0:
			said = append(said, fmt.Sprint(n)+does)
		}
	}
	count(went.going, " still working, and told to carry on")
	count(went.soon, " to carry on once InOut has checked for a turn under way")
	return strings.Join(said, ". ")
}

// finishStarted is what finishStart did: of the asked it was for, tabs were
// typed into, errs being why not for each, going are told by their next hook,
// back are still being opened, and soon are typed into once InOut can tell that
// they're idle. asks is those of going with a question up.
type finishStarted struct {
	asked, going, back, soon int
	asks                     []store.TabRecord
	tabs                     []*Tab
	errs                     []error
}

// starts reports whether letting r carry on types into its session, which rec
// is, and not only tells it at its next hook. It must have been told to stop.
func (r *finishRow) starts(rec store.TabRecord) bool {
	return !r.Quiet && !r.Held && (finishRests(rec) || rec.Kind == agentKind && settled(rec.Said))
}

// finishStart lets the rows that pick is true of carry on, and leaves budgets
// alone. pick is called with f.mu held.
func (s *Server) finishStart(pick func(*finishRow) bool) (went finishStarted) {
	f := &s.finish
	f.mu.Lock()
	var rows, others []*finishRow
	for _, r := range f.rows {
		if pick(r) {
			rows = append(rows, r)
		} else {
			others = append(others, r)
		}
	}
	f.rows = others
	if f.on == nil {
		f.on = map[string]string{}
	}
	for tab := range f.on {
		if _, ok := s.tabs.listedRecord(tab); !ok {
			delete(f.on, tab)
			delete(f.soon, tab)
		}
	}
	went.asked = len(rows)
	var stopped []*Tab
	for _, r := range rows {
		rec, ok := s.tabs.listedRecord(r.Tab)
		if r.Told.IsZero() || !ok || r.Session != "" && currentSession(rec) != r.Session {
			continue
		}
		t := s.tabs.Get(r.Tab)
		if t == nil { // InOut has just started, and is still opening it
			f.on[r.Tab] = r.Session
			went.back++
			continue
		}
		if r.starts(rec) {
			stopped = append(stopped, t)
			continue
		}
		f.on[r.Tab] = r.Session
		if !r.Quiet {
			went.going++
			if finishDoes(rec, r.Held) == protocol.FinishNeedsYou {
				went.asks = append(went.asks, rec)
			}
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
	var again []string
	for i, t := range stopped {
		if errs[i] != nil && t.Record.Kind != agentKind { // then with whatever A sends it next
			f.on[t.Record.ID] = currentSession(t.Record)
		}
		if errors.Is(errs[i], errNotKnownIdle) {
			f.typeSoon(t.Record.ID)
			again = append(again, t.Record.ID)
			went.soon++
			continue
		}
		went.tabs, went.errs = append(went.tabs, t), append(went.errs, errs[i])
	}
	f.mu.Unlock()
	for _, id := range again { // it may have been found as this went on
		if t := s.tabs.Get(id); t != nil && !mayBeBusy(t.Record) {
			go s.carrySoon(id)
		}
	}
	s.finishNews()
	return went
}

// typeSoon has tab, which is in f.on, typed into once it's known to be idle.
// f.mu must be held.
func (f *finishing) typeSoon(tab string) {
	if f.soon == nil {
		f.soon = map[string]bool{}
	}
	f.soon[tab] = true
}

// carrySoon has the session in tab carry on, now that it's known to be idle,
// if it was to be and couldn't be typed into before. Leave to spend that turn
// was had when it was to carry on.
func (s *Server) carrySoon(tab string) {
	t := s.tabs.Get(tab)
	f := &s.finish
	f.mu.Lock()
	of, on := f.on[tab]
	if !f.soon[tab] || t == nil {
		f.mu.Unlock()
		return
	}
	delete(f.soon, tab)
	if !on || of != "" && of != currentSession(t.Record) {
		f.mu.Unlock()
		return
	}
	delete(f.on, tab) // or the prompt's own hook would tell it as well
	f.mu.Unlock()
	if err := s.typeCarryOn(t, finishRests); err != nil {
		f.mu.Lock()
		if f.row(tab) == nil { // not asked to stop again meanwhile
			f.on[tab] = of
			if errors.Is(err, errNotKnownIdle) {
				f.typeSoon(tab)
			}
		}
		f.mu.Unlock()
	}
	s.finishSave()
}

// finishRests reports whether r's Claude does nothing until it's typed into:
// it finished its turn, A pressed esc, or an error stopped it.
func finishRests(r store.TabRecord) bool {
	if r.Claude == nil {
		return false
	}
	switch finishDoes(r, false) {
	case protocol.FinishStopped, protocol.FinishBackground, protocol.FinishError, protocol.FinishPaused:
		return true
	}
	return false
}

// carryOnFinished starts t again, waking it first if it's asleep.
func (s *Server) carryOnFinished(t *Tab) error {
	if t.Record.Kind == agentKind {
		if err := s.typeToAgent(t.Record.ID, s.spend.Text(spend.FinishUp, carryOnText, ""), nil); err != nil {
			return fmt.Errorf("couldn't be told: %w", err)
		}
		return nil
	}
	if !t.Record.Asleep {
		return s.typeCarryOn(t, finishRests)
	}
	id := t.Record.ID
	if s.asksWhere(id) {
		return s.whyAsleep(id) // theirs to open first
	}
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
		r.sent = r.info()
		m.Finish.Rows = append(m.Finish.Rows, r.sent)
	}
	if m.Finish != nil {
		m.Finish.Missed = s.missedNow()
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

// sendFinishTo sends window c, which has just connected, how it's going: with
// no rows too, as it may have some from before.
func (s *Server) sendFinishTo(c *client) {
	s.finish.sending.Lock() // so nothing newer goes first
	defer s.finish.sending.Unlock()
	c.send(s.finishMessage())
}

// savedFinishing is finishing in its file.
type savedFinishing struct {
	Rows []*finishRow      `json:"rows,omitempty"`
	On   map[string]string `json:"on,omitempty"`
	Free map[string]bool   `json:"free,omitempty"`

	Missed []protocol.FinishMissed `json:"missed,omitempty"`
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
		b, err := json.Marshal(savedFinishing{f.rows, f.on, f.free, f.missed})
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
	for _, r := range saved.Rows {
		// The turn it was typed to start has begun, or never will: it says.
		r.Held = r.Held && !r.Agent
	}
	s.finish.mu.Lock()
	s.finish.rows, s.finish.on, s.finish.free, s.finish.missed = saved.Rows, saved.On, saved.Free, saved.Missed
	s.finish.mu.Unlock()
}

// finishUp does it for a window. The page says how it goes.
func (c *client) finishUp() {
	if c.srv.finishUp() == 0 {
		text := "No session is working that hasn't been asked"
		c.srv.finish.mu.Lock()
		missed := saidMissed(c.srv.missedNow())
		c.srv.finish.mu.Unlock()
		if missed != "" {
			text += ". " + missed
		}
		c.send(protocol.Message{Type: protocol.TypeInfo, Text: text})
	}
}

// finishUndo does it for a window and tells it how that went.
func (c *client) finishUndo() {
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: c.srv.finishUndo()})
}
