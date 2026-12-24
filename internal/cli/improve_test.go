package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve/repo"
)

// improveHome is a made-up home folder with a CLAUDE.md of 30 lines.
func improveHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("INOUT_INSTRUCTIONS_HOME", home)
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	putFile(t, filepath.Join(home, ".claude/CLAUDE.md"), strings.Repeat("line\n", 30))
	return home
}

func putFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runImprove is inout improve with args, where the user says yes in InOut's
// window to whatever is asked.
func runImprove(args ...string) (int, string, string) {
	was := call
	defer func() { call = was }()
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if op != "ask" {
			return was(ctx, op, caller, args, out)
		}
		return json.Unmarshal([]byte(`"yes"`), out)
	}
	return runImproveAsIs(args...)
}

// runImproveAsIs is runImprove with nobody to ask but what the test has.
func runImproveAsIs(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Improve(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestImproveCommit(t *testing.T) {
	home := improveHome(t)
	putFile(t, filepath.Join(home, ".claude/skills/x/telegram.env"), "x")
	code, out, errOut := runImprove("commit")
	if code != 0 || errOut != "" || !strings.Contains(out, "Initial snapshot") ||
		!strings.Contains(out, "Left out .claude/skills/x/telegram.env: its name looks like a secret\n") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
	code, out, _ = runImprove("commit")
	if code != 0 || !strings.HasPrefix(out, "Nothing has changed since the last commit.\n") {
		t.Errorf("exit %d, %q", code, out)
	}
}

func TestImproveDiffAndApply(t *testing.T) {
	home := improveHome(t)
	real := filepath.Join(home, ".claude/CLAUDE.md")
	s, err := repo.Open().StartRun(context.Background(), time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(s.Tree, ".claude/CLAUDE.md"), "first\n"+strings.Repeat("line\n", 30)+"last\n")
	putFile(t, filepath.Join(s.Tree, ".claude/skills/a,b/SKILL.md"), "a skill\n")
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", s.Tree}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}

	code, out, errOut := runImprove("diff", "2026-W52")
	if code != 0 || !strings.HasPrefix(out, "diff --git ") || !strings.Contains(out, "\n+last\n") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
	code, out, _ = runImprove("diff", "2026-W52", "--json")
	var d repo.Diff
	if err := json.Unmarshal([]byte(out), &d); code != 0 || err != nil || len(d.Files) != 2 || len(d.Files[0].Hunks) != 2 {
		t.Fatalf("exit %d, %v, %s", code, err, out)
	}

	code, _, errOut = runImprove("apply", "2026-W52", "--all", "--head", d.Base)
	if code != 3 || !strings.Contains(errOut, "has changed since you read it") {
		t.Errorf("a moved branch: exit %d, %q", code, errOut)
	}
	code, out, errOut = runImprove("apply", "--hunks", ".claude/skills/a,b/SKILL.md:1,.claude/CLAUDE.md:2", "2026-W52", "--reject", ".claude/CLAUDE.md:1", "--head", d.Head, "--json")
	var a repo.Applied
	if err := json.Unmarshal([]byte(out), &a); code != 0 || err != nil || len(a.Accepted) != 2 || len(a.Rejected) != 1 || a.State != "applied" || a.Commit == "" {
		t.Errorf("exit %d, %v, %s %s", code, err, out, errOut)
	}
	if !strings.Contains(out, `"skipped":[]`) && !strings.Contains(out, `"skipped": []`) {
		t.Errorf("an empty list isn't []: %s", out)
	}
	if got, _ := os.ReadFile(real); string(got) != strings.Repeat("line\n", 30)+"last\n" {
		t.Errorf("the file is %q", got)
	}
}

func TestImproveApplySaysWhatItSkipped(t *testing.T) {
	home := improveHome(t)
	s, err := repo.Open().StartRun(context.Background(), time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(s.Tree, ".claude/CLAUDE.md"), "theirs\n")
	if out, err := exec.Command("git", "-C", s.Tree, "commit", "-qam", "x").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	putFile(t, filepath.Join(home, ".claude/CLAUDE.md"), "mine\n")
	code, out, _ := runImprove("apply", "2026-W52", "--file", ".claude/CLAUDE.md")
	if code != 0 || !strings.Contains(out, "Skipped .claude/CLAUDE.md:1: it no longer fits") || !strings.HasPrefix(out, "Nothing was applied.\n") {
		t.Errorf("exit %d, %q", code, out)
	}
}

func TestParsePicks(t *testing.T) {
	got, err := parsePicks("a,b.md:2,c.md:1,x:3:4")
	want := []repo.Pick{{Path: "a,b.md", Hunk: 2}, {Path: "c.md", Hunk: 1}, {Path: "x:3", Hunk: 4}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%v, %v", got, err)
	}
	for _, bad := range []string{"", "a", "a:", "a:0", ":1", "a:1,", "a:1,b", "a:99999999999999999999"} {
		if got, err := parsePicks(bad); err == nil {
			t.Errorf("%q is %v", bad, got)
		}
	}
}

func TestImproveUsageMistakes(t *testing.T) {
	improveHome(t)
	for _, args := range [][]string{
		{}, {"nonsense"}, {"commit", "x"}, {"diff"}, {"diff", "2026-W52", "x"}, {"diff", "2026-W52", "--nope"},
		{"apply"}, {"apply", "2026-W52"}, {"apply", "--all"}, {"apply", "2026-W52", "--hunks"}, {"apply", "2026-W52", "--hunks", "x"},
		{"apply", "2026-W52", "--all", "--file", "x"}, {"apply", "2026-W52", "--hunks", "x:1", "--reject", "x:1"},
	} {
		if code, out, errOut := runImprove(args...); code != 2 || out != "" || !strings.Contains(errOut, "usage: inout improve") {
			t.Errorf("%q: exit %d, %q, %q", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"--help"}, {"commit", "--help"}, {"diff", "-h"}, {"apply", "--help"}} {
		if code, out, _ := runImprove(args...); code != 0 || !strings.HasPrefix(out, "usage: inout improve") {
			t.Errorf("%q: exit %d, %q", args, code, out)
		}
	}
	if code, _, errOut := runImprove("diff", "2026-W52"); code != 1 || !strings.Contains(errOut, "there is no run 2026-W52") {
		t.Errorf("no such run: exit %d, %q", code, errOut)
	}
	// Each subcommand is in inout help improve <name> without a line there.
	for _, c := range improveCommands {
		var out bytes.Buffer
		if code := Help([]string{"improve", c.name}, &out, &out); code != 0 || !strings.HasPrefix(out.String(), "usage: inout improve "+c.name) {
			t.Errorf("help improve %s: exit %d, %q", c.name, code, out.String())
		}
	}
}
