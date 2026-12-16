package app

// This file is the plugins' badges: the accessors phase 1's blocks read
// them through (1C draws the decisions plugin's topbar text on its ◆ row,
// 1D draws each session's tab badges), and the badges the bottom bar draws
// at its right.

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// decisionsPlugin is the decisions plugin's name. Its topbar text is
// column 1's to draw (1C's ◆ row), so the bottom bar leaves it out.
const decisionsPlugin = "decisions"

// barBadgeWidth is the most columns a plugin's badge takes in the bottom
// bar.
const barBadgeWidth = 8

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

// barBadge is one plugin badge in the bottom bar: its text as drawn, in
// its plugin's colour, and the plugin command a click on it runs ("" for
// none: strip decorations have none).
type barBadge struct {
	text, cmd string
}

// barBadges are the plugin badges the bottom bar draws at its right, left
// to right, each in its plugin's colour: the open tab's strip decorations
// (stripBadges), then every plugin's topbar decoration but the decisions
// plugin's.
func (m *Model) barBadges() []barBadge {
	var out []barBadge
	for _, text := range m.stripBadges() {
		out = append(out, barBadge{text: text})
	}
	for _, d := range m.topbar {
		if d.Slot != "topbar" || d.Plugin == decisionsPlugin {
			continue
		}
		if text := ansi.Truncate(cleanLine(d.Text), barBadgeWidth, ""); text != "" {
			out = append(out, barBadge{text: lipgloss.NewStyle().Foreground(m.decorationColour(d.Style)).Render(text), cmd: d.Command})
		}
	}
	return out
}

// badgesFitting is the bar's badges that fit in w columns joined with
// " · ", and those badges as drawn: when they don't all fit, badges go
// from the left, so the rightmost stay, and a last badge too wide on its
// own loses its left end to "…".
func (m *Model) badgesFitting(w int) (string, []barBadge) {
	if w <= 0 {
		return "", nil
	}
	sep := lipgloss.NewStyle().Foreground(m.theme.Muted).Render(hintSep)
	badges := m.barBadges()
	for len(badges) > 0 {
		texts := make([]string, len(badges))
		for i, b := range badges {
			texts[i] = b.text
		}
		s := strings.Join(texts, sep)
		if sw := ansi.StringWidth(s); sw <= w {
			return s, badges
		} else if len(badges) == 1 {
			if w < 2 {
				return "", nil
			}
			b := badges[0]
			b.text = ansi.TruncateLeft(s, sw-w+1, "…")
			return b.text, []barBadge{b}
		}
		badges = badges[1:]
	}
	return "", nil
}

// decorationColour is the theme colour a decoration's style names; muted
// for any other.
func (m *Model) decorationColour(style string) color.Color {
	t := m.theme
	switch style {
	case "accent":
		return t.Accent
	case "needs-you":
		return t.NeedsYou
	case "working":
		return t.Working
	case "done":
		return t.Done
	case "running":
		return t.Running
	}
	return t.Muted
}
