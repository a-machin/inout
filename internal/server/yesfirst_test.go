package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/store"
)

// yesCall makes op as caller does, answering what the user is asked with says.
func yesCall(t *testing.T, srv *Server, op, caller, says string, args any) (said string, asked []questionArgs, fail string) {
	t.Helper()
	return yesCallThen(t, srv, op, caller, args, func(questionArgs) string { return says })
}

func yesCallThen(t *testing.T, srv *Server, op, caller string, args any, says func(questionArgs) string) (said string, asked []questionArgs, fail string) {
	t.Helper()
	raw, err := json.Marshal(args)
	must(t, err)
	out, err := srv.callOrAsk(protocol.Message{Op: op, Caller: caller, Args: raw}, func(q questionArgs) (string, error) {
		asked = append(asked, q)
		return says(q), nil
	})
	if err != nil {
		return "", asked, err.Error()
	}
	raw, err = json.Marshal(out)
	must(t, err)
	return string(raw), asked, ""
}

func askedOnce(t *testing.T, asked []questionArgs, title string, has ...string) {
	t.Helper()
	if len(asked) != 1 || asked[0].Title != title {
		t.Fatalf("the user was asked %+v, want %q", asked, title)
	}
	for _, want := range has {
		if !strings.Contains(asked[0].Body, want) {
			t.Errorf("%q has no %q", asked[0].Body, want)
		}
	}
	if strings.Contains(asked[0].Body+asked[0].Title, "\x00") {
		t.Errorf("%q isn't text", asked[0].Body)
	}
}

func TestAnySessionMakesAProjectOnceTheUserSaysYes(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t, "agent")
	args := map[string]any{"name": "Kitchen timer", "shape": "single", "role": "builder", "about": "Rings when the eggs are done.", "prompt": "Start with the bell."}
	_, asked, fail := yesCall(t, srv, "project-create", ids["agent"], askNo, args)
	if fail != "the user said no, so nothing was changed" || len(srv.work.List()) != 0 {
		t.Fatalf("a no gave %q and %+v", fail, srv.work.List())
	}
	askedOnce(t, asked, "Make the project Kitchen timer?", "Rings when the eggs are done.", "the role builder")
	if strings.Contains(asked[0].Body, "the bell") || !strings.Contains(asked[0].Whole, "Start with the bell.") {
		t.Errorf("the prompt isn't kept to v: %+v", asked[0])
	}
	if _, _, fail := yesCall(t, srv, "project-create", ids["agent"], askYes, args); fail != "" || len(srv.work.List()) != 1 {
		t.Fatalf("a yes gave %q and %+v", fail, srv.work.List())
	}
	// The yes was for that call only.
	if _, fail := opCall(t, srv, "project-create", ids["agent"], map[string]any{"name": "Egg cup", "shape": "single", "role": "builder", "about": "Holds one."}); !strings.HasPrefix(fail, "only the harness or a main agent") {
		t.Errorf("the next one gave %q", fail)
	}
}

