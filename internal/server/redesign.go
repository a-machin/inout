package server

// What the first start of the redesigned build does once, over the state the
// build before it left.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/work"
)

// redesignMarker is the file whose presence says this build has started here
// before, so what is saved is no longer the old build's.
func redesignMarker() string { return filepath.Join(paths.StateDir(), "redesign.started") }

// keepOldState copies tabs.json and work.json, byte for byte, to
// "<name>.pre-redesign" on the first start, before anything saves them: the
// old build drops the fields it doesn't know, so these are what the user goes back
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

// hardLink is os.Link, for tests to be a filesystem without it.
var hardLink = os.Link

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
	if err := hardLink(tmp.Name(), copyPath); err != nil && !errors.Is(err, os.ErrExist) {
		return writeNew(copyPath, b) // a filesystem with no hard links
	}
	return nil
}

// writeNew writes b to a file at path that isn't there yet, leaving one that
// is. A write that fails takes the file away again.
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(path)
	}
	return err
}

// readOldPosts marks as read the forum posts that are there on the first
// start, when the build before didn't count what the user had read, so all of them
// would show as new. A build that kept a read count or a last tab did, and its
// unread posts stay unread. A forum that can't be read, or a count that can't
// be saved, is logged and left.
func readOldPosts(ws *work.Store) {
	counted := func(p work.Project) bool { return p.ForumSeen != 0 || p.LastTab != "" }
	if slices.ContainsFunc(ws.List(), counted) {
		return
	}
	for _, p := range ws.List() {
		if p.ForumSeen != 0 {
			continue
		}
		forum, err := work.OpenForum(paths.ProjectDir(p.ID))
		var posts []work.Post
		if err == nil {
			posts, err = forum.Read("", "")
		}
		if err == nil && len(posts) > 0 {
			err = ws.SetForumSeen(p.ID, len(posts))
		}
		if err != nil {
			log.Printf("server: couldn't mark the old forum posts of %s as read: %v", p.ID, err)
		}
	}
}
