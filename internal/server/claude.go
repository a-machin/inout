package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
)

// claudeCheckEvery is how often the server checks that each tab's Claude
// still runs, while any tab has one.
const claudeCheckEvery = 5 * time.Second

// contextEvery is the least time between two reads of one tab's transcript
// for the context figure after PostToolUse events (a Stop always reads).
const contextEvery = 5 * time.Second

// carryOnAt is when, after a Ctrl+Z in a tab with no shell, the server
// continues the tab's program. A var so tests can shorten it.
var carryOnAt = []time.Duration{200 * time.Millisecond, time.Second, 3 * time.Second, 8 * time.Second}

// carriedOn is what the strip says when it has.
const carriedOn = "Ctrl+Z can't pause this tab, so it was carried on"

// hookArgs is what `inout hook` sends with the hook op: the pid of the
// Claude that ran the hook, and the event.
type hookArgs struct {
	PID   int          `json:"pid"`
	Event claude.Event `json:"event"`
}

// hookAnswer is what the hook op answers: whether the tab took the hook,
// and any text plugins have queued for its Claude. Context is added to
// Claude's context; Block, on a Stop, keeps Claude going with that as the
// reason.
type hookAnswer struct {
	Taken   bool   `json:"taken"`
	Context string `json:"context,omitempty"`
	// Own is the user's own words in Context or Block, which go as they are.
	Own   []string `json:"own,omitempty"`
	Block string   `json:"block,omitempty"`
	// Waits is the waits whose ends are in there: the hook says once it has
	// printed them, with the waits-given op.
	Waits []string `json:"waits,omitempty"`
	// Finish says Finish up and stop is in there, to finish or to carry on: the
	// hook says once it has printed it, with the finish-given op.
	Finish bool `json:"finish,omitempty"`
	// Rules says the plugins' instructions are in there: the hook says once it
	// has printed them, with the rules-given op.
	Rules bool `json:"rules,omitempty"`
	// Stopped says it's in there that the user stopped the Claude's command:
	// the hook says once it has printed it, with the stopped-given op.
	Stopped bool `json:"stopped,omitempty"`
}

// hookReturnWait is how long a hook waits for its tab to be brought back
// after a restart. It's less than the second `inout hook` waits, or text
// queued for its Claude would be handed to a hook that has gone.
const hookReturnWait = 800 * time.Millisecond

// registerClaudeCalls adds the ops Claude's hooks use.
func (s *Server) registerClaudeCalls() {
	s.calls["stopped-given"] = func(caller string, _ json.RawMessage) (any, error) {
		s.stoppedGiven(caller)
		return "ok", nil
	}
	s.calls["finish-given"] = func(caller string, _ json.RawMessage) (any, error) {
		s.finishGiven(caller)
		return "ok", nil
	}
	s.calls["hook"] = func(caller string, raw json.RawMessage) (any, error) {
		var a hookArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if caller == "" {
			return nil, errors.New("a hook has to come from an InOut tab")
		}
		for until := time.Now().Add(hookReturnWait); s.tabs.isReturning(caller) && time.Now().Before(until); {
			time.Sleep(10 * time.Millisecond)
		}
		if a.Event.Name == "PostToolUse" || a.Event.Name == "PostToolUseFailure" {
			go s.noteRuns() // a command the tool has left in the background still has its shell
		}
		cleanInChat(&a.Event)
		if !s.tabs.Hook(caller, a.PID, a.Event) {
			return hookAnswer{}, nil
		}
		ans := s.handOver(caller, a.Event)
		if a.Event.InChat != nil {
			go s.askedInChat(caller, a.Event)
		}
		if note := s.spend.Text(spend.SamePlace, s.same.hook(caller, a.Event), ""); note != "" {
			ans.Context = strings.TrimPrefix(ans.Context+"\n\n"+note, "\n\n")
		}
		s.boxAnswered(caller, a.Event)
		if s.writesTour(caller) {
			// It's told with what comes after the tour.
		} else if note := s.stoppedFor(caller, a.Event); note != "" {
			ans.Context, ans.Stopped = strings.TrimPrefix(ans.Context+"\n\n"+note, "\n\n"), true
		}
		if note := s.points(caller, a.Event, ans.Block != ""); note != "" {
			ans.Context = strings.TrimPrefix(ans.Context+"\n\n"+note, "\n\n")
		}
		return ans, nil
	}
	s.calls["look"] = func(caller string, raw json.RawMessage) (any, error) {
		var a lookArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if caller == "" {
			return nil, errors.New("a look has to come from an InOut tab")
		}
		line := claude.FlagLine(a.Text)
		if line == "" {
			return s.clearFlag(caller, caller)
		}
		return s.lookStuck(caller, line, false)
	}
	s.calls["offer"] = func(caller string, raw json.RawMessage) (any, error) {
		var a offerArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if caller == "" {
			return nil, errors.New("an offer has to come from an InOut tab")
		}
		path, ok := paths.RegularFile(a.Path)
		if !ok {
			return nil, errors.New("no file at " + a.Path)
		}
		return s.offer(caller, path, max(a.Line, 0))
	}
	s.calls["offer-result"] = func(_ string, raw json.RawMessage) (any, error) {
		var a struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		f, ok := s.tabs.found(a.ID)
		if !ok {
			return nil, errors.New("no such offer")
		}
		return f.Picked, nil
	}
}

