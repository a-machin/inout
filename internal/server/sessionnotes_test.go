package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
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
		{[]string{"c"}, "The user can see 1 note."},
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
	if fail != "at most 5 notes: keep the ones the user most needs" {
		t.Fatalf("six notes: %q", fail)
	}
	_, fail = setNotes(t, srv, id, strings.Repeat("x", 161))
	if fail != "note 1 is 161 characters, and the most is 160: shorten it" {
		t.Fatalf("long note: %q", fail)
	}
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"keep"}) {
		t.Fatalf("a refused set changed the notes to %v", notes)
	}
	cjk := strings.Repeat("字", 160)
	if got, fail := setNotes(t, srv, id, cjk); fail != "" || got != "The user can see 1 note." {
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
	if fail != "" || got != "The user can see 1 note. Left out 1 the user cleared." {
		t.Fatalf("answer %q, error %q", got, fail)
	}
	if notes, _ := shownNotes(ts, id); !slices.Equal(notes, []string{"c"}) {
		t.Fatalf("shows %v", notes)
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
