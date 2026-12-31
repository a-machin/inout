package app

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// stripSplit is a1, which has decisions, with another tab in a pane on side.
func stripSplit(t *testing.T, side layout.Side) (*harness, string) {
	t.Helper()
	h := dockWindow(t)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	other := h.otherTab("a1")
	if why := h.m.SplitBeside(other, "a1", side); why != "" {
		t.Fatal(why)
	}
	return h, other
}

// shownSizes is each tab the window shows with its size, in any order.
func (h *harness) shownSizes() map[string][2]int {
	shown, _ := h.m.shown()
	out := map[string][2]int{}
	for _, s := range shown {
		out[s.Tab] = [2]int{s.Cols, s.Rows}
	}
	return out
}

func TestTheStripRunsUnderTheWholeSplit(t *testing.T) {
	h, other := stripSplit(t, layout.SideRight)
	want := map[string][2]int{"a1": {63, 44}, other: {64, 44}, "dt": {129, 1}}
	was := h.shownSizes()
	for tab, size := range want {
		if was[tab] != size {
			t.Fatalf("shown %v, want %v", was, want)
		}
	}
	title := func() string { return strings.Split(h.plain(), "\n")[46] }
	if !strings.Contains(title(), "Decisions · alpha one") || !strings.Contains(title(), "to answer") {
		t.Fatalf("the strip's border says %q", title())
	}
	// other's session has said nothing of its rows, then that it has none.
	h.press("ctrl+shift+l")
	for _, when := range []string{"before it's known", "with none"} {
		if got := h.shownSizes(); len(got) != 3 || got["a1"] != was["a1"] || got[other] != was[other] || got["dt"] != was["dt"] {
			t.Fatalf("%s: shown %v, want %v", when, got, was)
		}
		if !strings.Contains(title(), "Decisions · "+mainHarnessName) || strings.Contains(title(), "to answer") {
			t.Fatalf("%s: the strip's border says %q", when, title())
		}
		h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 0, Focused: other})
	}
	h.srv.take()
	h.press("ctrl+shift+j", "x") // nothing in it to step into
	h.wantSent("in a session with no decisions", "key:"+other)
	h.clicked(100, 48)
	if h.m.dock.in {
		t.Fatal("a click stepped into an empty strip")
	}
}

// The strip calls a main agent what its pane's title does. Every one's key is
// "main", which wouldn't say whose decisions these are.
func TestTheStripNamesAMainAgentAsItsPaneDoes(t *testing.T) {
	h, _ := stripSplit(t, layout.SideRight)
	h.m.allTabs = slices.Clone(h.m.allTabs) // other tests' too
	i := slices.IndexFunc(h.m.allTabs, func(t protocol.TabInfo) bool { return t.ID == "a1" })
	h.m.allTabs[i].Key = "main"
	title, _ := h.m.dockTitle()
	if !strings.HasSuffix(h.m.frameTitle(), projectHarnessName) || !strings.Contains(title, " · "+projectHarnessName) {
		t.Fatalf("the pane says %q and the strip %q", h.m.frameTitle(), title)
	}
}

// Two projects' main agents in one split are told apart by their project, as
// long as the count still fits.
func TestTheStripSaysWhichProjectsPaneItIsFor(t *testing.T) {
	h, other := stripSplit(t, layout.SideDown)
	h.m.allTabs, h.m.projects = slices.Clone(h.m.allTabs), slices.Clone(h.m.projects) // other tests' too
	at := func(id string) *protocol.TabInfo {
		return &h.m.allTabs[slices.IndexFunc(h.m.allTabs, func(t protocol.TabInfo) bool { return t.ID == id })]
	}
	a, b := at("a1"), at(other)
	a.Key, b.Key, b.Role = "main", "main", ""
	title := func() string { s, _ := h.m.dockTitle(); return s }

	b.ProjectID = a.ProjectID
	if got := title(); strings.Contains(got, "Alpha") {
		t.Fatalf("both of one project: %q", got)
	}
	b.ProjectID = "elsewhere"
	if got := title(); !strings.Contains(got, " · Alpha"+crumbSep+projectHarnessName) {
		t.Fatalf("of two projects: %q", got)
	}
	h.m.projects[slices.IndexFunc(h.m.projects, func(p protocol.ProjectInfo) bool { return p.ID == a.ProjectID })].Name = strings.Repeat("long ", 40)
	if got := title(); strings.Contains(got, "long") || !strings.Contains(got, " · "+projectHarnessName) {
		t.Fatalf("without room: %q", got)
	}
}