// claudeOwner is what decides whose hooks a tab takes: the program the tab
// runs, whether it was started as claude, and the Claude recorded in it.
type claudeOwner struct {
	program  int
	asClaude bool
	recorded int
	other    bool // another agent's tab: a Claude it runs isn't the tab's
	// apart has the programs the user said are in the tab, such as the shell
	// in a tmux pane.
	apart *apart
	tab   string
}

// ownerLocked is e's claudeOwner. ts.mu must be held.
func (ts *Tabs) ownerLocked(e *entry) claudeOwner {
	o := claudeOwner{program: e.tab.Term.ProgramPID(), asClaude: startedAsClaude(e.tab.Record.Argv), other: e.tab.Record.Kind == agentKind,
		apart: ts.apart, tab: e.tab.Record.ID}
	if c := e.tab.Record.Claude; c != nil {
		o.recorded = c.PID
	}
	return o
}

// startedAsClaude reports whether argv runs claude itself.
func startedAsClaude(argv []string) bool {
	return len(argv) > 0 && filepath.Base(argv[0]) == "claude"
}

// startedIn reports whether pid is a Claude started directly in the tab: the
// tab's program, or, in a tab not started as claude, a child of it (a claude
// typed in a shell). A claude -p that Claude runs is further down, so isn't.
// A program the user said is in the tab counts as the tab's program does.
func (o claudeOwner) startedIn(pid int) bool { return o.startedInBy(pid, proc.Parent) }

// startedInBy is startedIn, asking parentOf for a process's parent.
func (o claudeOwner) startedInBy(pid int, parentOf func(int) int) bool {
	if o.other || pid <= 0 || o.program == 0 || !proc.Alive(pid) {
		return false
	}
	if pid == o.program {
		return true // whatever started it: every tab's Claude is asked about every few seconds
	}
	parent := parentOf(pid)
	return !o.asClaude && parent == o.program ||
		o.tab != "" && (o.apart.tab(pid) == o.tab || o.apart.tab(parent) == o.tab)
}

// takes reports whether the tab takes a hook from pid: one started in it,
// unless another Claude recorded in it is still started in it.
func (o claudeOwner) takes(pid int) bool {
	if !o.startedIn(pid) {
		return false
	}
	return o.recorded == 0 || o.recorded == pid || !o.startedIn(o.recorded)
}

// Hook applies a hook event from the Claude with pid to tab tabID. It
// reports false, changing nothing, when the tab doesn't take it: no such
// tab, or pid isn't the Claude started directly in it.
func (ts *Tabs) Hook(tabID string, pid int, e claude.Event) bool {
	// Whose hook it is is worked out with ts.mu released (it asks the
	// kernel about processes), then checked again under it.
	for range 3 {
		ts.mu.Lock()
		en := ts.tabs[tabID]
		if en == nil {
			ts.mu.Unlock()
			return false
		}
		o := ts.ownerLocked(en)
		tm := en.tab.Term
		ts.mu.Unlock()
		if !o.takes(pid) {
			return false
		}
		// A prompt's line is read from the terminal the Claude prints into:
		// this tab's, or the float's for a Claude in a float.
		line, dropped := -1, 0
		if e.Name == "UserPromptSubmit" && tm != nil {
			line, dropped = tm.CursorLine(), tm.Dropped()
		}
		ts.mu.Lock()
		if en = ts.tabs[tabID]; en == nil {
			ts.mu.Unlock()
			return false
		}
		if ts.ownerLocked(en) != o || en.tab.Term != tm {
			ts.mu.Unlock()
			continue // the tab changed meanwhile (or got a new terminal): ask again
		}
		now := time.Now()
		was := claudeState(en.tab.Record)
		session := en.tab.Record.ClaudeSession
		if e.Name == "UserPromptSubmit" {
			en.promptedAt = now
			e.Own = en.ownLocked(e.Prompt)
		}
		kind, before := en.tab.Record.Kind, en.tab.Record.Ended
		changed, effect := applyHook(&en.tab.Record, pid, e, now)
		if r := &en.tab.Record; kind != "claude" && r.Kind == "claude" {
			r.Ended = nil
			switch {
			case before != nil && before.PID == pid: // it never ended, so nobody has started one
				r.Sent, r.SentBy = before.Sent, before.SentBy
			case r.Sent && r.SentBy == r.ID: // started by what the last one left, so placed as that was
			case r.Sent && r.SentBy != "":
				r.Placed = placedAfter(r.Placed, ts.placingLocked(r.SentBy)) // an agent that types claude in a shell has started that session
			case kind != "shell" || r.Sent || r.OpenedFor != "" || r.Placed.ByUser() || r.Placed != nil && r.Placed.How == store.PlacedMoved:
			default:
				r.Placed = placedAfter(r.Placed, placedBy("")) // the user typed this one
			}
		}
		if e.Name == "SessionStart" && e.Source == "resume" && en.tab.Record.StartNote != "" {
			en.tab.Record.StartNote, changed = "", true // the hook gives it (see launchOnce)
		}
		if r := &en.tab.Record; effect.Ended && pid == o.program && r.Key == "main" && e.Reason == "prompt_input_exit" {
			// /exit in a project's main agent closes its tab: kept, so that
			// reopening it is the project's harness again, not a shell.
			r.Resume = cmp.Or(e.SessionID, session)
		}
		en.claudeEnd = nil
		if effect.Ended {
			en.claudeEnd = &claudeEnd{how: sessionEnded(e.Reason), byUser: effect.EndedByUser, program: pid == o.program}
		}
		if c := en.tab.Record.Claude; c != nil && line >= 0 && !effect.Ended {
			c.Prompts = keepPrompt(c.Prompts, line, dropped)
			changed = true
		}
		after := cloneRecord(en.tab.Record)
		watch := en.tab.Record.Claude != nil
		read, reading := contextRead{}, false
		if c := en.tab.Record.Claude; c != nil && c.Transcript != "" && !en.readingContext &&
			(e.Name == "Stop" || (e.Name == "PostToolUse" && now.Sub(en.contextAt) >= contextEvery)) {
			read, reading = contextRead{tabID, pid, c.Transcript, c.Model}, true
			en.readingContext, en.contextAt = true, now
		}
		ts.mu.Unlock()
		if reading {
			go ts.readContext(read, en)
		}
		// The decisions plugin has just written the session's record.
		if e.Name == "PostToolUse" && strings.HasSuffix(e.ToolName, "decisions_session") {
			go ts.refreshFacts(tabID, true)
		}
		if effect.Ended {
			ts.claudeWent(tabID)
		}
		if changed {
			ts.events.push(Event{EventChanged, tabID})
			ts.markDirty()
		}
		if e.Name == "SessionStart" {
			ts.claudeUp(tabID)
		}
		e.Closing, e.Answered, e.Asked, e.Tour = effect.Closing, effect.Answered, effect.Asked, effect.Tour
		ts.tellHook(tabID, e, after, was)
		switch {
		case effect.Became == claude.NeedsYou:
			ts.tell(tabID, newsNeedsYou, after)
		case effect.Became == claude.Done && after.Claude.Pending != "":
			// Whether it has finished or needs A isn't known yet (see askedInChat).
		case effect.Became == claude.Done:
			ts.tell(tabID, newsDone, after)
		case effect.Became == claude.Error:
			ts.tell(tabID, newsFailed, after)
		case effect.Ended && !effect.EndedByUser:
			ts.tell(tabID, newsStopped, after)
		case e.Name == "UserPromptSubmit" && !e.Closing:
			ts.tell(tabID, newsGoesOn, after)
		}
		if watch {
			ts.checkClaudes()
		}
		return true
	}
	return false
}

