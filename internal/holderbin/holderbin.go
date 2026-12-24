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
	"sync/atomic"
	"syscall"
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

// what is a sum of the small holder this build carries, or "" for none.
// It's worked out once.
var what = sync.OnceValue(readWhat)

func readWhat() string {
	f, err := carried.Open(inHere)
	if err != nil {
		return ""
	}
	defer f.Close()
	return sum(f)
}

// sum gives what's in r a name, "" when it can't be read.
func sum(r io.Reader) string {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// file is where the small holder with that sum goes. It's named by what is in
// it, so two builds never share one.
func file(sum string) string { return filepath.Join(dir(), prefix+sum) }

// installed is the file Install found or made good in this process, "" until
// then: its name alone doesn't say a power cut left it whole.
var installed atomic.Pointer[string]

// Installed is this build's small holder once Install has checked it, or "".
func Installed() string {
	if p := installed.Load(); p != nil {
		return *p
	}
	return ""
}

// Usable is this build's small holder for a process that hasn't installed it,
// or "" when it isn't there, whole. It isn't tried here, which can take
// seconds on a busy Mac: a file only gets its name once it has run.
func Usable() string {
	name := what()
	if name == "" || !holds(file(name), name) {
		return ""
	}
	return file(name)
}

// Discard has nothing use the small holder at p again until the server next
// starts. Holders running from it aren't affected.
func Discard(p string) {
	installed.Store(nil)
	os.Remove(p)
}

// Install puts this build's small holder in place, unless it's there and
// whole, and has Installed give it. The ones other builds left are deleted: a
// holder still running from one keeps its file until it ends. It does nothing
// in a build without one.
func Install() error {
	name := what()
	if name == "" {
		return nil
	}
	if err := os.MkdirAll(dir(), 0o700); err != nil {
		return err
	}
	p := file(name)
	if Installed() != p && !holds(p, name) {
		if err := write(p); err != nil {
			return err
		}
	}
	installed.Store(&p)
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

// InPlace is whether Install has nothing to write, so takes no time: the file
// is there and whole, or this build has none. Install doesn't read it again.
func InPlace() bool {
	name := what()
	if name == "" {
		return true
	}
	p := file(name)
	if !holds(p, name) {
		installed.Store(nil)
		return false
	}
	installed.Store(&p)
	return true
}

// Try runs the small holder at p and has it say which build it is, which has
// to be this one.
func Try(p string) error {
	done := make(chan error, 1)
	go func() { done <- try(p) }()
	select {
	case err := <-done:
		return err
	case <-time.After(tryLimit): // macOS can freeze a start, which no context ends
		return fmt.Errorf("the small holder didn't answer in %v", tryLimit)
	}
}

func try(p string) error {
	ctx, cancel := context.WithTimeout(context.Background(), tryLimit)
	defer cancel()
	var out []byte
	var err error
	// Linux won't run a file that's open for writing, as it is for a moment in
	// another program this process was starting when the file was written.
	for range 20 {
		if out, err = exec.CommandContext(ctx, p, "version").CombinedOutput(); !errors.Is(err, syscall.ETXTBSY) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if said := strings.TrimSpace(string(out)); err != nil || said != version.Version {
		return fmt.Errorf("the small holder doesn't run: it said %q (%v), not %q", said, err, version.Version)
	}
	return nil
}

// holds is whether the file at p is there, whole.
func holds(p, name string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	return sum(f) == name
}

// write puts the small holder at p by way of another name, under which it's
// tried first.
func write(p string) error {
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
	if err := errors.Join(err, f.Chmod(0o700), f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := Try(tmp); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
