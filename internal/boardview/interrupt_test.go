package boardview

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// ctrl+c puts away what would be lost, and only quits with nothing to lose.
func TestCtrlCClearsBeforeItQuits(t *testing.T) {
	interrupt := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	for name, keys := range map[string][]string{"a new card": {"a"}, "an open card": {"enter"}, "the delete question": {"d"}} {
		m := view(t, &fakeServer{cards: sample()}, 120, 30)
		press(m, keys...)
		if _, cmd := m.Update(interrupt); cmd != nil || m.typing() || m.reading != "" || m.confirm != "" {
			t.Fatalf("%s: cmd %v, box %v, asking about %q", name, cmd != nil, m.typing(), m.confirm)
		}
		if _, cmd := m.Update(interrupt); cmd == nil {
			t.Fatalf("%s: the next ctrl+c didn't quit", name)
		} else if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%s: the next ctrl+c didn't quit", name)
		}
	}
	// Typed during a call, for a box that isn't up yet.
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	run := held(t, m, "t", "a", "new")
	if _, cmd := m.Update(interrupt); cmd != nil {
		t.Fatal("ctrl+c quit with a card being typed")
	}
	run()
	if m.typing() {
		t.Fatalf("the box came up anyway, with %q", m.edit.title.Value())
	}
}
