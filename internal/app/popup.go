package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// popupCell is one key and what it does in the prefix popup.
type popupCell struct{ Key, Label string }

// popupRow is one line of the prefix popup: two cells side by side, or the
// one dim line of keys under them (Dim).
type popupRow struct {
	Left, Right popupCell
	Dim         string
}

// popupDecisionsPlugin is the id of the plugin whose manifest prefix key the
// popup shows as "decisions float".
const popupDecisionsPlugin = "decisions"

// popupLinksPlugin is the id of the built-in whose prefix key the popup shows
// as "links".
const popupLinksPlugin = "links"

// prefixPopupRows are S14's rows, five lines of two cells, then one for
// the links list, which is newer than S14, then the dim line. Each key is read from km, so a key that isn't bound drops its cell
// (and a line with no cell left drops too). The decisions and links cells take
// the prefix key of their plugin's command, whatever the command is called,
// and are dropped when the plugin has none.
func prefixPopupRows(km keys.Keymap, plugins []protocol.PluginCommand) []popupRow {
	return prefixPopupRowsFrom(km.Prefix(), km.PrefixKeyFor, pluginPrefixKey(km, plugins, popupDecisionsPlugin), pluginPrefixKey(km, plugins, popupLinksPlugin))
}

// pluginPrefixKey is the key after the prefix of plugin id's first command
// that has one, "" when there is none.
func pluginPrefixKey(km keys.Keymap, plugins []protocol.PluginCommand, id string) string {
	for _, c := range plugins {
		if c.Plugin != id {
			continue
		}
		for _, k := range km.PluginKeys(keys.Action(c.ID)) {
			if after, ok := strings.CutPrefix(k, km.Prefix()+" "); ok {
				return after
			}
		}
	}
	return ""
}

// prefixPopupRowsFrom builds the rows from prefixKey, which gives an
// action's key as "<prefix> <key>" or "" when it has none after the prefix.
func prefixPopupRowsFrom(prefix string, prefixKey func(keys.Action) string, decisions, links string) []popupRow {
	cell := func(a keys.Action, label string) popupCell {
		k, ok := strings.CutPrefix(prefixKey(a), prefix+" ")
		if !ok || k == "" {
			return popupCell{}
		}
		return popupCell{k, label}
	}
	pairs := [][2]popupCell{
		{cell(keys.NewClaudeTab, "new Claude"), cell(keys.Forum, "forum")},
		{cell(keys.Harness, "harness float"), cell(keys.TopHarness, "main harness")},
		{{}, cell(keys.GoToNeedsYou, "what needs me")},
		{{"1–9", "session"}, cell(keys.ProjectPicker, "switch project")},
		{cell(keys.Float, "floating space"), cell(keys.Notifications, "notifications")},
	}
	if decisions != "" {
		pairs[2][0] = popupCell{decisions, "decisions float"}
	}
	if links != "" {
		pairs = append(pairs, [2]popupCell{{links, "links"}})
	}
	var rows []popupRow
	for _, p := range pairs {
		if p[0] != (popupCell{}) || p[1] != (popupCell{}) {
			rows = append(rows, popupRow{Left: p[0], Right: p[1]})
		}
	}
	var dim []string
	for _, d := range []struct {
		a     keys.Action
		label string
	}{{keys.CloseTab, "close"}, {keys.RenameTab, "rename"}, {keys.ReloadTab, "reload"}, {keys.Help, "help"}} {
		if c := cell(d.a, d.label); c.Key != "" {
			dim = append(dim, c.Key+" "+c.Label)
		}
	}
	if len(dim) > 0 {
		rows = append(rows, popupRow{Dim: strings.Join(dim, " · ")})
	}
	return rows
}

