package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// paneReaders is a split with a on the left, with the keys, and b on the right,
// each with 200 lines printed: "a001" to "a200" and "b001" to "b200". It
// answers the window's history requests as the server does.
type paneReaders struct {
	*harness
	lines map[string]int // how many each tab has printed
	takes map[string]bool
	keep  int // the most lines of history held, 0 for no limit
}

// dropped is how many lines have gone off the end of tab's history.
func (r *paneReaders) dropped(tab string) int {
	if r.keep == 0 {
		return 0
	}
	return max(r.lines[tab]-paneRows-r.keep, 0)
}

// copyKeys presses keys, each with the rows it asks for.
func (r *paneReaders) copyKeys(names ...string) {
	r.t.Helper()
	for _, n := range names {
		r.update(key(n))
		r.settle()
	}
}

const paneRows = 47 // of each pane's program

func readTwo(t *testing.T, lineNumbers string) *paneReaders {
	t.Helper()
	h := start(t, withLineNumbers(t, lineNumbers), 200, 50, threeTabs)
	r := &paneReaders{harness: h, lines: map[string]int{}, takes: map[string]bool{}}
	for _, tab := range []string{"a", "b", "c"} {
		r.print(tab, 200)
	}
	if why := h.m.SplitBeside("b", "a", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	h.update(nil)
	h.srv.take()
	return r
}

// print has tab's program print n more lines.
func (r *paneReaders) print(tab string, n int) {
	r.t.Helper()
	r.lines[tab] += n
	top := r.lines[tab] - paneRows
	m := protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: paneRows, Full: true, Lines: map[int]string{},
		Cursor: &protocol.Cursor{Y: paneRows - 1}, History: top - r.dropped(tab), Dropped: r.dropped(tab), WantsWheel: r.takes[tab], WantsMouse: r.takes[tab]}
	for y := range paneRows {
		m.Lines[y] = lineText(tab, top+y)
	}
	r.server(m)
	r.settle()
}

func lineText(tab string, line int) string { return fmt.Sprintf("%s%03d", tab, line+1) }

// settle answers history requests until there are none, leaving other messages.
func (r *paneReaders) settle() {
	r.t.Helper()
	for {
		var asked, rest []protocol.Message
		for _, m := range r.srv.take() {
			if m.Type == protocol.TypeHistory {
				asked = append(asked, m)
			} else {
				rest = append(rest, m)
			}
		}
		r.srv.mu.Lock()
		r.srv.sent = append(rest, r.srv.sent...)
		r.srv.mu.Unlock()
		if len(asked) == 0 {
			return
		}
		for _, q := range asked {
			r.server(r.answer(q))
		}
	}
}

func (r *paneReaders) answer(q protocol.Message) protocol.Message {
	held := r.lines[q.Tab]
	if !q.Plain {
		held -= paneRows
	}
	from := min(max(q.From, r.dropped(q.Tab)), held)
	reply := protocol.Message{Type: protocol.TypeHistory, ID: q.ID, Tab: q.Tab, Total: held, From: from, Dropped: r.dropped(q.Tab), Lines: map[int]string{}}
	for i := from; i < min(q.From+q.Count, held); i++ {
		reply.Lines[i] = lineText(q.Tab, i)
		reply.PlainLines = append(reply.PlainLines, protocol.PlainLine{Text: lineText(q.Tab, i)})
	}
	return reply
}

// wheelOver turns the wheel n notches over tab's pane.
func (r *paneReaders) wheelOver(tab string, up bool, n int) {
	r.t.Helper()
	at := r.m.paneRect(tab)
	for range n {
		r.update(wheel(up, at.X+10, at.Y+10))
		r.settle()
	}
}

// wantTop checks that tab's pane shows whole screens of its own lines, the
// first of them line (from 1).
func (r *paneReaders) wantTop(when, tab string, line int) {
	r.t.Helper()
	for y, row := range strings.Split(r.inside(r.m.paneRect(tab)), "\n") {
		words := strings.Fields(row)
		if want := lineText(tab, line-1+y); len(words) == 0 || words[len(words)-1] != want {
			r.t.Fatalf("%s: row %d of pane %s is %q, want %s\n%s", when, y, tab, row, want, r.plain())
		}
	}
}

