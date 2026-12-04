package app

// This file is help: every action grouped as the key popup groups them,
// with its keys as the keymap has them (so rebinds show), then the README's
// sections on using InOut. It opens as a pop-up the size of the palette,
// and d docks it as a panel down the right of the window, where it stays as
// you work. It scrolls like a list and searches with /.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
)

// helpSkips is the README sections the help page leaves out: building and
// installing, the key tables (the page lists the live keys instead) and
// the roadmap pointer.
var helpSkips = map[string]bool{"Install": true, "Keys": true, "What's coming": true}

type helpPage struct {
	lines  []string // styled, wrapped to width
	plain  []string // the same lines without styling, for search
	width  int      // the width lines were wrapped to
	top    int      // the first line shown
	hit    int      // the line the last search found, or -1
	search *Input   // the search being typed
	query  string   // the last search
	nav    *keys.Nav
	prefix bool // the prefix was pressed: the next key is after it
}

func newHelpPage(vim bool) *helpPage { return &helpPage{hit: -1, nav: keys.NewNav(vim)} }

// helpTooNarrow is the strip's note when d can't dock help.
const helpTooNarrow = "Too narrow to dock help"

// openHelp is the help action: it opens the pop-up, or moves focus into
// the docked panel.
func (m *Model) openHelp() {
	if m.help == nil {
		m.help = newHelpPage(m.set.Vim)
	}
	m.mode = modeHelp
	m.help.nav.Reset()
	m.help.prefix = false
	if !m.helpPanelShown() {
		m.startEaseIn()
	}
}

// closeHelp closes the pop-up or the panel; a closed panel isn't docked
// the next time help opens, or the next time the app starts.
func (m *Model) closeHelp() {
	docked := m.dock == dockHelp
	m.help = nil
	if docked {
		m.dock = ""
	}
	if m.mode == modeHelp {
		m.mode = modeTab
	}
	if docked {
		m.dockChanged()
	}
}

// dockHelp docks the pop-up down the right, or undocks the panel back to
// the pop-up. Either is a resize of the tab, sent at once: a rail slide
// under way ends where it was going, so the tab is resized once.
func (m *Model) dockHelp() {
	if m.helpPanelShown() {
		m.dock = ""
	} else {
		if layout.PanelCols(m.w) == 0 {
			m.notice = helpTooNarrow
			return
		}
		m.leaveDock() // a panel docked is closed: one thing is docked at a time
		m.dock, m.mode = dockHelp, modeTab
	}
	m.dockChanged()
}

// helpInner is the width and height inside help's border, its marker
// column and its padding: the palette's box as a pop-up, the panel docked.
func (m *Model) helpInner() (w, h int) {
	_, _, bw, bh := m.helpRect()
	return max(bw-4, 1), max(bh-2, 1)
}

// helpRect is where help's box goes: down the right above the strip when
// docked, else where the palette goes.
func (m *Model) helpRect() (x, y, w, h int) {
	if pw := m.panelWidth(); pw > 0 && m.dock == dockHelp {
		return m.w - pw, 0, pw, m.bodyRows()
	}
	return m.paletteRect()
}

