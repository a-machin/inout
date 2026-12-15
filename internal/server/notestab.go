package server

// This file is the project's notes, a space of the notes plugin that belongs
// to the project: its editor is a space tab of one of the project's tabs like
// any other, but there's never more than one for a project, whichever tab
// it's asked for of. Two would write the same file.

import (
	"errors"
	"log"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/store"
)

// notesSpaceID is the notes plugin's space with a project's notes in it, and
// projectNotesSpace the Space of a tab that has them open.
const (
	notesSpaceID      = "notes.project"
	projectNotesSpace = "notes/" + notesSpaceID
)

// notesEndWait is how long a notes editor that was asked to end has. It's
// more than its holder gives it before killing it.
const notesEndWait = 5 * time.Second

// notesDrawWait is how long one that has just started has to take the
// screen over before it's asked to end: until then it may not listen for that,
// and would go with what was typed at it.
const notesDrawWait = 2 * time.Second

// errNotesOwner is why a project's notes don't open in a tab that moved to
// another project while they waited to, or is closing.
var errNotesOwner = errors.New("that tab is closing or has moved to another project, so the notes didn't open in it")

// errNotesStay is why a tab isn't moved when its notes can't be closed: their
// editor has the file of the project it would leave.
var errNotesStay = errors.New("the tab hasn't moved, as its notes haven't closed: try again in a moment")

// notesFor takes notesMu and gives the tab with the notes of owner's project
// open, or nil when they're to be opened in owner. unlock lets notesMu go, and
// is never nil.
func (ts *Tabs) notesFor(owner string) (tab *Tab, unlock func(), err error) {
	project, ok := ts.notesOwner(owner)
	ts.notesMu.Lock()
	unlock = ts.notesMu.Unlock
	if ok {
		if tab, err = ts.projectNotes(project); tab != nil || err != nil {
			return tab, unlock, err
		}
	}
	// It may have gone or moved while that waited.
	if now, still := ts.notesOwner(owner); !ok || !still || now != project {
		return nil, unlock, errNotesOwner
	}
	return nil, unlock, nil
}

// notesOwner is the project of tab owner, if notes can open in it: it's a tab
// in its own right and isn't closing (one being reloaded isn't).
func (ts *Tabs) notesOwner(owner string) (project string, ok bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[owner]
	if e == nil || e.tab.Record.FloatOf != "" || e.hungUp && (e.restart == nil || e.restart.closed) {
		return "", false
	}
	return e.tab.Record.ProjectID, true
}

// leaveLocked takes e, told to close, out of the list windows are sent if
// it's a project's notes: a window then keeps what A types for the next
// editor, where keys sent to this one as it ends would be lost. One that
// hasn't ended after notesEndWait is listed and used as before. ts.mu must be
// held.
func (ts *Tabs) leaveLocked(e *entry) {
	if e.tab.Record.Space != projectNotesSpace || e.leaving {
		return
	}
	e.leaving = true
	id := e.tab.Record.ID
	ts.events.push(Event{EventClosing, id})
	time.AfterFunc(notesEndWait, func() {
		ts.mu.Lock()
		still := ts.tabs[id] == e && !ts.closed
		if still {
			e.leaving, e.hungUp, e.stuck = false, false, true
		}
		ts.mu.Unlock()
		if still {
			log.Printf("server: the notes in tab %s were told to close and haven't, so they're listed again", id)
			ts.events.push(Event{EventClosing, id})
		}
	})
}

// forWindows is Listed without the notes that are closing.
func (ts *Tabs) forWindows() []*Tab {
	ts.mu.Lock()
	leaving := map[string]bool{}
	for id, e := range ts.tabs {
		leaving[id] = e.leaving
	}
	ts.mu.Unlock()
	return slices.DeleteFunc(ts.Listed(), func(tab *Tab) bool { return leaving[tab.Record.ID] })
}

