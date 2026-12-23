package testprocs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const reachChildEnv = "INOUT_REACH_CHILD"

// TestReachChild is the test that TestARunThatReachesOutsideFails runs in a
// run of its own.
func TestReachChild(t *testing.T) {
	if os.Getenv(reachChildEnv) == "" {
		t.Skip("TestARunThatReachesOutsideFails runs this")
	}
	// A login shell, which macOS has put the system's folders first on PATH.
	exec.Command("/bin/sh", "-lc", "pbcopy words").Run()
}

func TestARunThatReachesOutsideFails(t *testing.T) {
	child := exec.Command(os.Args[0], "-test.run=^TestReachChild$")
	child.Env = append(os.Environ(), reachChildEnv+"=1")
	out, err := child.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "pbcopy words") {
		t.Fatalf("it ended with %v, printing\n%s", err, out)
	}
}

func TestARunHasAHomeAndStandInsOfItsOwn(t *testing.T) {
	if home, _ := os.UserHomeDir(); home != filepath.Join(run.Dir, "home") {
		t.Errorf("home is %s", home)
	}
	for _, name := range outside {
		if path, err := exec.LookPath(name); err != nil || !strings.HasPrefix(path, run.Dir+"/") {
			t.Errorf("%s is %s, %v", name, path, err)
		}
	}
	if len(reached(run.Dir)) != 0 {
		t.Errorf("reached %q", reached(run.Dir))
	}
}