// title is the top edge of tab's pane.
func (r *paneReaders) title(tab string) string {
	at := r.m.paneRect(tab)
	return cutCells(strings.Split(r.plain(), "\n")[at.Y], at.X, at.W)
}

const liveTop = 200 - paneRows + 1 // the first line on screen after 200

func TestTheWheelScrollsThePaneUnderIt(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 4)
	r.wantTop("wheeled back", "b", liveTop-12)
	r.wantTop("wheeled back in b", "a", liveTop)
	if r.m.focused != "a" {
		t.Fatalf("the wheel moved the keys to %s", r.m.focused)
	}
	if got := r.title("b"); !strings.Contains(got, "12 lines back") {
		t.Errorf("b's title doesn't say how far back it is: %q", got)
	}
	r.wheelOver("b", false, 4)
	r.wantTop("wheeled forward", "b", liveTop)
	if got := r.title("b"); strings.Contains(got, "back") {
		t.Errorf("b is live and its title is %q", got)
	}
	r.wheelOver("b", true, 100)
	r.wantTop("wheeled past the oldest line", "b", 1)
}

func TestPanesScrolledToDifferentPlaces(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("a", true, 2)
	r.wheelOver("b", true, 10)
	r.wantTop("both back", "a", liveTop-6)
	r.wantTop("both back", "b", liveTop-30)
	r.print("a", 25)
	r.print("b", 70)
	r.wantTop("both printed", "a", liveTop-6)
	r.wantTop("both printed", "b", liveTop-30)
	if got := r.title("b"); !strings.Contains(got, "100 lines back") {
		t.Errorf("b's title is %q", got)
	}
}

func TestTypingInOnePaneLeavesAnotherScrolledBack(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 4)
	r.wheelOver("a", true, 4)
	r.srv.take()
	r.press("x")
	r.wantSent("typing in a", "key:a")
	r.wantTop("typed in a", "a", liveTop)
	r.wantTop("typed in a", "b", liveTop-12)
}

func TestTheWheelGoesToTheProgramOfAPaneThatTakesIt(t *testing.T) {
	r := readTwo(t, "off")
	r.takes["b"] = true
	r.print("b", 1)
	r.srv.take()
	r.update(wheel(true, rightPane.X+1+5, 1+8))
	w := r.srv.last(t, protocol.TypeWheel)
	if w.Tab != "b" || !w.Up || w.X != 5 || w.Y != 8 {
		t.Fatalf("wheel %+v", w)
	}
	r.wantTop("b's program has the wheel", "b", liveTop+1)
	if r.m.focused != "a" {
		t.Fatalf("the wheel moved the keys to %s", r.m.focused)
	}
}

// The oldest lines go as the history fills, and with them the place in it.
func TestAPlaceInAPaneThatHasGone(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 100)
	m := paneScreen("b")
	m.Dropped, m.History = 400, 0 // it cleared its history
	r.server(m)
	if got := r.title("b"); strings.Contains(got, "back") {
		t.Fatalf("nothing is left to be back in: %q", got)
	}
}

func TestLineNumbersInAPaneScrolledBack(t *testing.T) {
	r := readTwo(t, "copy")
	r.wheelOver("b", true, 4)
	row := func() string { return strings.Split(r.inside(rightPane), "\n")[0] }
	was := row()
	if words := strings.Fields(was); len(words) != 2 || words[0] != "58" { // the cursor is on line 200, this is 142
		t.Fatalf("the top row is %q", was)
	}
	r.press("ctrl+shift+l")
	if got := row(); got != was {
		t.Fatalf("the keys coming to b moved its text from %q to %q", was, got)
	}
}