// promptsKept is how many prompt lines a tab's Claude keeps.
const promptsKept = 200

// keepPrompt is prompts with line added: lines that have dropped off the top
// of the history (below dropped) go, so a jump never lands on a row that is
// now some other line, and only the last promptsKept stay. It is a new
// slice: Get hands out records that share the old one.
func keepPrompt(prompts []int, line, dropped int) []int {
	out := make([]int, 0, len(prompts)+1)
	for _, p := range prompts {
		if p >= dropped && p < line {
			out = append(out, p)
		}
	}
	out = append(out, line)
	return out[max(len(out)-promptsKept, 0):]
}

// contextRead is one read of a tab's transcript: whose it is, and the
// session's model.
type contextRead struct {
	tab        string
	pid        int
	transcript string
	model      string
}

// readContext puts the context figure from r's transcript into the tab's
// Claude. It reads with ts.mu released (the file can be big or slow), and
// keeps the last figure when there is nothing usable to read.
func (ts *Tabs) readContext(r contextRead, en *entry) {
	c, ok := claude.ReadContext(readers.Claude(ts.homeOfClaude()), r.transcript, r.model, ts.cfg().ContextWindows)
	ts.mu.Lock()
	en.readingContext = false
	ts.mu.Unlock()
	if !ok {
		return
	}
	ts.update(r.tab, func(rec *store.TabRecord) bool {
		s := rec.Claude
		if s == nil || s.PID != r.pid || s.Transcript != r.transcript || s.Context == c {
			return false
		}
		// Copied, not changed in place: Get hands out the pointer.
		next := *s
		next.Context = c
		rec.Claude = &next
		return true
	})
}

// applyHook puts the event from the Claude with pid into r, reporting
// whether r changed and what the event did.
func applyHook(r *store.TabRecord, pid int, e claude.Event, now time.Time) (bool, claude.Effect) {
	before := cloneRecord(*r)
	var s claude.Session
	adopting := r.Claude == nil || r.Claude.PID != pid
	// PID 0 is a Claude brought back after its program was lost: the one now
	// starting resumes it, so what it was about (its last prompt, look line)
	// carries on. Any other new pid is a new Claude.
	if r.Claude != nil && (!adopting || r.Claude.PID == 0) {
		s = *r.Claude
		s.Prompts = slices.Clone(s.Prompts)
	}
	s, effect := claude.Apply(s, e, now)
	s.PID = pid
	if e.Name == "SessionStart" && (e.Source == "clear" || !adopting && e.Source == "resume") || e.Name == "SessionEnd" && (e.Reason == "clear" || e.Reason == "resume") {
		r.SwitchedPID, r.SwitchedHere = pid, pid
	}
	if effect.Ended {
		endClaude(r, s.ID, effect.EndedByUser)
		return !reflect.DeepEqual(before, *r), effect
	}
	if r.Kind != "claude" && r.Agent != nil {
		// It was typed in the shell an agent's tab came back as, so it isn't
		// that agent, nor in its role when that was another's.
		if !isClaude(r.Agent.Agent) {
			r.Role = ""
		}
		r.Agent = nil
	}
	r.Claude = &s
	r.Kind = "claude"
	r.Said = nil // its hooks say it better
	r.Resume = ""
	if s.ID != "" {
		r.ClaudeSession = s.ID
	}
	// claude --resume has to run where the session was started. A tab that
	// missed its SessionStart learns the folder from the next event.
	if (e.Name == "SessionStart" || adopting) && e.Cwd != "" {
		if cwd, err := filepath.EvalSymlinks(e.Cwd); err == nil {
			r.Cwd = cwd
		}
	}
	return !reflect.DeepEqual(before, *r), effect
}

