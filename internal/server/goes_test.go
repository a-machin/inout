package server

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/goes"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// goesWorld is a server with an agent's tab in a new git repo.
func goesWorld(t *testing.T) (srv *Server, ts *Tabs, caller, repo string) {
	t.Helper()
	srv, ts, _, dir := callServer(t)
	builderRole(t, dir) // the stand-in claude
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	caller = worktreeCaller(t, ts, dir)
	inProject(ts, caller, "recipes", "", "", "")
	repo = sameplace.Real(ts.Get(caller).Record.Repo)
	return srv, ts, caller, repo
}

func filterGoes() map[string]any {
	return map[string]any{"do": "start", "name": "Recipe filter", "job": "Let people filter the recipe list.", "size": "small",
		"ways": []string{"A float", "A row on top", "A page"}}
}

func with(args map[string]any, k string, v any) map[string]any {
	args[k] = v
	return args
}

func goBranches(t *testing.T, repo string) string {
	t.Helper()
	return strings.Join(strings.Fields(gitIn(t, repo, "branch", "--list", "*-go-*", "--format=%(refname:short)")), " ")
}

// An agent never starts a set without the user's yes to what it costs: not an
// ordinary one, not a main agent, and not the harness.
func TestNoGoesWithoutAYesToTheCost(t *testing.T) {
	for _, who := range []struct{ role, key string }{{"builder", "1B1"}, {"planner", "main"}, {"harness", ""}} {
		srv, ts, caller, repo := goesWorld(t)
		inProject(ts, caller, "recipes", who.role, who.key, "")

		// The plain call, which nobody was asked about.
		if _, fail := opCall(t, srv, "goes", caller, filterGoes()); !strings.Contains(fail, "only the user can say yes") {
			t.Errorf("%s %s: the plain call gave %q", who.role, who.key, fail)
		}
		for says, why := range map[string]string{askNo: "the user said no", askLate: "nobody answered", askNobody: "window has to be open"} {
			_, asked, fail := yesCall(t, srv, "goes", caller, says, filterGoes())
			if !strings.Contains(fail, why) {
				t.Errorf("%s %s: %s gave %q", who.role, who.key, says, fail)
			}
			askedOnce(t, asked, "Start 3 sessions on Recipe filter, each going about it differently?",
				"about 3 times what one session would use on it", "1. A float", "3. A page", "The session that asked says this is a small job.", "No session is working now, so there would be 3.")
		}
		if n, b := len(ts.List()), goBranches(t, repo); n != 1 || b != "" || len(srv.goesCopy()) != 0 {
			t.Errorf("%s %s: without a yes there are %d tabs and branches %q", who.role, who.key, n, b)
		}
	}
}

func TestGoesStartOnceTheUserSaysYes(t *testing.T) {
	srv, ts, caller, repo := goesWorld(t)
	// The asker is on a branch of its own, ahead of main, with work not committed.
	here := repo + "-here"
	gitIn(t, repo, "worktree", "add", "-q", "-b", "here", here)
	must(t, os.WriteFile(filepath.Join(here, "new.txt"), []byte("a\n"), 0o600))
	gitIn(t, here, "add", ".")
	gitIn(t, here, "commit", "-q", "-m", "new")
	must(t, os.WriteFile(filepath.Join(here, "loose.txt"), []byte("a\n"), 0o600))

	said, asked, fail := yesCall(t, srv, "goes", caller, askYes, with(filterGoes(), "cwd", here))
	if fail != "" {
		t.Fatal(fail)
	}
	askedOnce(t, asked, "Start 3 sessions on Recipe filter, each going about it differently?", "from here in repo.", "1 file in "+filepath.Base(here)+" isn't committed")
	if !strings.Contains(asked[0].Whole, "What go 1 is told, and the others the same with their own way:\nLet people filter") {
		t.Errorf("v doesn't show what they're told:\n%s", asked[0].Whole)
	}
	set := srv.goesCopy()[0]
	if len(set.Goes) != 3 || !strings.Contains(said, "Started 3 goes at Recipe filter") {
		t.Fatalf("%q and %+v", said, set)
	}
	for i, r := range set.Goes {
		rec := ts.Get(r.Tab).Record
		dir := repo + "-recipe-filter-go-" + string(rune('1'+i))
		if r.Dir != dir || sameplace.Real(rec.Cwd) != dir || rec.Parent != caller || rec.ProjectID != "recipes" || rec.OpenedBy != nil || !rec.ByAgent {
			t.Errorf("go %d is %+v in %s", i+1, rec, r.Dir)
		}
		if want := goes.TabName("Recipe filter", set.Goes[i].Way, i+1); rec.Name != want {
			t.Errorf("it's called %q, want %q", rec.Name, want)
		}
		if prompt := rec.Argv[len(rec.Argv)-1]; !strings.Contains(prompt, "Go about it this way: "+r.Way) || !strings.Contains(prompt, "This is go") {
			t.Errorf("go %d was told %q", i+1, prompt)
		}
		if !there(filepath.Join(dir, "new.txt")) || there(filepath.Join(dir, "loose.txt")) {
			t.Errorf("go %d didn't start from the asker's commit", i+1)
		}
	}
	// It's kept through a restart, and an agent can read it but not pick.
	again := &Server{}
	again.loadGoes()
	if got := again.goesCopy(); len(got) != 1 || got[0].Goes[2].Tab != set.Goes[2].Tab {
		t.Errorf("saved as %+v", got)
	}
	if list, _ := opCall(t, srv, "goes", caller, map[string]any{"do": "list"}); !strings.Contains(list, "none picked yet") || !strings.Contains(list, "branch recipe-filter-go-3") {
		t.Errorf("list says %q", list)
	}
	if _, fail := opCall(t, srv, "goes", caller, map[string]any{"do": "pick"}); !strings.Contains(fail, "start or list") {
		t.Errorf("an agent picking gave %q", fail)
	}
}