// Opened, the strip takes no more than leaves every pane its least.
func TestTheOpenStripLeavesThePanesTheirLeast(t *testing.T) {
	h, other := stripSplit(t, layout.SideDown)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 60, Focused: "a1"})
	h.m.dockEnter() // as its own key does
	if !h.m.dock.in {
		t.Fatal("not in the strip")
	}
	got := h.shownSizes()
	if got["dt"][1] < 20 || got["a1"][1] < layout.PaneMinH-2 || got[other][1] < layout.PaneMinH-2 {
		t.Fatalf("shown %v", got)
	}
	if h.m.panes() == nil || h.m.frameColour() != h.m.theme.Border {
		t.Fatal("the split went, or a pane is lit as well as the strip")
	}
}

// Stepping out resizes the panes, so the cell under the press isn't the one the user
// saw: the press only moves the keys.
func TestAClickOnAPaneFromTheStripOnlyMovesTheKeys(t *testing.T) {
	h, other := stripSplit(t, layout.SideDown)
	h.takesMouse("a1", other)
	if !h.m.dockEnter() {
		t.Fatal("not in the strip")
	}
	h.srv.take()
	r := h.m.paneRect(other)
	h.clicked(r.X+5, r.Y+r.H-2)
	if h.m.focused != other || h.m.dock.in {
		t.Fatalf("on %s, in the strip %v", h.m.focused, h.m.dock.in)
	}
	h.wantSent("a click from the strip")
}

// With decisions gone the strip's box stays in a split, but not the keys.
func TestKeysAreHeldWhenASplitsStripEmpties(t *testing.T) {
	h, _ := stripSplit(t, layout.SideRight)
	h.press("ctrl+shift+j", "o", "k")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 0, Focused: "a1"})
	h.press("y")
	h.wantSent("typing as the strip empties")
}

func TestNoPaneThatTheStripLeavesNoRoomFor(t *testing.T) {
	h := dockWindow(t)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 2*layout.PaneMinH + 2}) // two and the bottom bar, but no strip
	if why := h.m.SplitBeside(h.otherTab("a1"), "a1", layout.SideDown); why != noPaneRoom {
		t.Fatalf("said %q, want %q", why, noPaneRoom)
	}
}

func TestOnlyThePaneWithTheKeysIsLit(t *testing.T) {
	h := splitWindow(t)
	lit := func(when string, want bool) {
		t.Helper()
		if got := h.m.frameColour() == h.m.theme.Focus; got != want {
			t.Errorf("%s: lit %v, want %v", when, got, want)
		}
	}
	lit("with the keys", true)
	h.m.Focus(BlockList)
	lit("with the keys in a column", false)
	h.m.Focus(BlockTerminal)
	h.press("ctrl+shift+/")
	if h.m.shell.float == nil {
		h.m.do("help")
	}
	if h.m.shell.float == nil {
		t.Fatal("no float opened")
	}
	lit("under a float", false)
}

