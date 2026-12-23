// Package wheelstep is how many lines one step of the mouse's wheel scrolls, as
// the wheelLines setting says, for the window and the programs InOut runs in
// tabs of its own.
package wheelstep

import "sync/atomic"

// Usual is how many until the settings say otherwise.
const Usual = 3

var from atomic.Pointer[func() int]

// Use makes f how many lines this program's wheel scrolls. It's asked at
// each step of the wheel. Under 1 is Usual.
func Use(f func() int) { from.Store(&f) }

// Lines is how many lines one step scrolls.
func Lines() int {
	if f := from.Load(); f != nil && *f != nil {
		if n := (*f)(); n > 0 {
			return n
		}
	}
	return Usual
}