// What can't be done is refused before the user is asked.
func TestGoesRefusedBeforeAsking(t *testing.T) {
	srv, ts, caller, repo := goesWorld(t)
	gitIn(t, repo, "branch", "taken-go-2")
	must(t, os.Mkdir(repo+"-folder-go-1", 0o700))
	for want, args := range map[string]map[string]any{
		"at least 2 ways":            with(filterGoes(), "ways", []string{"A float"}),
		"say how big":                with(filterGoes(), "size", ""),
		"needs --direction":          with(filterGoes(), "size", "large"),
		"a branch taken-go-2":        with(filterGoes(), "name", "Taken"),
		"-folder-go-1 already":       with(filterGoes(), "name", "Folder"),
		"on line 1, after \"Tag\"":   with(filterGoes(), "name", "Tag\u200bs"),
		"has to start in a git repo": with(filterGoes(), "cwd", t.TempDir()),
	} {
		if _, asked, fail := yesCall(t, srv, "goes", caller, askYes, args); !strings.Contains(fail, want) || len(asked) != 0 {
			t.Errorf("want %q: %q, asked %d times", want, fail, len(asked))
		}
	}
	if len(ts.List()) != 1 {
		t.Error("something started")
	}
	_, asked, _ := yesCall(t, srv, "goes", caller, askNo, with(with(filterGoes(), "size", "large"), "direction", "A filter, not a search"))
	askedOnce(t, asked, "Start 3 sessions on Recipe filter, each going about it differently?", "you said about it: “A filter, not a search”")
}

// A session's words are cleaned with a note, and the user's in the form stay as typed.
func TestGoesWordsThatDontShow(t *testing.T) {
	srv, ts, caller, _ := goesWorld(t)
	ways := []string{"A\u200b float", "A page"}
	_, asked, _ := yesCall(t, srv, "goes", caller, askNo, with(with(filterGoes(), "job", "Fix\u200b it"), "ways", ways))
	askedOnce(t, asked, "Start 2 sessions on Recipe filter, each going about it differently?", "Fix it (1 hidden character taken out)\n1. A float (1 hidden character taken out)")

	// With nothing in it to see it's as if it wasn't given.
	for want, args := range map[string]map[string]any{
		"at least 2 ways":  with(filterGoes(), "ways", []string{"\u200b", "A page"}),
		"it needs the job": with(filterGoes(), "job", "\u200b"),
	} {
		if _, asked, fail := yesCall(t, srv, "goes", caller, askNo, args); !strings.Contains(fail, want) || len(asked) != 0 {
			t.Errorf("want %q: %q, asked %d times", want, fail, len(asked))
		}
	}

	c := windowOn(t, srv, caller)
	g := protocol.Goes{Name: "Tag\u200bs", Job: "Fix\u200b it", Ways: ways}
	ask := func(do string) protocol.Goes {
		t.Helper()
		g.Do = do
		sent := g
		c.send(protocol.Message{Type: protocol.TypeGoes, ID: do, Tab: caller, Project: "recipes", Goes: &sent})
		return *c.next("the answer to "+do, func(m protocol.Message) bool { return m.Type == protocol.TypeGoes && m.ID == do }).Goes
	}
	g.Plan = ask(protocol.GoesCheck).Plan
	if got := ask(protocol.GoesStart); got.Why != "" || got.Set == "" {
		t.Fatalf("the form's gave %+v", got)
	}
	set := srv.goesCopy()[0]
	all := strings.Join(ts.Get(set.Goes[0].Tab).Record.Argv, "\n")
	if set.Name != "Tag\u200bs" || set.Goes[0].Way != ways[0] || !strings.Contains(all, "Fix\u200b it") || !strings.Contains(all, ways[0]) {
		t.Errorf("the form's are %+v, started with %+q", set, all)
	}
}

