package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
)

const app = "example.com/recipes/app"

var testNow = time.Unix(1_800_000_000, 0)

// ran is a run of TestSave and TestMap in app, by session, on commit, with the
// tests that failed.
func ran(session, commit string, clean bool, fails ...string) record {
	res := result{}
	for _, t := range []string{"TestMap", "TestSave"} {
		if slices.Contains(fails, t) {
			res.fail(t, nil)
		} else {
			res.Pass = append(res.Pass, t)
		}
	}
	return record{At: testNow.Add(-time.Hour).Unix(), Commit: commit, Clean: clean, Session: session, Flags: []string{}, Packages: map[string]result{app: res}}
}

func batch() start {
	return start{name: "batch-2", commit: "base", away: map[string]int{"base": 0, "older": 3}}
}

func told(this record, runs ...record) string {
	b := batch()
	return words(lookUp(runs, this, this.failures(), b), b, "example.com/recipes", true, testNow)
}

func TestWhatASessionReads(t *testing.T) {
	mine := ran("me", "mine", false, "TestSave")
	for _, c := range []struct {
		name string
		this record
		runs []record
		want []string
		not  []string
	}{
		{"it passes there", mine, []record{ran("a", "base", true), ran("b", "base", true)},
			[]string{"TestSave (./app)", "Without your change: passed, 2 of 2 runs on batch-2 where this branch started, most recently 1 hour ago. Look at your change first.",
				"Other sessions: failed in 0 of their last 2 runs."}, []string{"This session"}},
		{"it fails there", mine, []record{ran("a", "base", true, "TestSave")},
			[]string{"Without your change: it failed too, 1 of 1 run on batch-2 where", "failed in 1 of their last 1 run, in 1 session."}, []string{"Look at your change"}},
		{"it fails there sometimes", mine, []record{ran("a", "base", true, "TestSave"), ran("b", "base", true)},
			[]string{"it failed sometimes, 1 of 2 runs on batch-2", "It has both passed and failed on the same commit."}, nil},
		{"nobody ran it there", mine, nil,
			[]string{"not known, as nobody has run it on batch-2 where this branch started. To find out: scripts/test -base ./app -run '^TestSave$'",
				"Other sessions: none has run it lately."}, nil},
		{"what was there had changes", mine, []record{ran("a", "base", false, "TestSave")},
			[]string{"Without your change: not known"}, nil},
		{"only on one before", mine, []record{ran("a", "older", true), ran("a", "later", true, "TestSave")},
			[]string{"not known. It passed, 1 of 1 run on batch-2, 3 commits before this branch started", "scripts/test -base"}, nil},
		{"only on one after, which may have the change in it", mine, []record{ran("a", "later", true, "TestSave")},
			[]string{"Without your change: not known"}, []string{"failed too"}},
		{"now and then, elsewhere", mine, []record{ran("a", "x", false, "TestSave"), ran("b", "y", false, "TestSave"), ran("b", "y", false), ran("c", "z", false)},
			[]string{"failed in 2 of their last 4 runs, in 2 sessions."}, []string{"same commit"}},
		{"its own runs are apart", mine, []record{ran("me", "mine", false, "TestSave"), ran("me", "mine", false)},
			[]string{"none has run it lately", "This session before now: failed in 1 of 2 runs."}, nil},
		{"with nothing changed", ran("me", "base", true, "TestSave"), nil,
			[]string{"can't be told: this run is of batch-2 where this branch started, with nothing uncommitted."}, []string{"-base", "failed too"}},
	} {
		got := told(c.this, c.runs...)
		for _, want := range append(c.want, "a failure is still a failure") {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in\n%s", c.name, want, got)
			}
		}
		for _, not := range c.not {
			if strings.Contains(got, not) {
				t.Errorf("%s: %q in\n%s", c.name, not, got)
			}
		}
		_, each, _ := strings.Cut(got, "\n  ")
		if len(each) > 600 {
			t.Errorf("%s: %d characters for one test", c.name, len(each))
		}
	}
}