// endClaude makes r a shell tab again after its Claude (session id) ended:
// one A didn't end is resumed by the next restore.
func endClaude(r *store.TabRecord, id string, byUser bool) {
	sentBy := r.SentBy
	if r.Claude != nil && r.Claude.PID > 0 {
		r.Ended = &store.EndedClaude{PID: r.Claude.PID, Sent: r.Sent, SentBy: r.SentBy}
	}
	r.Kind = "shell"
	r.Claude = nil
	r.ClaudeSession = ""
	r.Resume = ""
	if !byUser {
		r.Resume = id
	}
	// What it left running is its own, until the user types a line. No plugin knows
	// a float's own shell, so there it stays whoever's that is.
	r.Sent, r.SentBy = true, r.ID
	if r.FloatShell {
		r.SentBy = cmp.Or(sentBy, r.OpenedFor, r.ID)
	}
}

// cloneRecord is r with its Claude copied, for comparing before and after.
func cloneRecord(r store.TabRecord) store.TabRecord {
	if r.Claude != nil {
		c := *r.Claude
		c.Prompts = slices.Clone(c.Prompts)
		r.Claude = &c
	}
	return r
}

// Answered is a key typed in tab id: a Claude that needed A is working again,
// unless it says itself that its box is still up, as after an arrow.
func (ts *Tabs) Answered(id string) {
	var after store.TabRecord
	answered := false
	ts.update(id, func(r *store.TabRecord) bool {
		if r.Claude == nil || r.Claude.State != claude.NeedsYou || r.Claude.AtStart || r.Claude.Box != "" {
			return false
		}
		s := claude.Answered(*r.Claude, time.Now())
		r.Claude = &s
		after, answered = cloneRecord(*r), true
		return true
	})
	if answered {
		ts.tellHook(id, claude.Event{}, after, claude.NeedsYou)
	}
}

// claudeState is r's Claude's state, or "" with no Claude.
func claudeState(r store.TabRecord) claude.State {
	if r.Claude == nil {
		return ""
	}
	return r.Claude.State
}

// hooked has f told of every hook a tab takes (see Tabs.onHook).
func (ts *Tabs) hooked(f func(tab string, e claude.Event, rec store.TabRecord, was claude.State)) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.onHook = f
}

// tellHook passes a hook, or a change of state, to onHook. Called with
// ts.mu released.
func (ts *Tabs) tellHook(tab string, e claude.Event, rec store.TabRecord, was claude.State) {
	ts.mu.Lock()
	f := ts.onHook
	ts.mu.Unlock()
	if f != nil {
		f(tab, e, rec, was)
	}
}

// checkClaudes starts checking, every claudeCheckEvery, that each tab's
// Claude still runs, unless that is running already. It stops when no tab
// has a Claude, or the Tabs is finished with.
func (ts *Tabs) checkClaudes() {
	ts.mu.Lock()
	if ts.checkingClaudes || ts.closed {
		ts.mu.Unlock()
		return
	}
	ts.checkingClaudes = true
	ts.mu.Unlock()
	go func() {
		tick := time.NewTicker(claudeCheckEvery)
		defer tick.Stop()
		for {
			select {
			case <-ts.finished:
				return
			case <-tick.C:
			}
			if !ts.checkClaudesOnce() {
				return
			}
		}
	}()
}

// checkClaudesOnce treats each Claude no longer alive, or no longer started
// in its tab, as a SessionEnd it didn't send: not ended by A, so resumable.
// It then looks for those it has heard nothing from (findClaudes). It reports
// false, having marked the check stopped, when no tab has a Claude.
func (ts *Tabs) checkClaudesOnce() bool {
	type check struct {
		id  string
		o   claudeOwner
		pid int
	}
	ts.mu.Lock()
	var checks []check
	claudes := false
	for id, e := range ts.tabs {
		claudes = claudes || e.tab.Record.Kind == "claude" && !e.tab.Record.Asleep || notHeard(e.tab.Record)
		if c := e.tab.Record.Claude; c != nil && c.PID != 0 {
			checks = append(checks, check{id, ts.ownerLocked(e), c.PID})
		}
	}
	if len(checks) == 0 && !claudes {
		ts.checkingClaudes = false
		ts.mu.Unlock()
		return false
	}
	ts.mu.Unlock()
	for _, c := range checks {
		if !c.o.startedIn(c.pid) {
			ts.endGone(c.id, c.pid, c.pid == c.o.program)
		}
	}
	ts.checkTurns()
	ts.findStartAsks()
	ts.findClaudes()
	return true
}