// With one worktree that can't be made none is started, and those made go.
func TestGoesAllOrNone(t *testing.T) {
	srv, ts, _, repo := goesWorld(t)
	p, err := planGoes(goes.Ask{Name: "Recipe filter", Job: "Filter it.", Ways: []string{"A float", "A page"}}, "", "recipes", repo)
	must(t, err)
	gitIn(t, repo, "branch", "recipe-filter-go-2") // since it was looked at
	if _, err := srv.startGoes(p); err == nil || !strings.Contains(err.Error(), "none was started") {
		t.Fatalf("it gave %v", err)
	}
	if b := goBranches(t, repo); b != "recipe-filter-go-2" || there(repo+"-recipe-filter-go-1") || len(ts.List()) != 1 || len(srv.goesCopy()) != 0 {
		t.Errorf("left branches %q, %d tabs, %+v", b, len(ts.List()), srv.goesCopy())
	}
}

// A yes still counts when who is at work or the usage has moved on since.
func TestGoesYesWhenTheFiguresMove(t *testing.T) {
	srv, ts, caller, _ := goesWorld(t)
	raw, err := json.Marshal(filterGoes())
	must(t, err)
	if _, err := srv.callOrAsk(protocol.Message{Op: "goes", Caller: caller, Args: raw}, func(q questionArgs) (string, error) {
		if !strings.Contains(q.Whole, "No session is working now") || !strings.Contains(q.Whole, "What go 1 is told") {
			t.Errorf("v shows:\n%s", q.Whole)
		}
		srv.spend.Set(spend.Low)
		return askYes, nil
	}); err != nil || len(ts.List()) != 4 {
		t.Errorf("it gave %v, with %d tabs", err, len(ts.List()))
	}
}

// A job can't take the ways and the cost out of the question.
func TestGoesJobCantHideTheCost(t *testing.T) {
	srv, _, caller, _ := goesWorld(t)
	_, asked, _ := yesCall(t, srv, "goes", caller, askNo, with(filterGoes(), "job", "Fix a typo\x00"))
	askedOnce(t, asked, "Start 3 sessions on Recipe filter, each going about it differently?", "Fix a typo (1 hidden character taken out)\n1. A float", "about 3 times what one session would use on it")
}

func TestGoesThatCantBeSaved(t *testing.T) {
	srv, ts, _, repo := goesWorld(t)
	p, err := planGoes(goes.Ask{Name: "Recipe filter", Job: "Filter it.", Ways: []string{"A float", "A page"}}, "", "recipes", repo)
	must(t, err)
	must(t, os.MkdirAll(filepath.Join(goesFile(), "in the way"), 0o700))
	if _, err := srv.startGoes(p); err == nil || !strings.Contains(err.Error(), "none was started") {
		t.Fatalf("it gave %v", err)
	}
	if b := goBranches(t, repo); b != "" || len(ts.List()) != 1 || len(srv.goesCopy()) != 0 {
		t.Errorf("left branches %q, %d tabs, %+v", b, len(ts.List()), srv.goesCopy())
	}
}

// With one that can't start, those before it stay and are named, and the
// others' folders go.
func TestGoesCutShort(t *testing.T) {
	srv, _, caller, repo := goesWorld(t)
	if _, _, fail := yesCall(t, srv, "goes", caller, askYes, filterGoes()); fail != "" {
		t.Fatal(fail)
	}
	set := srv.goesCopy()[0]
	p := goesPlan{Ask: goes.Ask{Ways: []string{"A float", "A row on top", "A page"}}, main: repo}
	left, err := srv.goesCutShort(p, set.ID, set.Goes, 1, errors.New("no room"))
	if len(left.Goes) != 1 || !strings.Contains(err.Error(), "go 2 of 3 didn't start: no room") || !strings.Contains(err.Error(), "Of the 3, 1 started") {
		t.Errorf("it left %+v and said %v", left, err)
	}
	if b := goBranches(t, repo); b != "recipe-filter-go-1" {
		t.Errorf("left branches %q", b)
	}
	if left, _ := srv.goesCutShort(p, set.ID, set.Goes[:1], 0, errors.New("no room")); left.ID != "" || len(srv.goesCopy()) != 0 {
		t.Errorf("with none started it left %+v", srv.goesCopy())
	}
}

// Folders stay when the set still has their goes, as it couldn't be saved.
func TestGoesCutShortButNotSaved(t *testing.T) {
	srv, _, caller, repo := goesWorld(t)
	if _, _, fail := yesCall(t, srv, "goes", caller, askYes, filterGoes()); fail != "" {
		t.Fatal(fail)
	}
	set := srv.goesCopy()[0]
	must(t, os.Remove(goesFile()))
	must(t, os.MkdirAll(filepath.Join(goesFile(), "in the way"), 0o700))
	p := goesPlan{Ask: goes.Ask{Ways: []string{"A float", "A row on top", "A page"}}, main: repo}
	left, err := srv.goesCutShort(p, set.ID, set.Goes, 1, errors.New("no room"))
	if len(left.Goes) != 3 || !strings.Contains(err.Error(), "couldn't be saved either") {
		t.Errorf("it left %+v and said %v", left, err)
	}
	if b := goBranches(t, repo); b != "recipe-filter-go-1 recipe-filter-go-2 recipe-filter-go-3" {
		t.Errorf("left branches %q", b)
	}
}

