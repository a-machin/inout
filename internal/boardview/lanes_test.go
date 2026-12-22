package boardview

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
)

// lanes is the fake's repo as the server gives it: archived lanes only when
// asked for, and counted.
func (f *fakeServer) lanes(archived bool) board.Lanes {
	out := board.Lanes{From: f.repo.From}
	for _, l := range f.repo.Lanes {
		l.Cards = slices.Clone(l.Cards)
		if l.Archived {
			out.Archived++
			for _, c := range l.Cards {
				if c.Column != board.Done {
					out.Unfinished++
				}
			}
			if !archived {
				continue
			}
		}
		out.Lanes = append(out.Lanes, l)
	}
	return out
}

func (f *fakeServer) laneOf(project string) *board.Lane {
	i := slices.IndexFunc(f.repo.Lanes, func(l board.Lane) bool { return l.Project == project })
	return &f.repo.Lanes[i]
}

func (f *fakeServer) addTo(project, title, notes, column string) (board.Card, error) {
	f.calls = append(f.calls, "in "+project)
	l := f.laneOf(project)
	c := board.Card{ID: "b" + strconv.Itoa(len(l.Cards)+1), Title: title, Notes: notes, Column: column, Added: clock.Unix(), Moved: clock.Unix()}
	l.Cards = append(l.Cards, c)
	return c, nil
}

func (f *fakeServer) updateIn(ref string, column *string) (board.Card, error) {
	project, id := board.SplitRef(ref)
	l := f.laneOf(project)
	for i := range l.Cards {
		if l.Cards[i].ID == id {
			if column != nil {
				l.Cards[i].Column = *column
			}
			return l.Cards[i], nil
		}
	}
	return board.Card{}, board.ErrNoCard
}

func (f *fakeServer) Move(ref, project, column string) (board.Card, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "Move("+ref+" "+project+" "+column+")")
	from, id := board.SplitRef(ref)
	l, to := f.laneOf(from), f.laneOf(project)
	i := slices.IndexFunc(l.Cards, func(c board.Card) bool { return c.ID == id })
	if i < 0 {
		return board.Card{}, board.ErrNoCard
	}
	c := l.Cards[i]
	l.Cards = slices.Delete(l.Cards, i, i+1)
	c.ID, c.Was = "b"+strconv.Itoa(len(to.Cards)+1), ref
	if column != "" {
		c.Column = column
	}
	to.Cards = append(to.Cards, c)
	return c, nil
}

func (f *fakeServer) Fold(project string, folded bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "Fold("+project+" "+strconv.FormatBool(folded)+")")
	f.laneOf(project).Folded = folded
	return nil
}

// repo is three projects of a repo, home with many done cards and wk with no
// cards, and an archived one with two cards left to do.
func repo() *board.Lanes {
	home := board.Lane{Project: "inout", Name: "InOut", Home: true, Cards: []board.Card{
		card("b1", "Board per repo with a lane for each project", board.Todo, "A", 2*time.Hour),
		card("b4", "Record why a tab closed", board.Todo, "restore", 4*time.Hour),
		card("b2", "Main agent per repo", board.Doing, "A", 5*time.Minute),
	}}
	for i := range 6 {
		home.Cards = append(home.Cards, card("b"+strconv.Itoa(10+i), "Finished "+strconv.Itoa(i+1), board.Done, "1K1", time.Duration(i+1)*24*time.Hour))
	}
	moved := card("b2", "Strip shows the count", board.Todo, "A", 10*time.Minute)
	moved.Was = "inout/b7"
	return &board.Lanes{From: "inout", Lanes: []board.Lane{
		home,
		{Project: "dec", Name: "Decisions inside the session", Cards: []board.Card{
			card("b1", "Answer with a number", board.Todo, "1A1", 3*time.Hour),
			moved,
			card("b3", "Popover float", board.Done, "1A1", 26*time.Hour),
		}},
		{Project: "wk", Name: "Weekly improvements", Cards: []board.Card{}},
		{Project: "old", Name: "Old plugins", Archived: true, Cards: []board.Card{
			card("b1", "Left over", board.Todo, "A", 90*24*time.Hour),
			card("b2", "Half done", board.Doing, "A", 90*24*time.Hour),
		}},
	}}
}

