package app

// This file is the floating space as a float (ctrl+\): the scratch shells
// and pins, over the whole terminal area with what's round it left as it
// is. There's one for the window, whatever tab or project is under it. Its
// new shells belong to the main harness, so they outlive any session; a pin
// belongs to the tab it was pinned to, which is how the server finds it.
// Every key but the window's own goes to the tab showing, esc included, and
// next, previous, new and close are about the space's own tabs. Hiding it
// leaves them running.

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// shellStarting is the line the space shows until the server has made its
// first tab.
const shellStarting = "Starting a shell…"

// spaceClosingFor is how long a tab being closed is left out of the space.
// One still there after that didn't close.
const spaceClosingFor = 5 * time.Second

// floatSpace is the floating space over the screen. While it's down,
// Model.spaceLast is the tab it showed last.
type floatSpace struct {
	shown   string     // the tab showing, "" until there is one
	back    string     // the tab that showed before one asked for, to go back to
	asks    []spaceAsk // tabs asked for that haven't come yet, oldest first
	harness string     // the id of the harness message its shells wait on, "" for none
	wanted  int        // the shells to ask for once that harness is there
}

// spaceAsk is a tab asked for with new message id: a shell of owner, or the
// tab of owner's pin.
type spaceAsk struct{ id, owner, pin string }

func (f *floatSpace) Name() string { return "floating-space" }
func (f *floatSpace) Tab() string  { return f.shown }
func (f *floatSpace) Dims() bool   { return false }

// Closed keeps the tab that showed for the next time it opens.
func (f *floatSpace) Closed(m *Model) {
	if id := cmp.Or(f.shown, f.back); id != "" {
		m.spaceLast = id
	}
}

func (f *floatSpace) Rect(m *Model, window, term Rect) Rect { return term }

// rowRows is how many rows the names of its tabs take: none for one tab,
// which the title names.
func (f *floatSpace) rowRows(m *Model) int {
	if len(m.openSpaceTabs()) > 1 {
		return 1
	}
	return 0
}

// Inner is the terminal inside the border, below the row of names.
func (f *floatSpace) Inner(m *Model) Rect {
	_, r := m.floatAreas()
	row := f.rowRows(m)
	return Rect{X: r.X + 1, Y: r.Y + 1 + row, W: max(r.W-2, 1), H: max(r.H-2-row, 1)}
}

// floatSpaceFits reports whether the terminal area has room for the space.
func (m *Model) floatSpaceFits() bool {
	_, term := m.floatAreas()
	return term.W >= spaceMinW && term.H >= spaceMinH
}

func (f *floatSpace) View(m *Model, w, h int) string {
	title := "Floating space"
	if tabs := m.FloatingSpaceTabs(); f.shown != "" {
		if i := tabIndex(tabs, f.shown); i >= 0 {
			title += " · " + cleanLine(tabs[i].Name)
		}
	}
	right := ""
	if k := shortPrefixKey(m.keymap.KeyFor(keys.Float)); k != "" {
		right = k + " hide"
	}
	inner, rows := max(w-2, 1), max(h-2-f.rowRows(m), 1)
	body := m.startingBody(shellStarting, inner, rows)
	if f.shown != "" {
		body = m.termBody(inner, rows)
	}
	if f.rowRows(m) > 0 {
		body = append([]string{f.row(m, inner)}, body...)
	}
	return m.frameBox(title, right, w, h, strings.Join(body, "\n"), true)
}

// spaceCell is a tab's name in the space's row: its text, and the column it
// starts at inside the border.
type spaceCell struct {
	tab  protocol.TabInfo
	text string
	x    int
}

// cells are the names in the space's row, width wide. When they don't all
// fit, the first ones are left out until the one showing does.
func (f *floatSpace) cells(m *Model, width int) []spaceCell {
	var cells []spaceCell
	end, shownEnd := 0, 0
	for i, t := range m.openSpaceTabs() {
		c := spaceCell{tab: t, text: " " + spaceLabel(t, i) + " ", x: end}
		end += ansi.StringWidth(c.text) + 1 // and the │ after it
		if t.ID == f.shown {
			shownEnd = end - 1
		}
		cells = append(cells, c)
	}
	from := 0
	for from < len(cells)-1 && cells[from].tab.ID != f.shown && shownEnd-cells[from].x > width {
		from++
	}
	if len(cells) == 0 {
		return nil
	}
	off := cells[from].x
	cells = cells[from:]
	for i := range cells {
		cells[i].x -= off
	}
	return cells
}

