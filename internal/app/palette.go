package app

// This file is the command palette: a float over the terminal area with a
// query line, then the projects, the sessions of every project and the
// actions, fuzzy matched on the query.

import (
	"cmp"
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
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/unseen"
)

// tabNumberScore ranks a tab found by its number above any name match.
const tabNumberScore = 100000

// palKind is what a result row is, and so what entering it does.
type palKind int

const (
	palProject   palKind = iota // a project: go into it
	palSession                  // a session (a tab): open it
	palAction                   // an action: run it
	palTyped                    // a plugin command offered with what was typed
	palHarness                  // open a project's harness
	palForum                    // open a project's forum
	palBoard                    // open a project's board
	palNotes                    // open a project's notes
	palChanges                  // open a project's Changes page
	palSettings                 // open a project's settings page
	palFound                    // a session the server found: go to it, or resume it
	palTakeOut                  // take a tab out of the split (see splitpick.go)
	palSetting                  // a setting: its choices, or Settings on it (see palettesettings.go)
	palChoice                   // one of the choices of a setting
	palShortcuts                // Settings, on your own shortcuts
	palCommand                  // a saved command: its blanks, then a shell (see savedcommands.go)
	palOpened                   // go to what an agent has just opened, or list it (see opened.go)
)

// The groups the rows are listed in, each under its heading.
const (
	paletteTakeOut = iota // what's in the split, in its list
	paletteRecent         // the last visited, while the query is empty
	paletteHere           // what can be done where the user is, then too (see palettehere.go)
	paletteProjects
	paletteCommands
	paletteSessions
	palettePages // the open tabs that aren't sessions, in a split's list
	paletteOld   // what the server found (see palettehistory.go)
	paletteActions
	paletteInSettings // last, so that nothing else moves for it
	paletteChoices
	paletteGroups
)

// paletteHeadings are the groups' headings.
var paletteHeadings = [paletteGroups]string{"IN THIS SPLIT", "RECENT", "", "PROJECTS", "COMMANDS", "SESSIONS", "MAIN AGENTS AND PAGES", "HISTORY", "ACTIONS", "SETTINGS", ""}

// palette is the open palette's state.
type palette struct {
	input *Input
	eased time.Time // easeStart as it opened
	// command is set when it was opened with the : key (vim or not): only then
	// is the text after an action's name its argument.
	command bool
	sel     int // the highlighted result
	top     int // the first visible line of the list
	history paletteHistory
	// split is set when it's to pick a tab for a split, not to go somewhere.
	split *splitPick
	// choosing is the setting whose choices are listed, nil for none.
	choosing *paletteChoosing

	// insertNav moves for the always-keys only (letters go to the query);
	// normalNav is vim's moves, used while the query is in normal mode.
	insertNav, normalNav *keys.Nav
}

// palItem is one result row.
type palItem struct {
	kind    palKind
	project string // the project a project, harness, forum, board or notes row is for
	tabID   string // the session's tab, for a session row
	action  keys.Action
	label   string
	right   string // the state for a project or session, the key for an action
	// mark is how right is coloured, for a project's or session's state;
	// nil for the dim text of a key.
	mark   *lipgloss.Style
	arg    string // what was typed after the action's name, or a typed row's whole query
	score  int
	recent bool   // listed under RECENT
	here   string // the heading for where the user is that it's listed under, "" for none
	page   bool   // a tab with no session row: a main agent, a forum
	// opens is "forum", "board" or "notes" for one of those, in a split's list.
	// It's open when it has a tab.
	opens string
	// For a found session: the id its tab had if it's closed, its Claude
	// conversation, and what was said, on a line of its own ("" for none).
	closed, session, said string
	stale                 bool   // it was found for an older query
	setting               string // a setting's row, by its id
	choice                int    // which of its choices
	saved                 string // a saved command's row, by its id
	dim                   bool   // drawn grey, as it failed last time
}

// group is the heading the row is listed under.
func (it palItem) group() int {
	if it.recent {
		return paletteRecent
	}
	if it.here != "" {
		return paletteHere
	}
	switch it.kind {
	case palProject:
		return paletteProjects
	case palSession:
		if it.page {
			return palettePages
		}
		return paletteSessions
	case palFound:
		return paletteOld
	case palTakeOut:
		return paletteTakeOut
	case palCommand:
		return paletteCommands
	case palSetting:
		return paletteInSettings
	case palChoice:
		return paletteChoices
	}
	return paletteActions
}

// typedKey runs the first typed row from anywhere in the palette.
const typedKey = "ctrl+s"

// takesArgument is the actions that use the text after their name.
var takesArgument = map[keys.Action]bool{keys.RenameTab: true}

// paletteFloat is the palette in the float slot; its state is m.palette.
type paletteFloat struct{}

func (paletteFloat) Name() string { return "palette" }
func (paletteFloat) Dims() bool   { return true }

func (paletteFloat) Rect(m *Model, _, term Rect) Rect {
	r := FloatMedium(term)
	if m.palette != nil {
		r = m.easedRect(r, m.palette.eased)
	}
	return r
}

func (paletteFloat) View(m *Model, w, h int) string {
	_, _, full, _ := m.paletteRect()
	return shrinkBox(m.paletteBox(), full, w, h)
}

// Key gives the palette every key. Only an esc that closes it is left to
// the float slot.
func (paletteFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.ownKey(k, keys.Palette) {
		return true, m.CloseFloat()
	}
	return m.paletteKey(k)
}

func (paletteFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	return m.paletteClick(e.WinX, e.WinY)
}

func (paletteFloat) Wheel(m *Model, delta int) { m.paletteWheel(delta) }

// Cursor is in the query.
func (paletteFloat) Cursor(m *Model) (x, y int, ok bool) {
	_, _, w, _ := m.paletteRect()
	_, room := m.paletteHead(w - 4)
	at, _ := queryView(m.palette.input, room)
	return headedBoxX + queryPrompt + at, headedBoxY, !m.floatEasing(m.palette.eased)
}