// endGone ends tab id's Claude, whose process pid has gone without a SessionEnd.
// program is whether that was the tab's own.
func (ts *Tabs) endGone(id string, pid int, program bool) {
	var after store.TabRecord
	ended := false
	ts.update(id, func(r *store.TabRecord) bool {
		if r.Claude == nil || r.Claude.PID != pid {
			return false // a hook moved it on meanwhile
		}
		endClaude(r, r.Claude.ID, false)
		ts.tabs[id].claudeEnd = &claudeEnd{how: claudeGone, program: program}
		after, ended = cloneRecord(*r), true
		return true
	})
	if ended {
		ts.claudeWent(id)
		ts.tell(id, newsStopped, after)
	}
}

// restAfter is how long a transcript has to have been left alone before what
// it ends with is believed: the hooks of a turn run as its last lines are
// written.
const restAfter = 10 * time.Second

// checkTurns finds each Claude said to be in a turn whose transcript says the
// turn is over, so what waits for it isn't held for ever: its Stop hook was
// lost, or came to a server that didn't keep that. It may have work going in
// the background, so it still says working. Each transcript is read once for
// each time it is written to.
func (ts *Tabs) checkTurns() {
	type check struct {
		id               string
		c                claude.Session
		looked, prompted time.Time
	}
	ts.mu.Lock()
	var checks []check
	for id, e := range ts.tabs {
		if c := e.tab.Record.Claude; c != nil && c.State == claude.Working && !c.TurnOver() && c.Transcript != "" {
			checks = append(checks, check{id, *c, e.turnLook, e.promptedAt})
		}
	}
	ts.mu.Unlock()
	for _, k := range checks {
		info, err := os.Stat(k.c.Transcript)
		if err != nil {
			continue
		}
		mod := info.ModTime()
		if mod.Equal(k.looked) || time.Since(mod) < restAfter || k.prompted.After(mod) || k.c.PromptAt.After(mod) {
			continue
		}
		at, over := claude.TranscriptTurnEnded(k.c.Transcript)
		var after store.TabRecord
		ts.update(k.id, func(r *store.TabRecord) bool {
			c := r.Claude
			if c == nil || c.PID != k.c.PID || c.State != claude.Working || !ts.tabs[k.id].promptedAt.Equal(k.prompted) || c.Tool != k.c.Tool {
				return false // a hook moved it on meanwhile
			}
			ts.tabs[k.id].turnLook = mod
			if !over {
				return false
			}
			s := *c
			s = claude.EndTour(s, at) // its Stop never came
			s.TurnEnded, s.Tool = at, ""
			r.Claude = &s
			after = cloneRecord(*r)
			return true
		})
		if after.ID != "" {
			ts.tellHook(k.id, claude.Event{}, after, claude.Working)
		}
	}
}

// isCtrlZ reports whether k is Ctrl+Z with no other modifier.
func isCtrlZ(k uv.Key) bool {
	return k.Code == 'z' && k.Mod&^(uv.ModCapsLock|uv.ModNumLock) == uv.ModCtrl
}

// shells are the programs taken as a shell with job control when a tab runs
// one interactively.
var shells = []string{"sh", "bash", "zsh", "fish", "dash", "ksh", "tcsh", "csh", "nu"}

// hasShell reports whether argv starts an interactive shell, which handles
// Ctrl+Z itself (job control). A shell given a script or -c has none.
func hasShell(argv []string) bool {
	if len(argv) == 0 || !slices.Contains(shells, filepath.Base(argv[0])) {
		return false
	}
	for _, a := range argv[1:] {
		if a == "-c" || len(a) < 2 || a[0] != '-' {
			return false
		}
	}
	return true
}

// carryOn follows a Ctrl+Z sent to tab id. A tab with no shell runs its
// program as the session leader, whose process group the kernel won't stop
// (it is orphaned), but a program that stops itself on Ctrl+Z (Claude Code
// does) then waits to be continued, so the tab looks frozen. The program's
// own group is sent SIGCONT at each of carryOnAt, and tell says so after the
// first. It is sent more than once because a busy Claude can handle the key
// after the first SIGCONT has gone, and it only listens for one once it has
// handled it: a SIGCONT before that is lost and the tab is left echoing
// input. Only that group: a job some inner shell stopped (poetry shell,
// nix-shell) is in its own group and stays stopped. Continuing a program
// that is running does nothing. The program is the one running when the key
// arrives, and it stops early if the tab closes or its program changes.
func (s *Server) carryOn(id string, tell func(string)) {
	tab := s.tabs.Get(id)
	if tab == nil || hasShell(tab.Record.Argv) {
		return
	}
	program := tab.Term.ProgramPID()
	if program <= 0 {
		return
	}
	at := slices.Clone(carryOnAt)
	go func() {
		start := time.Now()
		for i, d := range at {
			time.Sleep(time.Until(start.Add(d)))
			tab := s.tabs.Get(id)
			if tab == nil || tab.Term.ProgramPID() != program {
				return
			}
			syscall.Kill(-program, syscall.SIGCONT)
			if i == 0 {
				tell(carriedOn)
			}
		}
	}()
}

// lookArgs is what inout look sends with the look op.
type lookArgs struct {
	Text string `json:"text"`
}

