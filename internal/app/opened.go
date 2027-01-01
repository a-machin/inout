package app

// This file is the way to what an agent has just opened: the line in the
// bottom bar that says so, the list to pick from when there's more than one,
// and the palette's row. Tabs the user opened have none (TabInfo.ByAgent).
// Everything here is worked out from the tab list, and the window never moves
// unless it's asked to.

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
)

// openedFor is how long the line shows after the last tab it's about was
// opened.
const openedFor = time.Minute

// The widest a session's and a project's name get in the bottom bar's line,
// and the fewest columns either is cut to.
const (
	openedNameMax = 32
	openedNameMin = 8
)

// justOpened is the tabs agents have opened that the user hasn't been to,
// newest first, until until. seq says which timer is the last one's, and tick
// is set when the message being handled has to start it.
type justOpened struct {
	tabs  []string
	until time.Time
	seq   int
	tick  bool
	// list is the list of them while it shows, and rows its tabs. It keeps the
	// ones it opened with, so no row moves as another is opened, or goes when
	// the line does.
	// title is over it, and says is what's beside each name, by tab: nil for
	// its project. Leaving focus mode shows its list this way too.
	list  *dropList
	rows  []string
	title string
	says  map[string]string
}

// openedGoneMsg comes openedFor after the last tab was opened.
type openedGoneMsg struct{ seq int }

// openedChanges takes the tabs an agent has opened since old, the list before.
// The first list a window has is no news, and a tab that has been open longer
// than the line shows (after a lost connection, say) isn't either.
func (m *Model) openedChanges(old []protocol.TabInfo) {
	m.openedListTabs()
	if len(old) == 0 {
		return
	}
	now := m.now()
	var added []protocol.TabInfo
	for _, t := range m.allTabs {
		if t.ByAgent && m.tabInFocus(&t) && tabIndex(old, t.ID) < 0 && now.Sub(time.Unix(t.Created, 0)) < openedFor && !m.lookingAt(t) {
			added = append(added, t)
		}
	}
	if len(added) == 0 {
		return
	}
	slices.SortStableFunc(added, func(a, b protocol.TabInfo) int {
		return cmp.Or(cmp.Compare(b.Created, a.Created), b.Order-a.Order)
	})
	o := &m.opened
	was := o.tabs
	if !now.Before(o.until) {
		was = nil
	}
	o.tabs = nil
	for _, t := range added {
		o.tabs = append(o.tabs, t.ID)
	}
	o.tabs = append(o.tabs, was...)
	o.until = now.Add(openedFor)
	o.seq++
	o.tick = true
}

// openedTick is the timer that takes the line down.
func (m *Model) openedTick() tea.Cmd {
	m.opened.tick = false
	seq := m.opened.seq
	return tea.Tick(openedFor, func(time.Time) tea.Msg { return openedGoneMsg{seq: seq} })
}

// openedGone is timer seq going off: it does nothing once another tab has been
// opened since.
func (m *Model) openedGone(seq int) {
	if seq == m.opened.seq {
		m.opened.tabs = nil
	}
}

// openedSeen takes tab id out of the line, as the user has been to it.
func (m *Model) openedSeen(id string) {
	if id != "" && id == m.showTab() {
		m.toShow = wantShow{}
	}
	m.opened.tabs = slices.DeleteFunc(m.opened.tabs, func(t string) bool { return t == id })
}

// openedNow is the tabs the line is about: still open, and not in view.
func (m *Model) openedNow() []protocol.TabInfo {
	if len(m.opened.tabs) == 0 || !m.now().Before(m.opened.until) {
		return nil
	}
	return slices.DeleteFunc(m.openedTabs(m.opened.tabs), func(t protocol.TabInfo) bool { return m.lookingAt(t) || !m.tabInFocus(&t) })
}

// openedTabs is the tabs of ids that are still open, in that order, a float's
// shells and pins included.
func (m *Model) openedTabs(ids []string) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, id := range ids {
		if t, ok := m.toastTab(id); ok {
			out = append(out, t)
		}
	}
	return out
}

// goToOpened goes to the one tab an agent has just opened, or lists them when
// there are more. What an agent offers has the line, so it's that when there is one.
func (m *Model) goToOpened() tea.Cmd {
	if m.showUp() {
		return m.takeShow()
	}
	tabs := m.openedNow()
	switch len(tabs) {
	case 0:
		return nil
	case 1:
		return m.goToWaitingTab(tabs[0].ID)
	}
	var rows []string
	for _, t := range tabs {
		rows = append(rows, t.ID)
	}
	m.openTabList("Just opened", rows, nil)
	return nil
}

