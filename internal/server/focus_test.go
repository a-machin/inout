package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// focusEcho is a program that asks for focus events (DECSET 1004) and then
// echoes what it gets, so ESC [ I shows on its screen as ^[[I.
var focusEcho = []string{"sh", "-c", `printf '\033[?1004hready'; exec cat -v`}

// plainEcho echoes what it gets without asking for focus events.
var plainEcho = []string{"sh", "-c", `printf ready; exec cat -v`}

// screenOf is tab id's screen as one string.
func screenOf(ts *Tabs, id string) string {
	tab := ts.Get(id)
	if tab == nil {
		return ""
	}
	lines, _, _ := tab.Term.Screen()
	return strings.Join(lines, "\n")
}

// waitReports waits for tab id's screen to show exactly want in focus
// reports (^[[I and ^[[O, in order), then checks no more come.
func waitReports(t *testing.T, ts *Tabs, id, want string) {
	t.Helper()
	reports := func() string {
		s := screenOf(ts, id)
		var got strings.Builder
		for i := 0; i+4 <= len(s); i++ {
			if s[i:i+3] == "^[[" && (s[i+3] == 'I' || s[i+3] == 'O') {
				got.WriteString(s[i : i+4])
			}
		}
		return got.String()
	}
	eventually(t, 5*time.Second, "focus reports "+want, func() bool { return reports() == want })
	time.Sleep(150 * time.Millisecond)
	if got := reports(); got != want {
		t.Fatalf("focus reports %q, want %q", got, want)
	}
}

// newEcho starts a command tab running argv and gives its id.
func newEcho(t *testing.T, ts *Tabs, dir string, argv []string) string {
	t.Helper()
	tab, err := ts.New("command", dir, "", argv)
	if err != nil {
		t.Fatal(err)
	}
	return tab.Record.ID
}

// waitAsked waits until tab id's program is ready: it has turned on focus
// events if it asks for them.
func waitAsked(t *testing.T, ts *Tabs, id string) {
	t.Helper()
	eventually(t, 5*time.Second, "the program to be ready", func() bool {
		return strings.Contains(screenOf(ts, id), "ready")
	})
}

// A popover hidden and shown again over the same tab is told so: ESC [ O
// when it is hidden, ESC [ I when it shows again. The tab under it didn't
// ask for focus events, so it gets nothing.
func TestPopoverReshownGetsFocusIn(t *testing.T) {
	dir := setup(t)
	data := t.TempDir()
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	owner, err := ts.New("command", dir, "", plainEcho)
	if err != nil {
		t.Fatal(err)
	}
	id := owner.Record.ID
	pop := notesSpace
	pop.ID, pop.Kind, pop.Width, pop.Height, pop.Command = "fake.pop", plugin.SpaceKindPopover, 40, 8, focusEcho
	p, err := ts.OpenSpace(id, "fake", data, pop, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	pid := p.Record.ID
	waitAsked(t, ts, pid)

	w := pipeClient(t, srv)
	w.hello()
	w.show(id, 80, 24, id)
	w.show(pid, 40, 8, id, pid)
	waitReports(t, ts, pid, "^[[I")
	w.show(id, 80, 24, id)
	waitReports(t, ts, pid, "^[[I^[[O")
	w.show(pid, 40, 8, id, pid)
	waitReports(t, ts, pid, "^[[I^[[O^[[I")
	waitReports(t, ts, id, "")
}

// Switching tabs tells the tab left ESC [ O and the tab gone to ESC [ I; a
// page of the window's own over a tab counts as leaving it.
func TestTabSwitchSendsFocus(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	x, y := newEcho(t, ts, dir, focusEcho), newEcho(t, ts, dir, focusEcho)
	waitAsked(t, ts, x)
	waitAsked(t, ts, y)

	w := pipeClient(t, srv)
	w.hello()
	w.show(x, 80, 24, x)
	waitReports(t, ts, x, "^[[I")
	w.show(y, 80, 24, y)
	waitReports(t, ts, x, "^[[I^[[O")
	waitReports(t, ts, y, "^[[I")
	w.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: y, Cols: 80, Rows: 24}}, Focused: y, Covered: true})
	waitReports(t, ts, y, "^[[I^[[O")
	w.show(y, 80, 24, y)
	waitReports(t, ts, y, "^[[I^[[O^[[I")
}

// With two windows on a tab, it stays focused until neither shows it, and
// a window closing counts as leaving.
func TestFocusAcrossWindows(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	x, y := newEcho(t, ts, dir, focusEcho), newEcho(t, ts, dir, plainEcho)
	waitAsked(t, ts, x)

	one := pipeClient(t, srv)
	one.hello()
	two := pipeClient(t, srv)
	two.hello()
	one.show(x, 80, 24, x)
	waitReports(t, ts, x, "^[[I")
	two.show(x, 80, 24, x)
	waitReports(t, ts, x, "^[[I")
	one.show(y, 80, 24, y)
	waitReports(t, ts, x, "^[[I")
	two.conn.Close()
	waitReports(t, ts, x, "^[[I^[[O")
}

// A focused float that closes leaves its window on the tab under it, which
// is told it was shown again; the report for the float, now gone, goes
// nowhere.
func TestClosedFloatGivesFocusBack(t *testing.T) {
	dir := setup(t)
	data := t.TempDir()
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	id := newEcho(t, ts, dir, focusEcho)
	sp := notesSpace
	sp.Command = focusEcho
	f, err := ts.OpenSpace(id, "fake", data, sp, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	fid := f.Record.ID
	waitAsked(t, ts, id)
	waitAsked(t, ts, fid)

	w := pipeClient(t, srv)
	w.hello()
	w.show(id, 80, 24, id)
	waitReports(t, ts, id, "^[[I")
	w.show(fid, 60, 16, id, fid)
	waitReports(t, ts, id, "^[[I^[[O")
	waitReports(t, ts, fid, "^[[I")
	ts.Close(fid)
	eventually(t, 5*time.Second, "the float to go", func() bool { return ts.Get(fid) == nil })
	w.show(id, 80, 24, id)
	waitReports(t, ts, id, "^[[I^[[O^[[I")
}

// The strip under a session is told when the window's keys come to it and
// when they go, while the session stays the focused tab.
func TestStripIsToldOfTheKeys(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	a, s := newEcho(t, ts, dir, focusEcho), newEcho(t, ts, dir, focusEcho)
	waitAsked(t, ts, a)
	waitAsked(t, ts, s)
	w := pipeClient(t, srv)
	w.hello()
	shown := []protocol.ShownTab{{Tab: a, Cols: 80, Rows: 18}, {Tab: s, Cols: 80, Rows: 4}}
	show := func(strip string, covered bool) {
		w.send(protocol.Message{Type: protocol.TypeShow, Shown: shown, Focused: a, Strip: strip, Covered: covered})
	}
	show("", false)
	waitReports(t, ts, a, "^[[I")
	waitReports(t, ts, s, "")
	show(s, false)
	waitReports(t, ts, s, "^[[I")
	waitReports(t, ts, a, "^[[I")
	show("", false)
	waitReports(t, ts, s, "^[[I^[[O")
	show(s, false)
	waitReports(t, ts, s, "^[[I^[[O^[[I")
	show(s, true) // a page of the window's own is over both
	waitReports(t, ts, s, "^[[I^[[O^[[I^[[O")
	show(s, false)
	waitReports(t, ts, s, "^[[I^[[O^[[I^[[O^[[I")
	w.conn.Close()
	waitReports(t, ts, s, "^[[I^[[O^[[I^[[O^[[I^[[O")
}