// look lights tab id up with line (inout look). A window on the tab only
// shows the line (every window on it does), and the answer is "shown";
// otherwise, or with A in another app, the tab keeps the line until a window
// goes to it or A comes back, and the answer
// is "flagged". Either way the tab is marked as flagged by Claude this turn.
// told says that another tab's session, a main agent, raised it.
func (s *Server) look(id, line string, told bool) (string, error) {
	if s.tabs.Get(id) == nil {
		return "", errors.New("no such tab")
	}
	s.record(protocol.NotifyLook, id, line, "")
	// Claude in a plugin's space is in the space's tab: the line is the
	// tab's. One in a scratch shell is on its own.
	seeing := s.windowsOn
	if s.isShell(id) {
		seeing = s.windowsIn
	} else {
		id = s.lookTab(id)
	}
	if on := lookedAt(seeing(id)); len(on) > 0 {
		s.tabs.flagLook(id, "", told)
		for _, w := range on {
			w.note(id, line)
		}
		return "shown", nil
	}
	s.tabs.flagLook(id, line, told)
	// A window that went to the tab meanwhile may have missed the line.
	if on := lookedAt(seeing(id)); len(on) > 0 {
		if line := s.tabs.takeLook(id); line != "" {
			for _, w := range on {
				w.note(id, line)
			}
		}
		return "shown", nil
	}
	s.waitsNews(id, agentFlag, line)
	return "flagged", nil
}

// What clearing a flag answers.
const (
	flagCleared = "cleared"
	noFlag      = "no flag is up"
	flagLeft    = "cleared, but the flag a main agent raised here is still up"
)

// errFlagNotOwn is for a session clearing a flag a main agent raised on its
// tab: that one knows whether it is settled.
var errFlagNotOwn = errors.New("a main agent raised this flag, so only a main agent can clear it: tell it if it's settled")

// clearFlag puts out tab id's flag for the session in tab caller, as it is
// settled: its own, or any for a main agent, and what it asked in chat. A question the tab has up, or
// what a plugin calls for A about, stays.
func (s *Server) clearFlag(caller, id string) (string, error) {
	if s.tabs.Get(id) == nil {
		return "", errors.New("no such tab")
	}
	asked := s.clearInChat(id) // kept with the session itself, in a float too
	if !s.isShell(id) {
		id = s.lookTab(id) // where look put it
	}
	from, _ := s.tabs.listedRecord(caller)
	any := mainAgent(from, s.mainOf) || s.hasYes("flag-tab", caller) // not in the change, which holds the tabs
	said, refused := noFlag, false
	s.tabs.update(id, func(r *store.TabRecord) bool {
		c := r.Claude
		// A flag that A has seen is out, but the Session block goes on saying
		// it until LookCleared.
		if c == nil || c.Look == "" && !c.LookFlagged && !c.LookAt.After(c.LookCleared) && c.StuckOwn.Line == "" && (!any || c.StuckTold.Line == "") {
			return false
		}
		own, told := c.Flags()
		if refused = own == "" && told != "" && !any; refused {
			return false
		}
		if any {
			told = ""
		}
		switch {
		case told != "":
			said = flagLeft
		case c.Look != "":
			said = flagCleared
		}
		next := *c
		next.Prompts = slices.Clone(next.Prompts)
		next.SetFlags("", told)
		next.LookFlagged = false
		if told == "" {
			next.LookCleared = time.Now()
		}
		next.StuckOwn = claude.StuckOn{}
		if any {
			next.StuckTold = claude.StuckOn{}
		}
		r.Claude = &next
		return true
	})
	if asked && refused {
		return flagLeft, nil
	}
	if asked && said == noFlag {
		return flagCleared, nil
	}
	if refused {
		return "", errFlagNotOwn
	}
	if said != noFlag {
		s.waitOver(id, agentFlag) // so the next flag is told, however soon
	}
	return said, nil
}

// notesPlugin is the id of the built-in that reads what each turn came to, and
// flags a tab whose session is stuck and hasn't said so.
const notesPlugin = "notes"

// flagSettled reports whether a session cleared tab id's flag since its
// Claude's last turn ended: what that turn asked is settled.
func (s *Server) flagSettled(id string) bool {
	r, ok := s.tabs.listedRecord(id)
	return ok && r.Claude != nil && r.Claude.TurnOver() && r.Claude.LookCleared.After(later(later(r.Claude.Since, r.Claude.TurnEnded), r.Claude.Rested))
}

// windowsOn is the windows A is on tab id in: focused on it, or on a float or
// panel over it (see client.on).
func (s *Server) windowsOn(id string) []*client {
	var on []*client
	for _, c := range s.clientsNow() {
		c.mu.Lock()
		focused, base := c.focused, c.base
		live := c.greeted && !c.closed && focused != "" && c.mayDo == mayAll
		c.mu.Unlock()
		if live && s.onTab(focused, base) == id {
			on = append(on, c)
		}
	}
	return on
}

// lookedAt is those of on whose window A is in, rather than in another app.
func lookedAt(on []*client) []*client {
	return slices.DeleteFunc(on, func(c *client) bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.behind
	})
}

// paneSeenFor is how long after A last used InOut a pane without the keys
// still counts as seen. After that A may be in another app.
const paneSeenFor = time.Minute

