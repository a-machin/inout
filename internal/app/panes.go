package app

// This file is split panes: two or more tabs sharing the session panel. The
// one with the keys is the focused tab, as with no split, and the others are
// on screen beside it: live, and never sent a key.

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// Why a tab can't be a pane.
const (
	noPaneRoom = "No room for another pane"
	noPaneTab  = "Only an open tab can be a pane"
	samePane   = "A tab can't go beside itself"
)

// splitWith is which split shows when the user goes to tab, as an index in
// m.splits, -1 for the tab alone. A split stays together: going to any of its
// tabs shows all of it, and going to one outside shows that one alone.
func (m *Model) splitWith(tab string) int {
	return slices.IndexFunc(m.splits, func(p layout.Panes) bool { return p.Has(tab) })
}

// panesWith is the panes of tab's split and where they go, nil when tab is in
// none, fills the session panel, or that has no room for them all.
func (m *Model) panesWith(tab string) []layout.Pane {
	i := m.splitWith(tab)
	if i < 0 || m.fills(tab) || !m.splitFits(m.splits[i]) {
		return nil
	}
	area := m.splitArea()
	if shown, ok := m.shownSplit(); ok && shown.Has(tab) {
		area, _ = m.dockSplit(m.shellLayout().Term) // the user may be in the strip
	}
	panes, _ := m.splits[i].Rects(area)
	return panes
}

// splitArea is what the panes of a split share: the session panel, less the
// strip's closed box along the bottom. That has its room while its program is
// started again too, or the panes would change size with it.
func (m *Model) splitArea() Rect {
	area := m.shellLayout().Term
	if m.dockRoom() && m.framed() {
		area.H -= 1 + 2
	}
	return area
}

// splitFits is whether split has room, with the strip's box under it.
func (m *Model) splitFits(split layout.Panes) bool {
	_, fits := split.Rects(m.splitArea())
	return fits
}

// shownSplit is the split on screen. The strip's size depends on it, so it
// doesn't go by where the panes are.
func (m *Model) shownSplit() (layout.Panes, bool) {
	if len(m.splits) == 0 || m.nothingOpen() {
		return layout.Panes{}, false
	}
	i := m.splitWith(m.focused)
	if i < 0 || m.fills(m.focused) || !m.splitFits(m.splits[i]) {
		return layout.Panes{}, false
	}
	return m.splits[i], true
}

// panes is the panes on screen, nil when the open tab has the session panel to
// itself.
func (m *Model) panes() []layout.Pane {
	if len(m.splits) == 0 || m.nothingOpen() {
		return nil
	}
	return m.panesWith(m.focused)
}

// paneRect is where tab goes in the window, its border included: its pane, or
// the whole session panel when it has that to itself.
func (m *Model) paneRect(tab string) Rect {
	for _, p := range m.panesWith(tab) {
		if p.Tab == tab {
			return p.Rect
		}
	}
	return m.shellLayout().Term
}

// paneAt is the tab whose pane is under window cell x, y, "" for none or with
// no split on screen.
func (m *Model) paneAt(x, y int) string {
	for _, p := range m.panes() {
		if within(p.Rect, x, y) {
			return p.Tab
		}
	}
	return ""
}

// paneTowards is the tab in the pane d of the one with the keys, "" for none or
// with the keys in another block. A pane that fills the panel has those it
// hides round it, as going to one shows them all.
func (m *Model) paneTowards(d dir) string {
	if m.shell.focus != BlockTerminal {
		return ""
	}
	panes := m.panes()
	if i := m.splitWith(m.focused); panes == nil && i >= 0 && m.filled[m.focused] && !m.nothingOpen() {
		panes, _ = m.splits[i].Rects(m.splitArea()) // none when they wouldn't fit
	}
	return layout.Towards(panes, m.focused, layout.Side(d))
}

