package pane

import (
	"testing"
	"time"
)

// The undo window is a bar that runs down, not a number of seconds.
func TestUndoBarRunsDown(t *testing.T) {
	for left, want := range map[time.Duration]string{
		6 * time.Second:         "▰▰▰▰▰▰▰▰▰▰",
		5 * time.Second:         "▰▰▰▰▰▰▰▰▰▰",
		2600 * time.Millisecond: "▰▰▰▰▰▰▱▱▱▱",
		100 * time.Millisecond:  "▰▱▱▱▱▱▱▱▱▱",
		0:                       "▱▱▱▱▱▱▱▱▱▱",
		-time.Second:            "▱▱▱▱▱▱▱▱▱▱",
	} {
		if got := UndoBar(left); got != want {
			t.Errorf("UndoBar(%s) = %s, want %s", left, got, want)
		}
	}
}
