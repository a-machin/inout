package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/paths"
)

var week52 = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

// numbered is a file of n lines, line 1 to line n, with some replaced.
func numbered(n int, change map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if c, ok := change[i]; ok {
			b.WriteString(c)
			continue
		}
		b.WriteString("line " + strings.Repeat("i", i) + "\n")
	}
	return b.String()
}

// run is a started run, whose session is the test.
type run struct {
	fixture
	Started
}

func (f fixture) start() run {
	f.t.Helper()
	s, err := f.StartRun(context.Background(), week52)
	if err != nil {
		f.t.Fatal(err)
	}
	return run{f, s}
}

func (r run) propose(rel, text string) {
	r.t.Helper()
	p := filepath.Join(r.Tree, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// save commits the way a session would, with the user's own git config.
func (r run) save() {
	r.t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "a change"}} {
		if out, err := exec.Command("git", append([]string{"-C", r.Tree}, args...)...).CombinedOutput(); err != nil {
			r.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func (r run) diff() Diff {
	r.t.Helper()
	d, err := r.Diff(context.Background(), r.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return d
}

func (d Diff) find(t *testing.T, path string) DiffFile {
	t.Helper()
	for _, f := range d.Files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("no %s in %+v", path, d.Files)
	return DiffFile{}
}

func TestARunHasItsOwnCopy(t *testing.T) {
	f := newFixture(t)
	hostile(t, f.home)
	f.write(".claude/CLAUDE.md", "one\r\n")
	f.write("notes.txt", "not tracked")
	r := f.start()
	os.Unsetenv("GIT_DIR")
	os.Unsetenv("GIT_INDEX_FILE")
	if r.ID != "2026-W52" || r.Tree != filepath.Join(paths.ImprovementRun(r.ID), "tree") {
		t.Errorf("%+v", r.Started)
	}
	if got, want := f.git("rev-parse", r.Base+"^{tree}"), f.git("rev-parse", "main^{tree}"); got != want {
		t.Errorf("it starts from the files %s, main's are %s", got, want)
	}
	if got := strings.TrimSpace(f.git("rev-list", "--count", "run/"+r.ID)); got != "1" {
		t.Errorf("its branch has %s commits before any change, not 1", got)
	}
	got, err := os.ReadFile(filepath.Join(r.Tree, ".claude/CLAUDE.md"))
	if err != nil || string(got) != "one\r\n" {
		t.Errorf("the copy is %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(r.Tree, "notes.txt")); err == nil {
		t.Error("an untracked file is in the copy")
	}
	r.propose(".claude/CLAUDE.md", "two\r\n")
	r.save()
	if f.read(".claude/CLAUDE.md") != "one\r\n" {
		t.Error("a run changed the real file")
	}
	if c := f.commit(); c.Commit != "" {
		t.Errorf("a run's change was taken for a hand edit: %+v", c)
	}
}

func TestStartRunCommitsHandEditsFirst(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	f.commit()
	f.write(".claude/CLAUDE.md", "two\n")
	r := f.start()
	if got := f.git("show", r.Base+":.claude/CLAUDE.md"); got != "two\n" {
		t.Errorf("the run starts from %q", got)
	}
}

func TestASecondRunInAWeekGetsItsOwnID(t *testing.T) {
	f := newFixture(t)
	f.start()
	if id := f.start().ID; id != "2026-W52-2" {
		t.Errorf("second run %s", id)
	}
	if err := os.MkdirAll(paths.ImprovementRun("2026-W52-3"), 0o700); err != nil {
		t.Fatal(err)
	}
	if id := f.start().ID; id != "2026-W52-4" {
		t.Errorf("a run whose folder is taken got %s", id)
	}
	// The ISO year isn't always the calendar's.
	s, err := f.StartRun(context.Background(), time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil || s.ID != "2026-W53" {
		t.Errorf("2 January 2027 is %s, %v", s.ID, err)
	}
}

func TestDiffNumbersChanges(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", numbered(40, nil))
	f.write(".claude/settings.json", "{}\n")
	f.write(".claude/skills/old name, v1/SKILL.md", "moved\n")
	f.write(".config/inout/roles/gone.md", "gone\n")
	r := f.start()
	if d := r.diff(); len(d.Files) != 0 || d.Base != r.Base || d.Head != r.Base {
		t.Errorf("a new run's diff: %+v", d)
	}
	r.propose(".claude/CLAUDE.md", numbered(40, map[int]string{3: "three\n", 30: "thirty\n"}))
	r.propose(".claude/settings.json", "{\"a\": 1}\n")
	r.propose(".claude/skills/café/SKILL.md", "moved\n")
	os.RemoveAll(filepath.Join(r.Tree, ".claude/skills/old name, v1"))
	os.Remove(filepath.Join(r.Tree, ".config/inout/roles/gone.md"))
	r.save()
	d := r.diff()
	if d.ID != r.ID || d.Head == d.Base {
		t.Errorf("%+v", d)
	}
	var got []string
	for _, f := range d.Files {
		got = append(got, f.Status+" "+f.Path)
		if f.CloserLook != (f.Path == ".claude/settings.json") {
			t.Errorf("%s closer look: %v", f.Path, f.CloserLook)
		}
		if f.Blocked != "" {
			t.Errorf("%s blocked: %s", f.Path, f.Blocked)
		}
	}
	want := []string{"modified .claude/CLAUDE.md", "modified .claude/settings.json", "added .claude/skills/café/SKILL.md",
		"deleted .claude/skills/old name, v1/SKILL.md", "deleted .config/inout/roles/gone.md"}
	if !slices.Equal(got, want) {
		t.Errorf("files %q, not %q", got, want)
	}
	h := d.Files[0].Hunks
	if len(h) != 2 || h[0].Hunk != 1 || h[1].Hunk != 2 || h[0].ID == h[1].ID || len(h[0].ID) != 12 {
		t.Fatalf("hunks %+v", h)
	}
	if !strings.HasPrefix(h[1].Header, "@@ -27,7 +27,7 @@") || !strings.HasPrefix(h[1].Text, h[1].Header+"\n line ") || !strings.HasSuffix(h[1].Text, "\n") {
		t.Errorf("hunk 2 is %q: %q", h[1].Header, h[1].Text)
	}
	if !strings.Contains(h[1].Text, "\n+thirty\n") || strings.Contains(h[1].Text, "three") {
		t.Errorf("hunk 2 holds %q", h[1].Text)
	}
	patch, err := r.Patch(context.Background(), r.ID)
	if err != nil || !strings.Contains(string(patch), "+thirty\n") || !strings.HasPrefix(string(patch), "diff --git a/.claude/CLAUDE.md b/.claude/CLAUDE.md\n") {
		t.Errorf("the plain diff: %v\n%s", err, patch)
	}
}

// A line that looks like a diff's own header is still only a line.
func TestDiffTextInsideAFile(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "a\n")
	r := f.start()
	r.propose(".claude/CLAUDE.md", "a\n@@ -1 +1 @@\ndiff --git a/x b/x\n-- old\n++ new\n")
	r.save()
	d := r.diff()
	if len(d.Files) != 1 || len(d.Files[0].Hunks) != 1 || !strings.Contains(d.Files[0].Hunks[0].Text, "+diff --git a/x b/x\n") {
		t.Errorf("%+v", d.Files)
	}
}

func TestChangesGitCannotSplit(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/skills/x/logo.png", "\x00\x01")
	f.write(".claude/skills/x/run.sh", "#!/bin/sh\n")
	r := f.start()
	r.propose(".claude/skills/x/logo.png", "\x00\x02")
	r.propose(".claude/skills/x/empty.md", "")
	if err := os.Chmod(filepath.Join(r.Tree, ".claude/skills/x/run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.save()
	d := r.diff()
	for p, header := range map[string]string{
		".claude/skills/x/logo.png": "Binary file changed",
		".claude/skills/x/empty.md": "Empty file added",
		".claude/skills/x/run.sh":   "Permissions changed to 100755",
	} {
		h := d.find(t, p).Hunks
		if len(h) != 1 || !h[0].Whole || h[0].Hunk != 1 || h[0].Header != header || h[0].Text != "" {
			t.Errorf("%s: %+v", p, h)
		}
	}
}

// Accepting a new file writes its mode too, so the diff has to say when that
// makes it something that can be run.
func TestANewFileThatCanBeRunSaysSo(t *testing.T) {
	const dir = ".claude/skills/x/"
	f := newFixture(t)
	f.write(dir+"old.sh", "one\n")
	f.write(dir+"gone.sh", "one\n")
	for _, name := range []string{"old.sh", "gone.sh"} {
		if err := os.Chmod(f.path(dir+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r := f.start()
	r.propose(dir+"new.sh", "#!/bin/sh\n")
	r.propose(dir+"empty.sh", "")
	r.propose(dir+"notes.md", "x\n")
	r.propose(dir+"old.sh", "two\n")
	for _, name := range []string{"new.sh", "empty.sh"} {
		if err := os.Chmod(filepath.Join(r.Tree, dir+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(r.Tree, dir+"gone.sh")); err != nil {
		t.Fatal(err)
	}
	r.save()
	d := r.diff()
	for name, want := range map[string]bool{"new.sh": true, "empty.sh": true, "notes.md": false, "old.sh": false, "gone.sh": false} {
		out, err := json.Marshal(d.find(t, dir+name))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(out), `"executable":true`); got != want {
			t.Errorf("%s: %s", name, out)
		}
	}
}

func TestChangesOutsideTheListAreBlocked(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	f.write(".claude/skills/x/SKILL.md", "x\n")
	r := f.start()
	r.propose(".claude/hooks/stop.sh", "x\n")
	r.propose(".zshrc", "x\n")
	r.propose(".claude/skills/x/api-token.txt", "x\n")
	r.propose(".claude/skills/synced/x.md", "x\n")
	r.propose(".claude/skills/x/big.md", strings.Repeat("x\n", maxSize))
	os.Remove(filepath.Join(r.Tree, ".claude/skills/x/SKILL.md"))
	if err := os.Symlink("/etc/hosts", filepath.Join(r.Tree, ".claude/skills/x/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	r.propose(".claude/CLAUDE.md", "two\n")
	r.save()
	d := r.diff()
	for _, file := range d.Files {
		if (file.Blocked == "") != (file.Path == ".claude/CLAUDE.md") {
			t.Errorf("%s blocked: %q", file.Path, file.Blocked)
		}
	}
	if len(d.Files) != 7 {
		t.Errorf("%d files", len(d.Files))
	}
}

func TestDiffShowsVerdictsByContent(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", numbered(40, nil))
	r := f.start()
	r.propose(".claude/CLAUDE.md", numbered(40, map[int]string{20: "twenty\n"}))
	r.save()
	h := r.diff().Files[0].Hunks[0]
	if err := improve.UpdateRun(context.Background(), r.ID, func(run *improve.Run) error {
		run.Verdicts = []improve.Verdict{{Path: ".claude/CLAUDE.md", Hunk: 1, Verdict: improve.Rejected, ID: h.ID}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The user asks for something else, above it: what was change 1 is now 2.
	r.propose(".claude/CLAUDE.md", numbered(40, map[int]string{2: "two\nand more\n", 20: "twenty\n"}))
	r.save()
	hunks := r.diff().Files[0].Hunks
	if len(hunks) != 2 || hunks[0].Verdict != "" || hunks[1].Verdict != improve.Rejected {
		t.Errorf("%+v", hunks)
	}
}

func TestDiffOfNoRun(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{"2026-W01", "main", "../x", "--output=x"} {
		if _, err := f.Diff(context.Background(), id); err == nil {
			t.Errorf("%q has a diff", id)
		}
	}
	f.commit()
	if _, err := f.Diff(context.Background(), "2026-W01"); err == nil || !strings.Contains(err.Error(), "no run 2026-W01") {
		t.Errorf("%v", err)
	}
}

// A new file of a million lines is one part, and taking it apart is quick:
// adding each line to the text so far took minutes.
func TestPartsOfABigChange(t *testing.T) {
	const lines = 1 << 20
	header := fmt.Sprintf("@@ -0,0 +1,%d @@", lines)
	raw := header + "\n" + strings.Repeat("+x\n", lines)
	began := time.Now()
	parts := Hunk{Header: header, raw: []byte(raw), kind: someLines}.parts()
	if len(parts) != 1 || parts[0].From != 0 || parts[0].Count != 0 || parts[0].Text != strings.Repeat("x\n", lines) {
		t.Fatalf("%d parts", len(parts))
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
}