// pressPane is a press at window cell x, y in a pane without the keys: it
// gives that pane the keys, so the press goes on to its program. A rename and
// anything else that waits for its own keys keeps them, and so does a pane the
// press only takes the keys to: from the strip, as stepping out of that moves
// the cells under the press. It reports whether the press goes on.
func (m *Model) pressPane(x, y int) bool {
	tab := m.paneAt(x, y)
	if tab == "" || tab == m.focused {
		return false
	}
	switch m.mode {
	case modeTab, modeCopy, modePrefix:
	default:
		return false
	}
	strip := m.dockLit()
	m.goToTab(tab)
	m.gutter = m.gutterWidth() // the press is to land in this pane's cells
	return !strip
}

// otherPanes is the panes on screen without the keys, in the order they'd take
// them: those after the one that has them, then those before it, nearest first.
func (m *Model) otherPanes() []layout.Pane {
	panes := m.panes()
	at := slices.IndexFunc(panes, func(p layout.Pane) bool { return p.Tab == m.focused })
	if at < 0 {
		return nil
	}
	return nearestFrom(panes, at)
}

// nextPane is the pane that takes the keys from tab gone, "" for none: the
// first the last show had that's still here, on screen or hidden behind it. The
// server picks the same one.
func (m *Model) nextPane(gone string) string {
	if len(m.sentShown) == 0 || m.sentShown[0].Tab != gone {
		return ""
	}
	for _, s := range slices.Concat(m.sentShown[1:], m.sentHidden) {
		if s.Pane && m.isTab(s.Tab) {
			return s.Tab
		}
	}
	return ""
}

// panesHidden is the panes of the open tab's split that aren't on screen, in the
// order they'd take the keys if it closed, each at the size it would then have.
func (m *Model) panesHidden() []protocol.ShownTab {
	i := m.splitWith(m.focused)
	if _, shown := m.shownSplit(); i < 0 || shown || m.nothingOpen() {
		return nil
	}
	tabs, rest := m.splits[i].Tabs(), m.splits[i].Without(m.focused)
	panes, _ := rest.Rects(m.splitArea())
	if len(tabs) == 2 {
		panes = nil // no split is left, so nothing keeps room for the strip
	}
	var out []protocol.ShownTab
	for _, tab := range nearestFrom(tabs, slices.Index(tabs, m.focused)) {
		r := m.shellLayout().Term // with no room for them all, it fills the panel in its turn
		if j := slices.IndexFunc(panes, func(p layout.Pane) bool { return p.Tab == tab }); j >= 0 {
			r = panes[j].Rect
		}
		w, h := m.inFrame(r)
		out = append(out, protocol.ShownTab{Tab: tab, Cols: w - m.shrinkFor(w, h), Rows: h, Pane: true})
	}
	return out
}

// nearestFrom is all without the one at at, in the order the panes of a split take
// the keys from it: those after it, then those before it, nearest first.
func nearestFrom[T any](all []T, at int) []T {
	before := slices.Clone(all[:at])
	slices.Reverse(before)
	return append(slices.Clone(all[at+1:]), before...)
}

// notPanes is shown without the panes that haven't the keys.
func notPanes(shown []protocol.ShownTab) []protocol.ShownTab {
	return slices.DeleteFunc(slices.Clone(shown), func(s protocol.ShownTab) bool { return s.Pane })
}

// sentNothingOver reports whether the last show had nothing over the tab with
// the keys: no float, just other panes and the strip perhaps.
func (m *Model) sentNothingOver() bool {
	return !slices.ContainsFunc(m.sentShown[1:], func(s protocol.ShownTab) bool { return !s.Pane && s.Tab != m.dock.tab })
}

// SplitBeside puts tab in a pane on a side of the one showing tab at, taking
// half of its room and leaving any split it was in. The keys stay where they
// are. It's "" once done, else why it can't be, to show in the bottom bar.
func (m *Model) SplitBeside(tab, at string, side layout.Side) string {
	switch {
	case !m.isTab(tab) || !m.isTab(at):
		return noPaneTab
	case tab == at:
		return samePane
	}
	split := m.besideIn(tab, at, side)
	if !m.splitFits(split) {
		return noPaneRoom
	}
	delete(m.filled, at) // what was added is to show
	rest := slices.DeleteFunc(withoutPane(m.splits, tab), func(p layout.Panes) bool { return p.Has(at) })
	m.changeSplits(append(rest, split))
	return ""
}

