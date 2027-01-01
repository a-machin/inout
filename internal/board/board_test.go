package board

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var t0 = time.Unix(1_700_000_000, 0)

func open(t *testing.T) (*Board, string) {
	t.Helper()
	dir := t.TempDir()
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b, dir
}

func add(t *testing.T, b *Board, c Card, now time.Time) Card {
	t.Helper()
	got, err := b.Add(c, now)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAddGivesIDsAndTimes(t *testing.T) {
	b, _ := open(t)
	c1 := add(t, b, Card{Title: "one"}, t0)
	c2 := add(t, b, Card{Title: "two"}, t0.Add(time.Minute))
	if c1.ID != "b1" || c2.ID != "b2" {
		t.Fatalf("ids = %q, %q", c1.ID, c2.ID)
	}
	if c1.Column != Todo {
		t.Fatalf("column = %q, want todo", c1.Column)
	}
	if c1.Added != t0.Unix() || c1.Moved != t0.Unix() {
		t.Fatalf("added %d moved %d, want %d", c1.Added, c1.Moved, t0.Unix())
	}
}

func TestIDsNeverReused(t *testing.T) {
	b, dir := open(t)
	add(t, b, Card{Title: "one"}, t0)
	c2 := add(t, b, Card{Title: "two"}, t0)
	if _, err := b.Delete(c2.ID, nil, t0); err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := add(t, b, Card{Title: "three"}, t0); c.ID != "b3" {
		t.Fatalf("id = %q, want b3", c.ID)
	}
	if _, err := b.Delete("b99", nil, t0); !errors.Is(err, ErrNoCard) {
		t.Fatalf("delete unknown = %v, want ErrNoCard", err)
	}
}

func TestAddRefuses(t *testing.T) {
	b, dir := open(t)
	if _, err := b.Add(Card{Title: "  "}, t0); err == nil {
		t.Fatal("empty title accepted")
	}
	if _, err := b.Add(Card{Title: "x", Column: "later"}, t0); err == nil {
		t.Fatal("column later accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "board.json")); !os.IsNotExist(err) {
		t.Fatalf("a refused add wrote a file: %v", err)
	}
	if cards, _ := b.List("", ""); len(cards) != 0 {
		t.Fatalf("%d cards after refused adds", len(cards))
	}
}

func TestTitleIsOneLine(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{
		Title: "a\nb",
		Notes: strings.Repeat("n", 3000),
	}, t0)
	if c.Title != "a b" {
		t.Fatalf("title = %q", c.Title)
	}
	if len([]rune(c.Notes)) != 2000 {
		t.Fatalf("notes = %d runes, want 2000", len([]rune(c.Notes)))
	}
	long := add(t, b, Card{Title: strings.Repeat("é", 300)}, t0)
	if len([]rune(long.Title)) != 200 {
		t.Fatalf("title = %d runes, want 200", len([]rune(long.Title)))
	}
	ch := strings.Repeat("x", 300)
	u, err := b.Update(c.ID, Change{Title: &ch}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(u.Title)) != 200 {
		t.Fatalf("updated title = %d runes, want 200", len([]rune(u.Title)))
	}
}

// A title cut where a space falls doesn't end in it.
func TestTitleCutOnASpaceHasNoneAtTheEnd(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{Title: strings.Repeat("x", 199) + " y"}, t0)
	if want := strings.Repeat("x", 199); c.Title != want {
		t.Fatalf("title ends %q, want %d x's and no space", c.Title[len(c.Title)-3:], len(want))
	}
	long := strings.Repeat("z", 199) + " w"
	u, err := b.Update(c.ID, Change{Title: &long}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("z", 199); u.Title != want {
		t.Fatalf("updated title ends %q, want no space", u.Title[len(u.Title)-3:])
	}
}

func str(s string) *string { return &s }

func TestUpdateMoves(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{Title: "one"}, t0)
	t1 := t0.Add(time.Hour)
	u, err := b.Update(c.ID, Change{Column: str(Doing), On: str("1C1")}, t1)
	if err != nil {
		t.Fatal(err)
	}
	if u.Column != Doing || u.Moved != t1.Unix() || u.On != "1C1" || u.Added != t0.Unix() {
		t.Fatalf("after move to doing: %+v", u)
	}
	t2 := t1.Add(time.Hour)
	u, err = b.Update(c.ID, Change{Title: str("renamed")}, t2)
	if err != nil {
		t.Fatal(err)
	}
	if u.Title != "renamed" || u.Edited != t2.Unix() || u.Moved != t1.Unix() {
		t.Fatalf("after title change: %+v", u)
	}
	t3 := t2.Add(time.Hour)
	u, err = b.Update(c.ID, Change{Column: str(Todo)}, t3)
	if err != nil {
		t.Fatal(err)
	}
	if u.Column != Todo || u.On != "" || u.Moved != t3.Unix() {
		t.Fatalf("after move to todo: %+v", u)
	}
	if _, err := b.Update(c.ID, Change{Column: str("later")}, t3); err == nil {
		t.Fatal("column later accepted")
	}
	if _, err := b.Update(c.ID, Change{Title: str(" ")}, t3); err == nil {
		t.Fatal("empty title accepted")
	}
	if _, err := b.Update("b99", Change{Title: str("x")}, t3); !errors.Is(err, ErrNoCard) {
		t.Fatalf("unknown id = %v, want ErrNoCard", err)
	}
}

