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

	"github.com/AaronMachin/inout/internal/store"
)

// keptList is up to kept entries, newest first, saved to path. what names
// it in log lines. A writer goroutine runs while there is something unsaved.
type keptList[T any] struct {
	path, what string
	kept       int

	mu      sync.Mutex
	entries []T  // newest first; never changed in place, as the writer may be saving it
	dirty   bool // entries differ from the file
	writing bool // the writer is running
	closed  bool // nothing more is saved
	wg      sync.WaitGroup
}

// loadKept loads path. A missing file, or one that isn't a list of T, gives
// an empty list (the next save replaces it).
func loadKept[T any](path, what string, kept int) *keptList[T] {
	l := &keptList[T]{path: path, what: what, kept: kept}
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("server: can't read the %s: %v", what, err)
		}
		return l
	}
	if err := json.Unmarshal(b, &l.entries); err != nil {
		log.Printf("server: the %s is unreadable, starting a new one: %v", what, err)
		l.entries = nil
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

// take removes and returns the first entry match says yes to, and its index.
func (l *keptList[T]) take(match func(i int, e T) bool) (T, int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, e := range l.entries {
		if match(i, e) {
			l.entries = slices.Delete(slices.Clone(l.entries), i, i+1)
			l.changedLocked()
			return e, i, true
		}
	}
	var none T
	return none, -1, false
}

// putBack puts e back at index i (or last, when the list is shorter now),
// as long as there is room for it.
func (l *keptList[T]) putBack(i int, e T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) >= l.kept {
		return
	}
	l.entries = slices.Insert(slices.Clone(l.entries), min(max(i, 0), len(l.entries)), e)
	l.changedLocked()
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

// write saves the entries while any are unsaved, then ends.
func (l *keptList[T]) write() {
	defer l.wg.Done()
	for {
		l.mu.Lock()
		if !l.dirty {
			l.writing = false
			l.mu.Unlock()
			return
		}
		snapshot := l.entries
		l.dirty = false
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
		if err != nil {
			log.Printf("server: can't save the %s: %v", l.what, err)
		}
	}
}

// close waits for what is unsaved to be saved. Later changes aren't.
func (l *keptList[T]) close() {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	l.wg.Wait()
}
