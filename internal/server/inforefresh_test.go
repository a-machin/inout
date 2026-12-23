package server

import (
	"testing"
	"time"
)

// A tab with nothing happening in it is looked at a fifth as often, and one
// whose screen has just changed as often as ever: a program started without a
// word is named within a tick.
func TestQuietTabsAreLookedAtLessOften(t *testing.T) {
	looks := func(quiet time.Duration) (n int) {
		for tick := 1; tick <= 300; tick++ {
			if infoDue(tick, quiet) {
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
