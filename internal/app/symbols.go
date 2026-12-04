package app

import (
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/emoji"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// symbolShapes are the 8 shapes a tab symbol can take; the colour comes from
// the theme's 8 symbol colours, so there are 64 symbols.
var symbolShapes = [8]string{"●", "■", "▲", "◆", "★", "♥", "♠", "♣"}

// symbolSlot is the slot an emoji prefers: an FNV-1a hash of it, mod 64.
func symbolSlot(e string) int {
	return emoji.Slot(e)
}

// symbolSlots gives each tab that has an emoji a slot of 0..63. Tabs are
// taken in bar order; one whose preferred slot is taken goes to the next free
// one, so up to 64 tabs never share a symbol. Past 64 they share.
func symbolSlots(tabs []protocol.TabInfo) map[string]int {
	out := map[string]int{}
	var taken [64]bool
	n := 0
	for _, t := range tabs {
		if t.Emoji == "" || n >= 64 {
			continue
		}
		slot := symbolSlot(t.Emoji)
		for taken[slot] {
			slot = (slot + 1) % 64
		}
		taken[slot] = true
		out[t.ID] = slot
		n++
	}
	return out
}

// tabSymbols is each tab's symbol by tab id, the shape in its colour.
func tabSymbols(tabs []protocol.TabInfo, th theme.Theme) map[string]string {
	out := map[string]string{}
	for id, slot := range symbolSlots(tabs) {
		out[id] = lipgloss.NewStyle().Foreground(th.Symbols[slot/8]).Render(symbolShapes[slot%8])
	}
	return out
}

// symbolFor is the shape of tab id's slot, and the slot; a tab that's gone
// (a notification about a closed tab) gets the slot its emoji prefers.
func symbolFor(slots map[string]int, id, emoji string) (string, int) {
	slot, ok := slots[id]
	if !ok {
		slot = symbolSlot(emoji)
	}
	return symbolShapes[slot%8], slot
}

func (m *Model) symbolSlots() map[string]int { return symbolSlots(m.tabs) }

// tabIcon is the plain text drawn for tab: its emoji, its symbol's shape
// under tabIcons "symbols", or "" when it has none or icons are off.
func (m *Model) tabIcon(tab protocol.TabInfo) string {
	if tab.Emoji == "" || m.set.TabIcons == "off" {
		return ""
	}
	if m.set.TabIcons == "symbols" {
		shape, _ := symbolFor(m.symbolSlots(), tab.ID, tab.Emoji)
		return shape
	}
	return tab.Emoji
}

// iconRender is tabIcon as drawn on the tab bar: a symbol in its colour on
// the row's background, an emoji as it is.
func (m *Model) iconRender(tab protocol.TabInfo, bg lipgloss.Style) string {
	shape, slot := symbolFor(m.symbolSlots(), tab.ID, tab.Emoji)
	if m.set.TabIcons != "symbols" {
		return bg.Render(tab.Emoji)
	}
	return bg.Foreground(m.theme.Symbols[slot/8]).Render(shape)
}

// symbolColoured is tab's symbol in its colour on bg, or "" when tab isn't
// drawn as a symbol. The caller restyles what follows it, since the colour's
// reset also ends the row's background.
func (m *Model) symbolColoured(id, emoji string, bg lipgloss.Style) (shape, styled string) {
	if emoji == "" || m.set.TabIcons != "symbols" {
		return "", ""
	}
	shape, slot := symbolFor(m.symbolSlots(), id, emoji)
	return shape, bg.Foreground(m.theme.Symbols[slot/8]).Render(shape)
}
