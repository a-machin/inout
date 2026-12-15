package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// listProjects are three projects: Alpha with a forum and two sessions,
// Beta with three sessions (one waiting on A), and Gamma with none.
var listProjects = []protocol.ProjectInfo{
	{ID: "pa", Name: "Alpha"}, {ID: "pb", Name: "Beta", Waiting: 1}, {ID: "pc", Name: "Gamma"},
}

var listTabs = []protocol.TabInfo{
	{ID: "h", Name: "harness", Kind: "claude", Role: "harness", State: "done"},
	{ID: "l1", Name: "notes", Kind: "shell"},
	{ID: "l2", Name: "logs", Kind: "shell"},
	{ID: "fa", Name: "forum", Kind: "forum", ProjectID: "pa"},
	{ID: "am", Name: "planner", Kind: "claude", ProjectID: "pa", Key: "main"},
	{ID: "a1", Name: "alpha one", Kind: "shell", ProjectID: "pa"},
	{ID: "a2", Name: "alpha two", Kind: "claude", ProjectID: "pa", State: "working"},
	{ID: "b1", Name: "beta one", Kind: "shell", ProjectID: "pb"},
	{ID: "b2", Name: "beta two", Kind: "claude", ProjectID: "pb", State: "done", RoleLabel: "Writer"},
	{ID: "b3", Name: "beta three", Kind: "claude", ProjectID: "pb", State: "needs_you"},
}

// listWindow is a 200×50 window on tab id, in its project as the server
// says.
func listWindow(t *testing.T, on string) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 200, 50, nil)
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: projectIn(on)})
	h.srv.take()
	return h
}

// projectIn is tab id's project in listTabs.
func projectIn(id string) string {
	for _, t := range listTabs {
		if t.ID == id {
			return t.ProjectID
		}
	}
	return ""
}

// follow answers what the window sent as the server does: a show of a
// tab moves the window into the tab's project, and a project message
// switches the window to that project (leaving focus where it was when the
// project has no tabs). It gives what was sent.
func (h *harness) follow(tabs []protocol.TabInfo) []protocol.Message {
	h.t.Helper()
	sent := h.srv.take()
	for _, msg := range sent {
		switch msg.Type {
		case protocol.TypeShow:
			if msg.Focused == "" {
				continue // on no tab: the window's project stays
			}
			p := ""
			for _, t := range tabs {
				if t.ID == msg.Focused {
					p = t.ProjectID
				}
			}
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: p})
		case protocol.TypeProject:
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: msg.Project})
		}
	}
	return sent
}

// shown is the tab the last show among sent focused, "" for none.
func shown(sent []protocol.Message) string {
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].Type == protocol.TypeShow {
			return sent[i].Focused
		}
	}
	return ""
}

func wantOn(t *testing.T, h *harness, project, tab, after string) {
	t.Helper()
	if s := h.m.Selection(); s.Project != project || s.Tab != tab {
		t.Fatalf("after %s the window is on %q in %q, want %q in %q", after, s.Tab, s.Project, tab, project)
	}
}

// columnText is column 2's inside (or column 1's, x 0), row by row.
func columnText(h *harness, x, w int) []string {
	var out []string
	for _, row := range strings.Split(h.plain(), "\n") {
		out = append(out, strings.TrimRight(cutCells(row, x, w), " "))
	}
	return out
}

// cutCells is w cells of s from x.
func cutCells(s string, x, w int) string {
	r := []rune(s)
	// The fixtures have no wide characters, so cells are runes.
	if x >= len(r) {
		return ""
	}
	return string(r[x:min(x+w, len(r))])
}

func col2Text(h *harness) string { return strings.Join(columnText(h, 32, 37), "\n") }

