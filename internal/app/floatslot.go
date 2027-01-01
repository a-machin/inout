package app

// This file is the float slot: the one float over the screen that takes
// every key while it's up (the project's or the global one, the decisions big
// picture, a plugin panel, Claude's record), the float it was opened over when it was
// opened with OpenFloatOver, and the overlays (the toast, the notifications
// list) that sit over everything and never take keys.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// Float is something over the screen that takes every key while it's up:
// the project's and the global one, the decisions big picture, plugin panels,
// the record.
type Float interface {
	Name() string
	// Rect is where it goes, given the window and the terminal area.
	Rect(m *Model, window, term Rect) Rect
	View(m *Model, w, h int) string
	// Key gets every key; false lets the window's direct keys and the
	// prefix run (so a float's own key closes it), and esc closes it.
	Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)
	Mouse(m *Model, e BlockMouse) tea.Cmd
	Hints(m *Model) []Hint
	Dims() bool      // dim what's under it
	Closed(m *Model) // told it's gone, whichever way
}

// FloatCursor is a float that has a cursor to show: x, y inside its rect.
// The top float's shows when ok; otherwise no cursor shows under a float.
type FloatCursor interface {
	Cursor(m *Model) (x, y int, ok bool)
}

// floatCursor is where the cursor goes with float f up, nil for none.
func (m *Model) floatCursor(f Float) *tea.Cursor {
	fc, is := f.(FloatCursor)
	if !is {
		return nil
	}
	x, y, ok := fc.Cursor(m)
	r := m.slotRect(f)
	if !ok || x < 0 || y < 0 || x >= r.W || y >= r.H {
		return nil
	}
	return tea.NewCursor(r.X+x, r.Y+y)
}

// TabFloat is a float showing a tab's terminal: the window tells the
// server to size that tab to Inner, and sends pastes and the wheel to it.
type TabFloat interface {
	Float
	Tab() string
	Inner(m *Model) Rect // the terminal's cells inside the float
}

// Overlay is something over the terminal area that never takes keys and
// doesn't close a float: the toast and the notifications list.
type Overlay interface {
	Name() string
	Rect(m *Model, window, term Rect) Rect
	View(m *Model, w, h int) string
	Mouse(m *Model, e BlockMouse) tea.Cmd // a click on it; keys never come
}

// bottomFloat is the float the others are over, nil when none is open. A
// page is only ever there, or a full-screen one straight over Changes.
func (m *Model) bottomFloat() Float {
	if len(m.shell.under) > 0 {
		return m.shell.under[0]
	}
	return m.shell.float
}

// isChanges reports whether f is the Changes page.
func isChanges(f Float) bool {
	_, ok := f.(*changesFloat)
	return ok
}

// isPage reports whether f is a page rather than a float.
func isPage(f Float) bool {
	switch f.(type) {
	case *changesFloat, *overviewPage, *catchupPage, *awayPage, *finishPage, *whoPage, *goesPage, *goesForm:
		return true
	}
	return false
}

// OpenFloat closes the open float (and any it was over) and puts f up,
// remembering the focused block to go back to. A page stays under a float
// put up while it shows, and only another page takes its place. Changes stays
// under the full-screen pages too, being what the session panel holds.
func (m *Model) OpenFloat(f Float) tea.Cmd {
	stays := func(under Float) bool {
		if isPage(f) {
			return isChanges(under) && !isChanges(f)
		}
		return isPage(under)
	}
	if stays(m.bottomFloat()) {
		for !stays(m.shell.float) {
			top := m.shell.float
			m.shell.float = m.popUnder()
			top.Closed(m)
		}
		return m.OpenFloatOver(f)
	}
	if m.shell.float == nil {
		m.rememberFocus()
	} else {
		m.closeEveryFloat()
	}
	m.shell.float = f
	m.keysMoved()
	m.syncShow()
	return nil
}

// OpenFloatOver puts f over the open float; closing f goes back to it.
// With no float open it's OpenFloat.
func (m *Model) OpenFloatOver(f Float) tea.Cmd {
	if m.shell.float == nil {
		return m.OpenFloat(f)
	}
	m.shell.under = append(m.shell.under, m.shell.float)
	m.shell.float = f
	m.keysMoved()
	m.syncShow()
	return nil
}