// What couldn't be done anyway is refused before the user is asked.
func TestAWrongCallIsRefusedWithoutAsking(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "busy", "over")
	ts.update(ids["agent"], func(r *store.TabRecord) bool { r.Parent = ids["over"]; return true })
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	inProject(ts, ids["busy"], p.ID, "builder", "main", "")
	withState(ts, ids["busy"], "s1", "working")
	for name, tc := range map[string]struct {
		op   string
		args map[string]any
		want string
	}{
		"no such role":        {"project-create", map[string]any{"name": "x", "shape": "single", "role": "nobody", "about": "x"}, "nobody"},
		"no about":            {"project-create", map[string]any{"name": "x", "shape": "planned"}, "say what the project is about"},
		"the same work":       {"project-create", map[string]any{"name": "Kitchen timer", "shape": "planned", "about": "x"}, "looks like the same work"},
		"a working session":   {"project-close", map[string]any{"project": p.ID}, "can't close"},
		"not archived":        {"project-restore", map[string]any{"project": p.ID}, "archived"},
		"no such project":     {"project-close", map[string]any{"project": "nowhere"}, "nowhere"},
		"no such tab":         {"close-tab", map[string]any{"id": "nope"}, "no tab has the id"},
		"its own tab":         {"close-tab", map[string]any{"id": ids["agent"]}, ""},
		"the harness's role":  {"role-write", map[string]any{"name": "harness", "content": "x"}, "InOut's own"},
		"a role that's there": {"role-write", map[string]any{"name": "builder", "content": "---\nname: builder\ndescription: x\n---\nx"}, "already there"},
		"a tab that's there":  {"move-tab", map[string]any{"id": ids["busy"], "project": p.ID}, "there already"},
		"the tab it's under":  {"move-tab", map[string]any{"id": ids["over"], "project": p.ID}, "own tab is under it"},
		"no repo to clear":    {"project-set-repo", map[string]any{"project": p.ID, "repo": ""}, "has that already"},
		"no flag to clear":    {"flag-tab", map[string]any{"id": ids["busy"], "text": ""}, "no flag is up"},
		"typing in a tab":     {"send-tab", map[string]any{"id": ids["busy"], "text": "x"}, "wasn't opened by this session"},
	} {
		_, asked, fail := yesCall(t, srv, tc.op, ids["agent"], askYes, tc.args)
		if fail == "" || !strings.Contains(fail, tc.want) || len(asked) != 0 {
			t.Errorf("%s: failed with %q, asked %+v", name, fail, asked)
		}
	}
}

func TestAnySessionArchivesAndRestoresOnceTheUserSaysYes(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "bell")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	inProject(ts, ids["bell"], p.ID, "", "", "")
	_, asked, fail := yesCall(t, srv, "project-close", ids["agent"], askYes, map[string]any{"project": p.ID})
	if fail != "" {
		t.Fatal(fail)
	}
	askedOnce(t, asked, "Archive the project Kitchen timer?", "Its sessions and shells close: bell.")
	if got, _ := srv.work.Get(p.ID); !got.Archived {
		t.Fatal("it isn't archived")
	}
	_, asked, fail = yesCall(t, srv, "project-restore", ids["agent"], askYes, map[string]any{"project": p.ID})
	if got, _ := srv.work.Get(p.ID); fail != "" || got.Archived {
		t.Fatalf("restoring gave %q", fail)
	}
	askedOnce(t, asked, "Bring back the project Kitchen timer?")
}

func TestAnySessionChangesATabOnceTheUserSaysYes(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "bell")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	_, asked, fail := yesCall(t, srv, "update-tab", ids["agent"], askYes, map[string]any{"id": ids["bell"], "name": "eggs"})
	if r, _ := ts.listedRecord(ids["bell"]); fail != "" || r.Name != "eggs" || r.Acted == nil || r.Acted.By != "agent" {
		t.Fatalf("renaming gave %q, %+v", fail, r)
	}
	askedOnce(t, asked, "Change bell?", "bell → eggs", "at the top level")
	_, asked, fail = yesCall(t, srv, "move-tab", ids["agent"], askYes, map[string]any{"id": ids["bell"], "project": p.ID})
	if r, _ := ts.listedRecord(ids["bell"]); fail != "" || r.ProjectID != p.ID {
		t.Fatalf("moving gave %q, %+v", fail, r)
	}
	askedOnce(t, asked, "Move eggs to Kitchen timer?")
	_, asked, fail = yesCall(t, srv, "flag-tab", ids["agent"], askYes, map[string]any{"id": ids["bell"], "text": "the eggs are done"})
	if fail != "" {
		t.Fatal(fail)
	}
	askedOnce(t, asked, "Flag eggs as needing you?", "the eggs are done")
	_, asked, fail = yesCall(t, srv, "close-tab", ids["agent"], askYes, map[string]any{"id": ids["bell"]})
	if fail != "" {
		t.Fatal(fail)
	}
	askedOnce(t, asked, "Close eggs?", "in Kitchen timer")
}

