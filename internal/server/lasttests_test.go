package server

import (
	"encoding/json"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// What scripts/test says of a tab's failures is on the tab and saved with it,
// until a run there with none.
func TestATabHasWhatItsTestsSaid(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "")
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	send := func(caller, text string) error {
		b, _ := json.Marshal(testsArgs{Text: text})
		_, err := srv.calls["tests"](caller, b)
		return err
	}
	shown := func() protocol.TabInfo { return srv.tabsMessage(ts.forWindows()).Tabs[0] }

	if err := send(id, "TestSave failed,\x1b[31m\nand passes without its change"); err != nil {
		t.Fatal(err)
	}
	if got := shown(); got.Tests != "TestSave failed, and passes without its change" || got.TestsAt == 0 {
		t.Errorf("windows are told %q at %d", got.Tests, got.TestsAt)
	}
	savedSoon(t, "the line", func(r []store.TabRecord) bool { return len(r) == 1 && r[0].Tests != "" })
	if err := send(id, ""); err != nil {
		t.Fatal(err)
	}
	if got := shown(); got.Tests != "" || got.TestsAt != 0 {
		t.Errorf("after a run with none: %q at %d", got.Tests, got.TestsAt)
	}
	if send("", "x") == nil || send("gone", "x") == nil {
		t.Error("one from no tab was taken")
	}
}