// projectNotes is the tab with the notes of project open, or nil. One that's
// on its way out is waited for, so that the next editor reads what it saved.
// ts.notesMu must be held.
func (ts *Tabs) projectNotes(project string) (*Tab, error) {
	for until := time.Now().Add(notesEndWait); ; {
		there, ending, err := ts.lookForNotes(project)
		if there != nil || err != nil || ending == nil {
			return there, err
		}
		select {
		case <-ending:
		case <-time.After(100 * time.Millisecond): // it may be given up on (see leaveLocked)
			if time.Now().After(until) {
				return nil, errors.New("the notes are still closing")
			}
		}
	}
}

// lookForNotes is the tab with the notes of project open, or when one is
// ending what's closed once it has.
func (ts *Tabs) lookForNotes(project string) (there *Tab, ending chan struct{}, err error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, e := range ts.tabs {
		if e.tab.Record.Space != projectNotesSpace {
			continue
		}
		of, listed := ts.projectOfLocked(e.tab.Record.FloatOf)
		switch {
		case !listed && e.stuck:
			// Its tab has gone and it can't be ended: the notes open without it.
		case !listed || e.hungUp && of == project:
			ending = e.done // with its owner gone it's about to be told to end, and may be this project's
		case of == project:
			tab := e.tab
			return &tab, nil, nil
		}
	}
	for _, r := range ts.pending {
		if of, _ := ts.projectOfLocked(r.FloatOf); r.Space == projectNotesSpace && of == project {
			return nil, nil, errors.New("the notes are still being brought back")
		}
	}
	for _, r := range ts.heldAside {
		if of, _ := ts.projectOfLocked(r.FloatOf); r.Space == projectNotesSpace && of == project {
			return nil, nil, errors.New("the notes are open but can't be reached")
		}
	}
	return nil, ending, nil
}

// projectOfLocked is the project of tab id, listed or not yet. ts.mu must be
// held.
func (ts *Tabs) projectOfLocked(id string) (project string, listed bool) {
	if e := ts.tabs[id]; e != nil {
		return e.tab.Record.ProjectID, true
	}
	if r, ok := ts.pending[id]; ok {
		return r.ProjectID, true
	}
	r, ok := ts.heldAside[id]
	return r.ProjectID, ok
}

// moveWithNotes is MoveToProject for a tab that may have its project's notes
// open, or have tabs under it that do. Their editor has the old project's
// file, so it's closed first, while it can still ask which project it's in,
// and has saved what A typed by the time the tabs move. The notes' next open
// finds the right project's. When it can't be closed nothing is moved.
func (ts *Tabs) moveWithNotes(id, project string) ([]string, error) {
	ts.notesMu.Lock() // none are opened in between
	defer ts.notesMu.Unlock()
	ts.mu.Lock()
	records := make([]store.TabRecord, 0, len(ts.tabs))
	for _, e := range ts.tabs {
		records = append(records, e.tab.Record)
	}
	moving := family(records, id)
	var notes []*entry
	for _, e := range ts.tabs {
		r := e.tab.Record
		if of, _ := ts.projectOfLocked(r.FloatOf); r.Space == projectNotesSpace && moving[r.FloatOf] && of != project {
			notes = append(notes, e)
		}
	}
	ts.mu.Unlock()
	for _, e := range notes {
		if !ts.endNotes(e) {
			return nil, errNotesStay
		}
	}
	return ts.MoveToProject(id, project), nil
}

// endNotes closes notes tab e, waits for its editor to end and reports
// whether it has.
func (ts *Tabs) endNotes(e *entry) bool {
	tm := e.tab.Term
	for until := time.Now().Add(notesDrawWait); !tm.Modes().AltScreen && time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
		select {
		case <-e.done:
			return true
		default:
		}
	}
	ts.Close(e.tab.Record.ID)
	select {
	case <-e.done:
		return true
	case <-time.After(notesEndWait):
		return false
	}
}
