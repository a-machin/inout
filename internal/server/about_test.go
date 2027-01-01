package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// A main agent is asked what its project is about once, with a prompt it was
// given anyway, and never when somebody has said.
func TestAMainAgentIsAskedOnceWhatItsProjectIsAbout(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main", "worker", "float")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "")
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "")
	ts.update(ids["float"], func(r *store.TabRecord) bool { r.FloatOf = ids["main"]; return true })
	asked := func(who, event string) bool {
		t.Helper()
		ans := srv.handOver(ids[who], claude.Event{Name: event})
		return strings.Contains(ans.Context+ans.Block, askAbout)
	}
	for _, who := range []string{"worker", "float", "harness"} {
		if asked(who, "UserPromptSubmit") {
			t.Errorf("%s was asked", who)
		}
	}
	for _, event := range []string{"SessionStart", "PostToolUse", "Stop"} {
		if asked("main", event) {
			t.Errorf("asked at %s", event)
		}
	}
	// Its tools are those of the InOut that started it, whatever its tab has
	// been reloaded to since.
	was := startedBy
	t.Cleanup(func() { startedBy = was })
	startedBy = func(*term.Term) string { return "" }
	if asked("main", "UserPromptSubmit") {
		t.Error("asked for a tool it hasn't")
	}
	startedBy = was
	// Nor while its settings can't be read, as they can't be changed either.
	file := paths.ProjectSettings(p.ID)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if asked("main", "UserPromptSubmit") {
		t.Error("asked while the file is broken")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := srv.work.Archive(p.ID); err != nil {
		t.Fatal(err)
	}
	if asked("main", "UserPromptSubmit") {
		t.Error("asked in an archived project")
	}
	if err := srv.work.RestoreAt(p.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !asked("main", "UserPromptSubmit") {
		t.Fatal("the main agent wasn't asked")
	}
	if asked("main", "UserPromptSubmit") {
		t.Error("asked twice")
	}
	if got, _ := srv.work.Get(p.ID); !got.AboutAsked {
		t.Error("a restart would ask again")
	}

	// One that has it, or was told to have none, isn't asked.
	for _, about := range []string{"Rings when the eggs are done.", ""} {
		q, err := srv.work.Create("Said "+about, "", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		inProject(ts, ids["worker"], q.ID, "builder", "main", "")
		if err := srv.changeProjectSettings(q.ID, "about", &about, by{}); err != nil {
			t.Fatal(err)
		}
		if asked("worker", "UserPromptSubmit") {
			t.Errorf("asked though it says %q", about)
		}
	}
}

// Each session in a project is told as it starts what the project is about.
func TestASessionIsToldWhatItsProjectIsAbout(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "worker", "loose")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "")
	start := func(who string) string {
		return srv.handOver(ids[who], claude.Event{Name: "SessionStart", Source: "startup"}).Context
	}
	if got := start("worker"); strings.Contains(got, "about") && strings.Contains(got, "Kitchen timer") {
		t.Errorf("told before anybody said: %q", got)
	}
	about := "Rings when\nthe eggs are done."
	if err := srv.changeProjectSettings(p.ID, "about", &about, by{}); err != nil {
		t.Fatal(err)
	}
	const want = `This session is in the InOut project "Kitchen timer". What the project is about: "Rings when the eggs are done."`
	if got := start("worker"); !strings.Contains(got, want) {
		t.Errorf("told %q", got)
	}
	// A repo's own project goes by its folder, as in the window.
	if err := srv.work.SetHome(p.ID, "/src/egg-timer"); err != nil {
		t.Fatal(err)
	}
	if got := start("worker"); !strings.Contains(got, `InOut project "egg-timer"`) {
		t.Errorf("told %q", got)
	}
	if got := start("loose"); strings.Contains(got, "Kitchen") {
		t.Errorf("one at the top level was told %q", got)
	}
}

