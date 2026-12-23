package boardview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
)

// A card opens to all it has, and esc goes back to the same place.
func TestOpenCard(t *testing.T) {
	cards := sample()
	cards[1].Notes = "WHAT HAPPENS NOW\nIt hangs.\n\n- one\n- two"
	m := view(t, &fakeServer{cards: cards}, 100, 24)
	press(m, "j")
	before := plain(m)
	press(m, "enter")
	golden(t, m, "open-card")
	press(m, "esc")
	if got := plain(m); got != before || m.reading != "" {
		t.Fatalf("back isn't to where it was:\n%s", got)
	}
}

// Left and right go through the column with the card open, past the lanes'
// headings, and stop at its ends.
func TestTurnPages(t *testing.T) {
	m := view(t, &fakeServer{repo: repo()}, 120, 40)
	press(m, "enter")
	var seen []string
	for range 10 {
		seen = append(seen, m.reading)
		press(m, "l")
	}
	if seen[0] == seen[1] || seen[8] != seen[9] || strings.Contains(strings.Join(seen, " ")+" ", "/ ") {
		t.Fatalf("went through %v", seen)
	}
	if e, _ := m.at(); e.ref != m.reading {
		t.Errorf("the cursor is on %s with %s open", e.ref, m.reading)
	}
	press(m, "left")
	if m.reading == seen[9] {
		t.Error("left doesn't go back one")
	}
}

// The board's own keys act on the open card, which stays open.
func TestKeysOnOpenCard(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 100, 24)
	press(m, "enter", "L")
	if got := srv.last(); got != "Update(b14 column=doing)" || m.reading != "b14" || m.col != 1 {
		t.Fatalf("L: %q, open %q, column %d", got, m.reading, m.col)
	}
	press(m, "t")
	if got := srv.last(); got != "Update(b14 take=true)" || !strings.Contains(plain(m), "you're on it") {
		t.Fatalf("t: %q\n%s", got, plain(m))
	}
	press(m, "e", "!", "esc")
	if got := srv.last(); got != "Update(b14 title=Retry on socket close!)" || m.reading != "b14" || m.edit != nil {
		t.Fatalf("e: %q, open %q", got, m.reading)
	}
	press(m, "d", "y")
	if got := srv.last(); got != "Delete(b14)" || m.reading != "" {
		t.Fatalf("d: %q, open %q", got, m.reading)
	}
}

// A card moved to another project stays open under its new name, and one that
// goes from the board closes.
func TestOpenCardThatGoes(t *testing.T) {
	m := view(t, &fakeServer{repo: repo()}, 120, 40)
	press(m, "enter", "m", "enter")
	if m.reading == "" || !m.has(m.reading) {
		t.Fatalf("open %q after the move", m.reading)
	}
	srv := &fakeServer{cards: sample()}
	m = view(t, srv, 100, 24)
	press(m, "enter")
	srv.cards = srv.cards[1:]
	run(m, m.read())
	if m.reading != "" || !strings.Contains(plain(m), "b14 is no longer on the board.") {
		t.Fatalf("open %q:\n%s", m.reading, plain(m))
	}
}

// memDrafts keeps drafts as the files do, for more than one Model.
func memDrafts(t *testing.T) draftDir { return draftDir(filepath.Join(t.TempDir(), "drafts")) }

func withDrafts(t *testing.T, srv *fakeServer, d Drafts) *Model {
	m := view(t, &fakeServer{}, 100, 24)
	m.srv, m.Drafts, m.kept, m.loaded = srv, d, nil, false
	run(m, m.read())
	return m
}

// What was typed when the program stopped is there for the next one, and is
// gone once it's on the card.
func TestDraftsOutliveTheProgram(t *testing.T) {
	d := memDrafts(t)
	srv := &fakeServer{cards: sample()}
	m := withDrafts(t, srv, d)
	press(m, "e", "tab", "half a though")
	m.Update(tea.KeyPressMsg{Code: 't', Text: "t"}) // not written yet
	m.Close()

	m = withDrafts(t, srv, d)
	if !strings.Contains(plain(m), "you · 2h ✎") {
		t.Fatalf("the card doesn't say it has an edit:\n%s", plain(m))
	}
	press(m, "enter")
	if !strings.Contains(plain(m), "✎ edit not saved") {
		t.Fatalf("nor open:\n%s", plain(m))
	}
	press(m, "e", "esc")
	if got := srv.last(); got != "Update(b14 notes=half a thought)" {
		t.Fatalf("got %q", got)
	}
	if left := d.Load(); len(left) != 0 {
		t.Errorf("left behind %+v", left)
	}

	// A new card, kept by esc.
	press(m, "esc", "a", "New", "tab", "one", "enter", "two", "esc")
	m = withDrafts(t, srv, d)
	if got := bottomLine(m); got != "draft › New one two" {
		t.Fatalf("the foot says %q", got)
	}
	press(m, "a", "ctrl+s")
	if got := srv.last(); got != "Add(New|one\ntwo|todo)" || len(d.Load()) != 0 {
		t.Fatalf("got %q, left %+v", got, d.Load())
	}
}

