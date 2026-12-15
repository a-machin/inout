package app

// This file is the command palette: a box over the tab area with a query
// line, then the projects, the sessions of every project and the actions,
// fuzzy matched on the query.

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// paletteMaxWidth is the widest the box gets, and paletteHeightPct the share
// of the tab area's height it may take.
const (
	paletteMaxWidth  = 100
	paletteHeightPct = 70
)

// tabNumberScore ranks a tab found by its number above any name match.
const tabNumberScore = 100000

// palKind is what a result row is, and so what entering it does.
type palKind int

const (
	palProject palKind = iota // a project: go into it
	palSession                // a session (a tab): open it
	palAction                 // an action: run it
	palTyped                  // a plugin command offered with what was typed
	palHarness                // open a project's harness
	palForum                  // open a project's forum
)

// The groups the rows are listed in, each under its heading.
const (
	paletteProjects = iota
	paletteSessions
	paletteActions
	paletteGroups
)

// paletteHeadings are the groups' headings.
var paletteHeadings = [paletteGroups]string{"PROJECTS", "SESSIONS", "ACTIONS"}

// palette is the open palette's state.
type palette struct {
	input *Input
	colon bool // opened with : in vim mode, so the prompt is :
	// command is set when it was opened with the : key (vim or not): only then
	// is the text after an action's name its argument.
	command bool
	sel     int // the highlighted result
	top     int // the first visible line of the list

	// insertNav moves for the always-keys only (letters go to the query);
	// normalNav is vim's moves, used while the query is in normal mode.
	insertNav, normalNav *keys.Nav
}

// palItem is one result row.
type palItem struct {
	kind    palKind
	project string // the project a project, harness or forum row is for
	tabID   string // the session's tab, for a session row
	action  keys.Action
	label   string
	right   string // the state for a project or session, the key for an action
	// mark is how right is coloured, for a project's or session's state;
	// nil for the dim text of a key.
	mark  *lipgloss.Style
	arg   string // what was typed after the action's name, or a typed row's whole query
	score int
}

// group is the heading the row is listed under.
func (it palItem) group() int {
	switch it.kind {
	case palProject:
		return paletteProjects
	case palSession:
		return paletteSessions
	}
	return paletteActions
}

// typedKey runs the first typed row from anywhere in the palette.
const typedKey = "ctrl+s"

// takesArgument is the actions that use the text after their name.
var takesArgument = map[keys.Action]bool{keys.RenameTab: true}

func (m *Model) openPalette(viaColon bool) tea.Cmd {
	m.mode, m.popupShown = modePalette, false
	m.palette = &palette{
		input: NewInput("", m.set.Vim), colon: viaColon && m.set.Vim, command: viaColon,
		insertNav: keys.NewNav(false), normalNav: keys.NewNav(true),
	}
	m.palette.sel = m.paletteBest(m.paletteResults())
	m.startEaseIn()
	return nil
}

func (m *Model) closePalette() {
	m.mode, m.palette = modeTab, nil
}

// harnessOpener is what 1F's window has: opening any project's harness, not
// only the window's own.
type harnessOpener interface {
	OpenHarness(project string) tea.Cmd
}

// otherHarness is the way to open another project's harness, or nil while
// the window can't. It becomes a plain m.OpenHarness when 1F merges.
func (m *Model) otherHarness() func(project string) tea.Cmd {
	if o, ok := any(m).(harnessOpener); ok {
		return o.OpenHarness
	}
	return nil
}

// paletteResults is the rows to show for the query: the projects, the
// sessions, then the actions, each best match first.
func (m *Model) paletteResults() []palItem {
	return m.paletteResultsWith(m.otherHarness() != nil)
}

