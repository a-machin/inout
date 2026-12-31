package server

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// closedIDs is the old ids of the closed tabs, newest first.
func closedIDs(ts *Tabs) []string {
	var out []string
	for _, c := range ts.ClosedTabs() {
		out = append(out, c.Record.ID)
	}
	return out
}

// closeAndWait closes tab id and waits until it has gone.
func closeAndWait(t *testing.T, ts *Tabs, id string) {
	t.Helper()
	ts.Close(id)
	eventually(t, 5*time.Second, "tab "+id+" to go", func() bool { return ts.Get(id) == nil })
}

// barIDs is the ids of the tabs in the bar, in order.
func barIDs(ts *Tabs) []string { return ids(barTabs(ts.List())) }

func mustNew(t *testing.T, ts *Tabs, kind, cwd, name string, argv ...string) string {
	t.Helper()
	tab, err := ts.New(kind, cwd, name, argv)
	if err != nil {
		t.Fatal(err)
	}
	return tab.Record.ID
}

// A tab A closes, and one whose program exits, go to the front of the list
// with what they were and what they sat after.
func TestClosingATabKeepsIt(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	a := mustNew(t, ts, "shell", dir, "first")
	b := mustNew(t, ts, "shell", dir, "second")
	ts.update(b, func(r *store.TabRecord) bool { r.Group = "deploy"; r.Parent = a; return true })
	closeAndWait(t, ts, b)
	eventually(t, 5*time.Second, "the closed tab to be kept", func() bool { return len(ts.ClosedTabs()) == 1 })
	got := ts.ClosedTabs()[0]
	r := got.Record
	if r.ID != b || r.Name != "second" || !r.Renamed || r.Kind != "shell" || r.Group != "deploy" || r.Parent != a ||
		realPath(t, r.Cwd) != realPath(t, dir) {
		t.Fatalf("kept %+v", r)
	}
	if got.After != a {
		t.Fatalf("after %q, want %q", got.After, a)
	}
	if got.At == 0 || time.Since(time.UnixMilli(got.At)) > time.Minute {
		t.Fatalf("closed at %d", got.At)
	}

	quick := mustNew(t, ts, "command", dir, "", "/bin/sh", "-c", "sleep 0.3")
	eventually(t, 5*time.Second, "the exited tab to be kept", func() bool {
		return slices.Equal(closedIDs(ts), []string{quick, b})
	})
}

// Floats and panels aren't tabs A closes from the bar: they aren't kept.
func TestClosingAFloatOrPanelIsNotKept(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner := mustNew(t, ts, "shell", dir, "")
	float, err := ownedShell(ts, owner, dir)
	if err != nil {
		t.Fatal(err)
	}
	panel, err := ts.OpenPanel("tally/side", dir, []string{"sleep", "60"}, nil, "Side")
	if err != nil {
		t.Fatal(err)
	}
	closeAndWait(t, ts, float.Record.ID)
	closeAndWait(t, ts, panel.Record.ID)
	time.Sleep(100 * time.Millisecond)
	if got := closedIDs(ts); len(got) != 0 {
		t.Fatalf("kept %v", got)
	}
}

// Quitting InOut closes every tab, but they aren't closed tabs: none is kept.
func TestQuitAllKeepsNothing(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	mustNew(t, ts, "shell", dir, "")
	mustNew(t, ts, "shell", dir, "")
	ts.CloseAll()
	if got := closedIDs(ts); len(got) != 0 {
		t.Fatalf("quitting kept %v", got)
	}
	if b, err := os.ReadFile(paths.Closed()); err == nil && string(b) != "[]" {
		t.Fatalf("closed.json holds %s", b)
	}
}

// The list keeps the newest closedKept, and a new server on the same state folder
// has them.
func TestClosedListCapsAndSurvivesRestart(t *testing.T) {
	dir := setup(t)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	real := mustNew(t, ts, "shell", dir, "real one")
	closeAndWait(t, ts, real)
	for i := range closedKept + 5 {
		ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "old" + strconv.Itoa(i), Kind: "shell"}, At: int64(i)})
	}
	if n := len(ts.ClosedTabs()); n != closedKept {
		t.Fatalf("%d kept, want %d", n, closedKept)
	}
	ts.DetachAll()
	ts.closedTabs.close()

	next := newTabs(t)
	got := closedIDs(next)
	if len(got) != closedKept || got[0] != "old"+strconv.Itoa(closedKept+4) || got[closedKept-1] != "old5" {
		t.Fatalf("after a restart: %d kept, from %v to %v", len(got), got[0], got[len(got)-1])
	}
}

