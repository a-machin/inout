package app

// This file saves what the window remembers without holding it up. Going to
// another tab asks for two saves, each of which reads app.json, writes a new
// file and renames it. That can take longer than all the rest of the switch,
// and nothing is drawn until it's done. So what's to be saved is kept, and one
// save a moment later writes everything asked for by then.

import (
	"cmp"
	"log"
	"maps"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
)

// saveAfter is how long the first thing asked for waits: long enough for the
// new tab to be drawn, and for the next switches to be in the same save. It's
// also the most that is lost if the window is killed.
const saveAfter = 300 * time.Millisecond

// stateSaver writes to app.json for one window.
type stateSaver struct {
	path string // "" saves nothing
	// after is saveAfter for the real program. With none each save is made at
	// once, so a test finds it in the file.
	after time.Duration
	read  func(string) (appState, bool, error) // readAppState, or a test's
	write func(string, appState) error         // saveAppState, or a test's

	// held is while the window starts: what's asked for then waits for the next
	// save, which may be as it closes.
	held bool

	mu    sync.Mutex  // for want and timer
	want  *toSave     // what no save has taken yet, nil for nothing
	timer *time.Timer // the save on its way, nil for none

	saving sync.Mutex // one save at a time, each taking what's wanted by then
}

// toSave is what to change in app.json, each nil or 0 to leave it as it is.
// All of it is the save's own: the window goes on changing what it came from.
type toSave struct {
	reads  *noteReads
	now    time.Time          // when reads was, and
	tabs   []protocol.TabInfo // the tabs then, to prune it by
	recent []string
	// recentOld is that recent is from a save that failed, so what another
	// window has visited since goes before it.
	recentOld bool
	// folds is the headings folded or unfolded here, by row id, and archived
	// the Archived one. Only those: another window may have changed the rest
	// since this one started.
	folds    map[string]bool
	archived *bool
	// folds2 is column 2's, by foldKey, the same way.
	folds2 map[string]bool
	// byStage is whether column 2 groups sessions by stage.
	byStage *bool

	everythingSeen int64

	lastDark, lastLight string // the last themes that showed, "" for no change

	// all is everything the window remembers, for when there's no file, or a
	// broken one: writing only the changes would lose the rest.
	all appState
}

// under is w with what isn't in it from older, asked for before it.
func (w toSave) under(older *toSave) *toSave {
	if older == nil {
		return &w
	}
	if w.reads == nil {
		w.reads, w.now, w.tabs = older.reads, older.now, older.tabs
	}
	if w.recent == nil {
		w.recent, w.recentOld = older.recent, older.recentOld
	}
	w.folds, w.folds2 = foldsUnder(w.folds, older.folds), foldsUnder(w.folds2, older.folds2)
	if w.archived == nil {
		w.archived = older.archived
	}
	if w.byStage == nil {
		w.byStage = older.byStage
	}
	w.everythingSeen = max(w.everythingSeen, older.everythingSeen)
	w.lastDark, w.lastLight = cmp.Or(w.lastDark, older.lastDark), cmp.Or(w.lastLight, older.lastLight)
	return &w
}

// foldsUnder is folds with what isn't in it from older.
func foldsUnder(folds, older map[string]bool) map[string]bool {
	if older == nil {
		return folds
	}
	out := maps.Clone(older)
	maps.Copy(out, folds)
	return out
}

// foldsOn is the ids a file has folded with folds' changes made, in order.
func foldsOn(ids []string, folds map[string]bool) []string {
	for id, folded := range folds {
		ids = slices.DeleteFunc(ids, func(x string) bool { return x == id })
		if folded {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// on makes w's changes to st, what the file has.
func (w *toSave) on(st *appState) {
	if w.reads != nil {
		reads := mergeReads(noteReads{Seen: st.NotesSeen, Visited: st.NotesVisited, Shown: st.NotesShown}, *w.reads)
		reads.prune(w.now, w.tabs)
		st.NotesSeen, st.NotesVisited, st.NotesShown = reads.Seen, reads.Visited, reads.Shown
	}
	if w.recent != nil {
		if w.recentOld {
			// This window began with the file's list, so what it hasn't got
			// was visited in another since.
			since := slices.DeleteFunc(slices.Clone(st.Recent), func(id string) bool { return slices.Contains(w.recent, id) })
			st.Recent = mergeRecent(since, w.recent)
		} else {
			st.Recent = mergeRecent(w.recent, st.Recent)
		}
	}
	st.Col1Folded, st.Col2Folded = foldsOn(st.Col1Folded, w.folds), foldsOn(st.Col2Folded, w.folds2)
	if w.archived != nil {
		st.ArchivedOpen = *w.archived
	}
	if w.byStage != nil {
		st.ByStage = *w.byStage
	}
	st.EverythingSeen = max(st.EverythingSeen, w.everythingSeen)
	st.LastDark, st.LastLight = cmp.Or(w.lastDark, st.LastDark), cmp.Or(w.lastLight, st.LastLight)
}

// ask has w saved, soon.
func (s *stateSaver) ask(w toSave) {
	if s.path == "" {
		return
	}
	s.mu.Lock()
	s.want = w.under(s.want)
	if s.held {
		s.mu.Unlock()
		return
	}
	if s.after > 0 {
		if s.timer == nil {
			s.timer = time.AfterFunc(s.after, s.save)
		}
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.save()
}

// save writes what's wanted now, if anything is, and returns once it and any
// save before it are done.
func (s *stateSaver) save() {
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	w := s.want
	s.want = nil
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
	if w == nil {
		return
	}
	st, whole, err := s.read(s.path) // what another window has saved since is kept
	if err == nil {
		if !whole {
			st = w.all
		}
		w.on(&st)
		err = s.write(s.path, st)
	}
	if err != nil {
		log.Printf("app: saving %s, to be tried again with the next: %v", s.path, err)
		// Not the folds: by then another window may have changed the same
		// heading, and nothing says which was later. Of the times, the later
		// is always kept, and the sessions visited go after any since.
		w.folds, w.archived, w.byStage, w.recentOld = nil, nil, nil, true
		s.mu.Lock()
		if s.want == nil {
			s.want = w
		} else {
			s.want = s.want.under(w)
		}
		s.mu.Unlock()
	}
}

// onHangup saves what's waiting, and calls also, when the terminal's window is
// closed, which ends the program where it is: Left never runs.
func (s *stateSaver) onHangup(also func()) {
	hung := make(chan os.Signal, 1)
	signal.Notify(hung, syscall.SIGHUP)
	go func() {
		<-hung
		s.save()
		also()
		perflog.Stop()
		signal.Reset(syscall.SIGHUP)
		_ = syscall.Kill(os.Getpid(), syscall.SIGHUP) // it ends as it would have
	}()
}
