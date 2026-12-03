package app

// This file is what the app window remembers between runs: for now, only
// whether help is docked down the right.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// appState is app.json in the state folder.
type appState struct {
	HelpDocked bool `json:"helpDocked"`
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

// rememberHelpDock writes whether help is docked, when the window has a
// state file.
func (m *Model) rememberHelpDock() {
	if m.appStatePath == "" {
		return
	}
	if err := saveAppState(m.appStatePath, appState{HelpDocked: m.helpDocked}); err != nil {
		log.Printf("app: saving %s: %v", m.appStatePath, err)
	}
}