// helpLines builds the page's lines for the current width, once per width.
func (m *Model) helpLines() *helpPage {
	p := m.help
	w, _ := m.helpInner()
	if p.width == w && p.lines != nil {
		return p
	}
	p.width = w
	t := m.theme
	heading := lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	title := lipgloss.NewStyle().Foreground(t.Muted)
	keyStyle := lipgloss.NewStyle().Foreground(t.Accent)
	text := lipgloss.NewStyle().Foreground(t.Text)

	var out []string
	add := func(s string) {
		if s == "" {
			out = append(out, "")
			return
		}
		out = append(out, strings.Split(lipgloss.NewStyle().Width(w).Render(s), "\n")...)
	}
	// Each action: its label, its key on its own, its key after the
	// prefix, in columns when they fit the width; else the keys at the
	// right of the label's line, or under it when they don't fit there.
	groups := m.keymap.Popup()
	type row struct{ label, direct, after string }
	var lw, dw int
	rows := make([][]row, len(groups))
	for i, g := range groups {
		for _, it := range g.Items {
			r := row{label: it.Label}
			if it.Title != "" {
				r.label = it.Title // a plugin key's short label is for the popup
			}
			if it.Key != "" {
				r.after = m.keymap.Prefix() + " " + it.Key
			}
			if it.Action != "" && it.Action != keys.SendToTab {
				r.direct = m.keymap.DirectKey(it.Action)
			}
			rows[i] = append(rows[i], r)
			lw, dw = max(lw, ansi.StringWidth(r.label)), max(dw, ansi.StringWidth(r.direct))
		}
	}
	aw := 0
	for _, g := range rows {
		for _, r := range g {
			aw = max(aw, ansi.StringWidth(r.after))
		}
	}
	columns := lw+2+dw+2+aw <= w
	pad := func(s string, n int) string { return s + strings.Repeat(" ", max(n-ansi.StringWidth(s), 0)) }

	add(heading.Render("Keys"))
	add("")
	add(title.Render("Each action's key on its own, then after " + m.keymap.Prefix() + "."))
	for i, g := range groups {
		add("")
		add(title.Render(strings.ToUpper(g.Title)))
		for _, r := range rows[i] {
			if columns {
				add(text.Render(pad(r.label, lw+2)) + keyStyle.Render(pad(r.direct, dw+2)) + keyStyle.Render(r.after))
				continue
			}
			both := strings.TrimSpace(r.direct + "  " + r.after)
			if gap := w - ansi.StringWidth(r.label) - ansi.StringWidth(both); gap >= 2 {
				add(text.Render(r.label) + strings.Repeat(" ", gap) + keyStyle.Render(both))
				continue
			}
			add(text.Render(r.label))
			add("  " + keyStyle.Render(both))
		}
	}
	for _, l := range readmeLines(inout.Readme, heading, keyStyle, text) {
		add(l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	p.lines, p.plain = out, make([]string, len(out))
	for i, l := range out {
		p.plain[i] = ansi.Strip(l)
	}
	p.top = min(p.top, m.helpLastTop())
	return p
}

// readmeLines turns the README's markdown into styled lines, one per
// paragraph, heading or table row: headings in the heading style, `code`
// in the key style, tables as aligned columns. The title, its intro and
// the sections in helpSkips are left out.
func readmeLines(md string, heading, code, text lipgloss.Style) []string {
	inline := func(s string) string {
		parts := strings.Split(s, "`")
		var b strings.Builder
		for i, part := range parts {
			if i%2 == 1 {
				b.WriteString(code.Render(part))
			} else {
				b.WriteString(text.Render(part))
			}
		}
		return b.String()
	}
	var out, para []string
	var rows [][]string
	flushPara := func() {
		if len(para) > 0 {
			out = append(out, inline(strings.Join(para, " ")))
			para = nil
		}
	}
	flushTable := func() {
		if len(rows) == 0 {
			return
		}
		widths := make([]int, len(rows[0]))
		for _, r := range rows {
			for i, c := range r {
				if i < len(widths) {
					widths[i] = max(widths[i], len(strings.ReplaceAll(c, "`", "")))
				}
			}
		}
		for _, r := range rows {
			var b strings.Builder
			for i, c := range r {
				cell := inline(c)
				b.WriteString(cell)
				if i < len(r)-1 && i < len(widths) {
					b.WriteString(strings.Repeat(" ", widths[i]-ansi.StringWidth(cell)+2))
				}
			}
			out = append(out, b.String())
		}
		rows = nil
	}
	skip := true // until the first section heading: the title and intro
	for _, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(trimmed, "## "); ok {
			flushPara()
			flushTable()
			skip = helpSkips[name]
			if !skip {
				if len(out) > 0 && out[len(out)-1] != "" {
					out = append(out, "")
				}
				out = append(out, heading.Render(name), "")
			}
			continue
		}
		if skip {
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "|"):
			flushPara()
			cells := strings.Split(strings.Trim(trimmed, "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			if strings.Trim(strings.Join(cells, ""), "-: ") == "" {
				continue // the row under the header
			}
			rows = append(rows, cells)
		case trimmed == "":
			flushPara()
			flushTable()
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
		case strings.HasPrefix(trimmed, "- "):
			flushPara()
			flushTable()
			para = append(para, "• "+strings.TrimPrefix(trimmed, "- "))
			flushPara()
		default:
			flushTable()
			para = append(para, trimmed)
		}
	}
	flushPara()
	flushTable()
	return out
}

func (m *Model) helpLastTop() int {
	_, h := m.helpInner()
	return max(len(m.help.lines)-h, 0)
}

// helpAction is the help action (its direct key, ? or the prefix then ?)
// on the help page: in the docked panel keys go back to the tab and the
// panel stays; the pop-up closes.
func (m *Model) helpAction() {
	if m.helpPanelShown() {
		m.mode = modeTab
		return
	}
	m.closeHelp()
}

// helpKey handles a key on the help page.
func (m *Model) helpKey(msg tea.KeyPressMsg) tea.Cmd {
	p, k := m.helpLines(), msg.String()
	if p.search != nil {
		switch p.search.Feed(k, msg.Text) {
		case Accepted:
			if q := p.search.Value(); q != "" {
				p.query = q
				m.helpFind(true)
			}
			p.search = nil
		case Cancelled:
			p.search = nil
		}
		return nil
	}
	if p.prefix {
		p.prefix = false
		if a, ok := m.keymap.AfterPrefix(k); ok && a == keys.Help {
			m.helpAction()
		} else if ok && a == keys.FocusPanel && m.helpPanelShown() {
			m.mode = modeTab
		}
		return nil
	}
	if k == m.keymap.Prefix() {
		p.prefix = true
		return nil
	}
	if a, ok := m.keymap.Direct(k); ok && a == keys.Help || k == "?" {
		m.helpAction()
		return nil
	}
	switch k {
	case "d":
		m.dockHelp()
		return nil
	case "q", "esc":
		m.closeHelp()
		return nil
	case "/":
		p.search = NewInput("", m.set.Vim)
		return nil
	case "n", "N":
		if p.query != "" {
			m.helpFind(k == "n")
		}
		return nil
	}
	move, count, ok := p.nav.Feed(k)
	if !ok {
		return nil
	}
	_, h := m.helpInner()
	switch move {
	case keys.Up:
		p.top -= count
	case keys.Down:
		p.top += count
	case keys.HalfPageUp:
		p.top -= h / 2 * count
	case keys.HalfPageDown:
		p.top += h / 2 * count
	case keys.Top:
		p.top = 0
	case keys.Bottom:
		p.top = m.helpLastTop()
	case keys.Cancel:
		m.closeHelp()
		return nil
	}
	p.top = max(min(p.top, m.helpLastTop()), 0)
	return nil
}

// helpWheel scrolls the help page three lines a notch.
func (m *Model) helpWheel(up bool) {
	p := m.helpLines()
	if up {
		p.top -= 3
	} else {
		p.top += 3
	}
	p.top = max(min(p.top, m.helpLastTop()), 0)
}

// helpFind moves to the next line (or the one before, going back) that
// holds the query, ignoring case, wrapping round the page.
func (m *Model) helpFind(forward bool) {
	p := m.help
	q := strings.ToLower(p.query)
	from := p.hit
	if from < 0 {
		from = p.top - 1
		if !forward {
			from = p.top
		}
	}
	n := len(p.plain)
	for i := 1; i <= n; i++ {
		at := (from + i) % n
		if !forward {
			at = ((from-i)%n + n) % n
		}
		if strings.Contains(strings.ToLower(p.plain[at]), q) {
			p.hit = at
			p.top = max(min(at-2, m.helpLastTop()), 0)
			return
		}
	}
	m.notice = "Not found: " + p.query
}

// helpBox is help in its border, titled " Help " with what its keys do on
// the bottom edge: the pop-up, or the panel docked down the right, drawn
// in the accent colour while keys go to it and the border colour while
// they go to the tab.
func (m *Model) helpBox() string {
	p := m.helpLines()
	w, h := m.helpInner()
	t := m.theme
	marker := lipgloss.NewStyle().Foreground(t.Accent).Render("›")
	colour, footer := t.Accent, " d dock · / search · esc close "
	switch {
	case m.helpPanelShown() && m.mode == modeHelp:
		footer = " d undock · / search · esc close "
	case m.helpPanelShown():
		colour, footer = t.Border, ""
		if k := m.keymap.KeyFor(keys.Help); k != "" {
			footer = " " + shortKey(k) + " to use "
		}
	}
	edge := lipgloss.NewStyle().Foreground(colour)
	e := t.Edge
	line := func(left, label, right string) string {
		label = ansi.Truncate(label, w+2, "")
		fill := e.Top
		if left == e.BottomLeft {
			fill = e.Bottom
		}
		return edge.Render(left) + edge.Bold(true).Render(label) +
			edge.Render(strings.Repeat(fill, w+2-ansi.StringWidth(label))+right)
	}
	rows := []string{line(e.TopLeft, " Help ", e.TopRight)}
	for i := range h {
		at := p.top + i
		text, mark := "", " "
		if at < len(p.lines) {
			text = p.lines[at]
			if at == p.hit {
				mark = marker
			}
		}
		rows = append(rows, edge.Render(e.Left)+mark+fit(text, w)+" "+edge.Render(e.Right))
	}
	rows = append(rows, line(e.BottomLeft, footer, e.BottomRight))
	return strings.Join(rows, "\n")
}

// helpStrip is the strip while the help page shows.
func (m *Model) helpStrip(mode, muted, text lipgloss.Style, hints func([][2]string) string) string {
	p := m.helpLines()
	if p.search != nil {
		return "/" + p.search.Value()
	}
	move := "↑/↓"
	if m.set.Vim {
		move = "j/k"
	}
	dock := "dock"
	if m.helpPanelShown() {
		dock = "undock"
	}
	_, h := m.helpInner()
	where := muted.Render(strconv.Itoa(min(p.top+h, len(p.lines))) + "/" + strconv.Itoa(len(p.lines)))
	s := mode.Render("Help") + "  " + hints([][2]string{
		{move, "scroll"}, {"ctrl+d/u", "half page"}, {"/", "search"}, {"n/N", "next/previous"}, {"d", dock}, {"esc", "close"},
	}) + "  " + where
	if m.notice != "" {
		s = text.Render(m.notice) + "  " + s
	}
	return s
}
