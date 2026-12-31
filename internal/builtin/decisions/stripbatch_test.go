package decisions

import (
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func TestStripHoldIsOnlyThisBatch(t *testing.T) {
	root := t.TempDir()
	st := store.Open(filepath.Join(root, repo))
	for _, title := range []string{"First", "Second", "Older answer"} {
		d := choice(title, "s1", readyWith(1))
		if err := st.Add(&d); err != nil {
			t.Fatal(err)
		}
	}
	clock := &holdClock{}
	snd := &sentSender{}
	holds := deliver.NewHolds(clock, deliver.HoldFor, nil)
	h := &panes{deps: paneDeps{root: root, sender: snd, holds: holds, tabs: func() map[string]tabRecord { return twoTabWorld.tabs }}, sending: map[string]bool{}, windows: map[string]string{"w": "t1"}, notices: map[string]notice{}}
	send := pane.Action{Do: "strip-send", Tab: "t1", Session: "s1", Decisions: []pane.Ref{{Folder: st.Dir(), ID: "d1"}, {Folder: st.Dir(), ID: "d2"}}}
	h.apply("w", send)
	batch, ok := holds.Newest()
	if !ok || len(batch.IDs) != 2 || len(snd.sent()) != 0 {
		t.Fatalf("missing held batch %+v", batch)
	}
	other := holds.Hold("t2", "t2", "s2", nil, nil, func(deliver.Hold) {})
	h.apply("w", pane.Action{Do: "strip-undo", ID: batch.ID, Session: "s1"})
	clock.fire(0)
	if running := holds.Running(); len(running) != 1 || running[0].ID != other.ID || len(snd.sent()) != 0 {
		t.Fatal("undo touched the wrong send")
	}
	// Taken back, they wait for the user and go once they're answered again.
	h.apply("w", send)
	if len(holds.Running()) != 1 {
		t.Fatal("an answer taken back was sent")
	}
	for _, id := range []string{"d1", "d2"} {
		h.apply("w", pane.Action{Do: "choose", Folder: st.Dir(), ID: id, Option: 2})
	}
	h.apply("w", send)
	clock.fire(2)
	eq(t, "only the matching answers", snd.sent(), []sentCall{{"t1", "s1", []string{"d1", "d2"}}})
}
