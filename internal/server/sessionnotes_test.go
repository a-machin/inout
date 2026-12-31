package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// sessionNotesServer is a server with a tab holding a Claude session s1.
func sessionNotesServer(t *testing.T) (*Server, *Tabs, string, string, int) {
	t.Helper()
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	tab, err := ts.New("command", dir, "claude", []string{"sleep", "120"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir, Source: "startup"})
	eventually(t, 5*time.Second, "the session", func() bool {
		r := ts.Get(id).Record
		return r.Claude != nil && r.Claude.ID == "s1"
	})
	return srv, ts, id, dir, pid
}

func setNotes(t *testing.T, srv *Server, id string, notes ...string) (string, string) {
	t.Helper()
	if notes == nil {
		notes = []string{}
	}
	return opCall(t, srv, "session-notes", id, map[string]any{"notes": notes})
}

func shownNotes(ts *Tabs, id string) ([]string, int64) {
	return agentNotesOf(ts.Get(id).Record)
}

func TestSessionNotesReplace(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	at := time.Date(2026, 12, 15, 14, 2, 0, 0, time.UTC)
	srv.clock = func() time.Time { return at }
	for _, c := range []struct {
		notes  []string
		answer string
	}{
		{[]string{"a", "b"}, "The user can see 2 notes."},
		{[]string{"c"}, `The user can see 1 note. No longer shown: "a", "b".`},
		{nil, "Your notes are cleared."},
	} {
		got, fail := setNotes(t, srv, id, c.notes...)
		if fail != "" || got != c.answer {
			t.Fatalf("%v: answer %q, error %q, want %q", c.notes, got, fail, c.answer)
		}
		notes, when := shownNotes(ts, id)
		if !slices.Equal(notes, c.notes) {
			t.Fatalf("%v: shows %v", c.notes, notes)
		}
		if len(c.notes) > 0 && when != at.Unix() {
			t.Fatalf("%v: at %d, want %d", c.notes, when, at.Unix())
		}
	}
	setNotes(t, srv, id, "a", "b")
	for _, info := range srv.tabsMessage(ts.List()).Tabs {
		if info.ID == id && (!slices.Equal(info.AgentNotes, []string{"a", "b"}) || info.AgentNotesAt != at.Unix()) {
			t.Fatalf("tab info notes %v at %d", info.AgentNotes, info.AgentNotesAt)
		}
	}
}

func TestSessionNotesLimits(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	if _, fail := setNotes(t, srv, id, "keep"); fail != "" {
		t.Fatal(fail)
	}
	_, fail := setNotes(t, srv, id, "1", "2", "3", "4", "5", "6")
	if fail != "at most 5 notes: keep the ones the user most needs; nothing changed" {
		t.Fatalf("six notes: %q", fail)
	}
	_, fail = setNotes(t, srv, id, strings.Repeat("x", 161))
	if fail != "note 1 is 161 characters, and the most is 160: shorten it; nothing changed" {
		t.Fatalf("long note: %q", fail)
	}
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"keep"}) {
		t.Fatalf("a refused set changed the notes to %v", notes)
	}
	cjk := strings.Repeat("字", 160)
	if got, fail := setNotes(t, srv, id, cjk); fail != "" || got != `The user can see 1 note. No longer shown: "keep".` {
		t.Fatalf("160 CJK characters: %q, %q", got, fail)
	}
}

func TestSessionNotesMadeSafe(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	if _, fail := setNotes(t, srv, id, "\x1b[31mred\x1b[0m\nline", "  ", "\n"); fail != "" {
		t.Fatal(fail)
	}
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"red line"}) {
		t.Fatalf("stored %q", notes)
	}
	setNotes(t, srv, id, "Done.\x1b]0;SECRET\x07")
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"Done. (11 hidden characters taken out)"}) {
		t.Fatalf("words in a code left %q", notes)
	}
	if _, fail := setNotes(t, srv, id, strings.Repeat("a", agentNoteLength)+"\u200b"); fail != "" {
		t.Errorf("what InOut says of a note counted in its length: %s", fail)
	}
	if _, fail := setNotes(t, srv, id, "("+strings.Repeat("9", agentNoteLength)+" hidden characters taken out)"); fail == "" {
		t.Error("what a note says itself didn't count in its length")
	}
}