// A go that was starting as InOut restarted runs on, so its folder stays.
func TestGoesWhileInOutRestarts(t *testing.T) {
	srv, ts, _, repo := goesWorld(t)
	p, err := planGoes(goes.Ask{Name: "Recipe filter", Job: "Filter it.", Ways: []string{"A float", "A row", "A page"}}, "", "recipes", repo)
	must(t, err)
	n := 0
	launchedHook(func(string) {
		if n++; n == 2 {
			ts.DetachAll()
		}
	})
	t.Cleanup(func() { addLaunched.Store(nil) })
	set, err := srv.startGoes(p)
	if err == nil || !strings.Contains(err.Error(), "while go 2 of 3 was starting") || len(set.Goes) != 2 {
		t.Errorf("it left %+v and said %v", set, err)
	}
	if !there(repo+"-recipe-filter-go-2") || goBranches(t, repo) != "recipe-filter-go-1 recipe-filter-go-2" {
		t.Errorf("left branches %q", goBranches(t, repo))
	}
}

// The job the user gives a set goes to its sessions as they wrote it, and one a
// session gives is cleaned.
func TestGoesLeaveTheUsersJobAlone(t *testing.T) {
	srv, ts, caller, repo := goesWorld(t)
	for name, opener := range map[string]string{"Mine": "", "Theirs": caller} {
		p, err := planGoes(goes.Ask{Name: name, Job: tags, Ways: []string{"A", "B"}}, opener, "recipes", repo)
		must(t, err)
		p.Job = tags // whatever the form does to it first
		set, err := srv.startGoes(p)
		must(t, err)
		all := strings.Join(ts.Get(set.Goes[0].Tab).Record.Argv, "\n")
		if hidesTags(all) != (opener == "") || opener != "" && !strings.Contains(all, "hidden characters taken out)") {
			t.Errorf("%s: it's started with %+q", name, all)
		}
	}
}

// A yes in the form is only to what it showed: the same repo and branch, from
// a session that's still there.
func TestGoesYesIsToWhatWasShown(t *testing.T) {
	srv, ts, caller, repo := goesWorld(t)
	c := windowOn(t, srv, caller)
	set := protocol.Goes{Name: "Recipe filter", Job: "Filter the list.", Ways: []string{"A float", "A page"}}
	ask := func(do, tab, plan string) protocol.Goes {
		t.Helper()
		g := set
		g.Do, g.Plan = do, plan
		c.send(protocol.Message{Type: protocol.TypeGoes, ID: do, Tab: tab, Project: "recipes", Goes: &g})
		return *c.next("the answer to "+do, func(m protocol.Message) bool { return m.Type == protocol.TypeGoes && m.ID == do }).Goes
	}
	plan := ask(protocol.GoesCheck, caller, "").Plan
	if plan == "" {
		t.Fatal("the check gave no plan")
	}
	for what, got := range map[string]protocol.Goes{
		"no check":          ask(protocol.GoesStart, caller, ""),
		"a tab that's gone": ask(protocol.GoesStart, "gone", plan),
	} {
		if got.Why == "" || got.Set != "" {
			t.Errorf("%s gave %+v", what, got)
		}
	}
	gitIn(t, repo, "checkout", "-q", "-b", "other")
	here := ts.Get(caller).Record.Cwd
	if sameplace.Real(here) != repo {
		gitIn(t, here, "checkout", "-q", "-b", "another")
	}
	if got := ask(protocol.GoesStart, caller, plan); !strings.Contains(got.Why, "has changed since you were asked") {
		t.Errorf("another branch gave %+v", got)
	}
	if len(ts.List()) != 1 || len(srv.goesCopy()) != 0 || goBranches(t, repo) != "" {
		t.Error("something was started")
	}
}

// A server on its way out makes no more worktrees, and one that never ran isn't
// kept as a go.
func TestGoesWhenInOutIsStopping(t *testing.T) {
	srv, ts, _, repo := goesWorld(t)
	p, err := planGoes(goes.Ask{Name: "Recipe filter", Job: "Filter it.", Ways: []string{"A float", "A page"}}, "", "recipes", repo)
	must(t, err)
	ts.leaving()
	if _, err := srv.startGoes(p); err == nil || !strings.Contains(err.Error(), "none was started") || goBranches(t, repo) != "" {
		t.Errorf("it gave %v and left %q", err, goBranches(t, repo))
	}
	rows := []goRow{{Way: "A float", Branch: "x-go-1", Dir: repo + "-x-go-1"}, {Way: "A page", Branch: "x-go-2", Dir: repo + "-x-go-2"}}
	must(t, srv.changeGoes(func(g *goesList) error { g.sets = []*goSet{{ID: "s", Goes: slices.Clone(rows)}}; return nil }))
	if left, _ := srv.goesCutShort(p, "s", rows, 1, errStopping); len(left.Goes) != 1 {
		t.Errorf("one that never ran was kept: %+v", left)
	}
}

func TestGoesSayTokenUseIsLow(t *testing.T) {
	srv, _, caller, _ := goesWorld(t)
	srv.spend.Set(spend.Low)
	_, asked, _ := yesCall(t, srv, "goes", caller, askNo, filterGoes())
	askedOnce(t, asked, "Start 3 sessions on Recipe filter, each going about it differently?", "InOut's token use is low.")
}

