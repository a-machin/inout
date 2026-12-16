package app

// This file is the Session block, column 2 under the list: what the open
// session is for, what it's doing and how far through its plan it is
// (sessionlines.go has the lines), its links, and the question it asks
// before the session is closed.

import (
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
)

// sessionRows is the block's height, border included: nine lines inside.
const sessionRows = 11

// closeAgainAfter is how long a session the block has closed can't be
// closed again: the server has it, and takes the tab away soon.
const closeAgainAfter = 5 * time.Second

// closeRest is how long x rests after a close, from its last press: a
// second press, or the key held down, would close the next session.
const closeRest = 700 * time.Millisecond

// sessionBlock is the Session block. Its picked link and its close
// question are about tab, and go when another session opens or focus moves
// off the block (sync).
type sessionBlock struct {
	emptyBlock
	tab       string
	pick      int     // the link picked with tab, from 1; 0 for none
	asking    bool    // the close question is up
	closeBack BlockID // where focus goes once it's answered
	closed    string  // the last session it closed, and when
	closedAt  time.Time
	rest      time.Time // when x was last pressed in the rest after a close
}

// highlighted is the tab of the row column 2's cursor is on, and whether
// it's a harness's row: 1D's listBlock.Highlighted, once that's merged. A
// variable so tests can say.
var highlighted = func(m *Model) (tab string, harness bool) {
	if l, ok := any(m.shell.list).(interface {
		Highlighted(m *Model) (string, bool)
	}); ok {
		return l.Highlighted(m)
	}
	return "", false
}

func newSessionBlock() *sessionBlock { return &sessionBlock{} }

func (*sessionBlock) Title(m *Model) (left, right string) { return "SESSION", "" }

// Rows is nine lines inside the border, and the block doesn't show with
// Everything picked, as column 2 is all lists then, nor in a window too
// narrow for both columns whole.
func (b *sessionBlock) Rows(m *Model, w, avail int) int {
	if !b.shows(m) {
		return -1
	}
	return sessionRows
}

// shows reports whether the block is on screen.
func (*sessionBlock) shows(m *Model) bool {
	return m.shellLayout().Mode == layout.ShellFull && m.shell.scope != ScopeEverything
}

// about is the tab the block describes: the open one, or the harness whose
// row is highlighted, as landing on that row doesn't open it. "" when
// there's none.
func (*sessionBlock) about(m *Model) string {
	if tab, harness := highlighted(m); harness {
		return tab
	}
	return m.Selection().Tab
}

// facts is what the window knows of the session the block is about; false
// when it isn't one (nothing, the forum, the board).
func (b *sessionBlock) facts(m *Model) (sessionFacts, bool) {
	t, ok := m.tabInfo(b.about(m))
	if !ok || t.Kind == "forum" || t.Kind == "board" {
		return sessionFacts{}, false
	}
	return m.factsOf(t), true
}

// factsOf is what the window knows of tab t, as the block and the record
// draw it.
func (m *Model) factsOf(t protocol.TabInfo) sessionFacts {
	f := sessionFacts{Tab: t, Num: m.tabNumber(t.ID), Home: m.home, Now: m.now()}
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
	return f
}

// sync drops the picked link and the close question when they're about a
// session the block isn't about any more or the block has lost focus,
// and keeps the pick on a link that's still there.
func (b *sessionBlock) sync(m *Model) {
	tab := b.about(m)
	if tab != b.tab || m.shell.focus != BlockSession {
		b.tab, b.pick, b.asking = tab, 0, false
		return
	}
	if b.pick > 0 {
		f, _ := b.facts(m)
		b.pick = min(b.pick, len(sessionLinks(f.Tab)))
	}
}

// Focusable is when the block shows and has a session to describe.
func (b *sessionBlock) Focusable(m *Model) bool {
	_, ok := b.facts(m)
	return ok && b.shows(m)
}

// Focused starts with no link picked.
func (b *sessionBlock) Focused(m *Model, from BlockID) {
	b.tab, b.pick, b.asking = b.about(m), 0, false
}

// lines is what's drawn inside the block, h lines w wide: the session's
// lines with the block's keys on the last row, or the close question.
func (b *sessionBlock) lines(m *Model, w, h int) []styledLine {
	b.sync(m)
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
	if b.asking {
		return closeLines(m, f, w)
	}
	f.Pick = b.pick
	lines := blockLines(m.theme, f, w)
	if len(lines) > h-1 {
		lines = lines[:max(h-1, 0)]
	}
	for len(lines) < h-1 {
		lines = append(lines, nil)
	}
	return append(lines, b.keyLine(f, muted).fit(w))
}

// keyLine is the block's last row: what its keys do for this session.
func (*sessionBlock) keyLine(f sessionFacts, muted lipgloss.Style) styledLine {
	record := lineSeg{text: "o record", style: muted, act: actRecord}
	if f.Tab.Record == nil {
		record.text = "o notes"
	}
	sep := lineSeg{text: hintSep, style: muted}
	shut := lineSeg{text: "x close", style: muted, act: actClose}
	switch kindOf(f.Tab, f.Main) {
	case kindShell:
		return styledLine{shut}
	case kindHarness:
		return styledLine{{text: "⏎ open", style: muted, act: actOpen}, sep, record}
	}
	return styledLine{record, sep, shut}
}