func TestAPaneTakesTheKeysWhereItWasScrolledTo(t *testing.T) {
	for name, move := range map[string][]string{"direct": {"ctrl+shift+l"}, "after the prefix": {"ctrl+b", "right"}, "by tab": {"ctrl+shift+n"}} {
		t.Run(name, func(t *testing.T) {
			r := readTwo(t, "off")
			r.wheelOver("a", true, 2)
			r.wheelOver("b", true, 10)
			r.press(move...)
			r.settle()
			if r.m.focused != "b" {
				t.Fatalf("on %s, want b", r.m.focused)
			}
			r.wantTop("the keys moved", "a", liveTop-6)
			r.wantTop("the keys moved", "b", liveTop-30)
			r.print("a", 5)
			r.print("b", 5)
			r.wantTop("both printed", "a", liveTop-6)
			r.wantTop("both printed", "b", liveTop-30)
			r.srv.take()
			r.press("x")
			r.wantSent("a key in b", "key:b")
			r.wantTop("a key in b", "b", liveTop+5)
			r.wantTop("a key in b", "a", liveTop-6)
		})
	}
}

// Rows asked for by one pane come after the keys have moved.
func TestHistoryThatComesAfterTheKeysMoved(t *testing.T) {
	r := readTwo(t, "off")
	for range 5 {
		r.update(wheel(true, leftPane.X+10, 10))
		r.update(wheel(true, rightPane.X+10, 10))
	}
	r.press("ctrl+shift+l")
	r.settle()
	r.wantTop("the rows came", "a", liveTop-15)
	r.wantTop("the rows came", "b", liveTop-15)
}

func TestLeavingCopyModeForAnotherPane(t *testing.T) {
	r := readTwo(t, "off")
	r.press("ctrl+b", "[")
	r.wheelOver("a", true, 3)
	r.press("ctrl+shift+h") // no pane that way
	if r.m.mode != modeCopy || r.m.focused != "a" || r.m.shell.focus != BlockTerminal {
		t.Fatalf("in mode %v on %s", r.m.mode, r.m.focused)
	}
	r.press("ctrl+shift+l")
	r.settle()
	if r.m.mode != modeTab || r.m.copy != nil || r.m.focused != "b" {
		t.Fatalf("in mode %v on %s", r.m.mode, r.m.focused)
	}
	r.wantTop("left copy mode", "a", liveTop-9)
	r.wantTop("left copy mode", "b", liveTop)
	r.press("ctrl+shift+h")
	r.wantTop("back in a", "a", liveTop-9)
}

// The screen copy mode froze has scrolled up meanwhile: a stays on its lines.
func TestLeavingCopyModeAfterMoreWasPrinted(t *testing.T) {
	r := readTwo(t, "off")
	r.press("ctrl+b", "[")
	r.print("a", 20)
	r.clicked(rightPane.X+10, 10)
	r.settle()
	r.wantTop("clicked in b", "a", liveTop)
	if got := r.title("a"); !strings.Contains(got, "20 lines back") {
		t.Fatalf("a's title is %q", got)
	}
}

func TestPanesThatChangeSizeGoBackToLive(t *testing.T) {
	back := func(t *testing.T) *paneReaders {
		r := readTwo(t, "off")
		r.wheelOver("a", true, 2)
		r.wheelOver("b", true, 10)
		return r
	}
	t.Run("adding a pane", func(t *testing.T) {
		r := back(t)
		r.m.SplitBeside("c", "b", layout.SideDown)
		r.update(nil)
		r.wantTop("c under b", "a", liveTop-6)
		if len(r.m.parked) != 0 {
			t.Fatalf("b changed size and is still at %d", r.m.parked["b"].top)
		}
	})
	for name, change := range map[string]func(*paneReaders){
		"the window":        func(r *paneReaders) { r.update(tea.WindowSizeMsg{Width: 210, Height: 50}) },
		"another tab":       func(r *paneReaders) { r.m.SelectTab("c"); r.update(nil) },
		"a rebuilt history": func(r *paneReaders) { r.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withGen("b", 1)}) },
		"out of the split":  func(r *paneReaders) { r.m.LeaveSplit("b"); r.update(nil) },
		"closed": func(r *paneReaders) {
			tabs := slices.DeleteFunc(slices.Clone(threeTabs), func(t protocol.TabInfo) bool { return t.ID == "b" })
			r.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := back(t)
			change(r)
			if len(r.m.parked) != 0 || r.m.offLive() != (name == "a rebuilt history") { // b's own: a keeps its place
				t.Fatalf("still holds places: %v, and the pane with the keys is off its live screen: %v", r.m.parked, r.m.offLive())
			}
		})
	}
}

