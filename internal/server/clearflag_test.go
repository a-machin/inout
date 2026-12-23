package server

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

func flagTab(t *testing.T, srv *Server, caller, id, text string) (string, string) {
	t.Helper()
	return opCall(t, srv, "flag-tab", caller, map[string]any{"id": id, "text": text})
}

// The session that raised a flag clears it, with an empty text or with
// nothing but quotes, which is how an agent sometimes gives one.
func TestASessionClearsItsFlag(t *testing.T) {
	for _, empty := range []string{"", " \n", `""`, "''"} {
		srv, ts, id, _, _ := lookServer(t)
		lookCall(t, srv, id, "Which region?")
		if got, fail := lookCall(t, srv, id, empty); fail != "" || got != "cleared" {
			t.Fatalf("clearing with %q answered %q, %q", empty, got, fail)
		}
		if line, flagged := look(ts, id); line != "" || flagged {
			t.Fatalf("after clearing with %q: look %q, flagged %v", empty, line, flagged)
		}
		// Every window is told, so what the Session block keeps of it goes.
		tabs := srv.tabsMessage(ts.List()).Tabs
		if i := slices.IndexFunc(tabs, func(tab protocol.TabInfo) bool { return tab.ID == id }); tabs[i].NeedsAttention() || tabs[i].LookCleared == 0 {
			t.Fatalf("the windows are told %+v", tabs[i])
		}
		if got, _ := lookCall(t, srv, id, empty); got != "no flag is up" {
			t.Fatalf("clearing again answered %q", got)
		}
	}
}

// A main agent clears a flag on any tab, and can then close it. Another
// session can't.
func TestAMainAgentClearsAnyFlag(t *testing.T) {
	srv, ts, dir, main, other := reachServer(t)
	id, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	inElsewhere(ts, id)
	lookCall(t, srv, id, "Which region?")
	if _, fail := flagTab(t, srv, other, id, ""); fail == "" {
		t.Fatal("an ordinary session cleared another's flag")
	}
	if srv.closeHeld(id, false) == nil {
		t.Fatal("a flagged tab could be closed")
	}
	if said, fail := flagTab(t, srv, main, id, ""); fail != "" || said != "cleared" {
		t.Fatalf("a main agent clearing it got %q, %q", said, fail)
	}
	if line, _ := look(ts, id); line != "" {
		t.Fatalf("still flagged %q", line)
	}
	if err := srv.closeHeld(id, false); err != nil {
		t.Fatalf("still held once cleared: %v", err)
	}
	b, err := os.ReadFile(paths.MainAgentActs())
	if err != nil || !strings.Contains(string(b), "cleared the flag") {
		t.Fatalf("the log: %s, %v", b, err)
	}
}

// A flag another session raised on a tab isn't the tab's own to clear.
func TestASessionLeavesAMainAgentsFlag(t *testing.T) {
	srv, ts, dir, main, _ := reachServer(t)
	id, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	const theirs = "Sign in here first"
	flagTab(t, srv, main, id, theirs)
	if _, fail := lookCall(t, srv, id, ""); !strings.Contains(fail, "main agent") {
		t.Fatalf("clearing a main agent's flag said %q", fail)
	}
	if line, _ := look(ts, id); line != theirs {
		t.Fatalf("the flag is now %q", line)
	}
	// Its own goes beside it, and only its own goes when it clears that.
	lookCall(t, srv, id, "Which region?")
	if line, _ := look(ts, id); line != theirs+" · Which region?" {
		t.Fatalf("with both the flag is %q", line)
	}
	if got, fail := lookCall(t, srv, id, ""); got != flagLeft {
		t.Fatalf("clearing its own said %q, %q", got, fail)
	}
	if line, _ := look(ts, id); line != theirs {
		t.Fatalf("then the flag is %q", line)
	}
	if said, _ := flagTab(t, srv, main, id, ""); said != "cleared" {
		t.Fatalf("the main agent clearing it got %q", said)
	}
}

// The notes, still reading a turn as its flag is cleared, don't raise it
// again; what comes of a later turn does.
func TestNotesDontRaiseAClearedFlag(t *testing.T) {
	srv, ts, dir, _, _ := reachServer(t)
	id, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	changeClaude(ts, id, func(c *claude.Session) { c.Since = time.Now().Add(-time.Minute) })
	if srv.flagSettled(id) {
		t.Fatal("settled with no flag cleared")
	}
	lookCall(t, srv, id, "Which region?")
	lookCall(t, srv, id, "")
	if !srv.flagSettled(id) {
		t.Fatal("the cleared flag isn't settled")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.Since = time.Now() })
	if srv.flagSettled(id) {
		t.Fatal("still settled after a later turn")
	}
}

// Clearing a flag leaves whatever else waits on the user.
func TestClearingAFlagLeavesAQuestion(t *testing.T) {
	srv, ts, dir, _, _ := reachServer(t)
	id, _ := sessionTab(t, ts, dir, "1A1", claude.NeedsYou)
	lookCall(t, srv, id, "Which region?")
	lookCall(t, srv, id, "")
	if got := ts.Get(id).Record.Claude.State; got != claude.NeedsYou {
		t.Fatalf("now %q", got)
	}
	if srv.closeHeld(id, false) == nil {
		t.Fatal("a tab with a question up could be closed")
	}
}

// A flag with nothing in it but quotes, saved by an older InOut, goes as the
// server starts, and one that says something stays.
func TestEmptyFlagsGoAtTheStart(t *testing.T) {
	setup(t)
	at := time.Now().Add(-time.Hour)
	flagged := func(id, line string) store.TabRecord {
		return store.TabRecord{ID: id, Kind: "claude", Claude: &claude.Session{State: claude.Done, Look: line, LookAt: at}}
	}
	if err := store.Save(paths.Tabs(), []store.TabRecord{flagged("a", `""`), flagged("b", "Which region?"), {ID: "c", Kind: "shell"}}); err != nil {
		t.Fatal(err)
	}
	got, err := loadRecords()
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Claude.Look != "" || got[1].Claude.Look != "Which region?" {
		t.Fatalf("loaded %q and %q", got[0].Claude.Look, got[1].Claude.Look)
	}
}
