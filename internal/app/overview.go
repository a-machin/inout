package app

// This file is the overview: a full-screen page with a card for every session
// of every project. A card says what the session does and shows the last
// lines of its terminal. The order is taken as the page opens and then kept,
// so a card never moves from under the pointer.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/protocol"
)

// The overview's filters.
var overviewFilters = [...]string{"All", "Waiting", "Working", "Done"}

const (
	cardHeight = 11
	cardLines  = 4 // of the terminal's last lines on a card
	// The rows of the page above the cards, inside its border: the filters
	// and a blank one.
	overviewHead = 2
)

// overviewPage is the overview in the float slot.
type overviewPage struct {
	order []string // the sessions, as they were when it opened
	sel   int      // the card highlighted, in cards()
}

func (m *Model) openOverview() tea.Cmd {
	p := &overviewPage{order: m.overviewOrder()}
	return m.OpenFloat(p)
}

// sessionIDs is every session of every project, and of the top level.
func (m *Model) sessionIDs() []string {
	var out []string
	for _, project := range append(barorder.ProjectRows(m.projects), "") {
		for _, r := range barorder.Rows(m.allTabs, m.projects, project) {
			if t, ok := m.tabInfo(r.Tab); ok && isSession(t.Kind) && !m.isHarness(t) {
				out = append(out, t.ID)
			}
		}
	}
	return out
}

// overviewOrder is the open session, then the waiting ones, longest first,
// the recently visited, and the rest.
func (m *Model) overviewOrder() []string {
	all := m.sessionIDs()
	first := []string{m.focused}
	for _, s := range m.waitingSessions() {
		first = append(first, s.tab.ID)
	}
	first = append(first, m.recent...)
	var out []string
	for _, id := range append(first, all...) {
		if slices.Contains(all, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// cards is the sessions the filter leaves, in the page's order: the ones that
// have closed gone, and new ones at the end.
func (p *overviewPage) cards(m *Model) []string {
	all := m.sessionIDs()
	for _, id := range all {
		if !slices.Contains(p.order, id) {
			p.order = append(p.order, id)
		}
	}
	var out []string
	for _, id := range p.order {
		t, ok := m.tabInfo(id)
		if ok && slices.Contains(all, id) && overviewShows(m.overviewFilter, t) {
			out = append(out, id)
		}
	}
	return out
}

func overviewShows(filter int, t protocol.TabInfo) bool {
	switch overviewFilters[filter] {
	case "Waiting":
		return stateWord(t) == "waiting"
	case "Working":
		return stateWord(t) == "working"
	case "Done":
		return stateWord(t) == "done"
	}
	return true
}

func (p *overviewPage) Name() string                       { return "overview" }
func (p *overviewPage) Dims() bool                         { return false }
func (p *overviewPage) Rect(_ *Model, window, _ Rect) Rect { return pageRect(window) }
func (p *overviewPage) Closed(*Model)                      {}

// columns is how many cards go across.
func (p *overviewPage) columns(m *Model) int {
	switch w := m.slotRect(p).W; {
	case w < 60:
		return 1
	case w < 120:
		return 2
	}
	return 3
}

// perPage is how many cards a page holds.
func (p *overviewPage) perPage(m *Model) int {
	return max((m.slotRect(p).H-2-overviewHead)/cardHeight, 1) * p.columns(m)
}

// visible is the cards on the page the highlighted one is on.
func (p *overviewPage) visible(m *Model) []string {
	cards := p.cards(m)
	per := p.perPage(m)
	p.sel = max(min(p.sel, len(cards)-1), 0)
	from := p.sel / per * per
	return cards[from:min(from+per, len(cards))]
}

// selected is the highlighted card's session.
func (p *overviewPage) selected(m *Model) string {
	cards := p.cards(m)
	if len(cards) == 0 {
		return ""
	}
	return cards[max(min(p.sel, len(cards)-1), 0)]
}

func (p *overviewPage) snapshotTabs(m *Model) []string { return p.visible(m) }

func (p *overviewPage) move(m *Model, by int) {
	p.sel = max(min(p.sel+by, len(p.cards(m))-1), 0)
}

func (p *overviewPage) filter(m *Model, to int) {
	was := p.selected(m)
	m.overviewFilter = (to + len(overviewFilters)) % len(overviewFilters)
	p.sel = max(slices.Index(p.cards(m), was), 0)
}

func (p *overviewPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"h": "left", "j": "down", "k": "up", "l": "right"}[key]; ok {
			key = arrow
		}
	}
	switch key {
	case "esc", "q":
		return true, m.CloseFloat()
	case "left":
		p.move(m, -1)
	case "right":
		p.move(m, 1)
	case "up":
		p.move(m, -p.columns(m))
	case "down":
		p.move(m, p.columns(m))
	case "pgup":
		p.move(m, -p.perPage(m))
	case "pgdown":
		p.move(m, p.perPage(m))
	case "f":
		p.filter(m, m.overviewFilter+1)
	case "F":
		p.filter(m, m.overviewFilter-1)
	case "enter":
		if id := p.selected(m); id != "" {
			return true, m.openSession(id)
		}
	case "space":
		if id := p.selected(m); id != "" {
			return true, m.openPeek(p.cards(m), id)
		}
	default:
		return false, nil
	}
	return true, nil
}

func (p *overviewPage) Hints(*Model) []Hint {
	return []Hint{{Key: "⏎", Label: "open", Press: "enter"}, {Key: "space", Label: "peek", Press: "space"},
		{Key: "f", Label: "filter", Press: "f"}, {Key: "pgdn", Label: "more", Press: "pgdown"}, {Key: "esc", Label: "close", Press: "esc"}}
}

// filterSpans is where each filter's name is in the page's first row, inside
// the border.
func filterSpans() (out [len(overviewFilters)]struct{ from, to int }) {
	at := 1
	for i, name := range overviewFilters {
		out[i].from, out[i].to = at, at+len(name)+2
		at = out[i].to + 1
	}
	return out
}

func (p *overviewPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	x, y := e.X-1, e.Y-1
	if y == 0 {
		for i, s := range filterSpans() {
			if x >= s.from && x < s.to {
				p.filter(m, i)
			}
		}
		return nil
	}
	cols := p.columns(m)
	cardW := (m.slotRect(p).W - 2) / cols
	row, col := (y-overviewHead)/cardHeight, x/max(cardW, 1)
	shown := p.visible(m)
	i := row*cols + col
	if y < overviewHead || x < 0 || col >= cols || i < 0 || i >= len(shown) {
		return nil
	}
	if shown[i] == p.selected(m) {
		return m.openSession(shown[i])
	}
	p.sel = slices.Index(p.cards(m), shown[i])
	return nil
}

func (p *overviewPage) Wheel(m *Model, delta int) {
	if delta > 0 {
		p.move(m, p.perPage(m))
	} else {
		p.move(m, -p.perPage(m))
	}
}

func (p *overviewPage) View(m *Model, w, h int) string {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	var head strings.Builder
	head.WriteString(" ")
	for i, name := range overviewFilters {
		if i == m.overviewFilter {
			head.WriteString(lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true).Render("["+name+"]") + " ")
		} else {
			head.WriteString(muted.Render(" "+name+" ") + " ")
		}
	}
	cards, shown := p.cards(m), p.visible(m)
	per, cols := p.perPage(m), p.columns(m)
	pages := strconv.Itoa(p.sel/per+1) + " / " + strconv.Itoa(max((len(cards)+per-1)/per, 1)) + " "
	inner := max(w-2, 1)
	top := fitStyled(head.String(), max(inner-ansi.StringWidth(pages), 0), lipgloss.NewStyle()) + muted.Render(pages)
	body := []string{top, ""}
	if len(cards) == 0 {
		body = append(body, muted.Render(" No sessions"+map[bool]string{true: "", false: " that are " + strings.ToLower(overviewFilters[m.overviewFilter])}[m.overviewFilter == 0]))
	}
	cardW := inner / cols
	for from := 0; from < len(shown); from += cols {
		var row []string
		for _, id := range shown[from:min(from+cols, len(shown))] {
			row = append(row, p.card(m, id, cardW, id == p.selected(m)))
		}
		body = append(body, strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, row...), "\n")...)
	}
	return m.frameBox("Global › Overview", "", w, h, m.spin(strings.Join(body, "\n")), true)
}

