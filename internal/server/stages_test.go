package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/stage"
	"github.com/AaronMachin/inout/internal/store"
)

func TestWhoHasAStage(t *testing.T) {
	for _, c := range []struct {
		r    store.TabRecord
		want bool
	}{
		{store.TabRecord{Kind: "claude", Role: "builder", Key: "1A1"}, true},
		{store.TabRecord{Kind: "claude"}, true},
		{store.TabRecord{Kind: agentKind, Role: "builder"}, true},
		{store.TabRecord{Kind: "shell"}, false},
		{store.TabRecord{Kind: "claude", Role: "builder", Key: "main"}, false},
		{store.TabRecord{Kind: "claude", Role: "reviewer", Key: "1A2"}, false},
		{store.TabRecord{Kind: "claude", Role: "planner"}, false},
		{store.TabRecord{Kind: "claude", FloatOf: "x"}, false},
	} {
		if got := hasStage(c.r); got != c.want {
			t.Errorf("%+v: %v", c.r, got)
		}
	}
}

func TestWhichHooksHaveATabLookedAt(t *testing.T) {
	for _, c := range []struct {
		e    claude.Event
		want bool
	}{
		{claude.Event{Name: "PostToolUse", ToolName: "Edit"}, true},
		{claude.Event{Name: "PostToolUse", ToolName: "Bash", AgentID: "a"}, true},
		{claude.Event{Name: "PostToolUse", ToolName: "Read"}, false},
		{claude.Event{Name: "PreToolUse", ToolName: "Edit"}, false},
		{claude.Event{Name: "Stop"}, true},
	} {
		var g stages
		g.hook("a", c.e)
		if g.heard["a"] != c.want {
			t.Errorf("%+v: %v", c.e, !c.want)
		}
	}
}

// A session's stage follows its worktree, reaches the windows, and goes when it
// can't be told whose work it is.
func TestATabHasItsStage(t *testing.T) {
	dir := setup(t)
	git := func(at string, args ...string) {
		t.Helper()
		args = append([]string{"-C", at, "-c", "user.name=Sam", "-c", "user.email=sam@example.com"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	main, tree := filepath.Join(dir, "recipes"), filepath.Join(dir, "login")
	if err := os.Mkdir(main, 0o700); err != nil {
		t.Fatal(err)
	}
	git(main, "init", "-q", "-b", "main")
	git(main, "commit", "-q", "--allow-empty", "-m", "the start")
	git(main, "worktree", "add", "-q", tree, "-b", "login-page")

	ts := newTabs(t)
	id := mustNew(t, ts, "shell", tree, "")
	other := mustNew(t, ts, "shell", main, "")
	for _, tab := range []string{id, other} {
		ts.update(tab, func(r *store.TabRecord) bool { r.Kind, r.Role = "claude", "builder"; return true })
	}
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	now := time.Now()
	look := func(window bool) (string, bool) {
		now = now.Add(stageRest)
		changed := srv.lookAtStages(now, window)
		for _, tab := range srv.tabsMessage(ts.forWindows()).Tabs {
			if tab.ID == other && tab.Stage != "" {
				t.Errorf("the one in the main checkout has %q", tab.Stage)
			}
			if tab.ID == id {
				return tab.Stage, changed
			}
		}
		return "no tab", changed
	}
	want := func(window bool, stage string, changed bool, why string) {
		t.Helper()
		if got, did := look(window); got != stage || did != changed {
			t.Errorf("%s: %q, changed %v; want %q, %v", why, got, did, stage, changed)
		}
	}
	want(false, "", false, "no window and nothing heard")
	want(true, stage.Plan, true, "the first look")
	if err := os.WriteFile(filepath.Join(tree, "login.go"), []byte("package login\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want(true, stage.Plan, false, "nothing heard, so not looked at yet")
	srv.stages.hook(id, claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	want(false, stage.Build, true, "an edit")

	at, err := stage.Tree(t.Context(), tree)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(testsArgs{Run: &stage.Run{Tree: at, At: 5, Tests: 2, Root: stage.Worktree(tree)}})
	if _, err := srv.calls["tests"](id, b); err != nil {
		t.Fatal(err)
	}
	want(false, stage.Test, true, "a run that passed")
	savedSoon(t, "the run", func(r []store.TabRecord) bool { return len(r) == 2 && r[0].TestRun != nil })
	git(tree, "add", "-A")
	git(tree, "commit", "-q", "-m", "login")
	now = now.Add(stageAgain)
	want(true, stage.Passed, true, "committed elsewhere, a minute on")
	failed := "TestLogin failed"
	b, _ = json.Marshal(testsArgs{Text: &failed}) // from before it said what it ran on
	if _, err := srv.calls["tests"](id, b); err != nil {
		t.Fatal(err)
	}
	want(false, stage.Passed, false, "a run that doesn't say what it ran on")

	// A run that failed while InOut wasn't there to be told.
	kept := stage.FailingFile(filepath.Join(main, ".git"), stage.Worktree(tree))
	if err := os.MkdirAll(filepath.Dir(kept), 0o700); err != nil {
		t.Fatal(err)
	}
	lost, _ := json.Marshal([]stage.Failing{{Tree: at, Tests: map[string]int64{"login TestLogin\t": 7e9}}})
	if err := os.WriteFile(kept, lost, 0o600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(stageAgain)
	want(true, stage.Test, true, "a failure it wasn't told of")
	if err := os.WriteFile(kept, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(stageAgain)
	want(true, stage.Passed, true, "and it passes again")

	ts.update(other, func(r *store.TabRecord) bool { r.Cwd = tree; return true })
	want(false, "", true, "another session in the same worktree")
	ts.update(other, func(r *store.TabRecord) bool { r.Role = "reviewer"; return true })
	want(true, stage.Passed, true, "a reviewer there changes nothing")
	b, _ = json.Marshal(testsArgs{Run: &stage.Run{Tree: at, At: 6, Tests: 9, Failing: 1, Root: stage.Worktree(tree)}})
	if _, err := srv.calls["tests"](other, b); err != nil {
		t.Fatal(err)
	}
	want(false, stage.Test, true, "the reviewer's run there failed")
}
