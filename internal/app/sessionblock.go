package app

// This file is the Session block, column 2 under the list: a summary of the
// open session, the same height for each (sessionlines.go has the lines),
// and the question it asks before the session is closed.

import (
	"cmp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
)

// sessionMinRows is the height, border included, the block can always have when
// it's open, and sessionOpenMax the most while it hasn't the keys.
// sessionUsualMax is the most with them, before half of column 2 is more.
const (
	sessionMinRows  = 7
	sessionUsualMax = 11
	sessionOpenMax  = 18
)

// unbounded is a height no block's lines reach.
const unbounded = 1 << 16

// keptFlag is what a flag that has gone out said, and when it was set.
type keptFlag struct {
	text string
	at   int64
}

// keepFlags keeps what a flag said when it goes out as the user opens its session,
// with nothing left stuck: the Session block goes on saying it until they type
// there, or its Claude works again, answered some other way, or a session clears
// the flag as settled. One they had been to already goes out because it's settled
// or dismissed. old is the tabs before.
func (m *Model) keepFlags(old []protocol.TabInfo) {
	kept := map[string]keptFlag{}
	for _, t := range m.allTabs {
		if t.Look != "" {
			continue // the tab says it itself
		}
		f := m.shell.flags[t.ID]
		if i := tabIndex(old, t.ID); i >= 0 && old[i].Look != "" && !old[i].LookSeen {
			f = keptFlag{old[i].Look, old[i].LookAt}
		}
		if t.LookCleared != 0 && t.LookCleared >= f.at {
			continue
		}
		if f.text != "" && !(t.State == "working" && t.Since > f.at) {
			kept[t.ID] = f
		}
	}
	m.shell.flags = kept
}

// closeAgainAfter is how long a session the block has closed can't be
// closed again: the server has it, and takes the tab away soon.
const closeAgainAfter = 5 * time.Second

// closeRest is how long x rests after a close, from its last press: a
// second press, or the key held down, would close the next session.
const closeRest = 700 * time.Millisecond

// sessionBlock is the Session block. Its close question is about tab, and
// goes when another session opens or focus moves off the block (sync).
type sessionBlock struct {
	emptyBlock
	open      bool // it shows all it has to say with or without the keys
	tab       string
	asking    bool    // the close question is up
	closeBack BlockID // where focus goes once it's answered
	closed    string  // the last session it closed, and when
	closedAt  time.Time
	rest      time.Time // when x was last pressed in the rest after a close
}

// highlighted is the tab of the row column 2's cursor is on, and whether
// it's a harness's row. A variable so tests can say.
var highlighted = func(m *Model) (tab string, harness bool) { return m.shell.list.Highlighted(m) }

func newSessionBlock() *sessionBlock { return &sessionBlock{} }

func (*sessionBlock) Title(m *Model) (left, right string) { return "SESSION", "" }

// whole reports whether the block shows all it has to say, and not its line or
// two (sessionshort.go).
func (b *sessionBlock) whole(m *Model) bool { return b.open || m.shell.focus == BlockSession }

// only reports whether tab is the one agent of the project in the list, whose
// summary is then about the same work.
func (*sessionBlock) only(m *Model, tab string) bool {
	one, ok := m.onlyAgent(m.viewed())
	return ok && one.ID == tab
}

// Rows is a line or two, the same for every session so that the list keeps its
// height, and the rows of what one asks. Open, it's the rows it has something for,
// up to three eighths of column 2 or 18, as the project's summary comes first.
// While it has the keys that's up to half of column 2 (11 rows if that is more),
// and its close question's rows while that's up.
// The block doesn't show with Everything picked, as column 2 is all lists
// then, nor in a window too narrow for both columns whole.
func (b *sessionBlock) Rows(m *Model, w, avail int) int {
	if !b.shows(m) {
		return -1
	}
	b.sync(m)
	least := 2
	if b.only(m, b.about(m)) {
		least = 1
	}
	rows := max(len(b.summary(m, w-4, unbounded)), least) + 2
	switch {
	case m.shell.focus == BlockSession:
		rows = min(rows, max(sessionUsualMax, avail/2))
	case b.open:
		rows = min(rows, max(avail*3/8, sessionMinRows), sessionOpenMax)
	}
	if b.asking {
		if f, ok := b.facts(m); ok {
			rows = max(rows, len(closeLines(m, f, w-4))+2)
		}
	}
	return rows
}

// shows reports whether the block is on screen.
func (*sessionBlock) shows(m *Model) bool {
	return m.shellLayout().Mode == layout.ShellFull && m.shell.scope != ScopeEverything
}