func TestSessionNotesOnlyASession(t *testing.T) {
	srv, ts, id, dir, _ := sessionNotesServer(t)
	const want = "only a session with its own row in InOut has notes"
	shell := mustNew(t, ts, "shell", dir, "")
	if _, fail := setNotes(t, srv, shell, "a"); fail != want {
		t.Fatalf("shell: %q", fail)
	}
	for _, change := range []func(*store.TabRecord){
		func(r *store.TabRecord) { r.FloatOf = "other" },
		func(r *store.TabRecord) { r.PanelOf = "plugin/panel" },
	} {
		ts.update(id, func(r *store.TabRecord) bool { change(r); return true })
		if _, fail := setNotes(t, srv, id, "a"); fail != want {
			t.Fatalf("float or panel: %q", fail)
		}
		ts.update(id, func(r *store.TabRecord) bool { r.FloatOf, r.PanelOf = "", ""; return true })
	}
	if _, fail := opCall(t, srv, "session-notes", "", map[string]any{"notes": []string{"a"}}); fail == "" {
		t.Fatal("a call from outside a tab was taken")
	}
}

func TestSessionNotesClearedStayCleared(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	setNotes(t, srv, id, "a", "b")
	ts.ClearAgentNotes(id)
	if notes, _ := shownNotes(ts, id); len(notes) != 0 {
		t.Fatalf("still showing %v", notes)
	}
	got, fail := setNotes(t, srv, id, "a", "c")
	if fail != "" || got != "The user can see 1 note. Left out 1 the user cleared. Don't send it again in other words." {
		t.Fatalf("answer %q, error %q", got, fail)
	}
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"c"}) {
		t.Fatalf("shows %v", notes)
	}
	setNotes(t, srv, id, "d\u200b")
	ts.ClearAgentNotes(id)
	setNotes(t, srv, id, "d", "d\u200b\u200b")
	if notes, _ := shownNotes(ts, id); len(notes) != 0 {
		t.Fatalf("one that was cleared came back without what was hidden in it: %q", notes)
	}
	ts.update(id, func(r *store.TabRecord) bool { // as InOut stored them once
		r.AgentNotes.Cleared = append(r.AgentNotes.Cleared, "an\u2009old\u200c one")
		return true
	})
	setNotes(t, srv, id, "an old one")
	if notes, _ := shownNotes(ts, id); len(notes) != 0 {
		t.Fatalf("one cleared before the update came back: %q", notes)
	}
	setNotes(t, srv, id, "\u200b", "e", "e\u200b")
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"e"}) {
		t.Fatalf("one with nothing to see, or the same twice, shows: %q", notes)
	}
	// Clearing keeps only the latest 20.
	for i := range 25 {
		n := strings.Repeat("n", i+1)
		setNotes(t, srv, id, n)
		ts.ClearAgentNotes(id)
	}
	if got := len(ts.Get(id).Record.AgentNotes.Cleared); got != 20 {
		t.Fatalf("%d kept as cleared", got)
	}
}

func TestSessionNotesClearWithNoneDoesNothing(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	_ = srv
	ts.ClearAgentNotes(id)
	if ts.Get(id).Record.AgentNotes != nil {
		t.Fatal("clearing no notes made a record")
	}
	ts.ClearAgentNotes("nosuchtab")
}

