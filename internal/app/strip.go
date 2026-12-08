package app

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
)

// strip is the bottom row: what the app is waiting for, or the short hint
// of the prefix and the direct keys.
func (m *Model) strip() string {
	t := m.theme
	keyStyle := lipgloss.NewStyle().Foreground(t.Accent)
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	text := lipgloss.NewStyle().Foreground(t.Text)
	mode := lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	hints := func(pairs [][2]string) string {
		var parts []string
		for _, p := range pairs {
			parts = append(parts, keyStyle.Render(p[0])+" "+muted.Render(p[1]))
		}
		return strings.Join(parts, "  ")
	}
	switch {
	case m.link == linkReconnecting:
		return text.Render("Reconnecting…")
	case m.link == linkUnreachable:
		return text.Render("Couldn't reach the InOut server. q to quit.")
	}
	switch m.mode {
	case modeCopy:
		return m.copyStrip(text, muted, hints)
	case modeRename:
		s := mode.Render("Rename") + " " + text.Render(m.input.Value())
		if m.set.Vim && m.input.Normal() {
			s += "  " + muted.Render("normal")
		}
		return s
	case modeHelp:
		return m.helpStrip(mode, muted, text, hints)
	case modeHome:
		return m.homeStrip(mode, muted, text, hints)
	case modePalette:
		move := "ctrl+j/k"
		if m.set.Vim && m.palette.input.Normal() {
			move = "j/k"
		}
		return mode.Render("Palette") + "  " + hints([][2]string{
			{move, "move"}, {"tab", "section"}, {"enter", "go"}, {"esc", "close"},
		})
	case modeOffer:
		if m.offer.asked {
			return mode.Render("Found") + "  " + hints([][2]string{{"v", "view"}, {"e", "edit"}, {"y", "copy path"}, {"n", "don't open"}, {"esc", "back"}})
		}
		return mode.Render("Offer") + "  " + hints([][2]string{{"v", "view"}, {"e", "edit"}, {"y", "copy path"}, {"n/esc", "don't open"}})
	case modePluginPopup:
		return mode.Render("Popup") + "  " + hints([][2]string{{"enter", "pick"}, {"↑/↓", "move"}, {"esc", "close"}})
	case modeFound:
		numbers := "1-" + strconv.Itoa(min(len(m.found.items), 9))
		if len(m.found.items) == 10 {
			numbers += ", 0"
		}
		return mode.Render("Found") + "  " + hints([][2]string{{numbers, "pick"}, {"esc", "back"}})
	case modeCommand:
		return mode.Render("Command") + "  " + hints([][2]string{{"y", "copy"}, {"c/esc", "close"}})
	case modeTabBar:
		move, moveTab := "↑/↓", "K/J"
		if m.set.Vim {
			move, moveTab = "j/k/h/l", "K/J/H/L"
		}
		keys := [][2]string{
			{move, "move"}, {"enter", "open"}, {"x", "close"}, {"r", "rename"},
			{moveTab, "move tab"}, {"f", "found"}, {"c", "command"}, {"1-9", "open"}, {"q/esc", "back"},
		}
		if !m.barOnTab() {
			// The Back row or a project's row: only these act on it.
			return mode.Render("Tab bar") + "  " + hints([][2]string{{move, "move"}, {"enter", "show"}, {"1-9", "open"}, {"q/esc", "back"}})
		}
		if m.foldRoom() > 0 {
			fold := "-/+"
			if m.set.Vim {
				fold = "za -/+"
			}
			// In place of c, the whole command, which the popup's keys list
			// on a tab running one, so q/esc still fits at 120 columns.
			keys = slices.Insert(slices.Delete(keys, 6, 7), 5, [2]string{fold, "fold"})
		}
		return mode.Render("Tab bar") + "  " + hints(keys)
	}
	if m.mode == modeTab && m.scrolledBack() {
		return text.Render(m.scrollHint())
	}
	// With keyHints off the tab's own hints go; the prefix's line stays, as
	// A has asked for it by pressing the prefix.
	showHints := m.set.KeyHints || m.mode == modePrefix
	s := ""
	if showHints {
		prefix := keyStyle.Render(m.keymap.Prefix())
		if m.mode == modePrefix {
			// The prefix lit in the popup's border colour, so the popup above
			// reads as coming from it.
			prefix = lipgloss.NewStyle().Background(t.Accent).Foreground(t.Raised).Bold(true).Render(" " + m.keymap.Prefix() + " ")
		}
		s = prefix + " " + muted.Render("commands")
		chip := lipgloss.NewStyle().Background(t.Raised).Foreground(t.Accent).Bold(true)
		sep := muted.Render(" │ ")
		// The untitled group (help) goes first, next to the prefix, so a narrow
		// window cuts off a group's last key rather than how to get help.
		groups := m.keymap.HintGroups()
		if n := len(groups); n > 0 && groups[n-1].Title == "" {
			groups = append(groups[n-1:], groups[:n-1]...)
		}
		for _, g := range groups {
			var pairs [][2]string
			for _, h := range g.Hints {
				pairs = append(pairs, [2]string{shortKey(h.Key), h.Label})
			}
			s += sep
			if g.Title != "" {
				s += chip.Render(" "+g.Title+" ") + " "
			}
			s += hints(pairs)
		}
	}
	if extra := m.stripText(); extra != "" {
		s = extra + "  " + s
	}
	if m.notice != "" {
		s = text.Render(m.notice) + "  " + s
	}
	if n := m.waiting(); n > 0 {
		count := lipgloss.NewStyle().Foreground(t.NeedsYou).Render("● " + strconv.Itoa(n) + " waiting")
		if k := m.keymap.KeyFor(keys.GoToNeedsYou); k != "" && showHints {
			count += " " + keyStyle.Render(shortKey(k)) + " " + muted.Render("next")
		}
		s = count + "  " + s
	}
	// With no top bar, where A is goes at the strip's left end.
	if m.topRows() == 0 {
		if crumb := m.crumb(lipgloss.NewStyle()); crumb != "" {
			s = crumb + "  " + s
		}
	}
	return strings.TrimRight(s, " ")
}

