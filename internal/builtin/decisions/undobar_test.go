package decisions

import (
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
)

func TestUndoBarCoversTheHold(t *testing.T) {
	if pane.UndoWindow != deliver.HoldFor {
		t.Fatalf("the bar runs over %s, answers are held for %s", pane.UndoWindow, deliver.HoldFor)
	}
}
