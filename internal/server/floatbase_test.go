package server

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// This file tests that while a window shows a float over a tab, A is on the
// tab under it, not on the float's owner.

// over shows float at 60×15 over tab base ("" for nothing open under it)
// at 80×24, as the app does, and waits until the server has it.
func (c *testClient) over(srv *Server, float, base string) {
	c.t.Helper()
	under := protocol.ShownTab{Tab: base, Cols: 80, Rows: 24}
	if base == "" {
		under = protocol.ShownTab{}
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{under, {Tab: float, Cols: 60, Rows: 15}}, Focused: float})
	eventually(c.t, 5*time.Second, "the server to show "+float, func() bool { return c.srvFocus(srv) == float && window(srv).shows(float) })
	time.Sleep(50 * time.Millisecond) // for what follows from it
}

// shellOf opens a floating shell of owner's.
func shellOf(t *testing.T, ts *Tabs, owner string) string {
	t.Helper()
	f, err := ts.NewFloat(owner, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	return f.Record.ID
}

// window is the server's side of the only window.
func window(srv *Server) *client { return srv.clientsNow()[0] }

// wantOn checks which tab the window is on, at what size it shows it, and
// in which project.
func wantOn(t *testing.T, srv *Server, when, id string, cols, rows int, project string) {
	t.Helper()
	c := window(srv)
	if got := c.focusedNow(); got != id {
		t.Errorf("%s: on %q, want %q", when, got, id)
	}
	if w, h, _ := c.shownSize(id); w != cols || h != rows {
		t.Errorf("%s: shown at %dx%d, want %dx%d", when, w, h, cols, rows)
	}
	if got := c.projectNow(); got != project {
		t.Errorf("%s: in project %q, want %q", when, got, project)
	}
}

// Typing exit in a shell leaves A on the tab under it, at that tab's own
// size, whoever the shell belongs to.
func TestEndedShellLeavesAOnTheTabUnderIt(t *testing.T) {
	for _, owner := range []string{"harness", "b1"} {
		t.Run(owner, func(t *testing.T) {
			srv, ts, ids, c := projectWindow(t)
			c.show(ids["a2"], 80, 24, ids["a2"])
			c.inProjectNow("sd-616")
			shell := shellOf(t, ts, ids[owner])
			c.over(srv, shell, ids["a2"])
			c.typeText(shell, "exit\r")
			c.focusedOn(ids["a2"])
			wantOn(t, srv, "after exit", ids["a2"], 80, 24, "sd-616")
		})
	}
}

// Two windows showing one shell over different tabs each go back to their
// own.
func TestEndedShellIsDecidedPerWindow(t *testing.T) {
	srv, ts, ids, one := projectWindow(t)
	two := pipeClient(t, srv)
	two.hello()
	shell := shellOf(t, ts, ids["harness"])
	show := func(c *testClient, base string) {
		c.show(shell, 80, 24, base, shell)
		c.next("a screen of the shell", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == shell })
	}
	show(one, ids["a2"])
	show(two, ids["b1"])
	ts.Close(shell)
	one.focusedOn(ids["a2"])
	two.focusedOn(ids["b1"])
}

// A panel, a pin or plugin's space, and a harness dropped down all go back
// to the tab under them too.
func TestEndedFloatsLeaveAOnTheTabUnderThem(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	panel, err := ts.OpenPanel("gone/gone", t.TempDir(), []string{"sleep", "60"}, nil, "Gone")
	if err != nil {
		t.Fatal(err)
	}
	space, err := ts.OpenSpace(ids["b1"], "fake", t.TempDir(), notesSpace, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	for _, id := range []string{panel.Record.ID, space.Record.ID, ids["b2"], ids["harness"]} {
		c.over(srv, id, ids["a2"])
		ts.Close(id)
		c.focusedOn(ids["a2"])
		wantOn(t, srv, id+" ended", ids["a2"], 80, 24, "sd-616")
		c.show(ids["a2"], 80, 24, ids["a2"])
	}
}

// With nothing open under it, a float leaves the window's project alone
// while it shows and when it ends, and focus goes nowhere.
func TestFloatOverNothingLeavesTheProject(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if _, err := srv.work.Create("SD-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "sd-800"}) // which has no tabs
	c.inProjectNow("sd-800")
	for _, owner := range []string{"harness", "b1"} {
		shell := shellOf(t, ts, ids[owner])
		c.over(srv, shell, "")
		if got := window(srv).projectNow(); got != "sd-800" {
			t.Fatalf("%s's shell took the window to %q", owner, got)
		}
		if !srv.shownInWindow(ids[owner]) {
			t.Errorf("with nothing under it, %s's shell doesn't count as %s", owner, owner)
		}
		ts.Close(shell)
		eventually(t, 5*time.Second, "focus to leave the shell", func() bool { return c.srvFocus(srv) != shell })
		time.Sleep(100 * time.Millisecond)
		wantOn(t, srv, owner+"'s shell ended", "", 0, 0, "sd-800")
	}
}

// With the tab under it gone as well, the window goes to another tab of its
// project, not to the float's owner.
func TestEndedShellWithItsTabGoneStaysInTheProject(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	shell := shellOf(t, ts, ids["harness"])
	c.over(srv, shell, ids["a2"])
	ts.Close(ids["a2"])
	c.next("the tabs without a2", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && !slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.ID == ids["a2"] })
	})
	ts.Close(shell)
	c.focusedOn(ids["main"])
	if got := window(srv).projectNow(); got != "sd-616" {
		t.Fatalf("in project %q, want sd-616", got)
	}
}