// Notes alone are an edit, and put the card nowhere else.
func TestNotesOnlyUpdateSetsEdited(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{Title: "one"}, t0)
	t1 := t0.Add(time.Hour)
	u, err := b.Update(c.ID, Change{Notes: str("more")}, t1)
	if err != nil {
		t.Fatal(err)
	}
	if u.Notes != "more" || u.Edited != t1.Unix() || u.Moved != t0.Unix() {
		t.Fatalf("after notes change: %+v", u)
	}
}

// Moving a card to the column it is in isn't a move.
func TestMoveToTheSameColumnLeavesMoved(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{Title: "one"}, t0)
	t1 := t0.Add(time.Hour)
	u, err := b.Update(c.ID, Change{Column: str(Todo)}, t1)
	if err != nil {
		t.Fatal(err)
	}
	if u.Moved != t0.Unix() || u.Edited != 0 {
		t.Fatalf("after moving todo to todo: %+v", u)
	}
	if _, err = b.Update(c.ID, Change{Column: str(Doing)}, t1); err != nil {
		t.Fatal(err)
	}
	t2 := t1.Add(time.Hour)
	if u, err = b.Update(c.ID, Change{Column: str(Doing)}, t2); err != nil || u.Moved != t1.Unix() {
		t.Fatalf("after moving doing to doing: %+v, %v", u, err)
	}
}

func TestListOrder(t *testing.T) {
	b, _ := open(t)
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	d1 := add(t, b, Card{Title: "d1"}, at(1))
	add(t, b, Card{Title: "t1"}, at(2))
	g1 := add(t, b, Card{Title: "g1"}, at(3))
	d2 := add(t, b, Card{Title: "d2"}, at(4))
	add(t, b, Card{Title: "t2"}, at(5))
	g2 := add(t, b, Card{Title: "g2"}, at(6))
	mv := func(id, col string, n int) {
		if _, err := b.Update(id, Change{Column: str(col)}, at(n)); err != nil {
			t.Fatal(err)
		}
	}
	mv(d1.ID, Done, 20)
	mv(d2.ID, Done, 10)
	mv(g1.ID, Doing, 30)
	mv(g2.ID, Doing, 31)
	cards, err := b.List("", "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cards {
		got = append(got, c.Title)
	}
	want := []string{"t1", "t2", "g1", "g2", "d1", "d2"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("order = %v, want %v", got, want)
	}
	only, _ := b.List("", Done)
	if len(only) != 2 || only[0].ID != d1.ID {
		t.Fatalf("done column = %+v", only)
	}
}

func TestSearch(t *testing.T) {
	b, _ := open(t)
	for i := 0; i < 11; i++ {
		add(t, b, Card{Title: "filler"}, t0)
	}
	c12 := add(t, b, Card{
		Title: "Retry on socket close",
		Notes: "back off with jitter",
		By:    From{Key: "1C2", Title: "wire"},
	}, t0)
	if _, err := b.Update(c12.ID, Change{Column: str(Doing), On: str("main")}, t0); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		search string
		want   int
	}{
		{"socket RETRY", 1},
		{"b12", 1},
		{"jitter", 1},
		{"1c2", 1},
		{"MAIN", 1},
		{"socket nothere", 0},
		{"", 12},
		{"  ", 12},
	}
	for _, tc := range cases {
		got, err := b.List(tc.search, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != tc.want {
			t.Errorf("List(%q) = %d cards, want %d", tc.search, len(got), tc.want)
		}
	}
	if !Matches(c12, "socket") || Matches(c12, "zzz") {
		t.Error("Matches disagrees with List")
	}
}