// A reopened tab goes after the tab it sat after; failing that, under its
// parent; failing that, after the focused tab.
func TestReopenPlacesTheTab(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)

	// After its old neighbour.
	a := mustNew(t, ts, "shell", dir, "a")
	b := mustNew(t, ts, "shell", dir, "b")
	c := mustNew(t, ts, "shell", dir, "c")
	closeAndWait(t, ts, b)
	got, err := ts.Reopen("", 0, c)
	if err != nil {
		t.Fatal(err)
	}
	b2 := got.Tab.Record.ID
	if bar := barIDs(ts); !slices.Equal(bar, []string{a, b2, c}) {
		t.Fatalf("bar %v, want b back between a and c", bar)
	}
	if got.Tab.Record.Name != "b" || len(ts.ClosedTabs()) != 0 {
		t.Fatalf("reopened %+v, list %v", got.Tab.Record, closedIDs(ts))
	}

	// Under its parent: x sat after its sibling y, which has gone too.
	parent, err := ts.Open(c, Opening{Kind: "shell", Name: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	p := parent.Record.ID
	y, err := ts.Open(p, Opening{Kind: "shell", Name: "y", Under: true})
	if err != nil {
		t.Fatal(err)
	}
	x, err := ts.Open(y.Record.ID, Opening{Kind: "shell", Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	q := mustNew(t, ts, "shell", dir, "q")
	closeAndWait(t, ts, x.Record.ID)
	closeAndWait(t, ts, y.Record.ID)
	got, err = ts.Reopen(x.Record.ID, 0, q)
	if err != nil {
		t.Fatal(err)
	}
	x2 := got.Tab.Record
	if bar := barIDs(ts); !slices.Equal(bar, []string{a, b2, c, p, x2.ID, q}) {
		t.Fatalf("bar %v, want x back under its parent", bar)
	}
	if x2.Parent != p {
		t.Fatalf("parent %q, want %q", x2.Parent, p)
	}

	// After the focused tab: y sat after its parent, which has gone.
	closeAndWait(t, ts, x2.ID)
	closeAndWait(t, ts, p)
	got, err = ts.Reopen(y.Record.ID, 0, b2)
	if err != nil {
		t.Fatal(err)
	}
	y2 := got.Tab.Record
	if bar := barIDs(ts); !slices.Equal(bar, []string{a, b2, y2.ID, c, q}) {
		t.Fatalf("bar %v, want y after the focused tab", bar)
	}
	if y2.Parent != "" {
		t.Fatalf("parent %q, want none: it has gone", y2.Parent)
	}
}

// A Claude tab comes back resuming its conversation, under its name.
func TestReopenResumesClaudeWithItsName(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	id := mustNew(t, ts, "claude", dir, "Plan review")
	sess := ts.Get(id).Record.ClaudeSession
	transcripts(t, ts, sess)
	claudeArgs(t, dir, id)
	closeAndWait(t, ts, id)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if args := claudeArgs(t, dir, got.Tab.Record.ID)[0]; args != "--resume "+sess+" --name=Plan review" {
		t.Fatalf("reopened claude ran with %q", args)
	}
	if r := got.Tab.Record; r.Kind != "claude" || r.ClaudeSession != sess {
		t.Fatalf("reopened %+v", r)
	}
}

// A Claude tab that resumes its conversation shows the notes its agent left.
func TestReopenShowsTheAgentsNotes(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	id := mustNew(t, ts, "claude", dir, "Plan review")
	sess := ts.Get(id).Record.ClaudeSession
	transcripts(t, ts, sess)
	claudeArgs(t, dir, id)
	ts.update(id, func(r *store.TabRecord) bool {
		r.AgentNotes = &store.AgentNotes{Session: sess, Notes: []string{"try the wait"}, At: 7}
		return true
	})
	closeAndWait(t, ts, id)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if notes, at := agentNotesOf(got.Tab.Record); !slices.Equal(notes, []string{"try the wait"}) || at != 7 {
		t.Fatalf("reopened with notes %v at %d", notes, at)
	}
}

// A shell comes back as a fresh shell in its folder: what ran in it isn't
// run again.
func TestReopenShellIsAFreshShell(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "command", dir, "", "sleep", "60")
	closeAndWait(t, ts, id)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Tab.Record; r.Kind != "shell" || !slices.Equal(r.Argv, []string{"/bin/sh", "-l"}) {
		t.Fatalf("reopened %+v", r)
	}
}

// When the conversation is already open in another tab, reopening goes to
// that tab and the entry goes: never two Claudes in one conversation.
func TestReopenGoesToTheSessionAlreadyOpen(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	id := mustNew(t, ts, "claude", dir, "")
	sess := ts.Get(id).Record.ClaudeSession
	transcripts(t, ts, sess)
	closeAndWait(t, ts, id)
	open, err := ts.OpenFor("decisions", "", Opening{Kind: "claude", Resume: sess})
	if err != nil {
		t.Fatal(err)
	}
	before := len(ts.List())
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Existing || got.Tab.Record.ID != open.Record.ID {
		t.Fatalf("got %+v, want the tab already in the session", got)
	}
	if len(ts.List()) != before || len(ts.ClosedTabs()) != 0 {
		t.Fatalf("%d tabs (was %d), list %v", len(ts.List()), before, closedIDs(ts))
	}
}

// The conversation open in another tab is found before the transcript is
// looked for, so one with no transcript yet still goes to that tab rather
// than opening a fresh Claude.
func TestReopenGoesToTheSessionOpenWithNoTranscript(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	id := mustNew(t, ts, "claude", dir, "")
	sess := ts.Get(id).Record.ClaudeSession
	closeAndWait(t, ts, id)
	open, err := ts.OpenFor("decisions", "", Opening{Kind: "claude", Resume: sess})
	if err != nil {
		t.Fatal(err)
	}
	before := len(ts.List())
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Existing || got.Tab.Record.ID != open.Record.ID {
		t.Fatalf("got %+v, want the tab already in the session", got)
	}
	if len(ts.List()) != before {
		t.Fatalf("%d tabs, was %d", len(ts.List()), before)
	}
}

// A shell tab whose Claude stopped without being ended goes to the tab
// already in that conversation too.
func TestReopenedShellResumeGoesToTheSessionAlreadyOpen(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	open := mustNew(t, ts, "claude", dir, "")
	sess := ts.Get(open).Record.ClaudeSession
	ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "old", Kind: "shell", Resume: sess, Cwd: dir,
		Argv: []string{"/bin/sh", "-l"}}})
	got, err := ts.Reopen("old", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Existing || got.Tab.Record.ID != open {
		t.Fatalf("got %+v, want the tab already in the session", got)
	}
}

