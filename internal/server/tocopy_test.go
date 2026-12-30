package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// The copy menu gets the last answer whole, whatever ran after it, and the last
// web link, not a file named after it.
func TestTheCopyMenuIsToldWhatItCantSee(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", "echo see https://example.com/old then https://example.com/loaf in src/oven.go:3; exec sleep 60"})
	must(t, err)
	id := tab.Record.ID
	file := filepath.Join(dir, "s1.jsonl")
	must(t, os.WriteFile(file, []byte(
		`{"type":"user","uuid":"1","sessionId":"s1","message":{"role":"user","content":"Is it hot?"}}`+"\n"+
			`{"type":"assistant","uuid":"2","parentUuid":"1","sessionId":"s1","message":{"role":"assistant","content":[{"type":"text","text":"Yes.\n\nPut the loaf in."}]}}`+"\n"), 0o600))
	mustTake(t, ts, id, pidOf(ts, id), claude.Event{Name: "SessionStart", SessionID: "s1", TranscriptPath: file})
	eventually(t, 10*time.Second, "the links", func() bool { return lastLink(ts.Get(id).Term) == "https://example.com/loaf" })

	c := pipeClient(t, srv)
	c.hello()
	isIt := func(m protocol.Message) bool { return m.Type == protocol.TypeToCopy }
	c.send(protocol.Message{Type: protocol.TypeToCopy, ID: "c1", Tab: id})
	if got := c.next("an answer", isIt); got.ID != "c1" || got.Tab != id || got.Text != "Yes.\n\nPut the loaf in." || got.Link != "https://example.com/loaf" {
		t.Errorf("%+v", got)
	}
	c.send(protocol.Message{Type: protocol.TypeToCopy, ID: "c2", Tab: "nope"})
	if got := c.next("an answer", isIt); got.ID != "c2" || got.Text != "" || got.Link != "" {
		t.Errorf("a tab that isn't there: %+v", got)
	}
}
