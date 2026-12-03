package server

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// claudeCheckEvery is how often the server checks that each tab's Claude
// still runs, while any tab has one.
const claudeCheckEvery = 5 * time.Second

// contextEvery is the least time between two reads of one tab's transcript
// for the context figure after PostToolUse events (a Stop always reads).
const contextEvery = 5 * time.Second

// carryOnAfter is how long after a Ctrl+Z in a tab with no shell the server
// continues the tab's program.
const carryOnAfter = 200 * time.Millisecond

// carriedOn is what the strip says when it has.
const carriedOn = "Ctrl+Z suspends with no shell to resume it - carried on"

// hookArgs is what `inout hook` sends with the hook op: the pid of the
// Claude that ran the hook, and the event.
type hookArgs struct {
	PID   int          `json:"pid"`
	Event claude.Event `json:"event"`
}

// registerClaudeCalls adds the ops Claude's hooks use.
func (s *Server) registerClaudeCalls() {
	s.calls["hook"] = func(caller string, raw json.RawMessage) (any, error) {
		var a hookArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if caller == "" {
			return nil, errors.New("a hook has to come from an InOut tab")
		}
		return struct {
			Taken bool `json:"taken"`
		}{s.tabs.Hook(caller, a.PID, a.Event)}, nil
	}
	s.calls["look"] = func(caller string, raw json.RawMessage) (any, error) {
		var a lookArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		line := lookLine(a.Text)
		switch {
		case line == "":
			return nil, errors.New("give a line")
		case caller == "":
			return nil, errors.New("a look has to come from an InOut tab")
		}
		return s.look(caller, line)
	}
}

// claudeOwner is what decides whose hooks a tab takes: the program the tab
// runs, whether it was started as claude, and the Claude recorded in it.
type claudeOwner struct {
	program  int
	asClaude bool
	recorded int
}