// about is the tab the block describes: the open one, or the harness whose
// row is highlighted, as landing on that row doesn't open it. "" when
// there's none, as with the Changes page in the panel.
func (*sessionBlock) about(m *Model) string {
	if m.changesUp() {
		return ""
	}
	if tab, harness := highlighted(m); harness {
		return tab
	}
	return m.Selection().Tab
}

// facts is what the window knows of the session the block is about; false
// when it isn't one (nothing, the forum, the board).
func (b *sessionBlock) facts(m *Model) (sessionFacts, bool) {
	t, ok := m.tabInfo(b.about(m))
	if !ok || t.Kind == "forum" || t.Kind == "board" || t.Kind == "notes" {
		return sessionFacts{}, false
	}
	return m.factsOf(t), true
}

// factsOf is what the window knows of tab t, as the block and the record
// draw it.
func (m *Model) factsOf(t protocol.TabInfo) sessionFacts {
	t.Look = cmp.Or(t.Look, m.shell.flags[t.ID].text)
	f := sessionFacts{Tab: t, Num: m.tabNumber(t.ID), Home: m.home, Now: m.now(), Projects: m.projects, SummariesOff: m.summariesOff, Same: m.samePlaces(t), Low: m.set.TokenUse == string(spend.Low), CarryAt: m.carryFor(t.ProjectID), AsksClosing: m.set.AskClosingQuestions}
	f.Main = t.Role == "harness" || slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.Main == t.ID })
	for _, d := range m.TabBadges(t.ID) {
		if d.Plugin == decisionsPlugin {
			f.Badge = d.Text
		}
	}
	for _, d := range t.Decorations {
		if d.Slot == "tab.label" { // the server keeps one a tab
			f.Label = lineSeg{text: cleanLine(d.Text), style: lipgloss.NewStyle().Foreground(m.decorationColour(d.Style))}
		}
	}
	f.WaitedFor = m.waitedFor(t)
	return f
}

// sync drops the close question when it's about a session the block isn't
// about any more or the block has lost focus.
func (b *sessionBlock) sync(m *Model) {
	tab := b.about(m)
	if tab != b.tab || m.shell.focus != BlockSession {
		b.tab, b.asking = tab, false
	}
}

// Focusable is when the block shows and has a session to describe.
func (b *sessionBlock) Focusable(m *Model) bool {
	_, ok := b.facts(m)
	return ok && b.shows(m)
}

// Focused starts with no question up.
func (b *sessionBlock) Focused(m *Model, from BlockID) {
	b.tab, b.asking = b.about(m), false
}

// summary is the session's lines, h at most, w wide: what the block says
// when no question is up. It's the lines Rows measures and View and Mouse
// use.
func (b *sessionBlock) summary(m *Model, w, h int) []styledLine {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	f, ok := b.facts(m)
	if !ok {
		text := "Pick a session to see it here"
		if _, open := m.openTab(); !open {
			text = "Nothing open"
		}
		if _, harness := highlighted(m); harness {
			text = "This harness isn't open"
		}
		return []styledLine{styledLine{{text: text, style: muted}}.fit(w)}
	}
	if !b.whole(m) {
		return cutTo(shortLines(m.theme, f, w, b.only(m, f.Tab.ID)), h)
	}
	// Rows makes room for all of it, and with few rows blockLines cuts as if there were none.
	if all := blockLines(m.theme, f, w, unbounded); len(all) <= h {
		return all
	}
	return blockLines(m.theme, f, w, h)
}

// lines is what's drawn inside the block, h lines w wide: the session's
// summary, or the close question.
func (b *sessionBlock) lines(m *Model, w, h int) []styledLine {
	b.sync(m)
	if f, ok := b.facts(m); ok && b.asking {
		return cutTo(closeLines(m, f, w), h)
	}
	return b.summary(m, w, h)
}

func (b *sessionBlock) View(m *Model, w, h int, focused bool) string {
	var out []string
	for _, l := range b.lines(m, w-2, h) {
		out = append(out, " "+l.render())
	}
	return m.spin(strings.Join(out, "\n"))
}