// A folder that has gone opens the tab in the home folder, and says which.
func TestReopenWhenTheFolderHasGone(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	gone := filepath.Join(dir, "gone")
	if err := os.Mkdir(gone, 0o700); err != nil {
		t.Fatal(err)
	}
	id := mustNew(t, ts, "shell", gone, "")
	closeAndWait(t, ts, id)
	os.Remove(gone)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if got.Tab.Record.Cwd != home || got.Moved != gone {
		t.Fatalf("cwd %q moved %q", got.Tab.Record.Cwd, got.Moved)
	}
}

func TestReopenWithNothingClosed(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	if _, err := ts.Reopen("", 0, ""); !errors.Is(err, errNoClosed) {
		t.Fatalf("err %v, want errNoClosed", err)
	}
}

// Over the protocol: the window that asks gets the reopened tab focused, an
// empty list says so, and every window hears the list change.
func TestReopenOverTheProtocol(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()

	c.send(protocol.Message{Type: protocol.TypeReopen, ID: "reopen-1"})
	none := c.next("the answer", isType(protocol.TypeError))
	if none.Text != "No closed tabs" || none.ID != "reopen-1" { // so the window stops waiting for a tab
		t.Fatalf("answer %+v", none)
	}

	keep := c.newTab("command", "sleep", "60")
	gone := c.newTab("command", "sleep", "60")
	c.show(keep, 60, 15, keep)
	c.send(protocol.Message{Type: protocol.TypeClose, Tab: gone})
	list := c.next("the closed list", func(m protocol.Message) bool {
		return m.Type == protocol.TypeClosedTabs && len(m.Closed) == 1
	})
	if list.Closed[0].ID != gone || list.Closed[0].At == 0 {
		t.Fatalf("closed %+v", list.Closed)
	}

	c.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "ask"})
	if reply := c.next("the reply", func(m protocol.Message) bool { return m.Type == protocol.TypeClosedTabs && m.ID == "ask" }); len(reply.Closed) != 1 {
		t.Fatalf("reply %+v", reply.Closed)
	}

	c.send(protocol.Message{Type: protocol.TypeReopen, Tab: gone})
	s := c.next("a screen that moves focus", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused != "" })
	if s.Focused == keep || s.Focused == gone {
		t.Fatalf("focus went to %s", s.Focused)
	}
	c.mu.Lock()
	listed := slices.ContainsFunc(c.tabs, func(t protocol.TabInfo) bool { return t.ID == s.Focused })
	c.mu.Unlock()
	if !listed {
		t.Fatal("the window was moved to a tab it hadn't been told of")
	}
}