func TestAReconnectEndsEveryPlace(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 10)
	r.update(reconnectedMsg{r.srv})
	if len(r.m.parked) != 0 {
		t.Fatal("b still has a place in the old server's history")
	}
}

func TestAClickInAPaneKeepsItsPlace(t *testing.T) {
	r := readTwo(t, "copy")
	r.wheelOver("b", true, 4)
	r.wheelOver("a", true, 2)
	r.clicked(rightPane.X+10, 10)
	r.settle()
	if r.m.focused != "b" || r.m.mode != modeTab {
		t.Fatalf("on %s in mode %v", r.m.focused, r.m.mode)
	}
	r.wantTop("clicked in b", "b", liveTop-12)
	r.wantTop("clicked in b", "a", liveTop-6)
	r.clicked(rightPane.X+10, 10)
	r.settle()
	r.wantTop("clicked in b again", "b", liveTop-12)
}

func TestAClickInALivePaneLeavesItLive(t *testing.T) {
	r := readTwo(t, "off")
	r.update(click(rightPane.X+10, 10))
	r.print("b", 3)
	r.update(release(rightPane.X+10, 10))
	r.settle()
	r.wantTop("clicked in b", "b", liveTop+3)
	if r.m.offLive() {
		t.Fatal("a click left b scrolled back")
	}
}

func TestASelectionStopsAtItsPanesEdge(t *testing.T) {
	r := readTwo(t, "off")
	r.update(click(leftPane.X+1, 1))
	r.update(drag(rightPane.X+30, 2)) // over b, a row down
	r.update(release(rightPane.X+30, 2))
	r.settle()
	r.wantCopied(lineText("a", liveTop-1) + "\n" + lineText("a", liveTop))
	r.update(click(rightPane.X+1, 2))
	r.update(drag(leftPane.X+5, 1)) // over a, a row up
	r.update(release(leftPane.X+5, 1))
	r.settle()
	r.wantCopied(lineText("b", liveTop-1) + "\nb") // up to the cell it was pressed on
	if r.m.focused != "b" {
		t.Fatalf("on %s, want b", r.m.focused)
	}
}

func TestTheWheelDuringADragIsForItsPane(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 1)
	r.update(click(leftPane.X+1, 5))
	r.update(drag(rightPane.X+10, 5))
	r.wheelOver("b", true, 2)
	r.wantTop("wheeled while dragging from a", "b", liveTop-3)
	if got := r.m.scroll.top; got != liveTop-1-6 {
		t.Fatalf("a is at line %d, want %d", got, liveTop-1-6)
	}
}

func TestCopyingInOnePaneWhileAnotherPrints(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 4)
	r.copyKeys("ctrl+x", "k", "0", "V")
	r.print("b", 30)
	r.wheelOver("b", true, 1)
	if r.m.mode != modeCopy {
		t.Fatal("b ended copy mode in a")
	}
	r.copyKeys("k", "y")
	r.settle()
	r.wantCopied(lineText("a", 197) + "\n" + lineText("a", 198))
	r.wantTop("copied in a", "b", liveTop-15)
	r.wantTop("copied in a", "a", liveTop)
}

func TestSearchingInOnePane(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 4)
	r.copyKeys("ctrl+x", "/", "0", "2", "0")
	r.update(key("enter"))
	if r.m.find == nil {
		t.Fatal("the search isn't waiting for history")
	}
	r.print("b", 30) // before the search is answered
	r.settle()
	if c := r.m.copy; c == nil || c.cur.row != 19 {
		t.Fatalf("the search in a went to %+v", c)
	}
	r.wantTop("searched in a", "b", liveTop-12)
	r.wantTop("searched in a", "a", 1)
}

