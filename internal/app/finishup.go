package app

// This file is Finish up and stop: the page that ticks off the sessions asked
// to finish their step, commit and stop. The server asks them and looks at git
// (its finishup.go); this only draws what it says.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// finishPage is the page in the float slot. asked is that A has just asked, so
// with no rows they're still to come.
type finishPage struct {
	sel   string
	top   int // the first session drawn
	asked bool
}

// finishRows is the sessions that were asked.
func (m *Model) finishRows() []protocol.FinishRow {
	if m.finish == nil {
		return nil
	}
	return m.finish.Rows
}

// toFinish is how many sessions are at work that haven't been asked, or that
// had stopped and were started again.
func (m *Model) toFinish() int {
	asked := map[string]bool{}
	for _, r := range m.finishRows() {
		asked[r.Tab] = r.Stopped == 0 && !r.Old(m.now())
	}
	n := 0
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats} {
		for _, t := range list {
			if (t.State == "working" || t.State == "needs_you" && (!t.InChat || t.InTurn)) && (t.OtherAgent == "" || startedAgent(t)) && t.PanelOf == "" && !asked[t.ID] {
				n++
			}
		}
	}
	return n
}

// finishLabel is what the palette calls the action, "" when there's nothing to
// ask or show.
func (m *Model) finishLabel(label string) string {
	if rows := m.finishRows(); len(rows) > 0 {
		over := 0
		for _, r := range rows {
			if r.Over() {
				over++
			}
		}
		return label + " · " + strconv.Itoa(over) + " of " + strconv.Itoa(len(rows)) + " stopped"
	}
	if n := m.toFinish(); n > 0 {
		return label + " · " + strconv.Itoa(n)
	}
	return ""
}

// finishUp is the action: it asks every working session, once A has said yes,
// or shows how it's going when they've been asked.
func (m *Model) finishUp() tea.Cmd {
	if len(m.finishRows()) > 0 {
		return m.openFinish(false)
	}
	n := m.toFinish()
	if n == 0 {
		m.notice = "No session is working"
		return nil
	}
	m.ask("Ask "+plural(n, "working session")+" to finish up and stop?",
		"Each finishes the step it's on, commits it and says where it got to. Nothing is closed, and you can let them carry on.", "ask them", "not now", func() tea.Cmd {
			m.send(protocol.Message{Type: protocol.TypeFinishUp})
			return m.openFinish(true)
		})
	return nil
}

func (m *Model) openFinish(asked bool) tea.Cmd {
	if _, up := m.shell.float.(*finishPage); up {
		return nil
	}
	if !asked {
		m.send(protocol.Message{Type: protocol.TypeFinishLook})
	}
	return m.OpenFloat(&finishPage{asked: asked})
}

// askFinishUndo lets them carry on, once A has said yes to what that starts.
func (m *Model) askFinishUndo() {
	starts, budgets := 0, 0
	for _, r := range m.finishRows() {
		if r.Told > 0 && (r.Over() || r.Does == protocol.FinishBackground) && r.Does != protocol.FinishClosed {
			starts++
		}
	}
	for _, p := range m.projects {
		if p.BudgetStops {
			budgets++
		}
	}
	title, body := "Let them carry on?", "None has stopped yet, so those still finishing are told they can go on."
	if starts > 0 {
		title = "Start " + plural(starts, "stopped session") + " again?"
		body = "Each starts a turn, which uses your plan. Any still finishing are told they can go on."
	}
	if budgets > 0 {
		body += " The budget that stopped " + plural(budgets, "project") + " is lifted for this week."
	}
	m.ask(title, body, "carry on", "not now", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeFinishUndo})
		if _, up := m.shell.float.(*finishPage); up {
			return m.CloseFloat()
		}
		return nil
	})
}

// finishSays is what a row says of r at now, and the mark before its name.
func finishSays(r protocol.FinishRow, now time.Time) (mark, text string) {
	from := r.Asked
	if r.Told > 0 {
		from = r.Told
	}
	age := ageText(now.Sub(time.Unix(from, 0)))
	late := now.Unix() >= r.Until
	if r.Over() {
		mark, text = finishGit(r)
		if r.Cant != "" {
			return "✗", "couldn't be asked · " + text
		}
		switch r.Does {
		case protocol.FinishError:
			return "✗", "stopped on an error · " + text
		case protocol.FinishPaused:
			return mark, "paused · " + text
		case protocol.FinishClosed:
			return mark, "closed · " + text
		}
		if r.Git == protocol.GitNone {
			text = "stopped · " + text
		}
		return mark, text
	}
	switch {
	case r.Does == protocol.FinishNeedsYou:
		return "●", "waiting for you · " + age
	case r.Told == 0 && late:
		return "◌", "not told in time · " + age
	case r.Told == 0:
		return "◌", "still to be told · " + age
	case r.Stopped > 0:
		return "◌", "working again"
	case late:
		return "◌", "not finished in time · " + age
	case r.Does == protocol.FinishBackground:
		return "◌", "work running in the background · " + age
	}
	return "◌", "finishing its step · " + age
}

