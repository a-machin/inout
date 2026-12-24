package repo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/paths"
)

// The same block several times, as in the hooks of settings.json: a change
// goes to the block it was made to, whatever was added above it by hand.
func TestAHandEditDoesNotSendAChangeToTheWrongCopy(t *testing.T) {
	hook := func(name, timeout string) string {
		return "    \"" + name + "\": [\n      {\n        \"hooks\": [\n          {\n            \"command\": \"inout hook\",\n            \"timeout\": " + timeout +
			"\n          }\n        ]\n      }\n    ],\n"
	}
	f := newFixture(t)
	f.write(claudeSettings, "{\n"+hook("Start", "5")+hook("Stop", "5")+hook("Notify", "5")+"    \"Last\": []\n}\n")
	r := f.start()
	r.propose(claudeSettings, "{\n"+hook("Start", "5")+hook("Stop", "60")+hook("Notify", "5")+"    \"Last\": []\n}\n")
	r.save()
	f.write(claudeSettings, "{\n"+hook("Mine", "5")+hook("Start", "5")+hook("Stop", "5")+hook("Notify", "5")+"    \"Last\": []\n}\n")
	r.apply(Choice{All: true})
	if want := "{\n" + hook("Mine", "5") + hook("Start", "5") + hook("Stop", "60") + hook("Notify", "5") + "    \"Last\": []\n}\n"; f.read(claudeSettings) != want {
		t.Errorf("the file is\n%s", f.read(claudeSettings))
	}
}

// Lines moved away or changed by hand are never looked for elsewhere.
func TestAChangeWhoseLinesWentIsSkippedNotMoved(t *testing.T) {
	block := "a\nb\nc\nd\ne\nf\ng\nh\n"
	f := newFixture(t)
	f.write(claudeMD, "one\n"+block+"two\n"+block+"three\n")
	r := f.start()
	r.propose(claudeMD, "one\n"+block+"two\n"+strings.Replace(block, "d\n", "D\n", 1)+"three\n")
	r.save()
	mine := "one\n" + block + "two\nthree\n"
	f.write(claudeMD, mine)
	if a := r.apply(Choice{All: true}); len(a.Skipped) != 1 || f.read(claudeMD) != mine {
		t.Errorf("%+v\n%s", a, f.read(claudeMD))
	}
}

func TestABrokenSymlinkIsNotADeletion(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	f.write(".config/inout/roles/a.md", "a\n")
	f.commit()
	os.Remove(f.path(claudeMD))
	os.RemoveAll(f.path(".config/inout"))
	for _, p := range []string{claudeMD, ".config/inout"} {
		if err := os.Symlink("/nonexistent/place", f.path(p)); err != nil {
			t.Fatal(err)
		}
	}
	c := f.commit()
	if c.Commit != "" || !slices.Equal(skippedPaths(c.Skipped), []string{claudeMD, ".config/inout"}) {
		t.Errorf("%+v", c)
	}
}

// On a Mac's disk foo and Foo are the same folder.
func TestRenamingASkillByCaseKeepsIt(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/skills/foo/SKILL.md", "a skill\n")
	f.write(".claude/skills/other/SKILL.md", "other\n")
	r := f.start()
	// git can't rename a folder to itself, which this is on a Mac.
	for _, mv := range [][2]string{{"foo", "tmp"}, {"tmp", "Foo"}} {
		if _, err := runGit(context.Background(), command{}, r.Tree, "mv", ".claude/skills/"+mv[0], ".claude/skills/"+mv[1]); err != nil {
			t.Fatal(err)
		}
	}
	r.save()
	if n := len(r.diff().Files); n != 2 {
		t.Fatalf("%d files changed, not one gone and one added", n)
	}
	a := r.apply(Choice{All: true})
	entries, err := os.ReadDir(f.path(".claude/skills"))
	if err != nil || len(entries) != 2 || entries[0].Name() != "Foo" || f.read(".claude/skills/Foo/SKILL.md") != "a skill\n" {
		t.Errorf("%+v, %v, %v", a, entries, err)
	}
	if c := f.commit(); c.Commit != "" {
		t.Errorf("the rename was undone: %+v", c)
	}
}

func TestDeletingTheLastSkillKeepsTheSkillsFolder(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/skills/x/deep/SKILL.md", "x\n")
	r := f.start()
	os.RemoveAll(filepath.Join(r.Tree, ".claude/skills/x"))
	r.save()
	r.apply(Choice{All: true})
	entries, err := os.ReadDir(f.path(".claude/skills"))
	if err != nil || len(entries) != 0 {
		t.Errorf("%v, %v", entries, err)
	}
}

