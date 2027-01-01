package threshold

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func dec(kind, impact string, task, rec bool) *store.Decision {
	d := &store.Decision{Kind: kind, Impact: impact, IsTask: task}
	if rec {
		d.Recommendation = &store.Recommendation{}
	}
	return d
}

func TestTakes(t *testing.T) {
	impacts := []string{"easy-to-undo", "changes-outcome", "hard-to-undo", "leaves-machine", "", "unknown"}
	want := map[Step]map[string]bool{
		1: {},
		2: {"easy-to-undo": true},
		3: {"easy-to-undo": true, "changes-outcome": true},
		4: {"easy-to-undo": true, "changes-outcome": true, "hard-to-undo": true},
	}
	for step := Step(1); step <= 4; step++ {
		for _, imp := range impacts {
			if got := Takes(step, dec("choice", imp, false, true)); got != want[step][imp] {
				t.Errorf("step %d impact %q: got %v, want %v", step, imp, got, want[step][imp])
			}
		}
	}
	never := map[string]*store.Decision{
		"task":              dec("choice", "easy-to-undo", true, true),
		"question":          dec("question", "easy-to-undo", false, true),
		"no recommendation": dec("choice", "easy-to-undo", false, false),
	}
	for name, d := range never {
		if Takes(4, d) {
			t.Errorf("%s taken at step 4", name)
		}
	}
}

func TestASessionsStepIsOverItsProjects(t *testing.T) {
	dir := t.TempDir()
	s := NewSteps(dir)
	want := func(tab, project string, step Step) {
		t.Helper()
		if got := s.For(tab, project); got != step {
			t.Errorf("tab %q in %q is on %d, want %d", tab, project, got, step)
		}
	}
	want("t1", "p1", DefaultStep)
	want("", "", DefaultStep)
	if err := s.SetProject("p1", 3); err != nil {
		t.Fatal(err)
	}
	want("t1", "p1", 3)
	if err := s.SetTab("t1", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTab("top", 4); err != nil { // in no project
		t.Fatal(err)
	}
	s = NewSteps(dir)
	want("t1", "p1", 1)
	want("t2", "p1", 3)
	want("top", "", 4)
	if err := s.SetTab("t1", 0); err != nil {
		t.Fatal(err)
	}
	want("t1", "p1", 3)
	if err := s.SetProject("p1", 0); err != nil {
		t.Fatal(err)
	}
	want("t1", "p1", DefaultStep)
	projects, tabs := s.All()
	if len(projects) != 0 || len(tabs) != 1 || tabs["top"] != 4 {
		t.Errorf("all %v %v, want only the top tab's", projects, tabs)
	}
}

func TestAStepOutsideOneToFourIsRefused(t *testing.T) {
	s := NewSteps(t.TempDir())
	for _, bad := range []Step{-1, 5} {
		if s.SetProject("p", bad) == nil || s.SetTab("t", bad) == nil {
			t.Errorf("step %d was taken", bad)
		}
	}
	if s.SetProject("", 3) == nil || s.SetTab("", 3) == nil {
		t.Error("a step for nothing was taken")
	}
}

func TestAnUnreadableOrOddFileMeansNoSteps(t *testing.T) {
	for _, body := range []string{"{nope", `{"projects":{"p":9},"tabs":{"t":-2}}`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, File), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := NewSteps(dir).For("t", "p"); got != DefaultStep {
			t.Errorf("%s gave step %d", body, got)
		}
	}
}

