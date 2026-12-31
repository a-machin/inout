package server

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/store"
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

// A tab whose repo is known keeps it, and its colour, while git can't say. One
// that has moved folder doesn't keep the last folder's.
func TestTabKeepsItsRepoWhileGitCannotSay(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	repo, tree := repoIn(t, "shop"), resolved(t)
	var well atomic.Bool
	well.Store(true)
	ts.rootOf = func(string) (string, bool) { return repo, well.Load() }
	tab, err := ts.New("command", tree, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "its repo", func() bool { return ts.Get(id).Colour != "" })
	colour := ts.Get(id).Colour

	// As after a restart: nothing looked up yet, and git runs out of time.
	well.Store(false)
	ts.roots = newRepoRoots(ts.rootOf)
	ts.mu.Lock()
	e := ts.tabs[id]
	e.repoCwd, e.tab.Colour, e.tab.RepoGit = "", "", false
	ts.mu.Unlock()
	ts.resolveRepo(id, tree)
	if got := ts.Get(id); got.Record.Repo != repo || got.Colour != colour || !got.RepoGit {
		t.Errorf("repo %q, colour %q, git %v; want %q, %q as before", got.Record.Repo, got.Colour, got.RepoGit, repo, colour)
	}
	other := resolved(t)
	ts.resolveRepo(id, other)
	if got := ts.Get(id); got.Record.Repo != other || got.Colour != "" {
		t.Errorf("in another folder: repo %q, colour %q; want the folder and none", got.Record.Repo, got.Colour)
	}
}

// Someone waiting on an answer doesn't queue behind other folders' lookups.
func TestALookupSomeoneWaitsForDoesNotQueue(t *testing.T) {
	release := make(chan struct{})
	r := newRepoRoots(func(dir string) (string, bool) {
		if dir != "/well" {
			<-release
		}
		return dir, true
	})
	var all sync.WaitGroup
	for i := range repoLookups * 3 {
		all.Go(func() { r.of(fmt.Sprint("/stuck", i)) })
	}
	eventually(t, 5*time.Second, "every slot to be taken", func() bool { return len(r.slots) == repoLookups })
	got := make(chan string, 1)
	go func() { root, _ := r.atOnce("/well"); got <- root }()
	select {
	case root := <-got:
		if root != "/well" {
			t.Errorf("got %q", root)
		}
	case <-time.After(5 * time.Second):
		t.Error("it waited for the others")
	}
	close(release)
	all.Wait()
}

func TestALookupMadeOnceAsksAFolderBeingLeftAlone(t *testing.T) {
	well := false
	r := newRepoRoots(func(string) (string, bool) { return "/repo", well })
	r.of("/slow")
	well = true
	if _, ok := r.of("/slow"); ok {
		t.Fatal("a tab asked again at once")
	}
	if root, ok := r.atOnce("/slow"); root != "/repo" || !ok {
		t.Errorf("got %q, %v; want git's answer now", root, ok)
	}
}

// Going to a folder git can't answer for and back leaves a tab in the repo it
// was in.
func TestTabBackFromAFolderGitCannotSayHasItsRepo(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	repo, other := repoIn(t, "shop"), resolved(t)
	ts.rootOf = func(dir string) (string, bool) { return repo, dir != other }
	tab, err := ts.New("command", repo, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "its repo", func() bool { return ts.Get(id).Colour != "" })
	ts.resolveRepo(id, other)
	eventually(t, 10*time.Second, "its repo again", func() bool { return ts.Get(id).Record.Repo == repo })
}

// Lookups that never end don't keep every other folder from being looked up.
func TestLookupsThatNeverEndGiveUpTheirPlaces(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	r := newRepoRoots(func(dir string) (string, bool) {
		if dir != "/well" {
			<-release
		}
		return dir, true
	})
	r.limit = 20 * time.Millisecond
	var stuck sync.WaitGroup
	for i := range repoLookups {
		stuck.Go(func() {
			if _, answered := r.of(fmt.Sprint("/stuck", i)); answered {
				t.Error("a lookup that never ended was taken as an answer")
			}
		})
	}
	got := make(chan string, 1)
	go func() { stuck.Wait(); root, _ := r.of("/well"); got <- root }()
	select {
	case root := <-got:
		if root != "/well" {
			t.Errorf("got %q", root)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it waited for the ones that never end")
	}
}

// Notes opened after git first ran out of time go in the repo, not the
// folder the tab was put down as being in meanwhile.
func TestNotesAskGitAgainForAFolderItCouldNotSay(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	ts.rootOf = func(string) (string, bool) { return "/shop", true }
	if got, _ := ts.repoForNotes(store.TabRecord{Cwd: "/shop/tree", Repo: "/shop/tree"}); got != "/shop" {
		t.Errorf("notes would go in %q, want /shop", got)
	}
	if got, _ := ts.repoForNotes(store.TabRecord{Cwd: "/other", Repo: "/known"}); got != "/known" {
		t.Errorf("notes would go in %q, want the repo already known", got)
	}
	ts = newTabs(t)
	ts.rootOf = func(string) (string, bool) { return "", false }
	if got, known := ts.repoForNotes(store.TabRecord{Cwd: "/shop/tree"}); known {
		t.Errorf("notes would go in %q before git has said", got)
	}
}