// paletteResultsWith is paletteResults, told whether another project's
// harness can be opened: its row only shows when it can.
func (m *Model) paletteResultsWith(otherHarness bool) []palItem {
	if m.palette == nil {
		return nil
	}
	q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.palette.input.Value()), ":"))
	if first, rest, ok := strings.Cut(q, " "); ok && m.palette.command {
		if rest = strings.TrimSpace(rest); rest != "" {
			var out []palItem
			for _, a := range keys.All() {
				if !takesArgument[a] || !strings.HasPrefix(strings.ToLower(a.Label()), strings.ToLower(first)) {
					continue
				}
				if s := fuzzy(first, a.Label()); s >= 0 {
					out = append(out, palItem{kind: palAction, action: a, label: a.Label(), right: rest, arg: rest, score: s})
				}
			}
			if len(out) > 0 {
				sortByScore(out)
				return out
			}
		}
	}
	projects := m.paletteProjects(q)
	sessions := m.paletteSessions(q)
	var actions []palItem
	actions = append(actions, m.paletteProjectActions(q, projects, otherHarness)...)
	var others []palItem
	for _, a := range keys.All() {
		if a.TabNumber() > 0 {
			continue // the session group opens any session
		}
		if a == keys.FocusPanel && m.panelWidth() == 0 {
			continue // nothing docked to focus
		}
		if a == keys.PinCopied && m.lastCopy == nil {
			continue // no mouse copy to pin
		}
		if s := fuzzy(q, a.Label()); s >= 0 {
			others = append(others, palItem{kind: palAction, action: a, label: a.Label(),
				right: m.keymap.KeyFor(a), score: s})
		}
	}
	others = append(others, m.pluginPaletteItems(q)...)
	sortByScore(others)
	actions = append(actions, others...)
	// The typed rows come last whatever else matches, as a button would.
	return append(append(append(projects, sessions...), actions...), m.typedPaletteItems(q)...)
}

// ---- projects and sessions ----

// squash is s in lower case with only its letters and digits, so "SD-616"
// and "sd616" are the same.
func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// looseMatch is how well query matches text. tight is when the query is in
// the text whole (ignoring case, spaces and dashes); the rest is scattered
// letters, which only count when nothing in the group matches tight.
func looseMatch(query, text string) (score int, tight bool) {
	if query == "" {
		return 0, true
	}
	if s := fuzzy(query, text); s >= 0 && strings.Contains(strings.ToLower(text), strings.ToLower(query)) {
		return s, true
	}
	if at := strings.Index(squash(text), squash(query)); squash(query) != "" && at >= 0 {
		score = 950 - at*10
		if at == 0 {
			score += 200
		}
		return score, true
	}
	return fuzzy(query, text), false
}

// bestMatch is the best of looseMatch over texts; a tight match anywhere
// makes it tight.
func bestMatch(query string, texts ...string) (score int, tight bool) {
	score = -1
	for _, t := range texts {
		s, tt := looseMatch(query, t)
		if tt && !tight || tt == tight && s > score {
			score, tight = s, tt
		}
	}
	return score, tight
}

// onlyTight leaves out the rows that matched loose when some matched tight,
// so scattered letters never bury the real matches.
func onlyTight(items []palItem, tight []bool) []palItem {
	if !slices.Contains(tight, true) {
		return items
	}
	var out []palItem
	for i, it := range items {
		if tight[i] {
			out = append(out, it)
		}
	}
	return out
}

// projectShort is the short name of a project: its ticket, else its name.
func projectShort(p protocol.ProjectInfo) string {
	if p.Ticket != "" {
		return p.Ticket
	}
	return cleanLine(p.Name)
}

// projectTitle is a project's name with its ticket in front, unless the
// name has it already.
func projectTitle(p protocol.ProjectInfo) string {
	name := cleanLine(p.Name)
	if p.Ticket == "" || strings.Contains(strings.ToLower(name), strings.ToLower(p.Ticket)) {
		return name
	}
	return p.Ticket + " " + name
}

// paletteProjects are the project rows for q, in column 1's order or best
// match first.
func (m *Model) paletteProjects(q string) []palItem {
	var items []palItem
	var tight []bool
	for _, id := range barorder.ProjectRows(m.projects) {
		i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == id })
		p := m.projects[i]
		s, tt := bestMatch(q, p.Name, p.Ticket)
		if s < 0 {
			continue
		}
		label := projectTitle(p)
		if p.Repo != "" {
			label += " · " + filepath.Base(p.Repo)
		}
		mark, style := m.projectMark(p)
		it := palItem{kind: palProject, project: p.ID, label: label, right: mark, score: s}
		if mark != "" {
			it.mark = &style
		}
		items, tight = append(items, it), append(tight, tt)
	}
	items = onlyTight(items, tight)
	sortByScore(items)
	return items
}

