package app

// This file is the list block, column 2's top: the project the window is
// in, the top level's loose tabs, or Everything's lists. 1D fills it;
// until then it's a plain list.

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// listBlock is column 2's list.
type listBlock struct {
	emptyBlock
	list rowList
}

func newListBlock() *listBlock { return &listBlock{} }

// Title names what column 2 lists: Everything's lists while Everything is
// picked, else the window's project, or the top level.
func (*listBlock) Title(m *Model) (left, right string) {
	switch {
	case m.shell.scope == ScopeEverything:
		return "EVERYTHING", "⏎ open"
	case m.project == "":
		return "TOP LEVEL", "⏎ open"
	}
	return "PROJECT", "⏎ open"
}

// Rows is 0: the list takes what the Session block leaves.
func (*listBlock) Rows(m *Model, w, avail int) int { return 0 }

// Row keys of the rows in a project that aren't sessions.
const (
	forumRow    = "forum"
	sessionsRow = "h:sessions"
)

// tabRow is the key of tab id's row.
func tabRow(id string) string { return "t:" + id }

// plainRows is what column 2 lists now, as a plain list (Tasks 5 and 6 of
// 1D draw rows from rows instead). With Everything picked: every tab under
// WAITING, WORKING or FINISHED by what its Claude is doing. In a project:
// ✳ Harness, # Forum (there even before the project has a forum tab:
// enter opens it), SESSIONS, then its sessions in barorder.Rows' order,
// numbered. At the top level: its loose tabs, numbered.
func (*listBlock) plainRows(m *Model) []row {
	if m.shell.scope == ScopeEverything {
		var waiting, working, finished []row
		for _, t := range m.allTabs {
			r := row{key: tabRow(t.ID), text: cleanLine(t.Name), state: tabState(t)}
			switch {
			case t.State == "needs_you" || t.NeedsYou != "":
				waiting = append(waiting, r)
			case t.State == "working":
				working = append(working, r)
			default:
				finished = append(finished, r)
			}
		}
		rows := append([]row{{key: "h:waiting", text: "WAITING", heading: true}}, waiting...)
		rows = append(append(rows, row{key: "h:working", text: "WORKING", heading: true}), working...)
		return append(append(rows, row{key: "h:finished", text: "FINISHED", heading: true}), finished...)
	}
	var rows []row
	if m.project != "" {
		rows = []row{
			{key: harnessRow, text: "✳ Harness", state: shortKey(m.keymap.KeyFor(keys.Harness))},
			{key: forumRow, text: "# Forum"},
			{key: sessionsRow, text: "SESSIONS", heading: true},
		}
	}
	for _, r := range barorder.Rows(m.allTabs, m.projects, m.project) {
		t, _ := m.tabInfo(r.Tab)
		rows = append(rows, row{key: tabRow(r.Tab), text: cleanLine(t.Name), num: m.tabNumber(r.Tab), state: tabState(t)})
	}
	return rows
}

// tabInfo is tab id, and whether the window knows it.
func (m *Model) tabInfo(id string) (protocol.TabInfo, bool) {
	for _, t := range m.allTabs {
		if t.ID == id {
			return t, true
		}
	}
	return protocol.TabInfo{}, false
}

// forumTab is the window's project's forum tab, "" when it has none open.
func (m *Model) forumTab() string {
	if m.project == "" {
		return ""
	}
	for _, t := range m.allTabs {
		if t.ProjectID == m.project && t.Kind == "forum" {
			return t.ID
		}
	}
	return ""
}

// current is the key of the open session's row: # Forum for the forum.
func (*listBlock) current(m *Model) string {
	if m.focused == "" {
		return ""
	}
	if m.shell.scope == ScopeProject && m.focused == m.forumTab() {
		return forumRow
	}
	return tabRow(m.focused)
}

func (b *listBlock) View(m *Model, w, h int, focused bool) string {
	rows := b.plainRows(m)
	cur := b.current(m)
	if focused {
		b.list.sync(rows, cur)
	} else {
		// Without focus the highlight follows the open session.
		b.list.sync(rows, "")
		b.list.find(rows, cur)
	}
	if m.shell.scope == ScopeProject && m.project != "" {
		// The project's name heads its list, above the rows.
		name := " " + lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true).Render(m.projectName(m.project))
		return name + "\n" + b.list.view(m, rows, w, h-1, focused, cur)
	}
	return b.list.view(m, rows, w, h, focused, cur)
}

// Focused puts the cursor on the open session's row.
func (b *listBlock) Focused(m *Model, from BlockID) {
	b.list.find(b.plainRows(m), b.current(m))
}

// Do moves the cursor, opening the session or forum it lands on; enter on
// a session or the forum goes there and into the terminal, and on ✳
// Harness drops down this project's harness; a number opens that session.
// The rest (close, rename, move) act on the open session, which is the
// highlighted one, as from the terminal.
func (b *listBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	rows := b.plainRows(m)
	b.list.sync(rows, b.current(m))
	switch a {
	case keys.ListDown, keys.ListUp, keys.ListTop, keys.ListBottom:
		if !b.list.move(rows, listStep(a, n, len(rows))) {
			return false, nil // at the end: the shell moves focus on
		}
		return true, b.land(m, rows)
	case keys.ListOpen:
		r, ok := b.list.row(rows)
		switch {
		case !ok || r.heading:
		case r.key == harnessRow:
			return true, m.do(keys.Harness)
		case r.key == forumRow:
			m.goToForum()
			m.Focus(BlockTerminal)
		default:
			cmd := m.SelectTab(r.key[len("t:"):])
			m.Focus(BlockTerminal)
			return true, cmd
		}
		return true, nil
	}
	if num := a.TabNumber(); num > 0 && m.shell.scope == ScopeProject {
		list := barorder.Rows(m.allTabs, m.projects, m.project)
		if num > len(list) {
			return true, nil
		}
		b.list.find(rows, tabRow(list[num-1].Tab))
		return true, m.SelectTab(list[num-1].Tab)
	}
	return false, nil
}

// land opens the session the cursor landed on, or the forum when the
// project has its tab open; a heading or ✳ Harness opens nothing (j/k
// never opens a float).
func (b *listBlock) land(m *Model, rows []row) tea.Cmd {
	r, ok := b.list.row(rows)
	switch {
	case !ok || r.heading || r.key == harnessRow:
		return nil
	case r.key == forumRow:
		return m.SelectTab(m.forumTab())
	}
	return m.SelectTab(r.key[len("t:"):])
}

// Mouse opens the row clicked, as enter does: a session or the forum
// opens in the terminal, which takes focus, and ✳ Harness drops down
// this project's harness. A heading opens nothing.
func (b *listBlock) Mouse(m *Model, e BlockMouse) tea.Cmd {
	y := e.Y
	if m.shell.scope == ScopeProject && m.project != "" {
		y-- // the project's name, above the rows
	}
	if !b.list.click(b.plainRows(m), e, y) {
		return nil
	}
	_, cmd := b.Do(m, keys.ListOpen, 1)
	return cmd
}

// Wheel scrolls the list, the cursor staying where it is.
func (b *listBlock) Wheel(m *Model, delta int) { b.list.wheel(b.plainRows(m), delta) }