// S02: j in column 1 onto a project switches the screen to it, landing on
// the first session column 2 lists (Beta's waiting one).
func TestJKInProjectsSwitchesScreen(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+h", "ctrl+shift+h")
	wantFocus(t, h, BlockProjects, "ctrl+shift+h twice")
	h.press("j")
	sent := h.follow(listTabs)
	if got := shown(sent); got != "b3" {
		t.Fatalf("j onto Beta showed %q, want b3 (sent %+v)", got, sent)
	}
	wantOn(t, h, "pb", "b3", "j onto Beta")
	wantFocus(t, h, BlockProjects, "j onto Beta")
	h.press("k", "k", "k") // Alpha, their heading, ⌂ Top level
	sent = h.follow(listTabs)
	wantOn(t, h, "", "l1", "k k k onto the top level")
	h.press("k")
	if s := h.follow(listTabs); shown(s) != "" {
		t.Fatalf("k onto ✳ Harness showed %q, want nothing", shown(s))
	}
	h.srv.none(t, protocol.TypeHarness)
	wantOn(t, h, "", "l1", "k onto ✳ Harness")
}

func TestProjectRemembersLastSession(t *testing.T) {
	h := listWindow(t, "b1")
	h.press("ctrl+shift+b")
	// SESSIONS: b3 (waiting) first, then b1, b2.
	h.press("j")
	h.follow(listTabs)
	wantOn(t, h, "pb", "b2", "j in Beta's list")
	h.press("ctrl+shift+h")
	h.press("k")
	h.follow(listTabs)
	if s := h.m.Selection(); s.Project != "pa" {
		t.Fatalf("k in column 1 went to %q, want Alpha", s.Project)
	}
	h.press("j")
	sent := h.follow(listTabs)
	if got := shown(sent); got != "b2" {
		t.Fatalf("back to Beta showed %q, want b2, where Beta was", got)
	}
	wantOn(t, h, "pb", "b2", "back to Beta")
}

func TestEnterOnProjectFocusesList(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+h", "ctrl+shift+h", "enter")
	wantFocus(t, h, BlockList, "enter on Alpha")
	h.srv.none(t, protocol.TypeShow)
}

func TestJKInListSwitchesSession(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+b")
	// Alpha: ✳ Harness, # Forum, SESSIONS, 1 a2 (working), 2 a1.
	h.press("k")
	h.follow(listTabs)
	wantOn(t, h, "pa", "a2", "k from a1")
	h.press("k")
	if s := h.follow(listTabs); shown(s) != "" {
		t.Fatalf("k onto SESSIONS showed %q", shown(s))
	}
	h.press("k")
	h.follow(listTabs)
	wantOn(t, h, "pa", "fa", "k onto # Forum")
	h.press("k")
	h.srv.none(t, protocol.TypeHarness)
	wantOn(t, h, "pa", "fa", "k onto ✳ Harness")
	h.press("j", "j", "j", "j")
	h.follow(listTabs)
	wantOn(t, h, "pa", "a1", "j to the last session")
	wantFocus(t, h, BlockList, "j k in the list")
	h.press("enter")
	wantFocus(t, h, BlockTerminal, "enter on a session")
}

func TestTopLevelShowsLooseTabs(t *testing.T) {
	h := listWindow(t, "l1")
	col := col2Text(h)
	if !strings.Contains(col, "TOP LEVEL") || !strings.Contains(col, "1 notes") || !strings.Contains(col, "2 logs") {
		t.Fatalf("column 2 at the top level:\n%s", col)
	}
	for _, not := range []string{"harness", "Harness", "Forum", "SESSIONS", "Alpha"} {
		if strings.Contains(col, not) {
			t.Errorf("column 2 at the top level has %q:\n%s", not, col)
		}
	}
}