// notSession reports whether tab t is something else than a session: the
// forum, a board, a main agent, a harness, or a float, space or panel.
func notSession(t protocol.TabInfo) bool {
	return t.Kind == "forum" || t.Kind == "board" || t.Key == "main" || t.Role == "harness" ||
		t.FloatOf != "" || t.Space != "" || t.PanelOf != ""
}

// paletteSessions are the session rows for q: every session of every project
// (not the forum, main agent or harness), the window's project first, then
// column 1's order, then the top level's. A session matches on its name,
// key or its project's name or ticket.
func (m *Model) paletteSessions(q string) []palItem {
	number := -1
	if n, err := strconv.Atoi(q); err == nil && n >= 1 && strings.Trim(q, "0123456789") == "" {
		number = n
	}
	order := []string{m.project}
	for _, id := range barorder.ProjectRows(m.projects) {
		if id != m.project {
			order = append(order, id)
		}
	}
	if m.project != "" {
		order = append(order, "")
	}
	now := m.now()
	var items []palItem
	var tight []bool
	for _, project := range order {
		pname, ptexts := "Top level", []string(nil)
		if i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == project }); project != "" && i >= 0 {
			p := m.projects[i]
			pname, ptexts = projectShort(p), []string{p.Name, p.Ticket}
		}
		for _, r := range barorder.Rows(m.allTabs, m.projects, project) {
			t, ok := m.tabInfo(r.Tab)
			if !ok || notSession(t) {
				continue
			}
			s, tt := bestMatch(q, t.Name, t.Title, t.Key)
			if ps, ptt := bestMatch(q, ptexts...); ps >= 0 && (ptt && !tt || ptt == tt && ps-300 > s) {
				s, tt = ps-300, ptt // its project's name ranks below its own
			}
			if project == m.project && number > 0 && m.tabNumber(t.ID) == number {
				s, tt = max(s, tabNumberScore), true
			}
			if s < 0 {
				continue
			}
			name := cleanLine(t.Name)
			if t.Title != "" {
				name = cleanLine(t.Title)
			}
			if t.Key != "" && !strings.Contains(name, t.Key) {
				name += " " + t.Key
			}
			mark, style := m.stateMark(t, now)
			it := palItem{kind: palSession, project: project, tabID: t.ID, label: name + " · " + pname, right: mark, score: s}
			if mark != "" {
				it.mark = &style
			}
			items, tight = append(items, it), append(tight, tt)
		}
	}
	items = onlyTight(items, tight)
	sortByScore(items)
	return items
}

// paletteProjectActions are "Open P's harness" and "Open P's forum" for each
// project in projects (the project rows found) and for each project whose
// row's own words match. The harness row has the harness key only for the
// window's project; another project's shows when it can be opened.
func (m *Model) paletteProjectActions(q string, projects []palItem, otherHarness bool) []palItem {
	found := map[string]bool{}
	for _, it := range projects {
		found[it.project] = true
	}
	var items []palItem
	var tight []bool
	for _, id := range barorder.ProjectRows(m.projects) {
		i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == id })
		p := m.projects[i]
		short := projectShort(p)
		add := func(it palItem) {
			s, tt := bestMatch(q, it.label)
			if !tt && !found[id] {
				return
			}
			it.score = max(s, 0)
			items, tight = append(items, it), append(tight, tt || found[id])
		}
		if p.Main != "" && (id == m.project || otherHarness) {
			right := ""
			if id == m.project {
				right = shortKey(m.keymap.KeyFor(keys.Harness))
			}
			add(palItem{kind: palHarness, project: id, label: "Open " + short + "'s harness", right: right})
		}
		add(palItem{kind: palForum, project: id, label: "Open " + short + "'s forum", right: shortKey(m.keymap.KeyFor(keys.Forum))})
	}
	items = onlyTight(items, tight)
	return items
}

// stateMark is the state at the right of a session's row and the colour it
// has: ✦ purple when it flagged you, ● purple when it needs you, ◌ amber
// with the time it has worked while it does, ✓ green once done, nothing
// otherwise. The style holds only the foreground.
func (m *Model) stateMark(t protocol.TabInfo, now time.Time) (string, lipgloss.Style) {
	th := m.theme
	switch {
	case t.Look != "":
		return "✦", lipgloss.NewStyle().Foreground(th.NeedsYou)
	case t.State == "needs_you" || t.NeedsYou != "":
		return "●", lipgloss.NewStyle().Foreground(th.NeedsYou)
	case t.State == "working":
		return "◌" + workingFor(now.Sub(time.Unix(t.Since, 0))), lipgloss.NewStyle().Foreground(th.Working)
	case t.State == "done":
		return "✓", lipgloss.NewStyle().Foreground(th.Done)
	}
	return "", lipgloss.NewStyle()
}

