package app

// This file is Catch me up: a full-screen page of what waits for A, what has
// finished since they looked and what is in progress. It reads only: opening
// it marks nothing read.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
)

// catchupRow is a session listed, or, with no id, a section's heading or a
// blank line.
type catchupRow struct {
	id, heading string
	mark        string
	since       int64
	tab         protocol.TabInfo
	second      bool // the session's second line, with room for two each
}

// catchupPage is Catch me up in the float slot.
type catchupPage struct {
	sel string // the session highlighted
	top int    // the first row drawn
}

// openCatchUp shows the page, or, the first time after a long break, what
// happened meanwhile (away.go).
func (m *Model) openCatchUp() tea.Cmd {
	if m.awayOffer != nil {
		return m.openAway()
	}
	return m.OpenFloat(&catchupPage{})
}

// catchupRows is the page's lines, its headline aside.
func (m *Model) catchupRows() []catchupRow {
	var waiting, finished, working, paused []catchupRow
	above := 0 // those at work that are listed as waiting
	listed := map[string]bool{}
	for _, s := range m.waitingSessions() {
		listed[s.tab.ID] = true
		waiting = append(waiting, catchupRow{id: s.tab.ID, mark: s.glyph, since: s.since, tab: s.tab})
	}
	for _, id := range m.sessionIDs() {
		t, ok := m.tabInfo(id)
		switch {
		case ok && listed[id] && t.State == "working":
			above++
		case !ok || listed[id]:
		case waitsNow(t):
			w, _ := openWait(t)
			working = append(working, catchupRow{id: id, mark: waitMark, since: w.Since, tab: t})
		case t.State == "done" && t.Role == "harness": // it finishes each time it is talked to
		case t.State == "done" && t.Since*1000 > m.reads.Visited[id]:
			finished = append(finished, catchupRow{id: id, mark: "✓", since: t.Since, tab: t})
		case t.State == "working":
			working = append(working, catchupRow{id: id, mark: "◌", since: t.Since, tab: t})
		case t.State == "paused":
			paused = append(paused, catchupRow{id: id, mark: "‖", since: t.Since, tab: t})
		}
	}
	var out []catchupRow
	for _, g := range []struct {
		title, mark string
		rows        []catchupRow
	}{{"NEEDS YOU", "", waiting}, {"FINISHED SINCE YOU LOOKED", "✓", finished}, {"IN PROGRESS", "◌", working}, {"PAUSED", "‖", paused}} {
		if len(g.rows) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, catchupRow{})
		}
		n := strconv.Itoa(len(g.rows))
		if g.mark == "◌" && above > 0 {
			// Every session at work, as the counts elsewhere have it.
			n = strconv.Itoa(len(g.rows)+above) + ", " + strconv.Itoa(above) + " of them above"
		}
		out = append(out, catchupRow{heading: g.title + " · " + n})
		out = append(out, g.rows...)
	}
	return out
}

// catchupDoes is what opening a session with each mark is for, as its row's
// button says.
var catchupDoes = map[string]string{"●": "Answer →", "✦": "Look →", "◆": "Decide →", "✓": "Read →", "◌": "Watch →", waitMark: "Open →", "✗": "Look →", "‖": "Open →"}

// lines is the page's rows as they're drawn: two lines for each session, the
// second what it says, while they all fit, else one.
func (p *catchupPage) lines(m *Model) []catchupRow {
	rows := m.catchupRows()
	var two []catchupRow
	for _, r := range rows {
		two = append(two, r)
		if r.id != "" {
			r.second = true
			two = append(two, r)
		}
	}
	if len(two) > p.room(m) {
		return rows
	}
	return two
}

// room is how many lines of rows the page shows.
func (p *catchupPage) room(m *Model) int { return max(m.slotRect(p).H-2-catchupTop, 1) }

// ids is the sessions listed, in order.
func catchupIDs(rows []catchupRow) []string {
	var out []string
	for _, r := range rows {
		if r.id != "" {
			out = append(out, r.id)
		}
	}
	return out
}

// selected is the highlighted session: the first, until another is picked.
func (p *catchupPage) selected(m *Model) string {
	ids := catchupIDs(m.catchupRows())
	if !slices.Contains(ids, p.sel) {
		p.sel = ""
		if len(ids) > 0 {
			p.sel = ids[0]
		}
	}
	return p.sel
}

func (p *catchupPage) move(m *Model, by int) {
	ids := catchupIDs(m.catchupRows())
	at := slices.Index(ids, p.selected(m))
	if at >= 0 {
		p.sel = ids[max(min(at+by, len(ids)-1), 0)]
	}
}

