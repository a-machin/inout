package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// testFloat stands in for a float: it records the keys, mouse events and
// closings it gets, takes every key but those in pass, and goes where at
// puts it (a medium float over the terminal when at is nil).
type testFloat struct {
	name   string
	pass   map[string]bool
	keys   []string
	mice   []BlockMouse
	closed int
	dims   bool
	hints  []Hint
	at     func(window, term Rect) Rect
}

func (f *testFloat) Name() string { return f.name }
func (f *testFloat) Rect(m *Model, window, term Rect) Rect {
	if f.at != nil {
		return f.at(window, term)
	}
	return FloatMedium(term)
}
func (f *testFloat) View(m *Model, w, h int) string { return "FLOAT " + f.name }
func (f *testFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	f.keys = append(f.keys, k.String())
	return !f.pass[k.String()], nil
}
func (f *testFloat) Mouse(m *Model, e BlockMouse) tea.Cmd { f.mice = append(f.mice, e); return nil }
func (f *testFloat) Hints(m *Model) []Hint                { return f.hints }
func (f *testFloat) Dims() bool                           { return f.dims }
func (f *testFloat) Closed(m *Model)                      { f.closed++ }

// testTabFloat is a float showing tab, its terminal inner in the window.
// Its keys go to the tab, as a harness float's would.
type testTabFloat struct {
	testFloat
	tab   string
	inner Rect
}

func (f *testTabFloat) Tab() string         { return f.tab }
func (f *testTabFloat) Inner(m *Model) Rect { return f.inner }
func (f *testTabFloat) Rect(m *Model, window, term Rect) Rect {
	in := f.inner
	return Rect{X: in.X - 1, Y: in.Y - 1, W: in.W + 2, H: in.H + 2}
}
func (f *testTabFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	f.keys = append(f.keys, k.String())
	if f.pass[k.String()] {
		return false, nil
	}
	m.sendKeyTo(f.tab, k)
	return true, nil
}

func TestOpenFloatClosesOpenOne(t *testing.T) {
	h := shellHarness(t)
	a, b := &testFloat{name: "a"}, &testFloat{name: "b"}
	h.m.OpenFloat(a)
	h.m.OpenFloat(b)
	if a.closed != 1 || b.closed != 0 {
		t.Fatalf("a closed %d times, b %d; want 1 and 0", a.closed, b.closed)
	}
	if h.m.OpenFloatNow() != b {
		t.Fatalf("open float is %v, want b", h.m.OpenFloatNow())
	}
	// Opening one closes the open one and any it was over, top first.
	var order []string
	under := &closeOrder{testFloat: testFloat{name: "under"}, log: &order}
	over := &closeOrder{testFloat: testFloat{name: "over"}, log: &order}
	h.m.OpenFloat(under)
	h.m.OpenFloatOver(over)
	h.m.OpenFloat(a)
	if !slices.Equal(order, []string{"over", "under"}) || b.closed != 1 {
		t.Fatalf("closed %v (b %d times), want over then under, b once", order, b.closed)
	}
}

// closeOrder is a float that writes its name to log when it's closed.
type closeOrder struct {
	testFloat
	log *[]string
}

func (f *closeOrder) Closed(m *Model) { *f.log = append(*f.log, f.name) }

// The record, then the decisions overlay over it: closing the overlay goes
// back to the record, and closing that gives focus back to the block it
// was opened from, whatever moved it meanwhile.
func TestOpenFloatOverReturns(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+h")
	wantFocus(t, h, BlockList, "ctrl+shift+h")
	record, overlay := &testFloat{name: "record"}, &testFloat{name: "decisions"}
	h.m.OpenFloat(record)
	h.m.OpenFloatOver(overlay)
	if h.m.OpenFloatNow() != overlay || record.closed != 0 {
		t.Fatalf("open %v, record closed %d times; want the overlay up and the record kept", h.m.OpenFloatNow(), record.closed)
	}
	h.m.Focus(BlockSession)
	h.m.CloseFloat()
	if h.m.OpenFloatNow() != record || overlay.closed != 1 || record.closed != 0 {
		t.Fatalf("after closing the overlay: open %v, overlay closed %d, record closed %d", h.m.OpenFloatNow(), overlay.closed, record.closed)
	}
	h.m.CloseFloat()
	if h.m.OpenFloatNow() != nil || record.closed != 1 {
		t.Fatalf("after closing the record: open %v, record closed %d", h.m.OpenFloatNow(), record.closed)
	}
	wantFocus(t, h, BlockList, "closing the last float")
}