// Steps used to be kept by the repository's folder. Each moves to the InOut
// projects of that repository, once.
func TestTheOldFileIsMovedOver(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "steps.json"), []byte(`{"/src/shop":3,"/src/odd":9,"/src/careful":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSteps(dir)
	s.Seen("t1", "p1", "/src/shop", false)
	s.Seen("t2", "p2", "/src/shop", false)
	s.Seen("top", "", "/src/shop", false)
	s.Seen("t3", "p3", "/src/odd", false)
	for _, c := range []struct {
		tab, project string
		want         Step
	}{{"t1", "p1", 3}, {"t2", "p2", 3}, {"top", "", 3}, {"t3", "p3", DefaultStep}} {
		if got := s.For(c.tab, c.project); got != c.want {
			t.Errorf("%s is on %d, want %d", c.tab, got, c.want)
		}
	}
	// Put back to the default, it stays there.
	if err := s.SetProject("p1", 0); err != nil {
		t.Fatal(err)
	}
	s = NewSteps(dir)
	s.Seen("t1", "p1", "/src/shop", false)
	if got := s.For("t1", "p1"); got != DefaultStep {
		t.Errorf("the old step came back: %d", got)
	}
	// One not seen until later may be new, so it isn't raised, only lowered.
	s.Seen("t4", "p4", "/src/shop", false)
	s.Seen("top2", "", "/src/shop", false)
	s.Seen("t5", "p5", "/src/careful", false)
	if s.For("t4", "p4") != DefaultStep || s.For("top2", "") != DefaultStep || s.For("top", "") != 3 || s.For("t5", "p5") != 1 {
		t.Error("after a restart the old steps went to the wrong ones")
	}
}

// A project in several repositories gets the lowest of what they were on, whichever
// of its tabs is seen first, and one with no step of its own was on the default.
func TestMovingTheOldStepsNeverRaisesARepository(t *testing.T) {
	for name, c := range map[string]struct {
		old  string
		want Step
	}{
		"one had none":  {`{"/b":4}`, DefaultStep},
		"one was lower": {`{"/a":1,"/b":4}`, 1},
		"both higher":   {`{"/a":3,"/b":4}`, 3},
	} {
		for _, order := range [][]string{{"/a", "/b"}, {"/b", "/a"}} {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "steps.json"), []byte(c.old), 0o600); err != nil {
				t.Fatal(err)
			}
			s := NewSteps(dir)
			for i, repo := range order {
				s.Seen(string(rune('a'+i)), "p", repo, false)
			}
			s.Seen("main", "p", "", false) // a main agent, in no repository
			if got := s.For("", "p"); got != c.want {
				t.Errorf("%s, %v first: step %d, want %d", name, order[0], got, c.want)
			}
			if err := s.SetProject("p", 4); err != nil {
				t.Fatal(err)
			}
			if s.Seen("z", "p", "/a", false); s.For("", "p") != 4 {
				t.Errorf("%s: the step set since was changed", name)
			}
		}
	}
}

// The file is the plugin's to write. An edit while it runs changes nothing, and
// is gone when it stops.
func TestAnEditToTheFileWhileRunningIsIgnored(t *testing.T) {
	dir := t.TempDir()
	s := NewSteps(dir)
	if err := s.SetTab("t1", 1); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, File), []byte(`{"tabs":{"t1":4}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.For("t1", ""); got != 1 {
		t.Errorf("the edit counted: step %d", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if got := NewSteps(dir).For("t1", ""); got != 1 {
		t.Errorf("the edit was kept: step %d", got)
	}
}

// Step 4 takes what stays on this Mac, whoever set it. What leaves always waits.
func TestNothingThatLeavesTheMachineIsTakenAtAuto(t *testing.T) {
	s := NewSteps(t.TempDir())
	if err := s.SetProject("p1", 4); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTab("own", 4); err != nil {
		t.Fatal(err)
	}
	for _, at := range []struct{ tab, project string }{{"t1", "p1"}, {"own", ""}} {
		step := s.For(at.tab, at.project)
		if step != 4 || !Takes(step, dec("choice", "changes-outcome", false, true)) {
			t.Fatalf("%+v isn't on auto", at)
		}
		if Takes(step, dec("choice", "leaves-machine", false, true)) || Takes(step, dec("go-ahead", "leaves-machine", false, true)) {
			t.Errorf("%+v took one that leaves the machine", at)
		}
	}
}

// A session asking for a higher step is never taken as its own call.
func TestAskingForAStepIsNeverTaken(t *testing.T) {
	d := dec("go-ahead", "easy-to-undo", false, true)
	d.AskStep = 4
	for step := Step(1); step <= 4; step++ {
		if Takes(step, d) {
			t.Errorf("taken at step %d", step)
		}
	}
}

func TestStepNames(t *testing.T) {
	if Decides(4) != "decides everything it can" || Decides(3) != "decides all but what's hard to undo" || Decides(1) != "decides nothing" {
		t.Fatal("names")
	}
	for s := Step(1); s <= 4; s++ {
		if Name(s) == "" || Allows(s) == "" {
			t.Errorf("step %d has no words", s)
		}
	}
}

func TestTakesNil(t *testing.T) {
	if Takes(4, nil) {
		t.Fatal("nil decision taken")
	}
}