func TestSessionNotesNewSession(t *testing.T) {
	srv, ts, id, dir, pid := sessionNotesServer(t)
	setNotes(t, srv, id, "a")
	ts.ClearAgentNotes(id)
	setNotes(t, srv, id, "b")
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "clear"})
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: dir, Source: "clear"})
	eventually(t, 5*time.Second, "s2", func() bool {
		r := ts.Get(id).Record
		return r.Claude != nil && r.Claude.ID == "s2"
	})
	if notes, _ := shownNotes(ts, id); len(notes) != 0 {
		t.Fatalf("the old session's notes show: %v", notes)
	}
	got, fail := setNotes(t, srv, id, "a")
	if fail != "" || got != "The user can see 1 note." {
		t.Fatalf("a in the new session: %q, %q", got, fail)
	}
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"a"}) {
		t.Fatalf("shows %v", notes)
	}
}

func TestSessionNotesKept(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	id := mustNew(t, ts, "claude", dir, "Notes")
	sess := ts.Get(id).Record.ClaudeSession
	transcripts(t, ts, sess)
	if _, fail := setNotes(t, srv, id, "a", "b"); fail != "" {
		t.Fatal(fail)
	}
	rec := savedRecord(t, id, func(r store.TabRecord) bool { return r.AgentNotes != nil })
	if notes, _ := agentNotesOf(rec); !slices.Equal(notes, []string{"a", "b"}) {
		t.Fatalf("saved notes %v", notes)
	}
	closeAndWait(t, ts, id)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Tab.Record; r.ClaudeSession != sess {
		t.Fatalf("reopened in session %q, want %q", r.ClaudeSession, sess)
	}
	if notes, _ := shownNotes(ts, got.Tab.Record.ID); !slices.Equal(notes, []string{"a", "b"}) {
		t.Fatalf("after reopening: %v", notes)
	}
}

// A /clear, an exit and a lost Claude: what shows follows the session the tab
// is in, with none in between.
func TestSessionNotesShowOnlyInTheirSession(t *testing.T) {
	notes := &store.AgentNotes{Session: "s1", Notes: []string{"a"}, At: 5}
	live := func(id string) *claude.Session { return &claude.Session{ID: id} }
	for _, c := range []struct {
		what string
		r    store.TabRecord
		show bool
	}{
		{"same session running", store.TabRecord{Claude: live("s1")}, true},
		{"another session running", store.TabRecord{Claude: live("s2")}, false},
		{"running, id not known yet", store.TabRecord{Claude: live("")}, true},
		{"notes with no session, running", store.TabRecord{AgentNotes: &store.AgentNotes{Notes: []string{"a"}}, Claude: live("s2")}, true},
		{"notes with no session, a shell", store.TabRecord{AgentNotes: &store.AgentNotes{Notes: []string{"a"}}}, false},
		{"Claude to resume", store.TabRecord{ClaudeSession: "s1"}, true},
		{"lost, Resume set", store.TabRecord{Resume: "s1"}, true},
		{"lost, another Resume", store.TabRecord{Resume: "s2"}, false},
		{"a shell", store.TabRecord{}, false},
	} {
		c.r.Kind = "claude"
		if c.r.AgentNotes == nil {
			c.r.AgentNotes = notes
		}
		got, _ := agentNotesOf(c.r)
		if (len(got) > 0) != c.show {
			t.Errorf("%s: shows %v, want shown %v", c.what, got, c.show)
		}
	}
}

func TestSessionNotesGoWithTheirClaude(t *testing.T) {
	srv, ts, id, dir, pid := sessionNotesServer(t)
	setNotes(t, srv, id, "a")
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "clear"})
	if notes, _ := shownNotes(ts, id); len(notes) != 0 {
		t.Fatalf("after /clear and before the next session: %v", notes)
	}
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: dir, Source: "clear"})
	setNotes(t, srv, id, "b")
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s2", Reason: "prompt_input_exit"})
	if notes, _ := shownNotes(ts, id); len(notes) != 0 {
		t.Fatalf("after exiting Claude: %v", notes)
	}
}

func TestSessionNotesStayWithALostClaude(t *testing.T) {
	srv, ts, id, _, pid := sessionNotesServer(t)
	setNotes(t, srv, id, "a")
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "other"})
	if r := ts.Get(id).Record; r.Resume != "s1" {
		t.Fatalf("Resume %q: this SessionEnd isn't a lost Claude", r.Resume)
	}
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"a"}) {
		t.Fatalf("a lost Claude's notes: %v", notes)
	}
}