func (paletteFloat) Hints(m *Model) []Hint {
	move := "^j/k"
	if m.palette.input.Normal() {
		move = "j/k"
	}
	if m.palette.split != nil {
		return m.splitListHints(move)
	}
	if m.palette.choosing != nil {
		esc := Hint{Key: "esc", Label: "back", Press: "esc"}
		if in := m.palette.input; in.Value() != "" {
			esc = m.escTyping(in, esc)
		}
		return []Hint{{Key: "⏎", Label: "use it", Press: "enter"}, {Key: move, Label: "move"}, esc}
	}
	if res := m.paletteResults(); m.palette.sel >= 0 && m.palette.sel < len(res) && res[m.palette.sel].kind == palCommand {
		return []Hint{{Key: "⏎", Label: "use it", Press: "enter"}, {Key: "⌥c", Label: "copy", Press: copyCommandKey},
			{Key: "tab", Label: "next group", Press: "tab"}, {Key: move, Label: "move"}, {Key: "esc", Label: "close", Press: "esc"}}
	}
	return []Hint{{Key: "⏎", Label: "go", Press: "enter"}, {Key: "tab", Label: "next group", Press: "tab"},
		{Key: move, Label: "move"},
		{Key: "⌥t", Label: "open only", Press: openOnlyKey}, {Key: "⌥s", Label: "closed only", Press: closedOnlyKey},
		{Key: "esc", Label: "close", Press: "esc"}} // last, as the bar keeps its last key when there's no room
}

func (paletteFloat) Closed(m *Model) {
	m.stopLooking()
	m.palette = nil
	m.overviewAsks() // its searches may have taken the place of the overview's ask
}

// paletteUp reports whether the palette is the open float.
func (m *Model) paletteUp() bool {
	_, up := m.shell.float.(paletteFloat)
	return up
}

// ownKey reports whether k is action a's direct key, which closes a's own
// float. A key that types something is typing, whatever it's bound to.
func (m *Model) ownKey(k tea.KeyPressMsg, a keys.Action) bool {
	got, ok := m.keymap.Direct(k.String())
	return ok && got == a && k.Text == ""
}

// paletteKeys is the keys the palette is shown with: its direct keys, so cmd+k
// is beside ctrl+alt+p. Many terminals keep the cmd keys for themselves, so
// with no other direct key the one after the prefix goes first. There is always
// one, as nothing else can have the palette's own after the prefix.
func paletteKeys(km keys.Keymap) []string {
	ks := km.DirectKeysOf(keys.Palette)
	if slices.ContainsFunc(ks, func(k string) bool { return !strings.Contains(k, "super+") }) {
		return ks
	}
	if k := km.PrefixKeyFor(keys.Palette); k != "" {
		return append([]string{k}, ks...)
	}
	return ks
}

// shortPaletteKeys is paletteKeys as the palette's own row has them: "^⌥p/⌘k".
func (m *Model) shortPaletteKeys() string {
	ks := paletteKeys(m.keymap)
	for i, k := range ks {
		ks[i] = shortKey(k)
	}
	return strings.Join(ks, "/")
}

// openPalette opens the palette over any open float, so an action picked
// from it follows that float's rules; viaColon is set when the : key opened
// it.
func (m *Model) openPalette(viaColon bool) tea.Cmd { return m.openPaletteFor(viaColon, nil) }

// openPaletteFor is openPalette, to pick a tab for split when that's given.
func (m *Model) openPaletteFor(viaColon bool, split *splitPick) tea.Cmd {
	m.mode, m.popupShown = modeTab, false
	if m.paletteUp() {
		m.CloseFloat()
	}
	cmd := m.OpenFloatOver(paletteFloat{})
	m.startEaseIn()
	m.palette = &palette{
		input: NewInput("", m.set.Vim), eased: m.easeStart, command: viaColon,
		insertNav: keys.NewNav(false), normalNav: keys.NewNav(true), split: split,
	}
	if split != nil {
		m.palette.history.only = openOnly
	}
	m.palette.sel = m.paletteBest(m.paletteResults())
	m.readHistory()
	if project := m.viewed(); project != "" && split == nil {
		m.askCommands(project, protocol.Commands{})
	}
	return cmd
}