// projectMark is the state at the right of a project's row, from 0B's
// counts: ●n purple when some session needs you, else ✦n purple for the
// ones that flagged you, else ◌n amber for the working, else ✓ green when
// all are done, else nothing.
func (m *Model) projectMark(p protocol.ProjectInfo) (string, lipgloss.Style) {
	th := m.theme
	switch {
	case p.NeedsYou > 0:
		return "●" + strconv.Itoa(p.NeedsYou), lipgloss.NewStyle().Foreground(th.NeedsYou)
	case p.Flagged > 0:
		return "✦" + strconv.Itoa(p.Flagged), lipgloss.NewStyle().Foreground(th.NeedsYou)
	case p.Working > 0:
		return "◌" + strconv.Itoa(p.Working), lipgloss.NewStyle().Foreground(th.Working)
	case p.Done > 0:
		return "✓", lipgloss.NewStyle().Foreground(th.Done)
	}
	return "", lipgloss.NewStyle()
}

func sortByScore(items []palItem) {
	slices.SortStableFunc(items, func(a, b palItem) int { return b.score - a.score })
}

// paletteBest is the row to highlight: the best score, the earliest row (so
// a tab) winning a tie.
func (m *Model) paletteBest(res []palItem) int {
	best := 0
	for i, it := range res {
		if it.score > res[best].score {
			best = i
		}
	}
	return best
}

// fuzzy scores text against query, or -1 when it doesn't match. The query's
// letters must appear in order, in any case; a run inside one word, an early
// start and a match at the start of a word score higher.
func fuzzy(query, text string) int {
	if query == "" {
		return 0
	}
	q, t := []rune(strings.ToLower(query)), []rune(strings.ToLower(text))
	if at := strings.Index(string(t), string(q)); at >= 0 {
		score := 1000 - len([]rune(string(t)[:at]))*10
		if at == 0 {
			score += 200
		}
		return score
	}
	score, ti, last := 0, 0, -2
	for _, r := range q {
		for ti < len(t) && t[ti] != r {
			ti++
		}
		if ti >= len(t) {
			return -1
		}
		switch {
		case ti == last+1:
			score += 8
		case ti == 0 || !unicode.IsLetter(t[ti-1]) && !unicode.IsDigit(t[ti-1]):
			score += 6
		default:
			score++
		}
		last = ti
		ti++
	}
	return score - len(t)/8
}

// paletteKey handles a key while the palette is open.
func (m *Model) paletteKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.palette
	k := msg.String()
	before := p.input.Value()
	res := m.paletteResults()
	switch {
	case k == "tab":
		m.paletteSection(res, 1)
	case k == "shift+tab":
		m.paletteSection(res, -1)
	case k == "ctrl+j":
		m.paletteMove(res, keys.Down)
	case k == "ctrl+k":
		m.paletteMove(res, keys.Up)
	case k == typedKey:
		if at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palTyped }); at >= 0 {
			p.sel = at
			return m.paletteAccept(res)
		}
	default:
		if move, handled := m.paletteNav(k); handled {
			if move != 0 {
				m.paletteMove(res, move)
			}
			break
		}
		switch p.input.Feed(k, msg.Text) {
		case Accepted:
			return m.paletteAccept(res)
		case Cancelled:
			m.closePalette()
			return nil
		}
	}
	if p.input.Value() != before {
		p.sel = m.paletteBest(m.paletteResults())
	}
	return nil
}

// paletteNav turns k into a move of the results. handled is true when k was
// a move key (even one still waiting for its second key); the query gets
// every other key. Letters move the results only while a vim query is in
// normal mode.
func (m *Model) paletteNav(k string) (move keys.Move, handled bool) {
	p := m.palette
	if k == "enter" || k == "esc" || k == "left" || k == "right" {
		return 0, false // the query's own: left and right move its caret
	}
	nav := p.insertNav
	if m.set.Vim && p.input.Normal() {
		if p.input.Pending() {
			return 0, false
		}
		nav = p.normalNav
		switch k {
		case "j", "k", "G", "g", "ctrl+d", "ctrl+u":
		default:
			if !nav.Pending() {
				if _, _, ok := p.insertNav.Feed(k); !ok {
					return 0, false
				}
			}
		}
	} else {
		p.normalNav.Reset()
	}
	if mv, _, ok := nav.Feed(k); ok {
		return mv, true
	}
	return 0, nav.Pending()
}