// Something other than a window action (here the window itself, as a server
// message would) moving the window to another tab closes the float, told
// once, and stays on the new tab with the terminal focused.
func TestMovingTheWindowClosesFloats(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+h")
	under, f := &testFloat{name: "under"}, &testFloat{name: "f"}
	h.m.OpenFloat(under)
	h.m.OpenFloatOver(f)
	h.m.focusAsInput("b3")
	h.follow(listTabs)
	if h.m.OpenFloatNow() != nil || f.closed != 1 || under.closed != 1 {
		t.Fatalf("open %v, closed %d and %d times; want none, each closed once", h.m.OpenFloatNow(), f.closed, under.closed)
	}
	wantOn(t, h, "pb", "b3", "moving under a float")
	wantFocus(t, h, BlockTerminal, "moving under a float")
}

// A window action that moves the window closes every float, without going
// back: ctrl+shift+g lands on the session waiting on A, with the terminal
// focused.
func TestGoToNeedsYouUnderFloatClosesWithoutReturning(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+h")
	wantFocus(t, h, BlockList, "ctrl+shift+h")
	under := &testFloat{name: "under"}
	over := &testFloat{name: "over", pass: map[string]bool{"ctrl+shift+g": true}}
	h.m.OpenFloat(under)
	h.m.OpenFloatOver(over)
	h.press("ctrl+shift+g")
	h.follow(listTabs)
	if h.m.OpenFloatNow() != nil || under.closed != 1 || over.closed != 1 {
		t.Fatalf("open %v, closed under %d over %d; want none open, each closed once", h.m.OpenFloatNow(), under.closed, over.closed)
	}
	wantOn(t, h, "pb", "b3", "ctrl+shift+g under a float")
	wantFocus(t, h, BlockTerminal, "ctrl+shift+g under a float")
}

// cursorFloat is a float with its cursor at x, y inside it.
type cursorFloat struct {
	testFloat
	x, y int
	ok   bool
}

func (f *cursorFloat) Cursor(m *Model) (int, int, bool) { return f.x, f.y, f.ok }

// The top float's cursor shows where it says, inside its rect; a float
// without one shows none.
func TestFloatCursorShows(t *testing.T) {
	h := shellHarness(t)
	f := &cursorFloat{testFloat: testFloat{name: "c"}, x: 4, y: 2, ok: true}
	h.m.OpenFloat(f)
	r := FloatMedium(termRect(h))
	c := h.m.View().Cursor
	if c == nil || c.X != r.X+4 || c.Y != r.Y+2 {
		t.Fatalf("cursor %+v, want at %d,%d", c, r.X+4, r.Y+2)
	}
	f.ok = false
	if c := h.m.View().Cursor; c != nil {
		t.Fatalf("cursor %+v with the float saying none", c)
	}
	h.m.OpenFloat(&testFloat{name: "plain"})
	if c := h.m.View().Cursor; c != nil {
		t.Fatalf("cursor %+v under a float without one", c)
	}
}

func TestEscClosesFloat(t *testing.T) {
	h := shellHarness(t)
	f := &testFloat{name: "f", pass: map[string]bool{"esc": true}}
	h.m.OpenFloat(f)
	h.press("esc")
	if h.m.OpenFloatNow() != nil || f.closed != 1 {
		t.Fatalf("after esc: open %v, closed %d times", h.m.OpenFloatNow(), f.closed)
	}
	// A float that takes esc itself stays up.
	g := &testFloat{name: "g"}
	h.m.OpenFloat(g)
	h.press("esc")
	if h.m.OpenFloatNow() != g || g.closed != 0 {
		t.Fatal("a float that took esc was closed")
	}
}

// With a float up every key is the float's: none reaches the program or the
// focused block.
func TestFloatTakesEveryKey(t *testing.T) {
	h := shellHarness(t)
	blk := &testBlock{}
	stand(h, BlockList, blk)
	h.press("ctrl+shift+h")
	f := &testFloat{name: "f", pass: map[string]bool{"x": true, "j": true}}
	h.m.OpenFloat(f)
	h.srv.take()
	h.press("x", "j", "enter")
	if !slices.Equal(f.keys, []string{"x", "j", "enter"}) {
		t.Fatalf("the float got %v", f.keys)
	}
	h.srv.none(t, protocol.TypeKey)
	if len(blk.did) != 0 {
		t.Fatalf("the focused block was given %v under a float", blk.did)
	}
	// Nor the terminal's, with the terminal focused.
	h.m.CloseFloat()
	h.m.Focus(BlockTerminal)
	h.m.OpenFloat(f)
	h.srv.take()
	h.press("x")
	h.srv.none(t, protocol.TypeKey)
}