// Moving a session says its project goes to the archive only when it would.
func TestMovingATabSaysWhenItsProjectIsArchived(t *testing.T) {
	const archived = "Kitchen timer is archived"
	srv, ts, ids, _, _ := harnessServer(t, "agent", "bell", "clock")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	inProject(ts, ids["bell"], p.ID, "", "", "")
	inProject(ts, ids["clock"], p.ID, "", "", "")
	move := map[string]any{"id": ids["bell"], "project": ""}
	_, asked, _ := yesCall(t, srv, "move-tab", ids["agent"], askNo, move)
	askedOnce(t, asked, "Move bell to the top level?")
	if strings.Contains(asked[0].Body, "archived") {
		t.Errorf("with another session left there it says %q", asked[0].Body)
	}
	inProject(ts, ids["clock"], "", "", "", "")
	_, asked, _ = yesCall(t, srv, "move-tab", ids["agent"], askNo, move)
	askedOnce(t, asked, "Move bell to the top level?", archived)
}

// An action that changes a tab asks as the tool for it does.
func TestAnActionAsksAboutTheCallItMakes(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "bell")
	_, asked, fail := yesCall(t, srv, "act", ids["agent"], askYes, actArgs{"action": "rename-tab", "on": ids["bell"], "name": "eggs"})
	if r, _ := ts.listedRecord(ids["bell"]); fail != "" || r.Name != "eggs" {
		t.Fatalf("gave %q, %+v", fail, r)
	}
	askedOnce(t, asked, "Change bell?", "bell → eggs")
}

func TestStartingAMainAgentAsksFirst(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t, "agent")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	_, asked, fail := yesCall(t, srv, "act", ids["agent"], askNo, actArgs{"action": "harness", "on": p.ID})
	if fail == "" || srv.mainOf(p.ID) != "" {
		t.Fatalf("a no gave %q", fail)
	}
	askedOnce(t, asked, "Start Kitchen timer's main agent?")
	actWindow(t, srv, did("took you here", ""))
	if _, _, fail := yesCall(t, srv, "act", ids["agent"], askYes, actArgs{"action": "harness", "on": p.ID}); fail != "" || srv.mainOf(p.ID) == "" {
		t.Fatalf("a yes gave %q, main %q", fail, srv.mainOf(p.ID))
	}
}

func TestAnySessionAddsARoleOrSetsARepoOnceTheUserSaysYes(t *testing.T) {
	srv, _, ids, dir, _ := harnessServer(t, "agent")
	content := "---\nname: timer\ndescription: Times the eggs.\n---\nYou time eggs.\n"
	_, asked, fail := yesCall(t, srv, "role-write", ids["agent"], askYes, map[string]any{"name": "timer", "content": content})
	if _, err := os.Stat(filepath.Join(paths.Roles(), "timer.md")); fail != "" || err != nil {
		t.Fatalf("gave %q, %v", fail, err)
	}
	askedOnce(t, asked, "Add the role timer?", "Times the eggs.")
	if !strings.Contains(asked[0].Whole, "You time eggs.") {
		t.Errorf("v shows %q", asked[0].Whole)
	}
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	repo := filepath.Join(dir, "kitchen-timer")
	must(t, os.MkdirAll(repo, 0o700))
	gitIn(t, repo, "init", "-q")
	repo, err = filepath.EvalSymlinks(repo)
	must(t, err)
	_, asked, fail = yesCall(t, srv, "project-set-repo", ids["agent"], askYes, map[string]any{"project": p.ID, "repo": repo})
	if got, _ := srv.work.Get(p.ID); fail != "" || got.Repo != repo {
		t.Fatalf("gave %q, %+v", fail, got)
	}
	askedOnce(t, asked, "Change which repo Kitchen timer is in?", "Now: not set\nIt would be: "+repo+"\n", "No files or sessions move")
	_, asked, fail = yesCall(t, srv, "repo-home-create", ids["agent"], askNo, map[string]any{"repo": repo})
	if fail == "" {
		t.Fatal("a no made it")
	}
	askedOnce(t, asked, "Open a main agent for the repo kitchen-timer?")
}

// The harness and main agents aren't asked about.
func TestAMainAgentIsntAskedAbout(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main", "bell")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	inProject(ts, ids["main"], p.ID, "planner", "main", "")
	if _, asked, fail := yesCall(t, srv, "update-tab", ids["main"], askNo, map[string]any{"id": ids["bell"], "name": "eggs"}); fail != "" || len(asked) != 0 {
		t.Errorf("gave %q, asked %+v", fail, asked)
	}
}