// A shell owned by a session in another project doesn't take the window
// there, and next goes on from the tab under it.
func TestShellOfAnotherProjectKeepsTheWindowsProject(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("sd-616")
	shell := shellOf(t, ts, ids["b1"])
	c.over(srv, shell, ids["main"])
	if got := window(srv).projectNow(); got != "sd-616" {
		t.Fatalf("the shell took the window to %q", got)
	}
	// Nor does its owner moving project.
	ts.update(ids["b1"], func(r *store.TabRecord) bool { r.ProjectID = ""; return true })
	c.next("the tabs with b1 at the top level", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.ID == ids["b1"] && i.ProjectID == "" })
	})
	time.Sleep(100 * time.Millisecond)
	if got := window(srv).projectNow(); got != "sd-616" {
		t.Fatalf("the shell's owner moving took the window to %q", got)
	}
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["a2"])
	wantOn(t, srv, "next", ids["a2"], 80, 24, "sd-616")

	// The tab under it moving does.
	c.over(srv, shell, ids["a2"])
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.ProjectID = "sd-700"; return true })
	c.inProjectNow("sd-700")
}

// A shell of the main harness's isn't the harness: its flag stays lit, its
// offers stay waiting, it doesn't count as on screen, and plugins and
// anything asking which tab A is on are told the tab under the shell. A
// harness dropped down is the harness, and puts its flag out.
func TestShellOfTheHarnessIsNotTheHarness(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	h := ids["harness"]
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	if _, fail := lookCall(t, srv, h, "Needs your OK"); fail != "" {
		t.Fatal(fail)
	}
	shell := shellOf(t, ts, h)
	c.over(srv, shell, ids["a2"])
	if line, _ := look(ts, h); line != "Needs your OK" {
		t.Errorf("the shell put the harness's flag out (%q)", line)
	}
	if srv.shownInWindow(h) || len(srv.windowsOn(h)) != 0 {
		t.Error("the harness counts as on screen under its shell")
	}
	if !srv.shownInWindow(shell) || !srv.shownInWindow(ids["a2"]) || len(srv.windowsOn(ids["a2"])) != 1 {
		t.Error("the shell and the tab under it don't count as on screen")
	}
	w := window(srv)
	srv.mu.Lock()
	sent := srv.focusSent[w]
	srv.mu.Unlock()
	if sent != ids["a2"] {
		t.Errorf("plugins were told the window is on %q, want a2", sent)
	}

	// Leaving the shell isn't having been with the harness.
	c.show(ids["a2"], 80, 24, ids["a2"])
	eventually(t, 5*time.Second, "the shell to go from view", func() bool { return !srv.shownInWindow(shell) })
	srv.harnessMu.Lock()
	shown := srv.harnessShown
	srv.harnessMu.Unlock()
	if !shown.IsZero() {
		t.Error("leaving the shell counted as having been with the harness")
	}

	c.over(srv, h, ids["a2"])
	eventually(t, 5*time.Second, "the harness's flag to go out", func() bool { line, _ := look(ts, h); return line == "" })
	if !srv.shownInWindow(h) || len(srv.windowsOn(h)) != 1 {
		t.Error("the harness dropped down doesn't count as on screen")
	}
	if got := window(srv).projectNow(); got != "sd-616" {
		t.Errorf("the harness took the window to %q", got)
	}
}

// A new shell starts in the folder of the tab the window names, else in its
// owner's, and a new tab opened from a shell goes by the tab under it.
func TestNewShellStartsInTheNamedTabsFolder(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	real := func(dir string) string { d, _ := filepath.EvalSymlinks(dir); return d }
	named, err := ts.New("command", t.TempDir(), "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c2 := range []struct{ name, tab, want string }{
		{"named", named.Record.ID, named.Record.ID},
		{"none named", "", ids["harness"]},
		{"one that has gone", "gone", ids["harness"]},
	} {
		got := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, Kind: "shell", FloatOf: ids["harness"], Another: true, Tab: c2.tab})
		if r, want := ts.Get(got).Record, ts.Get(c2.want).Record.Cwd; real(r.Cwd) != real(want) || r.FloatOf != ids["harness"] {
			t.Errorf("%s: the shell %+v, want one of the harness's in %s", c2.name, r, want)
		}
	}

	shell := shellOf(t, ts, ids["harness"])
	c.over(srv, shell, ids["a2"])
	added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, Kind: "command", Argv: []string{"sleep", "60"}})
	if r := ts.Get(added).Record; r.Parent != ids["a2"] || r.ProjectID != "sd-616" {
		t.Errorf("the new tab %+v, want it under a2", r)
	}
}

