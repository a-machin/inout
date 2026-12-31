package pane

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// boardFixture is two projects, three decisions that need the user and one
// of Claude's calls, in the order serve sends them for the board.
func boardFixture() Snapshot {
	return Snapshot{Overlay: &Overlay{
		Groups: []OverlayGroup{
			{Tab: Tab{ID: "t4", Number: 4, Name: "Text box"}, Session: "A", Name: "Text box", Place: &Place{Project: "Decisions revamp", Key: "5K1"},
				Decisions: []Decision{od("d201", "Text box: one line or grows to 5", impact("changes-outcome"))}},
			{Tab: Tab{ID: "t3", Number: 3, Name: "Esc back"}, Session: "B", Name: "Esc back", Place: &Place{Project: "Decisions revamp", Key: "5J1"},
				Decisions: []Decision{od("d199", "Esc twice closes the pane?", impact("changes-outcome"))}},
			{Tab: Tab{ID: "t9", Number: 1, Name: "catch-up"}, Session: "C", Name: "catch-up", Place: &Place{Project: "stock-control catch-up", Key: "R1"},
				Decisions: []Decision{od("d197", "Push the rewritten tag", impact("leaves-machine"))}},
		},
		Calls: []Call{{Decision: od("d196", "Test name for the ack race", state("sent"), impact("easy-to-undo")), Place: &Place{Project: "Decisions revamp", Key: "1A1"}}},
	}}
}

// board is a board model sized width by height, with its clock stopped,
// and the actions it sends kept in a.
func board(t *testing.T, width, height int, s Snapshot) (tea.Model, *acts) {
	t.Helper()
	a := &acts{}
	m := NewBoard(Config{Act: a.act})
	m.now = func() time.Time { return overlayNow }
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: width, Height: height})
	tm, _ = tm.Update(s)
	return tm, a
}

// leftOf and rightOf are a board line's two columns, trimmed.
func leftOf(l string) string {
	left, _, _ := strings.Cut(l, "│")
	return strings.TrimRight(left, " ")
}

func rightOf(l string) string {
	_, right, ok := strings.Cut(l, "│")
	if !ok {
		return ""
	}
	return strings.TrimSpace(right)
}

// InOut draws the title and the tab's first line the counts.
func TestBoardStartsWithItsHeadings(t *testing.T) {
	m, _ := board(t, 120, 30, boardFixture())
	if first := lines(m)[0]; !strings.HasPrefix(first, boardNeedYou) || rightOf(first) != "BY PROJECT" {
		t.Errorf("first line %q", first)
	}
}

func TestBoardSections(t *testing.T) {
	m, _ := board(t, 120, 30, boardFixture())
	var left []string
	for _, l := range lines(m) {
		if l := leftOf(l); l != "" {
			left = append(left, l)
		}
	}
	want := []struct{ head, place string }{
		{"NEED YOU", ""},
		{"› ◐ d201 Text box: one line or grows to 5", "Decisions revamp · 5K1"},
		{"  ◐ d199 Esc twice closes the pane?", "Decisions revamp · 5J1"},
		{"  ⇡ d197 Push the rewritten tag", "stock-control catch-up · R1"},
		{"CLAUDE'S CALLS SINCE YOU LOOKED", ""},
		{"  ○ d196 Test name for the ack race", "Decisions revamp · 1A1"},
	}
	if len(left) < len(want) {
		t.Fatalf("left column %q\n%s", left, view(m))
	}
	for i, w := range want {
		got := left[i]
		if !strings.HasPrefix(got, w.head) || !strings.HasSuffix(got, w.place) {
			t.Errorf("row %d %q, want %q ... %q", i, got, w.head, w.place)
		}
	}
	// The place is right-aligned: every row's ends at the same column.
	ends := map[int]bool{}
	for _, l := range left {
		if strings.Contains(l, " d1") {
			ends[DisplayWidth(l)] = true
		}
	}
	if len(ends) != 1 {
		t.Errorf("places end at columns %v\n%s", ends, view(m))
	}
	empty, _ := board(t, 120, 30, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{}}})
	ls := lines(empty)
	if leftOf(ls[0]) != "NEED YOU" || strings.TrimSpace(leftOf(ls[1])) != "Nothing needs you." {
		t.Errorf("empty:\n%s", view(empty))
	}
}