// A yes is to what the question said.
func TestAYesToSomethingThatChangedDoesNothing(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "bell", "late")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	inProject(ts, ids["bell"], p.ID, "", "", "")
	_, _, fail := yesCallThen(t, srv, "project-close", ids["agent"], map[string]any{"project": p.ID}, func(questionArgs) string {
		inProject(ts, ids["late"], p.ID, "", "", "")
		return askYes
	})
	if got, _ := srv.work.Get(p.ID); !strings.Contains(fail, "changed while") || got.Archived {
		t.Fatalf("gave %q, %+v", fail, got)
	}
}

func TestNoAnswerDoesNothing(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "bell")
	for says, want := range map[string]string{askNobody: "window has to be open", askLate: "nobody answered", askNo: "said no"} {
		if _, _, fail := yesCall(t, srv, "close-tab", ids["agent"], says, map[string]any{"id": ids["bell"]}); !strings.Contains(fail, want) || ts.Get(ids["bell"]) == nil {
			t.Errorf("%s gave %q", says, fail)
		}
	}
}

// While one call has the user's yes, the session's others wait, so none is
// taken as agreed to.
func TestAnotherCallDoesntUseTheYes(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t, "agent")
	in, out := make(chan bool), make(chan bool)
	yes := map[string]bool{}
	srv.calls["role-write"] = func(caller string, raw json.RawMessage) (any, error) {
		if string(raw) == `"agreed"` {
			in <- true
			<-out
		}
		yes[string(raw)] = srv.hasYes("role-write", caller)
		return nil, nil
	}
	done := make(chan bool, 2)
	run := func(raw, op string) {
		_, _ = srv.runFor(protocol.Message{Op: "role-write", Caller: ids["agent"], Args: json.RawMessage(raw)}, op, json.RawMessage(raw), nil)
		done <- true
	}
	go run(`"agreed"`, "role-write")
	<-in
	go run(`"other"`, "")
	select {
	case <-done:
		t.Error("the other didn't wait")
	case <-time.After(50 * time.Millisecond):
	}
	close(out)
	<-done
	<-done
	if !yes[`"agreed"`] || yes[`"other"`] {
		t.Errorf("who had the yes: %v", yes)
	}
}

// The question only comes up for a program in the tab the call says it's from.
func TestOnlyTheTabItselfHasTheUserAsked(t *testing.T) {
	_, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	raw, _ := json.Marshal(map[string]any{"id": ids["harness"]})
	callsFrom(t, aProgramApart(t))
	nc := dial()
	must(t, protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "close-tab", Caller: ids["agent"], Args: raw}))
	nc.SetReadDeadline(time.Now().Add(busy))
	m, err := protocol.NewDecoder(nc).Next()
	must(t, err)
	if !strings.Contains(m.Error, "can't tell whether this program is running in tab") || ts.Get(ids["harness"]) == nil {
		t.Errorf("gave %+v", m)
	}
}

func TestAnySessionChangesAnotherProjectsSettingOnceTheUserSaysYes(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t, "agent")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	call := func(says string, args map[string]any) (got projectSettingsAnswer, asked []questionArgs, fail string) {
		t.Helper()
		raw, _ := json.Marshal(args)
		out, err := srv.settingsCall(ids["agent"], raw, func(q questionArgs) (string, error) {
			asked = append(asked, q)
			return says, nil
		})
		if err != nil {
			return got, asked, err.Error()
		}
		return out.(projectSettingsAnswer), asked, ""
	}
	if _, asked, fail := call(askNo, map[string]any{"project": p.ID}); fail != "" || len(asked) != 0 {
		t.Fatalf("reading them gave %q, asked %+v", fail, asked)
	}
	set := map[string]any{"project": p.ID, "name": "about", "value": "Rings when the eggs are done."}
	_, asked, fail := call(askNo, set)
	if v, _ := srv.projectSettings(p.ID).OwnText("about"); fail == "" || v != "" {
		t.Fatalf("a no gave %q, %q", fail, v)
	}
	askedOnce(t, asked, `Change "What it's for" in the settings of Kitchen timer?`, "Now: not set", "Rings when the eggs are done.")
	got, _, fail := call(askYes, set)
	if v, _ := srv.projectSettings(p.ID).OwnText("about"); fail != "" || v != "Rings when the eggs are done." || got.Change == "" {
		t.Fatalf("a yes gave %q, %q, %+v", fail, v, got)
	}
	_, asked, fail = call(askYes, map[string]any{"undo": got.Change})
	if v, _ := srv.projectSettings(p.ID).OwnText("about"); fail != "" || v != "" || len(asked) != 1 {
		t.Fatalf("undoing gave %q, %q, asked %+v", fail, v, asked)
	}
	if _, asked, fail := call(askYes, map[string]any{"project": p.ID, "name": "nothing", "value": "x"}); fail == "" || len(asked) != 0 {
		t.Errorf("a setting there isn't gave %q, asked %+v", fail, asked)
	}
}