// The checks and the change are one step under the lock, so they are a
// function of the record alone.
func TestApplyAgentNotes(t *testing.T) {
	rec := store.TabRecord{Claude: &claude.Session{ID: "s1"}, AgentNotes: &store.AgentNotes{
		Session: "s1", Notes: []string{"old"}, At: 1, Cleared: []string{"gone", "gone2"}}}
	next, answer, err := applyAgentNotes(rec, []string{"gone", "x", " x ", "gone2", "y", ""}, 9)
	if err != nil || answer != "The user can see 2 notes. Left out 2 the user cleared. Don't send them again in other words. No longer shown: \"old\"." {
		t.Fatalf("answer %q, error %v", answer, err)
	}
	if !slices.Equal(next.Notes, []string{"x", "y"}) || next.At != 9 || next.Session != "s1" || !slices.Equal(next.Cleared, []string{"gone", "gone2"}) {
		t.Fatalf("next %+v: the same note twice is kept once", next)
	}
	if rec.AgentNotes.Notes[0] != "old" {
		t.Fatal("the record was changed")
	}
	_, answer, _ = applyAgentNotes(rec, []string{"gone", "gone2"}, 9)
	if answer != "No notes to show. Left out 2 the user cleared. Don't send them again in other words. No longer shown: \"old\"." {
		t.Fatalf("answer %q", answer)
	}
	if _, _, err := applyAgentNotes(store.TabRecord{}, []string{"a"}, 9); err == nil {
		t.Fatal("a shell was given notes")
	}
	// Notes cleared in another session are not carried to this one.
	rec.Claude = &claude.Session{ID: "s2"}
	next, answer, _ = applyAgentNotes(rec, []string{"gone"}, 9)
	if answer != "The user can see 1 note." || next.Session != "s2" || len(next.Cleared) != 0 {
		t.Fatalf("new session: %q %+v", answer, next)
	}
}

func TestSessionNotesGoneTab(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	closeAndWait(t, ts, id)
	if got, fail := setNotes(t, srv, id, "a"); fail == "" {
		t.Fatalf("a tab that has gone answered %q", got)
	}
}

func TestSessionNotesClearingStoresTheSession(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	setNotes(t, srv, id, "a")
	ts.update(id, func(r *store.TabRecord) bool { r.AgentNotes.Session = ""; return true })
	ts.ClearAgentNotes(id)
	if s := ts.Get(id).Record.AgentNotes.Session; s != "s1" {
		t.Fatalf("session %q after clearing", s)
	}
}

func TestClearAgentNotesOverTheProtocol(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	go srv.readEvents()
	setNotes(t, srv, id, "a")
	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeClearAgentNotes, Tab: id})
	eventually(t, 5*time.Second, "the notes cleared", func() bool {
		notes, _ := shownNotes(ts, id)
		return len(notes) == 0
	})
	if got := ts.Get(id).Record.AgentNotes.Cleared; !slices.Equal(got, []string{"a"}) {
		t.Fatalf("cleared %v", got)
	}
}

// A set that leaves out notes that were showing says which, as the agent
// may have lost its list (after /compact). An empty list only says it's cleared.
func TestSessionNotesSaysWhichWereDropped(t *testing.T) {
	srv, _, id, _, _ := sessionNotesServer(t)
	setNotes(t, srv, id, "a", "b", "c")
	got, fail := setNotes(t, srv, id, "c", "d")
	if fail != "" || got != `The user can see 2 notes. No longer shown: "a", "b".` {
		t.Fatalf("answer %q, error %q", got, fail)
	}
	if got, _ := setNotes(t, srv, id, "c", "d", "e"); got != "The user can see 3 notes." {
		t.Fatalf("with nothing dropped: %q", got)
	}
	if got, _ := setNotes(t, srv, id); got != "Your notes are cleared." {
		t.Fatalf("an empty list: %q", got)
	}
}
