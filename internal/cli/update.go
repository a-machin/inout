package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/update"
	"github.com/AaronMachin/inout/internal/version"
)

var updateFlags = []flagDoc{
	{"--check", "", "Only fetch, and say whether there's a newer release"},
	{"--undo", "", "Put the previous build (inout.old) back and swap the server"},
}

var updateUsage = usage{
	what:     "Fetches InOut's releases into its own copy of the source (~/.local/share/inout/source) and builds the newest, if it's newer than this one. It takes this one's place, with this one kept as inout.old, and the server restarts as it. Tabs keep running.",
	forms:    []string{"inout update [--check | --undo]"},
	flags:    updateFlags,
	examples: []string{"inout update", "inout update --check"},
}

// cloneHint is how to make InOut's own clone when there isn't one.
const cloneHint = "git clone https://github.com/a-machin/inout ~/.local/share/inout/source"

// updateEnv is everything inout update reads from the machine.
type updateEnv struct {
	goos, home, stateDir, exe string
	version, source           string
	tab                       string // INOUT_TAB_ID
	// ask is a y/n question for A; nil when there's no terminal.
	ask func(string) bool
	// swap replaces the running server with the installed build.
	swap func(context.Context) error
	// run is update.Run, replaceable by tests.
	run func(context.Context, update.Options) (update.Result, error)
}

// Update is `inout update`.
func Update(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	home, _ := os.UserHomeDir()
	if h := getenv("HOME"); h != "" {
		home = h
	}
	return runUpdate(args, updateEnv{
		goos: runtime.GOOS, home: home, stateDir: paths.StateDir(), exe: inoutPath(),
		version: version.Version, source: version.Source, tab: getenv("INOUT_TAB_ID"),
		ask:  askOnTerminal(stdout),
		swap: swapServer,
	}, stdout, stderr)
}

// swapServer asks a running server to restart onto the installed build, as
// inout restart does.
func swapServer(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	running, err := client.Restart(ctx)
	if err != nil {
		return err
	}
	if !running {
		fmt.Println("No server is running, so there was nothing to swap.")
	}
	return nil
}

// isCheckout says whether dir is a git checkout.
func isCheckout(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func samePath(a, b string) bool {
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		ra = filepath.Clean(a)
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		rb = filepath.Clean(b)
	}
	return ra == rb
}