func TestGoldenLanes(t *testing.T) {
	golden(t, view(t, &fakeServer{repo: repo()}, 160, 30), "lanes")
	golden(t, view(t, &fakeServer{repo: repo()}, 80, 24), "lanes-80")
}

func TestGoldenEmptyLane(t *testing.T) {
	r := repo()
	r.From = "wk"
	m := view(t, &fakeServer{repo: r}, 80, 24)
	if e, ok := m.at(); !ok || e.ref != "wk/" {
		t.Fatalf("opened from an empty project on %+v", e)
	}
	press(m, "a")
	golden(t, m, "lanes-empty")
	press(m, "First", "enter")
	if e, _ := m.selected(); e.ref != "wk/b1" {
		t.Fatalf("after the add on %q", e.ref)
	}
}

func ref(m *Model) string {
	e, _ := m.at()
	return e.ref
}

// The cursor starts in the lane of the project the board was opened from, and
// goes there again when it is opened from another.
func TestOpensOnItsLane(t *testing.T) {
	r := repo()
	r.From = "dec"
	srv := &fakeServer{repo: r}
	m := view(t, srv, 120, 30)
	if ref(m) != "dec/b1" {
		t.Fatalf("on %q", ref(m))
	}
	press(m, "k", "k") // the heading, then the home's last card
	if ref(m) != "inout/b4" {
		t.Fatalf("up from dec's first card on %q", ref(m))
	}
	run(m, m.read())
	if ref(m) != "inout/b4" {
		t.Fatalf("a read moved the cursor to %q", ref(m))
	}
	srv.repo.From = "wk"
	run(m, m.read())
	if ref(m) != "wk/" {
		t.Fatalf("opened from wk on %q", ref(m))
	}
}

// Down goes through a column's cards and the headings, lane by lane; left and
// right stay in the lane, on its heading where it has no card.
func TestMovingThroughLanes(t *testing.T) {
	m := view(t, &fakeServer{repo: repo()}, 120, 40)
	press(m, "g", "g")
	var got []string
	for range 8 {
		got = append(got, ref(m))
		press(m, "j")
	}
	if want := []string{"inout/", "inout/b1", "inout/b4", "dec/", "dec/b1", "dec/b2", "wk/", "wk/"}; !slices.Equal(got, want) {
		t.Fatalf("down the board: %v, want %v", got, want)
	}
	press(m, "k", "l")
	if ref(m) != "dec/" {
		t.Fatalf("right to a column with none: %q", ref(m))
	}
	press(m, "l")
	if ref(m) != "dec/b3" {
		t.Fatalf("right again: %q", ref(m))
	}
	press(m, "h", "h")
	if ref(m) != "dec/b1" {
		t.Fatalf("back: %q", ref(m))
	}
}

func TestAddGoesToTheLane(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	m.goToLane("dec")
	press(m, "a")
	if !strings.Contains(plain(m), "new todo card in Decisions inside the session › ") {
		t.Fatalf("the box doesn't say where:\n%s", plain(m))
	}
	press(m, "New", "enter")
	if last := srv.calls[len(srv.calls)-1]; last != "in dec" || ref(m) != "dec/b4" {
		t.Fatalf("called %v, on %q", srv.calls, ref(m))
	}
}

// Cards with the same id in two lanes are never taken for each other.
func TestSameIDInTwoLanes(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	m.goToLane("dec")
	press(m, "L")
	if last := srv.calls[len(srv.calls)-1]; last != "Update(dec/b1 column=doing)" || ref(m) != "dec/b1" || m.col != 1 {
		t.Fatalf("%s, on %q", last, ref(m))
	}
	press(m, "d")
	if !strings.Contains(plain(m), "delete dec/b1? y/n") {
		t.Fatalf("the question doesn't say whose:\n%s", plain(m))
	}
}

func TestFolding(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	press(m, "j", "z")
	if ref(m) != "inout/" || strings.Contains(plain(m), "Record why") || !strings.Contains(plain(m), "▸ InOut") {
		t.Fatalf("folded, on %q:\n%s", ref(m), plain(m))
	}
	// A search looks in a folded lane, and leaves out those with no match.
	press(m, "/", "record", "enter")
	if ref(m) != "inout/b4" || strings.Contains(plain(m), "Decisions inside") {
		t.Fatalf("searching, on %q:\n%s", ref(m), plain(m))
	}
	press(m, "esc")
	if strings.Contains(plain(m), "Record why") || ref(m) != "inout/" {
		t.Fatalf("after the search, on %q:\n%s", ref(m), plain(m))
	}
	press(m, "enter")
	if !strings.Contains(plain(m), "Record why") {
		t.Fatalf("not unfolded:\n%s", plain(m))
	}
}

