package app

// This file is the popup beside the highlighted tab in tab bar mode: a box
// to the right of the bar, level with the tab, spelling out in sentences
// what the bar's symbols for it mean. Nothing is dimmed and it takes no keys;
// it follows the highlight and goes when tab bar mode ends.

import (
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// tabPopupWidth is the widest the popup gets, and tabPopupRoom the least
// room beside the bar it needs to show at all.
const (
	tabPopupWidth = 60
	tabPopupRoom  = 24
)

// popupLineKind says how a line of the popup is drawn.
type popupLineKind int

const (
	popupText  popupLineKind = iota // an ordinary sentence
	popupTitle                      // the tab's number, emoji and name
	popupRepo                       // the repo, with a swatch of its colour
	popupKeys                       // the keys that apply
)

// popupLine is one sentence of the popup and how it is drawn.
type popupLine struct {
	text string
	kind popupLineKind
}

// cleanWhole is text from a plugin, Claude or a program's command line as
// one line with no escape codes or control characters, never cut.
func cleanWhole(s string) string { return claude.OneLineWhole(ansi.Strip(s)) }

// runningCommand is the whole command a tab runs, or "" when nothing runs
// in it (an idle shell) or the server hasn't said.
func runningCommand(tab protocol.TabInfo) string {
	if !tab.Running {
		return ""
	}
	return cleanWhole(tab.Command)
}

// tabPopupLines is what the popup says about tab i, one plain sentence per
// line before wrapping or styling, with only the lines that apply.
func (m *Model) tabPopupLines(tab protocol.TabInfo, i int) []string {
	var out []string
	for _, l := range m.popupLines(tab, i) {
		out = append(out, l.text)
	}
	return out
}

// popupLines is tabPopupLines with how each line is drawn.
func (m *Model) popupLines(tab protocol.TabInfo, i int) []popupLine {
	var out []popupLine
	add := func(kind popupLineKind, text string) { out = append(out, popupLine{text, kind}) }
	say := func(text string) { add(popupText, text) }

	title := strconv.Itoa(i+1) + " "
	if icon := m.tabIcon(tab); icon != "" {
		title += icon + " "
	}
	add(popupTitle, title+cleanWhole(tab.Name))
	if line := cleanWhole(tab.RoleLine); line != "" {
		say(line)
	} else if label := roleLabel(tab); label != "" {
		say("Started as " + label)
	}
	if tab.Stale {
		say("Running on an older InOut build. Prefix then L to reload it.")
	}
	if look := cleanWhole(tab.Look); look != "" {
		say("Claude flagged this tab: " + look)
	}
	switch tab.State {
	case "needs_you":
		if q := cleanWhole(tab.NeedsYou); q != "" {
			say("Claude is waiting for you: " + q)
		} else {
			say("Claude is waiting for you")
		}
	case "working":
		if tab.Since != 0 {
			say("Claude has been working on this turn for " + spelledOut(m.now().Sub(time.Unix(tab.Since, 0))))
		} else {
			say("Claude is working on this turn")
		}
	}
	if action := cleanWhole(tab.LastAction); action != "" && tab.State == "working" {
		say("Last thing it did: " + action)
	}
	if tab.ContextWindow > 0 && tab.ContextUsed > 0 {
		n := tab.ContextUsed * 100 / tab.ContextWindow
		s := strconv.Itoa(n) + "% of Claude's context used"
		if n >= 80 {
			s += "; it will compact soon"
		}
		say(s)
	}
	if tab.State == "done" {
		say("Claude finished its turn and is waiting for you")
	}
	command := runningCommand(tab)
	switch {
	case tab.Kind == "shell" && command != "":
		say("Running: " + command)
	case tab.Kind == "shell" && tab.Running:
		say(unreadableCommand)
	case tab.Kind == "shell":
		say("Idle at a prompt")
	case tab.Kind != "claude" && command != "":
		// A command tab's own program, which its name only half says.
		say("Running: " + command)
	}
	if g := cleanWhole(tab.Group); g != "" {
		say("In the group " + g)
	}
	if tab.Repo != "" && tab.Colour != "" {
		add(popupRepo, "Repo "+folder(tab.Repo, m.home, 1<<16)+", shown in this colour")
	}
	for _, d := range tab.Decorations {
		if text := cleanWhole(d.Text); d.Slot == "tab.badge" && text != "" {
			say(cleanWhole(d.Plugin) + ": " + text)
		}
	}
	switch {
	case tab.Offering:
		say("Offering a file to open")
	case tab.Found == 1:
		say("1 found file you haven't opened (f)")
	case tab.Found > 1:
		say(strconv.Itoa(tab.Found) + " found files you haven't opened (f)")
	}
	if n := m.floatCount(tab.ID); n > 0 {
		say("Has a floating space with " + plural(n, "tab"))
	}
	if tab.Cwd != "" {
		say("In " + folder(tab.Cwd, m.home, 1<<16))
	}
	add(popupKeys, m.popupKeys(tab, i))
	return out
}

// popupKeys is the keys that apply to tab i in the bar, as the popup's
// last line lists them.
func (m *Model) popupKeys(tab protocol.TabInfo, i int) string {
	keys := []string{"enter open", "r rename", "x close", "K/J move"}
	if m.hasChildren(i) {
		keys = append(keys, "-/+ fold")
	}
	if tab.Found > 0 {
		keys = append(keys, "f found")
	}
	if runningCommand(tab) != "" {
		keys = append(keys, "c whole command")
	}
	if tab.Stale {
		keys = append(keys, m.keymap.Prefix()+" L reload")
	}
	keys = append(keys, m.barPluginKeys(tab)...)
	return strings.Join(keys, "  ")
}

// floatCount is how many floating terminals the tab with id has.
func (m *Model) floatCount(id string) int {
	n := 0
	for _, f := range m.floats {
		if f.FloatOf == id {
			n++
		}
	}
	return n
}

// spelledOut is a duration as the popup says it: "1 hour 7 minutes",
// "4 minutes", "under a minute".
func spelledOut(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	h, mins := int(d/time.Hour), int(d%time.Hour/time.Minute)
	var parts []string
	if h > 0 {
		parts = append(parts, plural(h, "hour"))
	}
	if mins > 0 {
		parts = append(parts, plural(mins, "minute"))
	}
	return strings.Join(parts, " ")
}

// tabPopup draws the popup for the highlighted tab, and where its top left
// goes: right of the bar, its first line level with the tab's first row, pushed up so it
// never reaches the strip. It is "" outside tab bar mode, while the
// highlight is a row that isn't a tab, while the bar slides, and when
// there are fewer than tabPopupRoom columns beside the bar.
func (m *Model) tabPopup() (box string, x, y int) {
	barW := m.barWidth()
	if m.mode != modeTabBar || !m.barOnTab() || m.slide != nil || barW == 0 || m.barSel < 0 || m.barSel >= len(m.tabs) {
		return "", 0, 0
	}
	room := m.w - barW - m.panelWidth()
	if room < tabPopupRoom {
		return "", 0, 0
	}
	inner := min(tabPopupWidth, room) - 4 // the edges, and a space inside each
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	tab := m.tabs[m.barSel]
	var rows []string
	for _, l := range m.popupLines(tab, m.barSel) {
		style := base.Foreground(t.Text)
		switch l.kind {
		case popupTitle:
			style = style.Bold(true)
		case popupKeys:
			style = base.Foreground(t.Muted)
		}
		wrapped := strings.Split(ansi.Wrap(l.text, inner, ""), "\n")
		for j, w := range wrapped {
			row := style.Render(w)
			if l.kind == popupTitle && j == 0 {
				if shape, coloured := m.symbolColoured(tab.ID, tab.Emoji, base.Bold(true)); shape != "" {
					if at := strings.Index(w, shape); at >= 0 {
						row = style.Render(w[:at]) + coloured + style.Render(w[at+len(shape):])
					}
				}
			}
			if l.kind == popupRepo && j == len(wrapped)-1 {
				// The swatch goes on the line's last row, or its own when full.
				swatch := base.Foreground(m.repoColour(tab)).Render("██")
				if ansi.StringWidth(w)+3 <= inner {
					row += base.Render(" ") + swatch
				} else {
					rows = append(rows, row)
					row = swatch
				}
			}
			rows = append(rows, row)
		}
	}
	box = m.popupBox(rows, inner)
	// The box's first row of text is level with the tab's first row (the
	// bar's border is row 0, so the tab on layout row j is on window row
	// j+1), its top edge one above.
	y = 0
	for j, r := range m.barLayout(m.barRows(), m.railShown()) {
		if r.tab == m.barSel && r.kind == rowName {
			y = j
			break
		}
	}
	h := lipgloss.Height(box)
	y = max(min(y, m.bodyRows()-h), 0)
	return box, barW, y
}

// popupBox puts rows in a box on the raised background, as wide as its
// widest row up to inner columns inside the edges.
func (m *Model) popupBox(rows []string, inner int) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	edge := base.Foreground(t.Accent)
	w := 0
	for _, r := range rows {
		w = max(w, ansi.StringWidth(r))
	}
	w = min(w, inner)
	e := t.Edge
	out := []string{edge.Render(e.TopLeft + strings.Repeat(e.Top, w+2) + e.TopRight)}
	for _, r := range rows {
		out = append(out, edge.Render(e.Left)+base.Render(" ")+fitStyled(r, w, base)+base.Render(" ")+edge.Render(e.Right))
	}
	out = append(out, edge.Render(e.BottomLeft+strings.Repeat(e.Bottom, w+2)+e.BottomRight))
	return strings.Join(out, "\n")
}