// finishGit is what git says of a session that has stopped.
func finishGit(r protocol.FinishRow) (mark, text string) {
	switch {
	case r.Mid != "":
		return "✗", "in the middle of a " + r.Mid
	case r.Git == protocol.GitClean:
		return "✓", "all committed"
	case r.Git == protocol.GitDirty:
		return "✗", plural(r.Files, "file") + " not committed"
	case r.Git == protocol.GitNone:
		return "✓", "not in git"
	case r.Git == protocol.GitUnknown:
		return "✗", "git didn't answer"
	}
	return "◌", "asking git"
}

// finishHeadline is the page's first line.
func (m *Model) finishHeadline(asked bool) string {
	rows := m.finishRows()
	if len(rows) == 0 {
		if asked {
			return "Asking them…"
		}
		return "No session has been asked."
	}
	over, left, unsure := 0, 0, 0
	for _, r := range rows {
		if !r.Over() {
			continue
		}
		over++
		switch r.Git {
		case protocol.GitDirty:
			left++
		case protocol.GitUnknown, "":
			unsure++
		}
	}
	text := strconv.Itoa(over) + " of " + strconv.Itoa(len(rows)) + " stopped."
	switch {
	case left == 1:
		text += " 1 has work that isn't committed."
	case left > 1:
		text += " " + strconv.Itoa(left) + " have work that isn't committed."
	case over == len(rows) && unsure == 0:
		text = "All " + strconv.Itoa(over) + " have stopped, with nothing left uncommitted."
		if over == 1 {
			text = "It has stopped, with nothing left uncommitted."
		}
	}
	if n := m.toFinish(); n == 1 {
		text += " 1 more is working."
	} else if n > 1 {
		text += " " + strconv.Itoa(n) + " more are working."
	}
	return text
}

// finishMissed says which sessions couldn't be asked, "" for none.
func (m *Model) finishMissed() string {
	if m.finish == nil || len(m.finish.Missed) == 0 {
		return ""
	}
	missed := m.finish.Missed
	if len(missed) == 1 {
		return "Couldn't ask " + cleanWhole(missed[0].Name) + ": " + cleanLine(missed[0].Why)
	}
	var names []string
	for _, s := range missed {
		names = append(names, cleanWhole(s.Name))
	}
	return "Couldn't ask " + strconv.Itoa(len(missed)) + ", as InOut can't safely type to them: " + strings.Join(names, ", ")
}

// finishTab is the tab r is about, if it's open.
func (m *Model) finishTab(r protocol.FinishRow) (protocol.TabInfo, bool) {
	if t, ok := m.tabInfo(r.Tab); ok {
		return t, true
	}
	if i := tabIndex(m.floats, r.Tab); i >= 0 {
		return m.floats[i], true
	}
	return protocol.TabInfo{}, false
}

// finishWhere is where r's session says it got to: the last note it left since
// it was asked, else what its record says it's doing. For one that couldn't be asked it's why.
func (m *Model) finishWhere(r protocol.FinishRow) string {
	if r.Cant != "" {
		return cleanLine(r.Cant)
	}
	t, ok := m.finishTab(r)
	if !ok {
		return ""
	}
	if n := len(t.AgentNotes); n > 0 && t.AgentNotesAt >= r.Asked {
		return cleanWhole(t.AgentNotes[n-1])
	}
	a := accountOf(t)
	if a.Now != "" && a.Old {
		return nowLabel(a, m.now()) + a.Now
	}
	return a.Now
}

// finishTop is the lines of the page above its rows.
const finishTop = 2

func (p *finishPage) room(m *Model) int { return max(m.slotRect(p).H-2-finishTop, 1) }

// tall is how many lines each session has: two, the second where it got to,
// while they all fit.
func (p *finishPage) tall(m *Model) int {
	if 2*len(m.finishRows()) <= p.room(m) {
		return 2
	}
	return 1
}

// at is the highlighted row, -1 with none.
func (p *finishPage) at(m *Model) int {
	rows := m.finishRows()
	i := slices.IndexFunc(rows, func(r protocol.FinishRow) bool { return r.Tab == p.sel })
	if i < 0 && len(rows) > 0 {
		i, p.sel = 0, rows[0].Tab
	}
	return i
}

func (p *finishPage) move(m *Model, by int) {
	if i := p.at(m); i >= 0 {
		rows := m.finishRows()
		p.sel = rows[max(min(i+by, len(rows)-1), 0)].Tab
	}
}

func (p *finishPage) Name() string { return "finish-up" }
func (p *finishPage) Dims() bool   { return false }

// Rect is the session panel, as Changes has it.
func (p *finishPage) Rect(m *Model, w, h Rect) Rect { return (&changesFloat{}).Rect(m, w, h) }
func (p *finishPage) Closed(*Model)                 {}
func (p *finishPage) Wheel(m *Model, delta int)     { p.move(m, delta) }

