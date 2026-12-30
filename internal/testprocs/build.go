package testprocs

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// module is this module's path.
const module = "github.com/AaronMachin/inout/"

// Build builds pkg, a folder of this module such as "cmd/inout", as bin, with
// flags for go build. The git state isn't recorded in it: in a worktree, whose
// .git is a file, go looks for a repo further up, and with one in the home
// folder it takes a minute or more of git status there. A bin that is there
// already is left: a worker (Tests) has what its run built.
func Build(bin, pkg string, flags ...string) error {
	if _, err := os.Stat(bin); err == nil {
		return nil
	}
	args := slices.Concat([]string{"build", "-buildvcs=false", "-o", bin}, flags, []string{module + pkg})
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("build %s: %v\n%s", pkg, err, out)
	}
	return nil
}

// BuildInout builds inout as bin with version as its build, which may be
// empty.
func BuildInout(bin, version string) error {
	return Build(bin, "cmd/inout", "-ldflags", "-X "+module+"internal/version.Version="+version)
}

// BuildInoutHolding is BuildInout with the small holder inside, as
// scripts/build makes it. The small holder is left beside bin, as bin-hold.
func BuildInoutHolding(bin, version string) error {
	flags := func(more ...string) []string {
		return append(more, "-ldflags", "-X "+module+"internal/version.Version="+version)
	}
	small := bin + "-hold"
	if err := Build(small, "cmd/inout-hold", flags()...); err != nil {
		return err
	}
	dir, err := exec.Command("go", "list", "-f", "{{.Dir}}", module+"internal/holderbin").Output()
	if err != nil {
		return fmt.Errorf("finding internal/holderbin: %w", err)
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": {
		filepath.Join(strings.TrimSpace(string(dir)), "built", "inout-hold"): small}})
	if err != nil {
		return err
	}
	if err := os.WriteFile(bin+"-overlay.json", overlay, 0o600); err != nil {
		return err
	}
	return Build(bin, "cmd/inout", flags("-overlay", bin+"-overlay.json")...)
}

// BuildFakePlugin builds the fake plugin (internal/testprocs/fakeplugin)
// into dir and returns the program's path.
func BuildFakePlugin(dir string) (string, error) {
	bin := filepath.Join(dir, "fakeplugin")
	return bin, Build(bin, "internal/testprocs/fakeplugin")
}