// A run with -race can fail where one without can't, so neither says anything
// of the other. What to run to find out has the same flags.
func TestARunWithOtherFlagsIsNotAnAnswer(t *testing.T) {
	with := func(r record, flags ...string) record {
		r.Flags = flags
		return r
	}
	mine := with(ran("me", "mine", true, "TestSave"), "-race")
	old := ran("b", "base", true)
	old.Flags = nil // kept before flags were
	got := told(mine, ran("a", "base", true), old, ran("a", "mine", true), ran("me", "other", true))
	for _, want := range []string{
		"Without your change: not known, as nobody has run it with -race on batch-2 where this branch started. To find out: scripts/test -base ./app -run '^TestSave$' -race\n",
		"Other sessions: none has run it with -race lately.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	for _, not := range []string{"passed", "This session"} {
		if strings.Contains(got, not) {
			t.Errorf("%q in\n%s", not, got)
		}
	}
	got = told(mine, with(ran("a", "base", true, "TestSave"), "-race"), with(ran("me", "other", true), "-race"), ran("b", "base", true))
	for _, want := range []string{"it failed too, 1 of 1 run with -race on batch-2", "failed in 1 of their last 1 run with -race, in 1 session.", "failed in 0 of 1 run with -race."} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	// And a failure with -race says nothing of a run without.
	if got = told(ran("me", "mine", false, "TestSave"), with(ran("a", "base", true, "TestSave"), "-race")); !strings.Contains(got, "nobody has run it on batch-2") || strings.Contains(got, "-race") {
		t.Error(got)
	}
}

func TestTheFlagsThatCount(t *testing.T) {
	for _, c := range []struct{ goflags, args, want string }{
		{"", "-timeout 90m ./app -run ^TestX$", ""},
		{"-buildvcs=false -trimpath", "-v -count=1 -failfast -race=false ./app", ""},
		{"", "-race ./...", "-race"},
		{"", "--race=true example.com/recipes/app", "-race"},
		{"", "-tags inouttest -race ./app -skip X", "-race -tags=inouttest"},
		{"-trimpath -race", "-race -tags=inouttest ./app", "-race -tags=inouttest"},
		{"", "-count 20 -short ./app", "-count=20 -short"},
		{"", "-race ./app -args -slow x", "-race -args -slow x"},
		{"", "-tags=a|b ./app", "'-tags=a|b'"},
	} {
		t.Setenv("GOFLAGS", c.goflags)
		got := testFlags(append([]string{"env", "-u", "X", "go", "test"}, strings.Fields(c.args)...))
		if got == nil || shown(got) != c.want {
			t.Errorf("%s with %q: %q, want %q", c.args, c.goflags, shown(got), c.want)
		}
	}
}

func TestOnlySoManyAreLookedUp(t *testing.T) {
	this := record{Session: "me", Flags: []string{}, Packages: map[string]result{app: {}}}
	res := result{}
	for i := range toldOf + 5 {
		res.fail(fmt.Sprintf("Test%02d", i), nil)
	}
	this.Packages[app] = res
	got := told(this)
	if !strings.Contains(got, "Test09") || strings.Contains(got, "Test10") || !strings.Contains(got, "5 tests more failed, not looked up here.") {
		t.Error(got)
	}
}

// Another part of a test having failed isn't this failure.
func TestAnotherPartOfATestIsAnotherFailure(t *testing.T) {
	with := func(session, commit string, clean bool, parts ...string) record {
		return record{At: testNow.Unix(), Session: session, Commit: commit, Clean: clean, Flags: []string{}, Packages: map[string]result{app: {Fail: map[string][]string{"TestSave": parts}}}}
	}
	got := told(with("me", "mine", false, "b"), with("a", "base", true, "a"))
	if !strings.Contains(got, "another part of it failed, not this one, in 1 of 1 run") || !strings.Contains(got, "failed in 0 of their last 1 run") {
		t.Error(got)
	}
	for _, c := range []struct {
		now, then []string
		want      outcome
	}{
		{[]string{"a"}, []string{"a", "b"}, failed},
		{[]string{"a", "b"}, []string{"a"}, failedElsewhere},
		{nil, nil, failed},
		{nil, []string{"a"}, failedElsewhere},
		{[]string{"a"}, nil, failedElsewhere},
	} {
		if how := (failure{app, "TestSave", c.now}).how(with("a", "base", true, c.then...)); how != c.want {
			t.Errorf("%v after %v: %d, want %d", c.now, c.then, how, c.want)
		}
	}
}