// Another pane closing by itself: copy mode's keys are never the program's.
func TestCopyModeWhenAnotherPaneCloses(t *testing.T) {
	without := func(id string) protocol.Message {
		return protocol.Message{Type: protocol.TypeTabs, Tabs: slices.DeleteFunc(slices.Clone(threeTabs), func(t protocol.TabInfo) bool { return t.ID == id })}
	}
	t.Run("and this one grows", func(t *testing.T) {
		h := splitWindow(t)
		h.press("ctrl+b", "[")
		if h.m.mode != modeCopy {
			t.Fatal("not in copy mode")
		}
		h.srv.take()
		h.server(without("b"))
		h.press("j", "y")
		h.wantSent("copy mode's keys")
		if !strings.Contains(h.bar(), typeAgain) {
			t.Fatalf("the bar says %q", h.bar())
		}
	})
	t.Run("and this one keeps its size", func(t *testing.T) {
		h := splitWindow(t)
		h.m.SplitBeside("c", "b", layout.SideDown)
		h.press("ctrl+b", "[")
		h.srv.take()
		h.server(without("c"))
		if h.m.mode != modeCopy {
			t.Fatal("copy mode ended")
		}
		h.press("j")
		h.wantSent("copy mode's keys")
	})
}

// The mark for b's side view wasn't on screen when the user clicked.
func TestAClickOnAPanesTitleDoesntOpenItsView(t *testing.T) {
	h, on, other := splitWithView(t), "a", "b"
	r := h.m.paneRect(on)
	for x := r.X; x < r.X+r.W; x++ {
		h.m.SelectTab(other)
		if x >= r.X+r.W-1-ansi.StringWidth(unsplitLong) && h.m.unsplitAt(x, r.Y) != "" {
			continue // that takes it out of the split
		}
		h.clicked(x, r.Y)
		if h.m.focused != on || h.m.sideCovers() {
			t.Fatalf("a click at %d: on %s, the view covers %v", x, h.m.focused, h.m.sideCovers())
		}
	}
}

// The pane that takes the keys is in another project, and a float is open. The
// window goes to it rather than waiting for the server to say.
func TestAPaneOfAnotherProjectTakesTheKeysUnderAFloat(t *testing.T) {
	h := listWindow(t, "a1")
	if why := h.m.SplitBeside("b1", "a1", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	h.m.openHelp()
	if h.m.shell.float == nil {
		t.Fatal("help didn't open")
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb",
		Tabs: slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "a1" })})
	if h.m.focused != "b1" || h.m.awaiting {
		t.Fatalf("on %s, waiting %v, want b1", h.m.focused, h.m.awaiting)
	}
}

// Only the pane with the keys has a frame. With none of them framed, a line
// still runs between any two, and nothing changes size.
func TestPanesAreToldApartWithoutFrames(t *testing.T) {
	for _, side := range []layout.Side{layout.SideRight, layout.SideDown} {
		h := splitWindow(t)
		h.m.set.Frames = "focused"
		h.m.SplitBeside("b", "a", side)
		sizes := h.shownSizes()
		rows := func() []string { return strings.Split(h.plain(), "\n") }
		cell := func(x, y int) string { return string([]rune(rows()[y])[x]) }
		framed := func(tab string) bool {
			r := h.m.paneRect(tab)
			return cell(r.X, r.Y) == "╭" && cell(r.X, r.Y+r.H-1) == "╰" && cell(r.X, r.Y+3) == "│"
		}
		a, b := h.m.paneRect("a"), h.m.paneRect("b")
		between := func(when string) {
			t.Helper()
			if side == layout.SideRight {
				for y := a.Y + 1; y < a.Y+a.H; y++ {
					if c := cell(a.X+a.W-1, y); c != "│" && c != "╯" {
						t.Fatalf("%s: row %d has %q between the panes", when, y, c)
					}
				}
			} else if row := string([]rune(rows()[b.Y])[b.X : b.X+b.W]); !strings.Contains(row, "────") {
				t.Fatalf("%s: %q between the panes", when, row)
			}
			if got := h.shownSizes(); !maps.Equal(got, sizes) {
				t.Fatalf("%s: sizes %v, were %v", when, got, sizes)
			}
		}
		if !framed("a") || framed("b") {
			t.Fatalf("a framed %v, b %v, want only a", framed("a"), framed("b"))
		}
		between("a has the keys")
		h.m.SelectTab("b")
		if framed("a") || !framed("b") {
			t.Fatal("the frame didn't go with the keys")
		}
		between("b has the keys")
		h.m.Focus(BlockList)
		if framed("a") || framed("b") {
			t.Fatal("a pane is framed with the keys in a column")
		}
		between("a column has the keys")
	}
}

