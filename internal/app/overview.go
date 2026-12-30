package app

// This file is the overview: a full-screen page with a card for every session
// of every project. A card says what the session does and shows the last
// lines of its terminal. The order is taken as the page opens and then kept,
// and a card stays though its session stops matching the filter, so a card
// never moves from under the pointer until the filter changes. Only a closed
// session's card goes.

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
var overviewFilters = [...]string{"All", "Needs you", "Working", "Done"}

// overviewWorking is where the sessions at work are in overviewFilters.
const overviewWorking = 2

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
	held  []string // the cards since the filter was last changed
	sel   string   // the session highlighted
	at    int      // its place in cards(), for when its card goes
	picks overviewPicks
	done  finishedSessions
	// lent is that the top bar's working button set the filter, which goes
	// back to was as the page closes.
	lent bool
	was  int
}

func (m *Model) openOverview() tea.Cmd {
	p := &overviewPage{order: m.overviewOrder()}
	p.askClosed(m)
	p.askFinished(m, nil)
	return m.OpenFloat(p)
}

// sessionIDs is every session, main agents and the main harness included: as
// the columns list them, then those no list has, and the floats' shells that
// wait on the person. They're the ones the counts count, so a count and what a click on
// it shows agree.
func (m *Model) sessionIDs() []string {
	var out []string
	have := map[string]bool{}
	add := func(id string) {
		if !have[id] {
			have[id] = true
			out = append(out, id)
		}
	}
	for _, project := range append(barorder.ProjectRows(m.projects), "") {
		for _, r := range barorder.Rows(m.allTabs, m.projects, project) {
			if t, ok := m.tabInfo(r.Tab); ok && isSession(t.Kind) {
				add(t.ID)
			}
		}
	}
	for i := range m.allTabs {
		if t := &m.allTabs[i]; isSession(t.Kind) {
			add(t.ID)
		}
	}
	for _, id := range m.waitingOrder() {
		add(id)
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

// cards is the sessions on the page: those the filter has matched since it
// was last changed, in the page's order, the closed ones gone and later
// matches at the end.
func (p *overviewPage) cards(m *Model) []string {
	all := m.sessionIDs()
	for _, id := range all {
		if !slices.Contains(p.order, id) {
			p.order = append(p.order, id)
		}
	}
	waits := m.waitingOrder()
	for _, id := range p.order {
		t, ok := m.toastTab(id)
		if ok && !slices.Contains(p.held, id) && slices.Contains(all, id) && m.overviewShows(m.overviewFilter, t, waits) {
			p.held = append(p.held, id)
		}
	}
	var out []string
	for _, id := range p.held {
		// A float's shell that has stopped waiting is no longer in all, but
		// it's still open.
		if _, open := m.toastTab(id); open {
			out = append(out, id)
		}
	}
	return out
}

// overviewShows reports whether t is under a filter, waits being the tabs
// waiting on the person. One can be at work, or have finished, and wait too:
// it's under both. A float's shell is only ever here for waiting: no count of
// the sessions at work has it.
func (m *Model) overviewShows(filter int, t protocol.TabInfo, waits []string) bool {
	switch overviewFilters[filter] {
	case "Needs you":
		return slices.Contains(waits, t.ID)
	case "Working":
		return t.State == "working" && m.isTab(t.ID)
	case "Done":
		return t.State == "done" && m.isTab(t.ID)
	}
	return true
}

func (p *overviewPage) Name() string                       { return "overview" }
func (p *overviewPage) Dims() bool                         { return false }
func (p *overviewPage) Rect(_ *Model, window, _ Rect) Rect { return pageRect(window) }

// Closed puts back the filter the working button borrowed.
func (p *overviewPage) Closed(m *Model) {
	if p.lent {
		m.overviewFilter = p.was
	}
}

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
	return max((m.slotRect(p).H-2-overviewHead-p.pickHeight(m))/cardHeight, 1) * p.columns(m)
}

// index is the highlighted card's place in cards: its session's, or, with
// that closed, the one now where it was.
func (p *overviewPage) index(cards []string) int {
	if i := slices.Index(cards, p.sel); i >= 0 {
		p.at = i
		return i
	}
	p.at = max(min(p.at, len(cards)-1), 0)
	p.sel = ""
	if len(cards) > 0 {
		p.sel = cards[p.at]
	}
	return p.at
}

// visible is the cards on the page the highlighted one is on.
func (p *overviewPage) visible(m *Model) []string {
	cards := p.cards(m)
	per := p.perPage(m)
	from := p.index(cards) / per * per
	return cards[from:min(from+per, len(cards))]
}

// selected is the highlighted card's session.
func (p *overviewPage) selected(m *Model) string {
	p.index(p.cards(m))
	return p.sel
}

func (p *overviewPage) snapshotTabs(m *Model) []string { return p.visible(m) }

func (p *overviewPage) move(m *Model, by int) {
	cards := p.cards(m)
	p.picks.list = pickNone
	if len(cards) > 0 {
		p.at = max(min(p.index(cards)+by, len(cards)-1), 0)
		p.sel = cards[p.at]
	}
}

// filter is a filter picked on the page, which later openings keep.
func (p *overviewPage) filter(m *Model, to int) {
	p.lent = false
	p.show(m, to)
}

// lend shows the sessions at work for as long as the page is up.
func (p *overviewPage) lend(m *Model) {
	if !p.lent {
		p.lent, p.was = true, m.overviewFilter
	}
	p.show(m, overviewWorking)
}

func (p *overviewPage) show(m *Model, to int) {
	was := p.selected(m)
	m.overviewFilter = (to + len(overviewFilters)) % len(overviewFilters)
	p.held, p.sel, p.at = nil, was, 0
}

func (p *overviewPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"h": "left", "j": "down", "k": "up", "l": "right"}[key]; ok {
			key = arrow
		}
	}
	if took, cmd := p.pickKey(m, key); took {
		return true, cmd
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
	case "x":
		return true, p.openFinished(m)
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

func (p *overviewPage) Hints(m *Model) []Hint {
	if list, _ := p.picked(m); list != pickNone {
		return p.listHints(m, list)
	}
	var hints []Hint
	if p.selected(m) != "" {
		hints = []Hint{{Key: "⏎", Label: "open", Press: "enter"}, {Key: "space", Label: "peek", Press: "space"}}
	}
	hints = append(hints, Hint{Key: "f/F", Label: "next, previous filter", Press: "f"})
	if len(p.cards(m)) > p.perPage(m) {
		hints = append(hints, Hint{Key: "pgdn", Label: "next page", Press: "pgdown"})
	}
	move := "arrows"
	if m.set.Vim {
		move = "hjkl"
	}
	hints = append(append(hints, p.pickHints(m)...), p.finishedHints(m)...)
	if p.selected(m) != "" {
		hints = append(hints, Hint{Key: move, Label: "move"})
	}
	return append(hints, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// filterNames is what each filter's button says: its name, and how many
// sessions it has.
func (m *Model) filterNames() (out [len(overviewFilters)]string) {
	for i, n := range m.overviewCounts() {
		out[i] = overviewFilters[i] + " " + strconv.Itoa(n)
	}
	return out
}

// overviewCounts is how many cards each filter shows.
func (m *Model) overviewCounts() (out [len(overviewFilters)]int) {
	waits := m.waitingOrder()
	for _, id := range m.sessionIDs() {
		t, ok := m.toastTab(id)
		for i := range out {
			if ok && m.overviewShows(i, t, waits) {
				out[i]++
			}
		}
	}
	return out
}

// filterSpans is where each filter's button is in the page's first row,
// inside the border: only as much of it as the page number leaves room for.
func (p *overviewPage) filterSpans(m *Model) (out [len(overviewFilters)]struct{ from, to int }) {
	at, room := 1, m.slotRect(p).W-2-len(p.pageNumber(m))
	for i, name := range m.filterNames() {
		out[i].from, out[i].to = min(at, room), min(at+len(name)+2, room)
		at += len(name) + 3
	}
	return out
}

func (p *overviewPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(p, e.X, e.Y) {
		return m.CloseFloat()
	}
	x, y := e.X-1, e.Y-1
	if y == 0 {
		for i, s := range p.filterSpans(m) {
			if x >= s.from && x < s.to {
				p.filter(m, i)
			}
		}
		return nil
	}
	if y == 1 && p.finishedLine(m) != "" {
		return p.openFinished(m)
	}
	i, ok := p.cardAt(m, e.X, e.Y)
	if !ok {
		return p.pickClick(m, e.X, e.Y)
	}
	p.picks.list = pickNone
	shown := p.visible(m)
	if p.onPeek(m, i, e.X, e.Y) {
		p.sel = shown[i]
		return m.openPeek(p.cards(m), shown[i])
	}
	if shown[i] == p.selected(m) {
		return m.openSession(shown[i])
	}
	p.sel = shown[i]
	return nil
}

// cardRect is where card i of the page is, from the page's top left.
func (p *overviewPage) cardRect(m *Model, i int) Rect {
	cols := p.columns(m)
	w := (m.slotRect(p).W - 2) / cols
	return Rect{X: 1 + i%cols*w, Y: 1 + overviewHead + i/cols*cardHeight, W: w, H: cardHeight}
}

// peekButton is at the right of a card's last row: a click on it shows the
// session without leaving the page, as space does.
const peekButton = " Peek "

// peekRect is where card i's button is.
func (p *overviewPage) peekRect(m *Model, i int) Rect {
	r, w := p.cardRect(m, i), len(peekButton)
	return Rect{X: r.X + r.W - 2 - w, Y: r.Y + r.H - 2, W: w, H: 1}
}

func (p *overviewPage) onPeek(m *Model, i, x, y int) bool { return within(p.peekRect(m, i), x, y) }

// cardAt is which of the page's cards is at x, y of the page.
func (p *overviewPage) cardAt(m *Model, x, y int) (int, bool) {
	x, y = x-1, y-1
	cols := p.columns(m)
	cardW := (m.slotRect(p).W - 2) / cols
	row, col := (y-overviewHead)/cardHeight, x/max(cardW, 1)
	i := row*cols + col
	return i, y >= overviewHead && x >= 0 && col < cols && i < len(p.visible(m))
}

func (p *overviewPage) Wheel(m *Model, delta int) {
	if delta > 0 {
		p.move(m, p.perPage(m))
	} else {
		p.move(m, -p.perPage(m))
	}
}

// pageNumber is "1 / 2 ", at the right of the page's first row.
func (p *overviewPage) pageNumber(m *Model) string {
	cards, per := p.cards(m), p.perPage(m)
	return strconv.Itoa(p.index(cards)/per+1) + " / " + strconv.Itoa(max((len(cards)+per-1)/per, 1)) + " "
}

func (p *overviewPage) View(m *Model, w, h int) string {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	var head strings.Builder
	head.WriteString(" ")
	for i, name := range m.filterNames() {
		head.WriteString(m.chip(name, i == m.overviewFilter) + " ")
	}
	cards, shown := p.cards(m), p.visible(m)
	cols, pages := p.columns(m), p.pageNumber(m)
	inner := max(w-2, 1)
	top := fitStyled(head.String(), max(inner-ansi.StringWidth(pages), 0), lipgloss.NewStyle()) + muted.Render(pages)
	body := []string{top, p.finishedLine(m)}
	if len(cards) == 0 {
		body = append(body, muted.Render(" "+map[string]string{"All": "No sessions", "Needs you": "Nothing needs you", "Working": "Nothing is working", "Done": "Nothing is done"}[overviewFilters[m.overviewFilter]]))
	}
	cardW := inner / cols
	list, _ := p.picked(m)
	for from := 0; from < len(shown); from += cols {
		var row []string
		for _, id := range shown[from:min(from+cols, len(shown))] {
			row = append(row, p.card(m, id, cardW, list == pickNone && id == p.selected(m)))
		}
		body = append(body, strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, row...), "\n")...)
	}
	body = p.withPicks(m, body, h-2)
	return m.frameBox("Global › Overview", pageCloseAt(w), w, h, m.spin(strings.Join(body, "\n")), true)
}

// card is session id's card w cells wide, its border blue when highlighted.
func (p *overviewPage) card(m *Model, id string, w int, selected bool) string {
	t, _ := m.toastTab(id)
	inner := max(w-4, 1)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	now := m.now()
	project := "Top level"
	if t.ProjectID != "" {
		project = cleanWhole(m.projectName(t.ProjectID))
	}
	title := project + " · " + cleanWhole(sessionName(m.projects, t))
	if id == m.focused {
		title = "▎" + title
	}
	a := accountOf(t)
	what := underState(t, inner)
	if what == "" {
		what = m.accountWords(t)
	}
	body := []string{" " + stateLine(m.theme, sessionFacts{Tab: t, Now: now}).fit(inner).render()}
	says := 2
	if about, _ := m.projectAbout(t.ProjectID); about != "" && m.isHarness(t) && !t.NeedsAttention() {
		// A main agent's card is where the page says what its project is.
		body = append(body, " "+muted.Render(ansi.Truncate(about, inner, "…")))
		says = 1
	}
	ask := wrapTo(what, inner, says)
	for i := range says {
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
	body = append(body, m.cardFoot(foot, w-2))
	if t.NeedsAttention() {
		for i := range body {
			body[i] = onBackground(fit(body[i], w-2), m.theme.Waits)
		}
	}
	return m.frameBox(title, "", w, cardHeight, strings.Join(body, "\n"), selected)
}

// cardFoot is a card's last row, w cells wide: its branch and context on a
// strip of their own, and its peek button.
func (m *Model) cardFoot(text string, w int) string {
	strip := lipgloss.NewStyle().Foreground(m.theme.Muted).Background(m.theme.Raised)
	button := lipgloss.NewStyle().Foreground(m.theme.Text).Background(m.theme.Button).Render(peekButton)
	room := max(w-len(peekButton)-1, 0)
	return fitStyled(strip.Render(" "+ansi.Truncate(text, max(room-2, 0), "…")), room, strip) + button + strip.Render(" ")
}

// chip is a button that's one of several to choose from, lit when it's the
// one chosen.
func (m *Model) chip(words string, on bool) string {
	if on {
		return m.button(words, "", m.theme.Focus, m.theme.Open, true)
	}
	return m.button(words, "", m.theme.Text, m.theme.Button, false)
}
