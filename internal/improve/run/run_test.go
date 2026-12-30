package run

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/repo"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// world is a Runner in a made-up home with a clock, a session and
// notifications that are the test's.
type world struct {
	*Runner
	t      *testing.T
	now    time.Time
	set    settings.Settings
	setErr error
	tab    Tab
	opened []Opening
	openAs error
	closed []string
	said   []string
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("INOUT_INSTRUCTIONS_HOME", home)
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	put(t, filepath.Join(home, ".claude/CLAUDE.md"), "# Rules\n"+strings.Repeat("line\n", 30))
	put(t, filepath.Join(home, ".claude/projects/-x/s1.jsonl"),
		`{"type":"user","uuid":"u1","sessionId":"s1","timestamp":"2026-12-20T10:00:00Z","cwd":"/x","message":{"role":"user","content":"please run the tests again"}}`+"\n")
	w := &world{t: t, now: at(t, "UTC", "2026-12-16 12:00"), set: settings.Settings{Prefix: "ctrl+b", Improvements: weekly}}
	w.Runner = &Runner{
		Now:      func() time.Time { return w.now },
		Settings: func() (settings.Settings, error) { return w.set, w.setErr },
		Open: func(o Opening) (improve.Session, error) {
			if w.openAs != nil {
				return improve.Session{}, w.openAs
			}
			w.opened = append(w.opened, o)
			w.tab = Tab{Open: true, Begun: true, Working: true, Changed: w.now}
			return improve.Session{Tab: "t1", Project: "weekly-improvements", Key: o.Key}, nil
		},
		Look:   func(string) Tab { return w.tab },
		Close:  func(tab string) { w.closed = append(w.closed, tab) },
		Notify: func(text string) { w.said = append(w.said, text) },
	}
	return w
}

func (w *world) tick() { w.t.Helper(); w.Tick(context.Background()) }

// pass ticks once a minute for d.
func (w *world) pass(d time.Duration) {
	w.t.Helper()
	for range int(d / time.Minute) {
		w.now = w.now.Add(time.Minute)
		w.tick()
	}
}

