package update

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Install puts newBin at dest, keeping what was there as dest.old. dest is
// never written in place: macOS kills a process whose signed binary is
// overwritten, and Linux won't open a running binary for writing. So the new
// binary is copied to a temp file in dest's folder and renamed over dest,
// and the old file lives on as dest.old through a hard link.
//
// A dest that is a link (say to a checkout's bin/inout) is refused, since
// replacing it would quietly stop using whatever it points at.
func Install(newBin, dest string) error {
	info, err := os.Lstat(dest)
	switch {
	case err == nil && info.Mode()&fs.ModeSymlink != 0:
		target, _ := os.Readlink(dest)
		return fmt.Errorf("%s is a link to %s, so it isn't replaced", dest, target)
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
	case err != nil:
		return err
	}

	// The copy comes first, so a copy that fails leaves the previous
	// dest.old where it was and Undo still has something to go back to.
	tmp, err := copyBeside(newBin, dest)
	if err != nil {
		return err
	}
	if info != nil {
		old := dest + ".old"
		if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			os.Remove(tmp)
			return err
		}
		if err := os.Link(dest, old); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("couldn't keep the current build as %s: %w", old, err)
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// copyBeside copies src to a new executable temp file in dest's folder, so
// a rename can put it in place.
func copyBeside(src, dest string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".new-*")
	if err != nil {
		return "", err
	}
	tmp := out.Name()
	fail := func(err error) (string, error) {
		out.Close()
		os.Remove(tmp)
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		return fail(err)
	}
	if err := out.Chmod(0o755); err != nil {
		return fail(err)
	}
	if err := out.Sync(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// Undo puts dest.old back in dest's place, and records undone (the release
// being taken off) as failed in the state file at statePath. Without that,
// the next check would see the same newer release and install it again. Run
// then skips it, as it does a release that failed its checks, until there's a
// newer one or the update is forced. An empty undone or statePath records
// nothing.
//
// A dest.old that is the same file as dest (an Install that failed after
// the hard link was made) isn't a previous build: renaming it over dest
// would do nothing, so it's removed instead.
func Undo(dest, statePath, undone string) error {
	if statePath != "" {
		// The server's updater may be mid-build: wait for neither, say so.
		unlock, err := lock(filepath.Join(filepath.Dir(statePath), "update.lock"))
		if err != nil {
			return err
		}
		defer unlock()
	}
	none := errors.New("there's no previous build to go back to")
	old := dest + ".old"
	oldInfo, err := os.Lstat(old)
	if errors.Is(err, fs.ErrNotExist) {
		return none
	}
	if err != nil {
		return err
	}
	if destInfo, err := os.Lstat(dest); err == nil && os.SameFile(oldInfo, destInfo) {
		if err := os.Remove(old); err != nil {
			return err
		}
		return none
	}
	if err := os.Rename(old, dest); err != nil {
		return err
	}
	if undone == "" || statePath == "" {
		return nil
	}
	return Edit(statePath, func(st *State) {
		st.Failed, st.FailedErr = undone, "undone by hand"
		if st.Announce == undone {
			st.Announce = ""
		}
	})
}