func TestTheLineForAFinishedSession(t *testing.T) {
	too, not := finding{base: tally{ran: 2, failed: 2}}, finding{base: tally{ran: 2}}
	too.test, not.test = "TestMap", "TestSave"
	flaky := not
	flaky.both = true
	once, old := too, too
	once.base.failed = 1
	old.baseAway = 40
	same := finding{failure: too.failure, now: true, base: too.base}
	unknown := finding{failure: failure{test: "TestNew"}}
	for _, c := range []struct {
		found  []finding
		failed bool
		want   string
	}{
		{nil, false, ""},
		{nil, true, "the run failed before any test did"},
		{[]finding{too}, true, "TestMap failed, and fails without its change too"},
		{[]finding{not}, true, "TestSave failed, and passes without its change"},
		{[]finding{flaky}, true, "TestSave failed, and passes without its change. It fails now and then"},
		{[]finding{unknown}, true, "TestNew failed, and it isn't known whether it does without its change"},
		{[]finding{same}, true, "TestMap failed, and it isn't known whether it does without its change"},
		{[]finding{once}, true, "TestMap failed, and has failed without its change before"},
		{[]finding{old}, true, "TestMap failed, and has failed without its change before"},
		{[]finding{too, not, flaky, unknown}, true, "4 tests failed: 1 without its change too, 2 only with its change, 1 not known. 1 of them now and then"},
	} {
		var s summary
		s.add(c.found, c.failed)
		s.add(nil, false) // the parts of a full run that follow
		if got := s.line(); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

func relayed(verbose bool, events ...string) (string, *relay) {
	var out bytes.Buffer
	r := newRelay(&out, &out, verbose)
	for _, e := range events {
		r.line([]byte(e + "\n"))
	}
	r.end()
	return out.String(), r
}

func said(action, test, output string) string {
	b, _ := json.Marshal(event{action, "p", test, output})
	return string(b)
}

func TestResultsFromTheOutput(t *testing.T) {
	out, r := relayed(false,
		said("start", "", ""), said("run", "TestA", ""), said("output", "TestA", "=== RUN   TestA\n"), said("output", "TestA", "    a_test.go:9: logged\n"), said("output", "TestA", "        and more\n"), said("output", "TestA", "panic: a clue\n"), said("output", "TestA", "--- PASS: TestA (0.00s)\n"), said("pass", "TestA", ""),
		said("run", "TestB", ""), said("run", "TestB/x", ""), said("output", "TestB/x", "    b_test.go:3: no\n"), said("fail", "TestB/x", ""), said("run", "TestB/y", ""), said("pass", "TestB/y", ""), said("fail", "TestB", ""),
		said("run", "TestC", ""), said("skip", "TestC", ""),
		said("output", "", "FAIL\n"), said("output", "", "FAIL\tp\t0.1s\n"), said("fail", "", ""), "FAIL")
	if want := "panic: a clue\n    b_test.go:3: no\nFAIL\nFAIL\tp\t0.1s\nFAIL\n"; out != want {
		t.Errorf("printed %q, want %q", out, want)
	}
	if want := (result{Pass: []string{"TestA"}, Fail: map[string][]string{"TestB": {"x"}}}); !reflect.DeepEqual(r.results["p"], want) {
		t.Errorf("%+v, want %+v", r.results["p"], want)
	}

	// With no test to blame, what was printed is still shown.
	out, _ = relayed(false, said("run", "TestA", ""), said("output", "TestA", "WARNING: a clue\n"), said("pass", "TestA", ""), said("output", "", "exit status 3\n"), said("fail", "", ""))
	if out != "WARNING: a clue\nexit status 3\n" {
		t.Errorf("printed %q", out)
	}

	// Go's cache isn't another run.
	if _, r = relayed(false, said("run", "TestA", ""), said("pass", "TestA", ""), said("output", "", "ok  \tp\t(cached)\n"), said("pass", "", "")); len(r.results) != 0 {
		t.Errorf("a cached result was taken: %+v", r.results)
	}

	// The test it stopped in is what failed, unless there were several.
	_, r = relayed(false, said("run", "TestA", ""), said("output", "TestA", "panic: timed out\n"), said("fail", "", ""))
	if _, ok := r.results["p"].Fail["TestA"]; !ok {
		t.Errorf("the test that hung: %+v", r.results)
	}
	// One that was only waiting while another failed isn't to blame.
	_, r = relayed(false, said("run", "TestA", ""), said("run", "TestB", ""), said("fail", "TestA", ""), said("fail", "", ""))
	if _, ok := r.results["p"].Fail["TestB"]; ok {
		t.Errorf("one that was waiting: %+v", r.results)
	}
	if _, r = relayed(false, said("run", "TestA", ""), said("run", "TestB", ""), said("fail", "", "")); len(r.results) != 0 {
		t.Errorf("two were going: %+v", r.results)
	}

	// One that's stopped before its package ends still shows what it said.
	if out, _ = relayed(false, said("run", "TestA", ""), said("output", "TestA", "half\n")); out != "half\n" {
		t.Errorf("printed %q", out)
	}
}

func TestWhichRunsAreRead(t *testing.T) {
	for _, c := range []struct {
		args string
		how  int
	}{
		{"./app", quiet}, {"-race -run X ./app", quiet}, {"-v=false ./app", quiet}, {"-v ./app", verbose}, {"-test.v ./app", verbose},
		{"-json ./app", plain}, {"-c ./app", plain}, {"-bench=. ./app", plain}, {"-list . ./app", plain}, {"./app -args -json", quiet},
	} {
		command := append([]string{"env", "-u", "X", "go", "test"}, strings.Fields(c.args)...)
		got, how := testArgs(command)
		if how != c.how || (how != plain) != (got[5] == "-json" && len(got) == len(command)+1) {
			t.Errorf("%s: %d, %v", c.args, how, got)
		}
	}
}

func TestTheOldestRunsGo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	for i, age := range []time.Duration{keepFor + time.Hour, 2 * time.Hour, time.Hour} {
		if err := save(dir, ran("a", fmt.Sprint(i), true), testNow.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, fmt.Sprintf("%019d-1%s", testNow.UnixNano(), recordEnd)), []byte("not one"), 0o600)
	prune(dir, testNow)
	got := load(dir)
	if len(got) != 2 || got[0].Commit != "2" || got[1].Commit != "1" {
		t.Errorf("%+v", got)
	}
	if !reflect.DeepEqual(got[0].Packages, ran("a", "2", true).Packages) {
		t.Errorf("came back as %+v", got[0])
	}
}

// A thousand runs, one in twenty of them of everything, stay under the size
// that's kept and are looked through in well under a second.
func TestAFullStoreIsSmallAndQuick(t *testing.T) {
	dir := t.TempDir()
	run := func(i, packages int) record {
		r := record{At: testNow.Unix(), Commit: fmt.Sprintf("%040x", i), Branch: "login-page", Session: fmt.Sprint(i % 40), Flags: []string{}, Packages: map[string]result{}}
		for p := range packages {
			res := result{}
			for n := range 100 {
				res.Pass = append(res.Pass, fmt.Sprintf("TestTheRecipePage%dShowsStep%dOnceItsSaved", p, n))
			}
			res.fail("TestSave", nil)
			r.Packages[fmt.Sprintf("%s%d", app, p)] = res
		}
		return r
	}
	for i := range keepRuns + 20 {
		packages := 1
		if i%20 == 0 {
			packages = 60
		}
		if err := save(dir, run(i, packages), testNow.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	var size int64
	entries := saved(dir)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		size += info.Size()
	}
	if len(entries) > keepRuns || size > keepSize {
		t.Errorf("%d runs in %d bytes", len(entries), size)
	}
	began := time.Now()
	this := run(1, 1)
	found := lookUp(load(dir), this, this.failures(), batch())
	took := time.Since(began)
	t.Logf("%d runs, %d KB, looked through in %v", len(entries), size>>10, took)
	if len(found) != 1 || found[0].others.ran != lastRuns {
		t.Errorf("found %+v", found)
	}
	if took > 5*time.Second { // the aim is far less, but this Mac is a busy one
		t.Errorf("it took %v", took)
	}
}

// repo is a made-up repo with a module in it, which the test then runs in.
type repo struct{ t *testing.T }

func newRepo(t *testing.T) repo {
	t.Helper()
	r := repo{t}
	t.Chdir(t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("INOUT_TAB_ID", "me")
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Sam")
		t.Setenv("GIT_"+who+"_EMAIL", "sam@example.com")
	}
	r.git("init", "-q", "-b", "main")
	r.write("go.mod", "module example.com/recipes\n\ngo 1.26\n")
	r.write("app/app.go", "package app\n\nconst Saved = true\n")
	r.write("app/app_test.go", `package app

import "testing"

func TestSave(t *testing.T) {
	if !Saved {
		t.Error("it isn't saved")
	}
}

func TestMap(t *testing.T) { t.Error("no map") }
`)
	r.commit("the start")
	return r
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r repo) write(path, text string) {
	r.t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit(what string) string {
	r.git("add", ".")
	r.git("commit", "-q", "--allow-empty", "-m", what)
	return r.git("rev-parse", "HEAD")
}

// test runs go test there, and is its exit code, its output and the notes.
// screen takes both of a run's outputs, as a terminal does. One bytes.Buffer
// can't: exec's copy of one wipes what is written to it meanwhile.
type screen struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *screen) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(b)
}

func (r repo) test(base bool, args ...string) (int, string, string) {
	r.t.Helper()
	var out screen
	run := runner{files: r.t.TempDir(), command: append([]string{"go", "test", "-count=1"}, args...), out: &out, errOut: &out}
	code := 0
	if base {
		code = run.onBase()
	} else {
		code = run.run()
	}
	notes, _ := os.ReadFile(filepath.Join(run.files, "notes"))
	return code, out.text.String(), string(notes)
}

func TestWhereABranchStarted(t *testing.T) {
	r := newRepo(t)
	first := r.git("rev-parse", "HEAD")
	is := func(what, name, commit string) {
		t.Helper()
		if b := findBase("", readState("")); b.name != name || b.commit != commit {
			t.Errorf("%s: from %s %s, want %s %s", what, b.name, b.commit, name, commit)
		}
	}
	is("main, with nothing changed and nothing before", "main", first)
	r.git("switch", "-q", "-c", "batch-1")
	onBatch := r.commit("on the batch")
	r.git("switch", "-q", "-c", "login-page")
	is("a new branch", "batch-1", onBatch)
	r.commit("mine")
	is("with a commit", "batch-1", onBatch)
	r.git("switch", "-q", "batch-1")
	r.git("merge", "-q", "--no-ff", "-m", "Merge login-page", "login-page")
	r.git("switch", "-q", "login-page")
	is("once it's merged", "batch-1", onBatch)
	r.git("switch", "-q", "main")
	second := r.commit("another")
	is("main, with nothing changed", "main", first)
	r.write("new.txt", "x")
	is("main, with a change", "main", second)
}

// A branch that merges its batch in starts from what it merged. If its own work
// was in there, that's said.
func TestWhereABranchStartedAfterAMerge(t *testing.T) {
	r := newRepo(t)
	from := func(what, want string) {
		t.Helper()
		if b := findBase("", readState("")); b.name != "batch-1" || b.commit != want {
			t.Errorf("%s: from %s %s, want batch-1 %s", what, b.name, b.commit, want)
		}
	}
	r.git("switch", "-q", "-c", "batch-1")
	r.commit("on the batch")
	r.git("switch", "-q", "-c", "login-page")
	r.commit("mine")
	r.git("switch", "-q", "batch-1")
	later := r.commit("later on the batch")
	r.git("switch", "-q", "login-page")
	r.git("merge", "-q", "--no-ff", "-m", "Merge batch-1", "batch-1")
	from("after merging it", later)
	r.commit("more of mine")
	from("with more since", later)

	r.git("switch", "-q", "batch-1")
	r.git("merge", "-q", "--no-ff", "-m", "Merge login-page", "login-page")
	r.commit("after it was merged")
	r.git("switch", "-q", "login-page")
	r.commit("still more")
	r.git("merge", "-q", "--no-ff", "-m", "Merge batch-1 again", "batch-1")
	b := findBase("", readState(""))
	if last := r.git("rev-parse", "batch-1"); b.commit != last || !b.mixed || b.others {
		t.Errorf("merging back what has its own work: %+v, want %s, mixed and nothing of others", b, last)
	}
}

// What a run on the start can and can't say, by what else the branch has.
func TestWhatIsInTheStart(t *testing.T) {
	for name, c := range map[string]struct {
		do            func(r repo) (want string)
		mixed, others bool
	}{
		"moved onto the batch that merged it, by a fast-forward": {mixed: true, do: func(r repo) string {
			r.commit("mine")
			r.git("switch", "-q", "batch-1")
			r.git("merge", "-q", "--no-ff", "-m", "Merge login-page", "login-page")
			want := r.git("rev-parse", "HEAD")
			r.git("switch", "-q", "login-page")
			r.git("merge", "-q", "--ff-only", "batch-1")
			r.commit("more of mine")
			return want
		}},
		"another branch merged in": {others: true, do: func(r repo) string {
			want := r.git("rev-parse", "batch-1")
			r.git("switch", "-q", "-c", "recipes")
			r.commit("recipes")
			r.git("switch", "-q", "login-page")
			r.commit("mine")
			r.git("merge", "-q", "--no-ff", "-m", "Merge recipes", "recipes")
			return want
		}},
		"main merged in, then the batch": {others: true, do: func(r repo) string {
			want := r.git("rev-parse", "batch-1")
			r.git("switch", "-q", "main")
			r.commit("on main")
			r.git("switch", "-q", "login-page")
			r.git("merge", "-q", "--no-ff", "-m", "Merge main", "main")
			r.git("switch", "-q", "batch-1")
			want = r.commit("later on the batch")
			r.git("switch", "-q", "login-page")
			r.git("merge", "-q", "--no-ff", "-m", "Merge batch-1", "batch-1")
			return want
		}},
		"the next batch, which merged the first": {do: func(r repo) string {
			r.commit("mine")
			r.git("switch", "-q", "-c", "batch-2", "main")
			r.git("merge", "-q", "--no-ff", "-m", "Merge batch-1", "batch-1")
			want := r.commit("on the next")
			r.git("switch", "-q", "login-page")
			r.git("merge", "-q", "--no-ff", "-m", "Merge batch-2", "batch-2")
			return want
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			r.git("switch", "-q", "-c", "batch-1")
			r.commit("on the batch")
			r.git("switch", "-q", "-c", "login-page")
			want := c.do(r)
			if b := findBase("", readState("")); b.commit != want || b.mixed != c.mixed || b.others != c.others {
				t.Errorf("from %s %s, mixed %v, others %v. Want %s, %v, %v", b.name, b.commit, b.mixed, b.others, want, c.mixed, c.others)
			}
		})
	}
}

// A pass where the start lacks something the branch has merged doesn't say the
// change broke it.
func TestAPassWithoutWhatWasMergedIsNotAnAnswer(t *testing.T) {
	b := start{name: "batch-2", commit: "base", away: map[string]int{"base": 0}, others: true}
	there := record{Session: "a", Commit: "base", Clean: true, At: 1, Flags: []string{}, Packages: map[string]result{"app": {Pass: []string{"TestSave"}}}}
	found := lookUp([]record{there}, record{Session: "me", Commit: "mine", Clean: true, Flags: []string{}}, []failure{{pkg: "app", test: "TestSave"}}, b)
	if got := found[0].without(b, "./app", true, time.Unix(60, 0)); !strings.Contains(got, "your change or something this branch has merged") {
		t.Error(got)
	}
	var s summary
	if s.add(found, true); s.Not != 0 {
		t.Errorf("the block says %s", s.line())
	}
}

// Where the start has some of the branch's own work in it, a failure there may
// be the branch's own, so it isn't said to fail without the change.
func TestAFailureWhereItsOwnWorkIsMayBeItsOwn(t *testing.T) {
	b := start{name: "batch-2", commit: "base", away: map[string]int{"base": 0}, mixed: true}
	mine := record{Session: "me", Commit: "mine", Clean: true, Flags: []string{}}
	f := []failure{{pkg: "app", test: "TestSave"}}
	run := func(fail bool) record {
		p := result{Pass: []string{"TestSave"}}
		if fail {
			p = result{Fail: map[string][]string{"TestSave": nil}}
		}
		return record{Session: "a", Commit: "base", Clean: true, At: 1, Flags: []string{}, Packages: map[string]result{"app": p}}
	}
	found := lookUp([]record{run(true)}, mine, f, b)
	if got := found[0].without(b, "./app", true, time.Unix(60, 0)); !strings.Contains(got, "not known. It failed, 1 of 1 run on batch-2") || !strings.Contains(got, "is in there, so it may be yours") {
		t.Errorf("failed there: %s", got)
	}
	var s summary
	s.add(found, true)
	if s.Too+s.Before+s.Not != 0 {
		t.Errorf("the block says it's known: %s", s.line())
	}
	found = lookUp([]record{run(false)}, mine, f, b)
	if got := found[0].without(b, "./app", true, time.Unix(60, 0)); !strings.Contains(got, "Look at your change first") {
		t.Errorf("passed there: %s", got)
	}
	if got := baseWords(run(true), 1, b); strings.Contains(got, "without your change") || !strings.Contains(got, "1 failed") {
		t.Errorf("-base there: %s", got)
	}
}

// Another branch's work that both have merged isn't this one's own.
func TestWhereABranchStartedWithAnothersWork(t *testing.T) {
	r := newRepo(t)
	r.git("switch", "-q", "-c", "batch-1")
	r.commit("on the batch")
	r.git("switch", "-q", "-c", "recipes")
	r.commit("recipes")
	r.git("switch", "-q", "batch-1")
	r.git("switch", "-q", "-c", "login-page")
	r.commit("mine")
	r.git("merge", "-q", "--no-ff", "-m", "Merge recipes", "recipes")
	r.git("switch", "-q", "batch-1")
	r.git("merge", "-q", "--no-ff", "-m", "Merge recipes there", "recipes")
	later := r.commit("later on the batch")
	r.git("switch", "-q", "login-page")
	r.git("merge", "-q", "--no-ff", "-m", "Merge batch-1", "batch-1")
	if b := findBase("", readState("")); b.commit != later {
		t.Errorf("from %s %s, want %s", b.name, b.commit, later)
	}
}

// One left half added by a run that was killed is locked, and doesn't stop the
// next.
func TestALockedWorktreeIsCleared(t *testing.T) {
	r := newRepo(t)
	r.git("switch", "-q", "-c", "login-page")
	r.commit("mine")
	at := baseTree(readState("").common)
	r.git("worktree", "add", "-q", "--detach", "--lock", at, "main")
	if err := os.Remove(filepath.Join(at, ".git")); err != nil { // killed before it was whole
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other") // whose folder is away just now
	r.git("worktree", "add", "-q", "--detach", other, "main")
	if err := os.Rename(other, other+"-away"); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := r.test(true, "./app", "-run", "TestSave"); code != 0 {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(r.git("worktree", "list"), other) {
		t.Error("another worktree was forgotten")
	}
}

// A run that was stopped isn't kept, as go calls the test it was in failed.
func TestAStoppedRunIsNotKept(t *testing.T) {
	newRepo(t)
	stopped := make(chan os.Signal, 1)
	stopped <- os.Interrupt
	var out screen
	run := runner{files: t.TempDir(), command: []string{"go", "test", "-count=1", "./app"}, out: &out, errOut: &out, stopped: stopped}
	if code := run.run(); code != 1 {
		t.Errorf("exit %d", code)
	}
	if got := load(storeDir(readState("").common)); len(got) != 0 {
		t.Errorf("kept %+v", got)
	}
}

// The whole of it: a run on the base commit, then the change, with go's exit
// code each time.
func TestARunSaysWhatFailedBefore(t *testing.T) {
	r := newRepo(t)
	r.git("switch", "-q", "-c", "login-page")
	r.commit("mine")
	r.write("app/app.go", "package app\n\nconst Saved = false\n")

	code, out, notes := r.test(false, "./app")
	if code != 1 || !strings.Contains(out, "--- FAIL: TestSave") || !strings.Contains(out, "it isn't saved") || !strings.Contains(out, "--- FAIL: TestMap") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if n := strings.Count(notes, "nobody has run it on main where this branch started"); n != 2 {
		t.Errorf("not known for %d, want 2:\n%s", n, notes)
	}

	code, out, notes = r.test(true, "./app")
	if code != 1 || !strings.Contains(out, "without your change") || strings.Contains(out, "TestSave") || !strings.Contains(out, "--- FAIL: TestMap") {
		t.Errorf("on the base, exit %d:\n%s", code, out)
	}
	if !strings.Contains(notes, "without your change: 1 failed, 1 passed.") {
		t.Errorf("on the base: %s", notes)
	}
	if n := strings.Count(r.git("worktree", "list"), "\n"); n != 0 {
		t.Errorf("%d worktrees left", n)
	}

	code, _, notes = r.test(false, "./app")
	_, save, _ := strings.Cut(notes, "TestSave (./app)")
	mapped, _, _ := strings.Cut(notes, "TestSave (./app)")
	if code != 1 || !strings.Contains(mapped, "it failed too, 1 of 1 run on main where") || !strings.Contains(save, "passed, 1 of 1 run on main where") {
		t.Errorf("exit %d:\n%s", code, notes)
	}

	if code, out, notes = r.test(false, "./app", "-run", "Nothing"); code != 0 || !strings.Contains(out, "ok  \texample.com/recipes/app") || notes != "" {
		t.Errorf("exit %d, %q, %q", code, out, notes)
	}
	r.write("app/app.go", "package app\n\nconst Saved = \n")
	if code, out, notes = r.test(false, "./app"); code == 0 || !strings.Contains(out, "syntax error") || notes != "" {
		t.Errorf("one that doesn't build: exit %d, %q, %q", code, out, notes)
	}
}

// A test that fails only with a flag, here a build tag, isn't said to pass
// without the change because it does without the flag. -base with the flag finds
// that it fails there too.
func TestARunWithAFlagIsComparedWithOne(t *testing.T) {
	r := newRepo(t)
	r.write("app/slow_test.go", "//go:build slow\n\npackage app\n\nfunc init() { slow = true }\n")
	r.write("app/app_test.go", "package app\n\nimport \"testing\"\n\nvar slow bool\n\nfunc TestSave(t *testing.T) {\n\tif slow {\n\t\tt.Error(\"too slow\")\n\t}\n}\n")
	r.commit("a slow way")
	r.git("switch", "-q", "-c", "login-page")
	r.commit("mine")
	if code, out, _ := r.test(true, "./app"); code != 0 {
		t.Fatalf("on the base without it, exit %d:\n%s", code, out)
	}
	const find = "scripts/test -base ./app -run '^TestSave$' -tags=slow\n"
	if _, _, notes := r.test(false, "-tags", "slow", "./app"); !strings.Contains(notes, "nobody has run it with -tags=slow on main") || !strings.Contains(notes, find) {
		t.Errorf("before:\n%s", notes)
	}
	if code, _, notes := r.test(true, "./app", "-run", "^TestSave$", "-tags=slow"); code != 1 || !strings.Contains(notes, "with -tags=slow: 1 failed, 0 passed.") {
		t.Errorf("on the base, exit %d: %s", code, notes)
	}
	if _, _, notes := r.test(false, "-tags", "slow", "./app"); !strings.Contains(notes, "it failed too, 1 of 1 run with -tags=slow on main") {
		t.Errorf("after:\n%s", notes)
	}
}

// InOut is sent the line as a call from the tab.
func TestInOutIsTold(t *testing.T) {
	dir, err := os.MkdirTemp("", "tk") // short enough for a socket's path
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan map[string]any, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var m map[string]any
		json.NewDecoder(conn).Decode(&m)
		fmt.Fprintln(conn, "{}")
		got <- m
	}()
	tell(filepath.Join(dir, "s"), "t1", map[string]any{"text": "TestSave failed", "run": &stage.Run{Tree: "abc", At: 5, Tests: 12}})
	select {
	case m := <-got:
		want := map[string]any{"type": "call", "op": "tests", "caller": "t1", "args": map[string]any{"text": "TestSave failed",
			"run": map[string]any{"tree": "abc", "at": 5.0, "tests": 12.0}}}
		if !reflect.DeepEqual(m, want) {
			t.Errorf("%v", m)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing came")
	}
	tell(filepath.Join(dir, "gone"), "t1", nil) // no server is no trouble
}
