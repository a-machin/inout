package pane

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

var overlayNow = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func od(id, title string, over ...func(*Decision)) Decision {
	d := Decision{ID: id, Title: title, State: "open", Section: "needs-you", Kind: "choice", Folder: "/f/" + id}
	for _, f := range over {
		f(&d)
	}
	return d
}

func impact(i string) func(*Decision) { return func(d *Decision) { d.Impact = i } }

// overlayFixture is three groups as serve orders them: the owner's tab,
// another open tab, then a closed session, and one of Claude's calls.
func overlayFixture() Snapshot {
	return Snapshot{Overlay: &Overlay{
		Groups: []OverlayGroup{
			{Tab: Tab{ID: "t3", Number: 3, Name: "decisions-revamp"}, Session: "A", Name: "decisions-revamp", Summary: "Building the overlay",
				Decisions: []Decision{od("d112", "Where the hold lives", impact("hard-to-undo")), od("d113", "Strip wording", state("ready"))}},
			{Tab: Tab{ID: "t5", Number: 5, Name: "invoice-tools"}, Session: "B", Name: "invoice-tools", Summary: "Checkout and cart",
				Decisions: []Decision{od("d7", "Which card type", impact("easy-to-undo"))}},
			{Session: "C", Closed: true, Name: "Checkout page plan", Summary: "Pages and totals",
				Decisions: []Decision{od("d40", "Deny rules", impact("changes-outcome"))}},
		},
		Calls: []Call{{Decision: od("d90", "Cache the store per file", state("sent"))}},
	}}
}

// overlay is an overlay model sized to width, with its clock stopped, and
// the actions it sends kept in a.
func overlay(t *testing.T, width int, s Snapshot) (tea.Model, *acts) {
	t.Helper()
	a := &acts{}
	m := NewOverlay(Config{Act: a.act})
	m.now = func() time.Time { return overlayNow }
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	tm, _ = tm.Update(s)
	return tm, a
}

// ovPress sends keys, running each command as the program would and
// feeding what it returns back in, and says whether one asked to quit. A
// batch's commands run together; one still running after 200ms (a timer
// such as dismiss's one-second check) is left, so tests don't wait.
func ovPress(t *testing.T, m tea.Model, keys ...string) (tea.Model, bool) {
	t.Helper()
	quit := false
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(key(k))
		m, quit = runCmds(m, cmd, quit)
	}
	return m, quit
}

// runCmds runs cmd and every command the messages it returns lead to, each to
// its end: a call dropped for being slow would leave the model waiting for it.
func runCmds(m tea.Model, cmd tea.Cmd, quit bool) (tea.Model, bool) {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.QuitMsg:
			quit = true
		case tea.BatchMsg:
			done := make(chan tea.Msg, len(msg))
			for _, b := range msg {
				if b == nil {
					done <- nil
					continue
				}
				go func() { done <- b() }()
			}
			for range msg {
				got := <-done
				queue = append(queue, func() tea.Msg { return got })
			}
		case nil:
		default:
			var next tea.Cmd
			m, next = m.Update(msg)
			queue = append(queue, next)
		}
	}
	return m, quit
}

func lines(m tea.Model) []string { return strings.Split(view(m), "\n") }

func TestOverlayDrawsOwnerGroupFirst(t *testing.T) {
	m, _ := overlay(t, 100, overlayFixture())
	ls := lines(m)
	var heads []string
	for _, l := range ls {
		if l != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "›") {
			heads = append(heads, l)
		}
	}
	want := []string{
		"decisions-revamp · tab 3",
		"invoice-tools · tab 5",
		"closed",
		"Checkout page plan · closed",
		"Claude's calls since you last looked",
	}
	if !reflect.DeepEqual(heads[:len(want)], want) {
		t.Errorf("headers %q, want %q\n%s", heads, want, view(m))
	}
	var ids []string
	for _, l := range ls {
		if strings.HasPrefix(l, "  ") || strings.HasPrefix(l, "› ") {
			ids = append(ids, strings.Fields(strings.TrimPrefix(l, "›"))[1])
		}
	}
	if !reflect.DeepEqual(ids, []string{"d112", "d113", "d7", "d40", "d90"}) {
		t.Errorf("rows %q\n%s", ids, view(m))
	}
	if !strings.Contains(ls[len(ls)-1], "d90") {
		t.Errorf("last line %q, want the last row and no keys under it", ls[len(ls)-1])
	}
	if !strings.HasPrefix(ls[1], "› ◇ d112") {
		t.Errorf("ring should start on d112: %q", ls[1])
	}
}