func (b *sessionBlock) View(m *Model, w, h int, focused bool) string {
	var out []string
	for _, l := range b.lines(m, w-2, h) {
		out = append(out, " "+l.render())
	}
	return strings.Join(out, "\n")
}

// Hints are what the block's keys do while it has focus; x is on its own
// last row (S11).
func (b *sessionBlock) Hints(m *Model) []Hint {
	b.sync(m)
	if b.asking {
		return []Hint{{Key: "y", Label: "close", Action: keys.CloseTab}, {Key: "n", Label: "keep", Action: keys.ListBack}}
	}
	f, _ := b.facts(m)
	var out []Hint
	if len(sessionLinks(f.Tab)) > 0 {
		out = append(out, Hint{Key: "tab", Label: "links", Action: keys.NextLink})
	}
	out = append(out, Hint{Key: "⏎", Label: "open", Action: keys.ListOpen})
	if kindOf(f.Tab, f.Main) != kindShell {
		label := "record"
		if f.Tab.Record == nil {
			label = "notes"
		}
		out = append(out, Hint{Key: "o", Label: label, Action: keys.Record})
	}
	up := "k"
	if !m.set.Vim {
		up = "↑"
	}
	return append(out, Hint{Key: up, Label: "back to list", Action: keys.ListUp}, Hint{Key: "esc", Label: "terminal", Action: keys.ListBack})
}

// Key takes every key while the close question is up: y closes, n and esc
// keep, the rest do nothing.
func (b *sessionBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	b.sync(m)
	if !b.asking {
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

// Do walks the links, opens the picked one (or the session with none
// picked), opens Claude's record and closes the session. There's nothing
// below the block, and up goes back to the list.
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
	links := sessionLinks(f.Tab)
	switch a {
	case keys.NextLink:
		b.pick = (b.pick + 1) % (len(links) + 1)
	case keys.PrevLink:
		b.pick = (b.pick + len(links)) % (len(links) + 1)
	case keys.ListOpen:
		if b.pick > 0 {
			return true, m.openLink(links[b.pick-1])
		}
		var cmd tea.Cmd
		if m.Selection().Tab != f.Tab.ID {
			cmd = m.SelectTab(f.Tab.ID)
		}
		m.Focus(BlockTerminal)
		return true, cmd
	case keys.ListDown:
	case keys.Record:
		if kindOf(f.Tab, f.Main) != kindShell {
			return true, m.OpenRecord(f.Tab.ID)
		}
	case keys.CloseTab:
		if !f.Main {
			return true, b.AskClose(m, f.Tab.ID)
		}
	default:
		return false, nil
	}
	return true, nil
}

// Mouse runs what's under a click: the line's link, the open decisions, or
// one of the keys on the last row.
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
	case actLink:
		f, _ := b.facts(m)
		return m.openLink(sessionLinks(f.Tab)[max(b.pick, 1)-1])
	case actDecisions:
		// The overlay is about the open session.
		if m.Selection().Tab == b.tab {
			return m.openDecisions()
		}
		return nil
	case actOpen:
		a = keys.ListOpen
	case actRecord:
		a = keys.Record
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
// its Claude is in the middle of, its open decisions, and what stays.
func closeBody(f sessionFacts) string {
	t := f.Tab
	if !hasClaude(t) {
		return "Its program stops."
	}
	var says []string
	span := ""
	if s := sinceFor(t, f.Now); s != "" {
		span = " (" + s + ")"
	}
	switch {
	case t.State == "needs_you" || t.NeedsYou != "" || t.Look != "":
		says = append(says, "It's waiting for you"+span+".")
	case t.State == "working":
		says = append(says, "It's working"+span+".")
	}
	if n := openDecisions(f.Badge); n > 0 {
		says = append(says, "It has "+plural(n, "open decision")+".")
	}
	if t.Record != nil {
		says = append(says, "Claude stops; its record stays.")
	} else {
		says = append(says, "Claude stops; its session can be resumed later.")
	}
	return strings.Join(says, " ")
}

// closeLines is the close question in the block (W3), w wide.
func closeLines(m *Model, f sessionFacts, w int) []styledLine {
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	lines := []styledLine{styledLine{{text: "Close " + sessionName(f.Tab) + "?", style: text.Bold(true)}}.fit(w)}
	for _, l := range strings.Split(ansi.Wrap(closeBody(f), w, ""), "\n") {
		lines = append(lines, styledLine{{text: l, style: text}})
	}
	return append(lines, styledLine{
		{text: "y close", style: muted, act: actClose}, {text: hintSep, style: muted}, {text: "n keep", style: muted, act: actKeep},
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
	waiting := t.NeedsYou != "" || t.Look != "" || openDecisions(f.Badge) > 0
	if t.State == "done" && !waiting || !t.Running {
		return b.closeNow(m, tab)
	}
	if !b.Focusable(m) || m.Selection().Tab != tab {
		m.ask("Close "+sessionName(t)+"?", closeBody(f), "close", "keep it", modeTab, func() tea.Cmd { return b.closeNow(m, tab) })
		return nil
	}
	back := m.FocusedBlock()
	m.Focus(BlockSession)
	b.sync(m)
	b.pick, b.asking, b.closeBack = 0, true, back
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
