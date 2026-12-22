package improvements

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeImprove is the `inout improve` commands, answering from memory.
type fakeImprove struct {
	diffs   map[string]Diff
	diffErr error
	reads   int
	applied []Choice
	answer  Applied
	err     error
	after   func() // runs as an apply is answered
}

func (f *fakeImprove) Diff(id string) (Diff, error) {
	f.reads++
	if f.diffErr != nil {
		return Diff{}, f.diffErr
	}
	d, ok := f.diffs[id]
	if !ok {
		return Diff{}, errors.New("no run " + id)
	}
	return d, nil
}

func (f *fakeImprove) Apply(_ string, c Choice) (Applied, error) {
	f.applied = append(f.applied, c)
	if f.after != nil {
		f.after()
	}
	return f.answer, f.err
}

// writeRun makes a run's folder in dir from what run.json and summary.md
// hold; a summary of "" is no file.
func writeRun(t *testing.T, dir string, r Run, summary string) {
	t.Helper()
	at := filepath.Join(dir, r.ID)
	if err := os.MkdirAll(at, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(at, "run.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if summary != "" {
		if err := os.WriteFile(filepath.Join(at, "summary.md"), []byte(summary), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func hunk(n int, id, header, body string) Hunk {
	return Hunk{Hunk: n, ID: id, Header: header, Text: header + "\n" + body}
}

// sampleDiff is three changes to CLAUDE.md, one to a role and one to
// settings.json.
func sampleDiff(id string) Diff {
	return Diff{ID: id, Base: "aaa", Head: "abc", Files: []File{
		{Path: ".claude/CLAUDE.md", Status: "modified", Hunks: []Hunk{
			hunk(1, "c1", "@@ -12,2 +12,3 @@ ## Writing", " Never do:\n - Filler\n+- Em-dashes in commit messages, just use a hyphen\n"),
			hunk(2, "c2", "@@ -40,2 +41,3 @@ ## Talking", " Lead with the answer.\n-Use tables.\n+Use tables for lists of three or more things that have the same parts, and prose for everything else so it can be read aloud.\n+Say what happens next.\n"),
			hunk(3, "c3", "@@ -60,1 +62,2 @@ ## Testing", " Run the tests.\n+Run them after each edit without being asked.\n"),
		}},
		{Path: ".config/inout/roles/builder.md", Status: "modified", Hunks: []Hunk{
			hunk(1, "b1", "@@ -5,1 +5,2 @@", " Build it.\n+Run the tests before saying it is done.\n"),
		}},
		{Path: ".claude/settings.json", Status: "modified", CloserLook: true, Hunks: []Hunk{
			hunk(1, "s1", "@@ -3,1 +3,2 @@", "   \"allow\": [\n+    \"Bash(make test)\",\n"),
		}},
	}}
}

const sampleSummary = `## Highlights
- Em-dashes kept being taken out by hand: the writing rule now covers commit messages
- Tests were asked for after each edit: the builder role now runs them
## Changes
- ` + "`.claude/CLAUDE.md`" + ` hunk 1: Em-dashes were corrected in several sessions.
- ` + "`.config/inout/roles/builder.md`" + ` hunk 1: Asked for in most build sessions.
## Not changed
- A hook that runs the tests
`

func readyRun(id, started string) Run {
	return Run{ID: id, State: "ready", Started: started, Finished: strings.Replace(started, "T09:03", "T09:41", 1), Session: Session{Tab: "t9"}}
}

func read(t *testing.T, dir string, im Improve) Review {
	t.Helper()
	r, err := readReview(dir, im, keep{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNewestFinishedRunIsShown(t *testing.T) {
	dir := t.TempDir()
	// The names sort the other way round to the dates.
	writeRun(t, dir, readyRun("2026-W9", "2026-02-24T09:03:00Z"), "")
	writeRun(t, dir, readyRun("2026-W52", "2026-12-22T09:03:00Z"), "")
	im := &fakeImprove{diffs: map[string]Diff{"2026-W52": sampleDiff("2026-W52")}}
	r := read(t, dir, im)
	if r.Run == nil || r.Run.ID != "2026-W52" || r.Newer != nil {
		t.Fatalf("shown %+v, newer %+v", r.Run, r.Newer)
	}
	if len(r.Diff.Files) != 3 {
		t.Errorf("%d files", len(r.Diff.Files))
	}
}

func TestRunningRunIsNewer(t *testing.T) {
	dir := t.TempDir()
	writeRun(t, dir, readyRun("2026-W51", "2026-12-15T09:03:00Z"), "")
	writeRun(t, dir, Run{ID: "2026-W52", State: "analysing", Started: "2026-12-22T09:03:00Z"}, "")
	im := &fakeImprove{diffs: map[string]Diff{"2026-W51": sampleDiff("2026-W51"),
		"2026-W52": {Files: []File{{Path: "x", Hunks: []Hunk{{Hunk: 1}, {Hunk: 2}}}}}}}
	r := read(t, dir, im)
	if r.Run.ID != "2026-W51" || r.Newer == nil || r.Newer.ID != "2026-W52" || r.NewerChanges != 2 {
		t.Fatalf("shown %+v, newer %+v with %d", r.Run, r.Newer, r.NewerChanges)
	}
	// A run too new to have a diff still counts.
	delete(im.diffs, "2026-W52")
	if r = read(t, dir, im); r.Newer == nil || r.NewerChanges != -1 {
		t.Errorf("newer %+v with %d", r.Newer, r.NewerChanges)
	}
}

func TestFailedRunIsNewer(t *testing.T) {
	dir := t.TempDir()
	writeRun(t, dir, Run{ID: "2026-W52", State: "failed", Started: "2026-12-22T09:03:00Z", Error: "no digest"}, "")
	r := read(t, dir, &fakeImprove{})
	if r.Run != nil || r.Newer == nil || r.Newer.Error != "no digest" {
		t.Fatalf("shown %+v, newer %+v", r.Run, r.Newer)
	}
}

func TestDiscardedRunIsSkipped(t *testing.T) {
	dir := t.TempDir()
	writeRun(t, dir, Run{ID: "2026-W52", State: "discarded", Started: "2026-12-22T09:03:00Z"}, "")
	if r := read(t, dir, &fakeImprove{}); r.Run != nil || r.Newer != nil {
		t.Fatalf("shown %+v, newer %+v", r.Run, r.Newer)
	}
}

func TestNoRuns(t *testing.T) {
	if r := read(t, filepath.Join(t.TempDir(), "none"), &fakeImprove{}); r.Run != nil || r.Newer != nil {
		t.Fatalf("shown %+v, newer %+v", r.Run, r.Newer)
	}
}

func TestFolderWithoutRunJSONIsSkipped(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "2026-W52"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := read(t, dir, &fakeImprove{}); r.Run != nil || r.Newer != nil {
		t.Fatalf("shown %+v, newer %+v", r.Run, r.Newer)
	}
}

// A run.json that can't be read is left out and named, unless it's the run
// being reviewed: then it's an error, so what was up stays up.
func TestBrokenRunJSON(t *testing.T) {
	dir := t.TempDir()
	writeRun(t, dir, readyRun("2026-W52", "2026-12-22T09:03:00Z"), "")
	writeRun(t, dir, Run{ID: "2026-W10"}, "")
	if err := os.WriteFile(filepath.Join(dir, "2026-W10", "run.json"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	im := &fakeImprove{diffs: map[string]Diff{"2026-W52": sampleDiff("2026-W52")}}
	r := read(t, dir, im)
	if r.Run == nil || r.Run.ID != "2026-W52" || !reflect.DeepEqual(r.Broken, []string{"2026-W10"}) {
		t.Errorf("shown %+v, broken %v", r.Run, r.Broken)
	}
	if _, err := readReview(dir, im, keep{id: "2026-W10", stay: true}); err == nil {
		t.Error("no error for the run being reviewed")
	}
	if r, err := readReview(dir, im, keep{id: "2026-W10"}); err != nil || r.Run == nil || r.Run.ID != "2026-W52" {
		t.Errorf("with nothing marked: %+v, %v", r.Run, err)
	}
}

func TestSummary(t *testing.T) {
	h, why := parseSummary(sampleSummary)
	if len(h) != 2 || !strings.HasPrefix(h[0], "Em-dashes kept") {
		t.Errorf("highlights %q", h)
	}
	want := map[Ref]string{
		{".claude/CLAUDE.md", 1}:              "Em-dashes were corrected in several sessions.",
		{".config/inout/roles/builder.md", 1}: "Asked for in most build sessions.",
	}
	if !reflect.DeepEqual(why, want) {
		t.Errorf("why %v", why)
	}
}

func TestHighlightsAtMostFive(t *testing.T) {
	s := "# Week\n\n## Highlights\n\n"
	for i := range 7 {
		s += fmt.Sprintf("* point %d\n  carried on\n", i)
	}
	h, _ := parseSummary(s)
	if len(h) != 5 || h[0] != "point 0 carried on" {
		t.Errorf("highlights %q", h)
	}
}

// Two changes with the same content have the same id, and each still has a
// key of its own.
func TestSameChangeTwiceHasTwoKeys(t *testing.T) {
	d := Diff{Files: []File{{Path: "a", Hunks: []Hunk{{Hunk: 1, ID: "x"}, {Hunk: 2, ID: "x"}, {Hunk: 3, ID: "y"}}}, {Path: "b", Hunks: []Hunk{{Hunk: 1, ID: "x"}}}}}
	seen := map[string]bool{}
	for _, c := range changes(d) {
		seen[c.key] = true
	}
	if len(seen) != 4 {
		t.Errorf("%d keys for 4 changes: %v", len(seen), seen)
	}
}

func TestWriteFocus(t *testing.T) {
	dir := t.TempDir()
	writeRun(t, dir, readyRun("2026-W52", "2026-12-22T09:03:00Z"), "")
	want := Focus{Path: ".claude/CLAUDE.md", Hunk: 2, Header: "@@ -40,2 +41,3 @@ ## Talking"}
	if err := writeFocus(dir, "2026-W52", want); err != nil {
		t.Fatal(err)
	}
	if got := readFocus(t, dir, "2026-W52"); got != want {
		t.Errorf("focus %+v", got)
	}
	left, _ := os.ReadDir(filepath.Join(dir, "2026-W52"))
	if len(left) != 2 {
		t.Errorf("left %v", left)
	}
}

func readFocus(t *testing.T, dir, id string) Focus {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, id, "focus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f Focus
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// A heading inside a section doesn't end it: inout improve ready lets one
// through, so the reasons under it have to show.
func TestSubHeadingsKeepTheReasons(t *testing.T) {
	_, why := parseSummary("## Highlights\n- one\n\n## Changes\n\n### CLAUDE.md\n- `.claude/CLAUDE.md` hunk 1: \x1b[31mruns\x1b[0m the tests\n")
	if want := map[Ref]string{{".claude/CLAUDE.md", 1}: "runs the tests"}; !reflect.DeepEqual(why, want) {
		t.Errorf("why %v", why)
	}
}