// A reopened tab keeps its notes file and its pins: they are A's.
func TestReopenKeepsNotesAndPins(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "")
	pins := []store.Pin{{ID: "p1", Text: "keep me", At: 1}}
	ts.update(id, func(r *store.TabRecord) bool { r.NoteID, r.Pins = "20261204-ab12", pins; return true })
	closeAndWait(t, ts, id)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Tab.Record; r.NoteID != "20261204-ab12" || len(r.Pins) != 1 || r.Pins[0].Text != "keep me" {
		t.Fatalf("reopened %+v", r)
	}
}

// A Claude whose resume exits straight away (the session can't be resumed)
// isn't kept again, so ctrl+shift+t can't go round in a loop on it.
func TestQuickExitAfterReopenIsNotKeptAgain(t *testing.T) {
	dir := setup(t)
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	// Starts fine as a new session; a resume exits at once.
	script := "#!/bin/sh\ncase \"$1\" in --resume) exit 1;; esac\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ts := newTabs(t)
	id := mustNew(t, ts, "claude", dir, "")
	transcripts(t, ts, ts.Get(id).Record.ClaudeSession)
	closeAndWait(t, ts, id)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the resume to exit", func() bool { return ts.Get(got.Tab.Record.ID) == nil })
	time.Sleep(100 * time.Millisecond)
	if ids := closedIDs(ts); len(ids) != 0 {
		t.Fatalf("kept again: %v", ids)
	}
}

