package app

// This file is focus mode: while it's on, what the window says by itself is
// about one project. The rows, counts, toasts and notifications of the others
// are left out, and the server holds their desktop notifications back
// (internal/server/focusmode.go). Nothing is stopped, answered or lost: leaving
// lists what waited meanwhile. The server has which project it is, so every
// window is in it, and one that reloads still is.

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/timetext"
)

// focusOff is what the bottom bar says on leaving with nothing to list.
const focusOff = "Focus mode is off. Nothing in other projects waited for you"

// focusNoServer is what it says when the server can't be told.
const focusNoServer = "InOut is reconnecting. Try again in a moment"

// focusEnded is what it says when focus mode went off without this window
// leaving it: another window did, its project went, or the server restarted.
const focusEnded = "Focus mode is off. What asked meanwhile is in Notifications"

// inFocus reports whether project's news shows: every project's does with
// focus mode off.
func (m *Model) inFocus(project string) bool {
	return m.focusOn == nil || m.focusOn.Project == project
}

// tabInFocus is inFocus for tab t, a float's being about the tab it's of.
func (m *Model) tabInFocus(t *protocol.TabInfo) bool {
	if m.focusOn == nil {
		return true
	}
	return m.inFocus(m.aboutProject(t))
}

// aboutProject is the project tab t's news is about: for a shell or pin in a
// float, that of the tab the float is of.
func (m *Model) aboutProject(t *protocol.TabInfo) string {
	if t.ProjectID == "" && t.FloatOf != "" {
		return m.projectOf(t.FloatOf)
	}
	return t.ProjectID
}

// focusTold takes what the server says focus mode is on. A list sent before it
// had this window's word to leave doesn't turn it back on.
func (m *Model) focusTold(on *protocol.Focus) {
	if on != nil && m.focusLeft != nil && *on == *m.focusLeft {
		return
	}
	m.focusLeft = nil
	if on == nil && m.focusOn != nil && m.notice == "" { // what a restart lost matters more
		m.notice = focusEnded
	}
	m.focusOn = on
	if t := m.toast; t != nil && t.tab != "" {
		if tab, ok := m.toastTab(t.tab); ok && !m.tabInFocus(&tab) {
			m.clearToast() // the key for what needs the user would go there
		}
	}
}

// landsOn is those of tabs the window may go to by itself. Going to a session
// puts its flag out, so with focus mode on one of another project that waits
// for the user is left for them to go to. So is any that waits once it has gone
// off with nothing open.
func (m *Model) landsOn(tabs []protocol.TabInfo) []protocol.TabInfo {
	if m.focusOn == nil && (!m.nothing || m.focused != "") {
		return tabs
	}
	waits := waitingIDs(tabRefs(m.allTabs, m.openSpaceTabs()), tabRefs(m.floats))
	return slices.DeleteFunc(slices.Clone(tabs), func(t protocol.TabInfo) bool {
		return (m.focusOn == nil || !m.tabInFocus(&t)) && slices.Contains(waits, t.ID)
	})
}

// mayLandOn is landsOn for tab id.
func (m *Model) mayLandOn(id string) bool {
	i := tabIndex(m.allTabs, id)
	return i >= 0 && len(m.landsOn(m.allTabs[i:i+1])) > 0
}

// focusStart is the tab a new window opens on with nothing in the focused
// project waiting: the one the user was last on there, else its first, "" for
// none.
func (m *Model) focusStart() string {
	project := m.focusOn.Project
	if last := m.serverLastTab(project); last != "" {
		return last
	}
	if rows := barorder.Rows(m.allTabs, m.projects, project); len(rows) > 0 {
		return rows[0].Tab
	}
	if tabs := tabsOf(m.allTabs, project); len(tabs) > 0 {
		return tabs[0].ID
	}
	return ""
}

// focusTabs is the tabs of list whose news shows, list itself with focus mode
// off.
func (m *Model) focusTabs(list []protocol.TabInfo) []protocol.TabInfo {
	if m.focusOn == nil {
		return list
	}
	var out []protocol.TabInfo
	for i := range list {
		if m.tabInFocus(&list[i]) {
			out = append(out, list[i])
		}
	}
	return out
}