func runUpdate(args []string, e updateEnv, stdout, stderr io.Writer) int {
	var check, undo bool
	for _, a := range args {
		switch a {
		case "--check":
			check = true
		case "--undo":
			undo = true
		case "-h", "--help":
			return showHelp(stdout, updateUsage)
		default:
			return refuse(stderr, "update", "don't know "+a, updateUsage)
		}
	}
	if check && undo {
		return refuse(stderr, "update", "--check and --undo can't go together", updateUsage)
	}
	say := func(format string, a ...any) { fmt.Fprintf(stdout, format+"\n", a...) }
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "inout update: "+format+"\n", a...)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	clone := filepath.Join(e.stateDir, "source")
	dest := filepath.Join(e.home, ".local", "bin", "inout")
	statePath := filepath.Join(e.stateDir, "update.json")

	// agreed asks in the window, for a command that isn't the user's own.
	agreed := func(title, body, yes string) (own bool, code int, goOn bool) {
		own, ok, err := agreedUnlessOwn(ctx, e.tab, question{Title: title, Body: body, Yes: yes}, filepath.Dir(dest), e.stateDir, paths.ConfigDir())
		if err != nil {
			return false, fail("%v", err), false
		}
		if !own && !ok {
			say("Nothing was changed.")
		}
		return own, 0, own || ok
	}

	if undo {
		// InOut can install another while the question waits.
		builds := func() (at [2]os.FileInfo) {
			at[0], _ = os.Lstat(dest)
			at[1], _ = os.Lstat(dest + ".old")
			return at
		}
		asked := builds()
		if asked[1] == nil {
			return fail("there's no previous build to go back to")
		}
		if _, code, goOn := agreed(protocol.AskPutBack, "The build from before the last update replaces this one, and InOut restarts onto it. Tabs carry on.", "put it back"); !goOn {
			return code
		}
		for i, now := range builds() {
			if was := asked[i]; (was == nil) != (now == nil) || was != nil && (!os.SameFile(was, now) || !was.ModTime().Equal(now.ModTime())) {
				return fail("another InOut was installed while you were being asked, so nothing was changed: run it again")
			}
		}
		if err := update.Undo(dest, statePath, e.version); err != nil {
			return fail("%v", err)
		}
		say("Put the previous build back at %s.", tilde(dest, e.home))
		return swap(ctx, e, say, fail)
	}

	// A hand-run is the retry for a release recorded as failed.
	force := true
	ok, why := update.Eligible(e.goos, e.version, e.source, e.stateDir, e.exe, e.home)
	own := !ok && isCheckout(e.source) && !samePath(e.source, clone)
	switch {
	case check:
		// Fetching changes nothing of A's, so any build with a clone may.
		if !isCheckout(clone) {
			return fail("there's no clone at %s to check. Make one with: %s", tilde(clone, e.home), cloneHint)
		}
	case ok:
	case own:
		if !isCheckout(clone) {
			return fail("%s\nThere's no clone to update from. Make one with: %s", why, cloneHint)
		}
	default:
		say("Not updating: %s.", why)
		return 1
	}

	if check {
		say("Fetching tags into %s", tilde(clone, e.home))
		if err := update.Fetch(ctx, clone); err != nil {
			return fail("%v", err)
		}
		tags, err := update.Tags(ctx, clone)
		if err != nil {
			return fail("%v", err)
		}
		newest := update.Newest(tags)
		switch {
		case newest == "":
			say("No release tags found in the clone.")
		case update.Newer(newest, e.version):
			say("%s is newer than this build (%s). Run inout update to install it.", newest, e.version)
		default:
			say("Up to date: this build is %s and the newest release is %s.", e.version, newest)
		}
		return 0
	}

	body := "It builds the newest release and, if that is newer than this one, installs it and restarts InOut onto it. Tabs carry on. inout update --undo puts this one back."
	if own {
		body = fmt.Sprintf("This replaces your own build from %s.\n\n%s", e.source, body)
	}
	theirs, code, goOn := agreed(protocol.AskUpdate, body, "update it")
	if !goOn {
		return code
	}
	if theirs && own {
		if e.ask == nil {
			return fail("%s\nRun this in a terminal to be asked about replacing it.", why)
		}
		if !e.ask(fmt.Sprintf("This replaces your own build from %s. Go on?", e.source)) {
			say("Left your build alone.")
			return 0
		}
	}

	run := e.run
	if run == nil {
		run = update.Run
	}
	say("Fetching tags and building any newer release in %s", tilde(clone, e.home))
	res, err := run(ctx, update.Options{
		Dir: clone, Dest: dest, Version: e.version, StatePath: statePath,
		Log: stdout, Force: force,
	})
	switch {
	case errors.Is(err, update.ErrBusy):
		fmt.Fprintln(stderr, "inout update: an update is already running")
		return 1
	case err != nil && res.Failed:
		return fail("%s didn't build or pass its checks: %v", res.To, err)
	case err != nil:
		return fail("%v", err)
	case !res.Installed:
		say("Nothing installed: %s.", res.Note)
		return 0
	}
	say("Installed %s at %s (the old build is kept as inout.old).", res.To, tilde(dest, e.home))
	return swap(ctx, e, say, func(f string, a ...any) int { return fail(f, a...) })
}

// swap is the last step: the running server moves onto the installed build.
func swap(ctx context.Context, e updateEnv, say func(string, ...any), fail func(string, ...any) int) int {
	if e.swap == nil {
		return 0
	}
	say("Swapping the server for the new build. Tabs keep running.")
	if err := e.swap(ctx); err != nil {
		return fail("the new build is installed, but swapping the server failed: %v. Run inout restart.", err)
	}
	say("Done. Open windows are still the old build: close and reopen InOut to see what's new.")
	return 0
}