// openTabList drops a list of tabs to go to one of.
func (m *Model) openTabList(title string, rows []string, says map[string]string) {
	m.leaveCopy()
	l := newDropList(m.set.Vim)
	m.opened.list, m.opened.rows, m.opened.title, m.opened.says = &l, rows, title, says
	m.mode, m.popupShown = modeOpened, false
}

// openedKeyed reports whether the key that goes to what needs the user goes to
// what was just opened: only when nothing needs them, the session they're on
// included, as the bar counts that one and says the key is for it.
func (m *Model) openedKeyed() bool {
	here := m.here()
	if t := m.shownToast(); t != nil && t.tab != "" && t.tab != here && t.kind != toastNote {
		return false
	}
	return !m.notesShowing() && m.waiting() == 0 && !m.showUp()
}

// ---- the line ----

// openedName is what tab t goes by: a project's own name for its main agent, as
// it's the project that was opened.
func (m *Model) openedName(t protocol.TabInfo) string {
	if t.ProjectID != "" && t.Key == "main" {
		return cleanWhole(m.projectName(t.ProjectID))
	}
	return cleanWhole(sessionName(m.projects, t))
}

// openedWords says what tabs are: how many when there's more than one, and
// the project when they're all in one. The name is cut to room.
func (m *Model) openedWords(tabs []protocol.TabInfo, room int) (before, name string) {
	room = max(min(room, openedNameMax), 0)
	if len(tabs) == 1 {
		return "", ansi.Truncate(m.openedName(tabs[0]), room, "…")
	}
	noun := " sessions"
	if slices.ContainsFunc(tabs, func(t protocol.TabInfo) bool { return t.Kind != "claude" && t.Kind != "agent" }) {
		noun = " tabs"
	}
	before = strconv.Itoa(len(tabs)) + noun
	project := tabs[0].ProjectID
	if project == "" || slices.ContainsFunc(tabs, func(t protocol.TabInfo) bool { return t.ProjectID != project }) {
		return before, ""
	}
	return before + " in ", ansi.Truncate(cleanWhole(m.projectName(project)), room, "…")
}