// spaceLabel is how the at'th tab of the space, t, is named in its row and
// in the question before closing it: "⌗ 1 zsh", or "📌 3 <first line>" for a
// pin.
func spaceLabel(t protocol.TabInfo, at int) string {
	mark := "⌗"
	if t.Pin != "" {
		mark = "📌"
	}
	return mark + " " + strconv.Itoa(at+1) + " " + cleanLine(t.Name)
}

// row is the names of the space's tabs with the one showing highlighted,
// then its folder when there's room.
func (f *floatSpace) row(m *Model, width int) string {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	on := lipgloss.NewStyle().Foreground(m.theme.Accent).Bold(true).Background(m.theme.Selected)
	var parts []string
	cwd := ""
	for _, c := range f.cells(m, width) {
		style := muted
		if c.tab.ID == f.shown {
			style, cwd = on, c.tab.Cwd
		}
		parts = append(parts, style.Render(c.text))
	}
	row := strings.Join(parts, muted.Render("│"))
	if cwd != "" {
		dir := folder(cwd, m.home, max(width/3, 1))
		if gap := width - ansi.StringWidth(row) - ansi.StringWidth(dir) - 1; gap >= 1 {
			row += strings.Repeat(" ", gap) + muted.Render(dir) + " "
		}
	}
	return fit(row, width)
}

// Key sends every key to the tab showing but the window's own: the prefix
// and the direct keys. The keys that move focus between blocks are the
// tab's, as there are no blocks to move to.
func (f *floatSpace) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if name := k.String(); m.windowKey(name) {
		switch a, _ := m.keymap.Direct(name); a {
		case keys.FocusLeft, keys.FocusDown, keys.FocusUp, keys.FocusRight:
		default:
			return false, nil
		}
	}
	m.sendKey(k)
	return true, nil
}

// does runs window action a when it's about the space's own tabs while the
// space is open, reporting whether it was: never about the session under it.
func (f *floatSpace) does(m *Model, a keys.Action) bool {
	switch a {
	case keys.NextTab:
		f.step(m, 1)
	case keys.PrevTab:
		f.step(m, -1)
	case keys.NewTab:
		f.await(m)
		f.newShell(m, true)
		m.syncShow()
	case keys.CloseTab:
		f.closeShown(m)
	default:
		return false
	}
	return true
}

// Mouse is a press on a name in the row, which shows that tab, and
// otherwise the terminal's.
func (f *floatSpace) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Y != 1 || f.rowRows(m) == 0 {
		m.tabFloatMouse(e)
		return nil
	}
	col, width := e.X-1, f.Inner(m).W
	if e.Button != tea.MouseLeft || col < 0 || col >= width {
		return nil
	}
	for _, c := range f.cells(m, width) {
		if col >= c.x && col < c.x+ansi.StringWidth(c.text) {
			f.pick(m, c.tab.ID)
			break
		}
	}
	return nil
}

func (f *floatSpace) Cursor(m *Model) (x, y int, ok bool) { return m.tabFloatCursor(f) }

// Hints are the window's: the float's own line says how to hide it.
func (f *floatSpace) Hints(m *Model) []Hint { return m.terminalHints() }

// FloatingSpaceTabs is the floating space's tabs, oldest first: every shell
// and pin there is, whichever tab it belongs to, but not plugins' spaces.
func (m *Model) FloatingSpaceTabs() []protocol.TabInfo {
	return spaceTabsIn(m.floats)
}

// openSpaceTabs is FloatingSpaceTabs without those being closed, which the
// server lists until their programs exit.
func (m *Model) openSpaceTabs() []protocol.TabInfo {
	return slices.DeleteFunc(m.FloatingSpaceTabs(), func(t protocol.TabInfo) bool {
		at, closing := m.spaceClosing[t.ID]
		return closing && m.now().Sub(at) < spaceClosingFor
	})
}

// spaceTabsIn is those of tabs that are the floating space's, oldest first.
func spaceTabsIn(tabs []protocol.TabInfo) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, t := range tabs {
		if t.FloatOf != "" && t.Space == "" {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.TabInfo) int { return a.Order - b.Order })
	return out
}

