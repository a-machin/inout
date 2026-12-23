package app

// This file is arranging a split: prefix Z, then keys that resize the pane Ash
// is in, swap it with another, fill the session panel with it or take it out.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/layout"
)

// How far one press moves an edge. A cell is about twice as tall as it's wide,
// so both look the same distance.
const (
	edgeCols = 4
	edgeRows = 2
)

// What the bottom bar says when prefix Z, or a key after it, does nothing.
const (
	notSplit     = "This session isn't in a split"
	noSplitRoom  = "No room to show this split"
	noFurther    = "That's as far as it goes"
	noPaneBeside = "No pane to the left or right"
	noPaneAbove  = "No pane above or below"
	noPaneThere  = "No pane that way"
)

// arrangeKeys are the keys that resize, and those that swap, by their side.
var arrangeKeys = map[string]struct {
	side layout.Side
	swap bool
}{
	"h": {side: layout.SideLeft}, "j": {side: layout.SideDown}, "k": {side: layout.SideUp}, "l": {side: layout.SideRight},
	"H": {layout.SideLeft, true}, "J": {layout.SideDown, true}, "K": {layout.SideUp, true}, "L": {layout.SideRight, true},
}

// startArranging starts it for the open session's split. The keys go to that
// session, as its lit border says which pane they're about.
func (m *Model) startArranging() {
	_, shown := m.shownSplit()
	switch {
	case !m.isTab(m.focused) || m.nothingOpen():
		m.notice = noSplitSession
	case m.splitWith(m.focused) < 0:
		m.notice = notSplit
	case !shown && !m.filled[m.focused]:
		m.notice = noSplitRoom
	default:
		m.dockLeave()
		m.Focus(BlockTerminal)
		m.mode = modeArrange
	}
}

// arrangeKey is a key while Ash arranges a split. They all stop here, and only
// esc and enter end it, even once there's no split: an esc or a held key meant
// for this would otherwise go to the Claude that's left.
func (m *Model) arrangeKey(k string) {
	if k == "esc" || k == "enter" {
		m.mode = modeTab
		m.nowTyping("") // what waited for this doesn't open under what's typed next
		return
	}
	if a, ok := m.keymap.Direct(k); ok {
		if d, moves := focusDir(a); moves {
			if tab := m.paneTowards(d); tab != "" {
				m.focusAsInput(tab)
			}
			return
		}
	}
	if m.nothingOpen() || m.splitWith(m.focused) < 0 {
		return
	}
	split, shown := m.shownSplit()
	does, arranges := arrangeKeys[k]
	switch {
	case k == "x":
		m.TakeOutPane(m.focused)
	case k == "z" && m.filled[m.focused]:
		delete(m.filled, m.focused)
		m.syncShow()
	case !shown:
		// Ash couldn't see what the rest did.
	case k == "z":
		if m.filled == nil {
			m.filled = map[string]bool{}
		}
		m.filled[m.focused] = true
		m.syncShow()
	case arranges && does.swap:
		to := m.paneTowards(dir(does.side))
		if to == "" {
			m.notice = noPaneThere
			return
		}
		m.rearrange(split.Swapped(m.focused, to))
	case arranges:
		m.resizePane(split, does.side)
	}
}

// resizePane moves an edge of the pane with the keys one press towards side.
func (m *Model) resizePane(split layout.Panes, side layout.Side) {
	cells, none := edgeCols, noPaneBeside
	if side == layout.SideDown || side == layout.SideUp {
		cells, none = edgeRows, noPaneAbove
	}
	area := m.splitArea()
	to, found := split.Resized(area, m.focused, side, cells)
	was, _ := split.Rects(area)
	is, _ := to.Rects(area)
	switch {
	case !found:
		m.notice = none
	case slices.Equal(was, is):
		m.notice = noFurther
	default:
		m.rearrange(to)
	}
}

// rearrange puts split in the place of the one on screen.
func (m *Model) rearrange(split layout.Panes) {
	splits := slices.Clone(m.splits)
	splits[m.splitWith(m.focused)] = split
	m.changeSplits(splits)
}

// fills is whether tab, a pane, has the session panel to itself when it's the
// one with the keys: Ash filled it, and hasn't gone to another of its split.
func (m *Model) fills(tab string) bool {
	return m.filled[tab] && (tab == m.focused || !m.splits[m.splitWith(tab)].Has(m.focused))
}

// followFilled forgets a pane that filled the panel once Ash has gone to
// another of its split, so that coming back to it shows them all, or once it's
// in none.
func (m *Model) followFilled() {
	for tab := range m.filled {
		if m.splitWith(tab) < 0 || !m.fills(tab) {
			delete(m.filled, tab)
		}
	}
}

// hiddenPanes says how many panes of the open tab's split aren't on screen,
// as it fills the session panel or there's no room for them, "" for none.
func (m *Model) hiddenPanes() string {
	i := m.splitWith(m.focused)
	if _, shown := m.shownSplit(); i < 0 || shown || m.nothingOpen() {
		return ""
	}
	return plural(len(m.splits[i].Tabs())-1, "pane") + " hidden"
}

// arrangeHints are the keys that do something now.
func (m *Model) arrangeHints() []Hint {
	var out []Hint
	_, shown := m.shownSplit()
	filled := m.filled[m.focused]
	switch {
	case filled:
		out = append(out, Hint{Key: "z", Label: "show all", Press: "z"})
	case shown:
		out = append(out, Hint{Key: "h j k l", Label: "resize"}, Hint{Key: "H J K L", Label: "swap"}, Hint{Key: "z", Label: "fill", Press: "z"})
	}
	if !m.nothingOpen() && m.splitWith(m.focused) >= 0 {
		out = append(out, Hint{Key: "x", Label: "take out", Press: "x"})
	}
	return append(out, Hint{Key: "esc", Label: "done", Press: "esc"})
}

// arrangeSays is the bottom bar's text while Ash arranges.
func (m *Model) arrangeSays() string {
	_, shown := m.shownSplit()
	switch {
	case shown || m.filled[m.focused]:
		return "Arrange"
	case m.nothingOpen() || m.splitWith(m.focused) < 0:
		return "Nothing to arrange"
	}
	return noSplitRoom
}
