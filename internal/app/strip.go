package app

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
)

// strip is the bottom row: what the app is waiting for, or the short hint
// of the prefix and the direct keys.
func (m *Model) strip() string {
	if m.stripSpecial() {
		return m.specialStrip()
	}
	return m.usualStrip()
}

// stripSpecial reports whether the bottom bar is in a special state, with
// a text of its own in place of the hints: the server unreachable, copy
// mode, a rename, a pop-up or the tab scrolled back.
func (m *Model) stripSpecial() bool {
	switch {
	case m.link == linkReconnecting, m.link == linkUnreachable:
		return true
	}
	switch m.mode {
	case modeCopy, modeRename, modeHelp, modeHome, modePalette, modeOffer, modePluginPopup, modeFound, modeCommand, modeTabBar:
		return true
	}
	return m.mode == modeTab && m.scrolledBack()
}

// stripStyles are the styles the bottom bar draws with, and hints, which
// draws key and label pairs.
func (m *Model) stripStyles() (keyStyle, muted, text, mode lipgloss.Style, hints func([][2]string) string) {
	t := m.theme
	keyStyle = lipgloss.NewStyle().Foreground(t.Accent)
	muted = lipgloss.NewStyle().Foreground(t.Muted)
	text = lipgloss.NewStyle().Foreground(t.Text)
	mode = lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	hints = func(pairs [][2]string) string {
		var parts []string
		for _, p := range pairs {
			parts = append(parts, keyStyle.Render(p[0])+" "+muted.Render(p[1]))
		}
		return strings.Join(parts, "  ")
	}
	return
}

// specialStrip is the bottom bar in a special state (stripSpecial).
func (m *Model) specialStrip() string {
	_, muted, text, mode, hints := m.stripStyles()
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
	return text.Render(m.scrollHint())
}

// usualStrip is the bottom bar in its usual state.
func (m *Model) usualStrip() string {
	t := m.theme
	keyStyle, muted, text, _, hints := m.stripStyles()
	// The bar reads: a notice, then the hints (the prefix's line while the
	// prefix waits), and how many tabs are waiting while the columns are
	// hidden (Everything counts them while they show). The plugin badges
	// go at its right (stripRow). With keyHints off the focused block's
	// hints go; the prefix's line stays, as A has asked for it by pressing
	// the prefix.
	var parts []string
	if m.notice != "" {
		parts = append(parts, text.Render(m.notice))
	}
	if m.mode == modePrefix {
		// The prefix lit in the popup's border colour, so the popup above
		// reads as coming from it.
		line := lipgloss.NewStyle().Background(t.Accent).Foreground(t.Raised).Bold(true).Render(" "+m.keymap.Prefix()+" ") + " " + muted.Render("commands")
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
			line += sep
			if g.Title != "" {
				line += chip.Render(" "+g.Title+" ") + " "
			}
			line += hints(pairs)
		}
		parts = append(parts, line)
	} else if m.hintsShown() {
		parts = append(parts, m.hintsText())
	}
	if n := m.waiting(); n > 0 && m.shellLayout().Mode != layout.ShellFull {
		count := lipgloss.NewStyle().Foreground(t.NeedsYou).Render("● " + strconv.Itoa(n) + " waiting")
		if k := m.keymap.KeyFor(keys.GoToNeedsYou); k != "" && m.set.KeyHints {
			count += " " + keyStyle.Render(shortKey(k)) + " " + muted.Render("next")
		}
		parts = append(parts, count)
	}
	s := strings.Join(parts, "  ")
	return strings.TrimRight(s, " ")
}

// stripText is the focused tab's plugin strip text (stripBadges),
// joined with " · ".
func (m *Model) stripText() string {
	return strings.Join(m.stripBadges(), lipgloss.NewStyle().Foreground(m.theme.Muted).Render(" · "))
}

// stripBadges are the focused tab's plugin strip decorations, each cut to
// stripTextWidth columns with "…" and drawn in its plugin's colour.
func (m *Model) stripBadges() []string {
	tab, i := m.focusedTab()
	if i < 0 {
		return nil
	}
	var parts []string
	for _, d := range tab.Decorations {
		if d.Slot != "strip" {
			continue
		}
		text := ansi.Truncate(cleanLine(d.Text), stripTextWidth, "…")
		if text == "" {
			continue
		}
		parts = append(parts, lipgloss.NewStyle().Foreground(m.decorationColour(d.Style)).Render(text))
	}
	return parts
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

// appLabel is the app's name: at the right of column 1's foot, and at
// the right end of the bottom bar while the columns are hidden.
const appLabel = "InOut Term"

// stripRow is the bottom bar as drawn (barRow).
func (m *Model) stripRow() string {
	row, _ := m.barRow()
	return row
}

// barSpan is where a plugin badge is drawn in the bottom bar: from bar
// column x, w columns wide, and the command a click on it runs.
type barSpan struct {
	x, w int
	cmd  string
}

// barRow is the bottom bar as drawn, the shell's Bar wide, and where each
// plugin badge in it is, so a click finds the badge drawn there: strip's
// text at the left and, in the bar's usual state, the plugin badges at
// the right in whatever room the text leaves them, two spaces clear of it
// (badgesFitting cuts them from the left). While the columns are hidden
// (the bar spans the window) the app's name goes at the right end, after
// the badges, when there's room for it too; otherwise it's left out.
func (m *Model) barRow() (string, []barSpan) {
	sh := m.shellLayout()
	s := m.strip()
	w := sh.Bar.W
	used := ansi.StringWidth(s)
	if used+2 >= w {
		return fit(s, w), nil
	}
	right, badges := "", []barBadge(nil)
	if !m.stripSpecial() {
		right, badges = m.badgesFitting(w - used - 2)
	}
	if sh.Mode != layout.ShellFull {
		muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
		label := muted.Render(appLabel)
		if right != "" {
			label = "  " + label
		}
		if used+2+ansi.StringWidth(right+label) <= w {
			right += label
		}
	}
	if right == "" {
		return fit(s, w), nil
	}
	x := w - ansi.StringWidth(right)
	var spans []barSpan
	for _, b := range badges {
		bw := ansi.StringWidth(b.text)
		spans = append(spans, barSpan{x: x, w: bw, cmd: b.cmd})
		x += bw + ansi.StringWidth(hintSep)
	}
	return s + strings.Repeat(" ", w-used-ansi.StringWidth(right)) + right, spans
}

// terminalHints are the bottom bar's buttons while the terminal has focus:
// the prefix, the palette and help, each shown as its key is bound.
func (m *Model) terminalHints() []Hint {
	return []Hint{
		{Key: shortKey(m.keymap.Prefix()), Label: "prefix"},
		{Key: shortKey(m.keymap.KeyFor(keys.Palette)), Label: "palette", Action: keys.Palette},
		{Key: shortKey(m.keymap.KeyFor(keys.Help)), Label: "help", Action: keys.Help},
	}
}