func TestMoveToAnotherLane(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	press(m, "m")
	if out := plain(m); !strings.Contains(out, "move inout/b1 to") || !strings.Contains(out, "1 Decisions inside") || strings.Contains(out, "Old plugins") {
		t.Fatalf("the list of projects:\n%s", out)
	}
	press(m, "esc")
	if len(srv.calls) != 0 || m.pick != nil {
		t.Fatalf("esc: %v", srv.calls)
	}
	press(m, "m", "j", "enter")
	if srv.calls[0] != "Move(inout/b1 wk )" || ref(m) != "wk/b1" || !strings.Contains(plain(m), "inout/b1 is now wk/b1.") {
		t.Fatalf("%v, on %q:\n%s", srv.calls, ref(m), plain(m))
	}
	press(m, "m", "2")
	if last := srv.calls[len(srv.calls)-1]; last != "Move(wk/b1 dec )" || ref(m) != "dec/b4" {
		t.Fatalf("%s, on %q", last, ref(m))
	}
}

// A long done column shows only its newest until D asks for them all.
func TestDoneIsCutShort(t *testing.T) {
	m := view(t, &fakeServer{repo: repo()}, 120, 40)
	if out := plain(m); !strings.Contains(out, "Finished 3") || strings.Contains(out, "Finished 4") || !strings.Contains(out, "+3 more") || !strings.Contains(out, "DONE 7") {
		t.Fatalf("not cut:\n%s", out)
	}
	press(m, "D")
	if out := plain(m); !strings.Contains(out, "Finished 6") || strings.Contains(out, "more") {
		t.Fatalf("not all there:\n%s", out)
	}
}

func TestArchivedLanes(t *testing.T) {
	m := view(t, &fakeServer{repo: repo()}, 120, 40)
	if out := plain(m); !strings.Contains(out, "2 unfinished cards in 1 archived project") || strings.Contains(out, "Old plugins") {
		t.Fatalf("the foot:\n%s", out)
	}
	press(m, "v")
	if out := plain(m); !strings.Contains(out, "Old plugins (archived)") || !strings.Contains(out, "Left over") {
		t.Fatalf("not shown:\n%s", out)
	}
	press(m, "v")
	if strings.Contains(plain(m), "Old plugins") {
		t.Fatal("still shown")
	}
}

// The lanes keep their places while A is at work, and take the server's once
// they have been left for a while.
func TestLanesHoldStill(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	order := func() (out []string) {
		for _, l := range m.lanes {
			out = append(out, l.Project)
		}
		return out
	}
	press(m, "j")
	l := srv.repo.Lanes
	l[1], l[2] = l[2], l[1]
	run(m, m.read())
	if got := order(); !slices.Equal(got, []string{"inout", "dec", "wk"}) {
		t.Fatalf("while at work %v", got)
	}
	on := ref(m)
	m.now = func() time.Time { return clock.Add(2 * time.Minute) }
	run(m, m.read())
	if got := order(); !slices.Equal(got, []string{"inout", "wk", "dec"}) || ref(m) != on {
		t.Fatalf("later %v, on %q", got, ref(m))
	}
}