// A commit that fails after the files were written doesn't lose what was
// accepted.
func TestVerdictsAreSavedWhenTheCommitFails(t *testing.T) {
	r := threeChanges(t)
	lock := filepath.Join(paths.Instructions(), "refs", "heads", "main.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Apply(context.Background(), r.ID, Choice{Accept: []Pick{{claudeMD, 1}}}); err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(r.read(claudeMD), "three\n") || r.diff().Files[0].Hunks[0].Verdict != improve.Accepted {
		t.Error("the change or its verdict is missing")
	}
	// The lock is one a killed git left: an old one is cleared.
	if _, err := r.Commit(context.Background()); err == nil {
		t.Error("a lock that may be in use was ignored")
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if c := r.fixture.commit(); c.Message != "Hand edit: "+claudeMD {
		t.Errorf("%+v", c)
	}
}

func TestAPermissionChangeIsItsOwnChange(t *testing.T) {
	const script = ".claude/skills/x/run.sh"
	f := newFixture(t)
	f.write(script, "one\n")
	r := f.start()
	r.propose(script, "two\n")
	if err := os.Chmod(filepath.Join(r.Tree, script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.save()
	h := r.diff().Files[0].Hunks
	if len(h) != 2 || h[0].Whole || !h[1].Whole || h[1].Header != "Permissions changed to 100755" {
		t.Fatalf("%+v", h)
	}
	mode := func() os.FileMode {
		info, err := os.Stat(f.path(script))
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	r.apply(Choice{Accept: []Pick{{script, 1}}})
	if f.read(script) != "two\n" || mode() != 0o644 {
		t.Errorf("%q, %v", f.read(script), mode())
	}
	r.apply(Choice{Accept: []Pick{{script, 2}}})
	if f.read(script) != "two\n" || mode() != 0o755 {
		t.Errorf("%q, %v", f.read(script), mode())
	}
}

// Two changes with the same text are still two changes.
func TestAVerdictStaysWithItsOwnCopy(t *testing.T) {
	block := "a\nb\nc\nd\ne\nf\ng\nh\n"
	changed := strings.Replace(block, "d\n", "D\n", 1)
	f := newFixture(t)
	f.write(claudeMD, "one\n"+block+"two\n"+block+"three\n")
	r := f.start()
	r.propose(claudeMD, "one\n"+changed+"two\n"+changed+"three\n")
	r.save()
	r.apply(Choice{Accept: []Pick{{claudeMD, 1}}})
	r.propose(claudeMD, "one\n"+block+"two\n"+changed+"three\n")
	r.save()
	if h := r.diff().Files[0].Hunks; len(h) != 1 || h[0].Verdict != "" {
		t.Errorf("%+v", h)
	}
}

func TestARunWithNothingToApplyCanBeFinished(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	r := f.start()
	if a := r.apply(Choice{All: true}); a.State != improve.Applied || a.Commit != "" {
		t.Errorf("%+v", a)
	}
}

func TestASessionSeesItsNewFiles(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	r := f.start()
	r.propose(".claude/skills/new/SKILL.md", "x\n")
	out, err := runGit(context.Background(), command{}, r.Tree, "status", "--porcelain")
	if err != nil || !strings.Contains(string(out), "?? .claude/skills/") {
		t.Errorf("%q, %v", out, err)
	}
	f.write("junk.txt", "x")
	if got := f.git("status", "--porcelain"); got != "" {
		t.Errorf("git status over the home folder: %q", got)
	}
}

// A change that ends the file without a line ending doesn't run into a line
// added below it by hand.
func TestAChangeWithoutALineEndingIsNotJoinedToTheNextLine(t *testing.T) {
	for _, proposed := range []string{"a\nb\nnew rule", "a\nb"} {
		f := newFixture(t)
		f.write(claudeMD, "a\nb\n")
		r := f.start()
		r.propose(claudeMD, proposed)
		r.save()
		f.write(claudeMD, "a\nb\nmine\n")
		if a := r.apply(Choice{All: true}); len(a.Skipped) != 1 || f.read(claudeMD) != "a\nb\nmine\n" {
			t.Errorf("%q: %+v, the file is %q", proposed, a, f.read(claudeMD))
		}
	}
}