func (p *catchupPage) Name() string                       { return "catch-up" }
func (p *catchupPage) Dims() bool                         { return false }
func (p *catchupPage) Rect(_ *Model, window, _ Rect) Rect { return pageRect(window) }
func (p *catchupPage) Closed(*Model)                      {}
func (p *catchupPage) Wheel(m *Model, delta int)          { p.move(m, delta) }

func (p *catchupPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"j": "down", "k": "up"}[key]; ok {
			key = arrow
		}
	}
	id := p.selected(m)
	switch key {
	case "esc", "q":
		return true, m.CloseFloat()
	case "up":
		p.move(m, -1)
	case "down":
		p.move(m, 1)
	case "pgup":
		p.move(m, -10)
	case "pgdown":
		p.move(m, 10)
	case "enter":
		if id != "" {
			return true, m.openSession(id)
		}
	case "space":
		if id != "" {
			return true, m.openPeek(catchupIDs(m.catchupRows()), id)
		}
	case "w":
		return true, m.openAway()
	case "t":
		if id != "" {
			return true, m.openTimeline(id)
		}
	case "c":
		if t, ok := m.tabInfo(id); ok {
			from := &catchupBehind{page: p, tab: m.focused, scope: m.shell.scope}
			cmd := m.goToChanges(t.ProjectID, t.ClaudeSession)
			if f, ok := m.shell.float.(*changesFloat); ok {
				f.from = from
			}
			return true, cmd
		}
	default:
		return false, nil
	}
	return true, nil
}

func (p *catchupPage) Hints(m *Model) []Hint {
	n := 0
	if p.selected(m) != "" {
		n = 1
	}
	hints := m.dropHints("open", n, Hint{Key: "space", Label: "peek", Press: "space"},
		Hint{Key: "t", Label: "timeline", Press: "t"}, Hint{Key: "c", Label: "changes", Press: "c"})
	return slices.Insert(hints, len(hints)-1, Hint{Key: "w", Label: "while you were away", Press: "w"})
}

// catchupTop is the lines of the page above its rows: the headline, and the
// way to what happened while the user was away.
const catchupTop = 2

func (p *catchupPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(p, e.X, e.Y) {
		return m.CloseFloat()
	}
	if e.Y == catchupTop {
		return m.openAway()
	}
	if i := p.rowAt(m, e.Y); i >= 0 {
		return m.openSession(p.lines(m)[i].id)
	}
	return nil
}

// rowAt is the session's row at row y of the page, -1 for none.
func (p *catchupPage) rowAt(m *Model, y int) int {
	rows := p.lines(m)
	i := p.top + y - 1 - catchupTop
	if y-1 < catchupTop || y >= m.slotRect(p).H-1 || i < 0 || i >= len(rows) || rows[i].id == "" {
		return -1
	}
	return i
}

// catchupLine is what a row says about its session.
func (m *Model) catchupLine(t protocol.TabInfo) string {
	if s := waitingFor(t); s != "" {
		return s
	}
	if w, ok := openWait(t); ok && waitsNow(t) {
		return "Waiting for " + cleanWhole(w.What)
	}
	if n := mostlyDone(t); n > 0 {
		return plural(n, "loose end") + ": " + looseList(t.LooseEnds)[0]
	}
	if a := accountOf(t); a.Now != "" || a.Summary != "" {
		return strings.TrimPrefix(m.accountWords(t), "Now: ")
	}
	if p := cleanWhole(t.LastPrompt); p != "" {
		return "\"" + p + "\"" // as the Session block has it
	}
	if otherAgent(t) {
		return "No summary: " + unread(t)
	}
	if m.summariesOff {
		return spend.Off
	}
	return "No summary yet"
}