// A key the float doesn't take that is one of the window's direct keys
// runs: ctrl+shift+g goes to the session waiting on A.
func TestFloatUnhandledDirectKeyRuns(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.OpenFloat(&testFloat{name: "f", pass: map[string]bool{"ctrl+shift+g": true, "ctrl+b": true}})
	h.press("ctrl+shift+g")
	if h.m.focused != "b3" {
		t.Fatalf("ctrl+shift+g went to %q, want b3", h.m.focused)
	}
	// The prefix still works, and its action runs.
	h.press("ctrl+b")
	if h.m.mode != modePrefix {
		t.Fatal("the prefix didn't start under a float")
	}
}

func TestFloatSizes(t *testing.T) {
	term := Rect{X: 69, Y: 1, W: 130, H: 47}
	if got, want := FloatMedium(term), (Rect{X: 69 + 15, Y: 1 + 8, W: 100, H: 30}); got != want {
		t.Errorf("FloatMedium(%v) = %v, want %v", term, got, want)
	}
	if got, want := FloatLarge(term), (Rect{X: 71, Y: 2, W: 126, H: 45}); got != want {
		t.Errorf("FloatLarge(%v) = %v, want %v", term, got, want)
	}
	window := Rect{W: 200, H: 50}
	if got, want := FloatHarness(window), (Rect{X: 2, Y: 1, W: 196, H: 48}); got != want {
		t.Errorf("FloatHarness(%v) = %v, want %v", window, got, want)
	}
	small := Rect{X: 0, Y: 1, W: 120, H: 28}
	if got, want := FloatMedium(small), (Rect{X: 10, Y: 1, W: 100, H: 28}); got != want {
		t.Errorf("FloatMedium(%v) = %v, want %v", small, got, want)
	}
	tiny := Rect{X: 3, Y: 4, W: 60, H: 20}
	if got := FloatMedium(tiny); got != tiny {
		t.Errorf("FloatMedium(%v) = %v, want the whole area", tiny, got)
	}
}

// From the harness drop-down, ctrl+shift+h puts it away and focuses
// column 2.
func TestCtrlShiftHFromHarnessFocusesList(t *testing.T) {
	h := listWindow(t, "a1")
	dropHarness(t, h)
	h.press("ctrl+shift+h")
	if h.m.harnessUp {
		t.Fatal("ctrl+shift+h left the harness down")
	}
	wantFocus(t, h, BlockList, "ctrl+shift+h from the harness")
}

// The same through the focus-left action's other key, and the server is
// told the harness no longer shows.
func TestFocusLeftFromHarnessDropDownFocusesList(t *testing.T) {
	h := listWindow(t, "a1")
	dropHarness(t, h)
	h.srv.take()
	h.press("ctrl+shift+left")
	if h.m.harnessUp {
		t.Fatal("ctrl+shift+left left the harness down")
	}
	wantFocus(t, h, BlockList, "ctrl+shift+left from the harness")
	if show := h.srv.last(t, protocol.TypeShow); len(show.Shown) != 1 || show.Focused != "a1" {
		t.Fatalf("show %+v, want a1 alone", show)
	}
}

// A press outside the float closes it, then does what it does with no
// float up; one inside goes to the float, from the float's top left.
func TestClickOutsideFloatClosesAndActs(t *testing.T) {
	h := listWindow(t, "a1")
	f := &testFloat{name: "f"}
	h.m.OpenFloat(f)
	r := FloatMedium(termRect(h))
	h.clicked(r.X+3, r.Y+2)
	if len(f.mice) != 2 || f.mice[0].Kind != MousePress || f.mice[0].X != 3 || f.mice[0].Y != 2 || f.mice[1].Kind != MouseRelease {
		t.Fatalf("the float got %+v, want a press at 3,2 then the release", f.mice)
	}
	if h.m.OpenFloatNow() != f {
		t.Fatal("a click inside the float closed it")
	}
	// Alpha's list: a2 is y 5.
	h.clicked(40, 5)
	h.follow(listTabs)
	if h.m.OpenFloatNow() != nil || f.closed != 1 {
		t.Fatalf("after a click outside: open %v, closed %d", h.m.OpenFloatNow(), f.closed)
	}
	wantOn(t, h, "pa", "a2", "a click on alpha two outside the float")
}

