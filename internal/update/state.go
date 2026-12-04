package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// State is what the updater remembers between runs, kept in update.json in
// the state folder: when it last checked, the newest release it saw, and the
// last release that failed to build or pass its checks, with why. Announce
// is a release the server swapped itself for, set just before the swap, for
// the new server to toast once and clear.
type State struct {
	LastCheck time.Time `json:"lastCheck"`
	Newest    string    `json:"newest,omitempty"`
	Failed    string    `json:"failed,omitempty"`
	FailedErr string    `json:"failedErr,omitempty"`
	Announce  string    `json:"announce,omitempty"`
}

// LoadState reads the state file. A missing or broken one is a zero State.
func LoadState(path string) State {
	var s State
	b, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return State{}
	}
	return s
}

// Save writes the state file through a temp file and a rename, so a crash
// part-way leaves the old one rather than half a file.
func (s State) Save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
