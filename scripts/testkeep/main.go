// Command testkeep runs go test for scripts/test, prints what it prints, and
// keeps which tests passed and failed. When some fail it says what earlier runs
// know about them: whether they fail without this change too, and how often they
// fail in other sessions. It only ever adds words: the run's exit code is go's.
//
//	testkeep -files <folder> [-dir <folder>] [-base] <command with "go test" in it>
//
// It uses the standard library and internal/stage, which does too, so it builds
// while the rest doesn't. In
// the folder it's given it leaves "code" (go's exit code, or "started" while it
// runs), "notes" (what it has to say, for the end of the output) and "summary".
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
)

func main() {
	files := flag.String("files", "", "the folder to leave the exit code and the notes in")
	dir := flag.String("dir", "", "the folder to run go test in, for a module of its own")
	base := flag.Bool("base", false, "run on the commit this branch started from")
	flag.Parse()
	if *files == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "testkeep is run by scripts/test")
		os.Exit(2)
	}
	code := filepath.Join(*files, "code")
	if err := put(code, "started"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1) // with no file there, scripts/test runs go test itself
	}
	// Ctrl-C reaches go test too. This waits for it, and tidies up.
	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	r := runner{stopped: stopped, files: *files, dir: *dir, command: flag.Args(), out: os.Stdout, errOut: os.Stderr}
	var n int
	if *base {
		n = r.onBase()
	} else {
		n = r.run()
	}
	if err := put(code, strconv.Itoa(n)); err != nil {
		fmt.Fprintln(os.Stderr, err) // "started" is still there, which counts as failed
	}
}

// put writes text at path whole or not at all, as on a full disk.
func put(path, text string) error {
	err := os.WriteFile(path+".new", []byte(text), 0o600)
	if err == nil {
		err = os.Rename(path+".new", path)
	}
	return err
}

// runner is one go test command.
type runner struct {
	files, dir  string
	command     []string
	out, errOut io.Writer
	stopped     chan os.Signal // holds one once the run was told to stop
}

// run is a session's run, and is go's exit code.
func (r runner) run() int {
	args, how := testArgs(r.command)
	if how == plain {
		return r.start(r.command, r.dir, nil)
	}
	state := sync.OnceValue(func() gitState { return readState("") })
	go state() // now, as files may change while it runs
	started := time.Now()
	tree := treeOf("") // before it starts, so it's of what is tested
	rel := newRelay(r.out, r.errOut, how == verbose)
	rel.failed = r.atOnce(func() string {
		if st := state(); st.common != "" {
			return stage.FailingFile(st.common, st.root)
		}
		return ""
	}, tree, outcomes{dir: r.dir, args: r.command, started: started})
	code := r.start(args, r.dir, rel)
	st := state()
	// Outside a git repo there's nowhere to keep them. One that was stopped or
	// killed isn't kept: go counts the test it was in as failed.
	if st.common == "" {
		return code
	}
	says := outcomes{packages: rel.results, ended: rel.ended, broke: rel.broke, dir: r.dir, args: r.command, started: started, failed: code != 0, stopped: r.toldToStop()}
	if code > 128 || says.stopped {
		// What had failed by then still counts against the files.
		if len(says.packages) > 0 || !says.stopped {
			says.cut = true
			r.summarise(nil, !says.stopped, tree, st, says)
		}
		return code
	}
	now := time.Now()
	this := record{At: now.Unix(), Commit: st.commit, Clean: st.clean, Branch: st.branch, Session: session(st), Flags: testFlags(r.command), Packages: rel.results}
	failures := this.failures()
	var found []finding
	if len(failures) > 0 {
		b := findBase("", st)
		found = lookUp(load(storeDir(st.common)), this, failures, b)
		r.note(words(found, b, module(r.dir), r.dir == "", now))
	}
	r.keep(st, this)
	r.summarise(found, code != 0, tree, st, says)
	return code
}