// termRect is the terminal's inside, as floats are given it.
func termRect(h *harness) Rect {
	x, y := h.m.tabOrigin()
	w, hh := h.m.tabArea()
	return Rect{X: x, Y: y, W: w, H: hh}
}

// A click on a column 2 row with the harness down puts it away and goes to
// the row, even the row of the tab already open.
func TestClickColumnRowWithHarnessDownClosesAndGoes(t *testing.T) {
	h := listWindow(t, "a1")
	dropHarness(t, h)
	h.clicked(40, 6) // a1, the tab under the harness
	if h.m.harnessUp {
		t.Fatal("a click on a column 2 row left the harness down")
	}
	wantOn(t, h, "pa", "a1", "a click on alpha one")
}

// A tab float's tab is shown at its inside's size; pastes and the wheel
// over it go to that tab, and so do its keys.
func TestTabFloatIsShown(t *testing.T) {
	h := shellHarness(t)
	f := &testTabFloat{testFloat: testFloat{name: "tab"}, tab: "b", inner: Rect{X: 80, Y: 5, W: 50, H: 20}}
	h.srv.take()
	h.m.OpenFloat(f)
	show := h.srv.last(t, protocol.TypeShow)
	if !slices.Contains(show.Shown, protocol.ShownTab{Tab: "b", Cols: 50, Rows: 20}) {
		t.Fatalf("show %+v doesn't have b at 50x20", show)
	}
	h.srv.take()
	h.update(tea.PasteMsg{Content: "pasted"})
	if p := h.srv.last(t, protocol.TypePaste); p.Tab != "b" || p.Text != "pasted" {
		t.Fatalf("paste %+v, want it on b", p)
	}
	wants := screenOf("b", 20, map[int]string{0: "vim"})
	wants.WantsWheel = true
	h.server(wants)
	h.update(tea.MouseWheelMsg{X: 83, Y: 7, Button: tea.MouseWheelDown})
	if w := h.srv.last(t, protocol.TypeWheel); w.Tab != "b" || w.Up || w.X != 3 || w.Y != 2 {
		t.Fatalf("wheel %+v, want down on b at 3,2", w)
	}
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "b" || k.Key == nil || k.Key.Code != 'x' {
		t.Fatalf("key %+v, want x on b", k)
	}
	h.m.CloseFloat()
	if show := h.srv.last(t, protocol.TypeShow); len(show.Shown) != 1 {
		t.Fatalf("show after closing %+v, want the tab alone", show)
	}
}

// wheelFloat is a float that scrolls itself.
type wheelFloat struct {
	testFloat
	rows int
}

func (f *wheelFloat) Wheel(m *Model, delta int) { f.rows += delta }

// The wheel over a float with no terminal goes to the float when it can
// scroll, and outside its rect it goes nowhere.
func TestFloatWheelScrollsTheFloat(t *testing.T) {
	h := shellHarness(t)
	f := &wheelFloat{testFloat: testFloat{name: "record"}}
	h.m.OpenFloat(f)
	r := h.m.slotRect(f)
	h.srv.take()
	h.update(tea.MouseWheelMsg{X: r.X + 1, Y: r.Y + 1, Button: tea.MouseWheelDown})
	h.update(tea.MouseWheelMsg{X: r.X + 1, Y: r.Y + 1, Button: tea.MouseWheelDown})
	h.update(tea.MouseWheelMsg{X: r.X + 1, Y: r.Y + 1, Button: tea.MouseWheelUp})
	if f.rows != wheelLines {
		t.Fatalf("scrolled %d rows, want %d", f.rows, wheelLines)
	}
	h.update(tea.MouseWheelMsg{X: 0, Y: 0, Button: tea.MouseWheelDown})
	if f.rows != wheelLines {
		t.Fatalf("the wheel outside the float scrolled it to %d", f.rows)
	}
	for _, msg := range h.srv.take() {
		if msg.Type == protocol.TypeWheel {
			t.Fatalf("the wheel reached a tab: %+v", msg)
		}
	}
}

// A click on one of a float's hints in the bottom bar runs it, and the
// float stays up.
func TestClickFloatHintRunsIt(t *testing.T) {
	h := shellHarness(t)
	f := &testFloat{name: "f", hints: []Hint{{Key: "^⇧?", Label: "help", Action: keys.Help}}}
	h.m.OpenFloat(f)
	h.clicked(barX(t, h, "help"), h.m.shellLayout().Bar.Y)
	if h.m.mode != modeHelp {
		t.Fatalf("clicking the float's help hint left mode %v", h.m.mode)
	}
	if h.m.OpenFloatNow() != f || f.closed != 0 {
		t.Fatal("clicking the float's hint closed the float")
	}
}

