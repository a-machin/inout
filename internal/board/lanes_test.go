package board

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func cardsOf(t *testing.T, b *Board) []Card {
	t.Helper()
	cards, err := b.List("", "")
	if err != nil {
		t.Fatal(err)
	}
	return cards
}

// A card moved to another board gets that board's next id, says where it was
// and keeps the rest, but for who was on it: a key means someone else there.
func TestMoveToAnotherBoard(t *testing.T) {
	from, _ := open(t)
	to, _ := open(t)
	add(t, to, Card{Title: "there already"}, t0)
	add(t, from, Card{Title: "stays"}, t0)
	c := add(t, from, Card{Title: "goes", Notes: "why", Column: Doing, On: "1B1", By: From{Tab: "x", Key: "1B1", Title: "wire"}}, t0)
	t1 := t0.Add(time.Hour)
	got, err := from.MoveTo(to, c.ID, "one", "", "", nil, t1)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "b2" || got.Was != "one/b2" || got.Title != "goes" || got.Notes != "why" || got.Column != Doing || got.On != "" ||
		got.By != (From{Tab: "x", Key: "one/1B1", Title: "wire"}) || got.Added != t0.Unix() || got.Moved != t1.Unix() {
		t.Fatalf("moved: %+v", got)
	}
	if left := cardsOf(t, from); len(left) != 1 || left[0].Title != "stays" {
		t.Fatalf("left behind: %+v", left)
	}
	if there := cardsOf(t, to); len(there) != 2 || there[1] != got {
		t.Fatalf("on the other board: %+v", there)
	}
	if !Matches(got, "one/b2") {
		t.Fatal("not found by the id it had")
	}
	// Its old id isn't given out again.
	if n := add(t, from, Card{Title: "new"}, t0); n.ID != "b3" {
		t.Fatalf("next id %s", n.ID)
	}
}

func TestMoveToKeepsTheUserOnIt(t *testing.T) {
	from, _ := open(t)
	to, _ := open(t)
	c := add(t, from, Card{Title: "mine", On: "A", By: From{Key: "A"}}, t0)
	got, err := from.MoveTo(to, c.ID, "one", Done, "", nil, t0)
	if err != nil || got.On != "A" || got.By.Key != "A" || got.Column != Done {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestMoveToTodoTakesTheUserOff(t *testing.T) {
	from, _ := open(t)
	to, _ := open(t)
	c := add(t, from, Card{Title: "mine", Column: Doing, On: "A"}, t0)
	if got, err := from.MoveTo(to, c.ID, "one", Todo, "", nil, t0); err != nil || got.On != "" {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestMoveToRefused(t *testing.T) {
	from, fromDir := open(t)
	to, toDir := open(t)
	c := add(t, from, Card{Title: "stays"}, t0)
	if _, err := from.MoveTo(to, "b9", "one", "", "", nil, t0); !errors.Is(err, ErrNoCard) {
		t.Fatalf("no such card: %v", err)
	}
	if _, err := from.MoveTo(to, c.ID, "one", "later", "", nil, t0); err == nil {
		t.Fatal("an unknown column accepted")
	}
	if _, err := from.MoveTo(from, c.ID, "one", "", "", nil, t0); err == nil {
		t.Fatal("a move to its own board accepted")
	}
	if err := os.WriteFile(filepath.Join(toDir, "board.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := from.MoveTo(to, c.ID, "one", "", "", nil, t0); err == nil || !strings.HasPrefix(err.Error(), Unreadable) {
		t.Fatalf("to a board that can't be read: %v", err)
	}
	if left := cardsOf(t, from); len(left) != 1 || left[0] != c {
		t.Fatalf("the card is now %+v", left)
	}
	// With the old board not taking the change, the card stays only there.
	if err := os.Remove(filepath.Join(toDir, "board.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fromDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(fromDir, 0o700) })
	if _, err := from.MoveTo(to, c.ID, "one", "", "", nil, t0); err == nil {
		t.Fatal("a move that couldn't be written gave no error")
	}
	if there := cardsOf(t, to); len(there) != 0 {
		t.Fatalf("a second copy: %+v", there)
	}
	if left := cardsOf(t, from); len(left) != 1 {
		t.Fatalf("lost: %+v", left)
	}
}

// Moves both ways at once neither lock up nor lose a card.
func TestMoveToBothWaysAtOnce(t *testing.T) {
	a, _ := open(t)
	b, _ := open(t)
	const n = 20
	for range n {
		add(t, a, Card{Title: "from a"}, t0)
		add(t, b, Card{Title: "from b"}, t0)
	}
	var wg sync.WaitGroup
	for _, x := range [][2]*Board{{a, b}, {b, a}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range n {
				if _, err := x[0].MoveTo(x[1], "b"+string(rune('1'+i%9)), "p", "", "", nil, t0); err != nil && !errors.Is(err, ErrNoCard) {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if got := len(cardsOf(t, a)) + len(cardsOf(t, b)); got != 2*n {
		t.Fatalf("%d cards, want %d", got, 2*n)
	}
}

func TestLastChange(t *testing.T) {
	cards := []Card{{Added: 3, Moved: 5}, {Added: 1, Moved: 1, Edited: 9}, {Added: 4, Moved: 4}}
	if got := LastChange(cards); got != 9 {
		t.Fatalf("LastChange = %d, want 9", got)
	}
	if got := LastChange(nil); got != 0 {
		t.Fatalf("LastChange of none = %d", got)
	}
}

func TestSplitRef(t *testing.T) {
	for ref, want := range map[string][2]string{"b1": {"", "b1"}, "one/b2": {"one", "b2"}, " one/b2 ": {"one", "b2"}} {
		if p, id := SplitRef(ref); p != want[0] || id != want[1] {
			t.Errorf("SplitRef(%q) = %q, %q", ref, p, id)
		}
	}
}
