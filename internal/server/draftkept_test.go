package server

import (
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
)

// What A has half typed is still known after a server swap, so a card or a
// forum wake can't paste after it and press Enter.
func TestDraftIsKeptOverAServerSwap(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	srv.keyTyped(id, uv.Key{Code: 'a', Text: "a"})
	sent, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	srv.keyTyped(sent, uv.Key{Code: 'a', Text: "a"})
	srv.keyTyped(sent, uv.Key{Code: uv.KeyEnter})
	ts.DetachAll()

	next, tabs := startAgain(t)
	eventually(t, 10*time.Second, "1B1 to be back", func() bool { return tabs.Get(id) != nil })
	if !next.wakeFactsOf(id).Draft {
		t.Error("the new server doesn't know of the draft")
	}
	if next.wakeFactsOf(sent).Draft {
		t.Error("a line that was sent came back as a draft")
	}
}

// A program started again has nothing typed into it, so a draft left with
// the old one doesn't hold wakes and cards back for good.
func TestARestartedProgramHasNoDraft(t *testing.T) {
	setup(t)
	oldHolderBin(t)
	ts := newTabs(t)
	tab, err := ts.New("shell", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.setDraft(id, true)
	if got, err := ts.Reload(id); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v", got, err)
	}
	if ts.Get(id).Record.Draft {
		t.Error("the new program still holds the old one's draft")
	}
}