// testOverlay stands in for the toast or the notifications list.
type testOverlay struct {
	name string
	text string
	at   Rect
	mice []BlockMouse
}

func (o *testOverlay) Name() string                          { return o.name }
func (o *testOverlay) Rect(m *Model, window, term Rect) Rect { return o.at }
func (o *testOverlay) View(m *Model, w, h int) string        { return o.text }
func (o *testOverlay) Mouse(m *Model, e BlockMouse) tea.Cmd  { o.mice = append(o.mice, e); return nil }

// An overlay never takes keys, and a click on it is its own and doesn't
// close the float under it.
func TestOverlayNeverTakesKeys(t *testing.T) {
	h := shellHarness(t)
	o := &testOverlay{name: "toast", text: "TOAST", at: Rect{X: 150, Y: 2, W: 30, H: 3}}
	h.m.ShowOverlay(o)
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Key == nil || k.Key.Code != 'x' {
		t.Fatalf("x with an overlay up sent %+v, want it to the program", k.Key)
	}
	if !strings.Contains(h.plain(), "TOAST") {
		t.Fatal("the overlay isn't drawn")
	}
	f := &testFloat{name: "f", at: func(window, term Rect) Rect { return FloatLarge(term) }}
	h.m.OpenFloat(f)
	h.clicked(152, 3)
	if len(o.mice) != 1 || o.mice[0].X != 2 || o.mice[0].Y != 1 {
		t.Fatalf("the overlay got %+v, want one press at 2,1", o.mice)
	}
	if h.m.OpenFloatNow() != f || len(f.mice) != 0 {
		t.Fatal("a click on the overlay went to the float or closed it")
	}
	// Drawn over the float.
	if !strings.Contains(h.plain(), "TOAST") {
		t.Fatal("the overlay isn't drawn over the float")
	}
	h.m.HideOverlay("toast")
	if strings.Contains(h.plain(), "TOAST") {
		t.Fatal("the overlay is still drawn after HideOverlay")
	}
}

func TestShowOverlayReplacesSameName(t *testing.T) {
	h := shellHarness(t)
	a, b, a2 := &testOverlay{name: "a"}, &testOverlay{name: "b"}, &testOverlay{name: "a"}
	h.m.ShowOverlay(a)
	h.m.ShowOverlay(b)
	h.m.ShowOverlay(a2)
	if got := h.m.shell.overlays; len(got) != 2 || got[0] != a2 || got[1] != b {
		t.Fatalf("overlays %v, want a2 then b", got)
	}
	h.m.HideOverlay("nothing")
	if len(h.m.shell.overlays) != 2 {
		t.Fatal("hiding an overlay that isn't up hid one")
	}
}

// A float draws over the terminal, dimming what's under it when it says
// to, and its hints are the bottom bar's.
func TestFloatDrawsAndGivesHints(t *testing.T) {
	h := shellHarness(t)
	f := &testFloat{name: "f", dims: true, hints: []Hint{{Key: "q", Label: "quit float"}}}
	h.m.OpenFloat(f)
	if !strings.Contains(h.plain(), "FLOAT f") {
		t.Fatalf("the float isn't drawn:\n%s", h.plain())
	}
	if !strings.Contains(h.plain(), "quit float") {
		t.Fatal("the bottom bar doesn't show the float's hints")
	}
	// Column 1's row 20 is under no float: dimmed, its text stays and its
	// colours change.
	dimmed, plain := h.view()[20], strings.Split(h.plain(), "\n")[20]
	f.dims = false
	if h.view()[20] == dimmed || strings.Split(h.plain(), "\n")[20] != plain {
		t.Fatal("the float that dims left what's under it as it was")
	}
}

// From a harness float, ctrl+shift+h closes it and focuses column 2: the
// move isn't made underneath and lost when the float closes.
func TestFocusLeftFromFloatDropsItAndFocusesList(t *testing.T) {
	h := listWindow(t, "a1")
	f := &testFloat{name: "harness", pass: map[string]bool{"ctrl+shift+h": true}}
	h.m.OpenFloat(f)
	h.press("ctrl+shift+h")
	if h.m.OpenFloatNow() != nil || f.closed != 1 {
		t.Fatalf("float %v, closed %d times; want it gone", h.m.OpenFloatNow(), f.closed)
	}
	wantFocus(t, h, BlockList, "ctrl+shift+h from a float")
}