func (m *Model) paletteMove(res []palItem, move keys.Move) {
	p := m.palette
	page := max(m.paletteRows()/2, 1)
	switch move {
	case keys.Up:
		p.sel--
	case keys.Down:
		p.sel++
	case keys.HalfPageUp:
		p.sel -= page
	case keys.HalfPageDown:
		p.sel += page
	case keys.Top:
		p.sel = 0
	case keys.Bottom:
		p.sel = len(res) - 1
	}
	p.sel = max(min(p.sel, len(res)-1), 0)
}

// paletteSection jumps to the first row of the next (or previous) group
// that has rows, wrapping round.
func (m *Model) paletteSection(res []palItem, step int) {
	p := m.palette
	if len(res) == 0 {
		return
	}
	cur := res[min(p.sel, len(res)-1)].group()
	for range paletteGroups {
		cur = (cur + step + paletteGroups) % paletteGroups
		if at := slices.IndexFunc(res, func(it palItem) bool { return it.group() == cur }); at >= 0 {
			p.sel = at
			return
		}
	}
}

// paletteAccept goes to the highlighted project or session, opens its
// harness or forum, or runs the highlighted action, as its key would.
func (m *Model) paletteAccept(res []palItem) tea.Cmd {
	sel := m.palette.sel
	m.closePalette()
	if sel < 0 || sel >= len(res) {
		return nil
	}
	it := res[sel]
	switch it.kind {
	case palProject:
		cmd := m.SelectProject(it.project)
		m.Focus(BlockList)
		return cmd
	case palSession:
		if !m.isTab(it.tabID) {
			return nil
		}
		cmd := m.SelectTab(it.tabID)
		m.Focus(BlockTerminal)
		return cmd
	case palHarness:
		if it.project == m.project {
			return m.do(keys.Harness)
		}
		if open := m.otherHarness(); open != nil {
			return open(it.project)
		}
	case palForum:
		m.goToForumOf(it.project)
	case palTyped:
		m.runPluginTyped(string(it.action), it.arg)
	default:
		if it.arg != "" && it.action == keys.RenameTab {
			if m.focused != "" {
				m.send(protocol.Message{Type: protocol.TypeRename, Tab: m.focused, Name: it.arg})
			}
			return nil
		}
		return m.do(it.action)
	}
	return nil
}

// repoName is the repo shown for a tab: the base name of the root the
// server worked out, or nothing before it has.
func repoName(t protocol.TabInfo) string {
	if t.Repo == "" {
		return ""
	}
	return filepath.Base(t.Repo)
}

// ---- drawing ----

// paletteRect is where the box goes: centred over the tab area.
func (m *Model) paletteRect() (x, y, w, h int) {
	tabW, tabH := m.tabArea()
	w = min(paletteMaxWidth, tabW)
	h = min(max(tabH*paletteHeightPct/100, 3), tabH)
	ox, oy := m.tabOrigin()
	return ox + (tabW-w)/2, oy + (tabH-h)/2, w, h
}

// paletteRows is how many lines of results the box has.
func (m *Model) paletteRows() int {
	_, _, _, h := m.paletteRect()
	return max(h-3, 1) // the border and the query line
}

type palLine struct {
	header string // a section's title, or "" for a result
	item   int
}

// paletteLines is the list as drawn: a title above each section that has rows.
func paletteLines(res []palItem) []palLine {
	var out []palLine
	for i, it := range res {
		if i == 0 || res[i-1].group() != it.group() {
			out = append(out, palLine{header: paletteHeadings[it.group()], item: -1})
		}
		out = append(out, palLine{item: i})
	}
	return out
}