// focusNotes is the notifications that show. One about no project and no tab
// (a sign-in that failed) is about them all.
func (m *Model) focusNotes(list []protocol.Notification) []protocol.Notification {
	if m.focusOn == nil {
		return list
	}
	var out []protocol.Notification
	for _, n := range list {
		if n.Project == "" && n.Tab == "" || m.inFocus(cmp.Or(n.Project, m.projectOf(n.Tab))) {
			out = append(out, n)
		}
	}
	return out
}

// focusRows is column 1's rows with only the project focus mode is on, the one
// the window is in, and the headings they're under.
func (m *Model) focusRows(rows []col1Row) []col1Row {
	if m.focusOn == nil {
		return rows
	}
	shows := func(r col1Row) bool {
		return r.Kind == col1Edit || r.Open || r.isProject() && r.Project == m.focusOn.Project
	}
	own := func(id string) col1Counts {
		p := m.projectInfo(id)
		c := col1Counts{Working: p.Working, NeedsYou: p.NeedsYou, Flagged: p.Flagged, Done: p.Done}
		m.countShells(&c, ProjectFloat, id)
		return c
	}
	var out []col1Row
	for i, r := range rows {
		if r.Kind == col1Repo && r.Folded && shows(r) {
			// It has the counts of every project folded under it.
			r.Counts = own(r.Project)
			if on := m.focusOn.Project; on != r.Project && r.Repo == repoOf(m.projectInfo(on)) {
				r.Counts = r.Counts.add(own(on))
			}
		}
		if r.Kind == col1Repo && !shows(r) {
			for _, under := range rows[i+1:] {
				if !under.Indent {
					break
				}
				if shows(under) {
					r.Counts = col1Counts{}
					out = append(out, r)
					break
				}
			}
			// Folded, it stands for the project under it.
			if p := m.projectInfo(m.focusOn.Project); r.Folded && r.Repo == repoOf(p) && !slices.ContainsFunc(out, func(o col1Row) bool { return o.ID == r.ID }) {
				r.Counts = own(p.ID)
				out = append(out, r)
			}
			continue
		}
		if shows(r) {
			out = append(out, r)
		}
	}
	return out
}

// ---- going in and out ----

// canFocus reports whether focus mode can go on the project column 2 lists.
func (m *Model) canFocus() bool { return m.canFocusOn(m.viewed()) }

func (m *Model) canFocusOn(project string) bool {
	p := m.projectInfo(project)
	return p.ID != "" && !p.Archived && (m.focusOn == nil || m.focusOn.Project != p.ID)
}

// focusProject turns focus mode on for that project.
func (m *Model) focusProject() {
	if !m.canFocus() {
		m.notice = "Go to a project first, then focus on it"
		return
	}
	m.focusOnProject(m.viewed())
}

// focusOnProject asks the server for it.
func (m *Model) focusOnProject(project string) {
	if m.link != linkUp {
		m.notice = focusNoServer
		return
	}
	m.clearToast() // it may be about another project
	m.send(protocol.Message{Type: protocol.TypeFocusMode, Project: project})
}

// leaveFocus turns it off and lists what waited in the other projects. That's
// done here rather than when the server answers, so the list never opens under
// something typed since.
func (m *Model) leaveFocus() {
	if m.focusOn == nil {
		return
	}
	if m.link != linkUp {
		m.notice = focusNoServer // the server would still be holding notifications back
		return
	}
	was := *m.focusOn
	m.focusOn, m.focusLeft = nil, m.focusOn
	m.send(protocol.Message{Type: protocol.TypeFocusMode})
	rows, says := m.waitedOutside(was)
	if len(rows) == 0 {
		m.notice = focusOff
		return
	}
	title := "While you were in focus mode"
	if was.Since > 0 {
		title += " · " + ageText(m.now().Sub(time.Unix(was.Since, 0)))
	}
	m.openTabList(title, rows, says)
}

