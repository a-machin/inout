package server

import (
	"os"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
)

// What a session says as it stops is kept for a new agent, once: what it's
// given to do later doesn't replace it. One never asked leaves nothing.
func TestFinishUpKeepsWhereEachGotTo(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	other, _ := sessionTab(t, ts, dir, "1C1", claude.Done)
	srv.finishUp()
	repo := t.TempDir()
	stop := claude.Event{Name: "Stop", Cwd: repo, Reply: "Too soon"}
	if got := finishHook(t, srv, ts, one, "1B1", stop); got.Block == "" {
		t.Fatal("its first stop wasn't answered")
	}
	stop.Reply = "The import works. Next: the photos. password=hunter2hunter2"
	finishHook(t, srv, ts, one, "1B1", stop)
	r, _ := ts.listedRecord(one)
	var got string
	eventually(t, busy, "the file", func() bool {
		b, _ := os.ReadFile(leftFile(r))
		got = string(b)
		return got != ""
	})
	for _, want := range []string{"1B1", "The import works. Next: the photos.", repo, "s-1B1"} {
		if !strings.Contains(got, want) {
			t.Errorf("it has no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "hunter2") || strings.Contains(got, "Too soon") {
		t.Errorf("it has what it shouldn't:\n%s", got)
	}
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "what's the time?"})
	stop.Reply = "Ten past four."
	finishHook(t, srv, ts, one, "1B1", stop)
	srv.finishLeft.Wait()
	if b, _ := os.ReadFile(leftFile(r)); string(b) != got {
		t.Errorf("a later reply replaced it:\n%s", b)
	}
	finishHook(t, srv, ts, other, "1C1", claude.Event{Name: "Stop", Reply: "Done."})
	srv.finishLeft.Wait()
	o, _ := ts.listedRecord(other)
	if _, err := os.Stat(leftFile(o)); !os.IsNotExist(err) {
		t.Errorf("one that wasn't asked left a file: %v", err)
	}
}