// paneSeen is whether A can see tab id's news for itself, in a pane without
// the keys: nothing covers it, no float is open over the panes, and A is in
// InOut and has used it just now.
func (s *Server) paneSeen(id string) bool {
	s.mu.Lock()
	last := s.lastInput
	s.mu.Unlock()
	if s.clock().Sub(last) >= paneSeenFor {
		return false
	}
	return slices.ContainsFunc(lookedAt(s.usersWindows()), func(c *client) bool {
		c.mu.Lock()
		over := c.focused != c.base
		c.mu.Unlock()
		return !over && c.hasPane(id)
	})
}

// notOnTab is why nothing can open over tab id: no window is on it.
func (s *Server) notOnTab(id string) error {
	if slices.ContainsFunc(s.usersWindows(), func(c *client) bool { return c.hasPane(id) }) {
		return errors.New("that tab is on screen, but the keys are in another pane")
	}
	return errors.New("no window is showing that tab")
}

// windowsIn is the windows whose focus is on id itself, such as a shell.
func (s *Server) windowsIn(id string) []*client {
	return slices.DeleteFunc(s.usersWindows(), func(c *client) bool { return c.focusedNow() != id })
}

// isShell reports whether id is a scratch shell: a float's own, or a tab's
// float that isn't a plugin's space, such as a pin's.
func (s *Server) isShell(id string) bool {
	tab := s.tabs.Get(id)
	return tab != nil && (tab.Record.FloatShell || tab.Record.FloatOf != "" && tab.Record.Space == "")
}

// lookTab is the tab that what happens in id is about: id's owner when id is
// a tab's float, and id itself for a float's own shell. Which tab A is on is
// another matter (see client.on).
func (s *Server) lookTab(id string) string {
	if r, ok := s.tabs.listedRecord(id); ok && r.FloatOf != "" {
		return r.FloatOf
	}
	return id
}

// standIn is the tab plugins are told of in place of float r, as they only
// know tabs in the bar: the tab r belongs to, and for a float's own shell its
// project's main agent, or for a global one the main harness. A plugin's tab
// of a float has the same. It's "" with no
// such tab, and for a tab that isn't a float.
func (s *Server) standIn(r store.TabRecord) string {
	switch {
	case !r.FloatShell && !r.SpaceTab():
		return r.FloatOf
	case r.ProjectID == "":
		return s.tabs.harnessID()
	}
	return s.tabs.mainID(r.ProjectID)
}

// toldTab is tab id as plugins are told of it: a float's stand-in, which can
// be "", and any other tab itself.
func (s *Server) toldTab(id string) string {
	if r, ok := s.tabs.listedRecord(id); ok && r.InFloat() {
		return s.standIn(r)
	}
	return id
}

// flagLook marks tab id's Claude as having flagged it this turn and, unless
// line is "", gives the tab line to light up with, told as look has it: a main
// agent's and the session's own are kept side by side. A tab with no Claude
// known gets one with no process, which the next Claude to start in the tab
// carries on.
func (ts *Tabs) flagLook(id, line string, told bool) {
	ts.update(id, func(r *store.TabRecord) bool {
		var next claude.Session
		if r.Claude != nil {
			// Copied, not changed in place: Get hands out the pointer.
			next = *r.Claude
			next.Prompts = slices.Clone(next.Prompts)
		}
		own, other := next.Flags()
		if told && line != "" {
			other = line
		} else if line != "" {
			own = line
		}
		was := next.Look
		next.SetFlags(own, other)
		if next.LookFlagged && next.Look == was && (line == "" || !next.LookSeen) {
			return false
		}
		next.LookFlagged = true
		if line != "" {
			next.LookAt, next.LookSeen = time.Now(), false
		}
		r.Claude = &next
		return true
	})
}

// takeLook is the user seeing tab id's flag, returning its line ("" when there
// is none, or they've seen it). It goes out, unless the session is stuck on it.
func (ts *Tabs) takeLook(id string) string {
	var line string
	ts.update(id, func(r *store.TabRecord) bool {
		if r.Claude == nil || !r.Claude.LookUnseen() {
			return false
		}
		next := *r.Claude
		next.Prompts = slices.Clone(next.Prompts)
		line = next.SeeLook()
		r.Claude = &next
		return true
	})
	return line
}

// note sends the window tab id's look line, to show for a moment.
func (c *client) note(id, line string) {
	c.send(protocol.Message{Type: protocol.TypeNote, Tab: id, Text: line})
}

// arrived is a window's focus going to focused (a tab, or a float over
// one): the tab A is on, if lit up, is put out, and the window shown its
// line, offered every file still waiting there and shown a plugin's popup,
// the plugins' inputs waiting there and the tab's side view (the window
// shows each offer, popup and input once, however often it is sent). A
// scratch shell puts out its own flag, and leaves its owner's for when A
// goes there.
func (c *client) arrived(focused string) {
	if focused == "" || len(lookedAt([]*client{c})) == 0 {
		return // what waits there does until A is back
	}
	id := c.on(focused)
	lit := []string{id}
	if c.srv.isShell(focused) {
		lit = []string{focused}
		if id != c.srv.lookTab(focused) {
			lit = append(lit, id)
		}
	}
	for _, id := range lit {
		c.srv.told.forget(id)
		if line := c.srv.tabs.takeLook(id); line != "" {
			c.note(id, line)
		}
	}
	for _, f := range c.srv.tabs.offersWaiting(id) {
		c.offer(id, f)
	}
	c.popupFor(id)
	c.inputsFor(id)
	c.sideFor(id)
}