// The ◆n beside a project is purple, the colour that means you.
func TestBoardProjectCountsArePurple(t *testing.T) {
	m, _ := board(t, 120, 30, boardFixture())
	found := false
	for _, l := range m.(OverlayModel).boardRight(60) {
		for _, s := range l.Segs {
			if strings.HasPrefix(s.Text, "◆") {
				found = true
				if s.Style.Colour != "you" {
					t.Errorf("%q has colour %q, want you", s.Text, s.Style.Colour)
				}
			}
		}
	}
	if !found {
		t.Error("no ◆n segment in BY PROJECT")
	}
}

func TestBoardRightList(t *testing.T) {
	m, _ := board(t, 120, 30, boardFixture())
	right := func(m tea.Model) []string {
		var out []string
		for _, l := range lines(m) {
			if r := rightOf(l); r != "" {
				out = append(out, r)
			}
		}
		return out
	}
	squash := func(rows []string) []string {
		var out []string
		for _, r := range rows {
			out = append(out, strings.Join(strings.Fields(r), " "))
		}
		return out
	}
	if got, want := squash(right(m)), []string{"BY PROJECT", "Decisions revamp ◆2 ○1", "stock-control catch-up ◆1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("by project %q, want %q\n%s", got, want, view(m))
	}
	m, _ = ovPress(t, m, "tab")
	if got, want := squash(right(m)), []string{"BY KIND", "◐ changes outcome 2", "⇡ leaves machine 1", "○ easy to undo 1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("by kind %q, want %q\n%s", got, want, view(m))
	}
	m, _ = ovPress(t, m, "tab")
	if got := right(m); len(got) == 0 || got[0] != "BY PROJECT" {
		t.Errorf("tab again %q", got)
	}
	// About a quarter of the width: the column starts past the middle.
	for _, l := range lines(m) {
		if at := strings.Index(l, "│"); at >= 0 {
			if col := DisplayWidth(l[:at]); col < 120/2 || col > 120*4/5 {
				t.Errorf("right list starts at column %d", col)
			}
			break
		}
	}
}

func TestBoardKeys(t *testing.T) {
	m, a := board(t, 120, 30, boardFixture())
	ring := func(m tea.Model) string { return m.(OverlayModel).ring }
	if r := ring(m); r != "row:/f/d201/d201" {
		t.Fatalf("ring starts on %q", r)
	}
	m, _ = ovPress(t, m, "j", "down")
	if r := ring(m); r != "row:/f/d197/d197" {
		t.Errorf("j, down: %q", r)
	}
	m, _ = ovPress(t, m, "down")
	if r := ring(m); r != "call:/f/d196/d196" {
		t.Errorf("down onto the call: %q", r)
	}
	m, _ = ovPress(t, m, "k", "up", "k")
	if r := ring(m); r != "row:/f/d201/d201" {
		t.Errorf("k, up, k: %q", r)
	}
	// enter opens the decision in the panel, as the overlay does.
	m, quit := ovPress(t, m, "enter")
	if p := m.(OverlayModel).panel; p == nil || p.ID != "d201" || quit || len(a.got) != 0 {
		t.Fatalf("enter: panel %+v, quit %v, sent %+v", p, quit, a.got)
	}
	m, _ = ovPress(t, m, "b")
	// s sends that session's answers.
	m, _ = ovPress(t, m, "j", "s")
	if want := (Action{Do: "send", Tab: "t3", Session: "B"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("s sent %+v, want %+v", lastAct(t, a), want)
	}
	// enter on a call opens it, as the overlay's does.
	c, a2 := board(t, 120, 30, boardFixture())
	c, _ = ovPress(t, c, "j", "j", "j")
	ovPress(t, c, "enter")
	eq(t, "enter on a call", a2.got, []Action{{Do: "open", Folder: "/f/d196", ID: "d196"}})
	// o goes to the session's tab.
	sock, got := fakeInOut(t)
	o, a3 := board(t, 120, 30, boardFixture())
	ob := o.(OverlayModel)
	ob.cfg.Socket, ob.cfg.Tab = sock, "pop1"
	_, quit = ovPress(t, ob, "j", "o")
	select {
	case call := <-got:
		args, _ := call["args"].(map[string]any)
		if call["op"] != "goto" || args["id"] != "t3" {
			t.Errorf("InOut was sent %v", call)
		}
	case <-time.After(time.Second):
		t.Fatal("nothing reached InOut")
	}
	if quit {
		t.Error("o quit the board")
	}
	eq(t, "o", a3.got, []Action{{Do: "open-strip", Tab: "t3", Folder: "/f/d199", ID: "d199"}})
}

// Laid out to whatever size InOut gives it, the columns down to the last row.
func TestBoardFillsItsSize(t *testing.T) {
	m, _ := board(t, 120, 30, boardFixture())
	if n := len(lines(m)); n != 30 {
		t.Errorf("%d lines, want 30", n)
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 180, Height: 40})
	ls := lines(m)
	if len(ls) != 40 || DisplayWidth(ls[1]) != 180 {
		t.Errorf("at 180x40: %d lines, columns %d wide", len(ls), DisplayWidth(ls[1]))
	}
}