// Hints are what the block's keys do while it has focus.
func (b *sessionBlock) Hints(m *Model) []Hint {
	b.sync(m)
	if b.asking {
		return []Hint{{Key: "y", Label: "close", Action: keys.CloseTab}, {Key: "n", Label: "keep it", Action: keys.ListBack}}
	}
	f, _ := b.facts(m)
	kind := kindOf(f.Tab, f.Main)
	out := []Hint{{Key: "⏎", Label: "open", Action: keys.ListOpen}}
	if kind != kindShell {
		out = append(out, Hint{Key: "o", Label: "record", Action: keys.Record})
	}
	if kind != kindShell && len(f.Tab.Points) > 0 {
		out = append(out, Hint{Key: pointsKey, Label: "your points", Press: pointsKey})
	}
	if kind != kindHarness {
		out = append(out, Hint{Key: "x", Label: "close", Action: keys.CloseTab})
	}
	if key := shortPrefixKey(m.keymap.KeyFor(keys.LooseEnds)); key != "" && mostlyDone(f.Tab) > 0 {
		out = append(out, Hint{Key: key, Label: "loose ends", Action: keys.LooseEnds})
	}
	if key := shortPrefixKey(m.keymap.KeyFor(keys.ClearAgentNotes)); key != "" && kind != kindShell && len(f.Tab.AgentNotes) > 0 {
		out = append(out, Hint{Key: key, Label: "clear Claude's notes", Action: keys.ClearAgentNotes})
	}
	up := "k"
	if !m.set.Vim {
		up = "↑"
	}
	return append(out, Hint{Key: up, Label: "back to list", Action: keys.ListUp}, Hint{Key: "esc", Label: "back to session", Action: keys.ListBack})
}

// Key opens the user's points, and takes every key while the close question is up: y
// closes, n and esc keep, the rest do nothing.
func (b *sessionBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	b.sync(m)
	if !b.asking {
		if f, ok := b.facts(m); ok && k.String() == pointsKey && len(f.Tab.Points) > 0 {
			return true, m.openPoints(f.Tab.ID)
		}
		return false, nil
	}
	switch k.String() {
	case "y":
		return true, b.answer(m, true)
	case "n", "esc":
		return true, b.answer(m, false)
	}
	return true, nil
}

// Do opens the session, opens Claude's record and closes the session.
// There's nothing below the block, and up goes back to the list.
func (b *sessionBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	b.sync(m)
	f, ok := b.facts(m)
	if !ok {
		return false, nil
	}
	if b.asking {
		// Only a click on the bottom bar's y or n comes here.
		switch a {
		case keys.CloseTab:
			return true, b.answer(m, true)
		case keys.ListBack:
			return true, b.answer(m, false)
		}
		return true, nil
	}
	switch a {
	case keys.ListOpen:
		var cmd tea.Cmd
		if m.Selection().Tab != f.Tab.ID {
			cmd = m.SelectTab(f.Tab.ID)
		}
		m.Focus(BlockTerminal)
		return true, cmd
	case keys.ListDown:
	case keys.Record:
		if kindOf(f.Tab, f.Main) != kindShell || otherAgent(f.Tab) {
			return true, m.OpenRecord(f.Tab.ID)
		}
	case keys.CloseTab:
		if !f.Main {
			return true, b.AskClose(m, f.Tab.ID)
		}
		m.staysPut(f.Tab.ID)
	default:
		return false, nil
	}
	return true, nil
}

// Mouse runs what's under a click: the open decisions, or an answer to the
// close question.
func (b *sessionBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	r, ok := m.blockRect(BlockSession)
	if !ok {
		return nil
	}
	lines := b.lines(m, r.W-4, r.H-2)
	if e.Y < 0 || e.Y >= len(lines) {
		return nil
	}
	var a keys.Action
	switch lines[e.Y].actAt(e.X - 1) {
	case actDecisions:
		// The overlay is about the open session.
		if m.Selection().Tab == b.tab {
			m.unpress()
			return m.openDecisions()
		}
		return nil
	case actPoints:
		m.unpress()
		return m.openPoints(b.tab)
	case actTour:
		m.unpress()
		return m.toggleTour(b.tab)
	case actLoose:
		m.unpress()
		return m.toggleLoose(b.tab)
	case actWaits:
		m.unpress()
		return m.toggleWhoWaits()
	case actTokenUse:
		m.unpress()
		return m.openTokenUse()
	case actRecord:
		m.unpress()
		return m.OpenRecord(b.tab)
	case actClose:
		a = keys.CloseTab
	case actKeep:
		a = keys.ListBack
	default:
		return nil
	}
	_, cmd := b.Do(m, a, 1)
	return cmd
}

// closeBody is what closing the session does, in a sentence or two: what
// its agent is in the middle of, its open decisions, and what stays.
func closeBody(f sessionFacts) string {
	t := f.Tab
	if !hasClaude(t) && t.OtherAgent == "" {
		says := append(closeWaits(t, f.WaitedFor), "Its program stops.")
		if startedAgent(t) {
			says = append(says, agentCarriesOn)
		}
		return strings.Join(says, " ")
	}
	var says []string
	span := ""
	if s := sinceFor(t, f.Now); s != "" {
		span = " (" + s + ")"
	}
	switch {
	case t.State == "error":
		says = append(says, "It "+stoppedText(t)+".")
	case t.State == "paused":
		says = append(says, "You stopped it part way through.")
	case asksUser(t):
		says = append(says, "It has "+unanswered+span+".")
	case t.NeedsAttention() || t.NeedsYou != "":
		says = append(says, "It needs you"+span+".")
	case t.State == "working":
		says = append(says, "It's working"+span+".")
	}
	says = append(says, closeWaits(t, f.WaitedFor)...)
	if n := mostlyDone(t); n > 0 {
		says = append(says, "It left "+plural(n, "loose end")+".")
	}
	if n := openDecisions(f.Badge); n > 0 {
		says = append(says, "It has "+plural(n, "open decision")+".")
	}
	switch {
	case startedAgent(t):
		says = append(says, "Its program stops. "+agentCarriesOn)
	case !hasClaude(t):
		says = append(says, "Its program stops.")
	case t.Record != nil:
		says = append(says, "Claude stops; its record stays.")
	default:
		says = append(says, "Claude stops; its session can be resumed later.")
	}
	return strings.Join(says, " ")
}

