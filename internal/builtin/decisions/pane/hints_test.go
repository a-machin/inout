package pane

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func hintText(m tea.Model) string {
	var out []string
	for _, h := range m.(OverlayModel).Hints() {
		out = append(out, h.Key+" "+h.Label)
	}
	return strings.Join(out, " · ")
}

func TestHintsSayWhatWorksNow(t *testing.T) {
	list, _ := overlay(t, 100, overlayFixture())
	eq(t, "list", hintText(list), "⏎ open here · s send · p pane · o answer in its session · g next view · esc close")
	closed, _ := ovPress(t, list, "j", "j", "j")
	eq(t, "closed session", hintText(closed), "⏎ open here · p pane · g next view · esc close")
	call, _ := ovPress(t, closed, "j")
	eq(t, "Claude's call", hintText(call), "⏎ open · p pane · g next view · esc close")
	empty, _ := overlay(t, 100, Snapshot{Overlay: &Overlay{}})
	eq(t, "nothing waiting", hintText(empty), "p pane · g next view · esc close")
	held := overlayFixture()
	held.Overlay.Holds = []Hold{{ID: "h1", Session: "A", Decisions: []string{"d1"}, Until: overlayNow.Add(3 * time.Second)}}
	undo, _ := overlay(t, 100, held)
	eq(t, "a send held", hintText(undo), "⏎ open here · s send · u undo · p pane · o answer in its session · g next view · esc close")
	eq(t, "no snapshot", hintText(NewOverlay(Config{})), "esc close")
	big, _ := board(t, 120, 30, boardFixture())
	eq(t, "big picture", hintText(big), "⏎ open · s send · p pane · o go to tab · tab by kind · g next view · ↑/↓ move · esc close")
	big, _ = ovPress(t, big, "tab")
	if !strings.Contains(hintText(big), "tab by project") {
		t.Errorf("by kind: %q", hintText(big))
	}

	open, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	eq(t, "opened", hintText(open), "j/k options · 1-4 pick · t talk · m hide details · o go to the session · esc back to the list")
	open, _ = ovPress(t, open, "1")
	eq(t, "picked", hintText(open), "j/k options · 1-4 pick · ⏎ send · t talk · m hide details · o go to the session · esc back to the list")
	box, _ := ovPress(t, open, "c")
	eq(t, "empty box", hintText(box), "⏎ close the box · shift+⏎ new line · ctrl+v paste · esc stop typing")
	box, _ = ovPress(t, box, "w")
	eq(t, "box", hintText(box), "⏎ send · shift+⏎ new line · ctrl+v paste · esc stop typing")
	why, _ := ovPress(t, open, "enter")
	eq(t, "reason box", hintText(why), "⏎ send, no reason · backspace go back · esc stop typing")
	why, _ = ovPress(t, why, "w")
	eq(t, "reason typed", hintText(why), "⏎ send · esc stop typing")
	q, _ := inPanel(t, panelSnap(func(d *Decision) { d.Kind, d.Options, d.Recommendation = "question", nil, nil }))
	eq(t, "question", hintText(q), "⏎ answer · t talk · m hide details · o go to the session · esc back to the list")
}

// InOut takes 8 at most, each key and label up to 20 characters, and a click
// sends Press.
func TestHintsFitInOut(t *testing.T) {
	held := boardFixture()
	held.Overlay.Holds = []Hold{{ID: "h1", Session: "A", Decisions: []string{"d1"}, Until: overlayNow.Add(3 * time.Second)}}
	big, _ := board(t, 120, 30, held)
	open, _ := ovPress(t, big, "enter", "1")
	box, _ := ovPress(t, open, "a")
	picked, _ := inPanel(t, panelSnap(impact("easy-to-undo")))
	why, _ := ovPress(t, picked, "1", "enter")
	for _, m := range []tea.Model{big, open, box, picked, why} {
		hs := m.(OverlayModel).Hints()
		if len(hs) > 8 {
			t.Errorf("%d hints: %v", len(hs), hs)
		}
		for _, h := range hs {
			if len([]rune(h.Key)) > 20 || len([]rune(h.Label)) > 20 || h.Key == "" || h.Label == "" {
				t.Errorf("hint %+v", h)
			}
			if h.Press == "" && !strings.HasPrefix(h.Key, "1") && !strings.HasPrefix(h.Key, "↑") && h.Key != "j/k" {
				t.Errorf("%+v can't be clicked", h)
			}
		}
		if last := hs[len(hs)-1]; last.Press != "esc" {
			t.Errorf("the way out isn't last: %v", hs)
		}
	}
	if !slices.Contains(picked.(OverlayModel).Hints(), Hint{Key: "⏎", Label: "send", Press: "enter"}) {
		t.Errorf("hints %v", picked.(OverlayModel).Hints())
	}
}

// The Decisions tab says which session it's showing: the one of the decision
// the user is on, its project with that closed, else where they came from.
func TestTabSaysWhoseItIsShowing(t *testing.T) {
	o := &Overlay{Here: "t9", Open: map[string]Tab{"s4": {ID: "t4"}}}
	tab := TabModel{view: viewWaiting, waiting: OverlayModel{have: true, snap: Snapshot{Overlay: o}}}
	if got := tab.about(); got == nil || *got != (about{Tab: "t9"}) {
		t.Errorf("with none to be on: %+v", got)
	}
	d := Decision{Folder: "/f/eggs", ID: "d1", Session: "s4", ProjectID: "p1"}
	for session, want := range map[string]about{"s4": {Tab: "t4", Project: "p1"}, "closed": {Project: "p1"}} {
		d.Session = session
		o.Groups = []OverlayGroup{{Session: session, Decisions: []Decision{d}}}
		tab.waiting.panel = &panelView{Folder: d.Folder, ID: d.ID}
		if got := tab.about(); got == nil || *got != want {
			t.Errorf("on one of %s: %+v, want %+v", session, got, want)
		}
	}
}
