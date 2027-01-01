package threshold

import "testing"

// saysRig is placedRig with an InOut that always says who put a tab where it is.
func saysRig(t *testing.T, projects map[string]Step) (*Steps, string) {
	t.Helper()
	s, dir := placedRig(t, projects)
	s.SaysWho(true)
	return s, dir
}

func user(at int64) Placed { return Placed{How: "user", At: at} }

func TestOneThePersonOpensOrMovesHasTheProjectsStep(t *testing.T) {
	s, _ := saysRig(t, map[string]Step{"high": 4, "low": 1})
	s.Place("new", "high", user(1), "")
	keptIs(t, s, "new", "high", 4, "")
	s.Place("new", "low", Placed{How: "moved", By: "main", Was: "high", At: 2}, "")
	s.Place("new", "high", Placed{How: "moved", By: "main", Was: "low", At: 3}, "")
	keptIs(t, s, "new", "high", 1, "moved")
	// Out and back, seen as one.
	if !s.Place("new", "high", user(4), "") {
		t.Error("InOut isn't told")
	}
	keptIs(t, s, "new", "high", 4, "")
}

func TestOneNobodyKnowsAboutIsHeld(t *testing.T) {
	for _, p := range []Placed{{}, {How: "plugin", By: "x", At: 5}, {How: "else", At: 5}} {
		s, dir := saysRig(t, map[string]Step{"high": 4, "low": 1})
		s.Place("new", "high", p, "")
		keptIs(t, s, "new", "high", 2, "unknown")
		s.Place("new2", "low", p, "")
		keptIs(t, s, "new2", "low", 1, "")
		s.Place("t1", "high", p, "") // it was on 2
		keptIs(t, s, "t1", "high", 2, "unknown")
		s.Place("t1", "low", p, "")
		s.Place("t1", "high", Placed{How: p.How, By: p.By, At: 2 * p.At}, "")
		keptIs(t, s, "t1", "high", 1, "unknown")
		// The slider has the last word, and stays with it.
		if err := s.SetTab("t1", 3); err != nil {
			t.Fatal(err)
		}
		s = NewSteps(dir)
		s.SaysWho(true)
		s.Place("t1", "low", p, "")
		keptIs(t, s, "t1", "low", 3, "")
	}
}

// InOut stops naming somebody, in the same project, when a session has started there
// and it doesn't know who by. That is a new session, held once, whether or not the
// plugin was on to see it.
func TestOneNoLongerSaidIsANewSessionNobodyKnows(t *testing.T) {
	for _, off := range []bool{false, true} {
		s, dir := saysRig(t, map[string]Step{"high": 4, "low": 1, "mid": 3})
		s.Place("theirs", "high", user(2), "")
		s.Place("before", "high", user(openBefore), "")
		s.Place("held", "low", user(2), "")
		s.Place("held", "high", Placed{How: "moved", Was: "low", At: 4}, "")
		s.Place("slid", "high", user(2), "")
		s.SetTab("slid", 3)
		s.Place("up", "mid", user(2), "")
		s.Place("up", "high", Placed{}, "") // a move, which keeps the step it was on
		again := func(tab string) {
			if off {
				s = NewSteps(dir)
				s.SaysWho(true)
			}
			s.Place(tab, "high", Placed{}, "")
		}
		for _, tab := range []string{"theirs", "before", "held", "slid", "up"} {
			again(tab)
		}
		keptIs(t, s, "theirs", "high", 2, "unknown")
		keptIs(t, s, "before", "high", 2, "unknown")
		keptIs(t, s, "slid", "high", 3, "")
		keptIs(t, s, "up", "high", 3, "unknown")
		if got := s.For("held", "high"); got != 1 {
			t.Errorf("held is on %d, want the 1 it was on", got)
		}
		// The slider has the last word, and so has the person typing claude there.
		s.SetTab("theirs", 0)
		again("theirs")
		keptIs(t, s, "theirs", "high", 4, "")
		s.Place("before", "high", user(9), "")
		keptIs(t, s, "before", "high", 4, "")
		again("before")
		keptIs(t, s, "before", "high", 2, "unknown")
	}
}

