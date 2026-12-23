package boardview

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A card too long to keep whole is refused, and stays in the box.
func TestLongCardStaysInTheBox(t *testing.T) {
	for name, text := range map[string]string{
		"its title": strings.Repeat("t", 201),
		"its notes": "title\n" + strings.Repeat("n", 2001),
	} {
		srv := &fakeServer{}
		m := view(t, srv, 120, 30)
		press(m, "a")
		m.Update(tea.PasteMsg{Content: text})
		press(m, "ctrl+s")
		if m.edit == nil || strings.TrimRight(m.edit.title.Value()+"\n"+m.edit.notes.Value(), "\n") != text || len(srv.calls) != 0 || m.status == "" {
			t.Errorf("%s: editor up %v, calls %d, status %q", name, m.edit != nil, len(srv.calls), m.status)
		}
	}
}
