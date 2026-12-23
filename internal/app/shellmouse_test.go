package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// At 200×50 the shell lays out as: column 1 x 0-31 (Everything y 0-3,
// Projects y 4-47, the foot y 48), column 2 x 32-68 (the list y 0-37, the
// Session block y 38-48), the bottom bar x 0-68 y 49, and the terminal
// x 69-199.

// mouseBlock stands in for a column block: it records the mouse events it
// gets, starts a drag of tab drags as the mouse moves when drags is set, and
// records what's dropped on it.
type mouseBlock struct {
	testBlock
	got     []BlockMouse
	drags   string
	dropped []Drag
	at      [][2]int
}

func (b *mouseBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	b.got = append(b.got, e)
	if e.Kind == MouseMotion && b.drags != "" {
		m.StartDrag(Drag{From: m.shell.drag, Tab: b.drags})
	}
	return nil
}

func (b *mouseBlock) Drop(m *Model, d Drag, x, y int) tea.Cmd {
	b.dropped = append(b.dropped, d)
	b.at = append(b.at, [2]int{x, y})
	return nil
}

func TestClickFocusesEachBlock(t *testing.T) {
	h := listWindow(t, "a1")
	for _, c := range []struct {
		x, y int
		want BlockID
	}{
		{10, 0, BlockEverything}, // its title
		{10, 30, BlockProjects},  // under the last project
		{40, 30, BlockList},      // under the last session
		{40, 45, BlockSession},
		{100, 20, BlockTerminal},
		{0, 20, BlockProjects}, // Projects' left border
		{50, 0, BlockList},     // the list's title
	} {
		h.clicked(c.x, c.y)
		wantFocus(t, h, c.want, "a click at "+strconv.Itoa(c.x)+","+strconv.Itoa(c.y))
	}
}

func TestBlockAt(t *testing.T) {
	h := listWindow(t, "a1")
	for _, c := range []struct {
		x, y   int
		id     BlockID
		ix, iy int
	}{
		{10, 2, BlockEverything, 9, 1},
		{10, 20, BlockProjects, 9, 15},
		{0, 4, BlockProjects, -1, -1}, // its top-left corner
		{40, 5, BlockList, 7, 4},
		{40, 45, BlockSession, 7, 13},
		{70, 1, BlockTerminal, 0, 0},
		{10, 48, BlockNone, 0, 0}, // the foot
		{10, 49, BlockNone, 0, 0}, // the bottom bar
	} {
		id, ix, iy := h.m.BlockAt(c.x, c.y)
		if id != c.id || (id != BlockNone && (ix != c.ix || iy != c.iy)) {
			t.Errorf("BlockAt(%d, %d) = %v %d,%d, want %v %d,%d", c.x, c.y, id, ix, iy, c.id, c.ix, c.iy)
		}
	}
}

// A click on a project in column 1 switches the screen to it and, as enter
// does, moves focus into column 2.
func TestClickProjectRowSwitches(t *testing.T) {
	h := listWindow(t, "a1")
	h.clicked(10, 9) // Beta: ✳ Harness y 5, ⌂ Top level 6, No repo 7, Alpha 8, Beta 9
	h.follow(listTabs)
	wantOn(t, h, "pb", "b3", "a click on Beta")
	wantFocus(t, h, BlockList, "a click on Beta")
}

func TestClickHarnessRowDropsMainHarness(t *testing.T) {
	h := listWindow(t, "a1")
	h.clicked(10, 5)
	if h.srv.last(t, protocol.TypeHarness).Project != "" {
		t.Fatal("a click on ✳ Harness didn't ask for the main harness")
	}
}

