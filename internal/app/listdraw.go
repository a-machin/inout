package app

// This file draws column 2's rows (listrows.go) and scrolls them: each row
// in its colours, and the bar at the right when they don't all fit.

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/textbox"
)

// listRightMin is how much of a row its left text keeps when what's at the
// right is too long for both.
const listRightMin = 12

// View draws the rows that fit in w×h cells, scrolled to keep the cursor
// in sight unless the wheel has scrolled them. When they don't all fit, the last
// column is the scroll bar.
func (b *listBlock) View(m *Model, w, h int, focused bool) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	if !focused {
		b.stopRename() // focus went elsewhere: the row goes back to what it was
	}
	renaming := b.renaming(m)
	rows := b.rows(m)
	b.sync(m, rows)
	b.scroll(rows, h)
	open := m.Selection().Tab
	numbered := slices.ContainsFunc(rows, func(r listRow) bool { return r.Num > 0 })
	rowW := w
	var bar []string
	if len(rows) > h {
		rowW--
		bar = m.listBar(len(rows), h, b.top)
	}
	var out []string
	for i := b.top; i < len(rows) && i < b.top+h; i++ {
		r := rows[i]
		isOpen := open != "" && r.Tab == open
		line := ""
		if renaming && r.Kind == lrSession && r.Tab == b.editing {
			line = m.drawRenameRow(r, b.edit, rowW, numbered, isOpen)
		} else if r.button() {
			line = " " + fitStyled(m.buttonLine(r).render(), rowW-1, lipgloss.NewStyle())
		} else {
			line = m.drawListRow(r, rowW, numbered, isOpen, (focused && i == b.cursor || b.holds(r)) && r.Selectable)
		}
		if bar != nil {
			line += bar[i-b.top]
		}
		out = append(out, line)
	}
	return m.spin(strings.Join(out, "\n"))
}

// holds reports whether the mouse is down on r, which shows as chosen from the
// press on, as it opens only once the button is up.
func (b *listBlock) holds(r listRow) bool {
	return b.held != nil && b.held.row != "" && b.held.row == r.pressKey()
}

// scroll moves the first row drawn so the cursor is among the h drawn,
// unless the wheel scrolled the list since the cursor last moved. With the
// cursor on the first row it can be on, the summary above it shows too.
func (b *listBlock) scroll(rows []listRow, h int) {
	if !b.wheeled && b.cursor < len(rows) {
		first := slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable })
		switch {
		case b.cursor == first && b.cursor < h:
			b.top = 0
		case b.cursor < b.top:
			b.top = b.cursor
		case b.cursor >= b.top+h:
			b.top = b.cursor - h + 1
		}
	}
	b.top = max(min(b.top, len(rows)-h), 0)
}

// listBar is the bar beside h of n rows, the first drawn being top: a ┃
// as long as the share of the rows drawn, on a │ track.
func (m *Model) listBar(n, h, top int) []string {
	size := max(h*h/n, 1)
	at := top * (h - size) / (n - h)
	track := lipgloss.NewStyle().Foreground(m.theme.Border).Render("│")
	thumb := lipgloss.NewStyle().Foreground(m.theme.Muted).Render("┃")
	out := make([]string, h)
	for i := range out {
		out[i] = track
		if i >= at && i < at+size {
			out[i] = thumb
		}
	}
	return out
}

