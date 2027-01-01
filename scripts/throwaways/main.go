// Command throwaways makes, runs and stops a throwaway InOut for trying
// something by hand. scripts/throwaway builds and runs it, and says how it's
// used.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/testprocs"
)

const (
	// mark is a file in every throwaway's folder, with the folder's own path
	// in it. Nothing is stopped or removed for a folder without one.
	mark = claudewire.ThrowawayMark
	// in is where they're made: a socket's path has at most 104 bytes.
	in     = "/tmp"
	prefix = "inout-try-"
)

const settingsFile = `{"notify": false, "lookForUpdates": false, "improvements": {"enabled": false}, "plugins": {"notes": {"record": false}}}
`

const usage = `usage: scripts/throwaway new | run [--real-home] <folder> <program> [arguments] | list <folder> | stop <folder> | remove <folder>
   or: scripts/throwaway stand-in [--for 1h] <folder> | tell <folder> <tab id> <what> | answer <folder> <json>`

func main() {
	// Copied into a throwaway as claude, it's the stand-in (standin.go).
	if exe, err := os.Executable(); err == nil && filepath.Base(exe) == "claude" {
		os.Exit(standIn(exe, os.Args[1:], os.Getenv))
	}
	if err := do(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "throwaway:", err)
		os.Exit(1)
	}
}

func do(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	what, args := args[0], args[1:]
	switch {
	case what == "new" && len(args) == 1: // the script adds the build
		dir, err := makeFolder(args[0])
		if err != nil {
			return err
		}
		fmt.Println(dir)
		return nil
	case what == "run":
		realHome := len(args) > 0 && args[0] == "--real-home"
		if realHome {
			args = args[1:]
		}
		if len(args) < 2 {
			return errors.New(usage)
		}
		dir, err := checked(args[0])
		if err != nil {
			return err
		}
		if realHome && hasStandIn(dir) {
			return errors.New("this throwaway has the stand-in for claude, which never runs with your own home: make another throwaway for a real Claude")
		}
		return run(dir, args[1:], realHome)
	case what == "stand-in":
		lasts := usualFor
		if len(args) == 3 && args[0] == "--for" {
			d, err := time.ParseDuration(args[1])
			if err != nil {
				return err
			}
			lasts, args = d, args[2:]
		}
		if len(args) != 1 {
			return errors.New(usage)
		}
		dir, err := checked(args[0])
		if err != nil {
			return err
		}
		self, err := os.Executable()
		if err != nil {
			return err
		}
		if err := addStandIn(dir, self, lasts); err != nil {
			return err
		}
		fmt.Printf("claude in %s is the stand-in, until %s\n", dir, time.Now().Add(lasts).Format("15:04"))
		return nil
	case what == "tell" && len(args) >= 3:
		dir, err := checked(args[0])
		if err != nil {
			return err
		}
		return tell(os.Stdout, dir, args[1], strings.Join(args[2:], " "), toolWait)
	case what == "answer" && len(args) == 2:
		dir, err := checked(args[0])
		if err != nil {
			return err
		}
		return setAnswer(dir, args[1])
	case len(args) == 1 && slices.Contains([]string{"list", "stop", "remove"}, what):
		dir, err := checked(args[0])
		if err != nil {
			return err
		}
		if what == "list" {
			procs, err := testprocs.StartedFrom(dir)
			list(os.Stdout, "", procs)
			return err
		}
		if err := stop(os.Stdout, dir); err != nil || what == "stop" {
			return err
		}
		return removeAll(dir)
	}
	return errors.New(usage)
}

// removeAll deletes dir and what's in it. Go keeps the modules it fetches in
// folders nothing can be deleted from, and a throwaway's home may have some.
func removeAll(dir string) error {
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() { // never a link's target, which may be outside it
			os.Chmod(path, 0o700)
		}
		return nil // what's still in the way is what RemoveAll says
	})
	return os.RemoveAll(dir)
}

