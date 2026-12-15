package server

// This file is the project's notes, a space of the notes plugin that belongs
// to the project: its editor is a space tab of one of the project's tabs like
// any other, but there's never more than one for a project, whichever tab
// it's asked for of. Two would write the same file.

import (
	"errors"
	"time"

	"github.com/AaronMachin/inout/internal/store"
)

// projectNotesSpace is the Space of a tab with a project's notes open.
const projectNotesSpace = "notes/notes.project"

// notesEndWait is how long a notes editor that was asked to end has. It's
// more than its holder gives it before killing it.
const notesEndWait = 5 * time.Second

// notesDrawWait is how long one that has just started has to take the
// screen over before it's asked to end: until then it may not listen for that,
// and would go with what was typed at it.
const notesDrawWait = 2 * time.Second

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
		case <-time.After(time.Until(until)):
			return nil, errors.New("the notes are still closing")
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
// finds the right project's.
func (ts *Tabs) moveWithNotes(id, project string) []string {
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
		ts.endNotes(e)
	}
	return ts.MoveToProject(id, project)
}

// endNotes closes notes tab e and waits for its editor to have ended.
func (ts *Tabs) endNotes(e *entry) {
	tm := e.tab.Term
	for until := time.Now().Add(notesDrawWait); !tm.Modes().AltScreen && time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
		select {
		case <-e.done:
			return
		default:
		}
	}
	ts.Close(e.tab.Record.ID)
	select {
	case <-e.done:
	case <-time.After(notesEndWait):
	}
}