// keysMoved ends what belonged to whatever had the keys until now, as a
// float opens or closes: copy mode and scrolling back, and keys held for a
// tab still being made, and the float a plugin's space would go over. A float
// that shows a tab also ends a rename in column 2. Any but the palette and
// help is A leaving the fixed tab they were waiting for.
func (m *Model) keysMoved() {
	switch m.shell.float.(type) {
	case nil, paletteFloat, helpFloat:
	default:
		m.letFixedGo()
	}
	if m.openTabFloat() != nil {
		m.shell.list.stopRename() // as focus leaving column 2 does
	}
	m.spaceOver = nil
	m.leaveCopy()
	if m.openHeld {
		m.notice = typedOpening + "was dropped, as the tab it was for wasn't back yet"
		m.dropHeld()
	}
	m.loseHeld()
}

// CloseFloat closes the top float: back to the one under it, else focus
// goes back where it was.
func (m *Model) CloseFloat() tea.Cmd {
	f := m.shell.float
	if f == nil {
		return nil
	}
	m.shell.float = nil
	f.Closed(m)
	m.keysMoved()
	if n := len(m.shell.under); n > 0 {
		m.shell.float, m.shell.under = m.shell.under[n-1], m.shell.under[:n-1]
		m.syncShow()
		return nil
	}
	m.restoreFocus()
	m.syncShow()
	return nil
}

// OpenFloatNow is the open float, nil when none.
func (m *Model) OpenFloatNow() Float { return m.shell.float }

// rememberFocus keeps where focus is as a float opens over it: the block,
// and the tab the terminal shows, so closing the last float goes back to
// both (decided.md, From Decisions revamp).
func (m *Model) rememberFocus() {
	m.shell.back, m.shell.backTab = m.shell.focus, m.focused
}

// closeEveryFloat closes the open float and every one under it, top first,
// telling each, without moving focus.
func (m *Model) closeEveryFloat() {
	for f := m.shell.float; f != nil; f = m.popUnder() {
		m.shell.float = nil
		f.Closed(m)
	}
	m.keysMoved()
}

// takeDownFloats closes the floats gone says have nothing to show any
// more, wherever they are in the stack, telling each.
func (m *Model) takeDownFloats(gone func(Float) bool) {
	m.shell.under = slices.DeleteFunc(m.shell.under, func(f Float) bool {
		if !gone(f) {
			return false
		}
		f.Closed(m)
		return true
	})
	if f := m.shell.float; f != nil && gone(f) {
		m.CloseFloat()
	}
}

// closeFloats closes every float, as CloseFloat closing the last one does:
// focus goes back where it was.
func (m *Model) closeFloats() {
	if m.shell.float == nil {
		return
	}
	m.closeEveryFloat()
	m.restoreFocus()
	m.syncShow()
}

// dropFloats closes every float, telling each, because the window is
// moving to another tab or project: focus goes to the terminal on the new
// tab, not back where the first float was opened.
func (m *Model) dropFloats() {
	if m.shell.float == nil {
		return
	}
	m.leaveFloats()
	m.syncShow()
}

// beneath runs move, which takes the window to another tab, with the open page
// staying up over it: the server and the lists don't count that tab as seen.
func (m *Model) beneath(move func()) {
	m.shell.steady = true
	move()
	m.shell.steady = false
}

// swapFloat puts f in the open float's place, with nothing under it showing
// in between.
func (m *Model) swapFloat(f Float) {
	was := m.shell.float
	m.shell.float = f
	was.Closed(m)
	m.keysMoved()
	m.syncShow()
}

// staysUp reports whether the open float stays up when the window moves to
// another tab or project under it: the palette and help, which are about the
// whole of InOut, and any float A is in the middle of typing in, or has a line
// half typed in, however long ago (midLine). Closing it
// would send the rest of what they type to that tab. A's own moves end their
// typing first (focusAsInput), so those always close the float.
func (m *Model) staysUp() bool {
	if m.shell.steady {
		return true
	}
	switch m.shell.float.(type) {
	case nil:
		return false
	case paletteFloat, helpFloat, *improveFloat: // reading a brief isn't typing
		return true
	}
	return m.midTyping() || m.midLine() && !m.inputShow // which is A going elsewhere
}

