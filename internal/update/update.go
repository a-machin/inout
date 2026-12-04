// Package update is the updater's steps: deciding whether a build may update
// itself, fetching tags into InOut's own clone, picking the newest release,
// building and checking it, and installing it beside the old one. Swapping
// the server for the new build is the caller's job.
package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"
)

// LinuxSafe turns updates on for Linux. It was false until a new build kept
// every tab there; it does now, so Linux follows the same rules as macOS.
var LinuxSafe = true

var releaseRe = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// Eligible says whether the running build may update itself, and if not, why
// not in a sentence A can read. ver and source are the build's version.Version
// and version.Source, stateDir is InOut's state folder, exe the running
// binary and home the home folder.
func Eligible(goos, ver, source, stateDir, exe, home string) (bool, string) {
	if goos == "linux" && !LinuxSafe {
		return false, "Updates on Linux are off until tabs survive a new build"
	}
	if !releaseRe.MatchString(ver) {
		if source == "" {
			return false, fmt.Sprintf("this is a build of %s, not a release", ver)
		}
		return false, fmt.Sprintf("this is a build of %s from %s, not a release", ver, source)
	}
	clone := filepath.Join(stateDir, "source")
	if source == "" {
		return false, fmt.Sprintf("this build doesn't say where it was built from, so it isn't one from InOut's own clone at %s", clone)
	}
	if resolve(source) != resolve(clone) {
		return false, fmt.Sprintf("this build comes from %s, not InOut's own clone at %s", source, clone)
	}
	if _, err := os.Stat(filepath.Join(clone, ".git")); err != nil {
		return false, fmt.Sprintf("%s isn't a git checkout", clone)
	}
	want := filepath.Join(home, ".local", "bin", "inout")
	if !sameExe(exe, want) {
		return false, fmt.Sprintf("it's running from %s, not %s", exe, want)
	}
	return true, ""
}

// resolve follows links in p, so a build that recorded its clone's path with
// a link in it (say /home pointing at /var/home) still matches. A path that
// can't be resolved is compared as its cleaned self.
func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// sameExe says whether exe, followed through any links, is the file at want.
// Only want's folder is resolved: if want is itself a link to a checkout,
// that checkout's binary isn't the installed one.
func sameExe(exe, want string) bool {
	got, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return false
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(want))
	if err != nil {
		return false
	}
	return got == filepath.Join(dir, filepath.Base(want))
}

func parse(v string) ([3]int, bool) {
	m := releaseRe.FindStringSubmatch(v)
	if m == nil {
		return [3]int{}, false
	}
	var n [3]int
	for i := range n {
		x, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, false
		}
		n[i] = x
	}
	return n, true
}

// Newer says whether a is a release newer than b. Any release is newer than
// something that isn't one.
func Newer(a, b string) bool {
	na, ok := parse(a)
	if !ok {
		return false
	}
	nb, ok := parse(b)
	if !ok {
		return true
	}
	for i := range na {
		if na[i] != nb[i] {
			return na[i] > nb[i]
		}
	}
	return false
}

// Newest is the newest release among tags, or "" when none is a release.
func Newest(tags []string) string {
	best := ""
	for _, t := range tags {
		if _, ok := parse(t); ok && (best == "" || Newer(t, best)) {
			best = t
		}
	}
	return best
}

// Result is what Run did. Failed says the release in To didn't build or
// failed its checks (and is recorded as failed in the state file), as
// opposed to something wrong on this machine, like no network.
type Result struct {
	From, To  string
	Installed bool
	Failed    bool
	Note      string
}

// Options are Run's inputs: the clone, where the binary is installed, the
// running version, the state file, where build output goes, and whether to
// try a release that failed before.
type Options struct {
	Dir, Dest, Version, StatePath string
	Log                           io.Writer
	Force                         bool
}

// Run fetches, and if there's a newer release builds it, checks it and
// installs it, keeping the state file up to date. A release installed is
// also set as the state's Announce, for the server of that build to tell A
// about once it runs. It doesn't check Eligible
// (callers do) and doesn't swap the server.
func Run(ctx context.Context, o Options) (Result, error) {
	unlock, err := lock(filepath.Join(filepath.Dir(o.StatePath), "update.lock"))
	if err != nil {
		return Result{From: o.Version}, err
	}
	defer unlock()
	log := o.Log
	if log == nil {
		log = io.Discard
	}
	res := Result{From: o.Version}
	st := LoadState(o.StatePath)
	st.LastCheck = time.Now()
	// What Run learns is written over what is on disk then, never over the
	// whole file: an Announce cleared while Run was busy stays cleared.
	save := func(err error) (Result, error) {
		serr := Edit(o.StatePath, func(d *State) {
			d.LastCheck, d.Newest, d.Failed, d.FailedErr = st.LastCheck, st.Newest, st.Failed, st.FailedErr
			if res.Installed {
				d.Announce = res.To
			}
		})
		if serr != nil && err == nil {
			err = serr
		}
		return res, err
	}

	if err := Fetch(ctx, o.Dir); err != nil {
		return save(err)
	}
	tags, err := Tags(ctx, o.Dir)
	if err != nil {
		return save(err)
	}
	newest := Newest(tags)
	if newest != "" {
		st.Newest = newest
	}
	if !Newer(newest, o.Version) {
		res.Note = "up to date"
		return save(nil)
	}
	res.To = newest
	if newest == st.Failed && !o.Force {
		res.Note = fmt.Sprintf("%s didn't work last time, so it's skipped until there's a newer release or it's tried again by hand", newest)
		return save(nil)
	}

	bin, err := Build(ctx, o.Dir, newest, log)
	if err == nil {
		err = Probe(ctx, bin, newest)
	}
	if err != nil {
		// A clone with local changes, or an update cancelled part-way (say
		// the server shutting down), isn't the release's fault, so that
		// release is still tried next time.
		var bad *badBuild
		if errors.As(err, &bad) && ctx.Err() == nil {
			st.Failed, st.FailedErr = newest, err.Error()
			res.Failed = true
		}
		return save(err)
	}
	if err := Install(bin, o.Dest); err != nil {
		return save(err)
	}
	st.Failed, st.FailedErr = "", ""
	res.Installed = true
	return save(nil)
}

// ErrBusy is returned by Run when another update holds the lock.
var ErrBusy = errors.New("an update is already running")

// lock takes an exclusive lock on the file at path without waiting. The
// lock goes when the process does, so a crash can't leave it stuck.
func lock(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

// badBuild is a release that didn't build or whose build failed its checks,
// as opposed to something wrong on this machine.
type badBuild struct{ err error }

func (b *badBuild) Error() string { return b.err.Error() }
func (b *badBuild) Unwrap() error { return b.err }