// besideIn is at's split with tab on a side of it, as SplitBeside would leave
// it.
func (m *Model) besideIn(tab, at string, side layout.Side) layout.Panes {
	split := layout.OnePane(at)
	if i := m.splitWith(at); i >= 0 {
		split = m.splits[i].Without(tab)
	}
	return split.Beside(at, tab, side)
}

// LeaveSplit takes tab out of its split, which gives its room to the rest. The
// tab goes on as any other, and still shows, alone, when it has the keys.
func (m *Model) LeaveSplit(tab string) {
	if m.splitWith(tab) >= 0 {
		m.changeSplits(withoutPane(m.splits, tab))
	}
}

// withoutPane is splits with tab taken out, as a new list. A split of one is
// no split.
func withoutPane(splits []layout.Panes, tab string) []layout.Panes {
	var left []layout.Panes
	for _, p := range splits {
		if p = p.Without(tab); len(p.Tabs()) > 1 {
			left = append(left, p)
		}
	}
	return left
}

// changeSplits makes splits the window's: tells the server, which keeps them
// and tells the other windows, then shows what changed. Every change the user makes
// to a split goes through here, once per change.
func (m *Model) changeSplits(splits []layout.Panes) {
	m.splits = splits
	m.sendSplits()
	m.syncShow()
}

// sendSplits counts a change to the splits and sends them all, if the server
// keeps them. One it doesn't get waits for the next server that does, and one
// made before any server has sent its own waits for those (splitsArrived), as it
// would take their place.
func (m *Model) sendSplits() {
	m.splitsAsked++
	if t, ok := m.srv.(interface{ TakesSplits() bool }); ok && t.TakesSplits() && m.splitsSeen {
		m.send(protocol.Message{Type: protocol.TypeSplits, Splits: m.splits, Asked: m.splitsAsked})
	}
}

// splitsArrived is the server's splits, as another window or this one left
// them, unless they're from before the last change made here. The first ever
// to come are added to what the user split on an older server, which kept none.
func (m *Model) splitsArrived(msg protocol.Message) {
	if m.splitsSeen && msg.Asked < m.splitsAsked {
		return
	}
	own, seen := m.splits, m.splitsSeen
	m.splits, m.splitsTaken, m.splitsSeen = m.withDragged(msg.Splits), m.splitsAsked, true
	if seen || len(own) == 0 {
		m.syncShow()
		return
	}
	all := slices.Clone(own)
	for _, p := range msg.Splits {
		if !slices.ContainsFunc(p.Tabs(), func(tab string) bool {
			return slices.ContainsFunc(own, func(o layout.Panes) bool { return o.Has(tab) })
		}) {
			all = append(all, p)
		}
	}
	m.changeSplits(all)
}

// splitsReconnected is a new server in place of the old one, which may have
// gone before it took the last change: the new one is then sent that.
func (m *Model) splitsReconnected() {
	m.pagesLost()
	lost := m.splitsSeen && m.splitsTaken < m.splitsAsked
	m.splitsAsked, m.splitsTaken = 0, 0
	if lost {
		m.sendSplits()
	}
}

// prunePanes takes the tabs that aren't in the list out of their splits. The
// server isn't told: it knows which have gone and which may come back.
func (m *Model) prunePanes() {
	for _, p := range slices.Clone(m.splits) {
		for _, tab := range p.Tabs() {
			if !m.isTab(tab) {
				m.splits = withoutPane(m.splits, tab)
			}
		}
	}
}