func (p *catchupPage) View(m *Model, w, h int) string {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	mark := map[string]lipgloss.Style{
		"●": lipgloss.NewStyle().Foreground(m.theme.NeedsYou), "✦": lipgloss.NewStyle().Foreground(m.theme.NeedsYou),
		"◆": lipgloss.NewStyle().Foreground(m.theme.NeedsYou),
		"✓": lipgloss.NewStyle().Foreground(m.theme.Done), "◌": lipgloss.NewStyle().Foreground(m.theme.Working),
		"✗": lipgloss.NewStyle().Foreground(m.theme.Red), "‖": muted, waitMark: muted,
	}
	rows, sel := p.lines(m), p.selected(m)
	two := slices.ContainsFunc(rows, func(r catchupRow) bool { return r.second })
	headline := "Nothing needs you."
	if m.set.TokenUse == string(spend.Low) { // then only a plain rule looks for them
		headline = "Nothing needs you, but InOut can miss a question while token use is low."
	}
	if waiting := m.waitingSessions(); len(waiting) > 0 {
		headline = "Start with " + cleanWhole(sessionName(m.projects, waiting[0].tab)) + ". " + strconv.Itoa(len(waiting)) + " " + needYou(len(waiting)) + "."
	}
	headline = cmp.Or(m.togetherHeadline(keys.CarryOn.Label()), headline)
	inner := max(w-2, 1)
	nameW := max(min(inner/3, 44), 12)
	if two {
		nameW = max(inner-32, 12)
	}
	body := []string{" " + text.Bold(true).Render(ansi.Truncate(headline, inner-1, "…")),
		" " + muted.Render(ansi.Truncate("While you were away  w", inner-1, "…"))}
	room := p.room(m)
	at := slices.IndexFunc(rows, func(r catchupRow) bool { return r.id == sel })
	if at >= 0 {
		p.top = max(min(p.top, at), at-room+1)
	}
	p.top = max(min(p.top, len(rows)-room), 0)
	for _, r := range rows[p.top:min(p.top+room, len(rows))] {
		style := mark[r.mark]
		if r.mark == "✓" && mostlyDone(r.tab) > 0 {
			style = lipgloss.NewStyle().Foreground(m.theme.Running)
		}
		if r.id == "" {
			body = append(body, muted.Bold(true).Render(" "+r.heading))
			continue
		}
		where := "Top level"
		if r.tab.ProjectID != "" {
			where = cleanWhole(m.projectName(r.tab.ProjectID))
		}
		name := nameAndProject(cleanWhole(sessionName(m.projects, r.tab)), where, nameW, 6)
		age := ""
		if r.since > 0 {
			age = ageText(m.now().Sub(time.Unix(r.since, 0)))
		}
		if two {
			body = append(body, m.catchupTwo(r, name, age, inner, r.id == sel, style))
			continue
		}
		lineW := max(inner-nameW-ansi.StringWidth(age)-8, 1)
		line := ansi.Truncate(m.catchupLine(r.tab), lineW, "…")
		gap := strings.Repeat(" ", max(lineW-ansi.StringWidth(line), 0))
		base, nameStyle, lineStyle := lipgloss.NewStyle(), text, muted
		if r.tab.NeedsAttention() {
			base = base.Background(m.theme.Waits)
			nameStyle, lineStyle = nameStyle.Background(m.theme.Waits), lineStyle.Background(m.theme.Waits)
		}
		if r.id == sel {
			base = base.Background(m.theme.Selected)
			nameStyle, lineStyle = text.Background(m.theme.Selected).Bold(true), text.Background(m.theme.Selected)
		}
		body = append(body, base.Render("  ")+style.Background(base.GetBackground()).Render(r.mark)+base.Render(" ")+
			nameStyle.Render(fit(name, nameW))+base.Render("  ")+lineStyle.Render(line+gap)+base.Render("  ")+muted.Background(base.GetBackground()).Render(age)+base.Render(" "))
	}
	return m.frameBox("Global › Catch me up", pageCloseAt(w), w, h, strings.Join(body, "\n"), true)
}

// catchupTwo is one of session row r's two lines, inner cells wide: its name
// with its age, or what it says with the button that opens it.
func (m *Model) catchupTwo(r catchupRow, name, age string, inner int, selected bool, mark lipgloss.Style) string {
	base := lipgloss.NewStyle()
	switch {
	case selected:
		base = base.Background(m.theme.Selected)
	case r.tab.NeedsAttention():
		base = base.Background(m.theme.Waits)
	}
	muted, text := base.Foreground(m.theme.Muted), base.Foreground(m.theme.Text)
	if !r.second {
		left := base.Render("  ") + mark.Background(base.GetBackground()).Render(r.mark) + base.Render(" ") + text.Bold(true).Render(strings.TrimRight(name, " "))
		return fitStyled(left, inner-ansi.StringWidth(age)-1, base) + muted.Render(age) + base.Render(" ")
	}
	button := lipgloss.NewStyle().Foreground(m.theme.Text).Background(m.theme.Button).Render(" " + catchupDoes[r.mark] + " ")
	if selected {
		button = lipgloss.NewStyle().Foreground(m.theme.Focus).Background(m.theme.Open).Bold(true).Render(" " + catchupDoes[r.mark] + " ")
	}
	room := inner - ansi.StringWidth(button) - 1
	return fitStyled(base.Render("    ")+muted.Render(ansi.Truncate(m.catchupLine(r.tab), max(room-6, 1), "…")), room, base) + button + base.Render(" ")
}
