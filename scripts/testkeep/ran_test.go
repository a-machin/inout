package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
)

func aRun(args string, pass, fail string) outcomes {
	o := outcomes{packages: map[string]result{}, ended: map[string]bool{app: fail == ""}, broke: map[string]bool{}, args: strings.Fields("go test " + args), failed: fail != "", started: time.Now()}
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
		got := stillFailing(path, c.tree, func() outcomes { c.o.started = time.Now(); return c.o }(), c.add, time.Now())
		if got.Count() != c.tests || len(got.Broke) != c.broke {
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
			got := stillFailing(path, tree, aRun(flags+"-run ^("+strings.Join(tests, "|")+")$ ./app", strings.Join(pass, " "), strings.Join(fail, " ")), false, time.Now())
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
	t.Setenv("GOFLAGS", "")
	flags, picked := flagsOf(strings.Fields("env -u X nice go test -timeout 90m -race -tags inouttest ./app -run TestSave -count=1 -parallel 2 -v ./map/"))
	if flags != "-parallel=2 -race -tags inouttest" || picked != "run=TestSave" {
		t.Errorf("%q, %q", flags, picked)
	}
}

func TestWhatInOutIsToldOfARun(t *testing.T) {
	now := time.Unix(9, 0)
	two := failing{Tests: map[string]int64{"x TestA\t": 1, "x TestA\t-race": 1, "x TestB\t": 1}}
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
		{"didn't build", "a", "a", summary{}, failing{Broke: map[string]int64{"x": 1}}, "", &stage.Run{Tree: "a", At: 9, Broke: true}},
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

// A run that was cut off never ends in a pass, and what had failed by then counts.
func TestACutOffRunIsNoPass(t *testing.T) {
	var out screen
	rel := newRelay(&out, &out, false)
	for _, l := range []string{
		`{"Action":"run","Package":"a","Test":"TestMap"}`, `{"Action":"pass","Package":"a","Test":"TestMap"}`, `{"Action":"pass","Package":"a"}`,
		`{"Action":"run","Package":"b","Test":"TestSave"}`, `{"Action":"fail","Package":"b","Test":"TestSave"}`, `{"Action":"run","Package":"b","Test":"TestList"}`,
	} {
		rel.line([]byte(l + "\n"))
	}
	rel.end()
	if len(rel.results["b"].Fail) != 1 || rel.results["b"].Fail["TestList"] != nil {
		t.Errorf("%+v", rel.results)
	}
	t.Setenv("INOUT_SOCKET", "")
	store := t.TempDir()
	r := runner{}
	for _, c := range []struct {
		name string
		o    outcomes
		want int
	}{
		{"stopped", outcomes{packages: rel.results, ended: rel.ended, broke: rel.broke, args: []string{"go", "test", "./..."}, failed: true, stopped: true, cut: true}, 1},
		{"killed", outcomes{args: []string{"go", "test", "./..."}, failed: true, cut: true}, 2},
		{"the same in another folder passes", outcomes{dir: "plugins/tally", args: []string{"go", "test", "./..."}, started: time.Now().Add(time.Hour)}, 2},
	} {
		var s summary
		r.told(store, "/recipes", "a", "a", c.o, "", &s)
		left := stillFailing(stage.FailingFile(store, "/recipes"), "a", outcomes{args: []string{"go", "test", "./none"}}, true, time.Now())
		if got := len(left.Tests) + len(left.Broke); got != c.want {
			t.Errorf("%s: %+v, want %d", c.name, left, c.want)
		}
		if c.o.cut && !s.Changed {
			t.Errorf("%s: it could still be said to have passed", c.name)
		}
	}
}

// A long run that passed a test before another run saw it fail doesn't clear it.
func TestAnEarlierPassClearsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "me.json")
	slow := aRun("./app", "TestSave", "")
	stillFailing(path, "a", aRun("./app", "", "TestSave"), false, slow.started.Add(time.Second))
	if left := stillFailing(path, "a", slow, false, slow.started.Add(time.Minute)); left.Count() != 1 {
		t.Errorf("%+v", left)
	}
}

// What fails is there for InOut to find as it happens, without InOut being told
// and before the run ends, as a run that's killed never gets that far.
func TestAFailureIsKeptAtOnce(t *testing.T) {
	r := newRepo(t)
	end := filepath.Join(t.TempDir(), "end")
	t.Setenv("END", end)
	r.write("app/last_test.go", `package app

import (
	"os"
	"testing"
	"time"
)

func TestTheLast(t *testing.T) {
	for range 600 {
		if _, err := os.Stat(os.Getenv("END")); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
`)
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "slow")
	tree := filepath.Join(t.TempDir(), "login")
	r.git("worktree", "add", "-q", tree, "-b", "login-page")
	t.Chdir(tree)
	root := stage.Worktree(tree)
	at := treeOf("")
	passed := stage.Run{Tree: at, At: 5, Tests: 2}
	is := func(tree string) stage.Run {
		t.Helper()
		got, err := stage.StillFailing(root, tree, passed)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := is(at); got != passed {
		t.Errorf("before any failed: %+v", got)
	}
	var out screen
	done := make(chan int)
	go func() {
		done <- runner{files: t.TempDir(), command: []string{"go", "test", "./app"}, out: &out, errOut: &out, stopped: make(chan os.Signal, 1)}.run()
	}()
	for until := time.Now().Add(50 * time.Second); is(at).Failing == 0 && time.Now().Before(until); {
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case <-done:
		t.Fatal("it had ended already")
	default:
	}
	if got := is(at); got.Failing != 1 || got.At == 5 {
		t.Errorf("as it runs: %+v", got)
	}
	if err := os.WriteFile(end, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if <-done == 0 {
		t.Error("it passed")
	}
	if got := is(at); got.Failing != 1 {
		t.Errorf("when it ended: %+v", got)
	}
	if got := is("other"); got != passed {
		t.Errorf("other files: %+v", got)
	}
}

// When git doesn't say what was tested, what failed counts against any files,
// until a run that git does name passes it.
func TestAFailureOnUnknownFiles(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	common := t.TempDir()
	is := func(tree string) stage.Stage {
		t.Helper()
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+filepath.Join(common, "worktrees", "login")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(stage.FailingFile(common, "/recipes"))
		if err != nil {
			t.Fatal(err)
		}
		if err := put(stage.FailingFile(common, root), string(b)); err != nil {
			t.Fatal(err)
		}
		got, err := stage.StillFailing(root, tree, stage.Run{Tree: tree, Tests: 1})
		if err != nil {
			t.Fatal(err)
		}
		return stage.Of(stage.Facts{Branch: "login-page", Made: true, Tree: tree}, got)
	}
	run := func(before string, o outcomes) {
		runner{}.told(common, "/recipes", before, before, o, "", &summary{})
	}
	run("", aRun("./app", "TestMap", "TestSave"))
	if a, b := is("a").Name, is("b").Name; a != stage.Build || b != stage.Build {
		t.Errorf("%q and %q, on files that may be the ones that failed", a, b)
	}
	run("a", aRun("-run TestMap ./app", "TestMap", ""))
	if is("a").Name != stage.Test {
		t.Error("another test passing hides it")
	}
	run("a", aRun("./app", "TestMap TestSave", ""))
	if is("a").Name != stage.Passed {
		t.Error("it still counts once it has passed")
	}
}
