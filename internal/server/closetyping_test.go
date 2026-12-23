package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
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
	eventually(t, busy, "the text it left to be marked as unsent", func() bool { return ts.Get(id).Record.Draft })
	ts.setDraft(id, true)
	_, fail = closeTab(main, id, "")
	wantFail(t, "A typed after its text", fail, "something typed and not sent")

	id = opened("3A5", main)
	_, fail = opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": "make tea"})
	wantFail(t, "leaving text there", fail, "")
	drained(t, srv, id)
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

	openedBox := func(key, screen string) string {
		id, _ := boxedTab(t, ts, dir, key, screen)
		ts.update(id, func(r *store.TabRecord) bool {
			r.OpenedBy = &store.Opener{Tab: main, Session: ts.tabs[main].tab.Record.Claude.ID}
			return true
		})
		return id
	}
	// A key A typed at the question says it was answered while it is still up.
	id = openedBox("3A8", permAsk)
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
	ts.Answered(id)
	_, fail = closeTab(main, id, "")
	wantFail(t, "part way through an answer", fail, "waiting on an answer")

	// What A typed as an earlier prompt was taken up has lost its mark, and is
	// still A's when the session adds to it.
	id = openedBox("3A9", typedBox)
	_, fail = opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": "make tea"})
	wantFail(t, "adding to what is in the box", fail, "")
	drained(t, srv, id)
	_, fail = closeTab(main, id, "")
	wantFail(t, "its text after A's, unmarked", fail, "something typed and not sent")

	// A bringing an earlier prompt back over the session's text makes it A's.
	id = openedBox("3A10", typedBox)
	ts.leaveDraft(id)
	srv.keyTyped(id, uv.Key{Code: uv.KeyUp})
	_, fail = closeTab(main, id, "")
	wantFail(t, "an earlier prompt brought back", fail, "something typed and not sent")
}
