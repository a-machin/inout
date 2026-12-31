package threshold

import (
	"os"
	"path/filepath"
	"testing"
)

// placedRig is a session t1 in project "from", moved or started into "to".
func placedRig(t *testing.T, projects map[string]Step) (*Steps, string) {
	t.Helper()
	dir := t.TempDir()
	s := NewSteps(dir)
	for p, st := range projects {
		if err := s.SetProject(p, st); err != nil {
			t.Fatal(err)
		}
	}
	s.Place("t1", "from", Placed{}, "")
	return s, dir
}

func keptIs(t *testing.T, s *Steps, tab, project string, want Step, why string) {
	t.Helper()
	if got := s.For(tab, project); got != want {
		t.Errorf("%s is on step %d, want %d", tab, got, want)
	}
	if got := s.Kept()[tab]; got != why {
		t.Errorf("%s is kept %q, want %q", tab, got, why)
	}
}

func TestAnAgentsMoveNeverRaisesAStep(t *testing.T) {
	s, dir := placedRig(t, map[string]Step{"to": 4, "low": 1})
	moved := Placed{How: "moved", By: "main", Was: "from", At: 1}
	// A call from it can say the new project before InOut has said it moved.
	keptIs(t, s, "t1", "to", 2, "")
	s.Place("t1", "to", moved, "")
	keptIs(t, s, "t1", "to", 2, "moved")
	s = NewSteps(dir)
	keptIs(t, s, "t1", "to", 2, "moved")
	// Seen again, it is the same move: the person's slider wins over it.
	if err := s.SetTab("t1", 0); err != nil {
		t.Fatal(err)
	}
	s.Place("t1", "to", moved, "")
	keptIs(t, s, "t1", "to", 4, "")
	// Moved on to a lower one, it takes that.
	s.Place("t1", "low", Placed{How: "moved", By: "main", Was: "to", At: 2}, "")
	keptIs(t, s, "t1", "low", 1, "")
}

func TestTheUsersMoveTakesTheProjectsStep(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4, "low": 1})
	s.Place("t1", "to", Placed{How: "moved", By: "main", Was: "from", At: 1}, "")
	s.Place("t1", "low", Placed{}, "")
	keptIs(t, s, "t1", "low", 1, "")
	s.Place("t1", "to", Placed{}, "")
	keptIs(t, s, "t1", "to", 4, "")
	// One set on the slider stays through any move.
	if err := s.SetTab("t1", 3); err != nil {
		t.Fatal(err)
	}
	s.Place("t1", "low", Placed{}, "")
	s.Place("t1", "to", Placed{How: "moved", By: "main", Was: "low", At: 3}, "")
	keptIs(t, s, "t1", "to", 3, "")
}

func TestAKeptStepGoesWhenAnAgentMovesItLower(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4, "low": 1, "higher": 3})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	s.Place("t1", "higher", Placed{How: "moved", Was: "to", At: 2}, "")
	keptIs(t, s, "t1", "higher", 2, "moved")
	s.Place("t1", "low", Placed{How: "moved", Was: "higher", At: 3}, "")
	keptIs(t, s, "t1", "low", 1, "")
}

func TestASessionAnAgentStartsIsNeverAboveIt(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"from": 1, "set": 4})
	started := func(at int64) Placed { return Placed{How: "started", By: "t1", At: at} }
	s.Place("new", "fresh", started(1), "")
	keptIs(t, s, "new", "fresh", 1, "started")
	// And so on down from there.
	s.Place("its", "fresh", Placed{How: "started", By: "new", At: 2}, "")
	keptIs(t, s, "its", "fresh", 1, "started")
	s.Place("there", "set", started(3), "")
	keptIs(t, s, "there", "set", 4, "")
	// A higher starter gives nothing: it is the default.
	if err := s.SetTab("t1", 4); err != nil {
		t.Fatal(err)
	}
	s.Place("other", "fresh", started(4), "")
	keptIs(t, s, "other", "fresh", DefaultStep, "")
	// One the person starts there is on the default.
	s.Place("mine", "fresh", Placed{}, "")
	keptIs(t, s, "mine", "fresh", DefaultStep, "")
}