// A draft of a card that has gone is a new card's.
func TestDraftOfAGoneCard(t *testing.T) {
	d := memDrafts(t)
	srv := &fakeServer{cards: sample()}
	m := withDrafts(t, srv, d)
	press(m, "e", "!")
	m.Close()
	srv.cards = srv.cards[1:]
	m = withDrafts(t, srv, d)
	if got := bottomLine(m); got != "draft › Retry on socket close!" {
		t.Fatalf("the foot says %q", got)
	}
	if left := d.Load(); len(left) != 1 || left[0].ID != "" {
		t.Errorf("on disk %+v", left)
	}
}

// ctrl+c asks, and only y throws away.
func TestThrowAway(t *testing.T) {
	d := memDrafts(t)
	srv := &fakeServer{cards: sample()}
	m := withDrafts(t, srv, d)
	press(m, "e", "!", "ctrl+c", "n")
	if m.edit == nil || m.edit.title.Value() != "Retry on socket close!" {
		t.Fatal("n threw it away, or was typed")
	}
	press(m, "ctrl+c", "y")
	if m.edit != nil || len(srv.calls) != 0 || len(d.Load()) != 0 {
		t.Fatalf("up %v, calls %v, left %v", m.edit != nil, srv.calls, d.Load())
	}
}

// An add or a save that fails leaves the text in the editor and on disk.
func TestAFailedAddIsKept(t *testing.T) {
	d := memDrafts(t)
	srv := &fakeServer{cards: sample(), addErr: os.ErrPermission}
	m := withDrafts(t, srv, d)
	press(m, "a", "New", "enter")
	if m.edit == nil || m.edit.title.Value() != "New" || len(d.Load()) != 1 {
		t.Fatalf("up %v, on disk %+v", m.edit != nil, d.Load())
	}
}

// Notes changed by an agent meanwhile aren't lost and neither are A's.
func TestNotesChangedMeanwhile(t *testing.T) {
	cards := sample()
	cards[0].Notes = "one\ntwo"
	srv := &fakeServer{cards: cards}
	m := view(t, srv, 100, 24)
	// It added a line: both are kept, unasked.
	press(m, "e", "tab", "!")
	othersEdit(m, srv, func(c *board.Card) { c.Notes += "\nDone in abc123." })
	press(m, "esc")
	if got := srv.cards[0].Notes; got != "one\ntwo!\nDone in abc123." || m.edit != nil {
		t.Fatalf("the notes are %q, editor up %v", got, m.edit != nil)
	}
	// It wrote them again: its version goes under A's, and nothing is saved
	// until A has seen it.
	press(m, "e", "tab", "?")
	othersEdit(m, srv, func(c *board.Card) { c.Notes = "all new" })
	press(m, "esc")
	got := m.edit.notes.Value()
	if srv.cards[0].Notes != "all new" || !strings.HasPrefix(got, "one\ntwo!\nDone in abc123.?") || !strings.HasSuffix(got, "all new") {
		t.Fatalf("the card has %q, the editor %q", srv.cards[0].Notes, got)
	}
	press(m, "esc")
	if m.edit != nil || srv.cards[0].Notes != got {
		t.Fatalf("saving again left %q", srv.cards[0].Notes)
	}
	// It changed between the last read and the save: refused, and still here.
	press(m, "e", "tab", "+")
	srv.cards[0].Notes = "newer"
	press(m, "esc")
	if m.edit == nil || srv.cards[0].Notes != "newer" || !strings.Contains(plain(m), "The card changed as you saved") {
		t.Fatalf("the card has %q\n%s", srv.cards[0].Notes, plain(m))
	}
}