// paneLayers is layers with the panes without the keys drawn over them, live or
// where they're scrolled back to (panescroll.go), each cut to its own size, as
// its tab may be another size in another window.
func (m *Model) paneLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	for _, p := range m.otherPanes() {
		w, h := m.inFrame(p.Rect)
		layers = append(layers, lipgloss.NewLayer(m.paneFrame(p)).X(p.X).Y(p.Y))
		if m.comesBack(p.Tab) {
			layers = append(layers, lipgloss.NewLayer(strings.Join(m.startingBody(m.comingText(p.Tab), w, 1), "\n")).X(p.X+1).Y(p.Y+1))
			continue
		}
		s := m.screens[p.Tab]
		if s == nil {
			continue
		}
		g := m.paneGutter(p.Tab, w, h)
		if g > 0 {
			layers = append(layers, lipgloss.NewLayer(m.liveGutterRows(p.Tab, g, h)).X(p.X+1).Y(p.Y+1))
		}
		rows := s.lines[:min(h, len(s.lines))]
		if sb := m.parked[p.Tab]; sb != nil {
			rows = sb.rows(s, h)
		}
		lines := strings.Join(rows, "\n")
		layers = append(layers, lipgloss.NewLayer(boxed(lines, w-g, h)).X(p.X+1+g).Y(p.Y+1))
	}
	return layers
}

// paneTitleLeast is how much of a stopped pane's title stays, its symbol
// included, however long the reason after it is. A longer key stays whole.
const paneTitleLeast = 9

// paneTitle is the title of a pane without the keys, room cells wide at most,
// and its colour. When the session needs A its symbol and title are purple, and
// when it stopped on an error they're red and say why. Without room for that
// the title loses its repo, then its project, and only then the end of the
// session's name, as the pane with the keys does (sideTitle).
func (m *Model) paneTitle(tab string, room int) (string, color.Color) {
	t, ok := m.tabInfo(tab)
	if !ok {
		return "", m.theme.Muted
	}
	symbol, _ := stateRight(t, m.now())
	if symbol == "◌" && t.Look != "" {
		symbol = "✦" // flagged in the middle of a turn
	}
	mark, why, least, colour := "", "", paneTitleLeast, m.theme.Muted
	if c := m.symbolColour(symbol, colour); c == m.theme.NeedsYou {
		mark, colour = symbol+" ", c
	} else if t.State == "error" {
		mark, why, colour = symbol+" ", " · "+stoppedText(t), c
	}
	parts := m.titleParts(t)
	for len(parts) > 1 && ansi.StringWidth(mark+strings.Join(parts, crumbSep)+why) > room {
		parts = parts[1:]
	}
	if key := cleanLine(t.Key); why != "" && key != "" && strings.HasPrefix(parts[len(parts)-1]+" ", key+" ") {
		least = max(least, ansi.StringWidth(mark+key+"…"))
	}
	title := mark + strings.Join(parts, crumbSep)
	why = ansi.Truncate(why, max(room-min(ansi.StringWidth(title), least), 0), "…") // the title is cut before it
	return ansi.Truncate(title, room-ansi.StringWidth(why), "…") + why, colour
}

// paneFrame is the border of a pane without the keys, with its session's title
// on it, how far back it's scrolled and the button that takes it out of the
// split, all dimmed but for what paneTitle colours.
func (m *Model) paneFrame(p layout.Pane) string {
	w := p.W - 2
	button := m.unsplitDrawn(p.Tab, w)
	back := m.paneBack(p.Tab)
	if button == unsplitOn {
		back = "" // its words have that room
	}
	title, colour := m.paneTitle(p.Tab, w-2-ansi.StringWidth(back+button))
	edge := lipgloss.NewStyle().Foreground(m.theme.Border)
	text := " " + title + " "
	top := lipgloss.NewStyle().Foreground(colour).Render(text) +
		edge.Render(strings.Repeat(m.theme.Edge.Top, w-ansi.StringWidth(text+back+button))) +
		lipgloss.NewStyle().Foreground(m.theme.Muted).Render(back) + m.unsplitStyled(button)
	return m.frameRound(top, w, p.H-2, m.theme.Border)
}