// tabIndex is where tab id is in tabs, -1 when it isn't.
func tabIndex(tabs []protocol.TabInfo, id string) int {
	return slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == id })
}

// openFloatSpace is the open float when it's the floating space, else nil.
func (m *Model) openFloatSpace() *floatSpace {
	f, _ := m.shell.float.(*floatSpace)
	return f
}

// floatSpaceUp is the floating space wherever it is among the floats, nil
// when it's down.
func (m *Model) floatSpaceUp() *floatSpace {
	for _, f := range append([]Float{m.shell.float}, m.shell.under...) {
		if s, is := f.(*floatSpace); is {
			return s
		}
	}
	return nil
}

// spaceTab is the tab the space opens on: the one that showed last when
// it's still there, else the first, "" when the space is empty.
func (m *Model) spaceTab() string {
	tabs := m.openSpaceTabs()
	if tabIndex(tabs, m.spaceLast) >= 0 {
		return m.spaceLast
	}
	if len(tabs) > 0 {
		return tabs[0].ID
	}
	return ""
}

// toggleFloatSpace closes the floating space when it's the open float, and
// otherwise opens it, asking for a shell when it's empty.
func (m *Model) toggleFloatSpace() tea.Cmd {
	if m.openFloatSpace() != nil {
		return m.CloseFloat()
	}
	if f := m.showFloatSpace(m.spaceTab()); f != nil && f.shown == "" {
		f.newShell(m, false)
	}
	return nil
}

// showFloatSpace opens the space on tab id, "" for one still to come. It's
// nil, with a notice, when the terminal area is too small for it.
func (m *Model) showFloatSpace(id string) *floatSpace {
	if !m.floatSpaceFits() {
		m.notice = floatTooSmall
		return nil
	}
	f := &floatSpace{shown: id}
	m.OpenFloat(f)
	m.toastSeen(id)
	return f
}

// goToShell shows tab id of the floating space, opening the space when it
// isn't the open float.
func (m *Model) goToShell(id string) {
	if f := m.openFloatSpace(); f != nil {
		f.pick(m, id)
		return
	}
	m.showFloatSpace(id)
}

// openPin opens the floating space on the tab of the open session's pin id,
// asking for that tab when it isn't there yet.
func (m *Model) openPin(id string) {
	owner := m.focused
	tab := ""
	if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.Pin == id && t.FloatOf == owner }); i >= 0 {
		tab = m.floats[i].ID
	}
	f := m.openFloatSpace()
	if f == nil {
		f = m.showFloatSpace(tab)
	} else if tab != "" {
		f.pick(m, tab)
	}
	if f != nil && tab == "" && !slices.ContainsFunc(f.asks, func(a spaceAsk) bool { return a.pin == id }) {
		f.await(m)
		f.send(m, spaceAsk{owner: owner, pin: id}, false)
		m.syncShow()
	}
}

// await has the space wait for a tab about to be asked for, so keys typed
// from now are that one's and not the one's that was showing.
func (f *floatSpace) await(m *Model) {
	if f.shown != "" {
		back := f.shown
		f.set(m, "")
		f.back = back
	}
}

// newShell asks for a shell of the main harness's, which shows once it
// comes. With no main harness yet the server is asked for that first. The
// plain ask for a first shell gets the one there is if another window has
// just made it; another is always a new one.
func (f *floatSpace) newShell(m *Model, another bool) {
	top := m.topHarnessID()
	if top == "" {
		f.wanted++
		if f.harness == "" {
			m.harnessSeq++
			f.harness = "harness-" + strconv.Itoa(m.harnessSeq)
			m.send(protocol.Message{Type: protocol.TypeHarness, ID: f.harness})
		}
		return
	}
	// The server counts a plugin's space of the harness as its float too.
	another = another || slices.ContainsFunc(m.floats, func(t protocol.TabInfo) bool { return t.FloatOf == top })
	f.send(m, spaceAsk{owner: top}, another)
}

// send asks the server for a, and waits for it.
func (f *floatSpace) send(m *Model, a spaceAsk, another bool) {
	m.floatSeq++
	a.id = "float-" + strconv.Itoa(m.floatSeq)
	f.asks = append(f.asks, a)
	msg := protocol.Message{Type: protocol.TypeNew, ID: a.id, Kind: "shell", FloatOf: a.owner, Pin: a.pin, Another: another}
	if t, ok := m.openTab(); ok && a.pin == "" {
		msg.Tab = t.ID // it starts in that tab's folder
	}
	m.send(msg)
}