// waitedOutside is the tabs outside was's project that asked for the user
// while it was on, and what each says: those still waiting first, the longest
// first, then the ones that no longer are, the latest first. A session that
// closed meanwhile is only in Notifications.
func (m *Model) waitedOutside(was protocol.Focus) (rows []string, says map[string]string) {
	says = map[string]string{}
	add := func(t protocol.TabInfo, text, what string) {
		if what = claude.OneLine(what); what != "" {
			text += " · " + what
		}
		rows, says[t.ID] = append(rows, t.ID), cleanLine(m.projectName(m.aboutProject(&t))+" · "+text)
	}
	for _, s := range m.findWaitingSessions() {
		if t := s.tab; m.aboutProject(&t) != was.Project {
			text := "waiting"
			if s.since > 0 {
				text += " " + ageText(m.now().Sub(time.Unix(s.since, 0)))
			}
			add(t, text, cmp.Or(t.NeedsYou, t.Look, t.Stopped))
		}
	}
	const budget = "stopped by its budget"
	for _, sessions := range m.budgetStops(was.Project) {
		at := slices.IndexFunc(sessions, func(t protocol.TabInfo) bool { return says[t.ID] == "" })
		if at < 0 { // each is listed already, for something it asks
			says[sessions[0].ID] += " · " + budget
			continue
		}
		add(sessions[at], budget, "")
	}
	notes := slices.Clone(m.notesAll)
	slices.SortStableFunc(notes, func(a, b protocol.Notification) int { return cmp.Compare(b.At, a.At) })
	for _, n := range notes {
		asked := n.Kind == protocol.NotifyNeedsYou || n.Kind == protocol.NotifyLook || n.Kind == protocol.NotifyStopped
		if t, ok := m.toastTab(n.Tab); ok && asked && n.At >= was.Since*1000 && m.aboutProject(&t) != was.Project && says[t.ID] == "" {
			add(t, "asked "+timetext.Time(time.UnixMilli(n.At).In(m.now().Location()))+", no longer waiting", n.Text)
		}
	}
	return rows, says
}

// actFocus is focus mode put on or left by an agent the user asked. Leaving
// lists what waited, as it does for them.
func (m *Model) actFocus(a protocol.Act) protocol.Act {
	back := acts.LeaveFocus
	if m.focusOn != nil {
		back = acts.FocusProject + " " + m.focusOn.Project
	}
	if a.Name == acts.LeaveFocus {
		if m.focusOn == nil {
			return protocol.Act{Said: "focus mode is off already"}
		}
		m.notice = "" // an older one would keep who did this off the bar
		m.leaveFocus()
		said := "focus mode is off"
		if m.notice == focusOff {
			m.notice, said = "", said+" and nothing in other projects waited"
		}
		return protocol.Act{Said: said, Undo: back}
	}
	if m.focusOn != nil && m.focusOn.Project == a.Project {
		return protocol.Act{Said: "focus mode is on " + m.projectName(a.Project) + " already"}
	}
	if !m.canFocusOn(a.Project) {
		return actWhy("focus mode goes on a project that's open, not the top level")
	}
	m.notice = ""
	m.focusOnProject(a.Project)
	return protocol.Act{Said: "focus mode is on " + m.projectName(a.Project), Undo: back}
}

// ---- the line ----

// outside is what waits for the user in other projects: n in all, budgets of
// them projects stopped by their budget.
type outside struct{ n, budgets int }

// waitingOutside is how many sessions in other projects wait for the user
// while focus mode is on, but for the one they're on, with each project its
// budget stopped as one more.
func (m *Model) waitingOutside() outside {
	if m.focusOn == nil {
		return outside{}
	}
	a := m.answers
	if a == nil {
		return m.findWaitingOutside()
	}
	if !a.hasOutside {
		a.outside, a.hasOutside = m.findWaitingOutside(), true
	}
	return a.outside
}

func (m *Model) findWaitingOutside() outside {
	n, here := 0, m.here()
	var waits []string
	for _, id := range waitingIDs(tabRefs(m.allTabs, m.openSpaceTabs()), tabRefs(m.floats)) {
		if t, ok := m.toastTab(id); ok && id != here && !m.tabInFocus(&t) {
			n++
			waits = append(waits, id)
		}
	}
	for _, t := range tabRefs(m.allTabs, m.openSpaceTabs()) {
		// Going to it put its flag out, but its card is still to come.
		if t.Stuck != nil && t.ID != here && !m.tabInFocus(t) && m.tellsWith(t) != settings.StuckNotification && !slices.Contains(waits, t.ID) {
			n++
		}
	}
	budgets := 0
	for _, sessions := range m.budgetStops(m.focusOn.Project) {
		if !slices.ContainsFunc(sessions, func(t protocol.TabInfo) bool { return t.ID == here }) {
			budgets++
		}
	}
	return outside{n + budgets, budgets}
}

