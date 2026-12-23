package server

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/work"
)

// Over a restart a tab and its project keep the repo they were saved with: while
// the tab waits to be brought back, while git is being asked, and when git
// can't say. A different answer from git later moves them.
func TestRestartKeepsTheSavedRepoUntilGitSaysOtherwise(t *testing.T) {
	dir := setup(t)
	t.Cleanup(func() { killHolders(dir) }) // DetachAll leaves the holder running
	shop, moved := repoIn(t, "shop"), repoIn(t, "moved")
	first := newTabs(t)
	first.rootOf = func(string) (string, bool) { return shop, true }
	tab, err := first.New("command", resolved(t), "", []string{"sleep", "60"}) // a worktree of shop, say
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	inProject(first, id, "ab-616", "", "", "")
	eventually(t, 5*time.Second, "the tab's repo", func() bool { return first.Get(id).Colour != "" })
	colour := first.Get(id).Colour
	first.DetachAll()

	next := newTabs(t)
	asked, answer := make(chan struct{}, 100), make(chan struct{})
	var well atomic.Bool
	next.rootOf = func(string) (string, bool) {
		if well.Load() {
			return moved, true
		}
		asked <- struct{}{}
		<-answer
		return "", false // out of time
	}
	in := func(when, repo string) (ok bool) {
		t.Helper()
		list := next.Listed()
		if len(list) != 1 {
			t.Fatalf("%s: %d tabs listed", when, len(list))
		}
		got, _, _ := projectRepo(work.Project{ID: "ab-616"}, list)
		if got != repo || list[0].Record.Repo != repo {
			t.Errorf("%s: the project is in %q and the tab in %q, want %q", when, got, list[0].Record.Repo, repo)
		}
		return list[0].Colour == colour
	}
	records := prepareStart(next, saved(t))
	if !in("before it's back", shop) {
		t.Error("before it's back it has lost its colour")
	}
	next.restore(records)
	<-asked
	if !in("while git is asked", shop) {
		t.Error("while git is asked it has lost its colour")
	}
	close(answer)
	<-asked // the lookup that failed has been dealt with, and another begun
	if !in("when git can't say", shop) {
		t.Error("when git can't say it has lost its colour")
	}
	well.Store(true)
	eventually(t, 30*time.Second, "git's answer to be taken", func() bool { return next.Get(id).Record.Repo == moved })
	in("once git says otherwise", moved)
}