func TestBoardScrollsWithTheCursor(t *testing.T) {
	var ds []Decision
	for i := range 40 {
		ds = append(ds, od("d"+string(rune('a'+i%26))+strings.Repeat("x", i/26), "Row", impact("easy-to-undo")))
	}
	s := Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{{Tab: Tab{ID: "t1", Number: 1}, Session: "A", Name: "x", Place: &Place{Project: "P", Key: "1A1"}, Decisions: ds}}}}
	m, _ := board(t, 120, 20, s)
	if n := len(lines(m)); n != 20 {
		t.Errorf("%d lines, want 20", n)
	}
	for range 39 {
		m, _ = ovPress(t, m, "j")
	}
	v := view(m)
	if !strings.Contains(v, "› ○ "+ds[39].ID+" ") {
		t.Errorf("ring off screen:\n%s", v)
	}
	if n := len(lines(m)); n != 20 {
		t.Errorf("%d lines after scrolling, want 20", n)
	}
}

func TestBoardPOpensThePane(t *testing.T) {
	m, a := board(t, 120, 30, boardFixture())
	_, quit := ovPress(t, m, "p")
	if quit {
		t.Error("p quit")
	}
	eq(t, "sent", a.got, []Action{{Do: "every"}})
}

func TestBoardHeadingShowsSince(t *testing.T) {
	s := boardFixture()
	g := &s.Overlay.Groups[0]
	g.Place = &Place{Project: "decisions", Key: "5J1"}
	g.Since = "since 2h: 1 new · 2 Claude's calls"
	headOf := func(m tea.Model) Line {
		for _, l := range m.(OverlayModel).boardBody().Lines {
			if l.Name == "group:"+g.Session {
				return l
			}
		}
		t.Fatalf("no heading for %s", g.Session)
		return Line{}
	}
	m, _ := board(t, 160, 30, s)
	if h := headOf(m).Text(); !strings.HasPrefix(h, "decisions · 5J1") || !strings.HasSuffix(h, "since 2h: 1 new · 2 Claude's calls") {
		t.Errorf("wide heading %q", h)
	}
	// 33 columns on the left: only the first part fits, whole.
	m, _ = board(t, 52, 30, s)
	if h := headOf(m).Text(); !strings.HasSuffix(h, "since 2h: 1 new") || strings.Contains(h, "…") {
		t.Errorf("narrow heading %q", h)
	}
	// 31: not even that, so it goes.
	m, _ = board(t, 50, 30, s)
	if h := headOf(m).Text(); strings.Contains(h, "since") {
		t.Errorf("very narrow heading %q", h)
	}
}
