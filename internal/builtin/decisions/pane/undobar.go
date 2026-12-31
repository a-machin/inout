package pane

import (
	"math"
	"strings"
	"time"
)

// undoCells is how wide the undo bar is, and undoStep how often it is drawn
// again while a send waits, so that it runs down smoothly.
// UndoWindow is deliver.HoldFor, which the pane may not import; a test in
// the main package keeps the two the same.
const (
	UndoWindow = 5 * time.Second
	undoCells  = 10
	undoStep   = 200 * time.Millisecond
)

// UndoBar is how much of the undo window is left.
func UndoBar(left time.Duration) string {
	full := int(math.Ceil(float64(left) / float64(UndoWindow) * undoCells))
	full = min(max(full, 0), undoCells)
	return strings.Repeat("▰", full) + strings.Repeat("▱", undoCells-full)
}
