package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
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