// drawListRow is row r, w cells wide: the open session's mark (a blank
// cell on the others), its number when any row in the list has one, its
// text cut to fit, after ↻ when its tab is on an older build and ◧ when it's
// in a split, and what's at
// its right against the edge. cursor gives it the selected background.
func (m *Model) drawListRow(r listRow, w int, numbered, open, cursor bool) string {
	base := lipgloss.NewStyle()
	switch {
	case cursor:
		base = base.Background(m.theme.Selected)
	case open:
		base = base.Background(m.theme.Open)
	case r.Purple:
		base = base.Background(m.theme.Waits)
	}
	muted := base.Foreground(m.theme.Muted)
	mark, left := m.listLead(r, numbered, open, base)
	right := m.listRight(r, base)
	switch {
	case r.Symbol == "" || r.Kind == lrSession && r.Group == "sessions":
		// A session in a project or the top level has its state at the right.
	case r.Kind == lrText:
		right = m.stateText(r.Symbol, base)
	case r.Kind == lrHeading:
		left += muted.Render(r.Symbol + " ")
	default:
		left += base.Foreground(m.symbolColour(r.Symbol, m.theme.Text)).Render(r.Symbol) + base.Render(" ")
	}
	most := max(w-listRightMin, 0) // what the right may take
	// Short of room the mark goes before anything at the right is cut, and on
	// a project's own harness row before its name is, which says which it is.
	fits := func(marks string) bool {
		taken := ansi.StringWidth(right) + ansi.StringWidth(marks)
		if r.Kind == lrRepoAgent || r.Kind == lrHarness && r.Group == "" {
			return taken <= most && 1+ansi.StringWidth(left)+ansi.StringWidth(r.Left)+1+taken <= w
		}
		return taken <= most
	}
	marks := ""
	if t, _ := m.tabInfo(r.Tab); t.Stale && fits(staleMark+" ") {
		marks = staleMark + " "
	}
	if m.splitWith(r.Tab) >= 0 && fits(marks+splitMark+" ") {
		marks += splitMark + " "
	}
	if marks != "" {
		// The forum's # is in its text: the mark goes after it, as it does
		// after the others' symbols.
		if name, ok := strings.CutPrefix(r.Left, "# "); ok && r.Kind == lrForum {
			left += base.Foreground(m.theme.Text).Render("# ")
			r.Left = name
		}
		left += muted.Render(marks)
	}
	left += m.listText(r, base.Bold(open))

	right = ansi.Truncate(right, most, "…")
	// How far along it is goes furthest left, so what's clicked at the right
	// stays where it is without it, and only where the name is whole beside it.
	if s := r.Stage; s != "" {
		if right != "" {
			s += " "
		}
		taken := ansi.StringWidth(s) + ansi.StringWidth(right)
		if r.Moving {
			right = ansi.Truncate(muted.Render(s)+right, most, "…") // the name is cut for it
		} else if taken <= most && 1+ansi.StringWidth(left)+1+taken <= w {
			style := muted
			if r.Stage == mostlyDoneWords {
				style = base.Foreground(m.theme.Running)
			}
			right = style.Render(s) + right
		}
	}
	room := w - 1
	if n := ansi.StringWidth(right); n > 0 {
		room -= n + 1
		right = base.Render(" ") + right
	}
	return mark + fitStyled(left, room, base) + right
}

// decisionAt tests the visible right-hand marks and counts only. A diamond
// in a session title still opens the session normally and can start a drag.
func (b *listBlock) decisionAt(m *Model, r listRow, rows, x int) bool {
	if r.Group != "sessions" || !strings.Contains(r.Right, "◆") {
		return false
	}
	rect, ok := m.blockRect(BlockList)
	if !ok {
		return false
	}
	w := rect.W - 2
	if rows > rect.H-2 {
		w-- // scrollbar
	}
	most := max(w-listRightMin, 0)
	right := ansi.Truncate(r.Right, most, "…")
	if r.Moving {
		right = ansi.Truncate(r.Stage+" "+right, most, "…") // as drawListRow cuts it
	}
	at := x - (w - ansi.StringWidth(right))
	if at < 0 {
		return false
	}
	// The plugin's badge is one button, its mark and count alike.
	on := ansi.Cut(right, at, at+1) == "◆"
	for _, d := range m.TabBadges(r.Tab) {
		badge := cleanLine(d.Text)
		if d.Plugin != decisionsPlugin || !strings.Contains(badge, "◆") {
			continue
		}
		if i := strings.Index(right, badge); i >= 0 {
			start := ansi.StringWidth(right[:i])
			on = on || at >= start && at < start+ansi.StringWidth(badge)
		}
	}
	if !on {
		return false
	}
	t, _ := m.tabInfo(r.Tab)
	return decisionBlocked(t) || slices.ContainsFunc(m.TabBadges(r.Tab), func(d protocol.Decoration) bool {
		return d.Plugin == decisionsPlugin && strings.Contains(d.Text, "◆")
	})
}

// listLead is what row r starts with: the open session's mark (a blank
// cell on the others), then its number when the list has them and its
// indent.
func (m *Model) listLead(r listRow, numbered, open bool, base lipgloss.Style) (mark, left string) {
	mark = base.Render(" ")
	if open {
		mark = base.Foreground(m.theme.Focus).Render("▎")
	}
	// The Global float row is one of the numbered list's, with no number.
	if numbered && (r.Kind == lrSession || r.Kind == lrText && r.Selectable) {
		num := " "
		if r.Num > 0 {
			num = strconv.Itoa(r.Num)
		}
		left = base.Foreground(m.theme.Muted).Render(num + " ")
	}
	return mark, left + base.Render(strings.Repeat("  ", r.Depth))
}