func TestEverythingPicksEverythingView(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+h", "ctrl+shift+h", "ctrl+shift+k")
	wantFocus(t, h, BlockEverything, "ctrl+shift+k")
	h.press("g", "g", "enter")
	wantFocus(t, h, BlockList, "enter on All projects")
	if s := h.m.Selection(); s.Scope != ScopeEverything {
		t.Fatalf("enter on All projects: scope %v", s.Scope)
	}
	col := col2Text(h)
	if !strings.Contains(col, "EVERYTHING") {
		t.Fatalf("column 2 isn't titled EVERYTHING:\n%s", col)
	}
	waiting, working, finished := strings.Index(col, "WAITING"), strings.Index(col, "WORKING"), strings.Index(col, "FINISHED")
	if waiting < 0 || working < waiting || finished < working {
		t.Fatalf("column 2 hasn't WAITING, WORKING, FINISHED in order:\n%s", col)
	}
	if b3 := strings.Index(col, "beta three"); b3 < waiting || b3 > working {
		t.Errorf("beta three isn't under WAITING:\n%s", col)
	}
	if a2 := strings.Index(col, "alpha two"); a2 < working || a2 > finished {
		t.Errorf("alpha two isn't under WORKING:\n%s", col)
	}
	if b1 := strings.Index(col, "beta one"); b1 < finished {
		t.Errorf("beta one isn't under FINISHED:\n%s", col)
	}
	if h.m.focusable(BlockSession) {
		t.Error("the Session block can take focus with Everything picked")
	}
	// A session picked from Everything's lists keeps column 2 on them.
	// FINISHED is in the server's order: ... a1, b1, b2.
	h.press("j")
	h.follow(listTabs)
	if s := h.m.Selection(); s.Scope != ScopeEverything || s.Tab != "b1" || s.Project != "pb" {
		t.Fatalf("j in Everything's lists: %+v, want b1 in Beta, still in Everything", s)
	}
	// j past the last row stops: no Session block to go on to.
	h.press("G", "j")
	wantFocus(t, h, BlockList, "j past the last row")
}

func TestEnterOnHarnessRowDropsMainHarness(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+h", "ctrl+shift+h", "g", "g")
	h.srv.none(t, protocol.TypeHarness)
	h.press("enter")
	if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != "" {
		t.Fatalf("enter on column 1's ✳ Harness asked for %q, want the main harness", ask.Project)
	}

	// Column 2's ✳ Harness is the project's.
	h = listWindow(t, "a1")
	h.press("ctrl+shift+b", "g", "g")
	h.srv.none(t, protocol.TypeHarness)
	h.press("enter")
	if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != "pa" {
		t.Fatalf("enter on column 2's ✳ Harness asked for %q, want Alpha", ask.Project)
	}
}

// Review Focus 1: a window resized so the Session block isn't shown moves
// focus off it.
func TestSessionHiddenMovesFocus(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+b", "ctrl+shift+j")
	wantFocus(t, h, BlockSession, "ctrl+shift+j")
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	wantFocus(t, h, BlockTerminal, "resizing to 80×24")

	// Everything picked while on the Session block: focus goes to the list.
	h = listWindow(t, "a1")
	h.press("ctrl+shift+b", "ctrl+shift+j")
	h.m.SelectEverything()
	wantFocus(t, h, BlockList, "Everything picked on the Session block")
}

// Review Focus 2: a project with no tabs picked with j.
func TestEmptyProjectPicked(t *testing.T) {
	h := listWindow(t, "b1")
	h.press("ctrl+shift+h", "ctrl+shift+h", "j")
	sent := h.follow(listTabs)
	if !slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject && m.Project == "pc" }) {
		t.Fatalf("j onto Gamma sent %+v, want a project message for pc", sent)
	}
	if h.m.project != "pc" {
		t.Fatalf("the window is in %q, want Gamma", h.m.project)
	}
	col := col2Text(h)
	list, _, _ := strings.Cut(col, "╰")
	if !strings.Contains(list, "Gamma") || !strings.Contains(list, "SESSIONS") || strings.Contains(list, "beta") {
		t.Fatalf("column 2's list in Gamma:\n%s", list)
	}
	h.press("ctrl+shift+l")
	for _, k := range []string{"j", "k", "G", "g", "g", "enter", "1"} {
		h.press(k)
	}
	h.press("ctrl+shift+h") // back to column 2: no panic on the empty list
}

// Review Focus 3: the open tab closes while column 2 has focus.
func TestOpenTabClosesWhileListFocused(t *testing.T) {
	h := listWindow(t, "b1")
	h.press("ctrl+shift+b", "j")
	h.follow(listTabs)
	wantOn(t, h, "pb", "b2", "j")
	if h.m.shell.lastTab["pb"] != "b2" {
		t.Fatalf("lastTab for Beta is %q, want b2", h.m.shell.lastTab["pb"])
	}
	gone := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "b2" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: gone, Projects: listProjects, Project: "pb"})
	wantFocus(t, h, BlockList, "the open tab closing")
	now := h.m.focused
	if now == "b2" || projectIn(now) != "pb" {
		t.Fatalf("the window is on %q, want another of Beta's", now)
	}
	if got := h.m.shell.lastTab["pb"]; got == "b2" {
		t.Fatal("lastTab still has the closed tab")
	}
	// The highlight is on the new open tab.
	h.plain()
	r, _ := h.m.shell.list.list.row(h.m.shell.list.rows(h.m))
	if r.key != tabRow(now) {
		t.Fatalf("the highlight is on %q, want %q", r.key, tabRow(now))
	}
}

