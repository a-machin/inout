package decisions

import (
	"maps"
	"slices"
	"sync"
	"time"
)

// tabEvents runs what InOut's events ask for away from the read loop, which
// must stay free to read InOut's answers: resuming a session reads its whole
// transcript, and a restart of InOut resumes every Claude tab at once. One
// tab's events run in the order they came; different tabs don't wait for
// each other. The zero value is ready to use.
type tabEvents struct {
	mu   sync.Mutex
	last map[string]chan struct{} // closed once the tab's newest event is done
}

// add runs f after the events already added for tab.
func (e *tabEvents) add(tab string, f func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.last == nil {
		e.last = map[string]chan struct{}{}
	}
	before, done := e.last[tab], make(chan struct{})
	e.last[tab] = done
	go func() {
		if before != nil {
			<-before
		}
		f()
		e.mu.Lock()
		if e.last[tab] == done {
			delete(e.last, tab)
		}
		e.mu.Unlock()
		close(done)
	}()
}

// inOrder runs f at once, or after the events already added for tab when
// there are any. For quick work that must not overtake them; f must not block.
func (e *tabEvents) inOrder(tab string, f func()) {
	if e.pending(tab) == nil {
		f()
		return
	}
	e.add(tab, f)
}

// pending is closed once the events added for tab so far are done, or nil
// when there are none.
func (e *tabEvents) pending(tab string) <-chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ch := e.last[tab]; ch != nil {
		return ch
	}
	return nil
}

// finish waits for every event added so far, for no longer than limit, and
// returns the tabs that still have some.
func (e *tabEvents) finish(limit time.Duration) []string {
	e.mu.Lock()
	left := slices.Collect(maps.Values(e.last))
	e.mu.Unlock()
	deadline := time.After(limit)
	for _, ch := range left {
		select {
		case <-ch:
		case <-deadline:
			e.mu.Lock()
			defer e.mu.Unlock()
			return slices.Sorted(maps.Keys(e.last))
		}
	}
	return nil
}
