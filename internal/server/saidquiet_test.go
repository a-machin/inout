package server

import (
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
)

// Every print in every tab looks for a signal, so with none new that has to
// cost nothing: no copy of the tab's record, whatever is in it.
func TestOutputWithNoNewSignalCopiesNothing(t *testing.T) {
	_, ts, ids, dir, codex := talking(t, true, "claude")
	withSession(ts, ids["claude"], "sess-2")
	ts.update(ids["claude"], func(r *store.TabRecord) bool {
		c := *r.Claude
		c.Prompts = make([]int, 200)
		r.Claude = &c
		return true
	})
	signals(t, dir, codex, "state=working:app=Codex")
	saidIs(t, ts, codex, true, claude.Working)
	for what, id := range map[string]string{"a shell": ids["caller"], "a Claude": ids["claude"], "an agent that is working": codex} {
		ts.readSignal(id)
		if n := testing.AllocsPerRun(100, func() { ts.readSignal(id) }); n != 0 {
			t.Errorf("%s: %v allocations for output that says nothing new", what, n)
		}
	}
}

// A turn that ends as the next one starts, all in one write, is told once
// however much is printed after it.
func TestATurnThatEndsAndStartsInOneWriteIsToldOnce(t *testing.T) {
	_, ts, _, dir, id := talking(t, true)
	news := newsOf(ts)
	signals(t, dir, id, "state=working", "state=done", "state=working")
	eventually(t, 5*time.Second, "the news", func() bool { return len(news.got()) > 0 })
	saidIs(t, ts, id, true, claude.Working)
	sayTo(t, dir, id, "echo MORE; echo AND MORE")
	time.Sleep(200 * time.Millisecond)
	for range 5 {
		ts.readSignal(id)
	}
	ts.mu.Lock()
	ts.tabs[id].saidNews = nil // so it isn't the 5 seconds that hides a second one
	ts.mu.Unlock()
	ts.readSignal(id)
	if got := news.got(); !slices.Equal(got, []claudeNews{newsDone}) {
		t.Errorf("told of %v, want it finishing once", got)
	}
}
