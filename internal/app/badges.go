package app

// This file is the plugins' badges: the accessors phase 1's blocks read
// them through (1C draws the decisions plugin's topbar text on its ◆ row,
// 1D draws each session's tab badges), and the badges the bottom bar draws
// at its right.

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// decisionsPlugin is the decisions plugin's name. Its topbar text is
// column 1's to draw (1C's ◆ row), so the bottom bar leaves it out.
const decisionsPlugin = "decisions"

// PluginTopbar is plugin's topbar decoration text, "" when it has none.
// 1C reads the decisions plugin's ("◆3 ◇2") for the ◆ row.
func (m *Model) PluginTopbar(plugin string) string {
	for _, d := range m.topbar {
		if d.Slot == "topbar" && d.Plugin == plugin {
			return d.Text
		}
	}
	return ""
}

// TabBadges is tab id's tab.badge decorations, in the order the plugins
// sent them; nil for a tab the window doesn't know. 1D draws them on rows.
func (m *Model) TabBadges(id string) []protocol.Decoration {
	for _, t := range m.allTabs {
		if t.ID != id {
			continue
		}
		out := []protocol.Decoration{}
		for _, d := range t.Decorations {
			if d.Slot == "tab.badge" {
				out = append(out, d)
			}
		}
		return out
	}
	return nil
}

// barBadges are the plugin badges the bottom bar draws at its right, left
// to right, each in its plugin's colour: the open tab's strip decorations
// (stripBadges), then every plugin's topbar decoration but the decisions
// plugin's.
func (m *Model) barBadges() []string {
	out := m.stripBadges()
	for _, d := range m.topbar {
		if d.Slot != "topbar" || d.Plugin == decisionsPlugin {
			continue
		}
		if text := ansi.Truncate(cleanLine(d.Text), topBarItemWidth, ""); text != "" {
			out = append(out, lipgloss.NewStyle().Foreground(m.decorationColour(d.Style)).Render(text))
		}
	}
	return out
}

// badgesFitting is the bar's badges joined with " · " in at most w
// columns: when they don't all fit, badges go from the left, so the
// rightmost stay, and a last badge too wide on its own loses its left end
// to "…".
func (m *Model) badgesFitting(w int) string {
	if w <= 0 {
		return ""
	}
	sep := lipgloss.NewStyle().Foreground(m.theme.Muted).Render(hintSep)
	badges := m.barBadges()
	for len(badges) > 0 {
		s := strings.Join(badges, sep)
		if sw := ansi.StringWidth(s); sw <= w {
			return s
		} else if len(badges) == 1 {
			if w < 2 {
				return ""
			}
			return ansi.TruncateLeft(s, sw-w+1, "…")
		}
		badges = badges[1:]
	}
	return ""
}