// a1's strip had the keys as help opened over it, and a1 closes. Whatever the
// next session's strip says, its program doesn't have the keys.
func TestAPaneClosingUnderAFloatLeavesTheStrip(t *testing.T) {
	h, other := stripSplit(t, layout.SideRight)
	if !h.m.dockEnter() {
		t.Fatal("not in the strip")
	}
	h.m.openHelp()
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: projectIn(other),
		Tabs: slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "a1" })})
	if s := h.srv.last(t, protocol.TypeShow); h.m.focused != other || s.Strip != "" {
		t.Fatalf("on %s, and the show has the strip as %q", h.m.focused, s.Strip)
	}
	h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: other})
	h.m.stoppedAt = time.Time{}
	h.srv.take()
	h.press("y")
	h.wantSent("typing after it", "key:"+other)
}

// Open or closed a strip of one row is the same size, but copy mode still ends.
func TestSteppingIntoAStripOfOneRowEndsCopyMode(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 1, Focused: "a1"})
	h.server(paneScreen("a1"))
	h.press("ctrl+b", "[")
	if h.m.mode != modeCopy {
		t.Fatal("not in copy mode")
	}
	r, _ := h.m.dockArea()
	h.clicked(r.X+2, r.Y)
	if h.m.mode != modeTab || !h.m.dock.in {
		t.Fatalf("mode %v, in the strip %v", h.m.mode, h.m.dock.in)
	}
}

// Going to an empty project sends no show, from a split or one session, with a
// strip under it and from inside that: the server knows.
func TestAnEmptyProjectFromASplitWithAStrip(t *testing.T) {
	for i, in := range []bool{false, true, false, true} {
		h, _ := stripSplit(t, layout.SideRight)
		if i >= 2 {
			h = dockWindow(t) // one session with a strip, and no split
		}
		if in && !h.m.dockEnter() {
			t.Fatal("not in the strip")
		}
		h.srv.take()
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pc", Tabs: listTabs})
		h.m.syncShow() // as the next thing to change size would
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeShow {
				t.Fatalf("case %d, in the strip %v: sent %+v", i, in, m.Shown)
			}
		}
		if !h.m.nothingOpen() {
			t.Fatal("something is open")
		}
	}
}

// An empty strip's program gets nothing from the mouse.
func TestAnEmptyStripTakesNoMouse(t *testing.T) {
	h, other := stripSplit(t, layout.SideRight)
	h.m.SelectTab(other)
	m := paneScreen("dt")
	m.WantsMouse, m.WantsWheel, m.WantsMotion = true, true, true
	h.server(m)
	h.srv.take()
	r, _ := h.m.dockArea()
	h.clicked(r.X+2, r.Y)
	h.update(tea.MouseWheelMsg{X: r.X + 2, Y: r.Y, Button: tea.MouseWheelUp})
	h.point(r.X+3, r.Y)
	h.wantSent("a click, a notch and a move over it")
}

// The pointer's moves go to the pane with the keys alone, and one the keys
// leave is told the pointer has gone, or what it lit would stay lit.
func TestPointerMovesReachOnlyThePaneWithTheKeys(t *testing.T) {
	h := splitWindow(t)
	for _, tab := range []string{"a", "b"} {
		m := paneScreen(tab)
		m.WantsMouse, m.WantsMotion = true, true
		h.server(m)
	}
	h.srv.take()
	h.point(rightPane.X+5, 8)
	h.wantSent("a move over b")
	h.point(leftPane.X+5, 8)
	h.wantSent("a move over a", "mouse:a")
	h.press("ctrl+shift+l")
	sent := h.srv.take()
	i := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeMouse })
	if i < 0 || sent[i].Tab != "a" || sent[i].Mouse.X != -1 {
		t.Fatalf("a wasn't told the pointer had gone: %q", sentIn(sent))
	}
}

