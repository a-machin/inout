package run

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/paths"
)

// A file that is never tracked mustn't stay in the branch's commits, even in
// one the session has since undone.
func TestReadyRefusesFilesThatAreNeverTracked(t *testing.T) {
	const id = "2026-W52"
	w := started(t)
	propose(t, id)
	tree := filepath.Join(paths.ImprovementRun(id), "tree")
	refused := func(when string) {
		t.Helper()
		_, err := Ready(context.Background(), id, w.now)
		if err == nil || !strings.Contains(err.Error(), ".claude/hooks/stop.sh: hook scripts are never tracked") || !strings.Contains(err.Error(), "reset --soft") {
			t.Fatalf("%s: %v", when, err)
		}
		if w.run(id).State != improve.Analysing {
			t.Fatalf("%s: %+v", when, w.run(id))
		}
	}
	hook := filepath.Join(tree, ".claude/hooks/stop.sh")
	put(t, hook, "x\n")
	git(t, tree, "add", "-A")
	git(t, tree, "commit", "-qm", "A hook")
	refused("in the last commit")
	os.Remove(hook)
	git(t, tree, "add", "-A")
	git(t, tree, "commit", "-qm", "No hook")
	refused("in an earlier commit")

	// What the refusal says to do.
	git(t, tree, "reset", "-q", "--soft", w.run(id).Base)
	git(t, tree, "add", "-A")
	git(t, tree, "commit", "-qm", "Say to run the tests")
	if _, err := Ready(context.Background(), id, w.now); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", tree, "log", "--format=", "--name-only", w.run(id).Base+"..HEAD").Output()
	if err != nil || strings.TrimSpace(string(out)) != ".claude/CLAUDE.md" {
		t.Errorf("%s, %v", out, err)
	}
}
