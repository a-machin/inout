package server

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/update"
	"github.com/AaronMachin/inout/internal/version"
)

// updater is how a server that updates itself does it: where the releases are,
// the installed binary and the updater's files, the update itself, a release's
// notes and how to ask a binary its protocol (all stood in for by tests), and how
// long it waits for each thing.
type updater struct {
	url, dest, statePath, logPath string

	run        func(context.Context, update.Options) (update.Result, error)
	notes      func(ctx context.Context, tag string) string
	protocolOf func(bin string) (int, error)

	first time.Duration // from server start to the first check
	every time.Duration // between checks
	poll  time.Duration // between looks at whether A is idle
	quiet time.Duration // how long with no input counts as idle
}

// newUpdater is the updater for a server of build ver, or nil when this
// build doesn't update itself (the server log says why).
func newUpdater(ver string) *updater {
	exe := runningInout()
	home, err := os.UserHomeDir()
	if exe == "" || err != nil {
		return nil
	}
	build := update.Build{Version: ver, Source: version.Source, Downloaded: version.Downloaded != ""}
	if ok, why := update.Eligible(build, exe, home); !ok {
		log.Printf("server: this build doesn't update itself: %s", why)
		return nil
	}
	return &updater{
		url:        version.Releases,
		dest:       filepath.Join(home, ".local", "bin", "inout"),
		statePath:  paths.UpdateState(),
		logPath:    paths.UpdateLog(),
		run:        update.Run,
		notes:      func(ctx context.Context, tag string) string { return update.Notes(ctx, version.Releases, tag) },
		protocolOf: binaryProtocol,
		first:      time.Minute,
		every:      6 * time.Hour,
		poll:       10 * time.Second,
		quiet:      time.Minute,
	}
}

// withUpdater gives the server its updater; nil means it doesn't update.
func withUpdater(u *updater) func(*Server) {
	return func(s *Server) { s.upd = u }
}

// binaryProtocol is the socket protocol the binary at bin speaks, from its
// `version --protocol`. A build from before that flag prints its version
// instead, which is an error here: it can't be assumed to speak this one.
func binaryProtocol(bin string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	defer perflog.Ran("inout")()
	out, err := exec.CommandContext(ctx, bin, "version", "--protocol").Output()
	if err != nil {
		return 0, fmt.Errorf("asking %s its protocol: %w", bin, err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("%s didn't say its protocol: %q", bin, strings.TrimSpace(string(out)))
	}
	return n, nil
}

// runUpdater checks for a release a while after the server starts and then
// every so often, unless lookForUpdates is off, until the server stops or swaps
// itself for a new build.
// updaterDone is closed when it returns, so Run can wait for an update
// that was stopped part-way to have ended what it ran.
func (s *Server) runUpdater() {
	defer close(s.updaterDone)
	if !s.sleep(s.upd.first) {
		return
	}
	for {
		if s.tabs.cfg().LookForUpdates && s.checkForUpdate() {
			return
		}
		if !s.sleep(s.upd.every) {
			return
		}
	}
}

// sleepOrWindowGone is sleep, cut short when a window goes.
func (s *Server) sleepOrWindowGone(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-s.done:
		return false
	case <-t.C:
	case <-s.windowLeft:
	}
	return true
}

// sleep waits d, reporting false if the server stopped first.
func (s *Server) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-s.done:
		return false
	case <-t.C:
		return true
	}
}

