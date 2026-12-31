package server

import (
	"sync/atomic"
	"testing"
	"time"
)

// A tab with nothing happening in it is looked at a fifth as often, and one
// whose screen has just changed as often as ever: a program started without a
// word is named within a tick.
func TestQuietTabsAreLookedAtLessOften(t *testing.T) {
	looks := func(quiet time.Duration) (n int) {
		for tick := 1; tick <= 300; tick++ {
			if infoDue(tick, quiet >= quietAfter) {
				n++
			}
		}
		return n
	}
	if n := looks(quietAfter - time.Second); n != 300 {
		t.Errorf("looked %d times in 300 ticks at a tab in use, want every one", n)
	}
	if n := looks(quietAfter); n != 60 {
		t.Errorf("looked %d times in 300 ticks at a quiet tab, want 60", n)
	}
}

// A quiet tab's holder is left alone between its looks, its record and branch
// are still read at every tick, and output brings the looks back.
func TestAQuietTabIsOnlyReadFromFiles(t *testing.T) {
	setup(t)
	var facts atomic.Int64
	was := factsPlace
	factsPlace = func(string) gitPlace { facts.Add(1); return gitPlace{} }
	t.Cleanup(func() { factsPlace = was })
	ts := newTabs(t)
	ts.quietAfter = time.Nanosecond
	tab, err := ts.New("command", resolved(t), "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3*infoEvery + infoEvery/2)
	if n := ts.looks.Load(); n != 0 {
		t.Errorf("its holder was asked %d times in three quiet ticks", n)
	}
	if n := facts.Load(); n < 2 {
		t.Errorf("its files were read %d times in three ticks, want 2 or more", n)
	}

	busy := newTabs(t)
	busy.quietAfter = 2 * infoEvery
	tab, err = busy.New("command", resolved(t), "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * infoEvery) // it goes quiet
	before := busy.looks.Load()
	tab.Term.Paste("hello\n")
	time.Sleep(infoEvery + infoEvery/2)
	if n := busy.looks.Load(); n <= before {
		t.Error("output didn't bring the looks back")
	}
}