// The strip's program exits and is started again: the panes stay, and none is
// added that would have no room once it's back.
func TestTheSplitStaysAsTheStripRestarts(t *testing.T) {
	exits := protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true}
	least := 2*layout.PaneMinH + 3 // the strip's closed box under them
	for _, room := range []int{0, 1} {
		h := dockWindow(t)
		h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
		h.update(tea.WindowSizeMsg{Width: 200, Height: 50 - h.m.shellLayout().Term.H + least - 1 + room})
		want := noPaneRoom
		if room == 1 {
			want = ""
		}
		other := h.otherTab("a1")
		if room == 0 {
			h.server(exits)
			if h.m.dock.tab != "" {
				t.Fatal("the strip is still there")
			}
		}
		if why := h.m.SplitBeside(other, "a1", layout.SideDown); why != want {
			t.Fatalf("%d rows spare: said %q, want %q", room, why, want)
		}
		if room == 0 {
			continue
		}
		both := func(when string) {
			t.Helper()
			if got := h.shownSizes(); got["a1"] == [2]int{} || got[other] == [2]int{} {
				t.Fatalf("%s: shown %v", when, got)
			}
		}
		both("before")
		h.server(exits)
		both("as it restarts")
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
		both("once it's back")
	}
}

// A strip whose program keeps exiting isn't started again, so no room is kept
// for it.
func TestAStripGivenUpOnKeepsNoRoom(t *testing.T) {
	h := dockWindow(t)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50 - h.m.shellLayout().Term.H + 2*layout.PaneMinH})
	for i := range dockRestarts {
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true})
		if why := h.m.SplitBeside(h.otherTab("a1"), "a1", layout.SideDown); why != noPaneRoom {
			t.Fatalf("exit %d, and it's being started again: said %q", i+1, why)
		}
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true})
	if why := h.m.SplitBeside(h.otherTab("a1"), "a1", layout.SideDown); why != "" {
		t.Fatalf("given up on, and said %q", why)
	}
}

// Nothing is below the strip: prefix and down does no more there than
// ctrl+shift+j, which its program gets.
func TestDownFromTheStripStaysInIt(t *testing.T) {
	h, _ := stripSplit(t, layout.SideDown)
	h.m.dockEnter()
	h.press("ctrl+b", "down")
	if h.m.focused != "a1" || !h.m.dockKeys() {
		t.Fatalf("on %s, in the strip %v", h.m.focused, h.m.dockKeys())
	}
	h.srv.take()
	h.press("ctrl+shift+j")
	h.wantSent("ctrl+shift+j", "key:dt")
}

// With the top bar on, the panes start under it and a click lands in its cell.
func TestPanesUnderTheTopBar(t *testing.T) {
	s := testSettings(t)
	s.TopBar = true
	h := start(t, s, 200, 50, threeTabs)
	for _, tab := range []string{"a", "b", "c"} {
		h.server(paneScreen(tab))
	}
	h.m.SplitBeside("b", "a", layout.SideRight)
	r := h.m.paneRect("b")
	if a := h.m.paneRect("a"); a.Y != 1 || r.Y != 1 || r.H != a.H || a.Y+a.H != h.m.shellLayout().Bar.Y {
		t.Fatalf("a at %v and b at %v", a, r)
	}
	h.takesMouse("a", "b")
	h.update(click(r.X+1+5, r.Y+1+7))
	if m := h.srv.last(t, protocol.TypeMouse); m.Tab != "b" || m.Mouse.X != 5 || m.Mouse.Y != 7 {
		t.Fatalf("%s was told %+v", m.Tab, *m.Mouse)
	}
}
