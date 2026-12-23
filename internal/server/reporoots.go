package server

import (
	"sync"
	"time"
)

const (
	// repoWaitFirst is how long a folder git couldn't answer for is left before
	// it's asked again. Each time after is twice as long, up to repoWaitMost.
	repoWaitFirst, repoWaitMost = 4 * time.Second, 2 * time.Minute
	// repoLookups is how many lookups run at once. After a restart every tab
	// wants one, and enough at once make each other run out of time.
	repoLookups = 4
	// repoLimit is how long a lookup has its place among those. repos.Root
	// stops git sooner, but git stuck on a dead disk can't be stopped.
	repoLimit = 10 * time.Second
)

// repoRoots finds the repo root of folders, asking git once for each. Every
// tab asks at each refresh, so what git couldn't answer is kept for a while
// too, and tabs in one folder share a lookup.
type repoRoots struct {
	find  func(dir string) (root string, answered bool) // repos.Root, which runs git
	now   func() time.Time
	slots chan struct{} // one held by each lookup running
	limit time.Duration // repoLimit, or a test's

	mu sync.Mutex
	by map[string]*repoRoot
}

// repoRoot is what is known of one folder.
type repoRoot struct {
	root     string
	answered bool          // for good: git isn't asked again
	wait     time.Duration // how long it was last left, 0 before git has failed
	next     time.Time     // when git may be asked again
	looking  chan struct{} // closed when the lookup running ends, nil for none
}

func newRepoRoots(find func(string) (string, bool)) *repoRoots {
	return &repoRoots{find: find, now: time.Now, slots: make(chan struct{}, repoLookups), limit: repoLimit, by: map[string]*repoRoot{}}
}

// of is dir's repo root, "" outside git. answered is false when git couldn't
// say, or couldn't last time and isn't due to be asked again. With git slow it
// can wait for other folders' lookups as well as its own.
func (r *repoRoots) of(dir string) (root string, answered bool) {
	r.mu.Lock()
	f := r.by[dir]
	if f == nil {
		f = &repoRoot{}
		r.by[dir] = f
	}
	if looking := f.looking; looking != nil {
		r.mu.Unlock()
		<-looking
		r.mu.Lock()
		defer r.mu.Unlock()
		return f.root, f.answered
	}
	if f.answered || r.now().Before(f.next) {
		defer r.mu.Unlock()
		return f.root, f.answered
	}
	f.looking = make(chan struct{})
	r.mu.Unlock()

	r.slots <- struct{}{}
	root, answered = r.findInTime(dir)
	<-r.slots

	r.mu.Lock()
	defer r.mu.Unlock()
	if f.answered = answered; answered {
		f.root = root
	} else {
		f.wait = min(max(2*f.wait, repoWaitFirst), repoWaitMost)
		f.next = r.now().Add(f.wait)
	}
	close(f.looking)
	f.looking = nil
	return f.root, answered
}

// findInTime is find, or no answer once the limit is up.
func (r *repoRoots) findInTime(dir string) (root string, answered bool) {
	type found struct {
		root     string
		answered bool
	}
	got := make(chan found, 1)
	go func() {
		root, answered := r.find(dir)
		got <- found{root, answered}
	}()
	late := time.NewTimer(r.limit)
	defer late.Stop()
	select {
	case f := <-got:
		return f.root, f.answered
	case <-late.C:
		return "", false
	}
}

// atOnce is of for a caller that asks once and has something waiting: when dir
// isn't known it asks git itself, even if git couldn't say a moment ago, and
// takes no longer than git does.
func (r *repoRoots) atOnce(dir string) (root string, answered bool) {
	r.mu.Lock()
	if f := r.by[dir]; f != nil && f.answered {
		defer r.mu.Unlock()
		return f.root, true
	}
	r.mu.Unlock()
	return r.find(dir)
}