// drawRenameRow is session row r, w cells wide, while its title is typed in
// box: its key, then the field in reverse up to the edge. What's usually at
// the right goes, and so does what's before the field when that would leave
// it too narrow to type in.
func (m *Model) drawRenameRow(r listRow, box *textbox.Box, w int, numbered, open bool) string {
	base := lipgloss.NewStyle().Background(m.theme.Selected)
	mark, left := m.listLead(r, numbered, open, base)
	word := ""
	if r.Moving { // its heading may say too much
		word = base.Foreground(m.theme.Muted).Render(" " + r.Stage)
		w -= ansi.StringWidth(word)
	}
	if r.Group != "sessions" && r.Symbol != "" {
		left += base.Foreground(m.symbolColour(r.Symbol, m.theme.Text)).Render(r.Symbol) + base.Render(" ")
	}
	if t, ok := m.tabInfo(r.Tab); ok && cleanLine(t.Key) != "" {
		left += base.Foreground(m.theme.Text).Render(cleanLine(t.Key) + " ")
	}
	room := w - 1 - ansi.StringWidth(left)
	if room < listRightMin {
		left, room = "", w-1
	}
	field := lipgloss.NewStyle().Reverse(true)
	return mark + left + fitStyled(field.Render(ansi.Strip(box.View(room))), room, field) + word
}

// listText is row r's text in its colour.
func (m *Model) listText(r listRow, base lipgloss.Style) string {
	switch {
	case r.Kind == lrHeading:
		return base.Bold(true).Foreground(m.theme.Muted).Render(r.Left)
	case r.Dim:
		return base.Foreground(m.theme.Muted).Render(r.Left)
	case r.Bold:
		return base.Bold(true).Foreground(m.listNameColour()).Render(r.Left)
	case r.Kind == lrSummary:
		bar, rest := m.summaryText(r.Left)
		return base.Foreground(m.theme.Plan).Render(bar) + base.Foreground(m.theme.Text).Render(rest)
	case r.Kind == lrCounts:
		return m.stateText(r.Left, base)
	}
	return base.Foreground(m.theme.Text).Render(r.Left)
}

// listNameColour is the colour of the name that heads the list: the
// window's project's own, else its repo's, or plain text for Everything and for a
// project with no repo (or none of its tabs' colours known yet).
func (m *Model) listNameColour() color.Color {
	if m.shell.scope == ScopeEverything {
		return m.theme.Text
	}
	i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == m.viewed() })
	if own := m.projectColour(m.viewed()); own != nil {
		return own
	}
	if i < 0 || m.projects[i].Repo == "" {
		return m.theme.Text
	}
	for _, t := range m.allTabs {
		if t.Repo == m.projects[i].Repo && t.Colour != "" {
			return m.repoColour(t)
		}
	}
	return m.theme.Text
}

// listRight is what's at the right of row r: sideMark, a session's badges in the
// colours their plugins gave them, then its state, time and context.
func (m *Model) listRight(r listRow, base lipgloss.Style) string {
	rest, out := r.Right, ""
	if r.Kind == lrSession && r.Group == "sessions" {
		if after, ok := strings.CutPrefix(rest, sideMark); ok {
			out, rest = base.Foreground(m.theme.Muted).Render(sideMark), after
		}
		for _, d := range m.TabBadges(r.Tab) {
			s := cleanLine(d.Text)
			after, ok := strings.CutPrefix(rest, s)
			if s == "" || !ok {
				continue
			}
			out += base.Foreground(m.decorationColour(d.Style)).Render(s)
			if rest = strings.TrimPrefix(after, " "); rest != after {
				out += base.Render(" ")
			}
		}
	}
	loose := ""
	if t, ok := m.tabInfo(r.Tab); ok {
		if n := mostlyDone(t); n > 0 {
			loose = doneMark(n)
		}
	}
	return out + m.stateWords(rest, loose, base)
}

// stateText is s with each word that starts with a state's symbol in that
// state's colour, and the rest muted.
func (m *Model) stateText(s string, base lipgloss.Style) string {
	return m.stateWords(s, "", base)
}

// stateWords is stateText with the word loose, a tick with a count of loose
// ends, as a warning.
func (m *Model) stateWords(s, loose string, base lipgloss.Style) string {
	if s == "" {
		return ""
	}
	words := strings.Split(s, " ")
	for i, word := range words {
		colour := m.symbolColour(word, m.theme.Muted)
		if loose != "" && word == loose {
			colour = m.theme.Running
		}
		words[i] = base.Foreground(colour).Render(word)
	}
	return strings.Join(words, base.Render(" "))
}

// symbolColour is the colour of the state whose symbol s starts with:
// working amber, waiting on A, flagged and decisions purple, done green, stopped on an error red, sameMark and points with no answer as a warning;
// other for anything else.
func (m *Model) symbolColour(s string, other color.Color) color.Color {
	for _, c := range []struct {
		symbols string
		colour  color.Color
	}{{"◌", m.theme.Working}, {"●✦◆", m.theme.NeedsYou}, {"✓", m.theme.Done}, {"✗", m.theme.Red}, {sameMark + pointsMark, m.theme.Running}, {waitMark, m.theme.Muted}} {
		if s != "" && strings.ContainsRune(c.symbols, []rune(s)[0]) {
			return c.colour
		}
	}
	return other
}
