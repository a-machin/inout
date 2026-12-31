package decisions

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
)

func TestAPaneIsInOutsOnlyWhenInOutHoldsIt(t *testing.T) {
	const bin, other = "/home/bin/inout", "/bin/zsh"
	ours := func(args ...string) []string { return append([]string{bin, "builtin", "decisions"}, args...) }
	hold := func(cmd ...string) []string {
		return append([]string{"/home/bin/inout-hold-1a2b", "hold", "--id", "x", "--server-socket", "/s", "--"}, cmd...)
	}
	procs := map[int]process{
		10: {file: bin, args: []string{"inout", "server"}, parent: 1},
		20: {file: bin, args: ours(), parent: 10},
		// The pane, and the decisions tab from before InOut restarted.
		30: {file: bin, args: hold(ours("pane", "strip")...), parent: 10},
		31: {file: bin, args: ours("pane", "strip"), parent: 30},
		32: {file: "/home/bin/inout-hold-1a2b", args: hold(ours("tab")...), parent: 1},
		33: {file: bin, args: ours("tab"), parent: 32},
		// A session: its own program, the pane run from its shell, and the pane
		// put in place of the shell of a tab it opened.
		40: {file: "/home/bin/inout-hold-1a2b", args: hold("claude"), parent: 10},
		41: {file: "/bin/claude", args: []string{"claude"}, parent: 40},
		42: {file: other, args: []string{other}, parent: 41},
		43: {file: bin, args: ours("tab"), parent: 42},
		44: {file: "/usr/bin/nc", args: []string{"nc", "-U", "pane.sock"}, parent: 42},
		45: {file: bin, args: ours("tab"), parent: 1},
		46: {file: "/home/bin/inout-hold-1a2b", args: hold(other), parent: 10},
		47: {file: bin, args: ours("tab"), parent: 46},
		48: {file: bin, args: hold(ours("tab")...), parent: 42},
		49: {file: bin, args: ours("tab"), parent: 48},
		// InOut's own binary, held by it, as something else: another built-in's
		// program, a command whose words end the same, and this one's hook.
		50: {file: bin, args: hold(bin, "builtin", "notes", "tab"), parent: 10},
		51: {file: bin, args: []string{bin, "builtin", "notes", "tab"}, parent: 50},
		52: {file: bin, args: hold(bin, "tab", "pane"), parent: 10},
		53: {file: bin, args: []string{bin, "tab", "pane"}, parent: 52},
		54: {file: bin, args: hold(ours("hook")...), parent: 10},
		55: {file: bin, args: ours("hook"), parent: 54},
	}
	look := func(pid int) (process, bool) { p, ok := procs[pid]; return p, ok }
	for pid, want := range map[int]bool{31: true, 33: true, 20: false, 43: false, 44: false, 45: false, 47: false, 49: false, 51: false, 53: false, 55: false, 99: false, 0: false} {
		if tab, got := heldByInOut(pid, 20, look); got != want || got && tab != "x" {
			t.Errorf("%d is InOut's: %v in %q, want %v", pid, got, tab, want)
		}
	}
}

// InOut's update puts a new file in place of the one the open decisions tab runs
// from, which Linux then gives as "<path> (deleted)". serve is on the new one.
func TestAPaneFromBeforeAnUpdateIsStillInOuts(t *testing.T) {
	const bin, gone = "/home/bin/inout", "/home/bin/inout (deleted)"
	tab := []string{bin, "builtin", "decisions", "tab"}
	look := func(serve, pane string) func(int) (process, bool) {
		procs := map[int]process{
			10: {file: serve, args: []string{bin, "server"}, parent: 1},
			20: {file: serve, args: []string{bin, "builtin", "decisions"}, parent: 10},
			30: {file: gone, args: append([]string{bin, "hold", "--id", "x", "--"}, tab...), parent: 1},
			31: {file: pane, args: tab, parent: 30},
		}
		return func(pid int) (process, bool) { p, ok := procs[pid]; return p, ok }
	}
	for _, c := range []struct {
		serve, pane string
		want        bool
	}{{bin, gone, true}, {gone, bin, true}, {gone, gone, true}, {bin, "/tmp/inout (deleted)", false}} {
		if _, ok := heldByInOut(31, 20, look(c.serve, c.pane)); ok != c.want {
			t.Errorf("serve on %q, the tab on %q: %v, want %v", c.serve, c.pane, ok, c.want)
		}
	}
}

// A session can open a tab that runs the decisions tab, and type into it. InOut
// has that one in the bar, and its own panes nowhere.
func TestAPaneInATabOfTheBarIsntInOuts(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"in the bar":      {nil, false},
		"InOut's own":     {&rpcError{Code: codeNoSuchThing, Message: "no tab"}, true},
		"no answer":       {deliver.ErrNoAnswer, false},
		"another refusal": {&rpcError{Code: -32001, Message: "no permission"}, false},
	} {
		h := &fakeHost{fail: func(string, map[string]any) error { return c.err }}
		if got := notInTheBar(h, "x"); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestProcOfReadsAProgram(t *testing.T) {
	c := exec.Command("/bin/sleep", "30")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { c.Process.Kill(); c.Wait() }()
	p, ok := procOf(c.Process.Pid)
	if !ok || filepath.Base(p.file) != "sleep" || len(p.args) != 2 || p.args[1] != "30" || p.parent != os.Getpid() {
		t.Errorf("read %+v %v", p, ok)
	}
}
