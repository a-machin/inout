package app

// This file reads the edits the Changes page (changes.go) shows: one session
// at a time, in the background, each shown as it comes. What was read is kept
// in memory after the page closes, so the next one has it at once and only
// sessions that have done something since are read again.

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/activity"
	"github.com/AaronMachin/inout/internal/readers"
)

// maxEditsKept is the most text of edits kept, in bytes, for pages that aren't
// open. Most sessions' edits come to a few KB and a busy one's to 100, so it's
// room for all of them, but one session's can come to 6 MB.
const maxEditsKept = 8 << 20

// changeEntry is one recorded edit.
type changeEntry struct {
	activity.Event
	key         string // editKey's
	short       string // Path from the checkout it's in
	plus, minus int    // the lines its patch adds and removes
}

// sessionEdits is a session's edits as they were read, newest first. It never
// changes once it's made: the page draws from it while a later one is read.
type sessionEdits struct {
	session, version string // version as activity.ReadEditsSince has it
	partial          bool
	entries          []changeEntry
	recorded         []string // the files they're of, links followed and not
	size             int      // about how much memory it takes
}

// changeSource is a session the page lists the edits of.
type changeSource struct {
	session, tab, who, branch string
	edits                     *sessionEdits // nil until it's read, or when it can't be
	failed                    bool
}

// shownEdit is an edit as the page lists it, with the session that made it.
type shownEdit struct {
	*changeEntry
	*changeSource
}

// changesReader reads the sessions of one page, only ever one at a time. All
// it has is its own: nothing here is the window's.
type changesReader struct {
	f     *changesFloat
	ctx   context.Context
	home  string
	dirs  []string // of the sessions
	roots []string // the checkouts dirs are in, once at is past 0
	todo  []sessionToRead
	at    int
	real  map[string]string // realPath's answers
}

// sessionToRead is a session and what was read of it before, nil for nothing.
type sessionToRead struct {
	session string
	had     *sessionEdits
}

// changesRead is the next sessions' edits in the page's order, nil for one
// that couldn't be read, and what reads those after them.
type changesRead struct {
	f    *changesFloat
	ctx  context.Context
	got  []*sessionEdits
	next tea.Cmd
}

// read reads on until there's a session with something new to show. Those that
// haven't changed are on the page already.
func (r *changesReader) read() tea.Msg {
	if r.at == 0 {
		r.roots = checkouts(r.dirs)
	}
	msg := changesRead{f: r.f, ctx: r.ctx}
	for r.at < len(r.todo) {
		had := r.todo[r.at].had
		got := r.readOne(r.todo[r.at])
		if r.ctx.Err() != nil {
			return nil
		}
		r.at++
		msg.got = append(msg.got, got)
		if got == nil || had == nil || got.version != had.version || got.version == "" {
			break
		}
	}
	if r.at < len(r.todo) {
		msg.next = r.read
	}
	return msg
}

func (r *changesReader) readOne(s sessionToRead) *sessionEdits {
	if r.home == "" {
		return nil
	}
	was := ""
	if s.had != nil {
		was = s.had.version
	}
	result, version, err := activity.ReadEditsSince(r.ctx, readers.Claude(r.home), s.session, was)
	if err != nil {
		return nil
	}
	out := &sessionEdits{session: s.session, version: version, partial: result.Partial}
	if was != "" && version == was {
		out.partial, out.entries = s.had.partial, slices.Clone(s.had.entries)
	} else {
		for _, e := range result.Events {
			p := patchOf(e.Before, e.After)
			out.entries = append(out.entries, changeEntry{Event: e, key: editKey(e), plus: len(p.added), minus: len(p.removed)})
		}
	}
	// Where the files are is looked up again even when the session hasn't
	// changed: its checkout may have.
	files := map[string]bool{}
	for i := range out.entries {
		e := &out.entries[i]
		out.size += len(e.Before) + len(e.After) + 2*len(e.Path) + 500
		// The file, and the link to it when the edit went through one.
		files[r.realPath(e.Path)] = true
		files[filepath.Join(r.realPath(filepath.Dir(e.Path)), filepath.Base(e.Path))] = true
		e.short = r.short(e.Path)
	}
	for file := range files {
		out.recorded = append(out.recorded, file)
	}
	return out
}

// short is path from the checkout it's in.
func (r *changesReader) short(path string) string {
	for _, root := range r.roots {
		if rel, ok := relTo(path, root); ok {
			return rel
		} else if rel, ok := relTo(r.realPath(path), root); ok {
			return rel
		}
	}
	return path
}

func (r *changesReader) realPath(path string) string {
	real, ok := r.real[path]
	if !ok {
		real = realPath(path)
		r.real[path] = real
	}
	return real
}

