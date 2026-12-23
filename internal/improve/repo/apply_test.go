package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/improve"
)

const claudeMD = ".claude/CLAUDE.md"

func (r run) apply(c Choice) Applied {
	r.t.Helper()
	a, err := r.Apply(context.Background(), r.ID, c)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

func (r run) state() string {
	r.t.Helper()
	got, err := improve.ReadRun(r.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return got.State
}

// threeChanges is a run that changes lines 3, 20 and 37 of CLAUDE.md.
func threeChanges(t *testing.T) run {
	t.Helper()
	f := newFixture(t)
	f.write(claudeMD, numbered(40, nil))
	r := f.start()
	r.propose(claudeMD, numbered(40, map[int]string{3: "three\nand more\n", 20: "", 37: "last\n"}))
	r.save()
	if n := len(r.diff().Files[0].Hunks); n != 3 {
		t.Fatalf("%d changes, not 3", n)
	}
	return r
}

func TestApplyTwoOfThreeChanges(t *testing.T) {
	r := threeChanges(t)
	if err := os.Chmod(r.path(claudeMD), 0o600); err != nil {
		t.Fatal(err)
	}
	a := r.apply(Choice{Accept: []Pick{{claudeMD, 1}, {claudeMD, 3}}})
	if want := numbered(40, map[int]string{3: "three\nand more\n", 37: "last\n"}); r.read(claudeMD) != want {
		t.Errorf("the file is\n%s", r.read(claudeMD))
	}
	if got, want := r.subjects(), []string{"Weekly improvements 2026-W52: accepted 2 of 3", "Initial snapshot"}; !slices.Equal(got, want) {
		t.Errorf("commits %q", got)
	}
	if r.git("show", "main:"+claudeMD) != r.read(claudeMD) {
		t.Error("the commit isn't what the file holds")
	}
	if a.Commit != strings.TrimSpace(r.git("rev-parse", "main")) || len(a.Accepted) != 2 || len(a.Skipped) != 0 || a.State != improve.Ready || r.state() != improve.Ready {
		t.Errorf("%+v", a)
	}
	if info, err := os.Stat(r.path(claudeMD)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's permissions became %v, %v", info.Mode(), err)
	}
	h := r.diff().Files[0].Hunks
	if h[0].Verdict != improve.Accepted || h[1].Verdict != "" || h[2].Verdict != improve.Accepted {
		t.Errorf("verdicts %+v", h)
	}
	// What is left, afterwards.
	a = r.apply(Choice{All: true})
	if want := numbered(40, map[int]string{3: "three\nand more\n", 20: "", 37: "last\n"}); r.read(claudeMD) != want || a.State != improve.Applied || len(a.Accepted) != 1 {
		t.Errorf("%+v\n%s", a, r.read(claudeMD))
	}
}

func TestApplyWhenTheFileHasChangedSince(t *testing.T) {
	r := threeChanges(t)
	// A line added at the top moves everything; line 20 is reworded.
	r.write(claudeMD, "new top\n"+numbered(40, map[int]string{20: "my own words\n"}))
	a := r.apply(Choice{All: true})
	if want := "new top\n" + numbered(40, map[int]string{3: "three\nand more\n", 20: "my own words\n", 37: "last\n"}); r.read(claudeMD) != want {
		t.Errorf("the file is\n%s", r.read(claudeMD))
	}
	if len(a.Skipped) != 1 || a.Skipped[0].Pick != (Pick{claudeMD, 2}) || a.Skipped[0].Reason == "" || a.State != improve.Ready {
		t.Errorf("%+v", a)
	}
	if got, want := r.subjects(), []string{"Weekly improvements 2026-W52: accepted 2 of 3", "Hand edit: " + claudeMD, "Initial snapshot"}; !slices.Equal(got, want) {
		t.Errorf("commits %q", got)
	}
	if v := r.diff().Files[0].Hunks[1].Verdict; v != "" {
		t.Errorf("the skipped change has the verdict %q", v)
	}
	// Turning down the one that doesn't fit finishes the run.
	if a := r.apply(Choice{Reject: []Pick{{claudeMD, 2}}}); a.State != improve.Applied {
		t.Errorf("%+v", a)
	}
}

// The same lines twice in a file: a change goes to the ones it was made to,
// also when a change above it was accepted earlier.
func TestApplyFindsTheRightCopy(t *testing.T) {
	block := "a\nb\nc\nd\ne\nf\ng\nh\n"
	f := newFixture(t)
	f.write(claudeMD, strings.Repeat(block, 6))
	r := f.start()
	proposed := strings.Repeat("top\n", 9) + strings.Repeat(block, 3) + strings.Replace(block, "d\n", "D\n", 1) + strings.Repeat(block, 2)
	r.propose(claudeMD, proposed)
	r.save()
	r.apply(Choice{Accept: []Pick{{claudeMD, 1}}})
	r.apply(Choice{Accept: []Pick{{claudeMD, 2}}})
	if r.read(claudeMD) != proposed {
		t.Errorf("the file is\n%s", r.read(claudeMD))
	}
}

func TestApplyAFile(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	f.write(".config/inout/roles/old.md", "old\n")
	r := f.start()
	r.propose(claudeMD, "two\n")
	r.propose(".claude/skills/café, new/SKILL.md", "a skill")
	os.Remove(filepath.Join(r.Tree, ".config/inout/roles/old.md"))
	r.save()
	a := r.apply(Choice{Files: []string{".claude/skills/café, new/SKILL.md", ".config/inout/roles/old.md"}, Reject: []Pick{{claudeMD, 1}}})
	if r.read(".claude/skills/café, new/SKILL.md") != "a skill" || r.read(claudeMD) != "one\n" {
		t.Error("the wrong files changed")
	}
	if _, err := os.Stat(r.path(".config/inout/roles/old.md")); !os.IsNotExist(err) {
		t.Errorf("the deleted role: %v", err)
	}
	if a.State != improve.Applied || len(a.Rejected) != 1 || r.subjects()[0] != "Weekly improvements 2026-W52: accepted 2 of 3" {
		t.Errorf("%+v %q", a, r.subjects())
	}
	if got := r.git("status", "--porcelain"); got != "" {
		t.Errorf("git status: %q", got)
	}
}

func TestApplyKeepsBytes(t *testing.T) {
	f := newFixture(t)
	hostile(t, f.home)
	f.write(claudeMD, "one\r\ntrailing  \nend")
	f.write(".claude/skills/x/logo.png", "\x00\x01")
	r := f.start()
	r.propose(claudeMD, "one\r\ntrailing  \nnew  \r\nend without a newline")
	r.propose(".claude/skills/x/logo.png", "\x00\x02")
	r.propose(".claude/skills/x/empty.md", "")
	os.Unsetenv("GIT_DIR")
	os.Unsetenv("GIT_INDEX_FILE")
	r.save()
	a := r.apply(Choice{All: true})
	if r.read(claudeMD) != "one\r\ntrailing  \nnew  \r\nend without a newline" || r.read(".claude/skills/x/logo.png") != "\x00\x02" || r.read(".claude/skills/x/empty.md") != "" {
		t.Errorf("%+v %q", a, r.read(claudeMD))
	}
}

func TestRejectingAloneChangesNothing(t *testing.T) {
	r := threeChanges(t)
	r.write(claudeMD, "a hand edit\n")
	a := r.apply(Choice{Reject: []Pick{{claudeMD, 1}, {claudeMD, 2}}})
	if a.Commit != "" || a.State != improve.Ready || len(r.subjects()) != 1 || r.read(claudeMD) != "a hand edit\n" {
		t.Errorf("%+v %q", a, r.subjects())
	}
}

func TestAllLeavesRejectedChangesAlone(t *testing.T) {
	r := threeChanges(t)
	a := r.apply(Choice{All: true, Reject: []Pick{{claudeMD, 2}}})
	if want := numbered(40, map[int]string{3: "three\nand more\n", 37: "last\n"}); r.read(claudeMD) != want || a.State != improve.Applied {
		t.Errorf("%+v\n%s", a, r.read(claudeMD))
	}
	if again := r.apply(Choice{All: true}); again.Commit != "" || len(again.Accepted) != 0 {
		t.Errorf("%+v", again)
	}
	// Naming a rejected change is a change of mind.
	if back := r.apply(Choice{Accept: []Pick{{claudeMD, 2}}}); len(back.Accepted) != 1 || back.State != improve.Applied {
		t.Errorf("%+v", back)
	}
}

func TestApplyRefusals(t *testing.T) {
	r := threeChanges(t)
	before := r.read(claudeMD)
	r.apply(Choice{Accept: []Pick{{claudeMD, 3}}})
	after := r.read(claudeMD)
	if before == after {
		t.Fatal("nothing applied")
	}
	head := r.diff().Head
	for name, tc := range map[string]struct {
		c    Choice
		want error
	}{
		"nothing chosen":       {Choice{}, ErrChoice},
		"no such change":       {Choice{Accept: []Pick{{claudeMD, 1}, {claudeMD, 9}}}, ErrChoice},
		"no such file":         {Choice{Files: []string{"x"}}, ErrChoice},
		"both":                 {Choice{Accept: []Pick{{claudeMD, 1}}, Reject: []Pick{{claudeMD, 1}}}, ErrChoice},
		"rejecting what is in": {Choice{Reject: []Pick{{claudeMD, 3}}}, ErrChoice},
		"the branch has moved": {Choice{All: true, Head: r.Base}, ErrMoved},
	} {
		if _, err := r.Apply(context.Background(), r.ID, tc.c); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, state := range []string{improve.Digesting, improve.Analysing, improve.Discarded, improve.Failed} {
		if err := improve.UpdateRun(context.Background(), r.ID, func(run *improve.Run) error { run.State = state; return nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Apply(context.Background(), r.ID, Choice{All: true}); err == nil {
			t.Errorf("applied a run that is %s", state)
		}
		if _, _, err := r.Plan(context.Background(), r.ID, Choice{All: true}); err == nil {
			t.Errorf("planned one that is %s, so the user would be asked about it", state)
		}
	}
	if err := improve.UpdateRun(context.Background(), r.ID, func(run *improve.Run) error { run.State = improve.Ready; return nil }); err != nil {
		t.Fatal(err)
	}
	if r.read(claudeMD) != after {
		t.Error("a refused apply changed the file")
	}
	if a := r.apply(Choice{All: true, Head: head}); len(a.Accepted) != 2 {
		t.Errorf("%+v", a)
	}
}

func TestBlockedChangesAreNeverApplied(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	r := f.start()
	r.propose(claudeMD, "two\n")
	r.propose(".zshrc", "x\n")
	r.propose(".claude/hooks/stop.sh", "x\n")
	r.save()
	a := r.apply(Choice{All: true, Files: []string{".zshrc"}})
	for _, p := range []string{".zshrc", ".claude/hooks/stop.sh"} {
		if _, err := os.Lstat(r.path(p)); !os.IsNotExist(err) {
			t.Errorf("%s was written", p)
		}
	}
	if len(a.Skipped) != 2 || a.State != improve.Applied || r.subjects()[0] != "Weekly improvements 2026-W52: accepted 1 of 1" {
		t.Errorf("%+v %q", a, r.subjects())
	}
}

// A run is never written through a symlink to somewhere else.
func TestApplyDoesNotFollowSymlinks(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	f.write(".claude/skills/a/SKILL.md", "a\n")
	r := f.start()
	r.propose(".claude/skills/linked/SKILL.md", "x\n")
	r.propose(".claude/skills/a/SKILL.md", "changed\n")
	r.save()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.md"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Remove(r.path(".claude/skills/a/SKILL.md"))
	for from, to := range map[string]string{".claude/skills/linked": outside, ".claude/skills/a/SKILL.md": filepath.Join(outside, "a.md")} {
		if err := os.Symlink(to, r.path(from)); err != nil {
			t.Fatal(err)
		}
	}
	a := r.apply(Choice{All: true})
	if len(a.Skipped) != 2 || a.Commit != "" {
		t.Errorf("%+v", a)
	}
	entries, _ := os.ReadDir(outside)
	if got, _ := os.ReadFile(filepath.Join(outside, "a.md")); len(entries) != 1 || string(got) != "a\n" {
		t.Errorf("wrote through a symlink: %v %q", entries, got)
	}
}

func TestVerdictsFollowTheirChange(t *testing.T) {
	r := threeChanges(t)
	r.apply(Choice{Accept: []Pick{{claudeMD, 2}}, Reject: []Pick{{claudeMD, 3}}})
	// The session drops change 1, so 2 and 3 become 1 and 2.
	r.propose(claudeMD, numbered(40, map[int]string{20: "", 37: "last\n"}))
	r.save()
	h := r.diff().Files[0].Hunks
	if len(h) != 2 || h[0].Verdict != improve.Accepted || h[1].Verdict != improve.Rejected {
		t.Fatalf("%+v", h)
	}
	// A new change opens the run again.
	r.propose(claudeMD, numbered(40, map[int]string{8: "eight\n", 20: "", 37: "last\n"}))
	r.save()
	a := r.apply(Choice{All: true})
	if want := numbered(40, map[int]string{8: "eight\n", 20: ""}); r.read(claudeMD) != want || a.State != improve.Applied {
		t.Errorf("%+v\n%s", a, r.read(claudeMD))
	}
	got, err := improve.ReadRun(r.ID)
	if err != nil || got.Head != r.diff().Head || got.Base != r.Base {
		t.Errorf("run.json %+v, %v", got, err)
	}
	for _, v := range got.Verdicts {
		if v.Hunk == 2 && v.Verdict != improve.Accepted || v.Hunk == 3 && v.Verdict != improve.Rejected {
			t.Errorf("verdicts weren't renumbered: %+v", got.Verdicts)
		}
	}
}