// runUpdate is one go at update.Run with o, whose files it fills in, written down
// in the update log and stopped when the server is.
func (s *Server) runUpdate(o update.Options) (update.Result, error) {
	u := s.upd
	ctx, cancel := s.untilDone()
	defer cancel()
	if err := os.MkdirAll(filepath.Dir(u.logPath), 0o755); err != nil {
		return update.Result{}, err
	}
	logf, err := os.OpenFile(u.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return update.Result{}, err
	}
	defer logf.Close()
	line := func(format string, a ...any) {
		fmt.Fprintf(logf, "%s: %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, a...))
	}
	line("looking for a release newer than %s", s.build)
	o.URL, o.Dest, o.Version, o.StatePath, o.Log = u.url, u.dest, s.build, u.statePath, logf
	res, err := u.run(ctx, o)
	switch {
	case err != nil:
		line("%v", err)
		log.Printf("server: update: %v", err)
	case res.Installed:
		line("installed %s", res.To)
		log.Printf("server: update: installed %s", res.To)
	case res.Note != "":
		line("%s", res.Note)
	case res.To != "":
		line("found %s", res.To)
	}
	return res, err
}

// untilDone is a context that ends when the server stops.
func (s *Server) untilDone() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// checkForUpdate looks for a release. With autoUpdate on it's installed, and
// swapped to once the user is idle, and one that fails its checks is toasted.
// Otherwise they're asked (offerUpdate). A failure to look (offline, say) is only
// logged. It reports true when the updater should stop: the server is swapping
// itself, or has stopped.
func (s *Server) checkForUpdate() bool {
	auto := s.tabs.cfg().AutoUpdate
	res, err := s.runUpdate(update.Options{Look: !auto})
	switch {
	case s.hasStopped():
		return true
	case res.Failed:
		home, _ := os.UserHomeDir()
		s.toast(fmt.Sprintf("InOut %s failed its checks, so this one stays. Why is in %s", res.To, tildePath(s.upd.logPath, home)))
	case err != nil:
	case res.Installed:
		return s.swapWhenIdle(res.To, false)
	case !auto && res.To != "" && res.Note == "":
		ctx, cancel := s.untilDone()
		defer cancel()
		return s.offerUpdate(ctx, res.To)
	}
	return false
}

// swapWhenIdle swaps the server for the build of tag just installed, once A
// has had no key, paste, wheel or click for the quiet time and no plugin
// popup is waiting on an answer. A build that speaks another protocol
// can't take over an open window, so then it waits until no window is
// attached, telling A once, and swaps the moment the last one goes, so
// reopening InOut straight away finds the new build. It reports true: the
// updater is done, whether by swapping or because the server stopped.
// update.Run has already set the release as the one to announce. asked is that
// the user has just said yes to it, so they needn't be away from the keys long.
func (s *Server) swapWhenIdle(tag string, asked bool) bool {
	u, quiet := s.upd, s.upd.quiet
	if asked {
		quiet = min(quiet, askedQuiet)
	}
	p, err := u.protocolOf(u.dest)
	if err != nil {
		log.Printf("server: update: %v", err)
	}
	same := err == nil && p == protocol.Version
	told := false
	for {
		// Turned off since it was installed, it waits to be turned on again.
		on := asked || s.tabs.cfg().AutoUpdate
		if on && same && s.idle(quiet) {
			break
		}
		if on && !same {
			if len(s.usersWindows()) == 0 {
				break
			}
			if !told && len(s.usersWindows()) > 0 {
				s.toast(fmt.Sprintf("InOut %s installed - close and reopen InOut to finish", tag))
				told = true
			}
		}
		if !s.sleepOrWindowGone(u.poll) {
			return true
		}
	}
	log.Printf("server: swapping to %s", tag)
	s.stop(stopUpdate)
	return true
}

// idle says whether no window has had input for quiet and no plugin popup is open where A could answer it.
func (s *Server) idle(quiet time.Duration) bool {
	s.mu.Lock()
	last := s.lastInput
	s.mu.Unlock()
	if !last.IsZero() && s.clock().Sub(last) < quiet {
		return false
	}
	return !s.popupOpen() && !s.asksWaiting()
}

// popupOpen says whether a plugin popup or input is waiting on an answer
// from A. With no window attached nobody can answer it, so it doesn't count.
func (s *Server) popupOpen() bool {
	if len(s.usersWindows()) == 0 {
		return false
	}
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	return len(s.popups) > 0 || len(s.plugInputs) > 0
}

// announceWait is how long a server that has just been updated waits for a
// window to tell; after that the toast is only in the notification history.
var announceWait = 10 * time.Minute

// announceUpdate toasts "InOut updated to <tag>" once, when this server is
// the build the last one swapped itself for. The toast waits for the first
// window to greet, and says to reopen InOut when that window is an older
// build than the server. It returns at once.
func (s *Server) announceUpdate() {
	path := paths.UpdateState()
	tag := update.LoadState(path).Announce
	if tag == "" || tag != s.build {
		return
	}
	go func() {
		deadline := s.clock().Add(announceWait)
		var w *client
		for {
			if w = s.lastUsed(); w != nil || !s.clock().Before(deadline) {
				break
			}
			if !s.sleep(100 * time.Millisecond) {
				return
			}
		}
		text := "InOut updated to " + tag
		if w != nil {
			w.mu.Lock()
			b := w.build
			w.mu.Unlock()
			if b != s.build {
				text += " - reopen InOut to see what's new"
			}
		}
		// Cleared first, so it is never told twice.
		if err := update.ClearAnnounce(path, tag); err != nil {
			log.Printf("server: clearing the update to announce: %v", err)
		}
		s.toast(text)
	}()
}