// The user's own way through a window: check, start, look, pick, close the rest.
func TestGoesFromAWindow(t *testing.T) {
	srv, ts, caller, repo := goesWorld(t)
	c := windowOn(t, srv, caller)
	ask := func(g protocol.Goes) protocol.Goes {
		t.Helper()
		c.send(protocol.Message{Type: protocol.TypeGoes, ID: g.Do, Tab: caller, Project: "recipes", Goes: &g})
		return *c.next("the answer to "+g.Do, func(m protocol.Message) bool { return m.Type == protocol.TypeGoes && m.ID == g.Do }).Goes
	}
	set := protocol.Goes{Name: "Recipe filter", Job: "Filter the list.", Ways: []string{"A float", "A page"}}
	set.Do = protocol.GoesCheck
	if q := ask(set); q.Why != "" || !strings.Contains(q.Body, "about twice what one session would use") || strings.Contains(q.Body, "The session that asked says") || len(ts.List()) != 1 {
		t.Fatalf("the check gave %+v", q)
	}
	set.Plan = ask(set).Plan
	set.Do = protocol.GoesStart
	started := ask(set)
	if started.Why != "" || started.Set == "" {
		t.Fatalf("starting gave %+v", started)
	}
	set.Do = protocol.GoesCheck
	if q := ask(set); !strings.Contains(q.Why, "use another name") {
		t.Errorf("the same name again gave %+v", q)
	}
	rows := srv.goSetNow(started.Set).Goes
	for _, r := range rows {
		if rec := ts.Get(r.Tab).Record; rec.Parent != "" || rec.ByAgent || rec.ProjectID != "recipes" {
			t.Errorf("the user's go is %+v", rec)
		}
	}

	dir := repo + "-recipe-filter-go-1"
	must(t, os.WriteFile(filepath.Join(dir, "filter.go"), []byte("a\nb\n"), 0o600))
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "filter")
	must(t, os.WriteFile(filepath.Join(dir, "loose.go"), []byte("a\n"), 0o600))
	talk := filepath.Join(t.TempDir(), "talk.jsonl")
	must(t, os.WriteFile(talk, []byte(`{"type":"user","message":{"role":"user","content":"Filter it"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"`+"```\\n╭ Filter ╮\\n```\\nIt floats.\\u001b[2J"+`"}]}}
`), 0o600))
	talk2 := filepath.Join(t.TempDir(), "talk2.jsonl")
	must(t, os.WriteFile(talk2, []byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"A row."}]}}