// scrollPalette keeps the highlighted row in view.
func (m *Model) scrollPalette() {
	p := m.palette
	if p == nil {
		return
	}
	res := m.paletteResults()
	p.sel = max(min(p.sel, len(res)-1), 0)
	lines := paletteLines(res)
	at := slices.IndexFunc(lines, func(l palLine) bool { return l.item == p.sel })
	if at < 0 {
		p.top = 0
		return
	}
	if at > 0 && lines[at-1].header != "" {
		at-- // keep the section's title with its first row
	}
	rows := m.paletteRows()
	if at < p.top {
		p.top = at
	}
	sel := at
	if lines[at].header != "" {
		sel++
	}
	if sel >= p.top+rows {
		p.top = sel - rows + 1
	}
	p.top = max(min(p.top, len(lines)-rows), 0)
}

// paletteBox draws the box.
func (m *Model) paletteBox() string {
	p := m.palette
	t := m.theme
	_, _, w, h := m.paletteRect()
	inner := max(w-4, 1)
	base := lipgloss.NewStyle().Background(t.Raised)
	text, muted := base.Foreground(t.Text), base.Foreground(t.Muted)
	accent, title := base.Foreground(t.Accent), base.Foreground(t.Accent).Bold(true)
	pad := func(s string, width int) string {
		return s + base.Render(strings.Repeat(" ", max(width-ansi.StringWidth(s), 0)))
	}
	wrap := func(s string) string { return base.Render(" ") + pad(s, inner) + base.Render(" ") }

	prompt := "❯"
	if p.colon {
		prompt = ":"
	}
	room := max(inner-ansi.StringWidth(prompt)-1, 1)
	_, shown := m.paletteQueryView(room)
	query := title.Render(prompt) + base.Render(" ") + text.Render(shown)
	if p.input.Normal() && m.set.Vim {
		if tag := muted.Render("normal"); ansi.StringWidth(query)+ansi.StringWidth(tag)+1 <= inner {
			query = pad(query, inner-ansi.StringWidth(tag)) + tag
		}
	}
	rows := []string{wrap(query)}

	res := m.paletteResults()
	lines := paletteLines(res)
	for i := p.top; i < len(lines) && len(rows) < h-2; i++ {
		l := lines[i]
		if l.header != "" {
			rows = append(rows, wrap(muted.Render(strings.ToUpper(l.header))))
			continue
		}
		it := res[l.item]
		leftStyle, rightStyle, gap := text, muted, base
		if l.item == p.sel {
			bg := lipgloss.NewStyle().Background(t.Highlight)
			leftStyle, rightStyle, gap = bg.Foreground(t.Text).Bold(true), bg.Foreground(t.Muted), bg
			if it.group() == paletteActions {
				rightStyle = bg.Foreground(t.Accent)
			}
		} else if it.group() == paletteActions {
			rightStyle = accent
		}
		if it.mark != nil {
			rightStyle = it.mark.Background(rightStyle.GetBackground())
		}
		right := ansi.Truncate(it.right, inner/2, "…")
		left := ansi.Truncate(it.label, max(inner-ansi.StringWidth(right)-1, 1), "…")
		mid := max(inner-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
		row := leftStyle.Render(left) + gap.Render(strings.Repeat(" ", mid)) + rightStyle.Render(right)
		rows = append(rows, gap.Render(" ")+row+gap.Render(" "))
	}
	if len(res) == 0 && len(rows) < h-2 {
		rows = append(rows, wrap(muted.Render("No matches")))
	}
	for len(rows) < h-2 {
		rows = append(rows, wrap(""))
	}
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(t.Accent).BorderBackground(t.Raised).Render(strings.Join(rows, "\n"))
}

// paletteQueryView is the part of the query that fits in room cells, and
// where the cursor is in it.
func (m *Model) paletteQueryView(room int) (cursor int, shown string) {
	in := m.palette.input
	runes := []rune(in.Value())
	before := ansi.StringWidth(string(runes[:min(in.Cursor(), len(runes))]))
	offset := max(before-(room-1), 0)
	shown = ansi.Truncate(ansi.TruncateLeft(string(runes), offset, ""), room, "")
	return before - offset, shown
}

// paletteCursor is where the terminal's cursor goes: in the query.
func (m *Model) paletteCursor() *tea.Cursor {
	x, y, w, _ := m.paletteRect()
	prompt := 1
	room := max(w-4-prompt-1, 1)
	cur, _ := m.paletteQueryView(room)
	return tea.NewCursor(min(x+2+prompt+1+cur, m.w-1), y+1)
}
