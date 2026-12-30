package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The server is told when the user goes to another app and comes back, by the
// terminal's word or by their keys, and only when that changes.
func TestTheServerIsToldWhenTheUserIsInAnotherApp(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	for _, c := range []struct {
		does string
		msg  tea.Msg
		want bool
	}{{"away", tea.BlurMsg{}, true}, {"back", tea.FocusMsg{}, false}, {"away again", tea.BlurMsg{}, true},
		{"a key with no word of being back", tea.KeyPressMsg{Code: 'a', Text: "a"}, false}} {
		h.srv.take()
		h.update(c.msg)
		if got := h.srv.last(t, protocol.TypeShow); got.Behind != c.want || got.Focused == "" {
			t.Errorf("%s: %+v", c.does, got)
		}
		h.srv.take()
		h.update(tea.MouseMotionMsg{X: 60, Y: 10})
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeShow {
				t.Errorf("%s: told again", c.does)
			}
		}
	}
}
