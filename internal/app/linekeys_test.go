package app

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/protocol"
)

// lineKeyTabs is a Claude tab, an idle shell and a shell running a program.
var lineKeyTabs = []protocol.TabInfo{
	{ID: "cl", Name: "claude", Kind: "claude", Cwd: "/home/me/one", Running: true, Order: 0},
	{ID: "idle", Name: "zsh", Kind: "shell", Cwd: "/home/me/one", Order: 1},
	{ID: "run", Name: "less", Kind: "shell", Cwd: "/home/me/one", Running: true, Order: 2},
}

// sentKey is the key the server was last sent, as code and modifiers.
func sentKey(t *testing.T, h *harness) (rune, tea.KeyMod, string) {
	t.Helper()
	m := h.srv.last(t, protocol.TypeKey)
	if m.Key == nil {
		t.Fatal("key message without a key")
	}
	return m.Key.Code, tea.KeyMod(m.Key.Mod), m.Tab
}

func TestCmdOptionArrowsAndHomeEndMoveAlongTheLine(t *testing.T) {
	cases := []struct {
		press string
		tab   string
		code  rune
		mod   tea.KeyMod
	}{
		{"super+left", "cl", 'a', tea.ModCtrl}, {"super+left", "idle", 'a', tea.ModCtrl}, {"super+left", "run", 'a', tea.ModCtrl},
		{"super+right", "cl", 'e', tea.ModCtrl}, {"super+right", "idle", 'e', tea.ModCtrl}, {"super+right", "run", 'e', tea.ModCtrl},
		{"alt+left", "cl", 'b', tea.ModAlt}, {"alt+left", "idle", 'b', tea.ModAlt}, {"alt+left", "run", 'b', tea.ModAlt},
		{"alt+right", "cl", 'f', tea.ModAlt}, {"alt+right", "idle", 'f', tea.ModAlt}, {"alt+right", "run", 'f', tea.ModAlt},
		{"home", "cl", 'a', tea.ModCtrl}, {"home", "idle", 'a', tea.ModCtrl}, {"home", "run", tea.KeyHome, 0},
		{"end", "cl", 'e', tea.ModCtrl}, {"end", "idle", 'e', tea.ModCtrl}, {"end", "run", tea.KeyEnd, 0},
	}
	for _, c := range cases {
		t.Run(c.press+" on "+c.tab, func(t *testing.T) {
			h := start(t, testSettings(t), 120, 32, lineKeyTabs)
			h.m.focused = c.tab
			h.srv.take()
			h.press(c.press)
			code, mod, tab := sentKey(t, h)
			if tab != c.tab || code != c.code || mod != c.mod {
				t.Fatalf("%s sent code %q mod %v to %s, want %q %v to %s", c.press, code, mod, tab, c.code, c.mod, c.tab)
			}
		})
	}
}

func TestFloatCountsAsAShellForHome(t *testing.T) {
	tabs := append(lineKeyTabs[:3:3], floatOf("f", "idle", 3))
	h := start(t, testSettings(t), 120, 32, lineKeyTabs)
	h.m.focused = "idle"
	h.srv.take()
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h.srv.take()
	h.press("home")
	if code, mod, tab := sentKey(t, h); tab != "f" || code != 'a' || mod != tea.ModCtrl {
		t.Fatalf("home in a float sent %q %v to %s", code, mod, tab)
	}
}

func TestUserBindingBeatsTheTranslation(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"new-tab": "super+left"}
	h := start(t, s, 120, 32, lineKeyTabs)
	h.m.focused = "idle"
	h.srv.take()
	h.press("super+left")
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeKey {
			t.Fatalf("a key went to the tab: %+v", m)
		}
	}
	if len(sent) == 0 || sent[len(sent)-1].Type != protocol.TypeNew {
		t.Fatalf("sent %+v, want a new tab", sent)
	}
}

// Terminals that report Cmd as kitty's flag 1 send Cmd+Left as ESC [1;9D, and
// the decoder Bubble Tea uses reads modifier 9 on an arrow as meta, not super.
func TestCmdArrowsSentAsMetaMoveAlongTheLine(t *testing.T) {
	cases := []struct {
		raw  string
		code rune
	}{
		{"\x1b[1;9D", 'a'},
		{"\x1b[1;9C", 'e'},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%q", c.raw), func(t *testing.T) {
			var dec uv.EventDecoder
			n, ev := dec.Decode([]byte(c.raw))
			press, ok := ev.(uv.KeyPressEvent)
			if n != len(c.raw) || !ok {
				t.Fatalf("decoded %d bytes as %#v, want one key press", n, ev)
			}
			h := start(t, testSettings(t), 120, 32, lineKeyTabs)
			h.m.focused = "idle"
			h.srv.take()
			h.update(tea.KeyPressMsg(press))
			code, mod, tab := sentKey(t, h)
			if tab != "idle" || code != c.code || mod != tea.ModCtrl {
				t.Fatalf("%s (%q) sent code %q mod %v to %s, want ctrl+%c to idle", press, c.raw, code, mod, tab, c.code)
			}
		})
	}
}