// makeFolder makes a throwaway's folder with the build in it: b has the
// program, c the settings and socket, s the state, d the decisions and h its
// home.
func makeFolder(build string) (string, error) {
	dir, err := os.MkdirTemp(in, prefix)
	if err != nil {
		return "", err
	}
	for _, d := range []string{"b", "c", "s", "d", "h", "t"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			return "", err
		}
	}
	program, err := os.ReadFile(build)
	if err != nil {
		return "", err
	}
	for name, f := range map[string]struct {
		text []byte
		mode os.FileMode
	}{"b/inout": {program, 0o700}, "c/settings.json": {[]byte(settingsFile), 0o600}, mark: {[]byte(dir + "\n"), 0o600}} {
		if err := os.WriteFile(filepath.Join(dir, name), f.text, f.mode); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// checked is dir if it's a throwaway's folder, as makeFolder made it. An empty
// or half-written variable, someone's own folder and one that has gone are all
// refused, so none of them can be what stop goes by.
func checked(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("no folder was given, so nothing was done: is the variable with it empty?")
	}
	dir = filepath.Clean(dir)
	if name := filepath.Base(dir); filepath.Dir(dir) != in || !strings.HasPrefix(name, prefix) || name == prefix {
		return "", fmt.Errorf("%s isn't a folder that scripts/throwaway new made, so nothing was done", dir)
	}
	if b, err := os.ReadFile(filepath.Join(dir, mark)); err != nil || strings.TrimSpace(string(b)) != dir {
		return "", fmt.Errorf("%s isn't a throwaway's folder, or has gone, so nothing was done", dir)
	}
	return dir, nil
}

// kept is what a throwaway has of the caller's environment.
var kept = []string{"USER", "LOGNAME", "TERM", "COLORTERM", "LANG", "LC_ALL", "LC_CTYPE", "SHELL"}

// environ is what the throwaway in dir runs with, was being the caller's
// environment: nothing of the InOut or the Claude it's run from. realHome keeps
// the caller's home, which a real Claude needs to be signed in.
func environ(dir string, was []string, realHome bool) []string {
	home, path := filepath.Join(dir, "h"), "/usr/bin:/bin:/usr/sbin:/sbin"
	var env []string
	for _, kv := range was {
		k, v, _ := strings.Cut(kv, "=")
		switch {
		case k == "HOME" && realHome:
			home = v
		case k == "PATH":
			path = v
		case slices.Contains(kept, k):
			env = append(env, kv)
		}
	}
	return append(env, "HOME="+home, "PATH="+dir+"/b:"+path, "TMPDIR="+dir+"/t",
		"INOUT_STATE_DIR="+dir+"/s", "INOUT_CONFIG_DIR="+dir+"/c", "INOUT_DECISIONS_DIR="+dir+"/d")
}

// run becomes program with args, in the throwaway's environment.
func run(dir string, argv []string, realHome bool) error {
	env := environ(dir, os.Environ(), realHome)
	path := filepath.Join(dir, "b", argv[0])
	if _, err := os.Stat(path); err != nil || strings.Contains(argv[0], "/") {
		if path, err = exec.LookPath(argv[0]); err != nil {
			return err
		}
	} else {
		argv = append([]string{path}, argv[1:]...) // so stop knows it by its folder
	}
	return syscall.Exec(path, argv, env)
}

// stopWait is how long a program has to end once asked, before it's killed.
const stopWait = 3 * time.Second

// known is a program stop has asked to end. A process id can be used again, so
// it's the same program only while it started at the same moment.
type known struct {
	testprocs.Proc
	started, asked time.Time
}

func (k known) running() bool { return proc.Alive(k.PID) && proc.Started(k.PID).Equal(k.started) }

// stop ends what runs from dir, which checked has passed, and what that
// started: each by its process id, after saying which. It looks again until
// nothing is left, as a server may start a holder while it's being stopped, and
// remembers what it has asked, as a program whose parent has gone is no longer
// found by it.
func stop(w io.Writer, dir string) error {
	asked := map[int]known{}
	for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		procs, err := testprocs.StartedFrom(dir)
		if err != nil {
			return err
		}
		for _, p := range procs {
			if k, was := asked[p.PID]; was && k.running() {
				continue
			}
			k := known{p, proc.Started(p.PID), time.Now()}
			if k.started.IsZero() {
				continue // it has ended
			}
			asked[p.PID] = k
			list(w, "stopping ", []testprocs.Proc{p})
			syscall.Kill(p.PID, syscall.SIGTERM)
		}
		left := 0
		for _, k := range asked {
			if !k.running() {
				continue
			}
			left++
			if time.Since(k.asked) > stopWait {
				syscall.Kill(k.PID, syscall.SIGKILL)
			}
		}
		if left == 0 && len(procs) == 0 {
			fmt.Fprintf(w, "Nothing runs from %s now.\n", dir)
			return nil
		}
	}
	return fmt.Errorf("some programs still run from %s: scripts/throwaway list %s", dir, dir)
}

func list(w io.Writer, before string, procs []testprocs.Proc) {
	for _, p := range procs {
		command := []rune(strings.ReplaceAll(p.Command, "\n", " "))
		fmt.Fprintf(w, "%s%d %s\n", before, p.PID, string(command[:min(len(command), 120)]))
	}
}