// A click on a session in column 2 opens it and gives the terminal focus.
func TestClickSessionRowOpens(t *testing.T) {
	h := listWindow(t, "a1")
	// Alpha's list: its name y 1, what it's about 2, its main agent's line 3, a
	// blank row, PROJECT 5, ✳ Harness 6, ✎ Notes 7, # Forum 8, ☐ Board 9, a blank
	// row, SESSIONS 11, a2 12, a1 13.
	h.clicked(40, 12)
	h.follow(listTabs)
	wantOn(t, h, "pa", "a2", "a click on alpha two")
	wantFocus(t, h, BlockTerminal, "a click on a session")
	// SESSIONS is a heading: nothing opens.
	h.clicked(40, 11)
	if s := h.follow(listTabs); shown(s) != "" {
		t.Fatalf("a click on SESSIONS showed %q", shown(s))
	}
	wantFocus(t, h, BlockList, "a click on a heading")
}

// looseTabs is sixty loose tabs: more than column 2's list has rows for.
func looseTabs() []protocol.TabInfo {
	var tabs []protocol.TabInfo
	for i := range 60 {
		tabs = append(tabs, protocol.TabInfo{ID: "t" + strconv.Itoa(i), Name: "tab " + strconv.Itoa(i), Kind: "shell", Order: i})
	}
	return tabs
}

func TestWheelScrollsListWithoutFocus(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 200, 50, nil)
	h.m.openOn = "t0"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: looseTabs()})
	h.plain()
	l := h.m.shell.list
	top, cur := l.top, l.cursor
	h.update(tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelDown})
	wantFocus(t, h, BlockTerminal, "the wheel over column 2")
	h.plain()
	if l.top <= top {
		t.Fatalf("the wheel over column 2 left its top row at %d (was %d)", l.top, top)
	}
	if l.cursor != cur {
		t.Fatalf("the wheel moved the cursor from %d to %d", cur, l.cursor)
	}
	if !strings.Contains(col2Text(h), "tab "+strconv.Itoa(l.top)) || strings.Contains(col2Text(h), "tab 0\n") {
		t.Fatalf("column 2 after the wheel:\n%s", col2Text(h))
	}
	h.update(tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelUp})
	h.plain()
	if l.top != top {
		t.Fatalf("the wheel back up left the top row at %d, want %d", l.top, top)
	}
	// The terminal wasn't scrolled.
	if h.m.scroll.on {
		t.Fatal("the wheel over column 2 scrolled the terminal")
	}
}

// barX is where text starts in the bottom bar, in cells.
func barX(t *testing.T, h *harness, text string) int {
	t.Helper()
	rows := strings.Split(h.plain(), "\n")
	bar := []rune(rows[49])
	at := strings.Index(string(bar), text)
	if at < 0 {
		t.Fatalf("the bottom bar has no %q: %q", text, string(bar))
	}
	return len([]rune(string(bar)[:at]))
}

func TestHintClickActsWithoutFocus(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+b")
	wantFocus(t, h, BlockList, "ctrl+shift+b")
	// A hint with no action, j/k switch, does nothing; focus stays.
	h.clicked(barX(t, h, "switch"), 49)
	wantFocus(t, h, BlockList, "a click on j/k switch")
	// esc back's action is to go back to the terminal.
	h.clicked(barX(t, h, "back"), 49)
	wantFocus(t, h, BlockTerminal, "a click on esc back")
	h.m.barChanged = time.Time{} // some time later
	h.clicked(barX(t, h, "palette"), 49)
	if !h.m.paletteUp() {
		t.Fatalf("a click on the palette hint opened %v", h.m.OpenFloatNow())
	}
	wantFocus(t, h, BlockTerminal, "a click on the palette hint")
}

func TestHintAtMatchesDrawnHints(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.notice = "Search isn't built yet (1H)"
	for _, label := range []string{"prefix", "palette", "help"} {
		x := barX(t, h, label)
		if hint, ok := h.m.hintAt(x); !ok || hint.Label != label {
			t.Fatalf("hintAt(%d) = %+v %v, want %q", x, hint, ok, label)
		}
	}
	if _, ok := h.m.hintAt(0); ok {
		t.Fatal("the notice is a hint")
	}
	h.press("ctrl+b")
	if _, ok := h.m.hintAt(barX(t, h, "waiting")); ok {
		t.Fatal("the prefix's line has hints")
	}
}

