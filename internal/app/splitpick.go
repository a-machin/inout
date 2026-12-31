package app

// This file is how the user adds a tab to the split they're in and takes one out:
// the two steps, which a key and a drop share, and prefix s, which picks the
// tab in the palette and then asks which side it goes on.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// AddPane puts tab on a side of the pane showing at, for a key or a drop. The
// keys stay where they are, but for the side view's, which go to the session,
// as the view would cover what was added. It's false when refused, and the bottom bar says
// why.
func (m *Model) AddPane(tab, at string, side layout.Side) bool {
	if why := m.SplitBeside(tab, at, side); why != "" {
		m.notice = why
		return false
	}
	if m.inSide() {
		m.Focus(BlockTerminal) // in a split the view covers the panes
	}
	return true
}

// TakeOutPane takes tab out of its split and leaves it running. The next pane
// gets the keys if tab had them, so the split stays on screen. The bottom bar
// says the tab is still open.
func (m *Model) TakeOutPane(tab string) {
	i := m.splitWith(tab)
	if i < 0 {
		return
	}
	if tab == m.focused {
		m.focusAsInput(m.paneAfter(m.splits[i]))
	}
	m.LeaveSplit(tab)
	t, _ := m.tabInfo(tab)
	m.notice = sessionName(m.projects, t) + " is out of the split, and still open"
	if m.shell.scope == ScopeProject && m.viewed() == t.ProjectID && m.projectOf(m.focused) == m.project &&
		tab != m.topHarnessID() && m.shellLayout().Col2.W > 0 {
		m.notice += " in the sessions list" // it lists the tab, and isn't about to change
	}
}

// paneAfter is the tab of split that takes the keys from the focused one: as
// when that closes, or the first other with no room to show them.
func (m *Model) paneAfter(split layout.Panes) string {
	if others := m.otherPanes(); len(others) > 0 {
		return others[0].Tab
	}
	tabs := split.Tabs()
	return tabs[slices.IndexFunc(tabs, func(id string) bool { return id != m.focused })]
}

// sidesFor is the sides of the pane showing at with room for tab, the one enter
// takes first. tab is "" before one is picked.
func (m *Model) sidesFor(tab, at string) []layout.Side {
	if tab == "" {
		tab = "new"
	}
	var out []layout.Side
	for _, side := range []layout.Side{layout.SideRight, layout.SideDown, layout.SideLeft, layout.SideUp} {
		if m.splitFits(m.besideIn(tab, at, side)) {
			out = append(out, side)
		}
	}
	return out
}

// paneName is what tab t is called in a list of every project's tabs.
func (m *Model) paneName(t protocol.TabInfo) string {
	if m.isHarness(t) {
		return m.harnessName(t)
	}
	name := titleAndKey(t)
	switch t.Kind {
	case "forum":
		name = "Forum"
	case "board":
		name = "Board"
	case "notes":
		name = "Notes"
	}
	project := "Top level"
	if t.ProjectID != "" {
		project = m.projectShort(m.projectInfo(t.ProjectID))
	}
	return name + " · " + project
}

// Why prefix s does nothing.
const (
	noSplitSession = "Open a session first"
	noSplitTabs    = "No other tab is open"
	splitTabGone   = "That tab has closed"
	splitMovedAway = "The session changed, so nothing was added"
)

// splitPick is a split being added to: the session it was asked for in, and
// what's picked to go beside it, nothing until something is.
type splitPick struct {
	at string
	paneTab
	viewed string // the project in view as the list opened, whose pages it has
}

// openSplitPicker opens the palette on the open tabs, to pick one to put
// beside this session, with what's in its split to take out.
func (m *Model) openSplitPicker() tea.Cmd {
	switch {
	case !m.isTab(m.focused) || m.nothingOpen():
		m.notice = noSplitSession
		return nil
	case m.splitWith(m.focused) >= 0:
	case len(m.allTabs) == 1 && len(m.closedPages(m.viewed())) == 0:
		m.notice = noSplitTabs
		return nil
	case len(m.sidesFor("", m.focused)) == 0:
		m.notice = noPaneRoom
		return nil
	}
	return m.openPaletteFor(false, &splitPick{at: m.focused, viewed: m.viewed()})
}