// card is session id's card w cells wide, its border blue when highlighted.
func (p *overviewPage) card(m *Model, id string, w int, selected bool) string {
	t, _ := m.tabInfo(id)
	inner := max(w-4, 1)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	now := m.now()
	project := "Top level"
	if t.ProjectID != "" {
		project = cleanWhole(m.projectName(t.ProjectID))
	}
	title := project + " · " + cleanWhole(sessionName(t))
	if id == m.focused {
		title = "▎" + title
	}
	a := accountOf(t)
	what := cleanWhole(t.NeedsYou)
	if what == "" && a.Now != "" {
		what = nowLabel(a, now) + a.Now
	}
	if what == "" {
		what = a.Summary
	}
	body := []string{" " + stateLine(m.theme, sessionFacts{Tab: t, Now: now}).fit(inner).render()}
	ask := wrapTo(what, inner, 2)
	for i := range 2 {
		line := ""
		if i < len(ask) {
			line = " " + text.Render(ask[i])
		}
		body = append(body, line)
	}
	plan := ""
	if a.PlanTotal > 0 {
		plan = " " + text.Render(planBar(a.PlanDone, a.PlanTotal)) + muted.Render(" "+strconv.Itoa(a.PlanDone)+" of "+strconv.Itoa(a.PlanTotal))
	}
	body = append(body, plan)
	lines := m.snaps.lines[id]
	lines = lines[max(len(lines)-cardLines, 0):]
	for i := range cardLines {
		line := ""
		if i < len(lines) {
			line = " " + muted.Render(cut(lines[i], inner))
		}
		body = append(body, line)
	}
	foot := cleanWhole(t.Branch)
	if pc := contextPercent(t); pc > 0 {
		foot = strings.TrimPrefix(foot+"   ctx "+strconv.Itoa(pc)+"%", "   ")
	}
	body = append(body, " "+muted.Render(ansi.Truncate(foot, inner, "…")))
	return m.frameBox(title, "", w, cardHeight, strings.Join(body, "\n"), selected)
}