func TestOverlayCutsLongTitles(t *testing.T) {
	long := strings.Repeat("abcdefghij", 12)
	m, _ := overlay(t, 60, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "x", Decisions: []Decision{od("d112", long, impact("hard-to-undo"))}},
	}}})
	for _, l := range lines(m) {
		if strings.Contains(l, "d112") {
			if DisplayWidth(l) > 60 || !strings.HasSuffix(l, "…") || strings.Contains(l, "hard to undo") {
				t.Errorf("row %q (%d columns)", l, DisplayWidth(l))
			}
			return
		}
	}
	t.Errorf("no d112 row:\n%s", view(m))
}

func TestOverlayMarkers(t *testing.T) {
	m, _ := overlay(t, 100, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "x", Decisions: []Decision{
			od("d1", "One", impact("easy-to-undo")),
			od("d2", "Two", impact("changes-outcome")),
			od("d3", "Three", impact("hard-to-undo")),
			od("d4", "Four", impact("leaves-machine")),
			od("d5", "Five", state("ready"), impact("hard-to-undo")),
			od("d6", "Six", state("clarity-check")),
			od("d7", "Seven", func(d *Decision) { d.Checking = true }),
			od("d8", "Eight", impact("easy-to-undo"), func(d *Decision) { d.Clarity = "flagged" }),
			od("d9", "Nine", func(d *Decision) { d.Clarity = "not-checked" }),
		}},
	}}})
	want := map[string]string{
		"d1": "easy to undo", "d2": "changes outcome", "d3": "hard to undo", "d4": "leaves machine",
		"d5": "answered", "d6": "being checked", "d7": "being checked", "d8": "easy to undo",
	}
	rows := map[string]string{}
	for _, l := range lines(m) {
		if f := strings.Fields(strings.TrimPrefix(l, "›")); len(f) > 1 && strings.HasPrefix(f[1], "d") {
			rows[f[1]] = strings.TrimRight(l, " ")
		}
	}
	for id, marker := range want {
		if !strings.HasSuffix(rows[id], marker) {
			t.Errorf("%s: %q, want it to end in %q", id, rows[id], marker)
		}
		// Two columns after "Nine · not checked", the longest title.
		if DisplayWidth(strings.TrimSuffix(rows[id], marker)) != DisplayWidth("  ◇ d1 Nine · not checked  ") {
			t.Errorf("%s: marker not aligned: %d columns", id, DisplayWidth(rows[id]))
		}
	}
	if !strings.Contains(rows["d8"], "Eight · flagged") {
		t.Errorf("d8: %q", rows["d8"])
	}
	for _, over := range []func(*Decision){
		func(d *Decision) { d.Clarity = "no-model" },
		func(d *Decision) { d.ImpactNoModel = true },
	} {
		d := od("d7", "What picture goes on the button", over)
		if n := clarityNote(d); n != " · not checked by a model" {
			t.Errorf("on low: %q", n)
		}
		// The Dashboard says it shorter, so the tab's name fits beside it.
		if row := boardRow("k", "", false, d, "", "pantry · tab 2", 70).Text(); !strings.Contains(row, "button · not checked  ") || !strings.Contains(row, "pantry · tab 2") {
			t.Errorf("on the Dashboard: %q", row)
		}
	}
	if !strings.Contains(rows["d9"], "Nine · not checked") {
		t.Errorf("d9: %q", rows["d9"])
	}
}