// splitRows is the palette's rows for a split: its own tabs to take out, then
// every other open tab, and the notes, forum and board of the project in view
// that aren't open yet, while there's room for one.
func (m *Model) splitRows(q string) []palItem {
	at := m.palette.split.at
	split := layout.OnePane(at)
	var out []palItem
	if i := m.splitWith(at); i >= 0 {
		split = m.splits[i]
		// The session the user is in comes last, so enter alone never takes it out.
		others := slices.DeleteFunc(split.Tabs(), func(id string) bool { return id == at })
		for _, id := range append(others, at) {
			t, _ := m.tabInfo(id)
			it := palItem{kind: palTakeOut, tabID: id, label: "Take out " + m.paneName(t), score: m.paneScore(q, t)}
			if q == "" {
				it.score = -1 // listed first, but enter alone adds one
			} else if it.score = max(it.score, bestMatch(q, it.label)); it.score < 0 {
				continue
			}
			out = append(out, it)
		}
		sortByScore(out)
		// Typing is to add a tab, so one found by name is highlighted before
		// these, but one found by what was said in it isn't.
		if !strings.HasPrefix(strings.ToLower(q), "take out") {
			for i := range out {
				out[i].score = min(out[i].score, historyScore+1)
			}
		}
	}
	if len(m.sidesFor("", at)) == 0 {
		return out
	}
	inSplit := func(it palItem) bool { return split.Has(it.tabID) }
	sessions := slices.DeleteFunc(m.paletteSessions(q), inSplit)
	pages := slices.DeleteFunc(m.palettePageRows(q), inSplit)
	if q == "" {
		recent, rest := m.paletteRecentRows(append(sessions, pages...))
		// It finds a harness for itself, one of the panes too.
		return append(append(out, slices.DeleteFunc(recent, inSplit)...), rest...)
	}
	listed := map[string]bool{}
	for _, it := range append(sessions, pages...) {
		listed[it.tabID] = true
	}
	out = append(append(out, sessions...), pages...)
	return append(out, slices.DeleteFunc(m.paletteFound(), func(it palItem) bool {
		return !m.isTab(it.tabID) || inSplit(it) || listed[it.tabID]
	})...)
}

// palettePageRows is the open tabs that paletteSessions has no row for: main
// agents, forums, boards, notes and an archived project's. They're found by
// having none, so another kind is never missed. The project in view comes
// first, and in each its main agent does.
func (m *Model) palettePageRows(q string) []palItem {
	session := map[string]bool{}
	for _, it := range m.paletteSessions("") {
		session[it.tabID] = true
	}
	order := append([]string{m.viewed()}, barorder.ProjectRows(m.projects)...)
	rank := func(t protocol.TabInfo) int {
		r := slices.Index(order, t.ProjectID)
		switch {
		case r < 0 && t.ProjectID != "":
			r = len(order) // archived
		case r < 0:
			r = len(order) + 1
		}
		if r *= 2; !m.isHarness(t) {
			r++
		}
		return r
	}
	tabs := slices.DeleteFunc(slices.Clone(m.allTabs), func(t protocol.TabInfo) bool { return session[t.ID] })
	viewed := m.palette.split.viewed
	if i := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == m.pageTab(viewed, "board") }); i >= 0 {
		tabs[i].ProjectID = viewed // the repo's, in another of its projects
	}
	for _, p := range m.closedPages(viewed) {
		tabs = append(tabs, protocol.TabInfo{Kind: p.kind, ProjectID: p.project})
	}
	slices.SortStableFunc(tabs, func(a, b protocol.TabInfo) int { return rank(a) - rank(b) })
	var out []palItem
	for _, t := range tabs {
		it := palItem{kind: palSession, page: true, project: t.ProjectID, tabID: t.ID, label: m.paneName(t), score: m.paneScore(q, t)}
		if it.score < 0 {
			continue
		}
		if t.Kind == "notes" || t.Kind == "forum" || t.Kind == "board" {
			it.opens = t.Kind
		}
		if mark, style := m.stateMark(t, m.now()); mark != "" {
			it.right, it.mark = mark, &style
		}
		out = append(out, it)
	}
	sortByScore(out)
	return out
}

// paneScore is how well q matches tab t, by what a session is found by or by
// what it's called in the list, -1 for not at all.
func (m *Model) paneScore(q string, t protocol.TabInfo) int {
	var project []string
	if p := m.projectInfo(t.ProjectID); t.ProjectID != "" {
		project = []string{p.Name, p.Ticket}
	}
	return max(sessionScore(q, t, project), bestMatch(q, m.paneName(t)))
}