func TestCounts(t *testing.T) {
	b, _ := open(t)
	cols := []string{Todo, Todo, Todo, Doing, Done, Done}
	for _, col := range cols {
		add(t, b, Card{Title: "x", Column: col}, t0)
	}
	if td, dg, dn := b.Counts(); td != 3 || dg != 1 || dn != 2 {
		t.Fatalf("counts = %d %d %d", td, dg, dn)
	}
}

func TestConcurrentAddsKeepEveryCard(t *testing.T) {
	b, dir := open(t)
	var wg sync.WaitGroup
	for g := 0; g < 2; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if _, err := b.Add(Card{Title: "x"}, t0); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cards, _ := b.List("", "")
	ids := map[string]bool{}
	for _, c := range cards {
		ids[c.ID] = true
	}
	if len(cards) != 100 || len(ids) != 100 {
		t.Fatalf("%d cards, %d distinct ids", len(cards), len(ids))
	}
}

// A file that can't be read is an error, not an empty board, and no change
// writes over it. Mending or removing it brings the board back.
func TestUnreadableFile(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	b, dir := open(t)
	path := filepath.Join(dir, "board.json")
	add(t, b, Card{Title: "kept"}, t0)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	title := "new"
	refused := func(what string) {
		t.Helper()
		before, _ := os.ReadFile(path)
		if cards, err := b.List("", ""); err == nil || err.Error() != "The board's file can't be read: "+path || cards != nil {
			t.Errorf("%s: List = %v, %v", what, cards, err)
		}
		_, addErr := b.Add(Card{Title: "fresh"}, t0)
		_, updateErr := b.Update("b1", Change{Title: &title}, t0)
		_, deleteErr := b.Delete("b1", nil, t0)
		_, restoreErr := b.Restore("b1", nil, t0)
		for op, err := range map[string]error{"Add": addErr, "Update": updateErr, "Delete": deleteErr, "Restore": restoreErr} {
			if err == nil || err.Error() != "The board's file can't be read, so nothing was changed: "+path {
				t.Errorf("%s: %s gave %v", what, op, err)
			}
		}
		if td, dg, dn := b.Counts(); td != 0 || dg != 0 || dn != 0 {
			t.Errorf("%s: counts %d, %d, %d", what, td, dg, dn)
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, before) {
			t.Errorf("%s: the file changed to %q", what, got)
		}
	}
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("{")
	refused("cut short")
	refused("cut short, asked again")
	if n := strings.Count(logs.String(), "\n"); n != 1 || !strings.Contains(logs.String(), path) {
		t.Errorf("want the cause logged once, got %q", logs.String())
	}
	write(`{"next": "two"}`)
	refused("the wrong shape")
	if n := strings.Count(logs.String(), "\n"); n != 2 {
		t.Errorf("want the new cause logged, got %q", logs.String())
	}

	write(string(good))
	if cards, err := b.List("", ""); err != nil || len(cards) != 1 || cards[0].Title != "kept" {
		t.Fatalf("mended: %v, %v", cards, err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	refused("not allowed")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if cards, err := b.List("", ""); err != nil || len(cards) != 0 {
		t.Fatalf("removed: %v, %v", cards, err)
	}
	write("")
	if c := add(t, b, Card{Title: "fresh"}, t0); c.ID != "b1" {
		t.Fatalf("id in an empty file = %q", c.ID)
	}
}

// Waiting is the server's to say: it is never in the file, whoever passes
// it in, nor read from it.
func TestWaitingNeverKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "board.json")
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := add(t, b, Card{Title: "one", Waiting: true}, t0); c.Waiting {
		t.Fatal("Add gave a waiting card")
	}
	if got, _ := os.ReadFile(path); strings.Contains(string(got), "waiting") {
		t.Fatalf("the file has it after an add: %s", got)
	}
	if err := os.WriteFile(path, []byte(`{"next": 2, "cards": [{"id": "b1", "title": "one", "column": "todo", "waiting": true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if cards, _ := b.List("", ""); len(cards) != 1 || cards[0].Waiting {
		t.Fatalf("read as %+v", cards)
	}
	notes := "n"
	if c, err := b.Update("b1", Change{Notes: &notes}, t0); err != nil || c.Waiting {
		t.Fatalf("updated %+v, %v", c, err)
	}
	if got, _ := os.ReadFile(path); strings.Contains(string(got), "waiting") {
		t.Fatalf("the file has it after an update: %s", got)
	}
}

func TestFromName(t *testing.T) {
	cases := []struct {
		f    From
		want string
	}{
		{From{Key: "A"}, "A"},
		{From{Tab: "t1", Key: "A"}, "session A"},
		{From{Key: "1C1", Title: "wire"}, "1C1 wire"},
		{From{}, "someone"},
	}
	for _, tc := range cases {
		if got := tc.f.Name(); got != tc.want {
			t.Errorf("%+v.Name() = %q, want %q", tc.f, got, tc.want)
		}
	}
}

// A card in todo can be taken and keeps its On, also through an edit; only
// moving it to todo from another column clears it, whatever the change says.
func TestTodoCardCanBeTaken(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{Title: "one"}, t0)
	u, err := b.Update(c.ID, Change{On: str("1C1")}, t0)
	if err != nil || u.Column != Todo || u.On != "1C1" {
		t.Fatalf("taken in todo: %+v, %v", u, err)
	}
	if u, err = b.Update(c.ID, Change{Title: str("renamed")}, t0); err != nil || u.On != "1C1" {
		t.Fatalf("edited in todo: %+v, %v", u, err)
	}
	if _, err = b.Update(c.ID, Change{Column: str(Doing)}, t0); err != nil {
		t.Fatal(err)
	}
	if u, err = b.Update(c.ID, Change{Column: str(Todo), On: str("1B1")}, t0); err != nil || u.On != "" {
		t.Fatalf("moved back to todo: %+v, %v", u, err)
	}
}

// The mover goes on a card moved to doing only if nobody is on it, settled
// under the store's lock: the second mover finds the first on it.
func TestMoverGoesOnOnlyIfNobodyIs(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{Title: "one"}, t0)
	u, err := b.Update(c.ID, Change{Column: str(Doing), Mover: "1B1"}, t0)
	if err != nil || u.On != "1B1" {
		t.Fatalf("first mover: %+v, %v", u, err)
	}
	if u, err = b.Update(c.ID, Change{Column: str(Doing), Mover: "1B2"}, t0); err != nil || u.On != "1B1" {
		t.Fatalf("second mover: %+v, %v", u, err)
	}
	// An explicit On, even none, beats the mover.
	d := add(t, b, Card{Title: "two"}, t0)
	if u, err = b.Update(d.ID, Change{Column: str(Doing), On: str(""), Mover: "1B1"}, t0); err != nil || u.On != "" {
		t.Fatalf("take false with a move: %+v, %v", u, err)
	}
	// Moving to another column doesn't put the mover on it.
	e := add(t, b, Card{Title: "three"}, t0)
	if u, err = b.Update(e.ID, Change{Column: str(Done), Mover: "1B1"}, t0); err != nil || u.On != "" {
		t.Fatalf("move to done: %+v, %v", u, err)
	}
}

// Two movers at once: both are told the same one is on the card.
func TestConcurrentMoversAgree(t *testing.T) {
	for range 20 {
		b, _ := open(t)
		c := add(t, b, Card{Title: "one"}, t0)
		got := make([]string, 2)
		var wg sync.WaitGroup
		for i, who := range []string{"1B1", "1B2"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				u, err := b.Update(c.ID, Change{Column: str(Doing), Mover: who}, t0)
				if err != nil {
					t.Error(err)
				}
				got[i] = u.On
			}()
		}
		wg.Wait()
		if got[0] == "" || got[0] != got[1] {
			t.Fatalf("the movers were told %q and %q", got[0], got[1])
		}
	}
}

// A change to a card that has other text by now is refused, and only what
// the change is to counts.
func TestUpdateRefusesAStaleEdit(t *testing.T) {
	b, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	if _, err := b.Add(Card{Title: "one", Notes: "theirs"}, now); err != nil {
		t.Fatal(err)
	}
	mine, was := "mine", &Text{Title: "one", Notes: "old"}
	if _, err := b.Update("b1", Change{Notes: &mine, Was: was}, now); !errors.Is(err, ErrChanged) {
		t.Fatalf("got %v, want ErrChanged", err)
	}
	c, err := b.Update("b1", Change{Title: &mine, Was: was}, now)
	if err != nil || c.Title != "mine" || c.Notes != "theirs" {
		t.Fatalf("got %+v, %v", c, err)
	}
}

// The file is read again once something else has written it, and what a
// caller does to the cards it got changes no one else's.
func TestListSeesTheFileChange(t *testing.T) {
	dir := t.TempDir()
	b, _ := Open(dir)
	other, _ := Open(dir)
	if _, err := b.Add(Card{Title: "one"}, time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	first, _ := b.List("", "")
	first[0].Title = "changed by the caller"
	if again, _ := b.List("", ""); again[0].Title != "one" {
		t.Fatalf("got %q", again[0].Title)
	}
	if _, err := other.Add(Card{Title: "two"}, time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	if cards, _ := b.List("", ""); len(cards) != 2 {
		t.Fatalf("%d cards, want 2", len(cards))
	}
}

// A deleted card is kept, comes back as it was with its own id, and only once.
func TestDeletedCardComesBack(t *testing.T) {
	b, dir := open(t)
	add(t, b, Card{Title: "first"}, t0)
	c := add(t, b, Card{Title: "keep", Notes: "all of it", Column: Doing, On: "1B1", By: From{Tab: "t", Key: "1B1"}}, t0)
	add(t, b, Card{Title: "last"}, t0.Add(time.Hour))
	if got, err := b.Delete(c.ID, nil, t0.Add(2*time.Hour)); err != nil || got != c {
		t.Fatalf("deleted %+v, %v", got, err)
	}
	if cards, _ := b.List("", ""); len(cards) != 2 {
		t.Fatalf("still there: %+v", cards)
	}
	b, _ = Open(dir)
	gone, err := b.Deleted(t0.Add(3 * time.Hour))
	if err != nil || len(gone) != 1 || gone[0].Card != c || gone[0].Deleted != t0.Add(2*time.Hour).Unix() {
		t.Fatalf("kept %+v, %v", gone, err)
	}
	if _, err := b.Update(c.ID, Change{Mover: "x"}, t0); !errors.Is(err, ErrNoCard) {
		t.Errorf("a deleted card was changed: %v", err)
	}
	if got, err := b.Restore(c.ID, nil, t0.Add(3*time.Hour)); err != nil || got != c {
		t.Fatalf("back as %+v, %v", got, err)
	}
	if cards, _ := b.List("", Doing); len(cards) != 1 || cards[0] != c {
		t.Errorf("on the board %+v", cards)
	}
	if gone, _ := b.Deleted(t0.Add(3 * time.Hour)); len(gone) != 0 {
		t.Errorf("still kept %+v", gone)
	}
	for _, id := range []string{c.ID, "b1", "b99"} {
		if _, err := b.Restore(id, nil, t0); !errors.Is(err, ErrNotDeleted) {
			t.Errorf("restoring %s: %v", id, err)
		}
	}
	if next := add(t, b, Card{Title: "new"}, t0); next.ID != "b4" {
		t.Errorf("the next id is %s", next.ID)
	}
}

// The newest keptMax are kept, for keptFor.
func TestDeletedCardsAreKeptAWhile(t *testing.T) {
	b, _ := open(t)
	for range keptMax + 2 {
		c := add(t, b, Card{Title: "x"}, t0)
		if _, err := b.Delete(c.ID, nil, t0); err != nil {
			t.Fatal(err)
		}
	}
	gone, _ := b.Deleted(t0)
	if len(gone) != keptMax || gone[0].ID != "b102" || gone[keptMax-1].ID != "b3" {
		t.Fatalf("%d kept", len(gone))
	}
	late := t0.Add(keptFor + time.Second)
	if gone, _ := b.Deleted(late); len(gone) != 0 {
		t.Errorf("%d are still given", len(gone))
	}
	if _, err := b.Restore("b102", nil, late); !errors.Is(err, ErrNotDeleted) {
		t.Errorf("restored too late: %v", err)
	}
	c := add(t, b, Card{Title: "y"}, late)
	if _, err := b.Delete(c.ID, nil, late); err != nil {
		t.Fatal(err)
	}
	if f, _ := b.read(); len(f.Deleted) != 1 {
		t.Errorf("%d are still in the file", len(f.Deleted))
	}
}

// Someone comes off a card only when it's them on it.
func TestOnlyWhoIsOnItLeaves(t *testing.T) {
	b, _ := open(t)
	c := add(t, b, Card{Title: "x", Column: Doing, On: "1B1"}, t0)
	none := ""
	if _, err := b.Update(c.ID, Change{On: &none, Leaver: "1B2"}, t0); err == nil || err.Error() != "1B1 is on that card, and you're not" {
		t.Errorf("another left it: %v", err)
	}
	if got, err := b.Update(c.ID, Change{On: &none, Leaver: "1B1"}, t0); err != nil || got.On != "" || got.Column != Doing {
		t.Errorf("left: %+v, %v", got, err)
	}
	if _, err := b.Update(c.ID, Change{On: &none, Leaver: "1B1"}, t0); err != nil {
		t.Errorf("nobody was on it: %v", err)
	}
}

// The counter in the file can be behind, when something else wrote it. An id a
// deleted card has isn't given out, and one that's taken isn't restored over.
func TestADeletedCardsIDIsNeverReused(t *testing.T) {
	gone := `"deleted":[{"id":"b2","title":"old","column":"todo","deleted":1700000000}]`
	b, dir := open(t)
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "board.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"cards":[{"id":"b1","title":"one","column":"todo"}],` + gone + `}`)
	if c := add(t, b, Card{Title: "new"}, t0); c.ID != "b3" {
		t.Fatalf("id = %s, want b3", c.ID)
	}
	write(`{"cards":[{"id":"b2","title":"newer, and longer","column":"todo"}],` + gone + `}`)
	if _, err := b.Restore("b2", nil, t0); err == nil {
		t.Error("two cards have one id")
	}
	if cards, _ := b.List("", ""); len(cards) != 1 {
		t.Errorf("%+v", cards)
	}
}

// Whoever may not do it is refused with the card where it was.
func TestRefusedByWhoAsks(t *testing.T) {
	b, _ := open(t)
	to, _ := open(t)
	no := errors.New("no")
	refuse := func(c Card) error {
		if c.By.Key != "A" {
			t.Errorf("asked about %+v", c)
		}
		return no
	}
	c := add(t, b, Card{Title: "x", By: From{Key: "A"}}, t0)
	if _, err := b.Delete(c.ID, refuse, t0); err != no {
		t.Errorf("delete: %v", err)
	}
	if _, err := b.MoveTo(to, c.ID, "one", "", "", refuse, t0); err != no {
		t.Errorf("move: %v", err)
	}
	if cards, _ := b.List("", ""); len(cards) != 1 {
		t.Fatalf("%+v", cards)
	}
	if _, err := b.Delete(c.ID, nil, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Restore(c.ID, refuse, t0); err != no {
		t.Errorf("restore: %v", err)
	}
}

// A file with two deleted cards of one id gives back the last deleted.
func TestRestoreTakesTheLastDeleted(t *testing.T) {
	b, dir := open(t)
	raw := `{"cards":[],"next":3,"deleted":[{"id":"b2","title":"old","column":"todo","deleted":1700000000},{"id":"b2","title":"new","column":"todo","deleted":1700000000}]}`
	if err := os.WriteFile(filepath.Join(dir, "board.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := b.Restore("b2", nil, time.Unix(1700000000, 0)); err != nil || c.Title != "new" {
		t.Errorf("%+v %v", c, err)
	}
}

func TestTitleIsKeptAsTyped(t *testing.T) {
	b, _ := open(t)
	const typed = "\u8cb7\u3044\u7269\u3000\u30ea\u30b9\u30c8 a  b \u05d0\u200f(1)"
	c := add(t, b, Card{Title: " " + typed + " "}, t0)
	if c.Title != typed {
		t.Errorf("added as %+q", c.Title)
	}
	again := typed + "\u00a0km"
	if u, err := b.Update(c.ID, Change{Title: &again}, t0); err != nil || u.Title != again {
		t.Errorf("changed to %+q, %v", u.Title, err)
	}
}