func TestOverlayCountdown(t *testing.T) {
	s := overlayFixture()
	s.Notice = "Put back d112. It hasn't been sent."
	s.Overlay.Holds = []Hold{{ID: "h1", Owner: "t3", Tab: Tab{ID: "t3", Number: 3}, Session: "A", Decisions: []string{"d112"}, Until: overlayNow.Add(3200 * time.Millisecond)}}
	m, _ := overlay(t, 100, s)
	if first := lines(m)[0]; first != "Sent d112 to tab 3 · u undo ▰▰▰▰▰▰▰▱▱▱" {
		t.Errorf("top line %q", first)
	}
	s.Overlay.Holds[0].Decisions = []string{"d1", "d2", "d3"}
	m, _ = m.Update(s)
	if first := lines(m)[0]; first != "Sent 3 answers to tab 3 · u undo ▰▰▰▰▰▰▰▱▱▱" {
		t.Errorf("three: %q", first)
	}
	s.Overlay.Holds[0] = Hold{ID: "h2", Session: "C", Decisions: []string{"d40"}, Until: overlayNow.Add(time.Second)}
	m, _ = m.Update(s)
	if first := lines(m)[0]; first != "Sent d40 · reopening · u undo ▰▰▱▱▱▱▱▱▱▱" {
		t.Errorf("closed: %q", first)
	}
	s.Overlay.Holds = nil
	m, _ = m.Update(s)
	if first := lines(m)[0]; first != "Put back d112. It hasn't been sent." {
		t.Errorf("no hold, the notice: %q", first)
	}
}

func TestOverlayKeys(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	m, _ = ovPress(t, m, "s")
	if want := (Action{Do: "send", Tab: "t3", Session: "A"}); len(a.got) != 1 || !reflect.DeepEqual(a.got[0], want) {
		t.Fatalf("s sent %+v, want %+v", a.got, want)
	}
	// down skips the headers: d113, d7, then the closed d40.
	m, _ = ovPress(t, m, "down", "j", "down", "s")
	if want := (Action{Do: "send", Session: "C"}); !reflect.DeepEqual(a.got[len(a.got)-1], want) {
		t.Errorf("s on closed sent %+v, want %+v", a.got[len(a.got)-1], want)
	}
	m, _ = ovPress(t, m, "o")
	if v := view(m); !strings.Contains(v, "That session's tab is closed. s reopens it and sends.") {
		t.Errorf("o on closed:\n%s", v)
	}
	m, _ = ovPress(t, m, "u")
	if a.got[len(a.got)-1].Do != "undo" {
		t.Errorf("u sent %+v", a.got[len(a.got)-1])
	}
	// Back up to d112: enter opens it in the panel, sending nothing, and
	// b comes back to the list.
	m, _ = ovPress(t, m, "k", "up", "k", "k")
	n := len(a.got)
	m, quit := ovPress(t, m, "enter")
	if p := m.(OverlayModel).panel; p == nil || p.ID != "d112" || quit || len(a.got) != n {
		t.Errorf("enter: panel %+v, quit %v, sent %+v", p, quit, a.got[n:])
	}
	m, _ = ovPress(t, m, "b")
	if m.(OverlayModel).panel != nil {
		t.Errorf("b didn't leave the panel:\n%s", view(m))
	}
	// The call opens docked, and s does nothing on it.
	m, _ = ovPress(t, m, "j", "j", "j", "j", "s")
	if len(a.got) != n {
		t.Errorf("s on a call sent %+v", a.got[n:])
	}

	checking, a2 := overlay(t, 100, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "x", Decisions: []Decision{od("d112", "Checked", state("clarity-check"))}},
	}}})
	checking, quit = ovPress(t, checking, "enter")
	if quit || len(a2.got) != 0 {
		t.Errorf("enter on being checked: quit %v, sent %+v", quit, a2.got)
	}
	if v := view(checking); !strings.Contains(v, "d112 is being checked. It'll be ready in a few seconds.") {
		t.Errorf("being checked:\n%s", v)
	}
}

func TestOverlayEmpty(t *testing.T) {
	m, _ := overlay(t, 100, Snapshot{Overlay: &Overlay{}})
	if v := view(m); !strings.Contains(v, "Nothing waiting for you.") {
		t.Errorf("empty:\n%s", v)
	}
}

func TestOverlayScrollsToTheRing(t *testing.T) {
	var ds []Decision
	for i := 1; i <= 40; i++ {
		ds = append(ds, od(fmt.Sprintf("d%d", i), "Row"))
	}
	m, _ := overlay(t, 100, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "x", Decisions: ds}}}})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 10})
	if n := len(lines(m)); n > 10 {
		t.Errorf("%d lines in 10 rows", n)
	}
	for range 30 {
		m, _ = ovPress(t, m, "j")
	}
	if !strings.Contains(view(m), "›") {
		t.Errorf("ring scrolled out of view:\n%s", view(m))
	}
}