// paletteResults is the rows to show for the query: the projects, the
// sessions, what the server found, then the actions, each best match first.
func (m *Model) paletteResults() []palItem {
	if m.palette == nil {
		return nil
	}
	q := m.paletteQuery()
	if m.palette.choosing != nil {
		return m.paletteChoiceRows(q)
	}
	if m.palette.split != nil {
		return m.splitRows(q)
	}
	switch m.palette.history.only {
	case closedOnly:
		return m.paletteFound()
	case openOnly:
		sessions := m.paletteSessions(q)
		if q == "" {
			recent, rest := m.paletteRecentRows(sessions)
			return append(recent, rest...)
		}
		return append(sessions, m.paletteFound()...)
	}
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
	saved := m.paletteCommands(q)
	sessions := m.paletteSessions(q)
	var actions []palItem
	actions = append(actions, m.paletteProjectActions(q, projects)...)
	var others []palItem
	// New project is column 1's n, so it has no key from anywhere and keys.All
	// leaves it out.
	for _, a := range append(keys.All(), keys.NewProject) {
		if a.TabNumber() > 0 {
			continue // the session group opens any session
		}
		if a == keys.PinCopied && m.lastCopy == nil {
			continue // no mouse copy to pin
		}
		if a == keys.FocusProject && !m.canFocus() || a == keys.LeaveFocus && m.focusOn == nil || a == keys.StopMoments && !m.set.GoodMoments {
			continue
		}
		if a == keys.StuckCard && len(m.stuckCards()) == 0 {
			continue
		}
		if r, _ := m.runaway(); a == keys.StopPrograms && r.Stop == "" {
			continue
		}
		if a.InSplitOnly() && (m.nothingOpen() || m.splitWith(m.focused) < 0) || a == keys.UsageBudget && m.viewed() == "" {
			continue // it would only say why it can't
		}
		stopped := 0
		if a == keys.CarryOn {
			if stopped = m.toCarryOn(); stopped == 0 {
				continue
			}
		}
		finish := ""
		if a == keys.FinishUp {
			if finish = m.finishLabel(a.Label()); finish == "" {
				continue // nothing is working, and nobody has been asked
			}
		}
		if a == keys.CompareGoes {
			if finish = m.goesLabel(a.Label()); finish == "" {
				continue // nobody has had several goes at a job
			}
		}
		score := actionScore(q, a, a.Label())
		if a == keys.Return {
			if p, _ := m.backToGoes(); p != nil {
				finish = "Back to comparing the ways a job was tried"
				score = max(score, nameScore(q, finish))
			}
		}
		ungroup := a == keys.GroupByStage && m.shell.list.bays.on
		if ungroup {
			score = max(score, nameScore(q, stopGrouping))
		}
		if score >= 0 {
			label := cmp.Or(finish, a.Label())
			if a == keys.ReloadAllTabs {
				if n := m.olderTabs(); n > 0 {
					label += " · " + strconv.Itoa(n) + " on an older build"
				}
			}
			if a == keys.LeaveFocus {
				label += m.focusCount()
			}
			if ungroup {
				label = stopGrouping
			}
			if a == keys.CarryOnAt {
				if at := m.carryFor(m.viewed()); at != 0 {
					label = "Carry on stopped sessions at " + timetext.Soon(time.Unix(at, 0), m.now()) + " · change it"
				}
			}
			if stopped > 0 {
				label += " · " + strconv.Itoa(stopped)
			}
			right := shortPrefixKey(m.keymap.KeyFor(a))
			if a == keys.Palette {
				right = m.shortPaletteKeys()
			}
			others = append(others, palItem{kind: palAction, action: a, label: label,
				right: right, score: score})
		}
	}
	others = append(others, m.pluginPaletteItems(q)...)
	sortByScore(others)
	if asksForShortcuts(q) {
		actions = append([]palItem{{kind: palShortcuts, label: "Change your shortcuts, in Settings", score: shortcutsScore}}, actions...)
	}
	actions = append(actions, others...)
	if q == "" {
		// Where A was comes first, so the palette and enter go back there.
		recent, rest := m.paletteRecentRows(sessions)
		// What an agent has just opened is above that, but never highlighted
		// first: enter goes where it always does.
		var top []palItem
		if !m.palette.command {
			top = m.openedPalette()
		}
		here, actions := m.paletteHere(actions)
		if len(recent) == 0 {
			rest, here = append(rest, here...), nil // somewhere to go is always first
		}
		return slices.Concat(top, recent, here, rest, projects, saved, actions, m.typedPaletteItems(q))
	}
	// The typed rows come last whatever else matches, as a button would.
	sessions = append(sessions, m.paletteFound()...)
	out := append(append(append(append(projects, saved...), sessions...), actions...), m.typedPaletteItems(q)...)
	return append(out, m.paletteSettings(q, actions)...)
}

// ---- projects and sessions ----

// squash is s in lower case with only its letters and digits, so "AB-642"
// and "ab642" are the same.
func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// matchScore is how well query matches text, or -1. A whole match ignoring
// case, spaces and dashes ("ab642" in "AB-642") scores like one in the text
// itself, above scattered letters.
func matchScore(query, text string) int {
	if query == "" {
		return 0
	}
	if s := fuzzy(query, text); s >= 0 && strings.Contains(strings.ToLower(text), strings.ToLower(query)) {
		return s
	}
	if sq := squash(query); sq != "" {
		if at := strings.Index(squash(text), sq); at >= 0 {
			score := 950 - at*10
			if at == 0 {
				score += 200
			}
			return score
		}
	}
	return fuzzy(query, text)
}

// wholeFromWord reports whether text has query whole from the start of one
// of its words, ignoring case, spaces and dashes: "ab642 for" is in "AB-642
// forum", "sforum" isn't in "plugins forum".
func wholeFromWord(query, text string) bool {
	sq := squash(query)
	if sq == "" {
		return false
	}
	inWord := false
	for i, r := range text {
		was := inWord
		inWord = unicode.IsLetter(r) || unicode.IsDigit(r)
		if inWord && !was && strings.HasPrefix(squash(text[i:]), sq) {
			return true
		}
	}
	return false
}

// bestMatch is the best of matchScore over texts, or -1.
func bestMatch(query string, texts ...string) int {
	best := -1
	for _, t := range texts {
		best = max(best, matchScore(query, t))
	}
	return best
}

// projectShort is the short name of a project: its ticket, else its name.
func (m *Model) projectShort(p protocol.ProjectInfo) string {
	if p.Ticket != "" && !isHome(p) {
		return p.Ticket
	}
	return projectLabel(m.projects, p)
}

// projectTitle is a project's name with its ticket in front, unless the
// name has it already.
func (m *Model) projectTitle(p protocol.ProjectInfo) string {
	name := projectLabel(m.projects, p)
	if p.Ticket == "" || isHome(p) || strings.Contains(strings.ToLower(name), strings.ToLower(p.Ticket)) {
		return name
	}
	return p.Ticket + " " + name
}

// paletteProjects are the project rows for q, in column 1's order or best
// match first.
func (m *Model) paletteProjects(q string) []palItem {
	var items []palItem
	for _, id := range barorder.ProjectRows(m.projects) {
		i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == id })
		p := m.projects[i]
		s := bestMatch(q, p.Name, p.Ticket, projectLabel(m.projects, p))
		if s < 0 {
			continue
		}
		label := m.projectTitle(p)
		if p.Repo != "" && !isHome(p) {
			label += " · " + repoLabel(m.projects, p.Repo)
		}
		mark, style := m.projectMark(p)
		it := palItem{kind: palProject, project: p.ID, label: label, right: mark, score: s}
		if mark != "" {
			it.mark = &style
		}
		items = append(items, it)
	}
	sortByScore(items)
	return items
}