// The forum is a pane and the project float's tab too: the float opens on its
// live screen, at another size, so the pane's place in it goes.
func TestAFloatOnAPanesTabEndsItsPlace(t *testing.T) {
	h := listWindow(t, "a1")
	if why := h.m.SplitBeside("fa", "a1", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	m := paneScreen("fa")
	m.History = 100
	h.server(m)
	at := h.m.paneRect("fa")
	h.update(wheel(true, at.X+5, at.Y+5))
	if h.m.parked["fa"] == nil {
		t.Fatal("the wheel didn't scroll the forum's pane")
	}
	h.press(`ctrl+\\`)
	h.press(fixedKeys["forum"]...)
	if h.m.termID() != "fa" || h.m.offLive() || len(h.m.parked) != 0 {
		t.Fatalf("in %s, off its live screen %v, with places %v", h.m.termID(), h.m.offLive(), h.m.parked)
	}
}

// Old lines drop off the end of the history as b prints. The ones the user is
// reading stay until they go too, and then the oldest left show.
func TestAPlaceAsTheHistoryDropsLines(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 10)
	r.keep = 160
	r.print("b", 40)
	r.wantTop("old lines have gone", "b", liveTop-30)
	r.print("b", 60)
	r.wantTop("and more", "b", liveTop-30)
	r.print("b", 100) // 400 printed and 193 above the screen went: the oldest left is 194
	r.wantTop("the ones the user was reading have gone", "b", 400-paneRows-160+1)
}

// With no split, leaving a session scrolled back ends that and asks for nothing.
func TestNoPlaceIsKeptWithNoSplit(t *testing.T) {
	r := readTwo(t, "off")
	r.m.LeaveSplit("b")
	r.wheelOver("a", true, 5)
	r.srv.take()
	r.press("ctrl+shift+n", "ctrl+shift+p")
	r.srv.none(t, protocol.TypeHistory)
	r.wantTop("back in a", "a", liveTop)
}