// A decision with no session: its group says so, and s and o say why they
// do nothing.
func TestOverlayNoSessionGroup(t *testing.T) {
	m, a := overlay(t, 100, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
		{Name: "no session", Decisions: []Decision{od("d5", "Loose one")}},
	}}})
	if ls := lines(m); ls[0] != "no session" {
		t.Errorf("header %q\n%s", ls[0], view(m))
	}
	for _, k := range []string{"s", "o"} {
		got, quit := ovPress(t, m, k)
		if quit || len(a.got) != 0 {
			t.Errorf("%s: quit %v, sent %+v", k, quit, a.got)
		}
		if v := view(got); !strings.Contains(v, "That decision has no session to send to.") {
			t.Errorf("%s:\n%s", k, v)
		}
	}
}

// When the row the cursor is on leaves the list (held, answered elsewhere),
// the cursor stays where it was, on the row now in its place.
func TestOverlayCursorStaysInPlaceWhenItsRowGoes(t *testing.T) {
	m, _ := overlay(t, 100, overlayFixture())
	m, _ = ovPress(t, m, "j")
	if r := m.(OverlayModel).ring; r != "row:/f/d113/d113" {
		t.Fatalf("ring on %q", r)
	}
	s := overlayFixture()
	s.Overlay.Groups[0].Decisions = s.Overlay.Groups[0].Decisions[:1]
	m, _ = m.Update(s)
	if r := m.(OverlayModel).ring; r != "row:/f/d7/d7" {
		t.Errorf("after d113 went, ring on %q, want d7", r)
	}
	// The last row going leaves it on the new last.
	m, _ = ovPress(t, m, "j", "j", "j")
	if r := m.(OverlayModel).ring; r != "call:/f/d90/d90" {
		t.Fatalf("ring on %q", r)
	}
	// A copy: the model holds the last one's Overlay.
	ov := *s.Overlay
	ov.Calls = nil
	s.Overlay = &ov
	m, _ = m.Update(s)
	if r := m.(OverlayModel).ring; r != "row:/f/d40/d40" {
		t.Errorf("after the last went, ring on %q, want d40", r)
	}
}

// A tab InOut hasn't numbered isn't drawn as tab 0.
func TestOverlayNoTabZero(t *testing.T) {
	s := Snapshot{Overlay: &Overlay{
		Groups: []OverlayGroup{{Tab: Tab{ID: "t7", Name: "unnumbered"}, Session: "A", Name: "unnumbered", Decisions: []Decision{od("d1", "Row")}}},
		Holds:  []Hold{{ID: "h1", Tab: Tab{ID: "t7"}, Session: "A", Decisions: []string{"d1"}, Until: overlayNow.Add(2 * time.Second)}},
	}}
	m, _ := overlay(t, 100, s)
	ls := lines(m)
	if ls[0] != "Sent d1 · u undo ▰▰▰▰▱▱▱▱▱▱" {
		t.Errorf("countdown %q", ls[0])
	}
	if ls[1] != "unnumbered" {
		t.Errorf("header %q", ls[1])
	}
}

// Keys that can't do anything say why.
func TestOverlayKeysThatCannotActSaySo(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	m, _ = ovPress(t, m, "j", "j", "j", "j")
	if r := m.(OverlayModel).ring; r != "call:/f/d90/d90" {
		t.Fatalf("ring on %q", r)
	}
	for _, k := range []string{"s", "o"} {
		got, quit := ovPress(t, m, k)
		if quit || len(a.got) != 0 {
			t.Errorf("%s on a call: quit %v, sent %+v", k, quit, a.got)
		}
		if v := view(got); !strings.Contains(v, "That's Claude's call; enter opens it.") {
			t.Errorf("%s on a call:\n%s", k, v)
		}
	}
	empty, a2 := overlay(t, 100, Snapshot{Overlay: &Overlay{}})
	for _, k := range []string{"s", "o", "enter"} {
		got, quit := ovPress(t, empty, k)
		if quit || len(a2.got) != 0 {
			t.Errorf("%s with nothing: quit %v, sent %+v", k, quit, a2.got)
		}
		if v := view(got); !strings.Contains(v, "Nothing selected.") {
			t.Errorf("%s with nothing:\n%s", k, v)
		}
	}
}