// paletteSessions are the session rows for q: every session of every project
// (barorder.Rows leaves out the forum, main agent and harness), the
// window's project first, then column 1's order, then the top level's. A
// session matches on its name, key or its project's name or ticket.
func (m *Model) paletteSessions(q string) []palItem {
	number := -1
	if n, err := strconv.Atoi(q); err == nil && n >= 1 && strings.Trim(q, "0123456789") == "" {
		number = n
	}
	order := []string{m.viewed()}
	for _, id := range barorder.ProjectRows(m.projects) {
		if id != m.viewed() {
			order = append(order, id)
		}
	}
	if m.viewed() != "" {
		order = append(order, "")
	}
	now := m.now()
	var items []palItem
	for _, project := range order {
		pname, ptexts := "Top level", []string(nil)
		if i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == project }); project != "" && i >= 0 {
			p := m.projects[i]
			pname, ptexts = m.projectShort(p), []string{p.Name, p.Ticket, projectLabel(m.projects, p)}
		}
		for _, r := range barorder.Rows(m.allTabs, m.projects, project) {
			t, ok := m.tabInfo(r.Tab)
			if !ok {
				continue
			}
			s := sessionScore(q, t, ptexts)
			if project == m.viewed() && number > 0 && m.tabNumber(t.ID) == number {
				s = max(s, tabNumberScore)
			}
			if s < 0 {
				continue
			}
			mark, style := m.stateMark(t, now)
			it := palItem{kind: palSession, project: project, tabID: t.ID, label: titleAndKey(t) + " · " + pname, right: mark, score: s}
			if mark != "" {
				it.mark = &style
			}
			items = append(items, it)
		}
	}
	sortByScore(items)
	return items
}

// titleAndKey is a session's title with its key after it, unless the title has
// it already.
func titleAndKey(t protocol.TabInfo) string {
	name := tabTitle(t)
	if t.Key != "" && !strings.Contains(name, t.Key) {
		name += " " + t.Key
	}
	return name
}

// paletteRecentRows splits sessions into the last visited, newest first, and
// the rest. A project's harness can be among the visited though it has no
// session row.
func (m *Model) paletteRecentRows(sessions []palItem) (recent, rest []palItem) {
	shown := map[string]bool{}
	for _, id := range m.recentTabs() {
		if len(recent) == recentShown {
			break
		}
		var it palItem
		if i := slices.IndexFunc(sessions, func(it palItem) bool { return it.tabID == id }); i >= 0 {
			it = sessions[i]
		} else {
			t, ok := m.tabInfo(id)
			if !ok || !m.isHarness(t) {
				continue
			}
			it = palItem{kind: palSession, project: t.ProjectID, tabID: id, label: m.harnessName(t)}
			if mark, style := m.stateMark(t, m.now()); mark != "" {
				it.right, it.mark = mark, &style
			}
		}
		it.recent, shown[id] = true, true
		recent = append(recent, it)
	}
	for _, it := range sessions {
		if !shown[it.tabID] {
			rest = append(rest, it)
		}
	}
	return recent, rest
}

// hasState reports whether q starts a word for what a session is doing, which
// it can be searched by besides its name. One at work, or finished, that waits
// on the person has two.
func hasState(t protocol.TabInfo, q string) bool {
	return t.NeedsAttention() && strings.HasPrefix("waiting", q) ||
		(t.State == "working" || t.State == "done" || t.State == "paused") && strings.HasPrefix(t.State, q)
}

// stateScore ranks a session found by its state below one found by name.
const stateScore = 500

// sessionScore is how well q matches a session by its name, its project's
// name (which ranks below its own, never out) or its state; with several
// words, each has to match one of them. -1 is no match.
func sessionScore(q string, t protocol.TabInfo, project []string) int {
	one := func(q string) int {
		s := bestMatch(q, t.Name, tabTitle(t), t.Key)
		if ps := bestMatch(q, project...); ps >= 0 {
			s = max(s, max(ps-300, 0))
		}
		if len(q) >= 3 && hasState(t, strings.ToLower(q)) {
			s = max(s, stateScore)
		}
		return s
	}
	s := one(q)
	if words := strings.Fields(q); len(words) > 1 {
		worst := -1
		for _, w := range words {
			ws := one(w)
			if ws < 0 {
				return s
			}
			if worst < 0 || ws < worst {
				worst = ws
			}
		}
		s = max(s, worst)
	}
	return s
}

// palettePreview is the line under the list about the highlighted row: what
// its project is about, or what its session, or the main agent of a project
// nobody has described, is doing or asking.
func (m *Model) palettePreview(res []palItem) styledLine {
	if m.palette.sel < 0 || m.palette.sel >= len(res) {
		return nil
	}
	it := res[m.palette.sel]
	id := it.tabID
	if m.palette.split != nil && it.kind != palTakeOut && m.splitWith(id) >= 0 {
		return styledLine{{text: "In another split: it leaves that one and comes here", style: lipgloss.NewStyle().Foreground(m.theme.Muted)}}
	}
	if it.kind == palSetting || it.kind == palChoice {
		return styledLine{{text: m.paletteSettingSays(it), style: lipgloss.NewStyle().Foreground(m.theme.Muted)}}
	}
	if it.kind == palCommand {
		return styledLine{{text: m.commandSays(it), style: lipgloss.NewStyle().Foreground(m.theme.Muted)}}
	}
	if it.kind == palShortcuts {
		return styledLine{{text: "See what each key does, and give anything another key", style: lipgloss.NewStyle().Foreground(m.theme.Muted)}}
	}
	var none styledLine // that nobody has said what a project is about
	if it.kind == palFound && id == "" {
		does := "⏎ opens it again"
		if it.session != "" {
			does = "⏎ carries on with it"
		}
		return styledLine{{text: does, style: lipgloss.NewStyle().Foreground(m.theme.Muted)}}
	}
	if it.kind == palProject {
		about, set := m.projectAbout(it.project)
		if about != "" {
			return styledLine{{text: about, style: lipgloss.NewStyle().Foreground(m.theme.Text)}}
		}
		if !set {
			none = styledLine{{text: strings.TrimSuffix(noAbout, "."), style: lipgloss.NewStyle().Foreground(m.theme.Muted)}}
		}
		if i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == it.project }); i >= 0 {
			id = m.projects[i].Main
		}
	}
	t, ok := m.tabInfo(id)
	if !ok {
		return none
	}
	now := m.now()
	line := stateLine(m.theme, sessionFacts{Tab: t, Now: now})
	what := cleanWhole(t.NeedsYou)
	if what == "" {
		what = cleanWhole(t.Look)
	}
	if a := accountOf(t); what == "" && a.Now != "" {
		what = m.accountWords(t)
	}
	if what != "" {
		if len(line) > 0 {
			what = " · " + what
		}
		line = append(line, lineSeg{text: what, style: lipgloss.NewStyle().Foreground(m.theme.Text)})
	}
	if len(none) > 0 && len(line) > 0 {
		none = append(none, lineSeg{text: " · ", style: lipgloss.NewStyle().Foreground(m.theme.Muted)})
	}
	return append(none, line...)
}