// A tab's number can be another's by the time the user answers.
func TestAYesToOneTabIsntUsedOnAnother(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "first", "bell", "eggs")
	named := func(id string) string { return srv.numberOf(ids[id]) }
	bell := named("bell")
	_, asked, fail := yesCallThen(t, srv, "act", ids["agent"], actArgs{"action": "close-tab", "on": bell}, func(questionArgs) string {
		ts.CloseFor(ids["first"], "")
		eventually(t, busy, "the tab after to have its number", func() bool { return named("eggs") == bell })
		return askYes
	})
	askedOnce(t, asked, "Close bell?")
	if !strings.Contains(fail, "changed while") || ts.Get(ids["eggs"]) == nil || ts.Get(ids["bell"]) == nil {
		t.Errorf("gave %q", fail)
	}
}

func TestClearingAMainAgentsFlagOnceTheUserSaysYes(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "bell")
	withState(ts, ids["bell"], "s1", "done")
	if _, fail := opCall(t, srv, "flag-tab", ids["harness"], map[string]any{"id": ids["bell"], "text": "the eggs are done"}); fail != "" {
		t.Fatal(fail)
	}
	said, asked, fail := yesCall(t, srv, "flag-tab", ids["agent"], askYes, map[string]any{"id": ids["bell"], "text": ""})
	if fail != "" || !strings.Contains(said, flagCleared) {
		t.Fatalf("gave %q, %q", said, fail)
	}
	askedOnce(t, asked, "Clear the flag on bell?", "The flag says: the eggs are done")
}

// Changing a project's agent takes its model out, which the question says, and
// what wouldn't be taken isn't asked about.
func TestAnotherProjectsSettingIsCheckedBeforeAsking(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t, "agent")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	model := "large"
	must(t, srv.changeProjectSettings(p.ID, "model", &model, by{}))
	call := func(args map[string]any) (asked []questionArgs, fail string) {
		raw, _ := json.Marshal(args)
		_, err := srv.settingsCall(ids["agent"], raw, func(q questionArgs) (string, error) {
			asked = append(asked, q)
			return askNo, nil
		})
		if err != nil {
			fail = err.Error()
		}
		return asked, fail
	}
	_, err = srv.work.Create("Egg cup", "", time.Now())
	must(t, err)
	for _, args := range []map[string]any{
		{"name": "name", "value": "Egg cup"},
		{"name": "name", "value": ""},
		{"name": "repo", "value": "", "ifEmpty": true},
		{"name": "colour", "value": "teal"},
		{"name": "name", "clear": true},
		{"name": "model", "value": "small", "ifEmpty": true},
	} {
		args["project"] = p.ID
		if asked, fail := call(args); fail == "" || len(asked) != 0 {
			t.Errorf("%v gave %q, asked %+v", args, fail, asked)
		}
	}
	if asked, fail := call(map[string]any{"project": p.ID, "name": "model", "value": "large"}); fail != "" || len(asked) != 0 {
		t.Errorf("the value it has gave %q, asked %+v", fail, asked)
	}
	asked, _ := call(map[string]any{"project": p.ID, "name": "agent", "value": "claude"}) // which it gets already
	askedOnce(t, asked, `Change "Agent for new sessions" in the settings of Kitchen timer?`)
	if len(asked) == 1 && strings.Contains(asked[0].Body, "Model for new sessions") {
		t.Errorf("the model stays, and it asks %+v", asked[0])
	}
	asked, _ = call(map[string]any{"project": p.ID, "name": "agent", "value": "codex"})
	askedOnce(t, asked, `Change "Agent for new sessions" in the settings of Kitchen timer?`, "This changes with it: Model for new sessions", "large")
	asked, _ = call(map[string]any{"project": p.ID, "name": "notify", "value": "off"})
	askedOnce(t, asked, `Change "Desktop notifications" in the settings of Kitchen timer?`, "It would be: false")
}