// A step the person set on one session holds for those it starts, whatever their
// project is on. One a starter only has from its project doesn't.
func TestASessionHeldLowerHoldsWhatItStarts(t *testing.T) {
	for name, hold := range map[string]func(*testing.T, *Steps){
		"set": func(t *testing.T, s *Steps) {
			if err := s.SetTab("t1", 1); err != nil {
				t.Fatal(err)
			}
		},
		"kept from a move": func(t *testing.T, s *Steps) {
			s.Place("t1", "low", Placed{}, "")
			s.Place("t1", "set", Placed{How: "moved", Was: "low", At: 1}, "")
		},
	} {
		for _, closed := range []bool{false, true} {
			s, _ := placedRig(t, map[string]Step{"low": 1, "set": 4})
			hold(t, s)
			if closed {
				s.Closed("t1")
			}
			s.Place("new", "set", Placed{How: "started", By: "t1", At: 2}, "")
			if got, why := s.For("new", "set"), s.Kept()["new"]; got != 1 || why != "started" {
				t.Errorf("%s, starter closed %v: on step %d, kept %q, want 1, started", name, closed, got, why)
			}
			// And so on down from there.
			s.Place("its", "set", Placed{How: "started", By: "new", At: 3}, "")
			keptIs(t, s, "its", "set", 1, "started")
		}
	}
	// A higher one of its own raises nothing.
	s, _ := placedRig(t, map[string]Step{"set": 3})
	if err := s.SetTab("t1", 4); err != nil {
		t.Fatal(err)
	}
	s.Place("new", "set", Placed{How: "started", By: "t1", At: 1}, "")
	keptIs(t, s, "new", "set", 3, "")
}

// The starter can be seen after what it started.
func TestAStarterHeldLowerThatComesLaterStillHolds(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"set": 4})
	if err := s.SetTab("late", 1); err != nil {
		t.Fatal(err)
	}
	by := Placed{How: "started", By: "late", At: 1}
	s.Place("new", "set", by, "")
	s.Place("late", "set", Placed{}, "")
	s.Place("new", "set", by, "")
	keptIs(t, s, "new", "set", 1, "started")
}

func TestAReopenedTabKeepsItsOwnStep(t *testing.T) {
	s, dir := placedRig(t, map[string]Step{"from": 4})
	if err := s.SetTab("t1", 1); err != nil {
		t.Fatal(err)
	}
	s.Closed("t1")
	if _, tabs := s.All(); len(tabs) != 0 {
		t.Errorf("closed, it still has %v", tabs)
	}
	s = NewSteps(dir)
	s.Place("t2", "from", Placed{How: "started", By: "main", At: 1}, "t1")
	keptIs(t, s, "t2", "from", 1, "")
	// Once: the person can put it back to its project's.
	if err := s.SetTab("t2", 0); err != nil {
		t.Fatal(err)
	}
	s.Place("t2", "from", Placed{How: "started", By: "main", At: 1}, "t1")
	keptIs(t, s, "t2", "from", 4, "")
}

func TestTwoMovesSeenAsOneNeverRaiseAStep(t *testing.T) {
	for _, off := range []bool{false, true} {
		s, dir := placedRig(t, map[string]Step{"from": 1, "b": 4, "c": 4})
		if off {
			s = NewSteps(dir)
			keptIs(t, s, "t1", "c", 1, "") // its call comes before the tab does
		}
		s.Place("t1", "c", Placed{How: "moved", Was: "b", At: 2}, "")
		keptIs(t, s, "t1", "c", 1, "moved")
	}
	// Through a lower one, which InOut gives the same time as the next.
	s, _ := placedRig(t, map[string]Step{"low": 1, "c": 4})
	s.Place("t1", "low", Placed{How: "moved", Was: "from", At: 5}, "")
	s.Place("t1", "c", Placed{How: "moved", Was: "low", At: 5}, "")
	keptIs(t, s, "t1", "c", 1, "moved")
}

func TestASessionThatHasClosedStillCountsAsTheStarter(t *testing.T) {
	s, dir := placedRig(t, map[string]Step{"from": 1})
	s.Closed("t1")
	s = NewSteps(dir)
	s.Place("new", "fresh", Placed{How: "started", By: "t1", At: 1}, "")
	keptIs(t, s, "new", "fresh", 1, "started")
}

func TestASessionWhoseStarterComesLaterGetsItsStepThen(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"from": 1})
	by := Placed{How: "started", By: "late", At: 1}
	s.Place("new", "fresh", by, "")
	s.Place("late", "from", Placed{}, "")
	s.Place("new", "fresh", by, "")
	keptIs(t, s, "new", "fresh", 1, "started")
}

func TestATabClosedWhileThePluginWasOffKeepsItsStepReopened(t *testing.T) {
	s, dir := placedRig(t, map[string]Step{"from": 4})
	if err := s.SetTab("t1", 1); err != nil {
		t.Fatal(err)
	}
	s = NewSteps(dir)
	s.Place("t2", "from", Placed{How: "started", By: "main", At: 1}, "t1")
	keptIs(t, s, "t2", "from", 1, "started")
}

