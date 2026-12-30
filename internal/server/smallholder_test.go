package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/AaronMachin/inout/internal/version"
)

// useSmall has tabs held by the small holder at path.
func useSmall(t *testing.T, path string) {
	t.Helper()
	was := smallHolder
	smallHolder = func(string, string) string { return path }
	t.Cleanup(func() { smallHolder = was })
}

// useRealSmall has tabs held by the small holder built from this source, whose
// path it returns.
func useRealSmall(t *testing.T) string {
	t.Helper()
	small := filepath.Join(testBinDir, "inout-hold-test")
	if err := testprocs.Build(small, "cmd/inout-hold"); err != nil {
		t.Fatal(err)
	}
	useSmall(t, small)
	return small
}

// heldBy is the program that holds tab id, and its Hello.
func heldBy(t *testing.T, id string) (string, holder.HelloInfo) {
	t.Helper()
	c, err := holder.Dial(paths.HolderSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return proc.Args(proc.Parent(c.Hello().PID))[0], c.Hello()
}

// A small holder that doesn't run costs nobody a tab: inout holds it, its
// program is started once, and the file isn't used again.
func TestASmallHolderThatDoesntRun(t *testing.T) {
	for name, script := range map[string]string{
		"stops":     "#!/bin/sh\nexit 1\n",
		"can't run": "\x00\x01 not a program",
	} {
		dir := setup(t)
		bad := filepath.Join(dir, "bad")
		if err := os.WriteFile(bad, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		useSmall(t, bad)
		if err := SpawnHolder("small", []string{"sh", "-c", "echo ran >>" + dir + "/ran; exec cat"}, dir, 80, 24); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		eventually(t, busy, "its program", func() bool { return exists(filepath.Join(dir, "ran")) })
		if by, _ := heldBy(t, "small"); by != os.Getenv("INOUT_BIN") {
			t.Fatalf("%s: it's held by %s", name, by)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "ran")); strings.Count(string(b), "\n") != 1 {
			t.Fatalf("%s: its program ran %q", name, b)
		}
		if exists(bad) {
			t.Fatalf("%s: the file is still there to be used", name)
		}
	}
}

// One that may have run the tab's program isn't followed by inout, which would
// run it again, and one that a passing fault kept from starting isn't deleted.
func TestASmallHolderThatMayHaveRunTheProgram(t *testing.T) {
	answers := "#!/bin/sh\n[ $1 = version ] && echo " + version.Version + " && exit\n"
	for name, c := range map[string]struct {
		script string
		env    []string
	}{
		"it runs when tried":       {script: answers + "exit 1\n"},
		"its program has ended":    {script: "#!/bin/sh\necho '{}' >$EXIT_FILE\n"},
		"it couldn't be run today": {script: answers + "exit 1\n", env: []string{"BAD=\x00"}},
	} {
		dir := setup(t)
		small := filepath.Join(dir, "small")
		if err := os.WriteFile(small, []byte(c.script), 0o700); err != nil {
			t.Fatal(err)
		}
		useSmall(t, small)
		env := append([]string{"EXIT_FILE=" + paths.HolderExit("may")}, c.env...)
		if _, err := spawnHolder("may", []string{"sh", "-c", "echo ran >>" + dir + "/ran; exec cat"}, dir, 80, 24, env, starting.Watch{}); err == nil {
			t.Fatalf("%s: a second holder was started", name)
		}
		if exists(filepath.Join(dir, "ran")) {
			t.Fatalf("%s: its program was run again", name)
		}
		if !exists(small) {
			t.Fatalf("%s: the file was deleted", name)
		}
	}
}

// The server starts the small holder itself, which knows the inout to swap
// itself for on a reload and says nothing of it to the program.
func TestTheSmallHolderHoldsATab(t *testing.T) {
	dir := setup(t)
	small := useRealSmall(t)
	if err := SpawnHolder("s1", []string{"sh", "-c", `echo "[$INOUT_HOLDER_FROM]" >` + dir + "/env; exec cat"}, dir, 80, 24); err != nil {
		t.Fatal(err)
	}
	by, hello := heldBy(t, "s1")
	if by != small {
		t.Fatalf("it's held by %s", by)
	}
	eventually(t, busy, "what the program was given", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "env"))
		return string(b) == "[]\n"
	})
	c, err := holder.Dial(paths.HolderSocket("s1"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Send(holder.Reexec, nil); err != nil {
		t.Fatal(err)
	}
	for range c.Frames() { // until the swap closes it
	}
	eventually(t, busy, "inout to take it over", func() bool {
		return proc.Args(proc.Parent(hello.PID))[0] == os.Getenv("INOUT_BIN")
	})
}

// INOUT_BIN can be another build, whose own holder is the one to use.
func TestAnotherBuildsHolderIsItsOwn(t *testing.T) {
	was := installedHolder
	installedHolder = func() string { return "/state/bin/inout-hold-1" }
	t.Cleanup(func() { installedHolder = was })
	if got := smallHolder("/this/inout", "/this/inout"); got != "/state/bin/inout-hold-1" {
		t.Fatalf("it would start %q for its own", got)
	}
	if got := smallHolder("/other/inout", "/this/inout"); got != "" {
		t.Fatalf("it would start %q for another", got)
	}
}

// A tab on a program that ends at once opens and closes as any other does, with
// what the program printed, however soon the small holder is done with it.
func TestAProgramThatEndsAtOnceInTheSmallHolder(t *testing.T) {
	dir := setup(t)
	useRealSmall(t)
	ts := newTabs(t)
	ends := filepath.Join(dir, "ends")
	if err := os.WriteFile(ends, []byte("#!/bin/sh\necho printed\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	const tabs = 40
	failed, silent := 0, 0
	for range tabs {
		tab, err := ts.New("command", dir, "", []string{ends})
		if err != nil {
			failed++
			t.Log(err)
			continue
		}
		eventually(t, busy, "the tab to go", func() bool { return ts.Get(tab.Record.ID) == nil })
		if lines, _, _ := tab.Term.Screen(); !strings.Contains(strings.Join(lines, "\n"), "printed") {
			silent++
		}
	}
	if failed != 0 || silent != 0 || len(ts.ClosedTabs()) != tabs {
		t.Fatalf("of %d tabs, %d failed to open and %d lost what was printed; %d are in the tab history", tabs, failed, silent, len(ts.ClosedTabs()))
	}
}
