package server

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/proc"
)

// A look at a tab finds its .git once, for its branch and its worktree both.
func TestALookFindsGitOnce(t *testing.T) {
	setup(t)
	repo := gitRepo(t, "oven")
	tree := filepath.Join(filepath.Dir(repo), filepath.Base(repo)+"-kiln")
	gitIn(t, repo, "worktree", "add", "-q", tree, "-b", "kiln-fix")
	var looks, finds atomic.Int64
	factsPlace = func(cwd string) gitPlace {
		if cwd == tree {
			looks.Add(1)
		}
		return gitPlaceOf(cwd)
	}
	gitDirOf = func(cwd string) (string, string) {
		if cwd == tree {
			finds.Add(1)
		}
		return findGitDir(cwd)
	}
	t.Cleanup(func() { factsPlace, gitDirOf = gitPlaceOf, findGitDir })
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", tree, "")
	eventually(t, busy, "the tab to know its branch and worktree", func() bool {
		ts.refreshFacts(id, true)
		tab := ts.Get(id)
		w := tab.Record.Worktree
		return tab.Branch == "kiln-fix" && w != nil && w.Dir == tree && w.Branch == "kiln-fix"
	})
	ts.refreshFacts(id, true)
	// A look that runs by itself may be part way, so they're compared until it isn't.
	for range 100 {
		if finds.Load() == looks.Load() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if looks.Load() == 0 || finds.Load() != looks.Load() {
		t.Errorf("its .git was looked for %d times in %d looks, want one each", finds.Load(), looks.Load())
	}
}

// The tab's own program is known by its pid, so what started it isn't asked.
// For any other it is, once.
func TestTheParentIsAskedOnlyOfAnotherProgram(t *testing.T) {
	asked := map[int]int{}
	parentOf := func(pid int) int { asked[pid]++; return proc.Parent(pid) }
	me, mine := os.Getpid(), os.Getppid()
	for _, c := range []struct {
		what  string
		o     claudeOwner
		pid   int
		in    bool
		times int
	}{
		{"the tab's program", claudeOwner{program: me, asClaude: true, tab: "a"}, me, true, 0},
		{"a shell's own pid", claudeOwner{program: me, tab: "a"}, me, true, 0},
		{"what a shell started", claudeOwner{program: mine, tab: "a"}, me, true, 1},
		{"what a Claude started", claudeOwner{program: mine, asClaude: true, tab: "a"}, me, false, 1},
		{"another agent's tab", claudeOwner{program: me, other: true, tab: "a"}, me, false, 0},
	} {
		clear(asked)
		if in := c.o.startedInBy(c.pid, parentOf); in != c.in || asked[c.pid] != c.times {
			t.Errorf("%s: in the tab %v, want %v, its parent asked %d times, want %d", c.what, in, c.in, asked[c.pid], c.times)
		}
	}
}
