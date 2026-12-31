package store

// This file is the permanent record of tabs: a line appended to a file each
// time a tab in the bar opens, changes in a way that matters to reopening it,
// or closes. tabs.json says what is open now; this says what ever was, so a
// tab that went without anyone noticing can still be brought back.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// What a line of the permanent record says happened to its tab.
const (
	TabOpened   = "opened"
	TabChanged  = "changed"
	TabClosed   = "closed"
	TabReopened = "reopened" // it closed, and is now the tab As
)

// TabEntry is one line of the permanent record. Record is the tab as it was
// then, with what reopening it needs. For one that closed, Reason is why,
// Colour its project's colour and After the bar tab it sat after ("" when it
// was first). At is in unix milliseconds.
type TabEntry struct {
	At     int64     `json:"at"`
	Event  string    `json:"event"`
	Record TabRecord `json:"record"`
	Reason string    `json:"reason,omitempty"`
	Colour string    `json:"colour,omitempty"`
	After  string    `json:"after,omitempty"`
	As     string    `json:"as,omitempty"`
}

// tabLogKeep is how long the last line of a tab that closed is kept.
const tabLogKeep = 90 * 24 * time.Hour

// tabLogMax is the size, in bytes, past which the file is rewritten with the
// last line of each tab only. A var so tests can shorten it.
var tabLogMax int64 = 8 << 20

// TabLog is the permanent record: the file, and the last entry of each tab
// in it. A line that can't be written is kept and tried again with the next.
type TabLog struct {
	path string

	mu       sync.Mutex
	last     map[string]TabEntry
	earlier  map[string]TabEntry // by conversation, the last entry of a tab that has since left it
	unsaved  []byte              // lines not in the file yet
	size     int64               // the file's
	limit    int64               // the size at which it's next rewritten
	torn     bool                // the file ends, or may, part-way through a line
	blind    bool                // the file couldn't be read, so it's added to but never rewritten
	unsynced bool                // lines are in the file but not flushed to disk
	failing  bool                // the last write failed, and that has been logged
	now      func() time.Time
}

// OpenTabLog reads the permanent record at path. A missing file is an empty
// one, and a line that doesn't read is passed over. A file that can't be
// read at all is still added to, but never rewritten, so what it has stays.
func OpenTabLog(path string) *TabLog {
	l := &TabLog{path: path, last: map[string]TabEntry{}, earlier: map[string]TabEntry{}, limit: tabLogMax, now: time.Now}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l
	}
	if err != nil {
		l.blind, l.torn = true, true
		log.Printf("server: the permanent record of tabs can't be read, so older closed tabs can't be found in it: %v", err)
		return l
	}
	l.size, l.torn = int64(len(b)), len(b) > 0 && b[len(b)-1] != '\n'
	bad := 0
	for line := range bytes.SplitSeq(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e TabEntry
		if json.Unmarshal(line, &e) != nil || e.Record.ID == "" || e.Event == "" {
			bad++
			continue
		}
		l.putLocked(e)
	}
	if bad > 0 {
		log.Printf("server: %d lines of the permanent record of tabs can't be read and were passed over", bad)
	}
	return l
}

// Begin takes tabs, the tabs in the bar tabs.json has as the server starts:
// one the record doesn't have open is added, and one it has open that isn't
// among them is closed for reason, as nothing saw it close.
func (l *TabLog) Begin(tabs []TabRecord, reason string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	open := map[string]bool{}
	for _, r := range tabs {
		open[r.ID] = true
		if e, ok := l.last[r.ID]; ok && e.gone() {
			delete(l.last, r.ID) // it is there after all
		}
		l.sawLocked(r)
	}
	var lost []TabEntry
	for id, e := range l.last {
		if !open[id] && !e.gone() {
			lost = append(lost, e)
		}
	}
	slices.SortFunc(lost, func(a, b TabEntry) int { return a.Record.Order - b.Record.Order })
	after := ""
	for _, e := range lost {
		l.addLocked(TabEntry{Event: TabClosed, Record: e.Record, Reason: reason, After: after})
		after = e.Record.ID
	}
	l.flushLocked()
	l.syncLocked()
}