// readSessions has the page list the sessions, with what's already been read of
// them, and gives what reads them.
func (f *changesFloat) readSessions(m *Model, ctx context.Context, sources []*changeSource, dirs []string) tea.Cmd {
	had := func(session string) *sessionEdits {
		for _, s := range f.sources {
			if s.session == session && s.edits != nil {
				return s.edits
			}
		}
		for _, e := range m.editsKept {
			if e.session == session {
				return e
			}
		}
		return nil
	}
	// The session the user is on is first, read and listed.
	f.first = f.about
	if t, ok := m.tabInfo(m.focused); ok {
		f.first = cmp.Or(f.first, t.ClaudeSession)
	}
	slices.SortStableFunc(sources, func(a, b *changeSource) int {
		switch f.first {
		case a.session:
			return -1
		case b.session:
			return 1
		}
		return 0
	})
	r := &changesReader{f: f, ctx: ctx, home: m.home, dirs: dirs, real: map[string]string{}}
	for _, s := range sources {
		s.edits = had(s.session)
		r.todo = append(r.todo, sessionToRead{s.session, s.edits})
	}
	f.steady(m, func() { f.sources, f.read, f.reading = sources, 0, true })
	return r.read
}

func (msg changesRead) apply(m *Model) tea.Cmd {
	if msg.ctx.Err() != nil {
		return nil
	}
	f := msg.f
	f.steady(m, func() {
		for _, e := range msg.got {
			s := f.sources[f.read]
			s.edits, s.failed = e, e == nil
			f.read++
		}
	})
	m.keepEdits(f)
	if msg.next == nil {
		f.allRead()
	}
	return msg.next
}

// allRead has the page say how reading went, and list git's part.
func (f *changesFloat) allRead() {
	f.reading, f.recorded = false, map[string]bool{}
	partial, failed := false, 0
	for _, s := range f.sources {
		if s.edits == nil {
			failed++
			continue
		}
		partial = partial || s.edits.partial
		for _, file := range s.edits.recorded {
			f.recorded[file] = true
		}
	}
	f.status = "Claude sessions in open tabs"
	if f.others {
		f.status = "Edits are listed for Claude sessions only"
	}
	if partial {
		f.status += " · some is missing"
	}
	switch {
	case len(f.sources) == 0 && f.others:
		f.unavailable, f.status = true, "Edits are listed for Claude sessions only"
	case len(f.sources) == 0:
		f.unavailable, f.status = true, "There's no Claude session here"
	case failed == len(f.sources):
		f.unavailable, f.status = true, "Can't read the sessions' history · r tries again"
	case failed > 0:
		f.status += fmt.Sprintf(" · %d couldn't be read", failed)
	}
	f.settle()
}

// steady makes a change to what the page lists, and keeps what the user is
// looking at where it is: the highlighted edit, or, when they've scrolled away
// from that, the one whose lines are at the top.
func (f *changesFloat) steady(m *Model, change func()) {
	w, page := f.size(m)
	// head is the line edit key starts on in lines, -1 when it isn't listed.
	head := func(lines []changeLine, key string) int {
		shown := f.shown(m)
		return slices.IndexFunc(lines, func(l changeLine) bool { return l.head && shown[l.entry].key == key })
	}
	lines, pick := f.list(m, w), f.state(m).pick
	picked := head(lines, pick)
	// At the top with nothing opened, they see what's new come in there.
	atTop := f.top == 0 && len(f.shown(m)) > 0 && f.shown(m)[0].key == pick && f.state(m).open != pick
	key, was := pick, picked
	if was < f.top || was >= f.top+page {
		key, was = "", -1
		if f.top > 0 && f.top < len(lines) {
			below := lines[f.top:]
			if i := slices.IndexFunc(below, func(l changeLine) bool { return l.entry >= 0 }); i >= 0 {
				key = f.shown(m)[below[i].entry].key
				was = head(lines, key) // above the top when it's a long patch
			}
		}
	}
	change()
	f.listed = shownList{}
	lines = f.list(m, w)
	if picked < 0 && !f.wheeled && head(lines, pick) >= 0 {
		f.moved = true // the edit to be shown has come
		return
	}
	if was < 0 || f.moved || atTop {
		return
	}
	if now := head(lines, key); now >= 0 {
		f.top = max(f.top+now-was, 0)
	}
}

// keepEdits keeps what f has read for the next page: its own first, then what
// was kept already of sessions that are still open, while there's room.
func (m *Model) keepEdits(f *changesFloat) {
	open := map[string]bool{}
	for _, t := range m.allTabs {
		open[t.ClaudeSession] = true
	}
	var all []*sessionEdits
	for _, s := range f.sources {
		open[s.session] = false // what's kept of it is older, or it can't be read now
		if s.edits != nil {
			all = append(all, s.edits)
		}
	}
	for _, e := range m.editsKept {
		if open[e.session] {
			all = append(all, e)
		}
	}
	room := maxEditsKept
	m.editsKept = slices.DeleteFunc(all, func(e *sessionEdits) bool {
		if e.size > room {
			return true
		}
		room -= e.size
		return false
	})
}