// open goes to the highlighted session.
func (p *finishPage) open(m *Model) tea.Cmd {
	i := p.at(m)
	if i < 0 {
		return nil
	}
	r := m.finishRows()[i]
	if _, ok := m.finishTab(r); !ok {
		m.notice = "That session has closed"
		return nil
	}
	return m.openSession(r.Tab)
}

func (p *finishPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"j": "down", "k": "up"}[key]; ok {
			key = arrow
		}
	}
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
		return true, p.open(m)
	case "c":
		if len(m.finishRows()) > 0 {
			m.askFinishUndo()
		}
	case "a":
		if m.toFinish() > 0 {
			m.send(protocol.Message{Type: protocol.TypeFinishUp})
		}
	default:
		return false, nil
	}
	return true, nil
}

func (p *finishPage) Hints(m *Model) []Hint {
	var out []Hint
	if len(m.finishRows()) > 0 {
		out = append(out, Hint{Key: "⏎", Label: "open", Press: "enter"}, Hint{Key: "c", Label: "let them carry on", Press: "c"})
	}
	if n := m.toFinish(); n > 0 {
		out = append(out, Hint{Key: "a", Label: "ask " + strconv.Itoa(n) + " more", Press: "a"})
	}
	return append(out, Hint{Key: m.dropMoves(), Label: "move"}, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// rowAt is the session at line y of the page, -1 for none.
func (p *finishPage) rowAt(m *Model, y int) int {
	line := y - 1 - finishTop
	if line < 0 || line >= p.room(m) {
		return -1
	}
	if i := p.top + line/p.tall(m); i < len(m.finishRows()) {
		return i
	}
	return -1
}

func (p *finishPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(p, e.X, e.Y) {
		return m.CloseFloat()
	}
	if i := p.rowAt(m, e.Y); i >= 0 {
		p.sel = m.finishRows()[i].Tab
		return p.open(m)
	}
	return nil
}

func (p *finishPage) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(p, x, y)
	}
	i := p.rowAt(m, y)
	if i < 0 {
		return hoverSpot{}
	}
	tall := p.tall(m)
	s := rowSpot(1, 1+finishTop+(i-p.top)*tall, m.slotRect(p).W-2)
	s.H = tall
	return s
}

func (p *finishPage) View(m *Model, w, h int) string {
	inner := max(w-2, 1)
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	body := []string{" " + text.Bold(true).Render(ansi.Truncate(m.finishHeadline(p.asked), inner-1, "…")),
		" " + lipgloss.NewStyle().Foreground(m.theme.Red).Render(ansi.Truncate(m.finishMissed(), inner-1, "…"))}
	rows, sel, tall := m.finishRows(), p.at(m), p.tall(m)
	fits := max(p.room(m)/tall, 1)
	if sel >= 0 {
		p.top = max(min(p.top, sel), sel-fits+1)
	}
	p.top = max(min(p.top, len(rows)-fits), 0)
	for i, r := range rows[p.top:min(p.top+fits, len(rows))] {
		body = append(body, m.finishLines(r, inner, tall, p.top+i == sel)...)
	}
	return m.frameBox("Global › Sessions asked to finish up and stop", pageCloseAt(w), w, h, strings.Join(body, "\n"), true)
}

// finishLines is r's lines, inner cells wide: its name with what it's doing at
// the right, and with room for two, where it got to.
func (m *Model) finishLines(r protocol.FinishRow, inner, tall int, selected bool) []string {
	base := lipgloss.NewStyle()
	if selected {
		base = base.Background(m.theme.Selected)
	}
	muted, text := base.Foreground(m.theme.Muted), base.Foreground(m.theme.Text)
	mark, says := finishSays(r, m.now())
	marked := map[string]lipgloss.Style{"✓": base.Foreground(m.theme.Done), "✗": base.Foreground(m.theme.Red),
		"◌": base.Foreground(m.theme.Working), "●": base.Foreground(m.theme.NeedsYou)}[mark]
	rest := muted // only what's to be looked at stands out
	if mark == "✗" || mark == "●" {
		rest = marked
	}
	name, project := cleanWhole(r.Name), r.Project
	if t, ok := m.finishTab(r); ok {
		name, project = cleanWhole(sessionName(m.projects, t)), t.ProjectID
	}
	where := "Top level"
	if project != "" {
		where = cleanWhole(m.projectName(project))
	}
	// The name keeps at least 12 cells of a narrow pane.
	says = ansi.Truncate(says, max(inner-4-12-2, 1), "…")
	nameW := max(inner-4-ansi.StringWidth(says)-2, 1)
	left := base.Render(" ") + marked.Render(mark) + base.Render(" ") + text.Bold(true).Render(nameAndProject(name, where, nameW, 6))
	lines := []string{fitStyled(left, inner-ansi.StringWidth(says)-1, base) + rest.Render(says) + base.Render(" ")}
	if tall > 1 {
		lines = append(lines, fitStyled(base.Render("   ")+muted.Render(ansi.Truncate(m.finishWhere(r), max(inner-4, 1), "…")), inner, base))
	}
	return lines
}