func TestBothNotes(t *testing.T) {
	for _, tt := range []struct{ was, mine, theirs, want string }{
		{"a", "a!", "a\nb", "a!\nb"},
		{"a", "a\nb", "A", "A\nb"},
		{"a", "a\nb", "a\nc", "a\nb\nc"},
		{"", "mine", "theirs", "mine\ntheirs"},
		{"a", "b", "c", ""},
		{"a", "b", "abc", ""}, // the line itself changed
	} {
		if got, ok := bothNotes(tt.was, tt.mine, tt.theirs); got != tt.want || ok != (tt.want != "") {
			t.Errorf("bothNotes(%q, %q, %q) = %q, %v", tt.was, tt.mine, tt.theirs, got, ok)
		}
	}
}

// The title takes the first line of a paste and the notes the rest.
func TestPasteFillsBoth(t *testing.T) {
	srv := &fakeServer{}
	m := view(t, srv, 100, 24)
	press(m, "a")
	m.Update(tea.PasteMsg{Content: "Title\r\nnote 1\r\nnote 2"})
	press(m, "ctrl+s")
	if got := srv.last(); got != "Add(Title|note 1\nnote 2|todo)" {
		t.Fatalf("got %q", got)
	}
}

// Up and down go between the title and the notes, and a click puts the cursor
// where it is.
func TestMovingInTheEditor(t *testing.T) {
	cards := sample()
	cards[0].Notes = "alpha\nbeta"
	m := view(t, &fakeServer{cards: cards}, 100, 24)
	press(m, "e", "down", "1")
	if got := m.edit.notes.Value(); got != "1alpha\nbeta" {
		t.Fatalf("down from the title: %q", got)
	}
	press(m, "up", "2")
	if got := m.edit.title.Value(); m.edit.inNotes || !strings.Contains(got, "2") {
		t.Fatalf("up from the notes: %q", got)
	}
	m.View()
	click(m, 1+2, m.edit.notesY+1)
	press(m, "3")
	if got := m.edit.notes.Value(); got != "1alpha\nbe3ta" {
		t.Fatalf("a click in the notes: %q", got)
	}
	click(m, 1, m.edit.titleY)
	press(m, "4")
	if got := m.edit.title.Value(); !strings.HasPrefix(got, "4") {
		t.Fatalf("a click in the title: %q", got)
	}
}

// Every size draws, within its rows.
func TestPagesInAnySize(t *testing.T) {
	cards := sample()
	cards[0].Notes = strings.Repeat("a long line of notes ", 60)
	for _, keys := range [][]string{{"enter"}, {"e"}, {"e", "tab"}, {"enter", "d"}} {
		for _, w := range []int{1, 3, 10, 80, 200} {
			for _, h := range []int{1, 2, 4, 8, 24, 50} {
				m := view(t, &fakeServer{cards: cards}, w, h)
				press(m, keys...)
				if n := strings.Count(plain(m), "\n") + 1; n > h {
					t.Errorf("%v at %dx%d drew %d rows", keys, w, h, n)
				}
			}
		}
	}
}

// The mark of who is at work now is only on cards in progress.
func TestWhoIsWorking(t *testing.T) {
	r := repo()
	r.Lanes[0].Now = map[string]string{"main": board.OnWorking, "A": board.OnNeedsYou}
	for i := range r.Lanes[0].Cards {
		r.Lanes[0].Cards[i].On = "main"
	}
	m := view(t, &fakeServer{repo: r}, 160, 40)
	doing := 0
	for _, c := range r.Lanes[0].Cards {
		if c.Column == board.Doing {
			doing++
		}
	}
	if got := strings.Count(plain(m), "◌ main"); got != doing || doing == 0 {
		t.Errorf("%d marks for %d cards in progress:\n%s", got, doing, plain(m))
	}
}

// What's under the pointer lights, a move on the same card draws nothing
// again, and off the board nothing is lit.
func TestHover(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	before := m.View().Content
	move := func(x, y int) { m.Update(tea.MouseMotionMsg{X: x, Y: y}) }
	move(5, 4)
	if !m.stale || m.hover != "b15" {
		t.Fatalf("on %q", m.hover)
	}
	if m.View().Content == before {
		t.Error("nothing lit")
	}
	move(6, 5)
	if m.stale {
		t.Error("a move on the same card draws again")
	}
	move(120, 30)
	if m.View().Content != before {
		t.Error("it stays lit once the pointer has gone")
	}
}

// A read that says what the last did draws nothing again until an age may
// have changed.
func TestAStillBoardIsNotDrawnAgain(t *testing.T) {
	now := clock
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	m.now = func() time.Time { return now }
	m.View()
	m.Update(m.read()())
	m.Update(tickMsg{})
	if m.stale {
		t.Error("the same cards are drawn again")
	}
	before := m.View().Content
	now = now.Add(time.Minute)
	if m.View().Content == before {
		t.Error("the ages stand still")
	}
}