// paletteProjectActions are "Open P's harness", forum, board, notes and changes for each
// project in projects (the project rows found) and for each project whose
// row has the query whole in it: "forum" lists every project's, "pin" none
// for the letters scattered in them. A project's name then the word finds
// its row too ("ab642 forum"), as the label's 's is in the way of that. The
// rows have their keys only for the window's project, where they go.
func (m *Model) paletteProjectActions(q string, projects []palItem) []palItem {
	found := map[string]bool{}
	for _, it := range projects {
		found[it.project] = true
	}
	var items []palItem
	for _, id := range barorder.ProjectRows(m.projects) {
		i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == id })
		p := m.projects[i]
		short := m.projectShort(p)
		add := func(it palItem, called ...string) {
			texts := []string{it.label}
			whole := strings.Contains(strings.ToLower(it.label), strings.ToLower(q))
			for _, name := range []string{short, m.projectTitle(p), cleanLine(p.Name)} {
				for _, word := range called {
					for _, plain := range []string{name + " " + word, "Open " + name + " " + word} {
						texts = append(texts, plain)
						whole = whole || wholeFromWord(q, plain)
					}
				}
			}
			if !found[id] && !whole {
				return
			}
			it.score = max(bestMatch(q, texts...), 0)
			items = append(items, it)
		}
		keyHere := func(a keys.Action) string {
			if id != m.viewed() {
				return ""
			}
			return shortPrefixKey(m.keymap.KeyFor(a))
		}
		if p.Main != "" {
			label := "Open " + possessive(short) + " harness"
			if isHome(p) {
				label = "Open " + repoAgentName(m.projects, p.Home)
			}
			add(palItem{kind: palHarness, project: id, label: label, right: keyHere(keys.Harness)}, "harness")
		}
		add(palItem{kind: palForum, project: id, label: "Open " + possessive(short) + " forum", right: keyHere(keys.Forum)}, "forum")
		add(palItem{kind: palBoard, project: id, label: "Open " + possessive(short) + " board", right: keyHere(keys.Board)}, "board")
		add(palItem{kind: palNotes, project: id, label: "Open " + possessive(short) + " notes", right: keyHere(keys.Notes)}, "notes")
		add(palItem{kind: palChanges, project: id, label: "Open " + possessive(short) + " changes", right: keyHere(keys.Changes)}, "changes")
		add(palItem{kind: palSettings, project: id, label: "Open " + possessive(short) + " project settings", right: keyHere(keys.ProjectSettings)}, "project settings", "settings")
	}
	return items
}

// possessive is name with 's, or only the apostrophe after an s.
func possessive(name string) string {
	if strings.HasSuffix(strings.ToLower(name), "s") {
		return name + "'"
	}
	return name + "'s"
}

// stateMark is the state at the right of a session's row and the colour it
// has, in one order for sessions and projects: ● purple when it needs you,
// ✗ red when it stopped on an error, ✦ purple when it flagged you, ◌ amber (with the time it has worked, when
// it says when it started) while it works, ✓ green once done, ‖ when A stopped it, nothing
// otherwise. The style holds only the foreground.
func (m *Model) stateMark(t protocol.TabInfo, now time.Time) (string, lipgloss.Style) {
	th := m.theme
	switch {
	case t.State == "needs_you" || t.NeedsYou != "":
		return "●", lipgloss.NewStyle().Foreground(th.NeedsYou)
	case t.State == "error":
		return "✗", lipgloss.NewStyle().Foreground(th.Red)
	case t.Look != "":
		return "✦", lipgloss.NewStyle().Foreground(th.NeedsYou)
	case t.State == "working":
		if t.Since == 0 {
			return "◌", lipgloss.NewStyle().Foreground(th.Working)
		}
		return "◌" + workingFor(now.Sub(time.Unix(t.Since, 0))), lipgloss.NewStyle().Foreground(th.Working)
	case mostlyDone(t) > 0:
		return doneMark(mostlyDone(t)), lipgloss.NewStyle().Foreground(th.Running)
	case t.State == "done":
		return "✓", lipgloss.NewStyle().Foreground(th.Done)
	case t.State == "paused":
		return "‖", lipgloss.NewStyle().Foreground(th.Muted)
	}
	return "", lipgloss.NewStyle()
}

// projectMark is the state at the right of a project's row, from 0B's
// counts and in stateMark's order: ●n when some session needs you, ✦n for
// the ones that flagged you, ◌n for the working, ✓ when all are done, else
// nothing.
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

// heldRow is the palette's highlighted row, and which palette it was in.
type heldRow struct {
	in *palette
	it palItem
}

// paletteHeld is the highlighted row as msg arrives, when msg isn't A's own:
// what they type or click moves the highlight itself.
func (m *Model) paletteHeld(msg tea.Msg) heldRow {
	switch msg := msg.(type) {
	case serverMsg:
		if msg.msg.Type == protocol.TypeFind && m.palette != nil && m.repicks(msg.msg) {
			return heldRow{} // historyFound picks the best of what came
		}
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
		return heldRow{}
	}
	if m.palette == nil {
		return heldRow{}
	}
	res := m.paletteResults()
	if m.palette.sel < 0 || m.palette.sel >= len(res) {
		return heldRow{}
	}
	return heldRow{m.palette, res[m.palette.sel]}
}

