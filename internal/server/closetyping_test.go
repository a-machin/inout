package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
)

// A session closes a tab it opened without asking, but not over something A
// has half typed there, or in a float over it.
func TestATabItOpenedIsNotClosedOverATyping(t *testing.T) {
	srv, ts, dir, main, other := reachServer(t)
	closeTab := func(caller, id, confirmed string) (string, string) {
		return opCall(t, srv, "close-tab", caller, map[string]any{"id": id, "confirmed": confirmed})
	}
	opened := func(key, by string) string {
		id, _ := sessionTab(t, ts, dir, key, claude.Done)
		session := ts.Get(by).Record.Claude.ID
		ts.update(id, func(r *store.TabRecord) bool {
			r.OpenedBy = &store.Opener{Tab: by, Session: session}
			return true
		})
		return id
	}
	gone := func(id string) {
		t.Helper()
		eventually(t, busy, "the tab to close", func() bool { return ts.Get(id) == nil })
	}
	for key, by := range map[string]string{"3A1": main, "3A2": other} {
		id := opened(key, by)
		ts.setDraft(id, true)
		_, fail := closeTab(by, id, "")
		wantFail(t, key, fail, "something typed and not sent")
		wantFail(t, key, fail, "confirmed")
		_, fail = closeTab(by, id, "yes, close it")
		wantFail(t, key+", confirmed", fail, "")
		gone(id)
	}

	id := opened("3A3", main)
	f, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	ts.setDraft(f.Record.ID, true)
	_, fail := closeTab(main, id, "")
	wantFail(t, "half typed in its float", fail, "something typed and not sent")

	// What a session left there itself is no reason, until A types after it.
	id = opened("3A4", main)
	_, fail = opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": "make tea"})
	wantFail(t, "leaving text there", fail, "")
	if !ts.Get(id).Record.Draft {
		t.Fatal("the text it left isn't marked as unsent")
	}
	ts.setDraft(id, true)
	_, fail = closeTab(main, id, "")
	wantFail(t, "A typed after its text", fail, "something typed and not sent")

	id = opened("3A5", main)
	_, fail = opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": "make tea"})
	wantFail(t, "leaving text there", fail, "")
	_, fail = closeTab(main, id, "")
	wantFail(t, "only its own text", fail, "")
	gone(id)

	// Text it adds to what A typed doesn't make that its own.
	id = opened("3A6", main)
	ts.setDraft(id, true)
	_, fail = opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": "make tea"})
	wantFail(t, "adding to it", fail, "")
	_, fail = closeTab(main, id, "")
	wantFail(t, "its text after A's", fail, "something typed and not sent")

	// A question up in a tab it opened doesn't stop it, as before.
	id = opened("3A7", main)
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
	_, fail = closeTab(main, id, "")
	wantFail(t, "asking", fail, "")
	gone(id)
}