func TestOverlayPOpensThePane(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	_, quit := ovPress(t, m, "p")
	if quit {
		t.Error("p quit")
	}
	eq(t, "sent", a.got, []Action{{Do: "every"}})
}

func TestOverlayPBeforeSnapshot(t *testing.T) {
	a := &acts{}
	var m tea.Model = NewOverlay(Config{Act: a.act})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	ovPress(t, m, "p")
	if len(a.got) != 0 {
		t.Errorf("p before a snapshot sent %+v", a.got)
	}
}

func TestBlockedRowShowsWaits(t *testing.T) {
	d := od("d1", "Merge order", impact("hard-to-undo"), func(d *Decision) { d.Waiting = "blocked" })
	mark, st := rowMarker(d)
	line := overlayRow("k", "", false, d, mark, st, 60)
	var text string
	for _, s := range line.Segs {
		text += s.Text
	}
	if !strings.Contains(text, "waits · hard to undo") {
		t.Errorf("row %q: want waits after the title", text)
	}
	var waits *Seg
	for i := range line.Segs {
		if strings.HasPrefix(line.Segs[i].Text, "waits · ") {
			waits = &line.Segs[i]
		}
	}
	if waits == nil || waits.Style.Colour != "claude" {
		t.Errorf("waits seg %+v, want the blocking colour", waits)
	}
	b := boardRow("k", "", false, d, "", "inout", 70)
	var bt string
	for _, s := range b.Segs {
		bt += s.Text
	}
	if !strings.Contains(bt, "waits") {
		t.Errorf("board row %q", bt)
	}
}

// sinceFixture is overlayFixture with A and B saying what moved.
func sinceFixture() Snapshot {
	s := overlayFixture()
	s.Overlay.Groups[0].Since = "since 2h: 1 new · 2 Claude's calls"
	s.Overlay.Groups[1].Since = "since 5m: 1 outcome"
	return s
}

func TestOverlayHeadingShowsSince(t *testing.T) {
	m, _ := overlay(t, 100, sinceFixture())
	var head string
	for _, l := range lines(m) {
		if strings.HasPrefix(l, "decisions-revamp · tab 3") {
			head = l
		}
	}
	if !strings.HasSuffix(head, "since 2h: 1 new · 2 Claude's calls") || strings.Contains(head, "Building the overlay") {
		t.Errorf("heading %q", head)
	}
	// The since text is dim.
	body := m.(OverlayModel).body()
	for _, l := range body.Lines {
		if l.Name == "group:A" {
			last := l.Segs[len(l.Segs)-1]
			if last.Text != "since 2h: 1 new · 2 Claude's calls" || !last.Style.Dim {
				t.Errorf("since seg %+v", last)
			}
		}
	}
	// Narrower: whole parts of the since text go from the end, never cut
	// mid-word.
	m, _ = overlay(t, 45, sinceFixture())
	head = headingOf(m, "decisions-revamp · tab 3")
	if !strings.HasSuffix(head, "since 2h: 1 new") || strings.Contains(head, "Claude") {
		t.Errorf("45-column heading %q", head)
	}
	// Too narrow for even the first part: the since text goes.
	m, _ = overlay(t, 30, sinceFixture())
	head = headingOf(m, "decisions-revamp · tab 3")
	if strings.Contains(head, "since") {
		t.Errorf("very narrow heading %q", head)
	}
}

// headingOf is the drawn line starting with prefix.
func headingOf(m tea.Model, prefix string) string {
	for _, l := range lines(m) {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}

// lookedSessions is the sessions of every looked action that names some.
func lookedSessions(a *acts) [][]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.looks
}

