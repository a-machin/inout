package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

// Finish up and stop holds the end of a wait, and letting them carry on gives
// it, once.
func TestAWaitIsHeldByFinishUp(t *testing.T) {
	srv, ts, dir := forumServer(t)
	login, out := sessionTab(t, ts, dir, "1A1", claude.Done)
	recipes, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	mustWait(t, srv, login, waitArgs{Do: "session", What: recipes, For: 3600})
	srv.finishUp()
	finishHook(t, srv, ts, recipes, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	setState(ts, recipes, claude.Done)
	eventually(t, 20*time.Second, "the wait to end, and be held", func() bool {
		srv.lookAtWaits(time.Now())
		w := srv.waitsShown(login)
		return len(w) == 1 && w[0].Ended && w[0].Held
	})
	if ans := srv.handOver(login, claude.Event{Name: "Stop"}); strings.Contains(ans.Block, "has finished") {
		t.Fatalf("a hook gave it: %q", ans.Block)
	}
	if strings.Contains(typed(out), "has finished") {
		t.Fatalf("woken while stopped: %q", typed(out))
	}
	srv.finishUndo()
	isTold(t, srv, login, out, "1B1 has finished.")
	if ts.isHis(login, typed(out)) {
		t.Error("what InOut typed is taken for a message of the user's")
	}
}