// movedUnder is the floats' part as the window goes to tab id: they close,
// but for one that stays up (staysUp), which then closes onto id. The
// caller's show tells the server.
func (m *Model) movedUnder(id string) {
	leaves := false
	if f := m.openScope(); f != nil && f.leaving == id {
		m.typedAway() // A asked for this from the float
		leaves = true
	}
	if !leaves && m.staysUp() {
		m.shell.backTab = id
		if m.openScope() != nil && id == m.focused && m.isTab(id) {
			m.notice = m.wentOn() + ", but your keys still go to " + m.openScope().scope.called() + " over it"
		}
		return
	}
	m.leaveFloats()
}

// leaveFloats is dropFloats without telling the server: the caller's show
// says it.
func (m *Model) leaveFloats() {
	if m.shell.float == nil {
		return
	}
	m.closeEveryFloat()
	m.shell.back, m.shell.backTab = BlockNone, ""
	m.Focus(BlockTerminal)
}

// movesWindow reports whether action a moves the window to another tab or
// project, which ends search once it has. A project's keys (fixedKey) and
// stepping through column 1 (walkPlaces) end it themselves.
func movesWindow(a keys.Action) bool {
	switch a {
	case keys.NextTab, keys.PrevTab:
		return true
	}
	return a.TabNumber() > 0
}

// popUnder takes the float under the open one off the stack, nil for none.
func (m *Model) popUnder() Float {
	n := len(m.shell.under)
	if n == 0 {
		return nil
	}
	f := m.shell.under[n-1]
	m.shell.under = m.shell.under[:n-1]
	return f
}

// restoreFocus puts focus back where it was when the first float opened:
// the tab the terminal showed, when the window has since moved off it and
// it's still there, then the block.
func (m *Model) restoreFocus() {
	back, tab := m.shell.back, m.shell.backTab
	m.shell.back, m.shell.backTab = BlockNone, ""
	if tab != "" && tab != m.focused && slices.ContainsFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == tab }) {
		m.focusAsInput(tab)
	}
	if back != BlockNone {
		m.Focus(back)
	}
}

// ShowOverlay puts o up over the terminal area and any float, in place of
// one with the same Name.
func (m *Model) ShowOverlay(o Overlay) {
	if i := slices.IndexFunc(m.shell.overlays, func(x Overlay) bool { return x.Name() == o.Name() }); i >= 0 {
		m.shell.overlays[i] = o
		return
	}
	m.shell.overlays = append(m.shell.overlays, o)
}

// HideOverlay takes the overlay called name down, if it's up.
func (m *Model) HideOverlay(name string) {
	m.shell.overlays = slices.DeleteFunc(m.shell.overlays, func(o Overlay) bool { return o.Name() == name })
}

// FloatMedium is about 100x30, centred in term and capped to it.
func FloatMedium(term Rect) Rect {
	w, h := min(100, term.W), min(30, term.H)
	return Rect{X: term.X + (term.W-w)/2, Y: term.Y + (term.H-h)/2, W: w, H: h}
}

// FloatFrame is the frame of the project's and the global float, and of a
// plugin's panel or plain space, in window: 8%
// of it shows on every side. Under 120 columns the sides shrink evenly, to 2
// columns at 80, as the tab has to fit. The top and bottom are at least a row.
func FloatFrame(window Rect) Rect {
	x, y := 2, max(window.H*8/100, 1)
	switch {
	case window.W >= 120:
		x = window.W * 8 / 100
	case window.W > 80:
		x = 2 + (window.W-80)*7/40
	}
	return Rect{X: window.X + x, Y: window.Y + y, W: max(window.W-2*x, 0), H: max(window.H-2*y, 0)}
}

// inset is r less 2 columns and 1 row each side.
func inset(r Rect) Rect {
	return Rect{X: r.X + 2, Y: r.Y + 1, W: max(r.W-4, 0), H: max(r.H-2, 0)}
}

// floatAreas are the rectangles floats and overlays are placed by: the
// window under the top bar, and the terminal's inside.
func (m *Model) floatAreas() (window, term Rect) {
	x, y := m.tabOrigin()
	w, h := m.tabArea()
	top := m.shellLayout().Top.H
	return Rect{Y: top, W: m.w, H: m.h - top}, Rect{X: x, Y: y, W: w, H: h}
}

// slotRect is where float f goes now, kept inside the window.
func (m *Model) slotRect(f Float) Rect {
	window, term := m.floatAreas()
	return clip(f.Rect(m, window, term), window)
}

