package pane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ctrl+shift+d opens the strip and steps in, with nothing waiting too: one
// line, saying where everything else is.
func TestStripOpenedWithNothingWaiting(t *testing.T) {
	sock, got := fakeInOut(t)
	a := &acts{}
	m := tea.Model(New(Config{Act: a.act, Theme: Theme{}, Strip: true, Socket: sock, Tab: "panel1"}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	m = stripStep(m, Snapshot{Tab: Tab{ID: "t1"}, Total: 75})
	a.got = nil
	m = stripStep(m, Snapshot{Tab: Tab{ID: "t1"}, Total: 75, View: "open"})
	m = stripStep(m, tea.FocusMsg{})
	if size, ok := lastOf(a, "dock-size"); !ok || size.Rows != 1 || !size.Focus {
		t.Fatalf("size %+v %v, want one row and the keys", size, ok)
	}
	if v := view(m); !strings.Contains(v, "Nothing waiting from this session  ") || !strings.HasSuffix(v, " D  all decisions") {
		t.Fatalf("the line:\n%s", v)
	}

	// D goes to the global tab, over the session, and the strip is still
	// there to come back to.
	m = press(t, m, "D")
	for wait := time.After(time.Second); ; {
		select {
		case call := <-got:
			if call["op"] != "space-open" {
				continue // the strip's hints
			}
			args, _ := call["args"].(map[string]any)
			if call["caller"] != "t1" || args["plugin"] != "decisions" || args["space"] != "decisions.overlay" {
				t.Errorf("InOut was sent %v", call)
			}
		case <-wait:
			t.Fatal("nothing reached InOut")
		}
		break
	}
	if v := view(m); !strings.Contains(v, "Nothing waiting") {
		t.Errorf("gone while the tab is over it:\n%s", v)
	}
	// Leaving it for the chat takes the line away.
	m = stripStep(m, key("esc"))
	m = stripStep(m, tea.BlurMsg{})
	if v := view(m); strings.Contains(v, "Nothing waiting") {
		t.Errorf("still there after leaving:\n%s", v)
	}
	if size, _ := lastOf(a, "dock-size"); size.Rows != 0 {
		t.Errorf("rows %d after leaving", size.Rows)
	}
}

// With InOut's vim setting off the letters don't move; the arrows do.
func TestVimOff(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"vim":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &acts{}
	m := tea.Model(New(Config{Act: a.act, Theme: Theme{}, Strip: true, Settings: file}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	s := twoTabs()
	s.Tab = Tab{ID: "t1"}
	m = stripStep(m, s)
	if hs := hintLine(m.(Model).stripHints(), 200).Text(); !strings.Contains(hs, "←/→") {
		t.Errorf("the switch hint: %s", hs)
	}
	ring := m.(Model).ring()
	m = press(t, m, "j")
	if got := m.(Model).ring(); got != ring {
		t.Errorf("j moved to %s", got)
	}
	m = press(t, m, "down")
	if got := m.(Model).ring(); got == ring {
		t.Error("down didn't move")
	}
	at := m.(Model).stripAt
	m = press(t, m, "l")
	if got := m.(Model).stripAt; got != at {
		t.Errorf("l switched to %d", got)
	}
	m = press(t, m, "right")
	if got := m.(Model).stripAt; got != at+1 {
		t.Errorf("right went to %d", got)
	}
}

// Space folds a group's heading, as enter does.
func TestSpaceFoldsAHeading(t *testing.T) {
	m := New(Config{Theme: Theme{}})
	m.have, m.screen, m.list.Ring = true, screenList, "group:Done"
	for _, k := range []string{" ", "enter"} {
		next, _ := m.listKey(key(k).String())
		if got := next.(Model).list.OpenGroups; len(got) != 1 || got[0] != "Done" {
			t.Errorf("%q: open groups %v", k, got)
		}
	}
}