// Falling back to after the focused tab, a tab whose parent has gone takes the
// focused tab's, as a tab opened beside it does. One that had none has none.
func TestReopenAfterFocusedTakesItsParent(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	p := mustNew(t, ts, "shell", dir, "parent")
	child, err := ts.Open(p, Opening{Kind: "shell", Name: "child", Under: true})
	if err != nil {
		t.Fatal(err)
	}
	lone := mustNew(t, ts, "shell", dir, "lone")
	other := mustNew(t, ts, "shell", dir, "other")
	root := mustNew(t, ts, "shell", dir, "root")
	ts.update(other, func(r *store.TabRecord) bool { r.Parent = lone; return true })
	closeAndWait(t, ts, root)
	closeAndWait(t, ts, other) // sat after lone
	closeAndWait(t, ts, lone)
	if got, err := ts.Reopen(root, 0, child.Record.ID); err != nil || got.Tab.Record.Parent != "" {
		t.Fatalf("a tab with no parent: %+v, %v", got, err)
	} else {
		closeAndWait(t, ts, got.Tab.Record.ID)
	}
	got, err := ts.Reopen(other, 0, child.Record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Tab.Record; r.Parent != p {
		t.Fatalf("parent %q, want %q", r.Parent, p)
	}
	if bar := barIDs(ts); !slices.Equal(bar, []string{p, child.Record.ID, got.Tab.Record.ID}) {
		t.Fatalf("bar %v", bar)
	}
}

// A reopened tab keeps its place in the tree: the tabs under it and the
// tabs it opened are its again under its new id, and it keeps who opened
// it and when it was made.
func TestReopenKeepsItsPlaceInTheTree(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	parent := mustNew(t, ts, "shell", dir, "")
	child := mustNew(t, ts, "shell", dir, "")
	ts.update(parent, func(r *store.TabRecord) bool {
		r.Created, r.OpenedBy = 1000, &store.Opener{Tab: "harness", Session: "s-h"}
		return true
	})
	ts.update(child, func(r *store.TabRecord) bool {
		r.Parent, r.OpenedBy = parent, &store.Opener{Tab: parent, Session: "s-main"}
		return true
	})
	closeAndWait(t, ts, parent)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	now := got.Tab.Record
	if got.Was != parent || now.Created != 1000 || now.OpenedBy == nil || *now.OpenedBy != (store.Opener{Tab: "harness", Session: "s-h"}) {
		t.Fatalf("reopened %+v (was %q)", now, got.Was)
	}
	if r := ts.Get(child).Record; r.Parent != now.ID || r.OpenedBy == nil || *r.OpenedBy != (store.Opener{Tab: now.ID, Session: "s-main"}) {
		t.Fatalf("the child names parent %q and opener %+v, want %s", r.Parent, r.OpenedBy, now.ID)
	}
}

// A tab whose project has gone (as live says) comes back at the top
// level, not in the project, nor in the project of the tab A is on.
func TestReopenOutOfAClosedProject(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	ts.onProjects(func(id string) bool { return id == "ab-700" })
	on := mustNew(t, ts, "shell", dir, "")
	ts.update(on, func(r *store.TabRecord) bool { r.ProjectID = "ab-700"; return true })
	for _, project := range []string{"ab-642", "gone"} {
		id := mustNew(t, ts, "shell", dir, "")
		ts.update(id, func(r *store.TabRecord) bool { r.ProjectID, r.Key = project, "1B1"; return true })
		closeAndWait(t, ts, id)
		got, err := ts.Reopen("", 0, on)
		if err != nil {
			t.Fatal(err)
		}
		if r := got.Tab.Record; r.ProjectID != "" || r.Key != "" || r.Parent != "" {
			t.Fatalf("a tab of %s came back with project %q, key %q, parent %q", project, r.ProjectID, r.Key, r.Parent)
		}
	}
}

// A closed tab being reopened when the server stops is still in the saved
// list: it never opened, so it would otherwise be in neither list.
func TestStoppingDuringAReopenKeepsTheClosedTab(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	a := mustNew(t, ts, "shell", dir, "first")
	b := mustNew(t, ts, "shell", dir, "second")
	ts.update(a, func(r *store.TabRecord) bool { r.ProjectID = "p1"; return true })
	for n, id := range []string{a, b} {
		closeAndWait(t, ts, id)
		eventually(t, 5*time.Second, "the closed tab to be kept", func() bool { return len(ts.ClosedTabs()) == n+1 })
	}
	// Reopen asks this part-way, with the tab off the list and not yet open.
	ts.onProjects(func(string) bool {
		if got := closedIDs(ts); !slices.Equal(got, []string{b}) {
			t.Errorf("while it reopens the list is %v, want %v", got, []string{b})
		}
		ts.DetachAll()
		ts.closedTabs.close()
		return true
	})
	if _, err := ts.Reopen(a, 0, ""); !errors.Is(err, errStopping) {
		t.Fatalf("reopening while stopping gave %v", err)
	}
	if got := closedIDs(newTabs(t)); !slices.Equal(got, []string{b, a}) {
		t.Fatalf("the next server has closed tabs %v, want %v", got, []string{b, a})
	}
}

// Once a tab has reopened it is off the saved list too.
func TestReopenedTabLeavesTheSavedList(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "first")
	closeAndWait(t, ts, id)
	eventually(t, 5*time.Second, "the closed tab to be kept", func() bool { return len(ts.ClosedTabs()) == 1 })
	if _, err := ts.Reopen(id, 0, ""); err != nil {
		t.Fatal(err)
	}
	ts.closedTabs.close()
	if got := closedIDs(newTabs(t)); len(got) != 0 {
		t.Fatalf("the next server has closed tabs %v, want none", got)
	}
}