// ownerLocked is e's claudeOwner. ts.mu must be held.
func ownerLocked(e *entry) claudeOwner {
	o := claudeOwner{program: e.tab.Term.ProgramPID(), asClaude: startedAsClaude(e.tab.Record.Argv)}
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
func (o claudeOwner) startedIn(pid int) bool {
	if pid <= 0 || o.program == 0 || !proc.Alive(pid) {
		return false
	}
	return pid == o.program || (!o.asClaude && proc.Parent(pid) == o.program)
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
		o := ownerLocked(en)
		ts.mu.Unlock()
		if !o.takes(pid) {
			return false
		}
		ts.mu.Lock()
		if en = ts.tabs[tabID]; en == nil {
			ts.mu.Unlock()
			return false
		}
		if ownerLocked(en) != o {
			ts.mu.Unlock()
			continue // the tab changed meanwhile: ask again
		}
		now := time.Now()
		changed := applyHook(&en.tab.Record, pid, e, now)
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
		if changed {
			ts.events.push(Event{EventChanged, tabID})
			ts.markDirty()
		}
		if watch {
			ts.checkClaudes()
		}
		return true
	}
	return false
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
	c, ok := claude.ReadContext(r.transcript, r.model, ts.settings.ContextWindows)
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
// whether r changed.
func applyHook(r *store.TabRecord, pid int, e claude.Event, now time.Time) bool {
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
	if effect.Ended {
		endClaude(r, s.ID, effect.EndedByUser)
		return !reflect.DeepEqual(before, *r)
	}
	r.Claude = &s
	r.Kind = "claude"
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
	return !reflect.DeepEqual(before, *r)
}

// endClaude makes r a shell tab again after its Claude (session id) ended:
// one A didn't end is resumed by the next restore.
func endClaude(r *store.TabRecord, id string, byUser bool) {
	r.Kind = "shell"
	r.Claude = nil
	r.ClaudeSession = ""
	r.Resume = ""
	if !byUser {
		r.Resume = id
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

// Answered is a key typed in tab id: a Claude that needed A is working again.
func (ts *Tabs) Answered(id string) {
	ts.update(id, func(r *store.TabRecord) bool {
		if r.Claude == nil || r.Claude.State != claude.NeedsYou {
			return false
		}
		s := claude.Answered(*r.Claude, time.Now())
		r.Claude = &s
		return true
	})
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
// It reports false, having marked the check stopped, when no tab has a Claude.
func (ts *Tabs) checkClaudesOnce() bool {
	type check struct {
		id  string
		o   claudeOwner
		pid int
	}
	ts.mu.Lock()
	var checks []check
	for id, e := range ts.tabs {
		if c := e.tab.Record.Claude; c != nil && c.PID != 0 {
			checks = append(checks, check{id, ownerLocked(e), c.PID})
		}
	}
	if len(checks) == 0 {
		ts.checkingClaudes = false
		ts.mu.Unlock()
		return false
	}
	ts.mu.Unlock()
	for _, c := range checks {
		if c.o.startedIn(c.pid) {
			continue
		}
		ts.update(c.id, func(r *store.TabRecord) bool {
			if r.Claude == nil || r.Claude.PID != c.pid {
				return false // a hook moved it on meanwhile
			}
			endClaude(r, r.Claude.ID, false)
			return true
		})
	}
	return true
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
// does) then waits to be continued, so the tab looks frozen. A moment later
// the program's own group is sent SIGCONT, and tell says so. Only that group:
// a job some inner shell stopped (poetry shell, nix-shell) is in its own
// group and stays stopped. Continuing a program that is running does nothing.
func (s *Server) carryOn(id string, tell func(string)) {
	tab := s.tabs.Get(id)
	if tab == nil || hasShell(tab.Record.Argv) {
		return
	}
	time.AfterFunc(carryOnAfter, func() {
		tab := s.tabs.Get(id)
		if tab == nil {
			return
		}
		program := tab.Term.ProgramPID()
		if program <= 0 {
			return
		}
		syscall.Kill(-program, syscall.SIGCONT)
		tell(carriedOn)
	})
}

// lookArgs is what inout look sends with the look op.
type lookArgs struct {
	Text string `json:"text"`
}

// lookLength is the most characters a look line keeps: it is shown on one
// row of the tab bar.
const lookLength = 200

// newlineRun is a run of whitespace with a newline in it.
var newlineRun = regexp.MustCompile(`\s*\n\s*`)

// lookLine is text as a look line: NUL bytes gone, each run of whitespace
// with a newline in it one space, a tab or lone return a space, any other control
// character gone (they would upset the tab bar's columns), trimmed, and cut to lookLength characters (as the terminal counts them),
// the last "…" when it was cut.
func lookLine(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	text = newlineRun.ReplaceAllString(text, " ")
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\r':
			return ' '
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
			return -1
		}
		return r
	}, text)
	text = strings.TrimSpace(text)
	rest, n := text, 0
	for rest != "" {
		c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if n == lookLength-1 && len(c) < len(rest) {
			// More than one character left: this one becomes the "…".
			return strings.TrimRight(text[:len(text)-len(rest)], " ") + "…"
		}
		rest = rest[len(c):]
		n++
	}
	return text
}

// look lights tab id up with line (inout look). A window on the tab only
// shows the line (every window on it does), and the answer is "shown";
// otherwise the tab keeps the line until a window goes to it, and the answer
// is "flagged". Either way the tab is marked as flagged by Claude this turn.
func (s *Server) look(id, line string) (string, error) {
	if s.tabs.Get(id) == nil {
		return "", errors.New("no such tab")
	}
	if on := s.windowsOn(id); len(on) > 0 {
		s.tabs.flagLook(id, "")
		for _, w := range on {
			w.note(id, line)
		}
		return "shown", nil
	}
	s.tabs.flagLook(id, line)
	// A window that went to the tab meanwhile may have missed the line.
	if on := s.windowsOn(id); len(on) > 0 {
		if line := s.tabs.takeLook(id); line != "" {
			for _, w := range on {
				w.note(id, line)
			}
		}
		return "shown", nil
	}
	return "flagged", nil
}

// windowsOn is the windows whose focus is on tab id, or on its float.
func (s *Server) windowsOn(id string) []*client {
	var on []*client
	for _, c := range s.clientsNow() {
		c.mu.Lock()
		focused := c.focused
		live := c.greeted && !c.closed && focused != ""
		c.mu.Unlock()
		if live && s.lookTab(focused) == id {
			on = append(on, c)
		}
	}
	return on
}

// lookTab is the tab a window focused on id is on: id's owner when id is a
// float.
func (s *Server) lookTab(id string) string {
	if tab := s.tabs.Get(id); tab != nil && tab.Record.FloatOf != "" {
		return tab.Record.FloatOf
	}
	return id
}

// flagLook marks tab id's Claude as having flagged it this turn and, unless
// line is "", gives the tab line to light up with. A tab with no Claude
// known gets one with no process, which the next Claude to start in the tab
// carries on.
func (ts *Tabs) flagLook(id, line string) {
	ts.update(id, func(r *store.TabRecord) bool {
		var next claude.Session
		if r.Claude != nil {
			// Copied, not changed in place: Get hands out the pointer.
			next = *r.Claude
			next.Prompts = slices.Clone(next.Prompts)
		}
		if next.LookFlagged && (line == "" || next.Look == line) {
			return false
		}
		next.LookFlagged = true
		if line != "" {
			next.Look = line
		}
		r.Claude = &next
		return true
	})
}

// takeLook puts tab id out, returning the line it was lit up with ("" when
// it wasn't).
func (ts *Tabs) takeLook(id string) string {
	var line string
	ts.update(id, func(r *store.TabRecord) bool {
		if r.Claude == nil || r.Claude.Look == "" {
			return false
		}
		line = r.Claude.Look
		next := *r.Claude
		next.Prompts = slices.Clone(next.Prompts)
		next.Look = ""
		r.Claude = &next
		return true
	})
	return line
}

// note sends the window tab id's look line, to show for a moment.
func (c *client) note(id, line string) {
	c.send(protocol.Message{Type: protocol.TypeNote, Tab: id, Text: line})
}

// arrived is a window's focus going to focused (a tab, or a float): a tab
// lit up is put out, and the window shown its line.
func (c *client) arrived(focused string) {
	if focused == "" {
		return
	}
	id := c.srv.lookTab(focused)
	if line := c.srv.tabs.takeLook(id); line != "" {
		c.note(id, line)
	}
}
