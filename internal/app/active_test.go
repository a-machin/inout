package app

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// activeFake is a server whose welcome said it takes active messages.
type activeFake struct{ *fakeServer }

func (activeFake) TakesActive() bool { return true }

func countType(sent []protocol.Message, typ string) int {
	n := 0
	for _, m := range sent {
		if m.Type == typ {
			n++
		}
	}
	return n
}

// Scrolling back with the wheel, which the window does itself, tells the
// server A is active, at most every activeEvery.
func TestScrollingTellsTheServerAIsActive(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.m.srv = activeFake{h.srv}
	now := time.Unix(1_000_000_000, 0)
	h.m.now = func() time.Time { return now }
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.srv.take()

	h.update(wheel(true, 40, 3))
	h.pump()
	h.update(wheel(true, 40, 3))
	h.press("q")
	if n := countType(h.srv.take(), protocol.TypeActive); n != 1 {
		t.Fatalf("%d active messages for a burst, want 1", n)
	}

	now = now.Add(activeEvery - time.Second)
	h.update(wheel(true, 40, 3))
	if n := countType(h.srv.take(), protocol.TypeActive); n != 0 {
		t.Fatalf("%d active messages within %v", n, activeEvery)
	}
	now = now.Add(time.Second)
	h.update(wheel(true, 40, 3))
	if n := countType(h.srv.take(), protocol.TypeActive); n != 1 {
		t.Fatalf("%d active messages after %v, want 1", n, activeEvery)
	}
}

// A server that didn't say it takes active messages (an older build) is
// never sent one: it would answer with an error the window shows.
func TestOlderServerIsNotSentActive(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.update(wheel(true, 40, 3))
	h.press("x")
	if n := countType(h.srv.take(), protocol.TypeActive); n != 0 {
		t.Fatalf("%d active messages sent to an older server", n)
	}
}
