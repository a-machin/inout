// Package holderbin is the small program that holds a tab (cmd/inout-hold),
// carried inside inout so that there's still one file to install. A holder
// runs for every tab, and as the whole of inout each took 11 MB, most of it
// for packages a holder never uses. The server writes the small one to the
// state folder and tries it once; until that has worked, and in a build
// without one, `inout hold` holds the tab itself.
package holderbin

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/version"
)

//go:embed all:built
var built embed.FS

// FromEnv names the inout a small holder was started for: the one it swaps
// itself for on a reload, and that the program's editor script runs. It isn't
// passed on to the program.
const FromEnv = "INOUT_HOLDER_FROM"

const prefix = "inout-hold-"

// tryLimit is how long the first run may take: macOS looks a new file over
// before it runs, which has taken half a second on a busy Mac.
const tryLimit = 20 * time.Second

// carried is the files of this build, where the small holder is inHere unless
// it was built without one. A variable so tests can put one in.
var carried fs.FS = built

const inHere = "built/inout-hold"

func dir() string { return filepath.Join(paths.StateDir(), "bin") }

// what is what this build carries: a sum of the small holder and its size, or
// "" for none. It's worked out once, as the server asks at each new tab.
var what = sync.OnceValues(readWhat)

func readWhat() (string, int64) {
	f, err := carried.Open(inHere)
	if err != nil {
		return "", 0
	}
	defer f.Close()
	return sum(f)
}

// sum gives what's in r a name, "" when it can't be read, and its size.
func sum(r io.Reader) (string, int64) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", 0
	}
	return hex.EncodeToString(h.Sum(nil)[:8]), n
}

// file is where the small holder with that sum goes. It's named by what is in
// it, so two builds never share one.
func file(sum string) string { return filepath.Join(dir(), prefix+sum) }

// Path is this build's small holder, or "" when it isn't there to be used:
// this build has none, or it hasn't been written and tried yet.
func Path() string {
	name, size := what()
	if name == "" {
		return ""
	}
	p := file(name)
	if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return ""
	}
	return p
}

// Install writes this build's small holder, tries it, and only then gives it
// the name Path looks for. The ones other builds left are deleted: a holder
// still running from one keeps its file until it ends. It does nothing in a
// build without one.
func Install(ctx context.Context) error {
	name, _ := what()
	if name == "" {
		return nil
	}
	if err := os.MkdirAll(dir(), 0o700); err != nil {
		return err
	}
	p := file(name)
	if !holds(p, name) {
		if err := write(ctx, p); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(dir())
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) && e.Name() != filepath.Base(p) {
			err = errors.Join(err, os.Remove(filepath.Join(dir(), e.Name())))
		}
	}
	return err
}

// holds is whether the file at p is there, whole.
func holds(p, name string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	is, _ := sum(f)
	return is == name
}

// write puts the small holder at p by way of another name, under which it's
// tried first.
func write(ctx context.Context, p string) error {
	from, err := carried.Open(inHere)
	if err != nil {
		return err
	}
	defer from.Close()
	f, err := os.CreateTemp(dir(), prefix+"new-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // gone already once it's in place
	_, err = io.Copy(f, from)
	if err := errors.Join(err, f.Chmod(0o700), f.Close()); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, tryLimit)
	defer cancel()
	out, err := exec.CommandContext(ctx, tmp, "version").CombinedOutput()
	if said := strings.TrimSpace(string(out)); err != nil || said != version.Version {
		return fmt.Errorf("the small holder doesn't run: it said %q (%v), not %q", said, err, version.Version)
	}
	return os.Rename(tmp, p)
}