func TestEscMarksTheDrawnSessions(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	_, _ = ovPress(t, m, "esc")
	if got := lookedSessions(a); !reflect.DeepEqual(got, [][]string{{"A", "B", "C"}}) {
		t.Errorf("looked %v, sent %+v", got, a.got)
	}
	if len(a.got) != 0 {
		t.Errorf("esc sent serve %+v besides", a.got)
	}
	// Scrolled so only part of the list shows: only the headings drawn count.
	var ds []Decision
	for i := 1; i <= 20; i++ {
		ds = append(ds, od(fmt.Sprintf("d%d", i), "Row"))
	}
	s := Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "a", Decisions: ds},
		{Tab: Tab{ID: "t5", Number: 5}, Session: "B", Name: "b", Decisions: []Decision{od("d99", "Other")}},
	}}}
	m, a = overlay(t, 100, s)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 10})
	_, _ = ovPress(t, m, "esc")
	if got := lookedSessions(a); !reflect.DeepEqual(got, [][]string{{"A"}}) {
		t.Errorf("at the top, looked %v", got)
	}
	m, a = overlay(t, 100, s)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 10})
	for range 21 {
		m, _ = ovPress(t, m, "j")
	}
	_, _ = ovPress(t, m, "esc")
	if got := lookedSessions(a); !reflect.DeepEqual(got, [][]string{{"A", "B"}}) {
		t.Errorf("at the bottom, looked %v", got)
	}
	// A's heading scrolled off the top, but its rows show: A was drawn.
	m, a = overlay(t, 100, s)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 10})
	for range 14 {
		m, _ = ovPress(t, m, "j")
	}
	if v := view(m); strings.Contains(v, "a · tab 3") || !strings.Contains(v, "d15") {
		t.Fatalf("A's heading should be off the top with rows showing:\n%s", v)
	}
	_, _ = ovPress(t, m, "esc")
	if got := lookedSessions(a); !reflect.DeepEqual(got, [][]string{{"A"}}) {
		t.Errorf("heading off the top, looked %v", got)
	}
}

func TestHideByTabSwitchStillMarks(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	m, cmd := m.Update(tea.BlurMsg{})
	m, _ = runCmds(m, cmd, false)
	if got := lookedSessions(a); !reflect.DeepEqual(got, [][]string{{"A", "B", "C"}}) {
		t.Errorf("tab switch looked %v", got)
	}
	// A second focus-out with no showing between marks nothing more.
	m, cmd = m.Update(tea.BlurMsg{})
	runCmds(m, cmd, false)
	if got := lookedSessions(a); len(got) != 1 {
		t.Errorf("second focus-out looked %v", got)
	}
	// esc then its focus-out marks once.
	m, a = overlay(t, 100, overlayFixture())
	m, _ = ovPress(t, m, "esc")
	m, cmd = m.Update(tea.BlurMsg{})
	runCmds(m, cmd, false)
	if got := lookedSessions(a); len(got) != 1 {
		t.Errorf("esc then focus-out looked %v", got)
	}
	// The big picture marks the sessions with rows drawn.
	ba := &acts{}
	b := NewBoard(Config{Act: ba.act})
	b.now = func() time.Time { return overlayNow }
	var bm tea.Model = b
	bm, _ = bm.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	bm, _ = bm.Update(overlayFixture())
	bm, cmd = bm.Update(tea.BlurMsg{})
	runCmds(bm, cmd, false)
	if got := lookedSessions(ba); !reflect.DeepEqual(got, [][]string{{"A", "B", "C"}}) {
		t.Errorf("board looked %v", got)
	}
}

func TestOpeningADecisionMarksItsSession(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	m, _ = ovPress(t, m, "j", "j", "enter")
	if m.(OverlayModel).panel == nil {
		t.Fatal("panel didn't open")
	}
	if got := lookedSessions(a); !reflect.DeepEqual(got, [][]string{{"B"}}) {
		t.Errorf("opening d7 looked %v", got)
	}
}

// Waiting highlights blockers. The board uses the impact colour.
func TestWaitsColourInTheOverlayAndOnTheBoard(t *testing.T) {
	colour := func(l Line) string {
		for _, s := range l.Segs {
			if s.Text == " waits" || strings.HasPrefix(s.Text, "waits · ") {
				return s.Style.Colour
			}
		}
		return "no waits"
	}
	for _, i := range []string{"hard-to-undo", "leaves-machine", "changes-outcome", "easy-to-undo"} {
		d := od("d1", "Merge order", impact(i), func(d *Decision) { d.Waiting = "blocked" })
		mark, st := rowMarker(d)
		_, want := marker(d)
		if got := colour(overlayRow("k", "", false, d, mark, st, 60)); got != "claude" {
			t.Errorf("%s: overlay %q, want claude", i, got)
		}
		if got := colour(boardRow("k", "", false, d, "", "inout", 70)); got != want.Colour {
			t.Errorf("%s: board %q, want %q", i, got, want.Colour)
		}
	}
}