// unanswered is what a session that asksUser has.
const unanswered = "a question you haven't answered"

// asksUser reports whether t's agent has a question up, in a box or in chat.
func asksUser(t protocol.TabInfo) bool { return t.State == "needs_you" }

// closeLines is the close question in the block (W3), w wide.
func closeLines(m *Model, f sessionFacts, w int) []styledLine {
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	lines := []styledLine{styledLine{{text: "Close " + sessionName(m.projects, f.Tab) + "?", style: text.Bold(true)}}.fit(w)}
	for _, l := range strings.Split(ansi.Wrap(closeBody(f), w, ""), "\n") {
		lines = append(lines, styledLine{{text: l, style: text}})
	}
	return append(lines, styledLine{
		{text: "y close", style: muted, act: actClose}, {text: hintSep, style: muted}, {text: "n keep it", style: muted, act: actKeep},
	}.fit(w))
}

// AskClose closes tab, asking first when its Claude is in the middle of
// something or a program runs in it: in the Session block when that shows
// the tab (focus goes there, and back once it's answered), else in a
// pop-up. A finished session with nothing waiting for A, or a tab with
// nothing running, closes straight away. x on a row of column 2 and on the block both come here.
func (b *sessionBlock) AskClose(m *Model, tab string) tea.Cmd {
	t, ok := m.tabInfo(tab)
	if !ok || tab == b.closed && m.now().Sub(b.closedAt) < closeAgainAfter {
		return nil
	}
	if now := m.now(); now.Sub(b.rest) < closeRest {
		b.rest = now
		return nil
	}
	f := m.factsOf(t)
	_, waits := openWait(t)
	waiting := t.NeedsYou != "" || t.Look != "" || openDecisions(f.Badge) > 0 || waits || f.WaitedFor > 0 || mostlyDone(t) > 0
	if t.State == "done" && !waiting || !t.Running {
		return b.closeNow(m, tab)
	}
	if !b.Focusable(m) || m.Selection().Tab != tab {
		m.ask("Close "+sessionName(m.projects, t)+"?", closeBody(f), "close", "keep it", func() tea.Cmd { return b.closeNow(m, tab) })
		m.askAbout(tab)
		return nil
	}
	back := m.FocusedBlock()
	m.Focus(BlockSession)
	b.sync(m)
	b.asking, b.closeBack = true, back
	return nil
}

// answer is the close question answered: yes closes the session, and
// either way focus goes back where it was.
func (b *sessionBlock) answer(m *Model, yes bool) tea.Cmd {
	tab, back := b.tab, b.closeBack
	b.asking = false
	m.Focus(back)
	if !yes {
		return nil
	}
	return b.closeNow(m, tab)
}

// closeNow closes tab. When it's the open session the terminal goes on to
// the next row first, so the server never picks one of its own to land on.
func (b *sessionBlock) closeNow(m *Model, tab string) tea.Cmd {
	b.closed, b.closedAt, b.rest = tab, m.now(), m.now()
	var cmd tea.Cmd
	if m.Selection().Tab == tab {
		cmd = m.SelectTab(nextRow(m, tab))
	}
	m.send(protocol.Message{Type: protocol.TypeClose, Tab: tab})
	return cmd
}

// nextRow is the session column 2 lists after tab in its project, else the
// one before it; "" when there's neither.
func nextRow(m *Model, tab string) string {
	rows := barorder.Rows(m.allTabs, m.projects, m.projectOf(tab))
	if m.grouped() && m.projectOf(tab) == m.viewed() {
		rows = rows[:0]
		for _, s := range m.seated() {
			rows = append(rows, barorder.Row{Tab: s.tab}) // as they're drawn
		}
	}
	i := slices.IndexFunc(rows, func(r barorder.Row) bool { return r.Tab == tab })
	switch {
	case i < 0:
		return ""
	case i+1 < len(rows):
		return rows[i+1].Tab
	case i > 0:
		return rows[i-1].Tab
	}
	return ""
}