func TestProjectCreateTakesAnAbout(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	create := func(args map[string]any) string {
		raw, _ := json.Marshal(args)
		return srv.call(protocol.Message{Type: protocol.TypeCall, Op: "project-create", Caller: ids["harness"], Args: raw}).Error
	}
	before := len(srv.work.List())
	if got := create(map[string]any{"name": "Egg\u200b timer", "shape": "planned"}); !strings.Contains(got, "don't show") {
		t.Errorf("a name with something hidden gave %q", got)
	}
	if got := create(map[string]any{"name": "Too long", "shape": "planned", "about": strings.Repeat("é", 501)}); !strings.Contains(got, "500") {
		t.Errorf("a long one gave %q", got)
	}
	if len(srv.work.List()) != before {
		t.Error("it made the project all the same")
	}
	if got := create(map[string]any{"name": "Odd", "shape": "planned", "about": "Bell\x1b[2J"}); got == "" || len(srv.work.List()) != before {
		t.Errorf("odd characters gave %q", got)
	}
	if got := create(map[string]any{"name": "Hidden", "shape": "planned", "prompt": "/review\u200b"}); !strings.Contains(got, "don't show") || len(srv.work.List()) != before {
		t.Errorf("a refused prompt left a project, or gave %q", got)
	}
	const about = "Rings when the eggs are done."
	if got := create(map[string]any{"name": "Kitchen timer", "shape": "planned", "about": about}); got != "" {
		t.Fatal(got)
	}
	for _, p := range srv.projectsList() {
		if p.ID == "kitchen-timer" && p.About == about {
			// Carrying on in it leaves what it says.
			srv.setAbout(p.ID, "Something else.")
			if got, _ := srv.projectAbout(p.ID); got != about {
				t.Errorf("carrying on made it %q", got)
			}
			return
		}
	}
	t.Errorf("projects_list has %+v", srv.projectsList())
}

// The user can write one between a main agent being asked and its answer. Theirs
// stays, an empty one too, unless they tell the agent to change it.
func TestWhatTheUserWroteStaysWhenAnAgentWasAsked(t *testing.T) {
	if !strings.Contains(askAbout, "ifEmpty true") {
		t.Error("the agent isn't told to leave one that's there")
	}
	srv, ts, ids, _, _ := harnessServer(t, "main")
	for _, theirs := range []string{"Rings when the eggs are done.", ""} {
		p, err := srv.work.Create("Kitchen timer "+theirs, "", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		inProject(ts, ids["main"], p.ID, "planner", "main", "")
		if ans := srv.handOver(ids["main"], claude.Event{Name: "UserPromptSubmit"}); !strings.Contains(ans.Context+ans.Block, askAbout) {
			t.Fatal("the main agent wasn't asked")
		}
		if err := srv.setForProject(p.ID, "about", theirs, false); err != nil {
			t.Fatal(err)
		}
		mine := map[string]any{"name": "about", "value": "Counts down.", "ifEmpty": true}
		if _, fail := projectSettingsCall(t, srv, ids["main"], mine); fail != errSetAlready.Error() {
			t.Errorf("over %q it said %q", theirs, fail)
		}
		if about, set := srv.projectAbout(p.ID); about != theirs || !set {
			t.Errorf("%q became %q", theirs, about)
		}
		delete(mine, "ifEmpty") // they asked for it in words
		if _, fail := projectSettingsCall(t, srv, ids["main"], mine); fail != "" {
			t.Error(fail)
		}
		if about, _ := srv.projectAbout(p.ID); about != "Counts down." {
			t.Errorf("told to change it, it's %q", about)
		}
		if _, fail := projectSettingsCall(t, srv, ids["main"], map[string]any{"name": "about", "clear": true}); fail != "" {
			t.Error(fail)
		}
		mine["ifEmpty"] = true
		if _, fail := projectSettingsCall(t, srv, ids["main"], mine); fail != "" {
			t.Errorf("with none there it said %q", fail)
		}
	}
	if _, fail := projectSettingsCall(t, srv, ids["main"], map[string]any{"name": "about", "ifEmpty": true}); fail == "" {
		t.Error("ifEmpty was taken with no value")
	}
}