// Reloading and carrying on are asked about for the harness too.
func TestReloadingIsAlwaysAskedAbout(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "bell")
	args := actArgs{"action": "reload-tab", "on": ids["bell"]}
	gen := ts.Get(ids["bell"]).Gen
	_, asked, fail := yesCall(t, srv, "act", ids["harness"], askNo, args)
	if fail != "the user said no, so nothing was changed" || ts.Get(ids["bell"]).Gen != gen {
		t.Fatalf("a no gave %q", fail)
	}
	askedOnce(t, asked, "Update bell to the newest InOut?", "keeps running")
	if said, _, fail := yesCall(t, srv, "act", ids["harness"], askYes, args); fail != "" || !strings.Contains(said, "Updated bell") || ts.Get(ids["bell"]).Gen == gen {
		t.Fatalf("a yes gave %q, %q", said, fail)
	}
	said, asked, fail := yesCall(t, srv, "act", ids["harness"], askYes, actArgs{"action": "reload-all-tabs"})
	if fail != "" || !strings.Contains(said, "Updated 2 tabs") {
		t.Fatalf("all of them gave %q, %q", said, fail)
	}
	askedOnce(t, asked, "Update every tab to the newest InOut?")
}

func TestCarryingOnIsAskedAboutAndTakesInOneThatStopsMeanwhile(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "bell", "eggs")
	args := actArgs{"action": "carry-on"}
	if _, asked, fail := yesCall(t, srv, "act", ids["harness"], askYes, args); !strings.Contains(fail, "no session is waiting") || len(asked) != 0 {
		t.Fatalf("with none stopped it gave %q, asked %+v", fail, asked)
	}
	withState(ts, ids["bell"], "s-bell", "working")
	withState(ts, ids["eggs"], "s-eggs", "working")
	signOut(t, srv, ts, ids["bell"])
	said, asked, fail := yesCallThen(t, srv, "act", ids["harness"], args, func(questionArgs) string {
		signOut(t, srv, ts, ids["eggs"])
		return askYes
	})
	askedOnce(t, asked, "Carry on the stopped sessions?", "Stopped now: bell.", `"carry on"`)
	// Neither has a prompt box here, so both are named as left out.
	if fail != "" || !strings.Contains(said, "None carried on") || !strings.Contains(said, "bell") || !strings.Contains(said, "eggs") {
		t.Errorf("gave %q, %q", said, fail)
	}
}

// Clearing a project's repo forgets the one worked out from its tabs too, so
// it's asked about even when none was set.
func TestClearingAWorkedOutRepoIsAskedAbout(t *testing.T) {
	srv, _, ids, dir, _ := harnessServer(t, "agent")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	must(t, srv.work.SetLastRepo(p.ID, dir))
	raw, _ := json.Marshal(map[string]any{"project": p.ID, "name": "repo", "clear": true})
	var asked []questionArgs
	_, err = srv.settingsCall(ids["agent"], raw, func(q questionArgs) (string, error) {
		asked = append(asked, q)
		return askNo, nil
	})
	if got, _ := srv.work.Get(p.ID); err == nil || got.LastRepo != dir {
		t.Fatalf("a no gave %v, and the repo is %q", err, got.LastRepo)
	}
	askedOnce(t, asked, `Change "Git repo" in the settings of Kitchen timer?`, dir)
}

// An undo that would be refused isn't asked about.
func TestUndoingARepoThatHasGoneIsRefusedWithoutAsking(t *testing.T) {
	srv, _, _, dir, _ := harnessServer(t)
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	gone, _ := json.Marshal(filepath.Join(dir, "gone"))
	_, err = srv.undoMoves(p, settingslog.Change{Project: p.ID, Move: settings.Move{Name: "repo", From: gone}})
	if err == nil {
		t.Error("a repo that isn't there would be asked about")
	}
}