func (w *world) run(id string) improve.Run {
	w.t.Helper()
	r, err := improve.ReadRun(id)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// lastSaid is the last notification, which must be the nth.
func (w *world) lastSaid(n int) string {
	w.t.Helper()
	if len(w.said) != n {
		w.t.Fatalf("notifications: %q, want %d", w.said, n)
	}
	return w.said[n-1]
}

// started is a world whose week-52 run has just started.
func started(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 09:00")
	w.tick()
	if len(w.opened) != 1 {
		t.Fatalf("no session: %q", w.said)
	}
	return w
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

const goodSummary = "## Highlights\n- Tests get asked for twice, so the rule says to run them.\n\n## Changes\n- `.claude/CLAUDE.md` hunk 1: says to run the tests\n\n## Not changed\n"

// propose does what the session does: a change, committed, and a summary.
func propose(t *testing.T, id string) {
	t.Helper()
	dir := paths.ImprovementRun(id)
	put(t, filepath.Join(dir, "tree/.claude/CLAUDE.md"), "# Rules\nRun the tests.\n"+strings.Repeat("line\n", 30))
	git(t, filepath.Join(dir, "tree"), "add", "-A")
	git(t, filepath.Join(dir, "tree"), "commit", "-qm", "Say to run the tests")
	put(t, filepath.Join(dir, "summary.md"), goodSummary)
}

func TestARunFromStartToReady(t *testing.T) {
	w := newWorld(t)
	w.tick()
	if len(w.opened)+len(w.said) != 0 {
		t.Fatalf("a run started the moment InOut was installed: %v %v", w.opened, w.said)
	}
	w.now = at(t, "UTC", "2026-12-21 08:59")
	w.tick()
	if len(w.opened) != 0 {
		t.Fatal("started before it was due")
	}
	w.now = at(t, "UTC", "2026-12-21 09:00")
	w.tick()
	const id = "2026-W52"
	r := w.run(id)
	if r.State != improve.Analysing || r.Base == "" || r.Started == nil || !r.Started.Equal(w.now) ||
		r.Session != (improve.Session{Tab: "t1", Project: "weekly-improvements", Key: "W52"}) {
		t.Fatalf("%+v", r)
	}
	digest, err := os.ReadFile(filepath.Join(paths.ImprovementRun(id), "digest.md"))
	if err != nil || !strings.Contains(string(digest), "Sessions: 1") {
		t.Fatalf("%v: %s", err, digest)
	}
	o := w.opened[0]
	if o.Key != "W52" || o.Title != "Weekly improvements 2026-W52" || o.Cwd != paths.Improvements() ||
		!strings.Contains(o.Prompt, paths.ImprovementRun(id)) || !strings.Contains(o.Prompt, "inout improve ready 2026-W52") {
		t.Fatalf("%+v", o)
	}
	if got := w.lastSaid(1); !strings.Contains(got, "reading your week") {
		t.Fatal(got)
	}
	propose(t, id)
	if _, err := Ready(context.Background(), id, w.now); err != nil {
		t.Fatal(err)
	}
	r = w.run(id)
	if r.State != improve.Ready || r.Finished == nil || r.Head == "" || r.Head == r.Base {
		t.Fatalf("%+v", r)
	}
	w.pass(3 * time.Minute)
	if got := w.lastSaid(2); got != "Weekly improvements: 1 change to review. ctrl+b I, or Improvements in the global float (ctrl+|)" {
		t.Fatal(got)
	}
	// The rest of the week, nothing.
	w.now = at(t, "UTC", "2026-12-27 23:00")
	w.tick()
	w.lastSaid(2)
}

func TestReadyIsSaidOnceAcrossARestart(t *testing.T) {
	w := started(t)
	propose(t, "2026-W52")
	if _, err := Ready(context.Background(), "2026-W52", w.now); err != nil {
		t.Fatal(err)
	}
	old := w.Runner
	w.Runner = &Runner{Now: old.Now, Settings: old.Settings, Open: old.Open, Look: old.Look, Close: old.Close, Notify: old.Notify}
	w.pass(2 * time.Minute)
	w.lastSaid(2)
}

func TestAnUnreviewedRunHoldsTheNextOne(t *testing.T) {
	w := started(t)
	propose(t, "2026-W52")
	if _, err := Ready(context.Background(), "2026-W52", w.now); err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.now = at(t, "UTC", "2026-12-28 09:00")
	w.pass(5 * time.Minute)
	if got := w.lastSaid(3); !strings.Contains(got, "still waiting") || len(w.opened) != 1 {
		t.Fatalf("%q, %d opened", got, len(w.opened))
	}
	if _, err := w.Start(context.Background(), false, true); err == nil || !strings.Contains(err.Error(), "waiting") {
		t.Fatal(err)
	}
	// Reviewed: the week's run starts, and the old session is closed.
	if err := improve.UpdateRun(context.Background(), "2026-W52", func(r *improve.Run) error { r.State = improve.Applied; return nil }); err != nil {
		t.Fatal(err)
	}
	w.tick()
	if len(w.opened) != 2 || len(w.closed) != 1 || w.opened[1].Key != "W53" {
		t.Fatalf("%+v, closed %v", w.opened, w.closed)
	}
}

func TestForce(t *testing.T) {
	w := newWorld(t)
	w.tick()
	if _, err := w.Start(context.Background(), false, true); err == nil || !strings.Contains(err.Error(), "Monday 21 December at 09:00") {
		t.Fatal(err)
	}
	id, err := w.Start(context.Background(), true, true)
	if err != nil || id != "2026-W51" {
		t.Fatal(id, err)
	}
	if _, err := w.Start(context.Background(), true, true); err == nil || !strings.Contains(err.Error(), "still going") {
		t.Fatal(err)
	}
	propose(t, id)
	if _, err := Ready(context.Background(), id, w.now); err != nil {
		t.Fatal(err)
	}
	id, err = w.Start(context.Background(), true, true)
	if err != nil || id != "2026-W51-2" || w.opened[1].Key != "W51b" || len(w.closed) != 0 {
		t.Fatal(id, err, w.opened, w.closed)
	}
}

func TestFailures(t *testing.T) {
	t.Run("the session doesn't open", func(t *testing.T) {
		w := newWorld(t)
		w.tick()
		w.openAs = errors.New("no role improver")
		w.now = at(t, "UTC", "2026-12-21 09:00")
		w.tick()
		r := w.run("2026-W52")
		if r.State != improve.Failed || !strings.Contains(r.Error, "no role improver") {
			t.Fatalf("%+v", r)
		}
		if got := w.lastSaid(1); !strings.Contains(got, "didn't finish") || !strings.Contains(got, "tries again tomorrow") {
			t.Fatal(got)
		}
		w.openAs = nil
		w.pass(time.Hour)
		if len(w.opened) != 0 {
			t.Fatal("tried again the same day")
		}
		w.now = at(t, "UTC", "2026-12-22 09:00")
		w.tick()
		if len(w.opened) != 1 || w.opened[0].Key != "W52b" {
			t.Fatalf("%+v", w.opened)
		}
	})
	t.Run("the digest can't be written", func(t *testing.T) {
		w := newWorld(t)
		w.tick()
		projects := filepath.Join(os.Getenv("HOME"), ".claude/projects")
		if err := os.Chmod(projects, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(projects, 0o755) })
		w.now = at(t, "UTC", "2026-12-21 09:00")
		w.tick()
		if r := w.run("2026-W52"); r.State != improve.Failed || r.Error == "" {
			t.Fatalf("%+v", r)
		}
		w.lastSaid(1)
	})
	t.Run("the repo can't be used", func(t *testing.T) {
		w := newWorld(t)
		w.tick()
		put(t, paths.Instructions(), "not a folder")
		w.now = at(t, "UTC", "2026-12-21 09:00")
		w.pass(5 * time.Minute)
		if got := w.lastSaid(1); !strings.Contains(got, "didn't start") {
			t.Fatal(got)
		}
	})
	t.Run("InOut stopped during the digest", func(t *testing.T) {
		w := started(t)
		if err := improve.UpdateRun(context.Background(), "2026-W52", func(r *improve.Run) error { r.State = improve.Digesting; return nil }); err != nil {
			t.Fatal(err)
		}
		w.tick()
		if r := w.run("2026-W52"); r.State != improve.Failed {
			t.Fatalf("%+v", r)
		}
		w.lastSaid(2)
	})
}

func TestQuiet(t *testing.T) {
	const id = "2026-W52"
	t.Run("idle for two hours fails, and a late finish still counts", func(t *testing.T) {
		w := started(t)
		w.tab.Working = false
		w.pass(119 * time.Minute)
		if r := w.run(id); r.State != improve.Analysing {
			t.Fatalf("too soon: %+v", r)
		}
		w.pass(3 * time.Minute)
		if r := w.run(id); r.State != improve.Failed || r.Error == "" {
			t.Fatalf("%+v", r)
		}
		w.lastSaid(2)
		propose(t, id)
		if _, err := Ready(context.Background(), id, w.now); err != nil {
			t.Fatal(err)
		}
		w.tick()
		if r := w.run(id); r.State != improve.Ready || r.Error != "" || !strings.Contains(w.lastSaid(3), "1 change") {
			t.Fatalf("%+v %q", r, w.said)
		}
	})
	t.Run("working with a changing screen", func(t *testing.T) {
		w := started(t)
		for range 5 {
			w.pass(time.Hour)
			w.tab.Changed = w.now
		}
		if r := w.run(id); r.State != improve.Analysing {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("waiting on Ash", func(t *testing.T) {
		w := started(t)
		w.tab.Working, w.tab.Waiting = false, true
		w.pass(5 * time.Hour)
		if r := w.run(id); r.State != improve.Analysing {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("the Mac slept", func(t *testing.T) {
		w := started(t)
		w.pass(time.Minute)
		w.now = w.now.Add(10 * time.Hour)
		w.tick()
		if r := w.run(id); r.State != improve.Analysing {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("its tab was closed", func(t *testing.T) {
		w := started(t)
		w.tab = Tab{}
		w.pass(3 * time.Hour)
		if r := w.run(id); r.State != improve.Failed {
			t.Fatalf("%+v", r)
		}
	})
}

func TestDisabledAndUnreadable(t *testing.T) {
	w := newWorld(t)
	w.set.Improvements.Enabled = false
	w.tick()
	w.now = at(t, "UTC", "2026-12-30 09:00")
	w.tick()
	if len(w.opened) != 0 {
		t.Fatal("ran while switched off")
	}
	w.set.Improvements.Enabled = true
	put(t, lastFile(), "{broken")
	w.tick()
	if len(w.opened) != 0 {
		t.Fatal("an unreadable last-run.json set off a run")
	}
	w.now = at(t, "UTC", "2027-01-04 09:00")
	w.tick()
	if len(w.opened) != 1 {
		t.Fatal("it never ran again")
	}
}

func TestSettingsThatCantBeReadStartNothing(t *testing.T) {
	w := newWorld(t)
	w.tick()
	w.now, w.setErr = at(t, "UTC", "2026-12-21 09:00"), errors.New("broken")
	w.tick()
	if len(w.opened) != 0 {
		t.Fatal("started a run on settings nobody could read")
	}
}

func TestReadyRefuses(t *testing.T) {
	const id = "2026-W52"
	for name, c := range map[string]struct {
		spoil func(t *testing.T, dir string)
		want  string
	}{
		"no summary": {func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "summary.md")) }, "summary.md"},
		"no highlights": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "summary.md"), strings.Replace(goodSummary, "Highlights", "Notes", 1))
		}, "Highlights"},
		"six highlights": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "summary.md"), strings.Replace(goodSummary, "- Tests", strings.Repeat("- x\n", 5)+"- Tests", 1))
		}, "five"},
		"a change unnamed": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "summary.md"), strings.Replace(goodSummary, "hunk 1", "hunk 2", 1))
		}, "`.claude/CLAUDE.md` hunk 1"},
		"a line too many": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "summary.md"), strings.Replace(goodSummary, "\n\n## Not", "\n- `a.md` hunk 1: gone\n\n## Not", 1))
		}, "`a.md` hunk 1"},
		"not committed":      {func(t *testing.T, dir string) { put(t, filepath.Join(dir, "tree/.claude/CLAUDE.md"), "x\n") }, "commit"},
		"a new file outside": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, "tree/.claude/skills/x/SKILL.md"), "x\n") }, "commit"},
	} {
		t.Run(name, func(t *testing.T) {
			w := started(t)
			propose(t, id)
			c.spoil(t, paths.ImprovementRun(id))
			if _, err := Ready(context.Background(), id, w.now); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%v, want %q", err, c.want)
			}
			if r := w.run(id); r.State != improve.Analysing {
				t.Fatalf("%+v", r)
			}
		})
	}
	t.Run("discarded stays so", func(t *testing.T) {
		w := started(t)
		propose(t, id)
		if err := improve.UpdateRun(context.Background(), id, func(r *improve.Run) error { r.State = improve.Discarded; return nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := Ready(context.Background(), id, w.now); err == nil || w.run(id).State != improve.Discarded {
			t.Fatal(err)
		}
	})
	t.Run("no such run", func(t *testing.T) {
		newWorld(t)
		if _, err := Ready(context.Background(), id, time.Now()); err == nil {
			t.Fatal("no error")
		}
	})
}

func TestNothingProposed(t *testing.T) {
	w := started(t)
	put(t, filepath.Join(paths.ImprovementRun("2026-W52"), "summary.md"), "## Highlights\n- A quiet week.\n\n## Changes\n")
	n, err := Ready(context.Background(), "2026-W52", w.now)
	if err != nil || n != 0 || w.run("2026-W52").State != improve.Applied {
		t.Fatal(n, err, w.run("2026-W52"))
	}
	w.tick()
	if got := w.lastSaid(2); !strings.Contains(got, "nothing to change") {
		t.Fatal(got)
	}
}

func TestDigestGoesBackToTheLastRun(t *testing.T) {
	now := at(t, "UTC", "2026-12-21 09:00")
	for last, want := range map[string]time.Duration{
		"2026-12-18 09:00": 7 * 24 * time.Hour, // never less than a week
		"2026-12-07 09:00": 14 * 24 * time.Hour,
		"2026-06-01 09:00": 28 * 24 * time.Hour, // nor more than four
	} {
		if got := now.Sub(digestFrom(now, Last{ID: "2026-W01", At: at(t, "UTC", last)})); got != want {
			t.Errorf("last run %s: %v, want %v", last, got, want)
		}
	}
	if got := now.Sub(digestFrom(now, Last{At: at(t, "UTC", "2026-06-01 09:00")})); got != 7*24*time.Hour {
		t.Errorf("no run yet: %v", got)
	}
}

func TestOldDigestsGo(t *testing.T) {
	w := newWorld(t)
	for i := range 10 {
		id := "2026-W" + string(rune('1'+i/9)) + string(rune('0'+i%9))
		when := w.now.Add(time.Duration(i-20) * 7 * 24 * time.Hour)
		if err := improve.UpdateRun(context.Background(), id, func(r *improve.Run) error { r.State, r.Started = improve.Applied, &when; return nil }); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(paths.ImprovementRun(id), "digest.md"), "x")
		put(t, filepath.Join(paths.ImprovementRun(id), "summary.md"), "x")
	}
	if _, err := w.Start(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
	digests, _ := filepath.Glob(filepath.Join(paths.Improvements(), "runs/*/digest.md"))
	summaries, _ := filepath.Glob(filepath.Join(paths.Improvements(), "runs/*/summary.md"))
	if len(digests) != 8 || len(summaries) != 10 {
		t.Fatalf("%d digests, %d summaries", len(digests), len(summaries))
	}
}

func TestStatus(t *testing.T) {
	w := newWorld(t)
	s, err := ReadStatus(context.Background(), w.now, weekly)
	if err != nil || s.ID != "" || s.Next == nil || !s.Next.Equal(at(t, "UTC", "2026-12-21 09:00")) {
		t.Fatalf("%+v %v", s, err)
	}
	w = started(t)
	propose(t, "2026-W52")
	if _, err := Ready(context.Background(), "2026-W52", w.now); err != nil {
		t.Fatal(err)
	}
	s, err = ReadStatus(context.Background(), w.now, settings.Improvements{})
	if err != nil || s.ID != "2026-W52" || s.State != improve.Ready || s.Files != 1 || s.Changes != 1 || s.Accepted != 0 || s.Next != nil {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestARunThatCantBeReadIsSaidAndLetGo(t *testing.T) {
	w := started(t)
	put(t, filepath.Join(paths.ImprovementRun("2026-W52"), "run.json"), "{broken")
	w.pass(3 * time.Minute)
	w.lastSaid(1) // it may be passing
	w.pass(3 * time.Minute)
	if got := w.lastSaid(2); !strings.Contains(got, "2026-W52") || !strings.Contains(got, "can't be read") {
		t.Fatal(got)
	}
	w.now = at(t, "UTC", "2026-12-28 09:00")
	w.tick()
	if len(w.opened) != 2 {
		t.Fatalf("next week's run never started: %q", w.said)
	}
}

func TestReadyIsSaidWhenItsChangesCantBeCounted(t *testing.T) {
	w := started(t)
	if err := improve.UpdateRun(context.Background(), "2026-W52", func(r *improve.Run) error { r.State = improve.Ready; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(paths.Instructions()); err != nil {
		t.Fatal(err)
	}
	w.pass(3 * time.Minute)
	if got := w.lastSaid(2); !strings.Contains(got, "to review") {
		t.Fatal(got)
	}
	if _, err := w.Start(context.Background(), true, true); err != nil {
		t.Fatalf("--force was refused: %v", err)
	}
}

func TestStoppingPartWayIsntAFailedTry(t *testing.T) {
	w := newWorld(t)
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 09:00")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w.Tick(ctx)
	if len(w.said)+len(w.opened) != 0 {
		t.Fatalf("%q", w.said)
	}
	w.now = w.now.Add(time.Minute)
	w.tick()
	if len(w.opened) != 1 {
		t.Fatal("the next server didn't start it")
	}
}

func TestStoppedBeforeRunJSONWasWritten(t *testing.T) {
	w := started(t)
	l, err := readLast()
	if err != nil {
		t.Fatal(err)
	}
	l.Current = Seen{ID: "2026-W52", State: improve.Digesting}
	if err := errors.Join(l.save(), os.Remove(filepath.Join(paths.ImprovementRun("2026-W52"), "run.json"))); err != nil {
		t.Fatal(err)
	}
	w.pass(2 * time.Minute)
	if got := w.lastSaid(2); !strings.Contains(got, "didn't start") {
		t.Fatal(got)
	}
}

func TestASessionThatNeverBegins(t *testing.T) {
	w := started(t)
	w.tab.Begun, w.tab.Working = false, false
	w.pass(23 * time.Hour)
	if r := w.run("2026-W52"); r.State != improve.Analysing {
		t.Fatalf("%+v", r)
	}
	if got := w.lastSaid(2); !strings.Contains(got, "W52") || !strings.Contains(got, "trust") {
		t.Fatal(got)
	}
	// A day on it's given up, so it can't hold up later weeks.
	w.pass(2 * time.Hour)
	if r := w.run("2026-W52"); r.State != improve.Failed || !strings.Contains(r.Error, "never began") {
		t.Fatalf("%+v", r)
	}
	// The next try is a day after that, as it says.
	if got := w.lastSaid(3); !strings.Contains(got, "tries again tomorrow") || len(w.opened) != 1 {
		t.Fatalf("%q, %d opened", got, len(w.opened))
	}
	w.pass(22 * time.Hour)
	if len(w.opened) != 1 {
		t.Fatal("tried again the same day")
	}
	w.pass(2 * time.Hour)
	if len(w.opened) != 2 {
		t.Fatalf("%d opened", len(w.opened))
	}
}

func TestARestoredSessionHasBegun(t *testing.T) {
	w := started(t)
	w.tick()
	w.tab.Begun, w.tab.Working = false, false // the Mac restarted: InOut knows nothing of its Claude yet
	w.pass(3 * time.Hour)
	if r := w.run("2026-W52"); r.State != improve.Failed || strings.Contains(strings.Join(w.said, " "), "trust") {
		t.Fatalf("%+v %q", r, w.said)
	}
}

func TestOnlyBlockedChangesAreSaid(t *testing.T) {
	const id = "2026-W52"
	w := started(t)
	tree := filepath.Join(paths.ImprovementRun(id), "tree")
	put(t, filepath.Join(tree, ".claude/skills/x/my-token.md"), "x\n")
	git(t, tree, "add", "-Af")
	git(t, tree, "commit", "-qm", "A file InOut won't take")
	put(t, filepath.Join(paths.ImprovementRun(id), "summary.md"), "## Highlights\n- x\n\n## Changes\n- `.claude/skills/x/my-token.md` hunk 1: x\n")
	if _, err := Ready(context.Background(), id, w.now); err == nil || !strings.Contains(err.Error(), "my-token.md: its name looks like a secret") {
		t.Fatal(err)
	}
	// One can still get there: the list of tracked files can change later.
	if err := improve.UpdateRun(context.Background(), id, func(r *improve.Run) error { r.State = improve.Applied; return nil }); err != nil {
		t.Fatal(err)
	}
	w.tick()
	if got := w.lastSaid(2); !strings.Contains(got, "can't be applied") {
		t.Fatal(got)
	}
}

func TestARunFromAClockThatWasAheadIsntTheNewest(t *testing.T) {
	w := started(t)
	ahead := at(t, "UTC", "2030-01-01 12:00")
	if err := improve.UpdateRun(context.Background(), "2030-W01", func(r *improve.Run) error { r.State, r.Started = improve.Applied, &ahead; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := newest(w.now); err != nil || got.ID != "2026-W52" {
		t.Fatal(got.ID, err)
	}
}

func TestAFailedRunIsReplacedByTheNext(t *testing.T) {
	w := started(t)
	propose(t, "2026-W52")
	w.tab.Working = false
	w.pass(3 * time.Hour)
	w.now = at(t, "UTC", "2026-12-22 12:00")
	w.tick()
	if len(w.opened) != 2 {
		t.Fatalf("%q", w.said)
	}
	if _, err := Ready(context.Background(), "2026-W52", w.now); err == nil || !strings.Contains(err.Error(), "2026-W52-2") {
		t.Fatal(err)
	}
}

func TestReadyAgainAfterEverythingIsAnswered(t *testing.T) {
	const id = "2026-W52"
	w := started(t)
	propose(t, id)
	if n, err := Ready(context.Background(), id, w.now); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := repo.Open().Apply(context.Background(), id, repo.Choice{All: true}); err != nil {
		t.Fatal(err)
	}
	if n, err := Ready(context.Background(), id, w.now); err != nil || n != 0 || w.run(id).State != improve.Applied {
		t.Fatal(n, err, w.run(id).State)
	}
}

func TestAClockThatWasAhead(t *testing.T) {
	w := newWorld(t)
	right := w.now
	w.now = at(t, "UTC", "2030-01-01 12:00")
	w.tick()
	w.now = right
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 09:00")
	w.tick()
	if len(w.opened) != 1 {
		t.Fatal("no run until 2030")
	}
}

// restart is the server starting again: only what's on disk is remembered.
func (w *world) restart() {
	o := w.Runner
	w.Runner = &Runner{Now: o.Now, Settings: o.Settings, Open: o.Open, Look: o.Look, Close: o.Close, Notify: o.Notify}
}

func TestRestartsDontKeepAStuckSessionAlive(t *testing.T) {
	w := started(t)
	w.tab = Tab{Open: true, Changed: w.now}
	for range 2 {
		w.pass(8 * time.Hour)
		w.restart()
		w.now = w.now.Add(16 * time.Hour)
	}
	w.tick()
	if r := w.run("2026-W52"); r.State != improve.Failed || r.Error != "its session never began" {
		t.Fatalf("%+v", r)
	}
	told := 0
	for _, s := range w.said {
		if strings.Contains(s, "hasn't begun") && strings.Contains(s, "look at W52 in") {
			told++
		}
	}
	if told != 1 {
		t.Fatalf("told %d times: %q", told, w.said)
	}
}

func TestARunStillGoingAtTheNextDueTimeIsSaid(t *testing.T) {
	w := started(t)
	w.tab = Tab{Open: true, Begun: true, Waiting: true, Changed: w.now}
	w.now = at(t, "UTC", "2026-12-28 08:59")
	w.tick()
	w.lastSaid(1)
	w.now = at(t, "UTC", "2026-12-28 09:00")
	w.pass(time.Hour)
	if got := w.lastSaid(2); !strings.Contains(got, "2026-W52 is still going") || !strings.Contains(got, "W52 in the Weekly improvements project") {
		t.Fatal(got)
	}
	w.now = at(t, "UTC", "2027-01-04 09:00")
	w.pass(time.Hour)
	w.lastSaid(3)
	if len(w.opened) != 1 {
		t.Fatalf("opened %d", len(w.opened))
	}
}

func TestARunStartedJustBeforeADueTimeIsntCalledLate(t *testing.T) {
	w := newWorld(t)
	w.tick()
	w.now = at(t, "UTC", "2026-12-21 08:00")
	if _, err := w.Start(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
	w.tab.Waiting = true
	w.pass(2 * time.Hour)
	w.lastSaid(1)
}

func TestNothingToChangeIsSaidEvenWhenItCantBeCounted(t *testing.T) {
	w := started(t)
	put(t, filepath.Join(paths.ImprovementRun("2026-W52"), "summary.md"), "## Highlights\n- quiet week\n\n## Changes\n")
	if _, err := Ready(context.Background(), "2026-W52", w.now); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(paths.Instructions()); err != nil {
		t.Fatal(err)
	}
	w.tick()
	if got := w.lastSaid(2); !strings.Contains(got, "finished") || strings.Contains(got, "ready to review") {
		t.Fatal(got)
	}
}

func TestALateFinishGoesByTheRunBeingFollowed(t *testing.T) {
	w := newWorld(t)
	w.tick()
	w.now = at(t, "UTC", "2026-12-17 09:00")
	first, err := w.Start(context.Background(), true, true)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(paths.ImprovementRun(first), "summary.md"), "## Highlights\n- quiet week\n\n## Changes\n")
	if _, err := Ready(context.Background(), first, w.now); err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.now = at(t, "UTC", "2026-12-25 09:00") // the clock is a week ahead
	second, err := w.Start(context.Background(), true, true)
	if err != nil {
		t.Fatal(err)
	}
	w.now = at(t, "UTC", "2026-12-18 09:00")
	w.tab.Working = false
	w.pass(125 * time.Minute)
	if s := w.run(second).State; s != improve.Failed {
		t.Fatal(s)
	}
	propose(t, second)
	if _, err := Ready(context.Background(), second, w.now); err != nil {
		t.Fatal(err)
	}
}

func TestTheNextDateSaidSkipsACoveredDueTime(t *testing.T) {
	w := newWorld(t)
	w.tick()
	w.now = at(t, "UTC", "2026-12-20 20:00") // Sunday night
	id, err := w.Start(context.Background(), true, true)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(paths.ImprovementRun(id), "summary.md"), "## Highlights\n- quiet week\n\n## Changes\n")
	if _, err := Ready(context.Background(), id, w.now); err != nil {
		t.Fatal(err)
	}
	w.tick()
	if _, err := w.Start(context.Background(), false, true); err == nil || !strings.Contains(err.Error(), "Monday 28 December") {
		t.Fatal(err)
	}
	s, err := ReadStatus(context.Background(), w.now, w.set.Improvements)
	if err != nil || s.Next == nil || !s.Next.Equal(at(t, "UTC", "2026-12-28 09:00")) {
		t.Fatalf("%v %v", s.Next, err)
	}
}

func TestAReopenedSessionIsFollowedUnderItsNewID(t *testing.T) {
	const id = "2026-W52"
	w := started(t)
	looked := ""
	w.Look = func(tab string) Tab { looked = tab; return w.tab }
	reopenedAs := func(tab string) {
		t.Helper()
		w.tab.ID = tab
		w.tick()
		if got := w.run(id).Session; got.Tab != tab || got.Key != "W52" {
			t.Fatalf("%+v, want tab %s", got, tab)
		}
	}
	reopenedAs("t2")
	w.tick()
	if looked != "t2" {
		t.Fatalf("looked at %s", looked)
	}
	// Ready to review: the Improvements tab goes to it by run.json too.
	propose(t, id)
	if _, err := Ready(context.Background(), id, w.now); err != nil {
		t.Fatal(err)
	}
	w.tick()
	reopenedAs("t3")
	if r := w.run(id); r.State != improve.Ready {
		t.Fatalf("%+v", r)
	}
}

func TestAClosedSessionIsGivenUpInMinutes(t *testing.T) {
	const id = "2026-W52"
	w := started(t)
	w.tick()
	w.tab = Tab{}
	w.pass(9 * time.Minute)
	if s := w.run(id).State; s != improve.Analysing {
		t.Fatalf("too soon: %s", s)
	}
	// Reopened in time, it's as if it never closed.
	w.tab = Tab{Open: true, ID: "t2", Begun: true, Working: true, Changed: w.now}
	w.tick()
	w.tab = Tab{}
	w.pass(9 * time.Minute)
	if s := w.run(id).State; s != improve.Analysing {
		t.Fatalf("the ten minutes didn't start again: %s", s)
	}
	w.pass(2 * time.Minute)
	if r := w.run(id); r.State != improve.Failed || r.Error != "its tab was closed" {
		t.Fatalf("%+v", r)
	}
	if _, err := w.Start(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
}

func TestRestartsDontKeepAQuietSessionAlive(t *testing.T) {
	const id = "2026-W52"
	for name, tab := range map[string]Tab{
		"idle": {Open: true, Begun: true},
		"hung": {Open: true, Begun: true, Working: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := started(t)
			w.tab = tab
			w.tab.Changed = w.now
			w.pass(100 * time.Minute)
			if s := w.run(id).State; s != improve.Analysing {
				t.Fatalf("too soon: %s", s)
			}
			w.restart()
			w.tab.Changed = w.now // it's when this server opened the tab
			w.pass(25 * time.Minute)
			if r := w.run(id); r.State != improve.Failed || r.Error != "its session did nothing for two hours" {
				t.Fatalf("%+v", r)
			}
		})
	}
	t.Run("working again", func(t *testing.T) {
		w := started(t)
		w.tab.Working = false
		w.pass(115 * time.Minute)
		w.restart()
		w.tab.Working = true
		for range 60 {
			w.tab.Changed = w.now
			w.pass(time.Minute)
		}
		if s := w.run(id).State; s != improve.Analysing {
			t.Fatal(s)
		}
	})
}

func TestTheDigestHasNoHiddenValue(t *testing.T) {
	w := newWorld(t)
	home := os.Getenv("HOME")
	// A folder's name is shown, and this one is a value in env too.
	put(t, filepath.Join(home, ".claude/settings.json"), `{"env": {"WORD": "madeupword"}}`)
	put(t, filepath.Join(home, ".claude/projects/-y/s2.jsonl"),
		`{"type":"user","uuid":"u2","sessionId":"s2","timestamp":"2026-12-15T10:00:00Z","cwd":"/y/madeupword","message":{"role":"user","content":"please run the tests again"}}`+"\n")
	id, err := w.Start(context.Background(), true, true)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := os.ReadFile(filepath.Join(paths.ImprovementRun(id), "digest.md"))
	if err != nil || strings.Contains(string(digest), "madeupword") || !strings.Contains(string(digest), "[hidden]") {
		t.Errorf("%v\n%s", err, digest)
	}
}
