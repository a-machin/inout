package server

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A folder git can't answer for is left longer each time, whatever number of
// tabs is in it and however often they ask.
func TestFolderGitCannotAnswerForIsLeftLongerEachTime(t *testing.T) {
	now, asked, answers := time.Unix(1_800_000_000, 0), 0, false
	r := newRepoRoots(func(string) (string, bool) { asked++; return "/repo", answers })
	r.now = func() time.Time { return now }
	// Ten tabs asking every two seconds for ten minutes.
	for range 300 {
		for range 10 {
			if _, ok := r.of("/slow"); ok {
				t.Fatal("answered")
			}
		}
		now = now.Add(infoEvery)
	}
	// After 0, 4, 12, 28, 60 and 124 s, then every 2 minutes.
	if asked != 9 {
		t.Errorf("git was asked %d times in ten minutes, want 9", asked)
	}
	answers = true
	now = now.Add(repoWaitMost)
	for range 10 {
		if root, ok := r.of("/slow"); root != "/repo" || !ok {
			t.Fatalf("got %q, %v once git answers", root, ok)
		}
	}
	if asked != 10 {
		t.Errorf("asked %d times, want once more and then never", asked)
	}
}

func TestTabsInAFolderShareOneLookup(t *testing.T) {
	var asked atomic.Int64
	started, release := make(chan struct{}, 50), make(chan struct{})
	r := newRepoRoots(func(string) (string, bool) { asked.Add(1); started <- struct{}{}; <-release; return "/repo", true })
	var all sync.WaitGroup
	for range 50 {
		all.Go(func() {
			if root, ok := r.of("/work"); root != "/repo" || !ok {
				t.Errorf("got %q, %v", root, ok)
			}
		})
	}
	<-started
	close(release)
	all.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("looked %d times, want 1", n)
	}
}

func TestOnlyAFewLookupsRunAtOnce(t *testing.T) {
	var going, most atomic.Int64
	r := newRepoRoots(func(string) (string, bool) {
		n := going.Add(1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		time.Sleep(time.Millisecond)
		going.Add(-1)
		return "", true
	})
	var all sync.WaitGroup
	for i := range 60 {
		all.Go(func() { r.of(fmt.Sprint("/", i)) })
	}
	all.Wait()
	if m := most.Load(); m > repoLookups {
		t.Errorf("%d ran at once, want at most %d", m, repoLookups)
	}
}

// With real tabs: a git that always runs out of time isn't asked again at
// every refresh by each of them.
func TestTabsDoNotKeepAskingASlowGit(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	var asked atomic.Int64
	ts.rootOf = func(string) (string, bool) { asked.Add(1); return "", false }
	dir := resolved(t)
	for range 4 {
		if _, err := ts.New("command", dir, "", []string{"sleep", "60"}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(3 * infoEvery) // three refreshes each
	if n := asked.Load(); n < 1 || n > 3 {
		t.Errorf("four tabs asked %d times in three refreshes, want 1 to 3", n)
	}
}
