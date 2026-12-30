package main

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
)

func aRun(args string, pass, fail string) outcomes {
	o := outcomes{packages: map[string]result{}, ended: map[string]bool{app: fail == ""}, broke: map[string]bool{}, args: strings.Fields("go test " + args), failed: fail != ""}
	r := result{Pass: strings.Fields(pass)}
	for _, t := range strings.Fields(fail) {
		r.fail(t, nil)
	}
	if !r.empty() {
		o.packages[app] = r
	}
	return o
}

// A run that passes doesn't hide what another run left failing on the same files.
func TestWhatIsStillFailing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "me.json")
	broken := aRun("./app ./map", "", "TestMap")
	broken.broke["example.com/recipes/map"] = true
	mapAlone := aRun("-run TestMap ./app", "TestMap", "")
	mapped := aRun("./map", "", "")
	mapped.ended = map[string]bool{"example.com/recipes/map": true}
	nothing := aRun("./gone", "", "")
	nothing.failed, nothing.ended = true, nil
	stopped := aRun("./app", "", "TestMap")
	stopped.stopped = true
	for _, c := range []struct {
		what, tree string
		o          outcomes
		add        bool
		tests      int
		broke      int
	}{
		{"one fails", "a", aRun("./app", "TestMap", "TestSave"), false, 1, 0},
		{"another passes", "a", mapAlone, false, 1, 0},
		{"part of it passes", "a", aRun("-run TestSave/draft ./app", "TestSave", ""), false, 1, 0},
		{"other files", "b", mapAlone, false, 0, 0},
		{"back to those files", "a", mapAlone, false, 1, 0},
		{"it passes", "a", aRun("-run=TestSave -count=1 -v ./app", "TestSave", ""), false, 0, 0},
		{"it fails with -race", "a", aRun("-race ./app", "TestMap", "TestSave"), false, 1, 0},
		{"it passes without", "a", aRun("./app", "TestSave", ""), false, 1, 0},
		{"it fails without too", "a", aRun("./app", "", "TestSave"), false, 1, 0},
		{"it passes both ways", "a", aRun("./app", "TestSave", ""), false, 1, 0},
		{"and with", "a", aRun("-race ./app", "TestSave", ""), false, 0, 0},
		{"one doesn't build and a test fails", "a", broken, false, 1, 1},
		{"that test passes", "a", mapAlone, false, 0, 1},
		{"it builds", "a", mapped, false, 0, 0},
		{"no such package", "a", nothing, false, 0, 1},
		{"others pass", "a", aRun("./app", "TestSave", ""), false, 0, 1},
		{"stopped after a failure", "c", stopped, false, 1, 0},
		{"passed as the files changed", "c", aRun("./app", "TestMap", ""), true, 1, 0},
	} {
		got := stillFailing(path, c.tree, c.o, c.add)
		if got.count() != c.tests || len(got.Broke) != c.broke {
			t.Errorf("%s: %+v, want %d and %d broke", c.what, got, c.tests, c.broke)
		}
	}
}

// Runs in any order, checked against what each test last did on each tree with
// each set of flags: nothing is ever taken for passing that isn't.
func TestNoFailureIsForgotten(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	early, all := 0, 0
	for i := range 40 {
		path := filepath.Join(t.TempDir(), fmt.Sprint(i, ".json"))
		failing := map[string]map[string]bool{} // by tree: test and flags
		for range 60 {
			tree := string(rune('a' + rnd.IntN(4)))
			flags := []string{"", "-race "}[rnd.IntN(2)]
			tests := []string{"TestMap", "TestSave", "TestList"}[:1+rnd.IntN(3)]
			var pass, fail []string
			if failing[tree] == nil {
				failing[tree] = map[string]bool{}
			}
			for _, name := range tests {
				if rnd.IntN(4) == 0 {
					fail = append(fail, name)
					failing[tree][flags+name] = true
				} else {
					pass = append(pass, name)
					delete(failing[tree], flags+name)
				}
			}
			got := stillFailing(path, tree, aRun(flags+"-run ^("+strings.Join(tests, "|")+")$ ./app", strings.Join(pass, " "), strings.Join(fail, " ")), false)
			all++
			switch bad := len(failing[tree]) > 0; {
			case bad && len(got.Tests)+len(got.Broke) == 0:
				t.Fatalf("on %s %v fail, and nothing is said to", tree, failing[tree])
			case !bad && len(got.Tests)+len(got.Broke) > 0:
				early++
			}
		}
	}
	t.Logf("%d runs, %d said to be failing that aren't", all, early)
}

func TestFlagsThatCount(t *testing.T) {
	flags, picked := flagsOf(strings.Fields("env -u X nice go test -timeout 90m -race -tags inouttest ./app -run TestSave -count=1 -v ./map/"))
	if flags != "-race -tags inouttest" || picked != "run=TestSave" {
		t.Errorf("%q, %q", flags, picked)
	}
}

func TestWhatInOutIsToldOfARun(t *testing.T) {
	now := time.Unix(9, 0)
	two := failing{Tests: []string{"x TestA\t", "x TestA\t-race", "x TestB\t"}}
	for _, c := range []struct {
		name          string
		before, after string
		s             summary
		left          failing
		more          string
		want          *stage.Run
	}{
		{"passed", "a", "a", summary{Ran: 3}, failing{}, "", &stage.Run{Tree: "a", At: 9, Tests: 3}},
		{"failed", "a", "a", summary{Ran: 3}, two, "", &stage.Run{Tree: "a", At: 9, Tests: 3, Failing: 2}},
		{"didn't build", "a", "a", summary{}, failing{Broke: []string{"x"}}, "", &stage.Run{Tree: "a", At: 9, Broke: true}},
		{"the files changed", "a", "b", summary{Ran: 3}, failing{}, "", nil},
		{"failed as the files changed", "a", "b", summary{Ran: 3}, two, "", &stage.Run{Tree: "a", At: 9, Tests: 3, Failing: 2}},
		{"no test ran", "a", "a", summary{}, failing{}, "", nil},
		{"more to come", "a", "a", summary{Ran: 3}, failing{}, "1", nil},
		{"failed, more to come", "a", "a", summary{Ran: 3}, two, "1", &stage.Run{Tree: "a", At: 9, Tests: 3, Failing: 2}},
		{"changed since a part before", "b", "b", summary{Ran: 3, Tree: "a"}, failing{}, "", nil},
		{"changed in a part before", "a", "a", summary{Ran: 3, Changed: true}, failing{}, "", nil},
	} {
		t.Setenv("INOUT_TEST_MORE", c.more)
		got := c.s.run(c.before, c.after, c.left, now)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// Go's own output, read by the relay: which packages broke with tests not run.
func TestWhichPackagesBroke(t *testing.T) {
	r := newRepo(t)
	r.write("map/map.go", "package map_\n\nconst X = \n")
	r.write("list/list_test.go", "package list\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) { os.Exit(3) }\n\nfunc TestList(t *testing.T) {}\n")
	var out screen
	rel := newRelay(&out, &out, false)
	runner{files: t.TempDir(), out: &out, errOut: &out}.start([]string{"go", "test", "-json", "./..."}, "", rel)
	var got []string
	for pkg := range rel.broke {
		got = append(got, strings.TrimPrefix(pkg, "example.com/recipes/"))
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"list", "map"}) || rel.ended[app] {
		t.Errorf("%v broke, ended %v:\n%s", got, rel.ended, out.text.String())
	}
}
