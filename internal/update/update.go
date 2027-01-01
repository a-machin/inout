// Package update is the updater's steps: deciding whether a build may update
// itself, finding the newest release, downloading and checking it, and
// installing it beside the old one. Swapping the server for the new build is
// the caller's job.
package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

var releaseRe = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// Build is a build of InOut: its version, and where it was built ("" when it
// doesn't say) or that it's a release's, downloaded.
type Build struct {
	Version, Source string
	Downloaded      bool
}

// Eligible says whether the running build may be replaced by a newer release,
// and if not, why not in a sentence the user can read. exe is the running
// program and home the home folder.
func Eligible(b Build, exe, home string) (bool, string) {
	if !b.Downloaded {
		if b.Source == "" {
			return false, fmt.Sprintf("this is a build of %s, not a downloaded release", b.Version)
		}
		return false, fmt.Sprintf("this is a build of %s from %s, not a downloaded release", b.Version, b.Source)
	}
	if !releaseRe.MatchString(b.Version) {
		return false, fmt.Sprintf("its version is %s, which isn't a release's", b.Version)
	}
	want := filepath.Join(home, ".local", "bin", "inout")
	if !sameExe(exe, want) {
		return false, fmt.Sprintf("it's running from %s, not %s", exe, want)
	}
	return true, ""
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

// Result is what Run did. To is the newer release there is, "" for none. Failed
// says it failed its checks (and is recorded as failed in the state file), as
// opposed to something wrong on this machine, like no network. Note is why
// nothing was installed.
type Result struct {
	From, To  string
	Installed bool
	Failed    bool
	Note      string
}

// Options are Run's inputs: where the releases are, where the program is
// installed, the running version, the state file, where a line for each step
// goes, whether to try a release that failed before, and whether to only look.
// Only is the one release to install, for a yes to that one: "" is any newer.
type Options struct {
	URL, Dest, Version, StatePath string
	Only                          string
	Log                           io.Writer
	Force, Look                   bool
}

// Run looks for a newer release, downloads it, checks it and installs it,
// keeping the state file up to date. A release installed is
// also set as the state's Announce, for the server of that build to tell the
// user about once it runs. It doesn't check Eligible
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

	rel, err := newest(ctx, o.URL)
	if err != nil {
		return save(err)
	}
	st.Newest = rel.tag
	if !Newer(rel.tag, o.Version) {
		res.Note = "up to date"
		return save(nil)
	}
	res.To = rel.tag
	if rel.tag == st.Failed && !o.Force {
		res.Note = fmt.Sprintf("%s didn't work last time, so it's skipped until there's a newer release or it's tried again by hand", rel.tag)
		return save(nil)
	}
	if o.Look {
		return save(nil)
	}

	if o.Only != "" && o.Only != rel.tag {
		res.Note = fmt.Sprintf("%s has come out since, which nobody has said yes to", rel.tag)
		return save(nil)
	}

	at := filepath.Join(filepath.Dir(o.StatePath), "update-")
	if left, err := filepath.Glob(at + "*"); err == nil {
		for _, dir := range left { // of one that was killed: nothing else has the lock
			os.RemoveAll(dir)
		}
	}
	dir, err := os.MkdirTemp(filepath.Dir(o.StatePath), "update-")
	if err != nil {
		return save(err)
	}
	defer os.RemoveAll(dir)
	bin, err := rel.download(ctx, o.URL, runtime.GOOS, runtime.GOARCH, dir, log)
	if err != nil {
		return save(err)
	}
	if err := Probe(ctx, bin, rel.tag); err != nil {
		// An update cancelled part-way (say the server shutting down) isn't the
		// release's fault, so that release is still tried next time.
		var bad *badBuild
		if errors.As(err, &bad) && ctx.Err() == nil {
			st.Failed, st.FailedErr = rel.tag, err.Error()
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

// badBuild is a release whose program failed its checks, as
// opposed to something wrong on this machine.
type badBuild struct{ err error }

func (b *badBuild) Error() string { return b.err.Error() }
func (b *badBuild) Unwrap() error { return b.err }