// A server that stops while a reopened tab's program starts leaves the tab
// to the next server as an open one, so it is closed no longer.
func TestStoppingWhileAReopenedTabStartsKeepsItOnce(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "work")
	closeAndWait(t, ts, id)
	eventually(t, 5*time.Second, "the closed tab to be kept", func() bool { return len(ts.ClosedTabs()) == 1 })
	launchedHook(func(string) { ts.DetachAll() })
	t.Cleanup(func() { addLaunched.Store(nil) })
	if _, err := ts.Reopen(id, 0, ""); !errors.Is(err, errStopping) {
		t.Fatalf("reopening while stopping gave %v", err)
	}
	ts.closedTabs.close()
	if got := saved(t); len(got) != 1 || got[0].Name != "work" {
		t.Fatalf("the next server has open tabs %+v, want the reopened one", got)
	}
	if got := closedIDs(newTabs(t)); len(got) != 0 {
		t.Fatalf("the next server also has closed tabs %v", got)
	}
}

// With a full list, a tab that closes while another reopens pushes out the
// oldest, never the one reopening.
func TestAFullListKeepsATabBeingReopened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.json")
	l := loadKept[int](path, "list", 3)
	for i := 1; i <= 3; i++ {
		l.push(i)
	}
	e, end, ok := l.lend(func(i, _ int) bool { return i == 0 })
	if !ok || e != 3 {
		t.Fatalf("lent %d, %v", e, ok)
	}
	l.push(4) // 4 2 1, with 3 lent
	l.wg.Wait()
	if got := loadKept[int](path, "list", 3).list(); len(got) != 3 || !slices.Contains(got, 3) || slices.Contains(got, 1) {
		t.Fatalf("saved %v while 3 is lent, want it kept and 1 gone", got)
	}
	end(true)
	l.close()
	if got := loadKept[int](path, "list", 3).list(); len(got) != 3 || !slices.Contains(got, 3) || slices.Contains(got, 1) {
		t.Fatalf("saved %v once 3 is back, want it kept and 1 gone", got)
	}
}

// A save that fails is tried again, with nothing more changing, and once
// more as the list closes.
func TestAFailedSaveIsTriedAgain(t *testing.T) {
	was := keptRetry
	t.Cleanup(func() { keptRetry = was })
	blocked := func(t *testing.T) (l *keptList[int], path string, unblock func()) {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "state")
		// A file where the folder goes, so no save can work.
		if err := os.WriteFile(dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		path = filepath.Join(dir, "list.json")
		l = &keptList[int]{path: path, what: "list", kept: 3, closing: make(chan struct{})}
		return l, path, func() {
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
		}
	}

	keptRetry = 10 * time.Millisecond
	l, path, unblock := blocked(t)
	l.push(1)
	time.Sleep(50 * time.Millisecond)
	unblock()
	eventually(t, 5*time.Second, "the save to be tried again", func() bool {
		b, err := os.ReadFile(path)
		return err == nil && string(b) == "[1]"
	})
	l.close()

	keptRetry = time.Hour
	l, path, unblock = blocked(t)
	l.push(2)
	eventually(t, 5*time.Second, "the save to fail", func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.dirty && l.writing // also before the first try: closing while one fails still gets a last
	})
	unblock()
	l.close()
	if b, err := os.ReadFile(path); err != nil || string(b) != "[2]" {
		t.Fatalf("after close the file is %q, %v", b, err)
	}

	// With the disk still full, close ends all the same.
	l, _, _ = blocked(t)
	l.push(3)
	done := make(chan struct{})
	go func() { l.close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("close never ended")
	}
}

// goneWorktree is a repo and a folder that was a worktree of it.
func goneWorktree(t *testing.T, dir string) (repo, gone string) {
	t.Helper()
	repo, gone = filepath.Join(dir, "kiln"), filepath.Join(dir, "kiln-fix")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	return repo, gone
}