// onBase runs the tests on the commit the branch started from, in a worktree of
// its own, and is go's exit code.
func (r runner) onBase() int {
	fail := func(what string, err error) int {
		fmt.Fprintln(r.errOut, "Not run on the commit this branch started from: "+what+":", err)
		return 1
	}
	args, how := testArgs(r.command)
	if how == plain {
		return fail("the flags", errors.New("-base only takes a run whose results can be read"))
	}
	st := readState("")
	if st.common == "" {
		return fail("git", errors.New("this isn't a git repo"))
	}
	b := findBase("", st)
	if b.commit == "" {
		return fail("git", errors.New("no such commit was found"))
	}
	// One path for all of them, so that go finds what it built there last time.
	at := baseTree(st.common)
	lock, err := os.OpenFile(at+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fail("its lock", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return fail("its lock", err)
	}
	if r.toldToStop() { // while it waited
		return 130
	}
	remove := func() {
		// Forced twice, as git locks one while it's being added, which a run that
		// was killed then leaves locked. And again once the folder has gone, for
		// one left half made. Never git worktree prune: that forgets every
		// worktree whose folder isn't there just now.
		drop := func() { exec.Command("git", "worktree", "remove", "--force", "--force", at).Run() }
		drop()
		if _, err := os.Stat(at); err == nil {
			os.RemoveAll(at)
		}
		drop()
	}
	remove() // one left by a run that was killed
	if out, err := exec.Command("git", "worktree", "add", "--detach", "--force", at, b.commit).CombinedOutput(); err != nil {
		return fail("its worktree", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out))))
	}
	defer remove()
	fmt.Fprintf(r.out, "On %s (%.9s)%s:\n", b.where(0), b.commit, b.without())
	rel := newRelay(r.out, r.errOut, how == verbose)
	// Go's cache would answer for a run there before, and that isn't taken.
	args = slices.Insert(args, slices.Index(args, "-json")+1, "-count=1")
	code := r.start(args, at, rel)
	if code > 128 || r.toldToStop() {
		return code
	}
	this := record{At: time.Now().Unix(), Commit: b.commit, Clean: true, Branch: b.name, Session: session(st), Flags: testFlags(r.command), Packages: rel.results}
	r.keep(st, this)
	r.note(baseWords(this, code, b))
	return code
}

func (r runner) toldToStop() bool { return len(r.stopped) > 0 }

// start runs a command and is its exit code, or 128 and the signal that ended
// it. What it prints goes to rel, or with none straight out.
func (r runner) start(command []string, dir string, rel *relay) int {
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, os.Stdin, r.out, r.errOut
	var from io.Reader
	if rel != nil {
		cmd.Stdout = nil
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			fmt.Fprintln(r.errOut, err)
			return 1
		}
		from = pipe
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(r.errOut, err)
		return 127
	}
	if rel != nil {
		in := bufio.NewReaderSize(from, 64<<10)
		for {
			line, err := in.ReadBytes('\n')
			if len(line) > 0 {
				rel.line(line)
			}
			if err != nil {
				break
			}
		}
		rel.end()
	}
	err := cmd.Wait()
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	if code := cmd.ProcessState.ExitCode(); code != 0 || err == nil {
		return code
	}
	fmt.Fprintln(r.errOut, err)
	return 1
}

func (r runner) keep(st gitState, this record) {
	if len(this.Packages) == 0 {
		return
	}
	if err := save(storeDir(st.common), this, time.Now()); err != nil {
		fmt.Fprintln(r.errOut, "These results weren't kept for later runs:", err)
	}
}

// note adds text to what scripts/test ends with.
func (r runner) note(text string) {
	f, err := os.OpenFile(filepath.Join(r.files, "notes"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.WriteString(text)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		fmt.Fprint(r.out, text)
	}
}

// summarise adds this run's failures to those of the parts of scripts/test's
// run before it, and gives InOut the line for all of them.
func (r runner) summarise(found []finding, failed bool, tree string, st gitState, o outcomes) {
	path := filepath.Join(r.files, "summary")
	var s summary
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &s)
	}
	s.add(found, failed)
	r.told(st.common, st.root, tree, treeOf(""), o, s.line(), &s)
	if b, err := json.Marshal(s); err == nil {
		os.WriteFile(path, b, 0o600)
	}
}

// How a run's output is taken.
const (
	quiet   = iota // as go test prints it without -v
	verbose        // with -v
	plain          // not read at all
)

// testArgs is command with go test asked for its results as JSON, and how its
// output is taken. A run that isn't one of tests, or already has a form of its
// own, is plain.
func testArgs(command []string) ([]string, int) {
	at := slices.Index(command, "go")
	if at < 0 || at+1 >= len(command) || command[at+1] != "test" {
		return command, plain
	}
	how := quiet
	for _, a := range command[at+2:] {
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name, value, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		name = strings.TrimPrefix(name, "test.")
		if name == "args" {
			break
		}
		switch name {
		case "json", "c", "list", "bench", "fuzz", "exec", "n", "h", "help":
			return command, plain
		case "v":
			if value != "false" {
				how = verbose
			}
		}
	}
	return slices.Insert(slices.Clone(command), at+2, "-json"), how
}

// session is whose run this is: the InOut tab, or outside one the worktree.
func session(st gitState) string {
	if tab := os.Getenv("INOUT_TAB_ID"); tab != "" {
		return tab
	}
	return st.root
}

// module is the module path in dir's go.mod, "" when it can't be read.
func module(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	for line := range strings.Lines(string(b)) {
		if name, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(name)
		}
	}
	return ""
}
