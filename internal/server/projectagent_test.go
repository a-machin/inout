package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
)

// project_create's agent and model are what the project's other sessions use.
// Its main agent is Claude, which the answer says.
func TestProjectCreateSetsWhatItsSessionsUse(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	standIn(t, dir, "claude", false)
	writeRole(t, "digger", "", "Dig.")
	inProject(ts, ids["caller"], "", roles.Harness, "", "")
	var made projectCreated
	opAnswer(t, srv, "project-create", ids["caller"], map[string]any{"name": "Dig", "shape": "single", "role": "digger", "prompt": "Go",
		"agent": "codex", "model": "some-model"}, &made)
	main := ts.Get(made.Tab).Record
	if main.Kind != "claude" || slices.Contains(main.Argv, "some-model") {
		t.Errorf("the main agent is a %s running %q", main.Kind, main.Argv)
	}
	for _, want := range []string{"Codex", "some-model", "main agent", "Claude"} {
		if !strings.Contains(made.Note, want) {
			t.Errorf("the answer says %q, without %q", made.Note, want)
		}
	}
	id, _ := startID(t, srv, "start-session", made.Tab, map[string]any{"role": "digger"})
	if got := startsOf(t, dir, id, 1)[0]; ts.Get(id).Record.Kind != "agent" || !strings.HasSuffix(strings.Join(got, " "), "--model some-model") {
		t.Errorf("its next session got %q", got)
	}

	// Carrying on in it with another agent drops the model, which was Codex's.
	opAnswer(t, srv, "project-create", ids["caller"], map[string]any{"project": made.Project, "shape": "single", "role": "digger", "agent": "claude"}, &made)
	if m, ok := srv.projectSettings(made.Project).OwnText("model"); ok {
		t.Errorf("it kept the model %q", m)
	}
	id, _ = startID(t, srv, "start-session", made.Tab, map[string]any{"role": "digger"})
	if k := ts.Get(id).Record.Kind; k != "claude" {
		t.Errorf("its next session is a %s", k)
	}
}

// A wrong agent or model leaves no project.
func TestProjectCreateWithAWrongAgentMakesNothing(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller")
	writeRole(t, "digger", "", "Dig.")
	inProject(ts, ids["caller"], "", roles.Harness, "", "")
	for _, pick := range [][2]string{{"codx", ""}, {"", "--help"}} {
		_, fail := opCallAny(t, srv, "project-create", ids["caller"], map[string]any{"name": "Dig", "shape": "single", "role": "digger", "agent": pick[0], "model": pick[1]})
		if fail == "" {
			t.Errorf("agent %q and model %q made a project", pick[0], pick[1])
		}
	}
	if p := srv.work.List(); len(p) != 0 || len(ts.List()) != 1 {
		t.Errorf("projects %+v and %d tabs", p, len(ts.List()))
	}
}

// The nearest wins: the session, its role, its project, the repo's home, then
// the settings. A project's wrong agent is said, never passed over.
func TestTheProjectsAgentThenItsReposThenTheDefault(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	for _, name := range []string{"codex", "claude"} {
		standIn(t, dir, name, false)
	}
	for _, name := range []string{"one", "two", "three"} {
		standIn(t, dir, name, false)
		writeAgent(t, name, `{"command": ["`+name+`"]}`)
	}
	writeRole(t, "digger", "", "Dig.")
	writeRole(t, "own", "agent: codex\n", "Dig.")
	repo := filepath.Join(dir, "r")
	must(t, os.MkdirAll(repo, 0o700))
	home, err := srv.work.Create("Home", "", srv.now())
	must(t, err)
	must(t, srv.work.SetHome(home.ID, repo))
	p, err := srv.work.Create("Work", "", srv.now())
	must(t, err)
	must(t, srv.work.SetRepo(p.ID, repo))
	inProject(ts, ids["caller"], p.ID, "", "main", "Work")
	set := func(project, agent string) {
		must(t, settings.ChangeProject(paths.ProjectSettings(project), map[string]any{"agent": agent}, nil))
	}
	started := func(args map[string]any) string {
		id, _ := startID(t, srv, "start-session", ids["caller"], args)
		return agentIn(ts.Get(id).Record).ID()
	}
	digger := map[string]any{"role": "digger"}
	useDefaults(ts, "three", "")
	if got := started(digger); got != "three" {
		t.Errorf("the default: %s", got)
	}
	set(home.ID, "two")
	if got := started(digger); got != "two" {
		t.Errorf("the repo's: %s", got)
	}
	set(p.ID, "one")
	if got := started(digger); got != "one" {
		t.Errorf("the project's: %s", got)
	}
	if got := started(map[string]any{"role": "own"}); got != "codex" {
		t.Errorf("the role's: %s", got)
	}
	if got := started(map[string]any{"role": "own", "agent": "claude"}); got != "claude" {
		t.Errorf("the session's: %s", got)
	}
	must(t, os.WriteFile(paths.ProjectSettings(p.ID), []byte(`{"agent": "-x"}`), 0o600))
	if _, fail := opCall(t, srv, "start-session", ids["caller"], digger); !strings.Contains(fail, "agent") {
		t.Errorf("a wrong agent in the project's settings: %q", fail)
	}
	if got := started(map[string]any{"role": "own"}); got != "codex" {
		t.Errorf("a role's, with a wrong one in the project's settings: %s", got)
	}
}
