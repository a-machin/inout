package main

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
)

// A run that passes doesn't hide a test another run left failing on the same
// files, and only that test passing, or other files, clears it.
func TestWhatIsStillFailing(t *testing.T) {
	dir := t.TempDir()
	run := func(what, tree string, want int, failed bool, args []string, pass, fail string) {
		t.Helper()
		r := result{}
		if pass != "" {
			r.Pass = []string{pass}
		}
		if fail != "" {
			r.fail(fail, nil)
		}
		if got := stillFailing(dir, tree, record{Session: "me", Packages: map[string]result{app: r}}, args, failed); got != want {
			t.Errorf("%s: %d still failing, want %d", what, got, want)
		}
	}
	all := []string{"go", "test", "./app"}
	run("one fails", "a", 1, true, all, "TestMap", "TestSave")
	run("another passes", "a", 1, false, []string{"go", "test", "-run", "TestMap", "./app"}, "TestMap", "")
	run("part of it passes", "a", 1, false, []string{"go", "test", "-run", "TestSave/draft", "./app"}, "TestSave", "")
	run("it passes", "a", 0, false, []string{"go", "test", "-run=TestSave", "./app"}, "TestSave", "")
	run("it doesn't build", "a", 1, true, all, "", "")
	run("others pass", "a", 1, false, []string{"go", "test", "./map"}, "TestMap", "")
	run("the same run passes", "a", 0, false, all, "TestMap", "")
	run("one fails again", "a", 1, true, all, "", "TestSave")
	run("the files changed", "b", 0, false, all, "TestMap", "")
}

func TestWhatInOutIsToldOfARun(t *testing.T) {
	now := time.Unix(9, 0)
	for _, c := range []struct {
		name          string
		before, after string
		s             summary
		failing       int
		more          string
		want          *stage.Run
	}{
		{"passed", "a", "a", summary{Ran: 3}, 0, "", &stage.Run{Tree: "a", At: 9, Tests: 3}},
		{"failed", "a", "a", summary{Ran: 3}, 2, "", &stage.Run{Tree: "a", At: 9, Tests: 3, Failing: 2}},
		{"the files changed", "a", "b", summary{Ran: 3}, 0, "", nil},
		{"git didn't say", "", "", summary{Ran: 3}, 1, "", nil},
		{"no test ran", "a", "a", summary{}, 0, "", nil},
		{"more to come", "a", "a", summary{Ran: 3}, 0, "1", nil},
		{"failed, more to come", "a", "a", summary{Ran: 3}, 1, "1", &stage.Run{Tree: "a", At: 9, Tests: 3, Failing: 1}},
		{"a part before failed", "a", "a", summary{Ran: 3, Tree: "a", Failing: 1}, 0, "", &stage.Run{Tree: "a", At: 9, Tests: 3, Failing: 1}},
		{"changed since a part before", "b", "b", summary{Ran: 3, Tree: "a"}, 0, "", nil},
		{"changed in a part before", "a", "a", summary{Ran: 3, Changed: true}, 0, "", nil},
	} {
		t.Setenv("INOUT_TEST_MORE", c.more)
		got := c.s.ran(c.before, c.after, c.failing, now)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
