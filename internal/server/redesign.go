package server

// What the first start of the redesigned build does once, over the state the
// build before it left.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/AaronMachin/inout/internal/paths"
)

// redesignMarker is the file whose presence says this build has started here
// before, so what is saved is no longer the old build's.
func redesignMarker() string { return filepath.Join(paths.StateDir(), "redesign.started") }

// keepOldState copies tabs.json and work.json, byte for byte, to
// "<name>.pre-redesign" on the first start, before anything saves them: the
// old build drops the fields it doesn't know, so these are what Ash goes back
// with. A copy that exists is never replaced. first says this is that start.
func keepOldState() (first bool, err error) {
	if _, err := os.Stat(redesignMarker()); err == nil {
		return false, nil
	}
	for _, path := range []string{paths.Tabs(), paths.ProjectsFile()} {
		if err := keepCopy(path, path+".pre-redesign"); err != nil {
			return false, fmt.Errorf("keeping a copy of %s: %w", path, err)
		}
	}
	return true, nil
}

// keepCopy copies the file at path to copyPath, whole or not at all. A path
// with no file, or a copy already there, is left alone.
func keepCopy(path, copyPath string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(copyPath), ".copy-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	// A link, unlike a rename, fails rather than replace.
	if err := os.Link(tmp.Name(), copyPath); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}
