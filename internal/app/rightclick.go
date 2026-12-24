package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// rightPress is a right press at c, which opens Settings on what's about the
// thing it's on: a notification's, a project's colour, or a shortcut in the
// bottom bar. It acts on the press and holds nothing, as some terminals never
// send the release. on is false when it's on none of them, and it goes on as
// any press does. It's never the only way to any of them, as some terminals
// keep right clicks for themselves.
func (m *Model) rightPress(c tea.MouseClickMsg) (cmd tea.Cmd, on bool) {
	switch m.mode {
	case modeTab, modeCopy, modePrefix:
	default:
		return nil, false // a rename waits for its keys
	}
	open := m.rightOn(c.X, c.Y)
	if open == nil {
		return nil, false
	}
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	return open(), true
}

// rightOn is what a right press at window cell x, y opens, nil for nothing.
func (m *Model) rightOn(x, y int) func() tea.Cmd {
	sh := m.shellLayout()
	switch {
	case m.overToast(x, y):
		return m.openNotifySettings
	case within(sh.Top, x, y):
		if b, ok := m.topButtonAt(x); ok && b.name == "notifications" {
			return m.openNotifySettings
		}
		return nil
	case within(sh.Bar, x, y):
		if h, ok := m.hintAt(x); ok {
			return m.rightHint(h)
		}
		return nil
	case m.coveredAt(x, y):
		return nil // the notifications page takes its own
	}
	id, ix, iy := m.BlockAt(x, y)
	if !m.insideBlock(id, ix, iy) {
		return nil
	}
	switch b := m.blockAt(id).(type) {
	case *everythingBlock:
		if rows := b.rows(m); iy < len(rows) && rows[iy].kind == evNotes {
			return m.openNotifySettings
		}
	case *projectsBlock:
		rows := m.col1Shown()
		if i := b.rowAt(m, rows, iy); i >= 0 && b.edit == nil && b.arrowAt(m, rows, iy) == 0 && rows[i].isProject() {
			project := rows[i].Project
			return func() tea.Cmd { return m.openColourOf(project) }
		}
	}
	return nil
}

// rightHint is what a right press on h of the bottom bar opens: its shortcut,
// nil when it's not one that can be changed.
func (m *Model) rightHint(h Hint) func() tea.Cmd {
	id := ""
	switch {
	case h.Action != "":
		id = settingRow{key: "keys", item: string(h.Action)}.id()
	case h.Press != "" && h.Press == m.keymap.Prefix():
		id = settingRow{key: "prefix"}.id()
	default:
		return nil
	}
	return func() tea.Cmd { return m.openPlaceOn(id, false) }
}

func (m *Model) openNotifySettings() tea.Cmd {
	return m.openPlaceOn(settingRow{key: "notify"}.id(), false)
}

// openColourOf opens project id's own settings with its colour selected.
func (m *Model) openColourOf(id string) tea.Cmd {
	var cmd tea.Cmd
	if !m.placeShowing() {
		if cmd = m.OpenScope(GlobalFloat, settingsTab); !m.placeShowing() {
			return cmd
		}
	}
	if p := m.settingsPage; p.here != id {
		cmd = tea.Batch(cmd, m.openProjectSettings(id))
		if p = m.settingsPage; !m.placeShowing() || p.here != id || m.unsaved() != "" {
			return cmd // something typed is kept, and it has just said so
		}
	}
	return tea.Batch(cmd, m.openPlaceOn(settingRow{project: id, key: "colour"}.id(), false))
}

// rightWay says how a right click gets to r's group, "" for one it doesn't.
func rightWay(r settingRow) string {
	switch groupOf(r) {
	case groupProject:
		return "Right-click a project's name to get here."
	case "Notifications":
		return "Right-click the bell or a notification to get here."
	case "Keys":
		return "Right-click a key in the bottom bar to get here."
	}
	return ""
}

// rightTip puts rightWay(r) on the last of an editor's lines, w wide, when
// they leave room for it with a clear line over it.
func (m *Model) rightTip(r settingRow, lines []string, w int) {
	n, say := len(lines), rightWay(r)
	blank := func(s string) bool { return strings.TrimSpace(ansi.Strip(s)) == "" }
	if n < 3 || say == "" || ansi.StringWidth(say) > w || !blank(lines[n-1]) || !blank(lines[n-2]) {
		return
	}
	lines[n-1] = fitStyled(lipgloss.NewStyle().Foreground(m.theme.Muted).Render(say), w, lipgloss.NewStyle())
}