// stripText is the focused tab's plugin strip text, each cut to
// stripTextWidth columns with "…", joined with " · ".
func (m *Model) stripText() string {
	i := m.focusedIndex()
	if i < 0 {
		return ""
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	var parts []string
	for _, d := range m.tabs[i].Decorations {
		if d.Slot != "strip" {
			continue
		}
		text := ansi.Truncate(cleanLine(d.Text), stripTextWidth, "…")
		if text == "" {
			continue
		}
		parts = append(parts, lipgloss.NewStyle().Foreground(m.decorationColour(d.Style)).Render(text))
	}
	return strings.Join(parts, muted.Render(" · "))
}

// waiting is how many tabs are waiting on A: their Claude needs them, or
// lit the tab up.
func (m *Model) waiting() int {
	n := 0
	for _, tab := range m.allTabs {
		if tab.State == "needs_you" || tab.Look != "" {
			n++
		}
	}
	return n
}

// renamePrefixWidth is where the rename text starts in the strip, for the cursor.
const renamePrefixWidth = len("Rename ")

// copyStrip is the strip in copy mode: the search being typed, or a COPY
// badge and the keys.
func (m *Model) copyStrip(text, muted lipgloss.Style, hints func([][2]string) string) string {
	c := m.copy
	if c.search != nil {
		return text.Render("/" + c.search.Value())
	}
	pairs := [][2]string{
		{"hjkl w b e f {}", "move"}, {"v V ctrl+v", "select"}, {"y", "copy"}, {"p", "pin"},
		{"/ n N", "search"}, {"q", "leave"},
	}
	if !m.set.Vim {
		pairs = [][2]string{
			{"arrows", "move"}, {"shift+arrows", "select"}, {"enter", "copy"}, {"p", "pin"},
			{"/", "search"}, {"esc", "leave"},
		}
	}
	// The plugins' selection keys, after pin, as copy mode's own.
	pairs = slices.Insert(pairs, 4, m.selectionHints()...)
	s := lipgloss.NewStyle().Foreground(m.theme.Background).Background(m.theme.CopyBadge).Bold(true).Render(" COPY ")
	if back := m.copy.base - m.viewTop(); back > 0 {
		s += " " + muted.Render("↑ "+strconv.Itoa(back))
	}
	s += "  " + hints(pairs)
	if m.notice != "" {
		s = text.Render(m.notice) + "  " + s
	}
	return s
}

// shortKey writes a key the short way the strip uses: ^ for ctrl, ⌥ for
// alt and ⇧ for shift, in the Mac's order, so ctrl+shift+n/p is ^⇧n/p.
func shortKey(k string) string {
	parts := strings.Split(k, "+")
	if len(parts) < 2 || parts[len(parts)-1] == "" {
		return k
	}
	has := map[string]bool{}
	for _, p := range parts[:len(parts)-1] {
		has[p] = true
	}
	out := ""
	for _, mod := range []struct{ name, sign string }{{"ctrl", "^"}, {"alt", "⌥"}, {"shift", "⇧"}} {
		if has[mod.name] {
			out += mod.sign
			delete(has, mod.name)
		}
	}
	if len(has) > 0 {
		return k // a modifier with no sign: leave it whole
	}
	return out + parts[len(parts)-1]
}

// appLabel is the app's name, muted at the right end of the strip.
const appLabel = "InOut Term"

// stripRow is the strip as drawn, m.w wide, with the app's name at the
// right end when there's room for it after the strip's own text and two
// spaces; otherwise it's left out.
func (m *Model) stripRow() string {
	s := m.strip()
	used := ansi.StringWidth(s)
	label := ansi.StringWidth(appLabel)
	if used+2+label > m.w {
		return fit(s, m.w)
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	return s + strings.Repeat(" ", m.w-used-label) + muted.Render(appLabel)
}