// offerArgs is what inout offer sends with the offer op.
type offerArgs struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// foundKept is how many found files a tab keeps, the oldest going first.
const foundKept = 10

// picks is what each choice in an offer's pop-up records as its result.
var picks = map[string]string{"view": "viewed", "edit": "edited", "copy": "copied", "no": "not opened"}

// offer has tab id offer the file at path (absolute, symlinks resolved),
// at line (0 for none): it joins the tab's Found, and every window on the
// tab shows it. It returns the offer's id.
func (s *Server) offer(id, path string, line int) (string, error) {
	if s.tabs.Get(id) == nil {
		return "", errors.New("no such tab")
	}
	// Claude in a float is in the float's tab: the offer is the tab's. A
	// float's own shell has none, and a window offers a file only on a tab in
	// the bar, so it's its stand-in's while there is one.
	id = cmp.Or(s.toldTab(id), id)
	f := store.Found{ID: newID(), Path: path, Line: line, At: time.Now()}
	added := false
	s.tabs.update(id, func(r *store.TabRecord) bool {
		// A new slice: Get hands out copies that share the old one.
		found := append(slices.Clone(r.Found), f)
		r.Found = found[max(len(found)-foundKept, 0):]
		added = true
		return true
	})
	if !added {
		return "", errors.New("no such tab")
	}
	if tab := s.tabs.Get(id); tab != nil {
		s.record(protocol.NotifyOffer, id, offeredPath(tab.Record.Cwd, path), "")
	}
	for _, w := range s.windowsOn(id) {
		w.offer(id, f)
	}
	return f.ID, nil
}

// found is the found file with offer id, from whichever tab has it.
func (ts *Tabs) found(id string) (store.Found, bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, e := range ts.tabs {
		for _, f := range e.tab.Record.Found {
			if f.ID == id {
				return f, true
			}
		}
	}
	return store.Found{}, false
}

// setPicked records result as what was picked for tab id's found file
// offer, unless it no longer shows was (another window's pick got there
// first). It reports the found file and whether it was the one to set it.
func (ts *Tabs) setPicked(id, offer, was, result string) (store.Found, bool) {
	var f store.Found
	set := false
	ts.update(id, func(r *store.TabRecord) bool {
		i := slices.IndexFunc(r.Found, func(f store.Found) bool { return f.ID == offer })
		if i < 0 || r.Found[i].Picked != was {
			return false
		}
		r.Found = slices.Clone(r.Found)
		r.Found[i].Picked = result
		f, set = r.Found[i], true
		return true
	})
	return f, set
}

// offer sends the window tab id's found file f to show in a pop-up.
func (c *client) offer(id string, f store.Found) {
	c.send(protocol.Message{Type: protocol.TypeOffer, Tab: id, ID: f.ID, Path: f.Path, Line: f.Line})
}

// pick is A's choice in an offer's pop-up in this window (m.Text is what
// the item had been picked as when it showed). The first pick for it wins;
// every other window is sent the pick, so a pop-up for it there closes.
// View and Edit open the file in a tab right after the offering one, and
// this window goes to it. Copy is done by the window itself.
func (c *client) pick(m protocol.Message) {
	result, ok := picks[m.Choice]
	if !ok {
		c.fail(m.ID, fmt.Sprintf("unknown choice %q", m.Choice))
		return
	}
	f, won := c.srv.tabs.setPicked(m.Tab, m.ID, m.Text, result)
	if !won {
		return
	}
	for _, w := range c.srv.windows() {
		if w != c {
			w.send(protocol.Message{Type: protocol.TypePick, Tab: m.Tab, ID: m.ID, Choice: m.Choice})
		}
	}
	set := c.srv.tabs.cfg()
	program := set.View
	switch m.Choice {
	case "view":
	case "edit":
		program = set.Edit
	default:
		return
	}
	argv := append(settings.AtLine(program, f.Line), f.Path)
	tab, err := c.srv.tabs.NewAfter(m.Tab, "command", filepath.Dir(f.Path), "", argv)
	if err != nil {
		// Nothing opened, so the offer waits again.
		c.srv.tabs.setPicked(m.Tab, m.ID, result, m.Text)
		c.fail(m.ID, "couldn't open "+f.Path+": "+err.Error())
		return
	}
	// The window learns of the tab before it is moved to it.
	c.srv.sendTabsTo([]*client{c})
	c.goTo(tab.Record.ID)
}

// windows is the clients that are app windows (they said hello), not
// one-shot calls.
func (s *Server) windows() []*client {
	var out []*client
	for _, c := range s.clientsNow() {
		c.mu.Lock()
		live := c.greeted && !c.closed
		c.mu.Unlock()
		if live {
			out = append(out, c)
		}
	}
	return out
}

// offersWaiting is tab id's found files nothing has been picked for, oldest first.
func (ts *Tabs) offersWaiting(id string) []store.Found {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	if e == nil {
		return nil
	}
	var out []store.Found
	for _, f := range e.tab.Record.Found {
		if f.Picked == "" {
			out = append(out, f)
		}
	}
	return out
}