// Saw adds a line for each of tabs, tabs open in the bar now, that is new or
// has changed in what reopening it needs. One already closed is passed over:
// it closed after tabs was made. It flushes the file to disk, closes since the
// last time included.
func (l *TabLog) Saw(tabs []TabRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range tabs {
		l.sawLocked(r)
	}
	l.flushLocked()
	l.syncLocked()
}

// sawLocked is Saw for one tab, without writing. l.mu must be held.
func (l *TabLog) sawLocked(r TabRecord) {
	e, ok := l.last[r.ID]
	switch {
	case !ok:
		l.addLocked(TabEntry{Event: TabOpened, Record: r})
	case !e.gone() && !sameTab(e.Record, r):
		l.addLocked(TabEntry{Event: TabChanged, Record: r})
	}
}

// Closed adds a line for each of entries, tabs that closed. One already
// reopened is passed over. The next Saw flushes them to disk: many tabs can
// close at once, and a flush each is slow.
func (l *TabLog) Closed(entries ...TabEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range entries {
		if l.last[e.Record.ID].Event == TabReopened {
			continue
		}
		e.Event = TabClosed
		l.addLocked(e)
	}
	l.flushLocked()
}

// Reopened adds that r, a closed tab, is now the tab as. opened is that tab
// when it's in the bar, written first, so a crash here leaves one or the other.
func (l *TabLog) Reopened(r TabRecord, as string, opened ...TabRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, o := range opened {
		l.sawLocked(o)
	}
	e, ok := l.last[r.ID]
	if !ok {
		e.Record = r
	}
	e.At, e.Event, e.As = 0, TabReopened, as
	l.addLocked(e)
	l.flushLocked()
}

// Get is the last entry of tab id.
func (l *TabLog) Get(id string) (TabEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.last[id]
	return e, ok
}

// Now is the id tab id has now: the tab it was reopened as, however many
// times over, or id itself.
func (l *TabLog) Now(id string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for range len(l.last) { // no more steps than there are tabs, should two name each other
		e, ok := l.last[id]
		if !ok || e.Event != TabReopened {
			break
		}
		id = e.As
	}
	return id
}

// List is the tabs that closed and haven't been reopened, newest first, and
// those that closed together in bar order.
func (l *TabLog) List() []TabEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []TabEntry
	for _, e := range l.last {
		if e.Event == TabClosed {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b TabEntry) int {
		switch {
		case a.At != b.At:
			return int(b.At - a.At)
		case a.Record.Order != b.Record.Order:
			return a.Record.Order - b.Record.Order
		}
		return bytes.Compare([]byte(a.Record.ID), []byte(b.Record.ID))
	})
	return out
}

// putLocked makes e the last entry of its tab, keeping the one before it when
// the tab has left the Claude conversation it was in. l.mu must be held.
func (l *TabLog) putLocked(e TabEntry) {
	if was, ok := l.last[e.Record.ID]; ok {
		if c := was.Record.Conversation(); c != "" && c != e.Record.Conversation() {
			l.earlier[c] = was
		}
	}
	l.last[e.Record.ID] = e
}

// Conversation is the Claude conversation the tab is in, or that its Claude
// stopped in without being ended; "" for none.
func (r TabRecord) Conversation() string { return cmp.Or(r.ClaudeSession, r.Resume) }

// Conversations is an entry for each Claude conversation the record has: the
// newest of a tab that was in it, a tab it was reopened from counting only
// when there's no other. In no order.
func (l *TabLog) Conversations() []TabEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	best := map[string]TabEntry{}
	add := func(e TabEntry) {
		c := e.Record.Conversation()
		if c == "" {
			return
		}
		was, ok := best[c]
		reopened, wasReopened := e.Event == TabReopened, was.Event == TabReopened
		if !ok || wasReopened && !reopened || wasReopened == reopened && e.At > was.At {
			best[c] = e
		}
	}
	for _, e := range l.last {
		add(e)
	}
	for _, e := range l.earlier {
		add(e)
	}
	return slices.Collect(maps.Values(best))
}