// An older InOut naming nobody is the person, whatever it said before.
func TestAnOlderInOutNoLongerSayingIsThePerson(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"high": 4})
	s.Place("new", "high", Placed{How: "started", By: "none", At: 3}, "")
	s.Place("new", "high", Placed{}, "")
	keptIs(t, s, "new", "high", 4, "")
}

// Who it was can come after the tab.
func TestOneHeldIsWorkedOutOnceSomeoneIsNamed(t *testing.T) {
	for _, p := range []Placed{user(1), {How: "started", By: "t1", At: 1}} {
		s, _ := saysRig(t, map[string]Step{"high": 4})
		s.Place("new", "high", Placed{}, "")
		s.Place("new", "high", p, "")
		keptIs(t, s, "new", "high", 4, "")
	}
}

// Those open before InOut said who are marked with an at of 1.
func TestOneOpenBeforeIsLeftUnlessItIsNew(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"high": 4, "low": 1})
	s.Place("starter", "low", Placed{}, "")
	if err := s.SetTab("starter", 1); err != nil {
		t.Fatal(err)
	}
	s.Place("theirs", "high", Placed{}, "")
	s.Place("held", "from", Placed{}, "")
	s.Place("held", "high", Placed{How: "moved", Was: "from", At: 7}, "")
	s.SaysWho(true)
	s.Place("theirs", "high", Placed{How: "started", By: "starter", At: 1}, "")
	keptIs(t, s, "theirs", "high", 4, "")
	s.Place("held", "high", user(1), "")
	keptIs(t, s, "held", "high", 2, "moved")
	s.Place("new", "high", user(1), "")
	keptIs(t, s, "new", "high", 4, "")
	s.Place("new2", "high", Placed{How: "started", By: "starter", At: 1}, "")
	keptIs(t, s, "new2", "high", 1, "started")
}

func TestReopeningGoesByWhoDidIt(t *testing.T) {
	for _, c := range []struct {
		p           Placed
		first, next Step
		why         string
	}{
		{user(1), 4, 4, ""},
		{Placed{How: "plugin", By: "x", At: 1}, 4, 2, "started"},
		{Placed{}, 4, 2, "started"},
	} {
		s, _ := saysRig(t, nil)
		if err := s.SetTab("t1", 4); err != nil {
			t.Fatal(err)
		}
		s.Closed("t1")
		s.Place("t2", "from", c.p, "t1")
		keptIs(t, s, "t2", "from", c.first, "")
		s.Place("t3", "from", c.p, "t1")
		if got := s.For("t3", "from"); got != c.next {
			t.Errorf("%+v: the second is on %d, want %d", c.p, got, c.next)
		}
	}
	// One that followed its project has the step it was on.
	for _, p := range []Placed{user(1), {How: "plugin", By: "x", At: 1}, {}} {
		s, _ := saysRig(t, map[string]Step{"high": 4, "higher": 4, "mid": 3})
		for _, c := range []struct {
			old, from, to string
			want          Step
		}{{"a", "high", "high", 4}, {"b", "high", "higher", 4}, {"c", "mid", "high", 3}} {
			s.Place(c.old, c.from, user(1), "")
			s.Closed(c.old)
			s.Place(c.old+"2", c.to, p, c.old)
			if got := s.For(c.old+"2", c.to); got != c.want {
				t.Errorf("%+v: from %s to %s, on %d, want %d", p, c.from, c.to, got, c.want)
			}
		}
	}
	// One it was held on goes on, whoever reopens it.
	s, _ := saysRig(t, map[string]Step{"high": 4})
	s.Place("t1", "high", Placed{How: "moved", Was: "from", At: 1}, "")
	s.Closed("t1")
	s.Place("t2", "high", user(2), "t1")
	keptIs(t, s, "t2", "high", 2, "moved")
	s.Place("t2", "high", user(2), "t1")
	keptIs(t, s, "t2", "high", 2, "moved")
}

// An InOut from before it said so leaves it out when it was the person.
func TestAnOlderInOutLeavingItOutMeansThePerson(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"high": 4})
	s.Place("new", "high", Placed{}, "")
	keptIs(t, s, "new", "high", 4, "")
	s.Place("t1", "high", Placed{}, "")
	keptIs(t, s, "t1", "high", 4, "")
}

