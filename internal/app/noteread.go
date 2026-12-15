package app

// This file decides which notification history entries count as read: the
// floor (everything up to it), a visit to the entry's session, and, for
// entries with no session, when the list last showed them.

import (
	"log"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// noteReads is what this window knows about what has been read. Times are in
// the same unit as Notification.At.
type noteReads struct {
	Seen    int64            // everything at or before this is read
	Visited map[string]int64 // by session: when it was last visited
	Shown   int64            // when the list last showed entries with no session
}

// read says whether n is read. tab is the entry's session after a float is
// mapped to its parent ("" for none).
func (r noteReads) read(n protocol.Notification, tab string) bool {
	if n.At <= r.Seen {
		return true
	}
	if tab != "" {
		return r.Visited[tab] >= n.At
	}
	return r.Shown >= n.At
}

// visit records a visit to tab at the given time.
func (r *noteReads) visit(tab string, at int64) {
	if r.Visited == nil {
		r.Visited = map[string]int64{}
	}
	if at > r.Visited[tab] {
		r.Visited[tab] = at
	}
}

// loadReads takes what another window has saved since this one last looked
// into m.reads, keeping the later of each time.
func (m *Model) loadReads() {
	if m.appStatePath == "" {
		return
	}
	disk := loadAppState(m.appStatePath)
	m.reads = mergeReads(noteReads{Seen: disk.NotesSeen, Visited: disk.NotesVisited, Shown: disk.NotesShown}, m.reads)
}

// saveReads saves the read state and nothing else: it loads app.json, merges
// the three read fields into it and writes it back with everything else as
// it was loaded, so it can't undo another window's folds or docked panel.
func (m *Model) saveReads() {
	if m.appStatePath == "" {
		return
	}
	st := loadAppState(m.appStatePath)
	reads := mergeReads(noteReads{Seen: st.NotesSeen, Visited: st.NotesVisited, Shown: st.NotesShown}, m.reads)
	reads.prune(m.now())
	st.NotesSeen, st.NotesVisited, st.NotesShown = reads.Seen, reads.Visited, reads.Shown
	if err := saveAppState(m.appStatePath, st); err != nil {
		log.Printf("app: saving %s: %v", m.appStatePath, err)
	}
}

// mergeReads keeps the later of each time, so two windows saving don't lose
// each other's visits.
func mergeReads(a, b noteReads) noteReads {
	out := noteReads{Seen: max(a.Seen, b.Seen), Shown: max(a.Shown, b.Shown)}
	for _, src := range []map[string]int64{a.Visited, b.Visited} {
		for tab, at := range src {
			out.visit(tab, at)
		}
	}
	return out
}

// prune drops visits from before yesterday's local midnight; an entry that
// old no longer shows in the list as unread anyway.
func (r *noteReads) prune(now time.Time) {
	y := now.AddDate(0, 0, -1)
	cut := time.Date(y.Year(), y.Month(), y.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	for tab, at := range r.Visited {
		if at < cut {
			delete(r.Visited, tab)
		}
	}
	if len(r.Visited) == 0 {
		r.Visited = nil
	}
}

// notesOnSelect is told whenever the selection changes. When the open
// session changes it counts both the one left and the one reached as
// visited now (what came in while you were on the first was seen), saves
// that, and hides the list. A change of scope or project alone does
// nothing, and neither does an empty id.
func (m *Model) notesOnSelect(prev, now Selection) {
	if now.Tab == prev.Tab {
		return
	}
	at := m.now().UnixMilli()
	for _, tab := range []string{prev.Tab, now.Tab} {
		if tab != "" {
			m.reads.visit(tab, at)
		}
	}
	m.saveReads()
	m.hideNotifications()
}
