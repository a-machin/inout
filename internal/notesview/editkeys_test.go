package notesview

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The line and word keys that work in the forum's and a card's box work in the
// notes. | is the cursor.
func TestNotesLineAndWordKeys(t *testing.T) {
	cmdLeft := tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModSuper}
	cmdRight := tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModSuper}
	optLeft := tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}
	optRight := tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt}
	optBack := tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt}
	ctrlU := tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	for _, c := range []struct {
		key  tea.KeyPressMsg
		col  int
		want string
	}{
		{cmdLeft, 8, "|one two three\nlast"},
		{cmdRight, 1, "one two three|\nlast"},
		{tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}, 8, "|one two three\nlast"},
		{tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}, 1, "one two three|\nlast"},
		{optLeft, 8, "one |two three\nlast"},
		{optLeft, 6, "one |two three\nlast"},
		{optRight, 3, "one two| three\nlast"},
		{optRight, 13, "one two three\n|last"},
		{optBack, 8, "one |three\nlast"},
		{ctrlU, 8, "|three\nlast"},
		{tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}, 3, "one\n| two three\nlast"},
		{tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}, 3, "one\n| two three\nlast"},
	} {
		f := newFakeFiles()
		f.text["project"] = "one two three\nlast"
		m := New(f, "project", "mine")
		m.Update(m.read()())
		n := m.tabs[0]
		n.row, n.col = 0, c.col
		m.Update(c.key)
		n.lines[n.row] = append(n.lines[n.row][:n.col:n.col], append([]rune{'|'}, n.lines[n.row][n.col:]...)...)
		if got := n.text(); got != c.want {
			t.Errorf("%s at %d: %q, want %q", c.key.String(), c.col, got, c.want)
		}
	}
}