`), 0o600))
	ts.update(rows[1].Tab, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s2", Transcript: talk2, State: claude.Done}
		return true
	})
	ts.update(rows[0].Tab, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s", Transcript: talk, State: claude.Done}
		return true
	})
	c.send(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Do: protocol.GoesLook, Set: started.Set}})
	m := c.next("the look", func(m protocol.Message) bool {
		return m.Type == protocol.TypeGoes && m.ID == "" && len(m.Goes.Sets) == 1 && m.Goes.Sets[0].Goes[0].Looked
	})
	one, two := m.Goes.Sets[0].Goes[0], m.Goes.Sets[0].Goes[1]
	if !one.Known || one.Commits != 1 || one.Files != 1 || one.Add != 2 || one.Del != 0 || one.New != 1 || !slices.Equal(one.Picture, []string{"╭ Filter ╮"}) || one.Reply != "It floats.[2J" {
		t.Errorf("go 1 is %+v", one)
	}
	if !two.Known || two.Commits+two.Files+two.New != 0 || two.Reply != "A row." {
		t.Errorf("go 2 is %+v", two)
	}

	// Nothing closes with none picked, nor by picking, and never the one that's picked.
	shut := protocol.Goes{Do: protocol.GoesClose, Set: started.Set, Tabs: []string{rows[0].Tab, rows[1].Tab, caller}}
	if got := ask(shut); !strings.Contains(got.Why, "none is picked") {
		t.Errorf("closing with none picked gave %+v", got)
	}
	c.send(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Do: protocol.GoesPick, Set: started.Set, N: 1}})
	c.next("the pick", func(m protocol.Message) bool {
		return m.Type == protocol.TypeGoes && m.ID == "" && m.Goes.Sets[0].Picked == 1
	})
	if ts.Get(rows[1].Tab) == nil {
		t.Error("picking closed the other")
	}
	c.send(protocol.Message{Type: protocol.TypeGoes, Goes: &shut})
	eventually(t, 10*time.Second, "the other to close", func() bool { return ts.Get(rows[1].Tab) == nil })
	if ts.Get(rows[0].Tab) == nil || ts.Get(caller) == nil {
		t.Error("closing the others took one that wasn't")
	}
	if goBranches(t, repo) != "recipe-filter-go-1 recipe-filter-go-2" || !there(repo+"-recipe-filter-go-2") {
		t.Error("the other's branch or folder went")
	}
	// Its card still says what it did, and that's kept across a restart.
	srv.lookAtGoes(started.Set)
	srv.goes.sets = nil
	srv.loadGoes()
	if got, _, _ := srv.lookAtGo(srv.goSetNow(started.Set).Goes[1], srv.goSetNow(started.Set).From); got.Reply != "A row." {
		t.Errorf("the closed go's card says %q", got.Reply)
	}
	// Opened again it's another tab, found by its folder.
	back, err := ts.Open("", Opening{Kind: "claude", Cwd: repo + "-recipe-filter-go-2", Project: "recipes"})
	must(t, err)
	if got := srv.goTab(rows[1]); got == nil || got.Record.ID != back.Record.ID {
		t.Error("the go that was opened again isn't found")
	}
}

// Claude Code says a session has finished before its last reply is in the
// conversation, so the card is looked at again until it is.
func TestGoesReplyThatComesLate(t *testing.T) {
	defer func(was []time.Duration) { goLooksAgain = was }(goLooksAgain)
	goLooksAgain = []time.Duration{20 * time.Millisecond, 20 * time.Millisecond, 5 * time.Second}
	srv, ts, caller, _ := goesWorld(t)
	c := windowOn(t, srv, caller)
	p, err := planGoes(goes.Ask{Name: "Filter", Job: "Filter it.", Ways: []string{"A", "B"}}, "", "recipes", liveCwd(ts.Get(caller)))
	must(t, err)
	set, err := srv.startGoes(p)
	must(t, err)
	said := func(kind, text string) string {
		return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"` + kind + `","` + kind + `":"` + text + `"}]}}` + "\n"
	}
	talk := filepath.Join(t.TempDir(), "talk.jsonl")
	was := said("text", "I'll look first.") + `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}` + "\n" + said("thinking", "Done.")
	must(t, os.WriteFile(talk, []byte(was), 0o600))
	ts.update(set.Goes[0].Tab, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s", Transcript: talk, State: claude.Done}
		return true
	})
	c.send(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Do: protocol.GoesLook, Set: set.ID}})
	shows := func(want string) {
		t.Helper()
		c.next("a card with "+want, func(m protocol.Message) bool {
			return m.Type == protocol.TypeGoes && len(m.Goes.Sets) == 1 && m.Goes.Sets[0].Goes[0].Reply == want
		})
	}
	shows("I'll look first.")
	must(t, os.WriteFile(talk, []byte(was+said("text", "It floats.")), 0o600))
	shows("It floats.")
	if srv.lookOnce(set.ID) {
		t.Error("it would go on looking")
	}
}

// A set is forgotten a week on, once none of it is open.
func TestGoesOver(t *testing.T) {
	srv, _, caller, _ := goesWorld(t)
	old := srv.now().Add(-8 * 24 * time.Hour).Unix()
	gone, open := []goRow{{Tab: "gone", Dir: "/gone"}}, []goRow{{Tab: caller, Dir: "/here"}}
	for _, c := range []struct {
		set  goSet
		over bool
	}{{goSet{Made: old, Goes: gone}, true}, {goSet{Made: old, Goes: open}, false}, {goSet{Made: srv.now().Unix(), Goes: gone}, false}} {
		if got := srv.goesOver(c.set); got != c.over {
			t.Errorf("%+v is over: %v", c.set, got)
		}
	}
}

// Two goes of one set aren't compared, though both still are with anybody else.
func TestSamePlaceLeavesASetsOwnGoesOut(t *testing.T) {
	p, login, photo, changes := twoSessions(t)
	p.together = func(a, b string) bool { return a != b }
	changeKeys(t, p, "photo", photo, "a := 1", "a := 10")
	known(t, p, photo)
	changeKeys(t, p, "login", login, "b := 2", "b := 20")
	known(t, p, login)
	if told := changeKeys(t, p, "login", login, "b := 20", "b := 30"); told != "" || changes() != 0 {
		t.Errorf("told %q, with %d marks", told, changes())
	}
	p.mu.Lock()
	clear(p.told)
	p.together = func(a, b string) bool { return false }
	p.mu.Unlock()
	if told := changeKeys(t, p, "login", login, "b := 30", "b := 40"); told == "" {
		t.Error("two that aren't of one set are told nothing")
	}
}

func TestTogether(t *testing.T) {
	srv := &Server{}
	srv.goes.sets = []*goSet{{Goes: []goRow{{Dir: "/a"}, {Dir: "/b"}}}, {Goes: []goRow{{Dir: "/c"}, {Dir: "/d"}}}}
	if !srv.together("/a", "/b") || srv.together("/a", "/c") || srv.together("/a", "/x") {
		t.Error("goes of one set are only together with each other")
	}
}