func TestAnOldStartDoesntLetGoOfOneMovedSince(t *testing.T) {
	s, _ := saysRig(t, map[string]Step{"low": 1, "high": 4})
	s.Place("new", "low", Placed{}, "")
	s.Place("new", "high", Placed{}, "")
	s.Place("new", "high", Placed{How: "started", By: "t1", At: 5}, "")
	keptIs(t, s, "new", "high", 1, "unknown")
}

// InOut brings a tab back by itself when its Claude didn't start, with who put it
// there as it was. That is no new start or move, so what the person did since stays.
func TestOneInOutBringsBackIsAsItWas(t *testing.T) {
	for _, p := range []Placed{
		{How: "moved", By: "low", Was: "from", At: 5},
		{How: "started", By: "low", At: 5},
		{How: "started", By: "low", At: openBefore},
	} {
		for _, slid := range []bool{true, false} {
			s, _ := saysRig(t, map[string]Step{"high": 4})
			if err := s.SetTab("low", 1); err != nil {
				t.Fatal(err)
			}
			s.Place("low", "from", user(2), "")
			from := "high"
			if p.How == "moved" {
				from = "from"
			}
			if p.At == openBefore { // so it was there with the older one
				s.SaysWho(false)
				s.Place("a", from, Placed{}, "")
				s.SaysWho(true)
			} else {
				s.Place("a", from, user(3), "")
			}
			s.Place("a", "high", p, "")
			if slid {
				s.SetTab("a", 3)
				s.SetTab("a", 0) // back to the project's
				s.Place("a", "high", p, "")
			}
			want, why := s.For("a", "high"), s.Kept()["a"]
			if slid && want != 4 {
				t.Fatalf("%+v: on %d before it closed, want 4", p, want)
			}
			s.Closed("a")
			s.Place("b", "high", p, "a")
			keptIs(t, s, "b", "high", want, why)
			// An agent opening it is another matter.
			s.Place("c", "high", Placed{How: "started", By: "low", At: 9}, "a")
			keptIs(t, s, "c", "high", 1, "started")
		}
	}
}

// What a shell with no Claude yet started is worked out again once it has one, and
// whether it ever had is kept over a restart.
func TestWhatAShellStartedIsWorkedOutOnceItIsASession(t *testing.T) {
	s, dir := saysRig(t, map[string]Step{"high": 4})
	s.PlaceShell("sh", "high", user(2), "")
	s = NewSteps(dir)
	s.SaysWho(true)
	started := Placed{How: "started", By: "sh", At: 3}
	s.Place("new", "high", started, "")
	keptIs(t, s, "new", "high", 2, "started")
	s.Place("sh", "high", user(4), "")
	s.Place("new", "high", started, "")
	keptIs(t, s, "new", "high", 4, "")
	s.PlaceShell("sh", "high", user(4), "")
	s.Place("new2", "high", Placed{How: "started", By: "sh", At: 5}, "")
	keptIs(t, s, "new2", "high", 4, "")
}

// The slider moved before this InOut, for one that was open then, doesn't make the
// start it has from then a new one when InOut brings it back.
func TestAStartFromBeforeIsActedOnThoughTheSliderWasMoved(t *testing.T) {
	s, _ := placedRig(t, map[string]Step{"high": 4})
	s.SetTab("low", 1)
	s.Place("a", "high", Placed{}, "")
	s.SetTab("a", 3)
	s.SetTab("a", 0)
	s.SaysWho(true)
	p := Placed{How: "started", By: "low", At: openBefore}
	s.Place("a", "high", p, "")
	s.Closed("a")
	s.Place("b", "high", p, "a")
	keptIs(t, s, "b", "high", 4, "")
}