// In a board taller than the window the cursor's card always shows, a lane's
// first with its heading, and the rule names the lane that has gone off the
// top.
func TestLongLanesScroll(t *testing.T) {
	r := repo()
	for i := range 30 {
		r.Lanes[0].Cards = append(r.Lanes[0].Cards, card("b"+strconv.Itoa(20+i), "Task "+strconv.Itoa(i), board.Todo, "A", time.Hour))
	}
	m := view(t, &fakeServer{repo: r}, 80, 24)
	for range 60 {
		press(m, "j")
		m.View()
		if !slices.ContainsFunc(m.lay.cards[m.col], func(d drawn) bool { return d.id == ref(m) }) &&
			!slices.ContainsFunc(m.lay.lanes, func(l drawnLane) bool { return l.project+"/" == ref(m) && l.y >= 2 && l.y < m.lay.bodyEnd }) {
			t.Fatalf("%s isn't shown:\n%s", ref(m), plain(m))
		}
		for _, l := range strings.Split(plain(m), "\n") {
			if w := len([]rune(l)); w > 80 {
				t.Fatalf("a line %d wide: %q", w, l)
			}
		}
		if ref(m) == "inout/b30" && !strings.HasPrefix(strings.Split(plain(m), "\n")[1], "─ InOut ─") {
			t.Fatalf("the lane isn't named:\n%s", plain(m))
		}
	}
	m.goToLane("dec")
	m.follow()
	if out := plain(m); ref(m) != "dec/b1" || !strings.Contains(out, "Decisions inside") {
		t.Fatalf("on %q:\n%s", ref(m), out)
	}
}

// lineOf is the row s is drawn on.
func lineOf(t *testing.T, m *Model, s string) int {
	t.Helper()
	i := slices.IndexFunc(strings.Split(plain(m), "\n"), func(l string) bool { return strings.Contains(l, s) })
	if i < 0 {
		t.Fatalf("%q isn't shown:\n%s", s, plain(m))
	}
	return i
}

func TestLanesByMouse(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	click := func(x, y int) { mouse(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}) }
	click(20, lineOf(t, m, "Weekly improvements"))
	if ref(m) != "wk/" || len(srv.calls) != 0 {
		t.Fatalf("a click on a heading: on %q, %v", ref(m), srv.calls)
	}
	click(0, lineOf(t, m, "▾ Decisions"))
	if srv.calls[0] != "Fold(dec true)" || ref(m) != "dec/" {
		t.Fatalf("a click on the arrow: %v, on %q", srv.calls, ref(m))
	}
	// A card dragged to another lane goes to it, in the column it is let go in.
	from := lineOf(t, m, "Record why")
	to := lineOf(t, m, "Weekly improvements")
	click(5, from)
	mouse(m, tea.MouseMotionMsg{X: 45, Y: to, Button: tea.MouseLeft})
	if m.dragLane != "wk" || m.drag != 1 {
		t.Fatalf("over %q, column %d", m.dragLane, m.drag)
	}
	mouse(m, tea.MouseReleaseMsg{X: 45, Y: to, Button: tea.MouseLeft})
	if last := srv.calls[len(srv.calls)-1]; last != "Move(inout/b4 wk doing)" || ref(m) != "wk/b1" {
		t.Fatalf("%s, on %q", last, ref(m))
	}
	// Within its lane only the column changes.
	from = lineOf(t, m, "Board per repo")
	click(5, from)
	mouse(m, tea.MouseReleaseMsg{X: 45, Y: from + 1, Button: tea.MouseLeft})
	if last := srv.calls[len(srv.calls)-1]; last != "Update(inout/b1 column=doing)" {
		t.Fatal(last)
	}
}

// One project's file that can't be read is said in its lane, and the rest of
// the board works.
func TestLaneThatCantBeRead(t *testing.T) {
	r := repo()
	r.Lanes[1].Err, r.Lanes[1].Cards = "The board's file can't be read: /x/board.json", nil
	m := view(t, &fakeServer{repo: r}, 120, 40)
	if out := plain(m); !strings.Contains(out, "The board's file can't be read") || !strings.Contains(out, "Record why") {
		t.Fatalf("%s", out)
	}
}

func TestLaneHints(t *testing.T) {
	m := view(t, &fakeServer{repo: repo()}, 120, 40)
	labels := func() string {
		var out []string
		for _, h := range m.Hints() {
			out = append(out, h.Key+" "+h.Label)
		}
		return strings.Join(out, ", ")
	}
	if got := labels(); got != "a add, e edit, s send to main, d delete, / search, H/L move, m to project, z fold, D all done, v archived" {
		t.Errorf("on a card: %s", got)
	}
	m.goToLane("wk")
	if got := labels(); got != "a add, / search, v archived" {
		t.Errorf("on an empty lane: %s", got)
	}
	m.goToLane("inout")
	press(m, "m")
	if got := labels(); got != "↑/↓ project, ⏎ move, esc cancel" {
		t.Errorf("picking a project: %s", got)
	}
}