// paletteKeep puts the highlight back on held's row, wherever the list has it
// now, or on the best match when it has gone.
func (m *Model) paletteKeep(held heldRow) {
	if held.in == nil || held.in != m.palette {
		return
	}
	res, was := m.paletteResults(), held.it
	at := slices.IndexFunc(res, func(it palItem) bool {
		return it.kind == was.kind && it.project == was.project && it.opens == was.opens && (it.tabID == was.tabID || it.opens != "") && it.action == was.action &&
			it.closed == was.closed && it.session == was.session && it.setting == was.setting && it.choice == was.choice && it.saved == was.saved
	})
	if at < 0 {
		at = m.paletteBest(res)
	}
	m.palette.sel = at
}

// paletteBest is the row to highlight: the best score, the earliest row (so
// a tab) winning a tie. The row about what was just opened is never it while
// there's another, nor is what can be done here: enter goes somewhere.
func (m *Model) paletteBest(res []palItem) int {
	best := max(slices.IndexFunc(res, func(it palItem) bool { return it.kind != palOpened && it.here == "" }), 0)
	for i, it := range res {
		if it.score > res[best].score {
			best = i
		}
	}
	return best
}

// otherWordsScore is under what a name with the query in it gets, and over a
// session that only once said it. One of an action's initials is under all of
// those.
const (
	otherWordsScore = 450
	initialsScore   = 50
)

// actionScore is how well query matches a, which is called label: by its name
// or what it was called before, else by other words for it. -1 is no match.
func actionScore(query string, a keys.Action, label string) int {
	score := nameScore(query, label)
	for _, was := range a.OldLabels() {
		score = max(score, nameScore(query, was))
	}
	return max(score, otherWords(query, a, label))
}

// nameScore scores an action's name that has query whole in it, typed with its
// spaces or without, or words that start with its letters, one after the other
// ("cmu" for "Catch me up"). Letters that are only somewhere in the name find
// too much: "theme" is in "Split with the project harness".
func nameScore(query, name string) int {
	if query == "" || strings.Contains(strings.ToLower(name), strings.ToLower(query)) {
		return fuzzy(query, name)
	}
	if wholeFromWord(query, name) {
		return matchScore(query, name)
	}
	var initials []rune
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' }) {
		initials = append(initials, []rune(w)[0])
	}
	if q := strings.ToLower(query); len([]rune(q)) > 1 && strings.Contains(string(initials), q) {
		return initialsScore
	}
	return -1
}

// otherWords scores a by the other words for it: each word of query has to be
// the start of one of them or of one in its name. It's -1 when one isn't, or the
// query is too short to tell.
func otherWords(query string, a keys.Action, label string) int {
	asked := strings.Fields(strings.ToLower(query))
	if len([]rune(strings.Join(asked, ""))) < 3 {
		return -1
	}
	has := strings.Fields(strings.ToLower(a.OtherWords() + " " + label))
	for _, q := range asked {
		one := q // "todos" is a todo
		if len(q) > 3 {
			one = strings.TrimSuffix(q, "s")
		}
		if !slices.ContainsFunc(has, func(w string) bool { return strings.HasPrefix(w, q) || w == one }) {
			return -1
		}
	}
	return otherWordsScore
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

// paletteKey handles a key while the palette is open; false is an esc that
// closes it.
func (m *Model) paletteKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	p := m.palette
	k := msg.String()
	before := p.input.Value()
	res := m.paletteResults()
	switch {
	case p.choosing != nil && (k == openOnlyKey || k == closedOnlyKey || k == typedKey || k == "tab" || k == "shift+tab"):
	case k == openOnlyKey:
		m.paletteFilter(openOnly)
	case k == closedOnlyKey:
		m.paletteFilter(closedOnly)
	case k == "tab":
		m.paletteSection(res, 1)
	case k == "shift+tab":
		m.paletteSection(res, -1)
	case k == "ctrl+j":
		m.paletteMove(res, keys.Down)
	case k == "ctrl+k":
		m.paletteMove(res, keys.Up)
	case k == copyCommandKey:
		if p.sel >= 0 && p.sel < len(res) && res[p.sel].kind == palCommand {
			return true, m.copyFromPalette(res[p.sel])
		}
	case k == typedKey:
		if at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palTyped }); at >= 0 {
			p.sel = at
			return true, m.paletteAccept(res)
		}
	default:
		if move, handled := m.paletteNav(k); handled {
			if move != 0 {
				m.paletteMove(res, move)
			}
			break
		}
		if k == "esc" && p.choosing != nil && before == "" {
			m.paletteUnchoose()
			return true, nil
		}
		switch p.input.Feed(k, msg.Text) {
		case Accepted:
			return true, m.paletteAccept(res)
		case Cancelled:
			if p.choosing != nil {
				m.paletteUnchoose()
				return true, nil
			}
			return false, nil
		}
	}
	if p.input.Value() != before {
		m.paletteTyped()
	}
	return true, nil
}