// overlayRect is where overlay o goes now, kept inside the window.
func (m *Model) overlayRect(o Overlay) Rect {
	window, term := m.floatAreas()
	return clip(o.Rect(m, window, term), window)
}

// clip is the part of r inside within.
func clip(r, within Rect) Rect {
	x0, y0 := max(r.X, within.X), max(r.Y, within.Y)
	x1, y1 := min(r.X+r.W, within.X+within.W), min(r.Y+r.H, within.Y+within.H)
	return Rect{X: x0, Y: y0, W: max(x1-x0, 0), H: max(y1-y0, 0)}
}

// boxed is view made exactly w×h cells: rows cut or padded, and missing
// rows blank, so nothing under it shows through.
func boxed(view string, w, h int) string {
	rows := strings.Split(view, "\n")
	out := make([]string, h)
	for i := range h {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		out[i] = cut(row, w)
	}
	return strings.Join(out, "\n")
}

// floatLayers is layers with the open float drawn over them, then the
// overlays over that. The Changes page stays drawn under any float over it, as
// it's what the session panel holds. The palette has the float it was opened
// over drawn under it too, so A can see what its actions would act on.
func (m *Model) floatLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	if f := m.shell.float; f != nil {
		under := m.shell.under
		for i, u := range under {
			if isChanges(u) || i == len(under)-1 && m.paletteUp() {
				// Drawn as the open float, which is how it finds its tab's screen.
				m.shell.float, m.shell.under = u, under[:i]
				layers = m.floatLayer(layers, u)
				m.shell.float, m.shell.under = f, under
			}
		}
		layers = m.floatLayer(layers, f)
	}
	for _, o := range m.shell.overlays {
		if r := m.overlayRect(o); r.W > 0 && r.H > 0 {
			layers = append(layers, lipgloss.NewLayer(boxed(o.View(m, r.W, r.H), r.W, r.H)).X(r.X).Y(r.Y).Z(2))
		}
	}
	return layers
}

// floatLayer is layers with float f drawn over them, what's under dimmed when
// it asks.
func (m *Model) floatLayer(layers []*lipgloss.Layer, f Float) []*lipgloss.Layer {
	if s, is := f.(*scopeFloat); f.Dims() && !(is && s.aside(m)) {
		layers = []*lipgloss.Layer{lipgloss.NewLayer(dimWith(m.compose(layers), behindDim, m.theme))}
	}
	if r := m.slotRect(f); r.W > 0 && r.H > 0 {
		layers = append(layers, lipgloss.NewLayer(boxed(f.View(m, r.W, r.H), r.W, r.H)).X(r.X).Y(r.Y).Z(1))
	}
	return layers
}

// slotMouse is mouse event msg in r's coordinates, from its top left.
func slotMouse(r Rect, msg tea.MouseMsg, kind BlockMouseKind) BlockMouse {
	e := msg.Mouse()
	return BlockMouse{X: e.X - r.X, Y: e.Y - r.Y, WinX: e.X, WinY: e.Y, Kind: kind, Button: e.Button, Mod: e.Mod}
}

// overlayMouse gives a press on an overlay to it, the top one first. With
// a float up, motion and a release over one go nowhere (the float under it
// never gets them); with none they carry on, so a drag in the terminal
// that ends under the toast still ends. handled is false when the mouse is
// on none, or carries on.
func (m *Model) overlayMouse(msg tea.MouseMsg) (cmd tea.Cmd, handled bool) {
	e := msg.Mouse()
	for i := len(m.shell.overlays) - 1; i >= 0; i-- {
		o := m.shell.overlays[i]
		if r := m.overlayRect(o); within(r, e.X, e.Y) {
			if _, press := msg.(tea.MouseClickMsg); !press {
				dragging := m.copy != nil && m.copy.dragging // a selection in a tab float
				return nil, m.shell.float != nil && !dragging
			}
			return o.Mouse(m, slotMouse(r, msg, MousePress)), true
		}
	}
	return nil, false
}

