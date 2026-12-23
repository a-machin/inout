package app

// This file is what the app window remembers between runs: what's folded in
// column 1, and when the notification list was last closed.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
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
	// Recent is the sessions last visited, by tab id, newest first.
	Recent []string `json:"recent,omitempty"`
	// LastDark and LastLight are the last dark theme and the last light one
	// that showed, by id, which "Toggle light and dark" goes between.
	LastDark  string `json:"lastDark,omitempty"`
	LastLight string `json:"lastLight,omitempty"`
}

// loadAppState reads the state at path. A missing file is the defaults; a
// broken one is logged and is the defaults too.
func loadAppState(path string) appState {
	var s appState
	if path == "" {
		return s
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("app: reading %s: %v", path, err)
		}
		return s
	}
	if err := json.Unmarshal(data, &s); err != nil {
		log.Printf("app: %s isn't valid: %v", path, err)
		return appState{}
	}
	return s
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

// rememberState writes what is folded and when the notification list was last
// closed, when the window has a state file.
func (m *Model) rememberState() {
	if m.appStatePath == "" {
		return
	}
	// Another window may have saved since this one loaded: merge, don't
	// overwrite, so neither loses a visit.
	disk := loadAppState(m.appStatePath)
	mine := m.reads
	reads := mergeReads(noteReads{Seen: disk.NotesSeen, Visited: disk.NotesVisited, Shown: disk.NotesShown}, mine)
	reads.prune(m.now(), m.everyTab())
	st := appState{NotesSeen: reads.Seen, NotesVisited: reads.Visited, NotesShown: reads.Shown,
		EverythingSeen: m.everythingSeen, Col1Folded: m.col1FoldedIDs(), ArchivedOpen: m.archivedOpen,
		Recent: mergeRecent(m.recent, disk.Recent), LastDark: disk.LastDark, LastLight: disk.LastLight}
	if err := saveAppState(m.appStatePath, st); err != nil {
		log.Printf("app: saving %s: %v", m.appStatePath, err)
	}
}