// harnessCame asks for the shells that waited on the main harness, tab id.
func (f *floatSpace) harnessCame(m *Model, id string) {
	n := f.wanted
	f.harness, f.wanted = "", 0
	for i := range n {
		f.send(m, spaceAsk{owner: id}, i > 0)
	}
	m.sendShow() // the server counts the harness as shown from its answer
}

// spaceWaitsOn is the floating space when its shells wait on the answer to
// harness message id, else nil.
func (m *Model) spaceWaitsOn(id string) *floatSpace {
	if f := m.floatSpaceUp(); f != nil && id != "" && f.harness == id {
		return f
	}
	return nil
}

// set makes id the tab showing. The caller tells the server.
func (f *floatSpace) set(m *Model, id string) {
	if id == f.shown {
		return
	}
	if m.shell.float == Float(f) {
		m.leaveCopy()
	}
	f.shown, f.back = id, ""
	m.toastSeen(id)
}

// pick shows tab id, which A chose.
func (f *floatSpace) pick(m *Model, id string) {
	if f.shown == "" {
		m.dropHeld() // typed for one still on its way
	}
	f.set(m, id)
	m.syncShow()
}

// step shows the tab after the one showing (1) or before it (-1), going
// round at the ends.
func (f *floatSpace) step(m *Model, step int) {
	tabs := m.openSpaceTabs()
	if at := tabIndex(tabs, cmp.Or(f.shown, f.back)); at >= 0 {
		f.pick(m, tabs[(at+step+len(tabs))%len(tabs)].ID)
	}
}

// waiting reports whether a tab asked for is still to come.
func (f *floatSpace) waiting() bool { return len(f.asks) > 0 || f.harness != "" }

// settle is what shows with no tab showing: nothing yet while one is on its
// way, else the one that showed before it, else the space's last or first.
// It reports whether there's none, and the space is to close.
func (f *floatSpace) settle(m *Model) (done bool) {
	if f.shown != "" || f.waiting() {
		return false
	}
	id := cmp.Or(f.back, m.spaceTab())
	if id == "" {
		return true
	}
	if m.shell.float == Float(f) {
		m.dropHeld() // typed for the one that didn't come
	}
	f.set(m, id)
	return false
}

// takeDown closes the space, wherever it is among the floats.
func (f *floatSpace) takeDown(m *Model) {
	m.takeDownFloats(func(x Float) bool { return x == Float(f) })
}

// floatSpaceRefused drops what the space asked for with message id, which the
// server couldn't make (the bottom bar says why). With nothing left to show
// it closes.
func (m *Model) floatSpaceRefused(id string) {
	f := m.floatSpaceUp()
	if f == nil || id == "" {
		return
	}
	if f.harness == id {
		f.harness, f.wanted = "", 0
	} else if i := slices.IndexFunc(f.asks, func(a spaceAsk) bool { return a.id == id }); i >= 0 {
		f.asks = slices.Delete(f.asks, i, i+1)
	} else {
		return
	}
	if f.settle(m) {
		f.takeDown(m)
		return
	}
	m.syncShow()
}

// followFloatSpace follows a new list of tabs, old being the floats before
// it. When the tab showing has gone, the next one shows, else the one
// before. A tab asked for shows as it comes. With nothing left the space
// closes.
func (m *Model) followFloatSpace(old []protocol.TabInfo) {
	maps.DeleteFunc(m.spaceClosing, func(id string, at time.Time) bool {
		return tabIndex(m.floats, id) < 0 || m.now().Sub(at) >= spaceClosingFor
	})
	f := m.floatSpaceUp()
	if f == nil {
		return
	}
	now := m.openSpaceTabs()
	if f.shown != "" && tabIndex(now, f.shown) < 0 {
		f.set(m, nextTo(spaceTabsIn(old), now, f.shown))
	}
	if f.back != "" && tabIndex(now, f.back) < 0 {
		f.back = nextTo(spaceTabsIn(old), now, f.back)
	}
	for _, t := range now {
		// A new shell answers the oldest ask for one of its owner's. A pin
		// has one tab, so any of it is the answer.
		i := slices.IndexFunc(f.asks, func(a spaceAsk) bool { return a.owner == t.FloatOf && a.pin == t.Pin })
		if i >= 0 && (t.Pin != "" || tabIndex(old, t.ID) < 0) {
			f.asks = slices.Delete(f.asks, i, i+1)
			f.set(m, t.ID)
		}
	}
	if f.settle(m) {
		f.takeDown(m)
	}
}

