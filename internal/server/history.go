package server

// This file keeps the history of everything that would have shown as a toast
// or note, from every tab, for the notification centre: needs you, done, a
// Claude's look line, a file offered and a plugin's toast. Entries are kept
// newest first, saved in the background, and sent to every window as they
// come.

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// historyKept is how many entries the history keeps; older ones are dropped.
const historyKept = 500

// history is the list, saved to path. Nothing that adds to it waits on the
// disk: a writer goroutine runs while there is something unsaved.
type history struct {
	path string

	mu      sync.Mutex
	entries []protocol.Notification // newest first
	dirty   bool                    // entries differ from the file
	writing bool                    // the writer is running
	wg      sync.WaitGroup
}

// newHistory loads path. A missing file or one that isn't a history gives
// an empty one (the next save replaces it).
func newHistory(path string) *history {
	h := &history{path: path}
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("server: can't read the notification history: %v", err)
		}
		return h
	}
	if err := json.Unmarshal(b, &h.entries); err != nil {
		log.Printf("server: the notification history is unreadable, starting a new one: %v", err)
		h.entries = nil
	}
	if len(h.entries) > historyKept {
		h.entries = h.entries[:historyKept]
	}
	return h
}

// add puts n first, stamping it with the time if it has none, and returns it.
func (h *history) add(n protocol.Notification) protocol.Notification {
	if n.At == 0 {
		n.At = time.Now().UnixMilli()
	}
	h.mu.Lock()
	// A new slice each time: the writer may be saving the old one.
	next := make([]protocol.Notification, 0, min(len(h.entries)+1, historyKept))
	next = append(next, n)
	h.entries = append(next, h.entries[:min(len(h.entries), historyKept-1)]...)
	h.dirty = true
	if !h.writing {
		h.writing = true
		h.wg.Add(1)
		go h.write()
	}
	h.mu.Unlock()
	return n
}

// list is a copy of the entries, newest first.
func (h *history) list() []protocol.Notification {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.entries)
}

// write saves the entries while any are unsaved, then ends.
func (h *history) write() {
	defer h.wg.Done()
	for {
		h.mu.Lock()
		if !h.dirty {
			h.writing = false
			h.mu.Unlock()
			return
		}
		snapshot := h.entries // never changed in place: add makes a new slice
		h.dirty = false
		h.mu.Unlock()
		b, err := json.Marshal(snapshot)
		if err == nil {
			if err = os.MkdirAll(filepath.Dir(h.path), 0o700); err == nil {
				err = store.WriteFile(h.path, b)
			}
		}
		if err != nil {
			log.Printf("server: can't save the notification history: %v", err)
		}
	}
}

// close waits for what is unsaved to be saved.
func (h *history) close() { h.wg.Wait() }

// record adds an entry of kind about tab id (or about none, with id "") to
// the history, with the tab's name and emoji as they are now, and tells
// every window. A float is its tab's.
func (s *Server) record(kind, id, text, plugin string) {
	n := protocol.Notification{Kind: kind, Text: claude.OneLine(text), Plugin: plugin}
	if id != "" {
		if tab := s.tabs.Get(s.lookTab(id)); tab != nil {
			n.Tab, n.Name, n.Emoji = tab.Record.ID, claude.OneLine(tab.Record.Name), tab.Record.Emoji
		} else {
			n.Tab = id
		}
	}
	s.recordEntry(n)
}

// recordEntry adds n and sends it to every window.
func (s *Server) recordEntry(n protocol.Notification) {
	n = s.history.add(n)
	msg := protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}}
	for _, w := range s.windows() {
		w.send(msg)
	}
}

// offeredPath is path as an offer's entry shows it: relative to the tab's
// folder when it is inside it.
func offeredPath(cwd, path string) string {
	if cwd != "" {
		if rel, err := filepath.Rel(cwd, path); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return path
}