// A closed shell brought back has no session to go on with, so its first Claude is as
// new as any shell's.
func TestAShellBroughtBackIsNoSession(t *testing.T) {
	for _, c := range []struct {
		project string
		want    Step
		why     string
	}{{"high", 2, "unknown"}, {"low", 1, "moved"}} {
		s, _ := saysRig(t, map[string]Step{"high": 4, "low": 1})
		s.PlaceShell("old", c.project, user(2), "")
		s.Closed("old")
		s.PlaceShell("new", "high", Placed{}, "old")
		s.Place("new", "high", Placed{}, "old")
		keptIs(t, s, "new", "high", c.want, c.why)
	}
}

// A session waiting for the one that started it to be seen is held, and so is what it
// starts: no higher than itself, in a project with a step set too.
func TestWhatAWaitingSessionStartsIsOnNoHigherStep(t *testing.T) {
	for name, says := range map[string]bool{"an InOut that says who": true, "an older one": false} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedRig(t, map[string]Step{"low": 1, "mid": 2, "high": 4})
			s.SaysWho(says)
			s.Place("first", "low", Placed{How: "started", By: "notseen", At: 2}, "")
			s.Place("second", "", Placed{How: "started", By: "first", At: 3}, "")
			keptIs(t, s, "second", "", 1, "started")
			s.Place("third", "mid", Placed{How: "started", By: "second", At: 4}, "")
			keptIs(t, s, "third", "mid", 1, "started")
			s.Place("fourth", "high", Placed{How: "started", By: "third", At: 5}, "")
			keptIs(t, s, "fourth", "high", 1, "started")
		})
	}
	t.Run("started from a shell on step 1", func(t *testing.T) {
		s, _ := saysRig(t, map[string]Step{"mid": 2})
		s.PlaceShell("shell", "mid", user(2), "")
		s.SetTab("shell", 1)
		s.Place("first", "", Placed{How: "started", By: "shell", At: 3}, "")
		keptIs(t, s, "first", "", 1, "started")
		s.Place("second", "mid", Placed{How: "started", By: "first", At: 4}, "")
		keptIs(t, s, "second", "mid", 1, "started")
	})
}

// One brought back by nobody known keeps the step it had, and a session started in it
// by another tab doesn't let that go. The user putting it there does.
func TestStartingClaudeInOneBroughtBackKeepsItsStep(t *testing.T) {
	s, _ := saysRig(t, map[string]Step{"high": 4})
	s.Place("starter", "high", user(2), "")
	s.Place("old", "high", user(3), "")
	s.SetTab("old", 1)
	s.Place("back", "high", Placed{}, "old")
	keptIs(t, s, "back", "high", 1, "started")
	s.Place("back", "high", Placed{How: "started", By: "starter", At: 4}, "old")
	if got := s.For("back", "high"); got != 1 {
		t.Errorf("back is on step %d once starter starts Claude in it, want 1", got)
	}
	s.Place("new", "high", Placed{}, "")
	s.Place("new", "high", Placed{How: "started", By: "starter", At: 5}, "")
	keptIs(t, s, "new", "high", 4, "")
	s.Place("back", "high", user(6), "old")
	keptIs(t, s, "back", "high", 4, "")
}

// What a shell that never had Claude in it starts is on no higher step than the
// default, when it's moved before the plugin has seen it too.
func TestOneStartedFromAShellAndMovedBeforeItIsSeenIsHeld(t *testing.T) {
	s, _ := saysRig(t, map[string]Step{"high": 4, "other": 4, "low": 1})
	s.PlaceShell("sh", "high", user(2), "")
	s.Place("new", "other", Placed{How: "moved", By: "sh", Was: "high", At: 3}, "")
	keptIs(t, s, "new", "other", 2, "moved")
	s.Place("lower", "low", Placed{How: "moved", By: "sh", Was: "high", At: 4}, "")
	keptIs(t, s, "lower", "low", 1, "")
	s.Place("seen", "high", user(5), "")
	s.Place("seen", "other", Placed{How: "moved", By: "sh", Was: "high", At: 6}, "")
	keptIs(t, s, "seen", "other", 4, "")
	s.Place("sh", "high", user(2), "") // Claude is started in it
	s.Place("next", "other", Placed{How: "moved", By: "sh", Was: "high", At: 7}, "")
	keptIs(t, s, "next", "other", 4, "")
}
