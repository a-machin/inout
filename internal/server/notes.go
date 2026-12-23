package server

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/AaronMachin/inout/internal/store"
)

// noteChars are what a note id's last four characters are drawn from.
const noteChars = "abcdefghijklmnopqrstuvwxyz0123456789"

// noteSuffix is four random characters of noteChars. Swapped by tests.
var noteSuffix = func() string {
	b := make([]byte, 4)
	rand.Read(b)
	for i := range b {
		b[i] = noteChars[int(b[i])%len(noteChars)]
	}
	return string(b)
}

// registerNotesCalls adds the op that finds a tab's notes.
func (s *Server) registerNotesCalls() {
	s.calls["notes-path"] = func(caller string, _ json.RawMessage) (any, error) {
		if caller == "" {
			return nil, errors.New("notes have to be asked for from an InOut tab")
		}
		return s.notesPath(caller)
	}
}

// notesPath is the full path of tab id's notes file, the floatterm's:
// <repo>/.nvim/fterm/notes/<note id>.md, the repo being the main
// checkout for a worktree. A float's notes are its tab's. The tab is given
// a note id if it has none, and the file is made, headed with the tab's
// name, if it isn't there.
func (s *Server) notesPath(id string) (string, error) {
	if s.tabs.Get(id) == nil {
		return "", errors.New("no such tab")
	}
	id = s.lookTab(id)
	tab := s.tabs.Get(id)
	if tab == nil {
		return "", errors.New("no such tab")
	}
	dir := filepath.Join(s.tabs.repoForNotes(tab.Record), ".nvim", "fterm", "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	noteID := tab.Record.NoteID
	if noteID == "" {
		fresh := newNoteID(dir)
		s.tabs.update(id, func(r *store.TabRecord) bool {
			if r.NoteID != "" {
				return false // another call gave it one meanwhile
			}
			r.NoteID = fresh
			return true
		})
		if tab = s.tabs.Get(id); tab == nil {
			return "", errors.New("no such tab")
		}
		noteID = tab.Record.NoteID
	}
	path := filepath.Join(dir, noteID+".md")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	switch {
	case errors.Is(err, os.ErrExist):
	case err != nil:
		return "", err
	default:
		_, werr := f.WriteString("# " + tab.Record.Name + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return "", werr
		}
	}
	return path, nil
}

// attachNote gives tab id the note noteID, taking it off any other tab in
// the same repo that has it, or with "" leaves the tab with no note (its
// next notes are a new one). Ids are only unique within one repo's notes
// folder, so a tab in another repo keeps its own note of the same id; one
// whose repo isn't known yet loses it, so two tabs never write one note.
// It's all done under one hold of the tabs, so two at once can't leave two
// tabs with one note.
func (ts *Tabs) attachNote(id, noteID string) {
	repo := ""
	if t := ts.Get(id); t != nil {
		repo = ts.repoForNotes(t.Record) // may ask git, so not under ts.mu
	}
	var changed []string
	ts.mu.Lock()
	if e := ts.tabs[id]; e != nil {
		for other, o := range ts.tabs {
			if r := o.tab.Record.Repo; r != "" && repo != "" && r != repo {
				continue
			}
			if other != id && noteID != "" && o.tab.Record.NoteID == noteID {
				o.tab.Record.NoteID = ""
				changed = append(changed, other)
			}
		}
		if e.tab.Record.NoteID != noteID {
			e.tab.Record.NoteID = noteID
			changed = append(changed, id)
		}
	}
	ts.mu.Unlock()
	for _, c := range changed {
		ts.events.push(Event{EventChanged, c})
	}
	if len(changed) > 0 {
		ts.markDirty()
	}
}

// repoForNotes is repoOf for making or giving a note. A tab whose repo is its
// own folder may only be put down as that because git couldn't say, so git is
// asked again, or the note would be left behind once it does.
func (ts *Tabs) repoForNotes(rec store.TabRecord) string {
	if rec.Repo == rec.Cwd {
		rec.Repo = ""
	}
	return ts.repoOf(rec)
}

// newNoteID is a note id, YYYYMMDD-xxxx, whose file isn't in dir yet.
func newNoteID(dir string) string {
	day := time.Now().Format("20060102")
	for {
		id := day + "-" + noteSuffix()
		// Anything but a file that's there will do: one that can't be
		// checked fails when it's made.
		if _, err := os.Lstat(filepath.Join(dir, id+".md")); err != nil {
			return id
		}
	}
}

// repoOf is rec's repo: its git root (the main checkout for a
// worktree), or its folder outside git. It asks git when the tab's repo
// isn't known yet (just after it started).
func (ts *Tabs) repoOf(rec store.TabRecord) string {
	if rec.Repo != "" {
		return rec.Repo
	}
	if root, _ := ts.roots.atOnce(rec.Cwd); root != "" {
		return root
	}
	return rec.Cwd
}
