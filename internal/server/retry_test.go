package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// flakyClaude puts a claude on PATH whose resumes exit straight away, until
// the returned func mends it, and counts them in <dir>/resumes.
func flakyClaude(t *testing.T, dir string) (mend func()) {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_TEST_DIR", dir)
	script := "#!/bin/sh\necho x >> \"$INOUT_TEST_DIR/resumes\"\n[ -e \"$INOUT_TEST_DIR/mended\" ] || { sleep 0.3; exit 1; }\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return func() {
		if err := os.WriteFile(filepath.Join(dir, "mended"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func timesResumed(t *testing.T, dir string) int {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "resumes"))
	return strings.Count(string(b), "x")
}

// failedOnce is the state folder after a start whose one Claude's resume
// exited straight away, with the server gone again, and what it said.
func failedOnce(t *testing.T, dir string) (said []string) {
	t.Helper()
	ts := newTabs(t)
	transcripts(t, ts, "sess-1")
	var mu sync.Mutex
	var news []string
	ts.onRestoreNews(func(text string) {
		mu.Lock()
		defer mu.Unlock()
		news = append(news, text)
	})
	Start(ts, []store.TabRecord{{ID: "c1", Name: "Plan review", Renamed: true, Kind: "claude", ClaudeSession: "sess-1", Cwd: dir,
		Argv: []string{"claude", "--session-id", "sess-1"}}})
	eventually(t, 5*time.Second, "the resume to exit", func() bool { return ts.Get("c1") == nil && len(ts.ClosedTabs()) == 1 })
	if c := ts.ClosedTabs()[0]; !c.Retry || c.Record.ID != "c1" {
		t.Fatalf("kept as %+v", c)
	}
	eventually(t, 5*time.Second, "the news that it failed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		said = slices.Clone(news)
		return strings.Contains(strings.Join(said, "|"), "tries it once more")
	})
	ts.CloseAll()
	return said
}

func TestAFailedResumeIsTriedAgainAtTheNextStart(t *testing.T) {
	dir := setup(t)
	mend := flakyClaude(t, dir)
	said := failedOnce(t, dir)
	if got := strings.Join(said, "|"); !strings.Contains(got, "Plan review") || !strings.Contains(got, "tries it once more") {
		t.Errorf("said %q", got)
	}
	mend()
	ts := newTabs(t)
	transcripts(t, ts, "sess-1")
	Start(ts, nil)
	list := ts.List()
	if len(list) != 1 || list[0].Record.ClaudeSession != "sess-1" || list[0].Record.Name != "Plan review" {
		t.Fatalf("open: %+v", list)
	}
	if ids := closedIDs(ts); len(ids) != 0 {
		t.Errorf("still in the tab history: %v", ids)
	}
	eventually(t, 5*time.Second, "the second resume", func() bool { return timesResumed(t, dir) == 2 })
}

func TestASecondFailedResumeIsDropped(t *testing.T) {
	dir := setup(t)
	flakyClaude(t, dir)
	failedOnce(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-1")
	var mu sync.Mutex
	var said []string
	ts.onRestoreNews(func(text string) {
		mu.Lock()
		defer mu.Unlock()
		said = append(said, text)
	})
	Start(ts, nil)
	eventually(t, 5*time.Second, "the second to exit", func() bool { return len(ts.List()) == 0 && len(ts.ClosedTabs()) == 0 })
	eventually(t, 5*time.Second, "the news that it failed again", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(strings.Join(said, "|"), "again")
	})
	ts.CloseAll()
	ts = newTabs(t)
	transcripts(t, ts, "sess-1")
	Start(ts, nil)
	if n := timesResumed(t, dir); n != 2 || len(ts.List()) != 0 {
		t.Errorf("a third start: resumed %d times, open %v", n, ids(ts.List()))
	}
	if all := ts.everClosed(); len(all) == 0 {
		t.Error("the permanent record lost it")
	}
}