// splitPicked is a row of the list for a split of at picked: it's taken out,
// or the user is asked which side it goes on.
func (m *Model) splitPicked(at string, it palItem) {
	switch {
	case it.kind == palTakeOut:
		m.TakeOutPane(it.tabID)
	case m.focused != at || m.nothingOpen():
		m.notice = splitMovedAway
	default:
		m.mode, m.splitting = modeSplitSide, &splitPick{at: at, paneTab: paneTab{it.tabID, it.opens, it.project}}
	}
}

// splitAsks is what the list for a split says while nothing is typed.
func (m *Model) splitAsks() string {
	at := m.palette.split.at
	if !slices.ContainsFunc(m.splitRows(""), func(it palItem) bool { return it.kind != palTakeOut }) {
		return "Take a tab out of this split"
	}
	t, _ := m.tabInfo(at)
	return "Pick a tab to put beside " + sessionName(m.projects, t)
}

func (m *Model) splitListHints(move string) []Hint {
	does := "pick"
	if res := m.paletteResults(); m.palette.sel < len(res) && res[m.palette.sel].kind == palTakeOut {
		does = "take out"
	}
	return []Hint{{Key: "⏎", Label: does, Press: "enter"}, {Key: "tab", Label: "next group", Press: "tab"},
		{Key: move, Label: "move"}, {Key: "esc", Label: "close", Press: "esc"}}
}

// sideKeys is the keys and name of each side, in layout.Side's own order.
var sideKeys = []struct {
	side       layout.Side
	key, arrow string
	name       string
}{
	{layout.SideLeft, "h", "left", "left"},
	{layout.SideDown, "j", "down", "below"},
	{layout.SideUp, "k", "up", "above"},
	{layout.SideRight, "l", "right", "right"},
}

// splitSideKey is a key while the user chooses the side the picked tab goes on.
// They all stop here, so a stray one never reaches a program.
func (m *Model) splitSideKey(k string) {
	pick := *m.splitting
	done := func(notice string) {
		m.mode, m.splitting, m.notice = modeTab, nil, notice
	}
	tab, ok := m.paneTabNow(pick.paneTab)
	switch {
	case k == "esc":
		done("")
		return
	case !ok:
		done(splitTabGone)
		return
	case m.focused != pick.at || m.nothingOpen():
		done(splitMovedAway)
		return
	case k == "enter":
		sides := m.sidesFor(tab, pick.at)
		if len(sides) == 0 {
			done(noPaneRoom)
			return
		}
		k = sideKeys[sides[0]].key
	}
	for _, s := range sideKeys {
		if k != s.key && k != s.arrow {
			continue
		}
		if m.notice = ""; m.putInPane(pick.paneTab, pick.at, s.side) {
			done(m.notice)
			return
		}
	}
}

// splitSideHints are the sides with room, then enter's.
func (m *Model) splitSideHints() []Hint {
	var sides []layout.Side
	if tab, ok := m.paneTabNow(m.splitting.paneTab); ok {
		sides = m.sidesFor(tab, m.splitting.at)
	}
	var out []Hint
	for _, s := range sideKeys {
		if slices.Contains(sides, s.side) {
			out = append(out, Hint{Key: s.key, Label: s.name, Press: s.key})
		}
	}
	if len(sides) > 0 {
		out = append(out, Hint{Key: "⏎", Label: sideKeys[sides[0]].name, Press: "enter"})
	}
	return append(out, Hint{Key: "esc", Label: "cancel", Press: "esc"})
}

// splitSideAsks is the bottom bar's text while the user chooses the side: the tab's
// name, cut short before a side would be.
func (m *Model) splitSideAsks(mode, plain lipgloss.Style) string {
	if _, ok := m.paneTabNow(m.splitting.paneTab); !ok {
		return plain.Render(splitTabGone)
	}
	notice := ansi.StringWidth(m.barNotice())
	if back := m.backBar(); back != "" {
		notice += ansi.StringWidth(back) + 2
	}
	room := m.w - notice - hintsWidth(m.splitSideHints()) - len("Put ") - 8 // the gaps round them
	return mode.Render("Put") + " " + plain.Render(ansi.Truncate(m.paneTabName(m.splitting.paneTab), max(room, 8), "…"))
}
