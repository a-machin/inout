package app

// This file decides which notification history entries count as read: the
// floor (everything up to it), a visit to the entry's session, and, for
// entries with no session, when the list last showed them.

import (
	"log"
	"slices"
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

// read says whether n is read. tab is the entry's session after a plugin's
// space is mapped to its tab ("" for none).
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
// it was loaded, so it can't undo another window's folds.
func (m *Model) saveReads() {
	if m.appStatePath == "" {
		return
	}
	st := loadAppState(m.appStatePath)
	reads := mergeReads(noteReads{Seen: st.NotesSeen, Visited: st.NotesVisited, Shown: st.NotesShown}, m.reads)
	reads.prune(m.now(), m.everyTab())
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

// prune drops visits from before yesterday's local midnight to sessions that
// have closed: the list shows nothing of theirs that old. A session that is
// still open keeps its visit however old, as its NEEDS YOU row stays for as
// long as it waits. With no tabs (the list hasn't arrived yet) nothing says
// what has closed, so every visit is kept.
func (r *noteReads) prune(now time.Time, tabs []protocol.TabInfo) {
	if len(tabs) == 0 {
		return
	}
	y := now.AddDate(0, 0, -1)
	cut := time.Date(y.Year(), y.Month(), y.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	for tab, at := range r.Visited {
		open := slices.ContainsFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == tab })
		if at < cut && !open {
			delete(r.Visited, tab)
		}
	}
	if len(r.Visited) == 0 {
		r.Visited = nil
	}
}

// notesWatched records a visit to what A is looking at when any of list is
// its (or its plugin space's), as A is watching it arrive. The visit is at
// the newest of them when the server's clock is ahead of this one. It
// reports whether there is a visit to save; the caller saves.
func (m *Model) notesWatched(list []protocol.Notification) bool {
	save := false
	for _, open := range m.looking() {
		at := int64(0)
		for _, n := range list {
			tab := n.Tab
			if i := tabIndex(m.floats, tab); i >= 0 {
				tab = standsFor(&m.floats[i])
			}
			if tab == open {
				at = max(at, n.At, m.now().UnixMilli())
			}
		}
		if at > m.reads.Visited[open] {
			m.reads.visit(open, at)
			save = true
		}
	}
	return save
}

// notesOnSelect is told whenever the selection changes. When the open
// session changes it counts both the one left and the one reached as
// visited now (what came in while you were on the first was seen) and saves
// that. A change of scope or project alone does
// nothing, and neither does an empty id.
func (m *Model) notesOnSelect(prev, now Selection) {
	if now.Tab == prev.Tab {
		return
	}
	at := m.now().UnixMilli()
	if prev.Tab != "" && prev.Tab != m.notesUnder {
		m.reads.visit(prev.Tab, at)
	}
	m.notesUnder = ""
	if isPage(m.bottomFloat()) {
		m.notesUnder = now.Tab // notesOnFloat counts it once the page closes
	} else if now.Tab != "" {
		m.reads.visit(now.Tab, at)
	}
	m.saveReads()
}

// looking is what A is looking at: the open session, unless a page or a side
// view hides it (Hidden in a show),
// and the harness or scratch shell in the open float.
func (m *Model) looking() []string {
	var out []string
	open := m.Selection().Tab
	if isPage(m.bottomFloat()) || m.sideCovers() {
		open = ""
	}
	for _, id := range []string{open, m.floatSeen(m.shell.float)} {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// floatSeen is the tab A sees in float f: a harness or a scratch shell, ""
// for any other. A session's notes or a plugin's space isn't the session.
func (m *Model) floatSeen(f Float) string {
	tf, is := f.(TabFloat)
	if !is {
		return ""
	}
	if t, ok := m.toastTab(tf.Tab()); ok {
		return t.ID
	}
	return ""
}

// notesOnFloat counts the harness or scratch shell that has just come into
// the open float, and the one that has just left it, as visited now: no
// change of selection says so. So too the session a page has just closed onto,
// when the window went to it under the page. It runs at the end of every Update.
func (m *Model) notesOnFloat() {
	if under := m.notesUnder; under != "" && !isPage(m.bottomFloat()) {
		m.notesUnder = ""
		if under == m.Selection().Tab {
			m.reads.visit(under, m.now().UnixMilli())
			m.saveReads()
		}
	}
	prev, now := m.notesFloat, m.floatSeen(m.shell.float)
	if now == prev {
		return
	}
	m.notesFloat = now
	at := m.now().UnixMilli()
	for _, id := range []string{prev, now} {
		if id != "" {
			m.reads.visit(id, at)
		}
	}
	m.saveReads()
}

// everyTab is every tab, the floats' shells and plugins' spaces
// included, less the shells being closed.
func (m *Model) everyTab() []protocol.TabInfo {
	return append(slices.Clone(m.allTabs), m.openFloats()...)
}

// openFloats is the floats' shells and plugins' spaces, less the shells
// being closed.
func (m *Model) openFloats() []protocol.TabInfo {
	var out []protocol.TabInfo
	open := m.openSpaceTabs()
	for _, t := range m.floats {
		if t.Space != "" || tabIndex(open, t.ID) >= 0 {
			out = append(out, t)
		}
	}
	return out
}