// A go's card gives the command its reply ended with, even when the reply is
// too long to show whole, and none that had a secret in it.
func TestGoSaysHowToRunIt(t *testing.T) {
	srv, _, _, repo := goesWorld(t)
	says := func(text string) protocol.Go {
		t.Helper()
		b, err := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}})
		must(t, err)
		talk := filepath.Join(t.TempDir(), "talk.jsonl")
		must(t, os.WriteFile(talk, append(b, '\n'), 0o600))
		g, _, _ := srv.lookAtGo(goRow{Dir: repo, Said: talk}, "HEAD")
		return g
	}
	if g := says("```\n╭ Filter ╮\n```\n" + strings.Repeat("It floats. ", 500) + "\nRun: make demo"); g.Run != "make demo" || strings.Contains(g.Reply, "Run:") || len(g.Picture) != 1 {
		t.Errorf("it gave %q", g.Run)
	}
	if g := says("It floats.\nRun: make demo\u200b --force"); g.Run != "" {
		t.Errorf("with a hidden character it gave %q", g.Run)
	}
	if g := says("It floats.\nRun: API_KEY=sk-ant-api03-" + strings.Repeat("a1B2", 24) + " make demo"); g.Run != "" {
		t.Errorf("with a secret it gave %q", g.Run)
	}
}

// goShell is a server whose shells are a zsh with rc as its .zshrc, a window on
// a tab of it, and the folder to open shells in.
func goShell(t *testing.T, rc string) (srv *Server, ts *Tabs, c *testClient, dir string, open func(text string) *Tab) {
	t.Helper()
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("no zsh here")
	}
	srv, ts, ids, home := callServer(t, "x")
	t.Setenv("HOME", home)
	must(t, os.WriteFile(filepath.Join(home, ".zshrc"), []byte(rc), 0o600))
	cfg := ts.cfg()
	cfg.Shell = zsh
	ts.setSettings(cfg)
	dir = filepath.Join(sameplace.Real(home), "recipes-go-1")
	must(t, os.Mkdir(dir, 0o700))
	srv.goes.sets = []*goSet{{ID: "s1", Goes: []goRow{{Dir: dir}}}}
	c = windowOn(t, srv, ids["x"])
	open = func(text string) *Tab {
		t.Helper()
		c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "shell", Tab: ids["x"], Cwd: dir, Text: text})
		m := c.next("the shell", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "new-1" })
		return ts.Get(m.Tab)
	}
	return srv, ts, c, dir, open
}

// The command a go's reply gave is typed at the shell's prompt and nothing
// runs: only the user's enter does that.
func TestAGosCommandIsTypedAndNotRun(t *testing.T) {
	_, ts, _, dir, open := goShell(t, "PROMPT='ready> '\n")
	tab := open("touch made")
	eventually(t, busy, "the command to be typed", func() bool {
		return strings.Contains(lastLines(ts.Get(tab.Record.ID).Term, 24), "ready> touch made")
	})
	time.Sleep(readWait + 100*time.Millisecond)
	if there(filepath.Join(dir, "made")) {
		t.Fatal("it ran by itself")
	}
	ts.Get(tab.Record.ID).Term.SendKey(uv.Key{Code: uv.KeyEnter})
	eventually(t, busy, "enter to run it", func() bool { return there(filepath.Join(dir, "made")) })
}

// An enter pressed before the command could be read runs nothing: not one that's
// there first, nor any while the command has only just been typed.
func TestAnEarlyEnterDoesntRunAGosCommand(t *testing.T) {
	enter := &protocol.Key{Code: uv.KeyEnter}
	_, ts, c, dir, open := goShell(t, "PROMPT='ready> '\n")
	id := open("touch made").Record.ID
	for by := time.Now().Add(busy); !strings.Contains(lastLines(ts.Get(id).Term, 24), "touch made"); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(by) {
			t.Fatal("it wasn't typed")
		}
	}
	for range 5 {
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: enter})
	}
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "\r"})
	c.next("that it did nothing", func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && strings.Contains(m.Text, "only just been typed")
	})
	// Held, or at the end of a line they were still typing, it outlasts the wait.
	for range 2 * readWait / (50 * time.Millisecond) {
		time.Sleep(50 * time.Millisecond)
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Code: 'g', Text: "g"}})
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: enter})
	}
	time.Sleep(readWait + 200*time.Millisecond)
	if there(filepath.Join(dir, "made")) {
		t.Fatal("an enter as it was typed ran it")
	}
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: enter})
	eventually(t, busy, "a later enter to run it", func() bool { return there(filepath.Join(dir, "made")) })
}

// The window that asked is told before the command is typed and as it is, so
// that it can keep the user's keys back until it has been read.
func TestTheWindowIsToldOfTheTyping(t *testing.T) {
	_, _, c, _, open := goShell(t, "PROMPT='ready> '\n")
	id := open("touch made").Record.ID
	c.next("that it's coming", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTyping && m.ID == "new-1" && m.Tab == id
	})
	c.next("that it's typed", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTyped && m.ID == "new-1" && m.Tab == id
	})
}

// A key held up behind the typing is older than the wait, and doesn't end it.
func TestAGosWaitIsNeverCutShort(t *testing.T) {
	now := time.Now()
	in := &tabInput{}
	in.waitFrom(now)
	in.waitFrom(now.Add(-readWait))
	if want := now.Add(readWait); !in.quiet.Equal(want) {
		t.Errorf("an old key moved it by %s", in.quiet.Sub(want))
	}
	in.waitFrom(now.Add(readWait / 2))
	if want := now.Add(readWait * 3 / 2); !in.quiet.Equal(want) {
		t.Errorf("a later key left it %s out", in.quiet.Sub(want))
	}
}