// A shell, a Claude and one asleep whose worktree has gone stay closed when
// the caller asks first, and then open in the repo's main folder, the Claudes
// in their conversation.
func TestReopenInTheMainFolder(t *testing.T) {
	const session = "11111111-2222-4333-8444-555555555555"
	for name, rec := range map[string]store.TabRecord{
		"shell":  {ID: "was", Name: "zsh", Kind: "shell"},
		"claude": {ID: "was", Name: "Fix the kiln", Kind: "claude", ClaudeSession: session, Claude: &claude.Session{ID: session, State: claude.Done}},
		"asleep": {ID: "was", Name: "Fix the kiln", Kind: "claude", ClaudeSession: session, Asleep: true, Claude: &claude.Session{ID: session, State: claude.Done}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := setup(t)
			repo, gone := goneWorktree(t, dir)
			fakeClaude(t, dir)
			ts := newTabs(t)
			ts.claudeHome = dir
			talks := filepath.Join(dir, ".claude", "projects", "-src-kiln-fix")
			if err := os.MkdirAll(talks, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(talks, session+".jsonl"), []byte("{}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			rec.Cwd, rec.Repo = gone, repo
			ts.closedTabs.push(closedTab{Record: rec, At: time.Now().Unix()})

			_, err := ts.reopen("", 0, "", false, whereAsked, "")
			var ask *goneFolder
			if !errors.As(err, &ask) || ask.Tab != "was" || ask.Was != gone || ask.Dir != repo {
				t.Fatalf("asking first gave %v, %+v", err, ask)
			}
			if got := closedIDs(ts); !slices.Equal(got, []string{"was"}) || len(barIDs(ts)) != 0 {
				t.Fatalf("closed %v, open %v", got, barIDs(ts))
			}
			got, err := ts.reopen("was", 0, "", false, whereInMain, "")
			if err != nil {
				t.Fatal(err)
			}
			r := got.Tab.Record
			if told := strings.Contains(r.StartNote, gone+" has gone"); told != (rec.Kind == "claude") {
				t.Errorf("it's told %q", r.StartNote)
			}
			if r.Cwd != repo || got.Moved != gone {
				t.Fatalf("cwd %q moved %q", r.Cwd, got.Moved)
			}
			if rec.Kind == "claude" && (r.ClaudeSession != session || !r.Asleep && !slices.Contains(r.Argv, session)) {
				t.Fatalf("it isn't in its conversation: %+v", r)
			}
		})
	}
}

// Over the protocol: a window that can ask is asked, and one that can't has it
// opened in the main folder and is told.
func TestReopenAsksTheWindow(t *testing.T) {
	srv, ts, dir := forumServer(t)
	repo, gone := goneWorktree(t, dir)
	add := func(id string) {
		ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: id, Name: "zsh", Kind: "shell", Cwd: gone, Repo: repo}, At: time.Now().Unix()})
	}
	c := pipeClient(t, srv)
	c.hello()
	add("one")
	c.send(protocol.Message{Type: protocol.TypeReopen, ID: "reopen-1", AskFolder: true})
	ask := c.next("the question", isType(protocol.TypeFolderGone))
	if ask.ID != "reopen-1" || ask.Tab != "one" || ask.Path != repo || !strings.Contains(ask.Text, "kiln-fix has gone") || !strings.Contains(ask.Text, "the main folder of its repo") {
		t.Fatalf("asked %+v", ask)
	}
	c.send(protocol.Message{Type: protocol.TypeReopen, ID: "reopen-2", Tab: "one", Path: ask.Path})
	first := c.next("the tab", isType(protocol.TypeNew))
	if r := ts.Get(first.Tab).Record; r.Cwd != repo {
		t.Fatalf("it opened in %s", r.Cwd)
	}
	add("two")
	c.send(protocol.Message{Type: protocol.TypeReopen, ID: "reopen-3"})
	said := c.next("a toast", isType(protocol.TypeToast)) // none for the first, as it was asked
	if !strings.Contains(said.Text, "has gone, so it opened in") || !strings.HasSuffix(said.Text, "/kiln") {
		t.Fatalf("it says %q", said.Text)
	}
}

// A tab whose worktree went before the server restarted still knows its repo.
func TestATabWhoseFolderHasGoneKeepsItsRepo(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	repo, gone := goneWorktree(t, dir)
	id := mustNew(t, ts, "shell", dir, "")
	eventually(t, busy, "its first folder's repo", func() bool { return ts.Get(id).Record.Repo != "" })
	ts.update(id, func(r *store.TabRecord) bool { r.Cwd, r.Repo = gone, repo; return true })
	ts.resolveRepo(id, gone)
	if got := ts.Get(id).Record.Repo; got != repo {
		t.Fatalf("its repo is %q", got)
	}
}
