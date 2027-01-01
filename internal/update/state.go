package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// State is what the updater remembers between runs, kept in update.json in
// the state folder: when it last checked, the newest release it saw, and the
// last release that failed its checks, with why. Announce
// is a release the server swapped itself for, set just before the swap, for
// the new server to toast once and clear.
type State struct {
	LastCheck time.Time `json:"lastCheck"`
	Newest    string    `json:"newest,omitempty"`
	Failed    string    `json:"failed,omitempty"`
	FailedErr string    `json:"failedErr,omitempty"`
	Announce  string    `json:"announce,omitempty"`
	// NotNow is the release the user has said "not now" to, and NotNowAt when.
	NotNow   string    `json:"notNow,omitempty"`
	NotNowAt time.Time `json:"notNowAt,omitzero"`
}

// notNowFor is how long "not now" is the answer for the same release.
const notNowFor = 7 * 24 * time.Hour

// MayAsk reports whether the user can be asked about release tag at now: they
// haven't said "not now" to it in the last week.
func (s State) MayAsk(tag string, now time.Time) bool {
	return s.NotNow != tag || !now.Before(s.NotNowAt.Add(notNowFor))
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

// Edit changes the state file in place: it reads it, lets change alter it
// and writes it back, holding a lock on a file beside it the whole time, so
// two writers (the updater and a server clearing Announce, say) never write
// over each other's change. The lock is only held for the read and write,
// unlike update.lock, which is held for a whole update.
func Edit(path string, change func(*State)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	s := LoadState(path)
	change(&s)
	return s.Save(path)
}

// ClearAnnounce clears Announce if it is still tag, so a release is
// announced once.
func ClearAnnounce(path, tag string) error {
	return Edit(path, func(s *State) {
		if s.Announce == tag {
			s.Announce = ""
		}
	})
}
