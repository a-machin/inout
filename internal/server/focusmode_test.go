package server

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// Focus mode is told to every window, a new one included, and only quiets the
// other projects.
func TestFocusModeQuietsTheOtherProjects(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller")
	recipe, err := srv.work.Create("Recipe app", "", srv.clock())
	must(t, err)
	if srv.outOfFocus("login") || srv.tabsMessage(ts.List()).FocusMode != nil {
		t.Fatal("it's on before anyone asked")
	}
	srv.setFocus("no-such-project")
	if srv.focusNow() != nil {
		t.Fatal("it went on a project that isn't there")
	}
	srv.setFocus(recipe.ID)
	if on := srv.tabsMessage(ts.List()).FocusMode; on == nil || on.Project != recipe.ID || on.Since == 0 {
		t.Fatalf("a window is told %+v", on)
	}
	if srv.outOfFocus(recipe.ID) || !srv.outOfFocus("login") || !srv.outOfFocus("") {
		t.Error("it should quiet every session but the project's own")
	}
	login, err := srv.work.Create("Login page", "", srv.clock())
	must(t, err)
	srv.quietBut.mu.Lock()
	srv.quietBut.on = &protocol.Focus{Project: recipe.ID, Since: 100}
	srv.quietBut.mu.Unlock()
	srv.setFocus(login.ID)
	if on := srv.focusNow(); on == nil || on.Project != login.ID || on.Since != 100 {
		t.Errorf("moved to another project it's %+v, want it on since 100 still", on)
	}
	srv.setFocus("")
	if srv.outOfFocus("login") {
		t.Error("it still quiets once it's off")
	}
	_ = ids
}

// joinFocus is a real window opened on a real server with focus mode on project
// pa, where a2 is, and pb's b1 flagged for longest. The window is told to open
// on b1, as a server that doesn't look at focus mode would.
func joinFocus(t *testing.T) *joined {
	t.Helper()
	return joinOn(t, false, "a2", func(j *joined) {
		j.srv.setFocus("pa")
		j.ts.flagLook(j.ids["b1"], "which form?", false)
	})
}

// A window that opens is in the focused project, and the hidden session is
// still waiting.
func TestANewWindowKeepsAHiddenFlag(t *testing.T) {
	j := joinFocus(t)
	want := standing{tab: j.ids["a2"], project: "pa"}
	if w, s := j.agree(want); w != want || s != want {
		t.Errorf("the window is at %+v, the server at %+v, want %+v", w, s, want)
	}
	if j.lit() == "" {
		t.Error("the hidden session's flag went out")
	}
}

// lit is b1's flag, which arriving there puts out.
func (j *joined) lit() string { return j.ts.Get(j.ids["b1"]).Record.Claude.Look }

// The server names no session outside the focused project to a new window.
func TestAWindowIsntSentToAHiddenSession(t *testing.T) {
	j := joinFocus(t)
	if got := j.ts.needsYou(nil); got != j.ids["b1"] {
		t.Fatalf("%q waits longest", got)
	}
	if got := j.ts.needsYou(j.srv.outOfFocus); got != "" {
		t.Errorf("a new window is sent to %q", got)
	}
	j.ts.flagLook(j.ids["a2"], "which till?", false)
	if got := j.ts.needsYou(j.srv.outOfFocus); got != j.ids["a2"] {
		t.Errorf("a new window is sent to %q, want the focused project's", got)
	}
	j.srv.setFocus("")
	if got := j.ts.needsYou(j.srv.outOfFocus); got != j.ids["b1"] {
		t.Errorf("with focus mode off it's sent to %q", got)
	}
}

// The focused project's last session closing leaves nothing open there, and a
// hidden session's flag lit.
func TestTheLastFocusedSessionClosingKeepsAHiddenFlag(t *testing.T) {
	j := joinFocus(t)
	j.put(false)
	for _, tab := range j.ts.Listed() {
		if r := tab.Record; r.ProjectID == "pa" && r.ID != j.ids["a2"] {
			j.ts.Close(r.ID)
		}
	}
	j.ts.Close(j.ids["a2"])
	w, s := j.agree(standing{project: "pa"})
	if want := (standing{project: "pa"}); w != want || s != want {
		t.Errorf("the window is at %+v, the server at %+v, want %+v", w, s, want)
	}
	if j.lit() == "" {
		t.Error("the hidden session's flag went out")
	}
	j.srv.setFocus("")
	if w, s := j.agree(standing{project: "pa"}); w != s || w.tab != "" || j.lit() == "" {
		t.Errorf("leaving focus mode, the window is at %+v, the server at %+v, and the flag says %q", w, s, j.lit())
	}
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
	eventually(t, 5*time.Second, "going there to put the flag out", func() bool { return j.lit() == "" })
}

// Closing one where the user went, in another project, goes past those that wait.
func TestClosingAHiddenSessionPassesThoseThatWait(t *testing.T) {
	j := joinFocus(t)
	made := j.extra("pb")
	j.do(func() tea.Cmd { return j.m.SelectTab(made) })
	j.still(standing{tab: made, project: "pb"})
	j.ts.Close(made)
	w, s := j.agree()
	if w != s || w.project != "pa" || w.tab == "" {
		t.Errorf("the window is at %+v, the server at %+v, want both in pa", w, s)
	}
	if j.lit() == "" {
		t.Error("the hidden session's flag went out")
	}
}

// The server passes the same ones as the window does: a session that waits or
// whose plugin space does, and not one whose pin does.
func TestTheServerPassesTheOnesTheWindowDoes(t *testing.T) {
	j := joinFocus(t)
	b1 := j.ids["b1"]
	lands := func() bool {
		_, in := j.srv.nextInFocus("", nil)
		return len(in([]string{b1})) == 1
	}
	if lands() {
		t.Error("it lands on a flagged one")
	}
	j.ts.takeLook(b1)
	if !lands() {
		t.Error("it passes one that isn't waiting")
	}
	f, err := ownedShell(j.ts, b1, t.TempDir())
	must(t, err)
	j.ts.flagLook(f.Record.ID, "done", false)
	if !lands() {
		t.Error("it passes one for its shell's flag, which going there leaves")
	}
	j.ts.update(f.Record.ID, func(r *store.TabRecord) bool { r.Space = "notes"; return true })
	if lands() {
		t.Error("it lands on one whose plugin space waits")
	}
}
