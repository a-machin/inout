package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pacedSplit is a paced window with the open tab and other side by side.
func pacedSplit(t *testing.T) (r *pacedRun, open, other string) {
	t.Helper()
	r = pacedWindowRun(t, 5*time.Millisecond)
	r.send(tea.WindowSizeMsg{Width: 240, Height: 60})
	m := r.p.window.model()
	open = m.focused
	i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID != open && t.FloatOf == "" })
	other = m.allTabs[i].ID
	if why := m.SplitBeside(other, open, layout.SideRight); why != "" {
		t.Fatal(why)
	}
	r.wait(time.Second)
	return r, open, other
}

// What a pane without the keys prints is drawn as the user types in the one beside
// it, and in a quarter of a second at most.
func TestAPaneWithoutTheKeysIsDrawnAsTheUserTypesInAnother(t *testing.T) {
	r, _, other := pacedSplit(t)
	for i := range 10 {
		r.send(tea.KeyPressMsg{Code: 'x', Text: "x"})
		text := fmt.Sprintf("beside %d.", i)
		r.rows(other, text)
		r.wait(restMax)
		if !r.shows(text) {
			t.Fatalf("%q was never drawn", text)
		}
	}
}

// Moving the keys between panes, taking a pane out, putting one in and a tab
// closing are on screen in the next drawing, with nothing from the one before.
func TestChangesToASplitAreDrawnWhole(t *testing.T) {
	r, open, other := pacedSplit(t)
	m := r.p.window.model()
	r.rows(open, "text of open.")
	r.rows(other, "text of other.")
	r.wait(time.Second)
	atOnce := func(what string, both bool, msg tea.Msg) {
		t.Helper()
		n := len(r.drawn)
		r.send(msg)
		if len(r.drawn) != n+1 {
			t.Fatalf("%s: %d drawings at once, want 1", what, len(r.drawn)-n)
		}
		if got := r.shows("text of open.") && r.shows("text of other."); got != both {
			t.Fatalf("%s: both panes drawn %v, want %v", what, got, both)
		}
		if fresh := m.View().Content; r.shown != fresh {
			t.Fatalf("%s: what's on screen isn't how the window is now", what)
		}
	}
	atOnce("the keys to the right", true, tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl | tea.ModShift})
	if m.focused != other {
		t.Fatalf("the keys are on %s, want %s", m.focused, other)
	}
	atOnce("a resize", true, tea.WindowSizeMsg{Width: 230, Height: 58})
	m.LeaveSplit(open)
	atOnce("a pane taken out", false, tea.WindowSizeMsg{Width: 230, Height: 58})
	if why := m.SplitBeside(open, other, layout.SideLeft); why != "" {
		t.Fatal(why)
	}
	atOnce("a pane put in", true, tea.WindowSizeMsg{Width: 230, Height: 58})
	left := slices.DeleteFunc(slices.Clone(m.allTabs), func(t protocol.TabInfo) bool { return t.ID == open })
	r.send(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: left, Projects: m.projects, Project: m.project}})
	r.wait(restMax)
	if r.shows("text of open.") || !r.shows("text of other.") || r.shown != m.View().Content {
		t.Fatal("the pane of a tab that closed is still drawn")
	}
}