// gone reports whether e's tab isn't open under its id any more.
func (e TabEntry) gone() bool { return e.Event == TabClosed || e.Event == TabReopened }

// sameTab reports whether a and b would reopen as the same tab. The name of
// one that wasn't renamed is its program's, which changes with every command
// run in a shell, and the notes of its Claude change all the time: neither
// is worth a line of its own.
func sameTab(a, b TabRecord) bool {
	key := func(r TabRecord) string {
		if !r.Renamed {
			r.Name = ""
		}
		r.Order, r.Repo, r.AgentNotes, r.LooseEnds, r.Tour = 0, "", nil, nil, nil
		b, _ := json.Marshal(r)
		return string(b)
	}
	return key(a) == key(b)
}

// addLocked makes e the last entry of its tab, and a line to be written.
// l.mu must be held.
func (l *TabLog) addLocked(e TabEntry) {
	if e.At == 0 {
		e.At = l.now().UnixMilli()
	}
	l.putLocked(e)
	if line, err := json.Marshal(e); err == nil {
		l.unsaved = append(append(l.unsaved, line...), '\n')
	}
}

// flushLocked writes the lines not in the file yet, and rewrites the file
// when it has grown past its limit. l.mu must be held.
func (l *TabLog) flushLocked() {
	if len(l.unsaved) == 0 {
		return
	}
	if err := l.appendLocked(); err != nil {
		if !l.failing {
			log.Printf("server: can't add to the permanent record of tabs, so it's tried again with the next change: %v", err)
		}
		l.failing = true
		return
	}
	l.failing = false
	if l.size > l.limit && !l.blind {
		if err := l.compactLocked(); err != nil {
			log.Printf("server: can't shorten the permanent record of tabs: %v", err)
			l.limit = 2 * l.size // it's whole as it is; not tried on every change
		}
	}
}

// appendLocked puts unsaved at the end of the file, on a line of its own.
// l.mu must be held.
func (l *TabLog) appendLocked() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b := l.unsaved
	if l.torn {
		b = append([]byte("\n"), b...)
	}
	n, err := f.Write(b)
	l.size += int64(n)
	if err != nil {
		// What got in is written again whole, on a new line.
		l.torn = l.torn || n > 0
		return err
	}
	l.unsaved, l.torn, l.unsynced = nil, false, true
	return nil
}

// syncLocked flushes the file to disk if it has lines that may not be there
// yet. One that fails is tried again the next time. l.mu must be held.
func (l *TabLog) syncLocked() {
	if !l.unsynced {
		return
	}
	f, err := os.OpenFile(l.path, os.O_WRONLY, 0)
	if err == nil {
		err = errors.Join(syncFile(f), f.Close())
	}
	l.unsynced = err != nil
	if err != nil {
		log.Printf("server: can't flush the permanent record of tabs to disk: %v", err)
	}
}

// compactLocked rewrites the file with the last entry of each tab, leaving
// out tabs that closed over tabLogKeep ago. l.mu must be held.
func (l *TabLog) compactLocked() error {
	oldest := l.now().Add(-tabLogKeep).UnixMilli()
	var keep, before []TabEntry
	for _, e := range l.last {
		if !e.gone() || e.At >= oldest {
			keep = append(keep, e)
		}
	}
	for _, e := range l.earlier {
		// Never without its tab's own last line, or it would look open.
		if last := l.last[e.Record.ID]; e.At >= oldest && (!last.gone() || last.At >= oldest) {
			before = append(before, e)
		}
	}
	byTime := func(a, b TabEntry) int { return int(a.At - b.At) }
	slices.SortFunc(keep, byTime)
	slices.SortFunc(before, byTime)
	// The earlier ones first, so each tab's last line is still its last.
	keep = append(before, keep...)
	var b bytes.Buffer
	for _, e := range keep {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := WriteFile(l.path, b.Bytes()); err != nil {
		return err
	}
	l.last, l.earlier = map[string]TabEntry{}, map[string]TabEntry{}
	for _, e := range keep {
		l.putLocked(e)
	}
	l.size, l.unsynced = int64(b.Len()), false
	l.limit = max(tabLogMax, 2*l.size)
	return nil
}