// Only a pane keeps its place: a float over a split is as with no split.
func TestAClickInAScrolledFloatIsTheSameOverASplit(t *testing.T) {
	for _, split := range []bool{false, true} {
		h := listWindow(t, "a1")
		if split {
			if why := h.m.SplitBeside("a2", "a1", layout.SideRight); why != "" {
				t.Fatal(why)
			}
		}
		m := paneScreen("fa")
		m.History = 100
		h.server(m)
		h.press(`ctrl+\`)
		h.press(fixedKeys["forum"]...)
		in := h.m.openTabFloat().Inner(h.m)
		h.update(wheel(true, in.X+5, in.Y+5))
		if h.m.termID() != "fa" || !h.m.scrolledBack() {
			t.Fatalf("split %v: the float isn't scrolled back", split)
		}
		h.clicked(in.X+15, in.Y+5)
		if h.m.offLive() {
			t.Errorf("split %v: a click left the float scrolled back", split)
		}
	}
}

func TestAFloatLeavesTheOtherPanesPlaces(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 4)
	openFloat(t, r.harness)
	r.print("b", 10)
	if sb := r.m.parked["b"]; sb == nil || sb.top != liveTop-1-12 {
		t.Fatalf("under a float b is at %+v", sb)
	}
}

// Line numbers for good make each program narrower, so it draws again.
func TestLineNumbersTurnedOnEndsEveryPlace(t *testing.T) {
	r := readTwo(t, "copy")
	r.wheelOver("a", true, 2)
	r.wheelOver("b", true, 4)
	set := r.m.set
	set.LineNumbers = "always"
	r.m.applySettings(set) // as the settings page and a reload do
	r.update(nil)
	r.wantTop("numbers on for good", "a", liveTop)
	r.wantTop("numbers on for good", "b", liveTop)
	r.wheelOver("a", true, 2)
	r.wheelOver("b", true, 4)
	r.press("ctrl+shift+l")
	r.wantTop("scrolled back with numbers", "a", liveTop-6)
	r.wantTop("scrolled back with numbers", "b", liveTop-12)
}

func TestTheServerMovingTheKeysKeepsPlaces(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("a", true, 2)
	r.wheelOver("b", true, 4)
	r.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Rows: paneRows, Focused: "b"})
	if r.m.focused != "b" {
		t.Fatalf("on %s, want b", r.m.focused)
	}
	r.wantTop("moved to b", "a", liveTop-6)
	r.wantTop("moved to b", "b", liveTop-12)
}

func TestAPressInAScrolledPaneIsntItsPrograms(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 4)
	r.takes["b"] = true
	r.print("b", 1)
	r.srv.take()
	r.clicked(rightPane.X+10, 10)
	r.wantSent("a click in b, scrolled back")
	r.wantTop("a click in b", "b", liveTop-12)
}

func TestTooNarrowForTheSplitEndsPlaces(t *testing.T) {
	r := readTwo(t, "off")
	r.wheelOver("b", true, 4)
	r.update(tea.WindowSizeMsg{Width: 80, Height: 50})
	r.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	r.wantTop("wide again", "a", liveTop)
	r.wantTop("wide again", "b", liveTop)
}

// Opening the strip makes the panes shorter, and their programs draw again.
func TestSteppingIntoTheStripEndsPlaces(t *testing.T) {
	h, other := stripSplit(t, layout.SideRight)
	m := paneScreen(other)
	m.History = 100
	h.server(m)
	at := h.m.paneRect(other)
	h.update(wheel(true, at.X+5, at.Y+5))
	if h.m.parked[other] == nil {
		t.Fatal("the wheel didn't scroll the other pane")
	}
	was := h.m.paneRect(other)
	h.press("ctrl+shift+j")
	if now := h.m.paneRect(other); now == was {
		t.Fatalf("the strip didn't open: the pane is still %v", now)
	}
	if len(h.m.parked) != 0 {
		t.Fatal("a shorter pane kept its place")
	}
}

// A drag that comes to nothing leaves every pane on the lines it was on, the
// one with the keys too, also when more is printed meanwhile.
func TestACancelledDragLeavesThePanesPlaces(t *testing.T) {
	r := readTwo(t, "never")
	r.wheelOver("a", true, 3)
	r.wheelOver("b", true, 5)
	topA, topB := r.topOf("a"), r.topOf("b")
	if topA >= 154 || topB >= 154 {
		t.Fatalf("not scrolled back: a on %d, b on %d", topA, topB)
	}
	over := r.m.paneRect("b")
	title := r.m.paneRect("a")
	bar := r.m.shellLayout().Bar
	drags := map[string]func(){
		"c from the list": func() { r.dragTab("c", over.X+over.W-3, over.Y+10) },
		"a by its title": func() {
			r.update(click(title.X+2, title.Y))
			r.update(drag(over.X+over.W-3, over.Y+10))
		},
	}
	ends := map[string]func(){
		"let go outside": func() { r.update(release(10, bar.Y)) },
		"esc":            func() { r.press("esc"); r.update(release(over.X+over.W-3, over.Y+10)) },
		"window's focus": func() { r.update(tea.BlurMsg{}); r.update(release(over.X+over.W-3, over.Y+10)) },
	}
	for from, start := range drags {
		for how, end := range ends {
			when := from + ", " + how
			start()
			if _, ok := r.m.dropPane(); !ok {
				t.Fatalf("%s: it isn't being dragged over a pane", when)
			}
			r.print("a", 2)
			r.print("b", 2)
			end()
			r.settle()
			r.wantTop(when, "a", topA)
			r.wantTop(when, "b", topB)
			if r.m.focused != "a" || len(r.m.splits) != 1 || len(r.m.splits[0].Tabs()) != 2 {
				t.Fatalf("%s: open %s, splits %v", when, r.m.focused, r.m.splits)
			}
		}
	}
}

// topOf is the line at the top of tab's pane, from 1.
func (r *paneReaders) topOf(tab string) int {
	r.t.Helper()
	var line int
	row, _, _ := strings.Cut(r.inside(r.m.paneRect(tab)), "\n")
	if _, err := fmt.Sscanf(strings.TrimSpace(row), tab+"%d", &line); err != nil {
		r.t.Fatalf("top row of %s is %q", tab, row)
	}
	return line
}