// paletteNav turns k into a move of the results. handled is true when k was
// a move key (even one still waiting for its second key); the query gets
// every other key. Letters move the results only while a vim query is in
// normal mode.
func (m *Model) paletteNav(k string) (move keys.Move, handled bool) {
	p := m.palette
	switch k {
	case "enter", "esc", "left", "right", "home", "end":
		return 0, false // the query's own: the last four move its cursor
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
	p.history.moved = true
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
// as they're listed, wrapping round.
func (m *Model) paletteSection(res []palItem, step int) {
	p := m.palette
	p.history.moved = true
	var starts []int
	cur := 0
	for i, it := range res {
		if i == 0 || res[i-1].group() != it.group() {
			starts = append(starts, i)
		}
		if i == p.sel {
			cur = len(starts) - 1
		}
	}
	if len(starts) > 0 {
		p.sel = starts[(cur+step+len(starts))%len(starts)]
	}
}

// paletteAccept goes to the highlighted project or session, opens its
// harness, forum, board or notes, or runs the highlighted action, as its key would.
// The palette closes first, so its closing never takes focus back from where
// the row went.
func (m *Model) paletteAccept(res []palItem) tea.Cmd {
	sel := m.palette.sel
	if sel >= 0 && sel < len(res) && res[sel].stale && !m.palette.history.moved {
		return nil // only there until the server answers for what's typed now
	}
	if sel >= 0 && sel < len(res) && res[sel].kind == palSetting && m.paletteChoose(res[sel]) {
		return nil
	}
	split, choosing := m.palette.split, m.palette.choosing
	m.CloseFloat()
	if sel < 0 || sel >= len(res) {
		if split != nil && len(m.sidesFor("", split.at)) == 0 {
			m.notice = noPaneRoom
		}
		return nil
	}
	it := res[sel]
	if split != nil {
		m.splitPicked(split.at, it)
		return nil
	}
	if it.kind == palFound {
		if !m.isTab(it.tabID) {
			m.askReopenOf(protocol.Message{Tab: it.closed, Session: it.session})
			return nil
		}
		it.kind = palSession
	}
	switch it.kind {
	case palProject:
		return m.intoProject(it.project)
	case palSession:
		if !m.isTab(it.tabID) {
			return nil
		}
		if it.tabID == m.mainAgentOf(it.project) {
			m.view("", it.project)
		}
		cmd := m.SelectTab(it.tabID)
		m.Focus(BlockTerminal)
		return cmd
	case palHarness:
		m.view("", it.project) // asked for by name, so it lists its own project
		return m.GoToFixed(it.project, "harness")
	case palForum:
		return m.GoToFixed(it.project, "forum")
	case palBoard:
		return m.GoToFixed(it.project, "board")
	case palNotes:
		return m.GoToFixed(it.project, "notes")
	case palChanges:
		return m.goToChanges(it.project, "")
	case palSettings:
		return m.openProjectSettings(it.project)
	case palSetting:
		return m.openPlaceOn(it.setting, true)
	case palCommand:
		if c, ok := m.savedCommand(it.project, it.saved); ok {
			return m.openCommand(it.project, c)
		}
	case palShortcuts:
		return m.openPlaceOn(settingRow{key: "keys"}.id(), false)
	case palChoice:
		m.paletteChose(choosing.row, it.choice)
	case palOpened:
		return m.awayFromHere(m.goToOpened)
	case palTyped:
		m.runPluginTyped(string(it.action), it.arg)
	default:
		if it.arg != "" && it.action == keys.RenameTab && m.shell.float == nil {
			if name := unseen.TypedLine(it.arg); name != "" && m.focused != "" && !m.staysPut(m.focused) {
				m.send(protocol.Message{Type: protocol.TypeRename, Tab: m.focused, Name: name})
			}
			return nil
		}
		return m.do(it.action)
	}
	return nil
}

// ---- drawing ----

// paletteRect is where the palette and help go once they have eased in:
// FloatMedium over the terminal area.
func (m *Model) paletteRect() (x, y, w, h int) {
	_, term := m.floatAreas()
	r := FloatMedium(term)
	return r.X, r.Y, r.W, r.H
}

// paletteSaidRoom is how wide a row's second line can be in a palette w wide.
func paletteSaidRoom(w int) int { return max(w-6, 1) }

// paletteRows is how many lines of results the box has, leaving two for the
// rule and the preview line under them.
func (m *Model) paletteRows() int {
	_, _, _, h := m.paletteRect()
	return max(headedRows(h)-2, 1)
}

type palLine struct {
	header string // a section's title, or "" for a result
	item   int
	said   bool // the result's second line, what was said
}

// paletteLines is the list as drawn: a title above each section that has rows.
func paletteLines(res []palItem) []palLine {
	var out []palLine
	for i, it := range res {
		if i == 0 || res[i-1].group() != it.group() {
			header := paletteHeadings[it.group()]
			if it.here != "" {
				header = it.here
			}
			if it.kind == palChoice {
				header = strings.ToUpper(it.said)
			}
			out = append(out, palLine{header: header, item: -1})
		}
		out = append(out, palLine{item: i})
		if it.said != "" && it.kind != palChoice {
			out = append(out, palLine{item: i, said: true})
		}
	}
	return out
}

// paletteList is paletteLines with a blank row between sections while the
// palette has room for them.
func (m *Model) paletteList(res []palItem) []palLine {
	lines := paletteLines(res)
	var out []palLine
	for i, l := range lines {
		if i > 0 && l.header != "" {
			out = append(out, palLine{item: -1})
		}
		out = append(out, l)
	}
	if len(out) > m.paletteRows() {
		return lines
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
	lines := m.paletteList(res)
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
	if sel+1 < len(lines) && lines[sel+1].said {
		sel++
	}
	if sel >= p.top+rows {
		p.top = sel - rows + 1
	}
	p.top = max(min(p.top, len(lines)-rows), 0)
}

// paletteClick picks the palette row at window cell x, y; a group's
// heading and the query do nothing.
func (m *Model) paletteClick(x, y int) tea.Cmd {
	px, py, pw, _ := m.paletteRect()
	row := y - (py + headedBoxTop)
	if x <= px || x >= px+pw-1 || row < 0 || row >= m.paletteRows() {
		return nil
	}
	res := m.paletteResults()
	lines := m.paletteList(res)
	at := m.palette.top + row
	if at >= len(lines) || lines[at].item < 0 {
		return nil
	}
	m.palette.sel = lines[at].item
	return m.paletteAccept(res)
}

// paletteWheel scrolls the palette's list delta rows, + down, keeping the
// highlighted row in view.
func (m *Model) paletteWheel(delta int) {
	p := m.palette
	p.history.moved = true
	lines := m.paletteList(m.paletteResults())
	rows := m.paletteRows()
	p.top = max(min(p.top+delta, len(lines)-rows), 0)
	// A row in view with its section title in view too, so the palette's
	// own scrolling leaves the list where the wheel put it.
	shown := func(i int) bool {
		return i >= p.top && i < p.top+rows && lines[i].item >= 0 && (i == 0 || lines[i-1].header == "" || i-1 >= p.top)
	}
	if at := slices.IndexFunc(lines, func(l palLine) bool { return l.item == p.sel }); at >= 0 && shown(at) {
		return
	}
	for i := range lines {
		if shown(i) {
			p.sel = lines[i].item
			if delta > 0 {
				return // the first row in view, scrolling down
			}
		}
	}
}

// paletteHead is the right of the palette's title row in inner columns
// (the filter that's on, and "normal" while the query is in vim's normal mode), left out when the query
// needs the room, and the columns the query has.
func (m *Model) paletteHead(inner int) (right string, room int) {
	var parts []string
	if h := m.palette.history; h.only != "" {
		parts = append(parts, h.only+" only")
	}
	if m.palette.history.looking {
		parts = append(parts, "looking through conversations")
	} else if m.palette.history.reading {
		parts = append(parts, "still reading old sessions")
	}
	if m.palette.input.Normal() {
		parts = append(parts, "normal")
	}
	return headRoom(inner, strings.Join(parts, " · "))
}

// noPull is said under a pull request's link once the conversations have been read
// for it and none has it.
const noPull = "Found no session with this pull request"

// paletteAsks is in the palette's query while it's empty.
const paletteAsks = "Search sessions, projects and commands"

// paletteBox draws the palette at its full size.
func (m *Model) paletteBox() string {
	p := m.palette
	t := m.theme
	_, _, w, h := m.paletteRect()
	inner := max(w-4, 1)
	base := lipgloss.NewStyle().Background(t.Raised)
	text, muted := base.Foreground(t.Text), base.Foreground(t.Muted)

	right, room := m.paletteHead(inner)
	_, shown := queryView(p.input, room)
	left := base.Foreground(m.theme.Focus).Render("⌕") + base.Render(" ") + text.Render(shown)
	if p.input.Value() == "" {
		// The cursor is on its first cell.
		asks := paletteAsks
		if p.split != nil {
			asks = m.splitAsks()
		} else if p.choosing != nil {
			asks = "Choose one"
		}
		left += muted.Render(ansi.Truncate(asks, max(room, 0), "…"))
	}

	var rows []string
	res := m.paletteResults()
	lines := m.paletteList(res)
	for i := p.top; i < len(lines) && len(rows) < m.paletteRows(); i++ {
		l := lines[i]
		if l.header != "" {
			title := l.header
			if title == paletteHeadings[paletteCommands] {
				title = m.commandsHeading(m.viewed())
			}
			rows = append(rows, base.Render(" ")+muted.Bold(true).Render(title))
			continue
		}
		if l.item < 0 {
			rows = append(rows, "")
			continue
		}
		it := res[l.item]
		leftStyle, rightStyle, gap := text, muted, base
		if l.item == p.sel {
			bg := lipgloss.NewStyle().Background(t.Selected)
			leftStyle, rightStyle, gap = bg.Foreground(t.Text).Bold(true), bg.Foreground(t.Muted), bg
		}
		if it.dim {
			leftStyle = leftStyle.Foreground(t.Muted).Bold(false)
		}
		if l.said {
			room := paletteSaidRoom(w)
			said := saidRow(it.said, strings.Fields(strings.ToLower(m.paletteQuery())), room, rightStyle, leftStyle.Bold(true))
			pad := max(room-ansi.StringWidth(said), 0)
			rows = append(rows, gap.Render("   ")+said+gap.Render(strings.Repeat(" ", pad+1)))
			continue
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
	if len(res) == 0 {
		none := "No matches"
		if p.history.looking {
			none = "Looking through conversations, newest first"
		}
		if p.split != nil && len(m.sidesFor("", p.split.at)) == 0 {
			none = noPaneRoom
		}
		rows = append(rows, base.Render(" ")+muted.Render(none))
	}
	if h := p.history; h.link && h.looked && h.only == "" && len(h.found) == 0 && len(rows) < m.paletteRows() {
		rows = append(rows, base.Render(" ")+muted.Render(noPull))
	}
	for len(rows) < m.paletteRows() {
		rows = append(rows, "")
	}
	preview := base.Render(" ")
	for _, seg := range m.palettePreview(res).fit(max(w-4, 1)) {
		preview += seg.style.Background(t.Raised).Render(seg.text)
	}
	rows = append(rows, base.Foreground(t.Border).Render(strings.Repeat("─", max(w-2, 1))), preview)
	return m.headedBox(left, right, rows, w, h)
}

// ---- the box the palette and help are drawn in ----

// A headed box has its title row, then a rule, inside its border: the title
// starts at headedBoxX, headedBoxY and the rows under the rule at
// headedBoxTop.
const (
	headedBoxX   = 2
	headedBoxY   = 1
	headedBoxTop = 3
)

// queryPrompt is the columns a query's prompt takes: the key and a space.
const queryPrompt = 2

// headedRows is the rows under the rule in a headed box h tall.
func headedRows(h int) int { return max(h-headedBoxTop-1, 1) }

// headRoom is right, left out when inner columns can't hold it and a query
// worth typing in, and the columns a query has beside it.
func headRoom(inner int, right string) (string, int) {
	room := inner - queryPrompt - ansi.StringWidth(right) - 2
	if right == "" || room < 10 {
		return "", max(inner-queryPrompt, 1)
	}
	return right, room
}

// headedBox draws a w by h box on the raised background in the focus
// colour (S09, S10): left, styled, and right, dim, in its title row, a
// rule, then rows, styled, each starting at the border.
func (m *Model) headedBox(left, right string, rows []string, w, h int) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	inner := max(w-2, 1)
	keysAt := max(inner-2-ansi.StringWidth(right), 0)
	head := base.Render(" ") + fitStyled(left, keysAt, base) + base.Foreground(t.Muted).Render(right)
	out := []string{head, base.Foreground(t.Border).Render(strings.Repeat("─", inner))}
	out = append(out, rows...)
	for i := range out {
		out[i] = fitStyled(out[i], inner, base)
	}
	for len(out) < h-2 {
		out = append(out, base.Render(strings.Repeat(" ", inner)))
	}
	out = out[:max(min(len(out), h-2), 1)]
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(m.theme.Focus).BorderBackground(t.Raised).Render(strings.Join(out, "\n"))
}

// queryView is the part of a query that fits in room cells, and where the
// cursor is in it.
func queryView(in *Input, room int) (cursor int, shown string) {
	runes := []rune(in.Value())
	before := ansi.StringWidth(string(runes[:min(in.Cursor(), len(runes))]))
	offset := max(before-(room-1), 0)
	shown = ansi.Truncate(ansi.TruncateLeft(string(runes), offset, ""), room, "")
	return before - offset, shown
}