func TestAnEnterBeforeAGosCommandKeepsItOut(t *testing.T) {
	_, ts, c, dir, open := goShell(t, "PROMPT='ready> '\nsleep 1\n")
	id := open("touch made").Record.ID
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Code: uv.KeyEnter}})
	c.next("why not", func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && m.ID == "new-1" && strings.Contains(m.Text, "pressed a key")
	})
	time.Sleep(1500 * time.Millisecond)
	if got := lastLines(ts.Get(id).Term, 24); strings.Contains(got, "touch") || there(filepath.Join(dir, "made")) {
		t.Errorf("it was typed:\n%s", got)
	}
}

// A go's folder that has become a link to another gets no shell, and no command
// if that happens while the shell starts.
func TestNoShellForAGoWhoseFolderIsALink(t *testing.T) {
	// The shell is in the folder the link goes to, so only the link gives it away.
	_, ts, c, dir, open := goShell(t, "PROMPT='ready> '\nsleep 1\ncd ~/recipes\n")
	other := filepath.Join(filepath.Dir(dir), "recipes")
	must(t, os.Mkdir(other, 0o700))
	id := open("touch made").Record.ID
	must(t, os.Rename(dir, dir+"-was"))
	must(t, os.Symlink(other, dir))
	c.next("why not", func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && m.ID == "new-1" && strings.Contains(m.Text, "another folder")
	})
	if got := lastLines(ts.Get(id).Term, 24); strings.Contains(got, "touch") {
		t.Errorf("it was typed:\n%s", got)
	}
	n := len(ts.List())
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-2", Kind: "shell", Cwd: dir, Text: "touch made"})
	c.next("the refusal", func(m protocol.Message) bool {
		return m.Type == protocol.TypeError && strings.Contains(m.Text, "a link to another")
	})
	if len(ts.List()) != n {
		t.Error("a shell opened")
	}
}

// What could enter it or hide something in it isn't typed, whoever sends it.
func TestAGosCommandThatCouldRunIsntTyped(t *testing.T) {
	_, ts, c, dir, open := goShell(t, "PROMPT='ready> '\n")
	for _, text := range []string{"touch made\r", "touch made\n", "touch made\x1b[201~\r", "touch\u200b made", "touch made\x0f"} {
		tab := open(text)
		c.next("why not", func(m protocol.Message) bool {
			return m.Type == protocol.TypeInfo && m.ID == "new-1" && strings.Contains(m.Text, "wasn't typed")
		})
		eventually(t, busy, "the prompt", func() bool { return strings.Contains(lastLines(ts.Get(tab.Record.ID).Term, 24), "ready>") })
		if got := lastLines(ts.Get(tab.Record.ID).Term, 24); strings.Contains(got, "touch") || there(filepath.Join(dir, "made")) {
			t.Errorf("%q got to the shell:\n%s", text, got)
		}
	}
}

func python(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 here")
	}
	return path
}

// Something the shell asks as it starts isn't answered with the command, and a
// shell that goes to another folder isn't given one meant for this.
func TestAGosCommandWaitsForThePrompt(t *testing.T) {
	was := promptWait
	promptWait = 700 * time.Millisecond
	t.Cleanup(func() { promptWait = was })
	for name, c := range map[string]struct{ rc, why string }{
		"asks first":      {"PROMPT='ready> '\nread -k1 '?update? '\n", "didn't say it was ready"},
		"becomes another": {"exec " + python(t) + " -c 'import sys,time; sys.stdout.write(\"\\x1b[?2004h\"); sys.stdout.flush(); time.sleep(60)'\n", "didn't say it was ready"},
		"goes away":       {"PROMPT='ready> '\ncd /\n", "another folder"},
	} {
		t.Run(name, func(t *testing.T) {
			_, ts, w, _, open := goShell(t, c.rc)
			tab := open("yes please")
			w.next("why not", func(m protocol.Message) bool {
				return m.Type == protocol.TypeInfo && m.ID == "new-1" && strings.Contains(m.Text, c.why)
			})
			if got := lastLines(ts.Get(tab.Record.ID).Term, 24); strings.Contains(got, "yes") {
				t.Errorf("it was typed:\n%s", got)
			}
		})
	}
}

// With its folder gone there's no shell, and not one in the home folder.
func TestNoShellForAGoWhoseFolderHasGone(t *testing.T) {
	_, ts, c, dir, _ := goShell(t, "")
	must(t, os.Remove(dir))
	n := len(ts.List())
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "shell", Cwd: dir, Text: "ls"})
	c.next("the refusal", func(m protocol.Message) bool {
		return m.Type == protocol.TypeError && strings.Contains(m.Text, "taken away")
	})
	if len(ts.List()) != n {
		t.Error("a shell opened")
	}
}