// floatMouse is mouse event msg with a float up: inside its rect it's the
// float's. A press outside closes it, and handled is false, which only one beside
// the Changes page goes on from (pressOutside); motion and a release outside go
// nowhere.
func (m *Model) floatMouse(msg tea.MouseMsg) (cmd tea.Cmd, handled bool) {
	f := m.shell.float
	r := m.slotRect(f)
	e := msg.Mouse()
	kind := MousePress
	switch msg.(type) {
	case tea.MouseMotionMsg:
		kind = MouseMotion
	case tea.MouseReleaseMsg:
		kind = MouseRelease
	}
	if within(r, e.X, e.Y) {
		return f.Mouse(m, slotMouse(r, msg, kind)), true
	}
	if kind != MousePress {
		if m.copy != nil && m.copy.dragging {
			m.termMouse(msg) // a selection dragged past the float's edge
		}
		return nil, true
	}
	if i, ok := f.(*improveFloat); ok && i.step == improveTaking {
		return nil, true // it stays until Claude takes keys again
	}
	return m.CloseFloat(), false
}

// openTabFloat is the open float when it shows a tab, else nil: not for a
// page of the window's own.
func (m *Model) openTabFloat() TabFloat {
	if f := m.openScope(); f != nil && f.page(m) != nil {
		return nil
	}
	tf, _ := m.shell.float.(TabFloat)
	return tf
}

// FloatWheel is a float that scrolls: delta rows, + down, as Block's Wheel.
type FloatWheel interface {
	Wheel(m *Model, delta int)
}

// tabFloatWheel is a wheel notch over the open tab float's terminal: its
// program's when it wants the wheel, else it scrolls the float back, as in
// a tab. It reports whether a float is up, as the wheel then goes nowhere
// under it.
func (m *Model) tabFloatWheel(msg tea.MouseWheelMsg) bool {
	if m.shell.float == nil {
		return false
	}
	if f := m.openScope(); f != nil {
		f.wheel(m, msg)
		return true
	}
	if fw, ok := m.shell.float.(FloatWheel); ok {
		if m.onChanges() && !within(m.slotRect(m.shell.float), msg.X, msg.Y) {
			return false // a page has no say over the columns beside it
		}
		if within(m.slotRect(m.shell.float), msg.X, msg.Y) {
			switch msg.Button {
			case tea.MouseWheelDown:
				fw.Wheel(m, wheelstep.Lines())
			case tea.MouseWheelUp:
				fw.Wheel(m, -wheelstep.Lines())
			}
		}
		return true
	}
	if tf := m.openTabFloat(); tf != nil {
		in := tf.Inner(m)
		in.H = m.termShownRows()
		if within(in, msg.X, msg.Y) {
			m.wheel(msg)
		}
	}
	return true
}

// floatPaste sends a paste to the open tab float's tab, or holds it until
// there is one. A page gets it itself, when it can take one. It reports
// whether a float is up: a float that shows no tab has nowhere for it, and it
// never reaches the terminal under the float.
func (m *Model) floatPaste(text string) (bool, tea.Cmd) {
	if m.shell.float == nil {
		return false, nil
	}
	if p, ok := m.shell.float.(Paster); ok && p.Paste(m, text) {
		return true, nil // its own text box's
	}
	f := m.openScope()
	if f != nil {
		f.esc = false
	}
	if f != nil && f.page(m) != nil {
		if p, ok := f.page(m).(FloatPaster); ok {
			return true, p.Paste(m, text)
		}
		t, _ := f.named(m, f.on)
		m.notice = t.Title + " doesn't take a paste"
		return true, nil
	}
	if m.openTabFloat() != nil {
		m.toLive()
		m.toProgram("", protocol.Message{Type: protocol.TypePaste, Text: text})
		m.drafts(tea.PasteMsg{Content: text})
	}
	return true, nil
}

// floatKey is key msg with a float up, after the window's modes: the
// float's Key first, then esc closes it, then the prefix and the window's
// direct keys. Anything else is dropped: never a block's or the program's.
func (m *Model) floatKey(f Float, msg tea.KeyPressMsg) tea.Cmd {
	m.nowTyping(msg.String())
	if took, cmd := f.Key(m, msg); took {
		if m.shell.float == f {
			m.drafts(msg)
		}
		return cmd
	}
	m.typedAway()
	k := msg.String()
	if k == "esc" {
		return m.CloseFloat()
	}
	if k == m.keymap.Prefix() {
		return m.startPrefix()
	}
	if a, ok := m.keymap.Direct(k); ok {
		if m.keymap.IsPlugin(a) && !m.pluginKeyHolds(m.contextTab(), string(a), k) {
			return nil
		}
		return m.do(a)
	}
	return nil
}