// Reopened by hand, it isn't opened again at the next start.
func TestAFailedResumeReopenedByHandIsNotTriedAgain(t *testing.T) {
	dir := setup(t)
	mend := flakyClaude(t, dir)
	failedOnce(t, dir)
	mend()
	ts := newTabs(t)
	transcripts(t, ts, "sess-1")
	if _, err := ts.Reopen("c1", 0, ""); err != nil {
		t.Fatal(err)
	}
	ts.retryResumes(nil)
	if len(ts.List()) != 1 {
		t.Errorf("open: %v", ids(ts.List()))
	}
}

// Nothing is tried again with reopenTabs off, nor when its conversation has
// gone, which would only open an empty Claude. It stays in the tab history.
func TestAFailedResumeIsNotTriedWhenItCantHelp(t *testing.T) {
	for _, off := range []bool{true, false} {
		dir := setup(t)
		mend := flakyClaude(t, dir)
		failedOnce(t, dir)
		mend()
		ts := newTabs(t)
		if off {
			s := ts.cfg()
			s.ReopenTabs = false
			ts.setSettings(s)
			transcripts(t, ts, "sess-1")
		}
		Start(ts, nil)
		if open, kept := ids(ts.List()), closedIDs(ts); len(open) != 0 || len(kept) != 1 {
			t.Errorf("reopenTabs off %v: open %v, kept %v", off, open, kept)
		}
		ts.CloseAll()
	}
}

// One that the user ended, or that asked to close, isn't tried again.
func TestAClaudeEndedByHandIsNotTriedAgain(t *testing.T) {
	dir := setup(t)
	flakyClaude(t, dir)()
	ts := newTabs(t)
	transcripts(t, ts, "sess-1")
	Start(ts, []store.TabRecord{{ID: "c1", Kind: "claude", ClaudeSession: "sess-1", Cwd: dir, Argv: []string{"claude"}}})
	e := ts.tabs["c1"]
	ts.mu.Lock()
	if !ts.failedResume(e) {
		t.Error("a resume just started doesn't count")
	}
	e.resumedAt = time.Now().Add(-6 * time.Second) // macOS held it for 3 of them
	if !ts.failedResume(e) {
		t.Error("one that took 6 seconds to stop doesn't count")
	}
	e.resumedAt = time.Now()
	e.claudeEnd = &claudeEnd{byUser: true}
	if ts.failedResume(e) || e.quickEnd() {
		t.Error("ended by hand, it counts")
	}
	e.claudeEnd = nil
	ts.mu.Unlock()
	closeAndWait(t, ts, "c1")
	if c := ts.ClosedTabs(); len(c) != 1 || c[0].Retry {
		t.Errorf("closed, it's kept as %+v", c)
	}
}

// Two side by side, the first of them first in the bar, come back where they
// were.
func TestFailedResumesComeBackInOrder(t *testing.T) {
	dir := setup(t)
	mend := flakyClaude(t, dir)
	tab := func(id, session string, argv ...string) store.TabRecord {
		return store.TabRecord{ID: id, Name: id, Renamed: true, Kind: "claude", ClaudeSession: session, Cwd: dir, Argv: argv}
	}
	ts := newTabs(t)
	transcripts(t, ts, "sess-1", "sess-2")
	last := store.TabRecord{ID: "z", Name: "z", Renamed: true, Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}}
	Start(ts, []store.TabRecord{tab("a", "sess-1", "claude"), tab("b", "sess-2", "claude"), last})
	eventually(t, 10*time.Second, "both to fail", func() bool { return len(ts.ClosedTabs()) == 2 })
	mend()
	time.Sleep(100 * time.Millisecond)
	ts.DetachAll()
	saved, err := store.LoadTabs(paths.Tabs())
	if err != nil {
		t.Fatal(err)
	}
	next := newTabs(t)
	transcripts(t, next, "sess-1", "sess-2")
	Start(next, saved)
	var names []string
	for _, x := range next.List() {
		names = append(names, x.Record.Name)
	}
	if got := strings.Join(names, " "); got != "a b z" {
		t.Errorf("came back as %s", got)
	}
}