// Reopening one isn't moving it: it keeps its step, and why, until it is moved.
func TestAKeptStepTheUserReopensGoesWhenTheyMoveIt(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4, "three": 3})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	s.Closed("t1")
	for range 2 {
		s.Place("t2", "to", Placed{}, "t1")
		keptIs(t, s, "t2", "to", 2, "moved")
	}
	s.Place("t2", "three", Placed{}, "t1")
	keptIs(t, s, "t2", "three", 3, "")
}

func TestAKeptStepNeverLetsAStarterRaiseIt(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4, "low": 1})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	s.Place("new", "fresh", Placed{How: "started", By: "t1", At: 2}, "")
	keptIs(t, s, "new", "fresh", 2, "")
}

func TestAStepThatCantBeSavedRaisesNothing(t *testing.T) {
	s, dir := placedRig(t, map[string]Step{"to": 4})
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	if got := s.For("t1", "to"); got != 2 {
		t.Errorf("on step %d with nothing kept, want 2", got)
	}
}

// The old file's steps were for what the person had open, not for what an agent
// makes as they are moved over.
func TestAnAgentDoesntBringAProjectAnOldHigherStep(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "steps.json"), []byte(`{"/b":4,"/low":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSteps(dir)
	for project, repo := range map[string]string{"p": "/b", "q": "/low"} {
		s.Seen("t"+project, project, repo, true)
	}
	if got := s.For("", "p"); got != DefaultStep {
		t.Errorf("on step %d, want the default", got)
	}
	if got := s.For("", "q"); got != 1 {
		t.Errorf("on step %d, want the lower one it had", got)
	}
}

// Moved, closed and reopened with the plugin off, only the reopened tab is seen.
func TestAReopenedTabInAnotherProjectIsntRaised(t *testing.T) {
	for _, off := range []bool{false, true} {
		s, dir := placedRig(t, map[string]Step{"to": 4})
		if off {
			s = NewSteps(dir)
		} else {
			s.Closed("t1")
		}
		s.Place("t2", "to", Placed{}, "t1")
		keptIs(t, s, "t2", "to", 2, "moved")
	}
}

func TestAReopenedStarterStillCounts(t *testing.T) {
	for _, off := range []bool{false, true} {
		s, _ := placedRig(t, map[string]Step{"from": 1})
		if !off {
			s.Closed("t1")
		}
		s.Place("t2", "from", Placed{}, "t1")
		s.Place("new", "fresh", Placed{How: "started", By: "t1", At: 1}, "")
		keptIs(t, s, "new", "fresh", 1, "started")
	}
}

func TestOneStartedAndMovedBeforeItIsSeenIsntAboveItsMover(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"from": 1, "b": 4})
	s.Place("new", "b", Placed{How: "moved", By: "t1", Was: "fresh", At: 1}, "")
	keptIs(t, s, "new", "b", 1, "moved")
}

// It was on the lower one the person had since set there, so it keeps that.
func TestAKeptStepInAProjectSinceLoweredMovesOnThat(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4, "high": 4})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	if err := s.SetProject("to", 1); err != nil {
		t.Fatal(err)
	}
	closed := NewSteps(s.dir())
	if changed := s.Place("t1", "high", Placed{How: "moved", Was: "to", At: 2}, ""); !changed {
		t.Error("InOut isn't told")
	}
	keptIs(t, s, "t1", "high", 1, "moved")
	closed.Closed("t1")
	closed.Place("t2", "high", Placed{How: "started", By: "x", At: 2}, "t1")
	if got := closed.For("t2", "high"); got != 1 {
		t.Errorf("reopened, on step %d, want 1", got)
	}
}

// Its call can come before InOut says it has moved.
func TestAKeptStepIsNoHigherThanTheProjectItsCallIsFrom(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4, "low": 1})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	if got := s.For("t1", "low"); got != 1 {
		t.Errorf("on step %d, want 1", got)
	}
}

// A step it kept is no higher than the project it was moved to before it closed.
func TestAKeptStepReopenedInALowerProjectGoes(t *testing.T) {
	s, dir := placedRig(t, map[string]Step{"from": 3, "to": 4})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	s = NewSteps(dir)
	s.Place("t2", "low", Placed{}, "t1")
	keptIs(t, s, "t2", "low", 2, "")
}

// With the plugin off, one held lower starts another, and then the person moves it.
func TestAStarterMovedSinceHoldsAsItWas(t *testing.T) {
	s, dir := placedRig(t, map[string]Step{"low": 1, "set": 4, "three": 3})
	s.Place("t1", "low", Placed{}, "")
	s.Place("t1", "set", Placed{How: "moved", Was: "low", At: 1}, "")
	s = NewSteps(dir)
	s.TakeIn(func() {
		s.Place("t1", "three", Placed{}, "")
		s.Place("new", "set", Placed{How: "started", By: "t1", At: 2}, "")
	})
	keptIs(t, s, "t1", "three", 3, "")
	keptIs(t, s, "new", "set", 1, "started")
}

// The slider put back to the project's is a choice too, though its starter comes later.
func TestTheSliderHoldsWhenAStarterComesLater(t *testing.T) {
	for _, project := range []string{"set", "fresh"} {
		s, dir := placedRig(t, map[string]Step{"set": 4})
		if err := s.SetTab("late", 1); err != nil {
			t.Fatal(err)
		}
		by := Placed{How: "started", By: "late", At: 1}
		s.Place("new", project, by, "")
		for _, st := range []Step{3, 0} {
			if err := s.SetTab("new", st); err != nil {
				t.Fatal(err)
			}
		}
		s = NewSteps(dir)
		s.Place("late", "set", Placed{}, "")
		s.Place("new", project, by, "")
		keptIs(t, s, "new", project, s.For("", project), "")
		// An agent's move after that still raises nothing.
		if err := s.SetProject("high", 4); err != nil {
			t.Fatal(err)
		}
		if project == "fresh" {
			s.Place("new", "high", Placed{How: "moved", Was: project, At: 2}, "")
			keptIs(t, s, "new", "high", 2, "moved")
		}
	}
}

// Only a start waits to be acted on, so the slider has the last word on no move.
func TestAMoveBackAfterTheSliderIsStillAnAgents(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"from": 4, "low": 1})
	if err := s.SetTab("t1", 0); err != nil {
		t.Fatal(err)
	}
	s.Place("t1", "from", Placed{How: "moved", Was: "low", At: 1}, "")
	keptIs(t, s, "t1", "from", 1, "moved")
}

// An old conversation can be opened beside the tab that left it with a /clear.
func TestATabReopenedBesideTheOldOneLeavesItsStep(t *testing.T) {
	agent := Placed{How: "started", By: "main", At: 1}
	for name, c := range map[string]struct {
		own, project, want Step
		by                 Placed
	}{
		"held lower, by the person": {1, 4, 1, Placed{}},
		"held lower, by an agent":   {1, 4, 1, agent},
		"higher, by the person":     {4, 2, 4, Placed{}},
		// Or an agent could have a second one on it.
		"higher, by an agent": {4, 2, 2, agent},
	} {
		s, _ := placedRig(t, map[string]Step{"from": c.project})
		s.Place("main", "from", Placed{}, "")
		if err := s.SetTab("t1", c.own); err != nil {
			t.Fatal(err)
		}
		s.Place("t2", "from", c.by, "t1")
		if got := s.For("t2", "from"); got != c.want {
			t.Errorf("%s: the new one is on step %d, want %d", name, got, c.want)
		}
		if got := s.For("t1", "from"); got != c.own || !s.Own("t1") {
			t.Errorf("%s: the old one is on step %d, want its own %d", name, got, c.own)
		}
	}
}

// With no word of who started it, it is on no higher one than the default, until
// that session is seen.
func TestAnUnknownStarterRaisesNothing(t *testing.T) {
	for held, want := range map[Step]Step{0: 4, 1: 1, 3: 3} {
		s, dir := placedRig(t, map[string]Step{"set": 4})
		by := Placed{How: "started", By: "late", At: 1}
		s.Place("new", "set", by, "")
		keptIs(t, s, "new", "set", DefaultStep, "started")
		if held != 0 {
			if err := s.SetTab("late", held); err != nil {
				t.Fatal(err)
			}
		}
		s = NewSteps(dir)
		s.Place("late", "set", Placed{}, "")
		s.Place("new", "set", by, "")
		if got := s.For("new", "set"); got != want {
			t.Errorf("starter's own %d: on step %d, want %d", held, got, want)
		}
	}
	// The person's slider has the last word meanwhile.
	s, _ := placedRig(t, map[string]Step{"set": 4})
	by := Placed{How: "started", By: "late", At: 1}
	s.Place("new", "set", by, "")
	if err := s.SetTab("new", 0); err != nil {
		t.Fatal(err)
	}
	s.Place("new", "set", by, "")
	keptIs(t, s, "new", "set", 4, "")
	// In a project on a lower step there is nothing to hold.
	s, _ = placedRig(t, map[string]Step{"low": 1})
	s.Place("new", "low", by, "")
	keptIs(t, s, "new", "low", 1, "")
}

// One it didn't get from the person is never above what they set for the project.
func TestAKeptStepIsNoHigherThanItsProjects(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	for _, c := range [][2]Step{{1, 1}, {4, 2}} {
		if err := s.SetProject("to", c[0]); err != nil {
			t.Fatal(err)
		}
		// On the project's, it is said to have none of its own.
		_, tabs := s.All()
		own := s.Own("t1")
		if s.For("t1", "to") != c[1] || own != (c[0] == 4) || (tabs["t1"] != 0) != own || (s.Kept()["t1"] != "") != own {
			t.Errorf("project on %d: on step %d, its own %v, InOut told %v %v, want %d", c[0], s.For("t1", "to"), own, tabs, s.Kept(), c[1])
		}
	}
}

// A closed tab can have had two conversations, and an agent open both.
func TestAnAgentReopensAHigherStepOnce(t *testing.T) {
	s, _ := placedRig(t, nil)
	if err := s.SetTab("t1", 4); err != nil {
		t.Fatal(err)
	}
	s.Closed("t1")
	s.Place("t2", "from", Placed{How: "started", By: "main", At: 1}, "t1")
	keptIs(t, s, "t2", "from", 4, "")
	s.Place("t3", "from", Placed{How: "started", By: "main", At: 2}, "t1")
	if got := s.For("t3", "from"); got != 2 {
		t.Errorf("the second one is on step %d, want 2", got)
	}
}

func (s *Steps) dir() string { return filepath.Dir(s.path) }

// Only one reopening of a closed tab carries a step on as the person's. Any other an
// agent makes is held to it, and goes by where it's put.
func TestAnAgentsCopiesOfASessionArentThePersons(t *testing.T) {
	for _, closed := range []bool{false, true} {
		s, _ := placedRig(t, map[string]Step{"from": 4, "low": 1})
		if err := s.SetTab("t1", 4); err != nil {
			t.Fatal(err)
		}
		if closed {
			s.Closed("t1")
			s.Place("t2", "from", Placed{How: "started", By: "main", At: 1}, "t1")
			s.Place("t2", "low", Placed{How: "moved", By: "main", Was: "from", At: 2}, "t1")
			keptIs(t, s, "t2", "low", 4, "")
		}
		s.Place("t3", "from", Placed{How: "started", By: "main", At: 3}, "t1")
		s.Place("t3", "low", Placed{How: "moved", By: "main", Was: "from", At: 4}, "t1")
		keptIs(t, s, "t3", "low", 1, "")
	}
}

func TestAKeptStepReopenedByAnUnknownIsntRaisedLater(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"from": 3, "to": 4})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	s.Closed("t1")
	by := Placed{How: "started", By: "late", At: 2}
	s.Place("t2", "to", by, "t1")
	keptIs(t, s, "t2", "to", 2, "started")
	s.Place("late", "to", Placed{}, "")
	s.Place("t2", "to", by, "t1")
	keptIs(t, s, "t2", "to", 2, "started")
}

func TestAnUnknownStarterHoldsAProjectRaisedSince(t *testing.T) {
	s, _ := placedRig(t, nil)
	s.Place("new", "fresh", Placed{How: "started", By: "late", At: 1}, "")
	keptIs(t, s, "new", "fresh", 2, "")
	if err := s.SetProject("fresh", 4); err != nil {
		t.Fatal(err)
	}
	keptIs(t, s, "new", "fresh", 2, "started")
}

// S waits to be told who started it, and starts C.
func TestOneWaitingForItsStarterStartsNoneAboveIt(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"low": 1})
	s.Place("s", "low", Placed{How: "started", By: "late", At: 1}, "")
	s.Place("c", "fresh", Placed{How: "started", By: "s", At: 2}, "")
	keptIs(t, s, "c", "fresh", 1, "started")
}

// Its kept step was the project's own, so InOut had been told it has none.
func TestInOutIsToldWhenAKeptStepCountsAgain(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"to": 4, "high": 4})
	s.Place("t1", "to", Placed{How: "moved", Was: "from", At: 1}, "")
	if err := s.SetProject("to", 2); err != nil {
		t.Fatal(err)
	}
	if !s.Place("t1", "high", Placed{How: "moved", Was: "to", At: 2}, "") {
		t.Error("it says nothing changed")
	}
	keptIs(t, s, "t1", "high", 2, "moved")
}
