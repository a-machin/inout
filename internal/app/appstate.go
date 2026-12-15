package app

// This file is what the app window remembers between runs: what is docked
// down the right, and the tabs folded in the bar.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// appState is app.json in the state folder: what was docked down the right,
// help or a plugin's panel (by its id).
type appState struct {
	HelpDocked bool   `json:"helpDocked"`
	Panel      string `json:"panel,omitempty"`
	// NotesSeen is when the notification list was last closed in any
	// window (unix ms).
	NotesSeen int64 `json:"notesSeen,omitempty"`
	// EverythingSeen is when Everything's list last stopped showing (unix
	// ms): what finished after it counts as new. Unset is never.
	EverythingSeen int64 `json:"everythingSeen,omitempty"`
	// Folded is the tabs folded in the bar by the window that saved last,
	// by id.
	Folded []string `json:"folded,omitempty"`
	// Col1Folded is the repo headings folded in column 1, by row id, and
	// ArchivedOpen whether its Archived heading is open.
	Col1Folded   []string `json:"col1Folded,omitempty"`
	ArchivedOpen bool     `json:"archivedOpen,omitempty"`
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
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// rememberDock writes what is docked and what is folded, when the window
// has a state file. A panel remembered from last time and not yet named by
// the plugins stays.
func (m *Model) rememberDock() {
	if m.appStatePath == "" {
		return
	}
	st := appState{HelpDocked: m.dock == dockHelp, Panel: m.dockedPanel(), NotesSeen: m.notesSeen, EverythingSeen: m.everythingSeen, Folded: m.foldedIDs(), Col1Folded: m.col1FoldedIDs(), ArchivedOpen: m.archivedOpen}
	if st.Panel == "" && m.dock == "" {
		st.Panel = m.wantPanel
	}
	if err := saveAppState(m.appStatePath, st); err != nil {
		log.Printf("app: saving %s: %v", m.appStatePath, err)
	}
}