func TestFootClickOpensHelp(t *testing.T) {
	h := listWindow(t, "a1")
	h.clicked(3, 48)
	if !h.m.helpUp() {
		t.Fatalf("a click on the foot's help opened %v", h.m.OpenFloatNow())
	}
	wantFocus(t, h, BlockTerminal, "a click on the foot")
}

func TestDragGoesToPressedBlock(t *testing.T) {
	h := listWindow(t, "a1")
	b := &mouseBlock{}
	stand(h, BlockProjects, b)
	h.update(click(10, 20))
	h.update(drag(40, 20))
	h.update(release(40, 21))
	wantFocus(t, h, BlockProjects, "a press in Projects")
	want := []BlockMouse{
		{X: 9, Y: 15, WinX: 10, WinY: 20, Kind: MousePress, Button: tea.MouseLeft},
		{X: 39, Y: 15, WinX: 40, WinY: 20, Kind: MouseMotion, Button: tea.MouseLeft},
		{X: 39, Y: 16, WinX: 40, WinY: 21, Kind: MouseRelease, Button: tea.MouseLeft},
	}
	if len(b.got) != len(want) {
		t.Fatalf("Projects got %+v, want %+v", b.got, want)
	}
	for i := range want {
		if b.got[i] != want[i] {
			t.Fatalf("event %d is %+v, want %+v", i, b.got[i], want[i])
		}
	}
	if h.m.shell.drag != BlockNone {
		t.Fatal("the press is still held after its release")
	}
	// A press on the border focuses and gives the block nothing.
	h.press("ctrl+shift+l")
	b.got = nil
	h.clicked(0, 20)
	wantFocus(t, h, BlockProjects, "a press on Projects' border")
	if len(b.got) != 0 {
		t.Fatalf("a press on the border reached the block: %+v", b.got)
	}
}

func TestDropOnOtherBlock(t *testing.T) {
	h := listWindow(t, "a1")
	from, to := &mouseBlock{drags: "a1"}, &mouseBlock{}
	stand(h, BlockList, from)
	stand(h, BlockProjects, to)
	h.update(click(40, 20))
	h.update(drag(20, 20))
	h.update(release(10, 20))
	if len(to.dropped) != 1 || to.dropped[0] != (Drag{From: BlockList, Tab: "a1"}) || to.at[0] != [2]int{9, 15} {
		t.Fatalf("Projects had %+v dropped at %v", to.dropped, to.at)
	}
	// Let go over the block it came from, or with no drag started, nothing drops.
	h.update(click(40, 20))
	h.update(drag(41, 20))
	h.update(release(41, 21))
	if len(from.dropped) != 0 {
		t.Fatalf("the list had %+v dropped on itself", from.dropped)
	}
	plain := &mouseBlock{}
	stand(h, BlockList, plain)
	h.update(click(40, 20))
	h.update(drag(20, 20))
	h.update(release(10, 20))
	if len(to.dropped) != 1 {
		t.Fatalf("a release with no drag dropped %+v", to.dropped[1:])
	}
}

// A press whose release never came doesn't hold the next one: that goes to
// the block it's on.
func TestNextPressEndsAStaleOne(t *testing.T) {
	h := shellHarness(t)
	col1, col2 := &mouseBlock{}, &mouseBlock{}
	stand(h, BlockProjects, col1)
	stand(h, BlockList, col2)
	h.update(click(10, 20))
	col1.got = nil
	h.clicked(40, 20)
	if len(col1.got) != 0 || len(col2.got) != 2 {
		t.Fatalf("Projects got %+v and the list %+v; want the press and release on the list", col1.got, col2.got)
	}
	if h.m.shell.drag != BlockNone {
		t.Fatal("a press is still held")
	}
}
