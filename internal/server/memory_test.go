package server

import (
	"runtime/debug"
	"testing"
)

func TestServerCollectsSooner(t *testing.T) {
	was := debug.SetGCPercent(100)
	t.Cleanup(func() { debug.SetGCPercent(was) })
	dir := setup(t)
	runServer(t, dir)
	dial(t).hello()
	if got := debug.SetGCPercent(100); got != serverGCPercent {
		t.Errorf("the server collects at %d%%, want %d%%", got, serverGCPercent)
	}
}