func TestNumberKeysInLists(t *testing.T) {
	h := listWindow(t, "b1")
	h.press("ctrl+shift+b", "3")
	h.follow(listTabs)
	// Beta's sessions: 1 b3 (waiting), 2 b1, 3 b2.
	wantOn(t, h, "pb", "b2", "3 in column 2")

	h.press("ctrl+shift+h", "3")
	h.follow(listTabs)
	// Column 1: 1 ✳ Harness, 2 Alpha, 3 Beta... so 3 is Beta; 2 is Alpha.
	wantOn(t, h, "pb", "b2", "3 in column 1")
	h.press("2")
	h.follow(listTabs)
	if s := h.m.Selection(); s.Project != "pa" {
		t.Fatalf("2 in column 1 went to %q, want Alpha", s.Project)
	}
	h.press("4")
	sent := h.follow(listTabs)
	if !slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject && m.Project == "pc" }) {
		t.Fatalf("4 in column 1 sent %+v, want Gamma", sent)
	}
	h.press("1")
	if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != "" {
		t.Fatalf("1 in column 1 asked for %q, want the main harness", ask.Project)
	}
}

func TestOnSelectFiresOnLocalAndServerMoves(t *testing.T) {
	h := listWindow(t, "a1")
	var got [][2]Selection
	h.m.OnSelect(func(prev, now Selection) { got = append(got, [2]Selection{prev, now}) })
	calls := 0
	h.m.OnSelect(func(prev, now Selection) { calls++ })

	h.m.SelectTab("a2")
	if len(got) != 1 || got[0][0].Tab != "a1" || got[0][1].Tab != "a2" {
		t.Fatalf("SelectTab: %+v", got)
	}
	h.srv.take()
	// The server moves the window on (a goto from elsewhere).
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b1", Focused: "b1"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pb"})
	last := got[len(got)-1][1]
	if last.Tab != "b1" || last.Project != "pb" {
		t.Fatalf("after the server's move the listeners were last told %+v", last)
	}
	h.m.SelectEverything()
	if got[len(got)-1][1].Scope != ScopeEverything {
		t.Fatalf("SelectEverything: %+v", got[len(got)-1])
	}
	if calls != len(got) {
		t.Errorf("the second listener was called %d times, the first %d", calls, len(got))
	}
	// Nothing moved: no call.
	n := len(got)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pb"})
	if len(got) != n {
		t.Errorf("a message that moved nothing told the listeners: %+v", got[n:])
	}
}

func TestSessionBlockShowsOpenSession(t *testing.T) {
	h := listWindow(t, "b2")
	col := col2Text(h)
	if !strings.Contains(col, "beta two · Writer") || !strings.Contains(col, "✓ finished") {
		t.Fatalf("the Session block doesn't show b2's name, role and state:\n%s", col)
	}
}

// An empty project picked: the server leaves focus on the tab of the
// project the window was in, but the terminal has nothing open, and a
// typed key goes nowhere.
func TestEmptyProjectShowsNothingOpen(t *testing.T) {
	h := listWindow(t, "b1")
	h.press("ctrl+shift+h", "ctrl+shift+h", "j")
	h.follow(listTabs)
	if h.m.project != "pc" || h.m.focused != "b1" {
		t.Fatalf("in %q on %q, want Gamma with focus left on b1", h.m.project, h.m.focused)
	}
	h.press("ctrl+shift+l", "ctrl+shift+l")
	wantFocus(t, h, BlockTerminal, "ctrl+shift+l twice")
	view := h.plain()
	if !strings.Contains(view, "╭ Nothing open ") || strings.Contains(view, "Beta › beta one") {
		t.Fatalf("the terminal isn't titled Nothing open:\n%s", view)
	}
	h.press("x")
	h.srv.none(t, protocol.TypeKey)
	h.update(tea.PasteMsg{Content: "hello"})
	h.srv.none(t, protocol.TypePaste)

	// With Everything picked the open tab is any project's: keys go to it.
	h.m.SelectEverything()
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "b1" {
		t.Fatalf("with Everything picked the key went to %q, want b1", k.Tab)
	}
}