// closeShown closes the tab showing, asking first when something runs in it
// (never for a pin's, which only shows the pin). The next one shows, else
// the one before; closing the only one closes the space. With the tab still
// being made only the space closes.
func (f *floatSpace) closeShown(m *Model) {
	tabs := m.openSpaceTabs()
	at := tabIndex(tabs, f.shown)
	if at < 0 {
		m.CloseFloat()
		return
	}
	tab := tabs[at]
	end := func() tea.Cmd {
		// The window leaves it before it's closed, so the server has no
		// focus to move when it goes.
		now := m.openSpaceTabs()
		if m.spaceClosing == nil {
			m.spaceClosing = map[string]time.Time{}
		}
		m.spaceClosing[tab.ID] = m.now()
		if f := m.floatSpaceUp(); f != nil && f.shown == tab.ID {
			f.set(m, nextTo(now, m.openSpaceTabs(), tab.ID))
			if f.shown == "" && !f.waiting() {
				f.takeDown(m)
			}
		}
		m.syncShow()
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: tab.ID})
		return nil
	}
	if !tab.Running || tab.Pin != "" {
		end()
		return
	}
	m.ask("Close "+spaceLabel(tab, at)+"?", "Its program stops.", "close", "keep it", modeTab, end)
}

// handBack is what the server does when the shell or pin with its focus ends
// by itself (exit typed in it): it gives focus to the tab that owned it, and
// takes the window there and to that tab's project. That was right when a
// tab's shells only showed over it. Now it would take A to the main harness,
// so the window ignores that for handBackFor, and stays where it is.
type handBack struct {
	owner string
	until time.Time
}

// handBackFor is how long after a shell ends the server's move to its owner
// can still come.
const handBackFor = 2 * time.Second

// shellEnded notes, at new list msg, that the shell with the server's focus
// has ended, when the window isn't on its owner. It reports whether it has.
func (m *Model) shellEnded(msg protocol.Message) bool {
	i := tabIndex(m.floats, m.sentFocused)
	if i < 0 || m.floats[i].Space != "" || tabIndex(msg.Tabs, m.sentFocused) >= 0 {
		return false
	}
	owner := m.floats[i].FloatOf
	if owner == m.focused && !m.nothingOpen() || tabIndex(msg.Tabs, owner) < 0 {
		return false
	}
	m.handBack = handBack{owner: owner, until: m.now().Add(handBackFor)}
	return true
}

// handedBack reports whether the server naming tab id as the window's is
// only it giving focus to an ended shell's owner.
func (m *Model) handedBack(id string) bool {
	return id != "" && m.handBack.owner == id && m.now().Before(m.handBack.until)
}

// projectHandedBack reports whether new list msg names the project of an
// ended shell's owner because the server gave it focus.
func (m *Model) projectHandedBack(msg protocol.Message) bool {
	i := tabIndex(msg.Tabs, m.handBack.owner)
	return i >= 0 && m.handedBack(m.handBack.owner) && msg.Tabs[i].ProjectID == msg.Project
}

// stayPut tells the server the window is still on its tab and in its
// project, after a shell ended. Where the next shell shows, the window's
// tab is shown alone first: the server doesn't move the window's project
// for a show focused on a tab of the main harness's.
func (m *Model) stayPut() {
	back := m.handBack
	if i := tabIndex(m.allTabs, back.owner); i < 0 || m.allTabs[i].ProjectID == m.project {
		return
	}
	if m.leftBehind() || m.nothingOpen() || m.focused == "" {
		m.askProject(m.project)
		m.handBack = back
		return
	}
	if !m.floatHasFocus() || m.w == 0 || m.h == 0 || m.awaiting {
		return // the last show was of the tab itself
	}
	shown, _ := m.shown()
	m.sentShown, m.sentFocused = shown[:1], shown[0].Tab
	m.showMoves()
	m.send(protocol.Message{Type: protocol.TypeShow, Shown: m.sentShown, Focused: m.sentFocused, Covered: m.sentCovered})
	m.sendShow()
}
