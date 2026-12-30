package boardview

import (
	"errors"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/board"
)

// What's typed for a new card before the board has been read is in its box
// once it has, also when the first read failed: a board that has just been
// opened can ask before the server lists its tab.
func TestKeysBeforeTheFirstRead(t *testing.T) {
	for name, fails := range map[string]bool{"a slow read": false, "a failed read": true} {
		t.Run(name, func(t *testing.T) {
			m := New(&fakeServer{}, nil, func() time.Time { return clock })
			if fails {
				m.Update(readMsg{n: 1, err: errors.New("no tab has the id t1")})
			}
			press(m, "a", "h", "a", "l", "f")
			m.Update(readMsg{n: 2, board: board.Lanes{From: "one", Lanes: []board.Lane{{Project: "one"}}}})
			if m.edit == nil || m.edit.title.Value() != "half" {
				t.Fatalf("what was typed is lost: status %q", bottomLine(m))
			}
		})
	}
}