// budgetStops is the Claude sessions of each project but one that its budget has
// stopped, its main agent first. A project with none open has nothing stopped.
func (m *Model) budgetStops(but string) (out [][]protocol.TabInfo) {
	for _, p := range m.projects {
		if !p.BudgetStops || p.Archived || p.ID == but {
			continue
		}
		var sessions []protocol.TabInfo
		for i := range m.allTabs {
			t := &m.allTabs[i]
			switch {
			case t.ProjectID != p.ID || !hasClaude(*t):
			case t.ID == p.Main:
				sessions = slices.Insert(sessions, 0, *t)
			default:
				sessions = append(sessions, *t)
			}
		}
		if len(sessions) > 0 {
			out = append(out, sessions)
		}
	}
	return out
}

// needs is that count in words, "" for none.
func (o outside) needs() string {
	if o.n == 0 {
		return ""
	}
	return strconv.Itoa(o.n) + " " + needYou(o.n) + " elsewhere"
}

// words is needs with how many are budgets.
func (o outside) words() string {
	if o.budgets == 0 {
		return o.needs()
	}
	return o.needs() + " (" + plural(o.budgets, "budget stop") + ")"
}

// focusCount is that count after other words, "" for none.
func (m *Model) focusCount() string {
	if s := m.waitingOutside().words(); s != "" {
		return " · " + s
	}
	return ""
}

// focusBar is the line that says focus mode is on and how many wait elsewhere,
// as it fits in room columns. The count is the last to go, so nothing waits
// unseen, and it isn't purple, as it's only for when they look.
func (m *Model) focusBar(room int) string {
	if m.focusOn == nil {
		return ""
	}
	const mode, how = "Focus mode", " · leave from the palette"
	blue, muted := lipgloss.NewStyle().Foreground(m.theme.Focus), lipgloss.NewStyle().Foreground(m.theme.Muted)
	name := ": " + ansi.Truncate(cleanWhole(m.projectName(m.focusOn.Project)), openedNameMax, "…")
	out := m.waitingOutside()
	count, short := m.focusCount(), ""
	if out.n > 0 {
		short = "+" + strconv.Itoa(out.n)
	}
	for _, w := range [][2]string{{mode + name, count + how}, {mode + name, count}, {mode, count}, {"", out.words()}, {"", out.needs()}, {"", short}} {
		if text := w[0] + w[1]; text != "" && ansi.StringWidth(text) <= room {
			return blue.Render(w[0]) + muted.Render(w[1])
		}
	}
	return ""
}

// withFocus is c, what the bar says is waiting, with that line before it.
func (m *Model) withFocus(c barCount, room int) barCount {
	if _, own := m.modeHints(); own || m.barToItself() || m.focusOn == nil {
		return c
	}
	if c.text != "" {
		room -= ansi.StringWidth(c.text) + 2
	}
	return c.after(m.focusBar(room), barSpan{leave: true})
}

// after is what's waiting, c, put after a button: c with a button reading s before what's there.
func (c barCount) after(s string, span barSpan) barCount {
	if s == "" {
		return c
	}
	var out barCount
	out.add(s, span)
	if c.text != "" {
		by := ansi.StringWidth(out.text) + 2
		out.text += "  " + c.text
		for _, sp := range c.spans {
			sp.x += by
			out.spans = append(out.spans, sp)
		}
	}
	out.atRight = true
	return out
}

// focusDecisions is the decisions plugin's topbar text with only the focused
// project's in it, as the plugin counts them all.
func (m *Model) focusDecisions() string {
	if n := decisionCount(m, m.focusTabs(m.allTabs)); n > 0 {
		return "◆" + strconv.Itoa(n)
	}
	return ""
}