// emptyPicked is a window that was on b1 with the empty project Gamma picked.
func emptyPicked(t *testing.T) *harness {
	t.Helper()
	h := listWindow(t, "b1")
	h.press("ctrl+shift+h", "ctrl+shift+h", "j")
	h.follow(listTabs)
	if !h.m.nothingOpen() {
		t.Fatal("nothing should be open")
	}
	return h
}

// With an empty project picked the window tells the server it is on no tab,
// so the session A left notifies A as any other would.
func TestNothingOpenTellsTheServerNoTab(t *testing.T) {
	h := emptyPicked(t)
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "" || len(s.Shown) != 0 {
		t.Fatalf("show %+v, want no tab", s)
	}
	h.m.SelectEverything()
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b1" || len(s.Shown) != 1 {
		t.Fatalf("with Everything picked the show is %+v, want b1", s)
	}
}

// A float showing a tab, over nothing open, has no tab under it.
func TestFloatOverNothingOpen(t *testing.T) {
	h := emptyPicked(t)
	h.m.OpenFloat(&testTabFloat{testFloat: testFloat{name: "f"}, tab: "b2", inner: Rect{X: 80, Y: 10, W: 40, H: 10}})
	s := h.srv.last(t, protocol.TypeShow)
	if s.Focused != "" || len(s.Shown) != 2 || s.Shown[0].Tab != "" || s.Shown[1].Tab != "b2" {
		t.Fatalf("show %+v, want no tab, then b2", s)
	}
}

// Going back to the session left behind, or to another, tells the server,
// and nothing sent after the press takes it back.
func TestGoingFromNothingOpen(t *testing.T) {
	for _, tab := range []string{"b1", "b2"} {
		h := emptyPicked(t)
		h.srv.take()
		h.m.SelectTab(tab)
		h.update(nil)
		if s := h.srv.last(t, protocol.TypeShow); s.Focused != tab {
			t.Fatalf("going to %s: show %+v", tab, s)
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pb"})
		if h.m.nothingOpen() || h.m.Selection().Tab != tab {
			t.Fatalf("after going to %s: %+v", tab, h.m.Selection())
		}
	}
}

// A session starting in the empty project leaves A there with nothing open:
// showing b1 again would pull the window back to b1's project.
func TestSessionStartingInTheEmptyProject(t *testing.T) {
	h := emptyPicked(t)
	h.srv.take()
	tabs := append(slices.Clone(listTabs), protocol.TabInfo{ID: "c1", Name: "gamma one", ProjectID: "pc"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pc"})
	h.srv.none(t, protocol.TypeShow)
	if !h.m.nothingOpen() || h.m.project != "pc" {
		t.Fatalf("in %q, selection %+v, want nothing open in pc", h.m.project, h.m.Selection())
	}
	h.m.SelectProject("pc")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c1" {
		t.Fatalf("picking the project again: show %+v, want c1", s)
	}
}

// With an empty project picked nothing is open, so the selection's Tab is
// empty, for the contract and for what OnSelect hooks receive.
func TestSelectionTabEmptyWhenNothingOpen(t *testing.T) {
	h := listWindow(t, "b1")
	var got []Selection
	h.m.OnSelect(func(prev, now Selection) { got = append(got, now) })
	h.press("ctrl+shift+h", "ctrl+shift+h", "j")
	h.follow(listTabs)
	if !h.m.nothingOpen() {
		t.Fatal("nothing should be open")
	}
	if s := h.m.Selection(); s.Tab != "" || s.Project != "pc" {
		t.Fatalf("Selection %+v, want Tab empty in pc", s)
	}
	if len(got) == 0 || got[len(got)-1].Tab != "" {
		t.Fatalf("OnSelect last told %+v, want Tab empty", got)
	}
}