// openedBar is the line as it fits in room columns, "" for none: "just opened
// Photo prototype ^⇧g go there". The key is only there while it goes there,
// and gives way before the name is cut too short to read. It's never the
// colour of what needs the user.
func (m *Model) openedBar(room int, keysShown bool) string {
	tabs := m.openedNow()
	if len(tabs) == 0 {
		return ""
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	const lead = "just opened "
	key, verb := "", " go there"
	if len(tabs) > 1 {
		verb = " pick one"
	}
	if k := m.keymap.KeyFor(keys.GoToNeedsYou); k != "" && keysShown && m.openedKeyed() {
		key = shortKey(k)
	}
	before, whole := m.openedWords(tabs, openedNameMax)
	least := min(ansi.StringWidth(whole), openedNameMin)
	left := room - ansi.StringWidth(lead+before)
	if key != "" && left-ansi.StringWidth(" "+key+verb) < least {
		key = ""
	}
	if key != "" {
		left -= ansi.StringWidth(" " + key + verb)
	}
	if left < least {
		return ""
	}
	_, name := m.openedWords(tabs, left)
	line := muted.Render(lead) + lipgloss.NewStyle().Foreground(m.theme.Text).Render(before+name)
	if key != "" {
		line += " " + lipgloss.NewStyle().Foreground(m.theme.Focus).Render(key) + muted.Render(verb)
	}
	return line
}

// withOpened is c, what the bar says is waiting, with the line about what was
// just opened before it where room columns have space for both.
func (m *Model) withOpened(c barCount, room int) barCount {
	if _, own := m.modeHints(); own || m.barToItself() || m.paletteUp() || m.helpUp() {
		return c
	}
	if c.text != "" {
		room -= ansi.StringWidth(c.text) + 2
	}
	line := ""
	if m.showUp() {
		line = m.showBar(room, m.set.KeyHints)
	} else {
		line = m.openedBar(room, m.set.KeyHints)
	}
	return c.after(line, barSpan{opened: true})
}

// ---- the palette's row ----

// openedPalette is the row at the top of the palette, none when nothing was
// just opened.
func (m *Model) openedPalette() []palItem {
	tabs := m.openedNow()
	if len(tabs) == 0 {
		return nil
	}
	before, name := m.openedWords(tabs, openedNameMax)
	it := palItem{kind: palOpened, recent: true, label: "Just opened: " + before + name}
	if m.openedKeyed() {
		it.right = shortPrefixKey(m.keymap.KeyFor(keys.GoToNeedsYou))
	}
	return []palItem{it}
}

// ---- the list ----

// openedListTabs drops the tabs that have closed from the open list, keeping
// the highlight on its tab, and closes the list with none left.
func (m *Model) openedListTabs() {
	o := &m.opened
	if o.list == nil {
		return
	}
	on := ""
	if o.list.sel >= 0 && o.list.sel < len(o.rows) {
		on = o.rows[o.list.sel]
	}
	o.rows = slices.DeleteFunc(o.rows, func(id string) bool { _, ok := m.toastTab(id); return !ok })
	if len(o.rows) == 0 {
		m.closeOpened()
		return
	}
	if i := slices.Index(o.rows, on); i >= 0 {
		o.list.sel = i
	}
	m.openedClamp()
}

func (m *Model) openedClamp() {
	if l := m.opened.list; l != nil {
		l.clamp(len(m.opened.rows), m.dropShown(len(m.opened.rows)))
	}
}

// closeOpened takes the list down.
func (m *Model) closeOpened() {
	m.opened.list, m.opened.rows, m.opened.says = nil, nil, nil
	if m.mode == modeOpened {
		m.mode = modeTab
	}
}

// pickOpened closes the list and goes to its tab i, keeping where the user was
// for going back.
func (m *Model) pickOpened(i int) tea.Cmd {
	if i < 0 || i >= len(m.opened.rows) {
		return nil
	}
	id := m.opened.rows[i]
	m.closeOpened()
	return m.awayFromHere(func() tea.Cmd { return m.goToWaitingTab(id) })
}

// openedKey is a key while the list shows.
func (m *Model) openedKey(k string) (cmd tea.Cmd) {
	m.dropKey(m.opened.list, k, len(m.opened.rows), keys.GoToNeedsYou, func(i int) { cmd = m.pickOpened(i) }, m.closeOpened)
	m.openedClamp()
	return cmd
}

// openedClick is a click while the list shows: a row goes to its tab, and
// anywhere outside the box closes the list.
func (m *Model) openedClick(x, y int) (cmd tea.Cmd) {
	box, bx, by := m.openedBox()
	m.dropClick(m.opened.list, box, bx, by, x, y, len(m.opened.rows), func(i int) { cmd = m.pickOpened(i) }, m.closeOpened)
	return cmd
}

// openedBox draws the list, and where its top left goes: each tab's name, then
// its project. It is "" when the area has no room.
func (m *Model) openedBox() (box string, x, y int) {
	l := m.opened.list
	inner, ok := m.dropInner()
	if l == nil || !ok {
		return "", 0, 0
	}
	t := m.theme
	tabs := m.openedTabs(m.opened.rows)
	names := make([]string, len(tabs))
	wide := 0
	for i, tab := range tabs {
		names[i] = m.noteWho(protocol.Notification{Tab: tab.ID, Name: m.openedName(tab), Emoji: tab.Emoji})
		wide = max(wide, ansi.StringWidth(names[i]))
	}
	wide = min(wide, inner*2/3)
	if m.opened.says != nil {
		wide = min(wide, notesWho)
	}
	var rows []string
	for i := l.top; i < min(l.top+m.dropShown(len(tabs)), len(tabs)); i++ {
		bg := lipgloss.NewStyle().Background(t.Raised)
		if i == l.sel {
			bg = lipgloss.NewStyle().Background(t.Selected)
		}
		name := ansi.Truncate(names[i], wide, "…")
		name += strings.Repeat(" ", wide-ansi.StringWidth(name)+2)
		cell := bg.Foreground(t.Text).Render(name)
		if shape, coloured := m.symbolColoured(tabs[i].ID, tabs[i].Emoji, bg); shape != "" && strings.HasPrefix(name, shape) {
			cell = coloured + bg.Foreground(t.Text).Render(strings.TrimPrefix(name, shape))
		}
		beside := cleanLine(m.projectName(tabs[i].ProjectID))
		if m.opened.says != nil {
			beside = m.opened.says[tabs[i].ID]
		}
		row := cell + bg.Foreground(t.Muted).Render(beside)
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	return m.dropBox(" "+m.opened.title+" ", inner, rows)
}
