package server

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// wantOnBoth checks both sides are at want five seconds after the last thing
// the user did, or sooner once they are, and still are after every wait is over.
func (j *joined) wantOnBoth(want standing) {
	j.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	w, s := j.settle(150 * time.Millisecond)
	for (w != want || s != want) && time.Now().Before(deadline) {
		w, s = j.settle(150 * time.Millisecond)
	}
	if w != want || s != want {
		j.t.Errorf("5 seconds on the window is at %+v, the server at %+v, want both at %+v", w, s, want)
		time.Sleep(11 * time.Second)
		j.t.Logf("11 seconds later the window is at %+v, the server at %+v", j.window(), j.server())
	}
}

// The user picks something before the window has heard of a goto: the pick is the
// last thing they did, and stands.
func TestAPickMadeBeforeAGotoIsHeardStands(t *testing.T) {
	for name, c := range map[string]struct {
		pick func(j *joined) tea.Cmd
		want func(j *joined) standing
	}{
		"a session":        {func(j *joined) tea.Cmd { return j.m.SelectTab(j.ids["a2"]) }, func(j *joined) standing { return standing{tab: j.ids["a2"], project: "pa"} }},
		"an empty project": {func(j *joined) tea.Cmd { return j.m.SelectProject("pc") }, func(*joined) standing { return standing{project: "pc"} }},
	} {
		t.Run(name, func(t *testing.T) {
			j := join(t, false)
			defer j.notePrograms()
			j.put(false)
			g := gate(j)
			j.goTo(j.ids["b1"])
			time.Sleep(50 * time.Millisecond) // the screen naming b1 has been written
			j.do(func() tea.Cmd { return c.pick(j) })
			g.openAll()
			j.wantOnBoth(c.want(j))
		})
	}
}

// Everything, the empty project again and Everything, before the server has
// taken any of it: the session Everything shows is open on both sides.
func TestEverythingAfterPickingTheEmptyProjectAgain(t *testing.T) {
	j := join(t, false)
	defer j.notePrograms()
	j.put(true)
	g := gate(j)
	j.do(func() tea.Cmd { return j.m.SelectEverything() })
	j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
	j.do(func() tea.Cmd { return j.m.SelectEverything() })
	g.openAll()
	j.wantOnBoth(standing{tab: j.ids["b1"], project: "pb"})
}

// The empty project is picked twice with a goto between the server taking
// each, and the harness's key pressed: the last pick stands.
func TestAnEmptyProjectPickedRoundAGotoWithAFloat(t *testing.T) {
	j := join(t, false)
	defer j.notePrograms()
	j.ctrl(tea.KeySpace) // so the harness is running
	j.opened()
	j.ctrl(tea.KeySpace)
	j.put(false)
	g := gate(j)
	j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
	g.letAllOut(j, standing{project: "pc"})
	j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
	j.goTo(j.ids["b1"])
	time.Sleep(50 * time.Millisecond) // the screen naming b1 has been written
	j.ctrl(tea.KeySpace)
	g.letAllOut(j, standing{project: "pc"})
	g.openAll()
	w, s := j.settle(150 * time.Millisecond)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		w, s = j.settle(150 * time.Millisecond)
	}
	if w != s || w.tab != "" || w.project != "pc" {
		t.Errorf("5 seconds on the window is at %+v, the server at %+v, want both in pc with nothing open", w, s)
		time.Sleep(11 * time.Second)
		t.Logf("11 seconds later the window is at %+v, the server at %+v", j.window(), j.server())
	}
}

// A goto takes the window to a session just opened in a project that had none,
// and the user picks that project before hearing of either: both are on the session.
func TestPickingTheProjectAGotoWentTo(t *testing.T) {
	j := join(t, false)
	defer j.notePrograms()
	j.put(false)
	g := gate(j)
	tab, err := j.ts.New("command", t.TempDir(), "extra", []string{"sleep", "3000"})
	if err != nil {
		t.Fatal(err)
	}
	inProject(j.ts, tab.Record.ID, "pc", "", "", "")
	j.goTo(tab.Record.ID)
	time.Sleep(50 * time.Millisecond) // the screen naming it has been written
	j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
	g.openAll()
	j.wantOnBoth(standing{tab: tab.Record.ID, project: "pc"})
}