// popup draws the prefix popup on the raised background (S14): PREFIX and
// esc cancel, the keys after the prefix in two columns, then one dim line.
// A window too narrow for two columns gets one, the second column's cells
// under the first's, and the dim line goes on to another when it doesn't fit.
func (m *Model) popup() string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	title, keyStyle, label := base.Foreground(t.Muted), base.Foreground(t.Accent).Bold(true), base.Foreground(t.Text)
	rows := prefixPopupRows(m.keymap, m.plugins.Commands)
	var cells [2][]popupCell
	var dim string
	for _, r := range rows {
		if r.Dim != "" {
			dim = r.Dim
			continue
		}
		cells[0] = append(cells[0], r.Left)
		cells[1] = append(cells[1], r.Right)
	}
	// width of each column's keys and of the cells in full
	var keyW, cellW [2]int
	for c := range cells {
		for _, x := range cells[c] {
			keyW[c] = max(keyW[c], lipgloss.Width(x.Key))
		}
		for _, x := range cells[c] {
			if x.Key != "" {
				cellW[c] = max(cellW[c], keyW[c]+2+lipgloss.Width(x.Label))
			}
		}
	}
	draw := func(x popupCell, kw int) string {
		if x.Key == "" {
			return ""
		}
		pad := strings.Repeat(" ", kw-lipgloss.Width(x.Key)+2)
		return keyStyle.Render(x.Key) + base.Render(pad) + label.Render(x.Label)
	}
	const gap = 3
	room := m.w // bottom-left sits over the tab bar too
	if m.set.KeyPopup.Corner != "bottom-left" {
		room, _ = m.tabArea()
		room -= 2
	}
	var body []string
	if cellW[0]+gap+cellW[1]+2 <= room {
		for i := range cells[0] {
			body = append(body, fitStyled(draw(cells[0][i], keyW[0]), cellW[0], base)+base.Render(strings.Repeat(" ", gap))+draw(cells[1][i], keyW[1]))
		}
	} else {
		for c := range cells {
			for _, x := range cells[c] {
				if x.Key != "" {
					body = append(body, draw(x, keyW[c]))
				}
			}
		}
	}
	most := max(room-4, 1) // the widest a line can be
	if dim != "" {
		for _, l := range wrapKeys(dim, most) {
			body = append(body, title.Render(l))
		}
	}
	inner := lipgloss.Width("PREFIX  esc cancel")
	for _, l := range body {
		inner = max(inner, ansi.StringWidth(l))
	}
	inner = min(inner, most)
	closes := title.Render("esc cancel")
	head := fitStyled(label.Bold(true).Render("PREFIX"), inner-ansi.StringWidth(closes), base) + closes
	out := make([]string, 0, len(body)+2)
	for _, l := range append([]string{head, ""}, body...) {
		out = append(out, base.Render(" ")+fitStyled(l, inner, base)+base.Render(" "))
	}
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(focusBorder).BorderBackground(t.Raised).Render(strings.Join(out, "\n"))
}

// wrapKeys breaks s, keys joined with " · ", into lines at most w wide,
// each broken between two keys. A key wider than w has a line to itself.
func wrapKeys(s string, w int) []string {
	const sep = " · "
	var out []string
	for _, k := range strings.Split(s, sep) {
		if n := len(out); n > 0 && ansi.StringWidth(out[n-1]+sep+k) <= w {
			out[n-1] += sep + k
			continue
		}
		out = append(out, k)
	}
	return out
}

// popupRect is where the popup goes. Bottom-left (the default) puts it at
// the screen's left edge, its bottom border on the row above the bottom
// bar, so it rises out of the bar that says the prefix is waiting. The other corners are one cell in from the
// edges of the tab area.
func (m *Model) popupRect() (x, y, w, h int) {
	p := m.popup()
	w, h = lipgloss.Width(p), lipgloss.Height(p)
	if m.set.KeyPopup.Corner == "bottom-left" {
		return 0, max(m.shellLayout().Bar.Y-h, 0), w, h
	}
	tabX, tabY := m.tabOrigin()
	tabW, tabH := m.tabArea()
	x, y = tabX+1, tabY+1
	corner := m.set.KeyPopup.Corner
	if strings.HasSuffix(corner, "right") {
		x = tabX + tabW - 1 - w
	}
	if strings.HasPrefix(corner, "bottom") {
		y = tabY + tabH - 1 - h
	}
	return max(x, tabX), max(y, tabY), w, h
}