// A Claude asking in a shell A is looking at doesn't notify, though the
// shell's owner isn't what A is on.
func TestNoNotifyFromTheShellAIsLookingAt(t *testing.T) {
	srv, ts, n, owner, other := notifyServer(t, true)
	c := pipeClient(t, srv)
	c.hello()
	shell := shellOf(t, ts, owner)
	c.over(srv, shell, other)
	pid := pidOf(ts, shell)
	mustTake(t, ts, shell, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: t.TempDir()})
	mustTake(t, ts, shell, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Which region?"})
	if got := n.take(); len(got) != 0 {
		t.Errorf("the shell A is looking at notified %q", got)
	}
	// Its owner does: A isn't on that.
	pid = pidOf(ts, owner)
	mustTake(t, ts, owner, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: t.TempDir()})
	mustTake(t, ts, owner, pid, claude.Event{Name: "Notification", SessionID: "s2", Message: "Approve?"})
	if got := n.take(); len(got) != 1 {
		t.Errorf("the shell's owner notified %q, want once", got)
	}
}

// Claude in a scratch shell flags the shell, not the session that opened
// it. Showing the shell puts its flag out and leaves its owner's alone.
func TestLookInAShellFlagsTheShell(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	b1 := ids["b1"]
	shell := shellOf(t, ts, b1)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	for id, line := range map[string]string{b1: "Which region?", shell: "Run it?"} {
		if got, fail := lookCall(t, srv, id, line); got != "flagged" || fail != "" {
			t.Fatalf("look from %s answered %q, %q", id, got, fail)
		}
	}
	want := func(when, owners, shells string) {
		t.Helper()
		if line, _ := look(ts, b1); line != owners {
			t.Errorf("%s: b1's line is %q, want %q", when, line, owners)
		}
		if line, _ := look(ts, shell); line != shells {
			t.Errorf("%s: the shell's line is %q, want %q", when, line, shells)
		}
	}
	want("flagged", "Which region?", "Run it?")
	tabs := c.next("tabs with the shell lit", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.ID == shell && i.Look == "Run it?" })
	}).Tabs
	if i := slices.IndexFunc(tabs, func(i protocol.TabInfo) bool { return i.ID == shell }); tabs[i].LookAt == 0 {
		t.Error("the window isn't told when the shell was flagged")
	}

	for _, base := range []string{ids["a2"], ""} { // "" with nothing open under it
		ts.flagLook(shell, "Run it?")
		c.over(srv, shell, base)
		want("shown over "+base, "Which region?", "")
		if got, _ := lookCall(t, srv, shell, "And this?"); got != "shown" {
			t.Errorf("look from the shell A is in answered %q", got)
		}
		want("looked over "+base, "Which region?", "")
		c.show(ids["a2"], 80, 24, ids["a2"])
		eventually(t, 5*time.Second, "the shell to go from view", func() bool { return c.srvFocus(srv) == ids["a2"] })
	}
	// Nor over its owner, which A sees once the shell is closed.
	ts.flagLook(shell, "Run it?")
	c.over(srv, shell, b1)
	want("shown over its owner", "Which region?", "")
	c.show(b1, 80, 24, b1)
	eventually(t, 5*time.Second, "b1's flag to go out", func() bool { line, _ := look(ts, b1); return line == "" })
}

// A shell over the tab A is on isn't A being in another shell of that tab's,
// and a plugin's space still stands for its tab.
func TestLookInAnotherShellOrASpace(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	b1 := ids["b1"]
	one, two := shellOf(t, ts, b1), shellOf(t, ts, b1)
	if one == two {
		t.Fatal("the two shells are one")
	}
	c.over(srv, one, b1)
	if got, _ := lookCall(t, srv, two, "Run it?"); got != "flagged" {
		t.Errorf("look from the other shell answered %q", got)
	}
	if line, _ := look(ts, two); line != "Run it?" {
		t.Errorf("the other shell's line is %q", line)
	}
	space, err := ts.OpenSpace(b1, "fake", t.TempDir(), notesSpace, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := lookCall(t, srv, space.Record.ID, "Notes"); got != "shown" {
		t.Errorf("look from b1's space, with A on b1, answered %q", got)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	if got, _ := lookCall(t, srv, space.Record.ID, "Notes"); got != "flagged" {
		t.Errorf("look from b1's space answered %q", got)
	}
	if line, _ := look(ts, b1); line != "Notes" {
		t.Errorf("b1's line is %q, want its space's", line)
	}
}
