package app

// This file is what the app window remembers between runs: what's folded in
// columns 1 and 2, and when the notification list was last closed.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// appState is app.json in the state folder. Nothing docks, and a plugin's
// panel is a float and isn't remembered.
type appState struct {
	// NotesSeen is the floor: notifications up to this are read, in any
	// window (unix ms).
	NotesSeen int64 `json:"notesSeen,omitempty"`
	// NotesVisited is when each session was last visited, by tab id, so its
	// notifications count as read (unix ms).
	NotesVisited map[string]int64 `json:"notesVisited,omitempty"`
	// NotesShown is when the list last showed entries with no session.
	NotesShown int64 `json:"notesShown,omitempty"`
	// EverythingSeen is when Everything's list last stopped showing (unix
	// ms): what finished after it counts as new. Unset is never.
	EverythingSeen int64 `json:"everythingSeen,omitempty"`
	// Col1Folded is the repo headings folded in column 1, by row id, and
	// ArchivedOpen whether its Archived heading is open.
	Col1Folded   []string `json:"col1Folded,omitempty"`
	ArchivedOpen bool     `json:"archivedOpen,omitempty"`
	// Col2Folded is the headings folded in column 2, by foldKey.
	Col2Folded []string `json:"col2Folded,omitempty"`
	// ByStage is whether column 2 groups sessions by stage (bays.go).
	ByStage bool `json:"byStage,omitempty"`
	// Recent is the sessions last visited, by tab id, newest first.
	Recent []string `json:"recent,omitempty"`
	// LastDark and LastLight are the last dark theme and the last light one
	// that showed, by id, which "Toggle light and dark" goes between.
	LastDark  string `json:"lastDark,omitempty"`
	LastLight string `json:"lastLight,omitempty"`
}

// loadAppState reads the state at path. A missing file is the defaults; one
// that's broken or won't read is logged and is the defaults too.
func loadAppState(path string) appState {
	if path == "" {
		return appState{}
	}
	s, _, err := readAppState(path)
	if err != nil {
		log.Printf("app: reading %s: %v", path, err)
	}
	return s
}

// readAppState reads the state at path. whole is false when there's nothing
// there to keep: no file, or one that isn't valid. err is why a file that may
// well be good couldn't be read.
func readAppState(path string) (s appState, whole bool, err error) {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s, false, nil
	case err != nil:
		return s, false, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		log.Printf("app: %s isn't valid: %v", path, err)
		return appState{}, false, nil
	}
	return s, true, nil
}

// saveAppState writes s to path: to a file beside it first, then renamed
// over it, so a crash never leaves half a file.
func saveAppState(path string, s appState) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// A name of its own: another window may be saving at the same moment.
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(append(data, '\n'))
	if err = errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// remembered is all the window would have in app.json: a copy.
func (m *Model) remembered() appState {
	return appState{NotesSeen: m.reads.Seen, NotesVisited: maps.Clone(m.reads.Visited), NotesShown: m.reads.Shown,
		EverythingSeen: m.everythingSeen, Col1Folded: slices.Sorted(maps.Keys(m.col1Folded)), ArchivedOpen: m.archivedOpen,
		Col2Folded: slices.Sorted(maps.Keys(m.shell.list.folded)), ByStage: m.shell.list.bays.on,
		Recent: slices.Clone(m.recent), LastDark: m.look.last.dark, LastLight: m.look.last.light}
}

// save has w saved, with all the window remembers in case the file has gone.
func (m *Model) save(w toSave) {
	if m.appStatePath == "" || m.showsOnly != "" {
		return
	}
	w.all = m.remembered()
	m.saver.ask(w)
}
