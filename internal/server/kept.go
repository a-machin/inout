package server

// This file is a list kept newest first in a JSON file in the state folder,
// saved in the background so nothing that adds to it waits on the disk:
// the notification history and the recently closed tabs.

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/store"
)

// keptList is up to kept entries, newest first, saved to path. what names
// it in log lines. A writer goroutine runs while there is something unsaved.
type keptList[T any] struct {
	path, what string
	kept       int

	mu      sync.Mutex
	entries []T        // newest first; never changed in place, as the writer may be saving it
	lent    []*loan[T] // taken off entries by lend, and still saved
	dirty   bool       // entries differ from the file
	writing bool       // the writer is running
	closed  bool       // nothing more is saved
	closing chan struct{}
	wg      sync.WaitGroup
}

// keptRetry is how long after a save that failed (a full disk) it's tried
// again. Tests shorten it.
var keptRetry = 5 * time.Second

// loadKept loads path. A missing file gives an empty list. So does one that
// can't be read or isn't a list of T, which is moved aside, as tabs.json
// is, so the next save doesn't replace it. When it can't be moved either,
// the list is never saved.
func loadKept[T any](path, what string, kept int) *keptList[T] {
	l := &keptList[T]{path: path, what: what, kept: kept, closing: make(chan struct{})}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return l
	}
	if err == nil {
		err = json.Unmarshal(b, &l.entries)
	}
	if err != nil {
		l.entries = nil
		aside, rerr := moveAside(path)
		if rerr != nil {
			l.closed = true
			log.Printf("server: the %s can't be read (%v) or moved aside (%v), so new entries aren't saved", what, err, rerr)
			return l
		}
		log.Printf("server: the %s can't be read, so it was moved to %s and a new one started: %v", what, aside, err)
	}
	if len(l.entries) > kept {
		l.entries = l.entries[:kept]
	}
	return l
}

// push puts e first, dropping the oldest beyond kept.
func (l *keptList[T]) push(e T) { l.insert(0, e) }

// insert puts e at index i (or last, when the list is shorter), dropping
// the oldest beyond kept.
func (l *keptList[T]) insert(i int, e T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i = min(max(i, 0), len(l.entries))
	if i >= l.kept {
		return
	}
	next := slices.Insert(slices.Clone(l.entries), i, e)
	l.entries = next[:min(len(next), l.kept)]
	l.changedLocked()
}

// remove takes off every entry match says yes to.
func (l *keptList[T]) remove(match func(e T) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(l.entries), match)
	if len(next) != len(l.entries) {
		l.entries = next
		l.changedLocked()
	}
}

// change has do change every entry match says yes to.
func (l *keptList[T]) change(match func(e T) bool, do func(e *T)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := slices.Clone(l.entries)
	for i := range next {
		if match(next[i]) {
			do(&next[i])
		}
	}
	l.entries = next
	l.changedLocked()
}

// loan is an entry taken off the list while something is done with it.
type loan[T any] struct {
	at int
	e  T
}

// lend takes the first entry match says yes to off the list, and returns it
// with end, which is called once: end(true) puts it back where it was, and
// end(false) lets it go. Until then it stays in the file, so a server that
// stops meanwhile doesn't lose it.
func (l *keptList[T]) lend(match func(i int, e T) bool) (e T, end func(back bool), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := -1
	for at, e := range l.entries {
		if match(at, e) {
			i = at
			break
		}
	}
	if i < 0 {
		return e, nil, false
	}
	out := &loan[T]{i, l.entries[i]}
	l.entries = slices.Delete(slices.Clone(l.entries), i, i+1)
	l.lent = append(l.lent, out)
	return out.e, func(back bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.lent = slices.DeleteFunc(l.lent, func(o *loan[T]) bool { return o == out })
		if back {
			l.entries = l.with(out)
		}
		l.changedLocked()
	}, true
}

// with is the entries with each of outs back at its index (or last, when the
// list is shorter now), dropping the oldest beyond kept. l.mu must be held.
func (l *keptList[T]) with(outs ...*loan[T]) []T {
	list := l.entries
	for _, o := range slices.Backward(outs) { // each index is from after the earlier ones went
		list = slices.Insert(slices.Clone(list), min(o.at, len(list)), o.e)
	}
	return list[:min(len(list), l.kept)]
}

// list is a copy of the entries, newest first.
func (l *keptList[T]) list() []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.entries)
}

// changedLocked marks the entries unsaved and starts the writer if it
// isn't running. After close it does nothing: the file is the next
// server's. l.mu must be held.
func (l *keptList[T]) changedLocked() {
	if l.closed {
		return
	}
	l.dirty = true
	if !l.writing {
		l.writing = true
		l.wg.Add(1)
		go l.write()
	}
}

// write saves the entries while any are unsaved, then ends. A save that
// fails is tried again after keptRetry, and a last time as the list closes.
// Only the first of a run of failures is logged.
func (l *keptList[T]) write() {
	defer l.wg.Done()
	failing := false
	for {
		l.mu.Lock()
		if !l.dirty {
			l.writing = false
			l.mu.Unlock()
			return
		}
		snapshot := l.with(l.lent...)
		l.dirty = false
		last := l.closed // as this try starts: one that closing overtakes isn't the last
		l.mu.Unlock()
		if snapshot == nil {
			snapshot = []T{}
		}
		b, err := json.Marshal(snapshot)
		if err == nil {
			if err = os.MkdirAll(filepath.Dir(l.path), 0o700); err == nil {
				err = store.WriteFile(l.path, b)
			}
		}
		if err == nil {
			failing = false
			continue
		}
		if !failing {
			log.Printf("server: can't save the %s: %v", l.what, err)
		}
		failing = true
		l.mu.Lock()
		l.dirty = !last
		l.mu.Unlock()
		if last {
			continue
		}
		select {
		case <-time.After(keptRetry):
		case <-l.closing:
		}
	}
}

// close waits for what is unsaved to be saved. Later changes aren't.
func (l *keptList[T]) close() {
	l.mu.Lock()
	if !l.closed {
		l.closed = true
		close(l.closing)
	}
	l.mu.Unlock()
	l.wg.Wait()
}
