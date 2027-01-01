package server

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
)

// projectSettingsCall calls settings as caller, for its own project when args
// names none.
func projectSettingsCall(t *testing.T, srv *Server, caller string, args map[string]any) (projectSettingsAnswer, string) {
	t.Helper()
	all := map[string]any{"project": "this"}
	if args["undo"] != nil {
		all = map[string]any{} // it goes by itself
	}
	maps.Copy(all, args)
	raw, _ := json.Marshal(all)
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "settings", Caller: caller, Args: raw})
	var got projectSettingsAnswer
	if reply.Error == "" {
		if err := json.Unmarshal(reply.Data, &got); err != nil {
			t.Fatal(err)
		}
	}
	return got, reply.Error
}

// settingOf is name's value and where it came from in values.
func settingOf(t *testing.T, values []settings.Value, name string) (any, settings.Level) {
	t.Helper()
	for _, v := range values {
		if v.Name == name {
			return v.Value, v.From
		}
	}
	t.Fatalf("no %s in %+v", name, values)
	return nil, ""
}

func TestProjectSettingsSetReadAndClear(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "main", "worker", "outside")
	srv.settingsFile = filepath.Join(dir, "main-settings.json")
	if err := os.WriteFile(srv.settingsFile, []byte(`{"agent": "codex", "model": "fast"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "Kitchen timer")
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "Bell")

	got, fail := projectSettingsCall(t, srv, ids["main"], map[string]any{"name": "agent", "value": "claude"})
	if v, from := settingOf(t, got.values(), "agent"); fail != "" || got.Project != p.ID || v != "claude" || from != settings.FromProject {
		t.Fatalf("setting gave %+v, %q", got, fail)
	}
	// Any session in the project reads, and gets the same.
	got, fail = projectSettingsCall(t, srv, ids["worker"], nil)
	if v, from := settingOf(t, got.values(), "agent"); fail != "" || v != "claude" || from != settings.FromProject {
		t.Fatalf("reading gave %+v, %q", got, fail)
	}
	if data, _ := os.ReadFile(paths.ProjectSettings(p.ID)); !strings.Contains(string(data), `"agent": "claude"`) {
		t.Fatalf("the file is %s", data)
	}
	got, fail = projectSettingsCall(t, srv, ids["main"], map[string]any{"name": "agent", "clear": true})
	if v, from := settingOf(t, got.values(), "agent"); fail != "" || v != "codex" || from != settings.FromMain {
		t.Fatalf("clearing gave %+v, %q", got, fail)
	}
	// Any session in it changes one too, as the user asks whoever is there.
	got, fail = projectSettingsCall(t, srv, ids["worker"], map[string]any{"name": "colour", "value": "#88c0d0"})
	if v, _ := settingOf(t, got.values(), "colour"); fail != "" || v != "#88c0d0" || got.Change == "" {
		t.Fatalf("the worker's gave %+v, %q", got, fail)
	}
	// Set to empty isn't cleared.
	got, _ = projectSettingsCall(t, srv, ids["harness"], map[string]any{"project": p.ID, "name": "model", "value": ""})
	if v, from := settingOf(t, got.values(), "model"); v != "" || from != settings.FromProject {
		t.Fatalf("setting the model to empty gave %+v", got)
	}

	for name, tc := range map[string]struct {
		caller string
		args   map[string]any
		want   string
	}{
		"the harness, no project": {ids["harness"], nil, "name the project"},
		"a command":               {ids["main"], map[string]any{"name": "shell", "value": "/bin/sh"}, "shell can't be set for one project"},
		"a bad colour":            {ids["main"], map[string]any{"name": "colour", "value": "teal"}, "#rrggbb"},
		"no name":                 {ids["main"], map[string]any{"value": "teal"}, "which setting"},
		"a hidden character":      {ids["main"], map[string]any{"name": "name", "value": "Egg\u200b timer"}, "don't show"},
		"both":                    {ids["main"], map[string]any{"name": "colour", "value": "#000000", "clear": true}, "not both"},
	} {
		if _, fail := projectSettingsCall(t, srv, tc.caller, tc.args); !strings.Contains(fail, tc.want) {
			t.Errorf("%s: failed with %q, want %q", name, fail, tc.want)
		}
	}
}

// A project keeps its settings while archived and after it's restored.
func TestProjectSettingsOutliveArchiving(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, fail := projectSettingsCall(t, srv, ids["harness"], map[string]any{"project": p.ID, "name": "colour", "value": "#88c0d0"}); fail != "" {
		t.Fatal(fail)
	}
	for _, step := range []func() error{
		func() error { return srv.work.Archive(p.ID) },
		func() error { return srv.restoreProject(p.ID) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
		got, fail := projectSettingsCall(t, srv, ids["harness"], map[string]any{"project": p.ID})
		if v, _ := settingOf(t, got.values(), "colour"); fail != "" || v != "#88c0d0" {
			t.Errorf("got %+v, %q", got, fail)
		}
	}
}

// A file that couldn't be opened is tried again, though its time and size are
// the same.
func TestProjectSettingsThatCouldNotBeOpened(t *testing.T) {
	srv, _, _, _, _ := harnessServer(t)
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	file := paths.ProjectSettings(p.ID)
	if err := os.WriteFile(file, []byte(`{"colour": "#000001"}`), 0o000); err != nil {
		t.Fatal(err)
	}
	if got := srv.projectSettings(p.ID); len(got.Problems) != 1 {
		t.Fatalf("got %+v", got)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if v, set := srv.projectSettings(p.ID).OwnText("colour"); !set || v != "#000001" {
		t.Errorf("got %q, %v", v, set)
	}
}

// Windows hear of a change by the tool and by hand, only when something
// changed, and a file broken by hand keeps what worked and says the line.
func TestWindowsHearOfProjectSettings(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	w := pipeClient(t, srv)
	w.hello()
	next := func(what string) protocol.ProjectSettings {
		t.Helper()
		m := w.next(what, func(m protocol.Message) bool {
			return m.Type == protocol.TypeProjectSettings && len(m.ProjectSettings) > 0
		})
		if len(m.ProjectSettings) != 1 || m.ProjectSettings[0].ID != p.ID {
			t.Fatalf("%s: %+v", what, m.ProjectSettings)
		}
		return m.ProjectSettings[0]
	}
	colour := func(ps protocol.ProjectSettings) any {
		v, _ := settingOf(t, ps.Settings, "colour")
		return v
	}
	if _, fail := projectSettingsCall(t, srv, ids["harness"], map[string]any{"project": p.ID, "name": "colour", "value": "#88c0d0"}); fail != "" {
		t.Fatal(fail)
	}
	// What it was may come first, as setting one reads it to say how to undo it.
	for got := next("the colour set"); colour(got) != "#88c0d0"; got = next("the colour set") {
		if colour(got) != "" {
			t.Fatalf("got %+v", got)
		}
	}
	// A window that comes later is told too.
	late := pipeClient(t, srv)
	late.hello()
	late.next("the settings on connecting", isType(protocol.TypeProjectSettings))

	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(paths.ProjectSettings(p.ID), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		srv.checkProjectSettings()
	}
	write(`{"colour": "#112233"}`)
	if got := next("the edit by hand"); colour(got) != "#112233" {
		t.Fatalf("got %+v", got)
	}
	write("{\n  \"colour\": \"#445566\"\n  \"agent\": \"codex\"\n}")
	if got := next("the broken file"); colour(got) != "#112233" || len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "line 3") {
		t.Fatalf("got %+v", got)
	}
	write(`{"colour": "#445566", "shell": "/bin/sh"}`)
	if got := next("one setting refused"); colour(got) != "#445566" || len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "shell") {
		t.Fatalf("got %+v", got)
	}
	// Reading a change by hand before the ticker sees it still tells windows.
	if err := os.WriteFile(paths.ProjectSettings(p.ID), []byte(`{"colour": "#000001", "shell": "/bin/sh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.projectSettings(p.ID)
	if got := next("the change something read first"); colour(got) != "#000001" {
		t.Fatalf("got %+v", got)
	}
	write(`{"shell": "/bin/sh",   "colour": "#000001"}`) // the same, written another way
	w.none("a message when nothing changed", 200*time.Millisecond, isType(protocol.TypeProjectSettings))
}

func (a projectSettingsAnswer) values() (out []settings.Value) {
	for _, v := range a.Settings {
		out = append(out, v.Value)
	}
	return out
}

// Any main agent changes any project's, by its name, and the change's id undoes
// it. The name and repo are among them.
func TestSettingsOfAnotherProject(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main", "outside")
	mine, err := srv.work.Create("Tidy up", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], mine.ID, "planner", "main", "Tidy up")
	set := func(args map[string]any) (any, string) {
		t.Helper()
		if args["undo"] == nil {
			args["project"] = "kitchen TIMER"
		}
		got, fail := projectSettingsCall(t, srv, ids["main"], args)
		if fail != "" || got.Project != p.ID || len(got.Settings) != 1 {
			t.Fatalf("%v gave %+v, %q", args, got, fail)
		}
		return got.Settings[0].Value.Value, got.Change
	}
	// Not t.TempDir, whose name looks like a key, and those aren't kept.
	repo, err := os.MkdirTemp("", "timer")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	if repo, err = filepath.EvalSymlinks(repo); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	if err := srv.work.SetLastRepo(p.ID, repo); err != nil {
		t.Fatal(err)
	}
	// Choosing the agent its sessions get as it is doesn't lose their model.
	set(map[string]any{"name": "model", "value": "opus"})
	set(map[string]any{"name": "agent", "value": "claude"})
	if v, _ := srv.projectSettings(p.ID).OwnText("model"); v != "opus" {
		t.Errorf("choosing the agent it had left the model %q", v)
	}
	set(map[string]any{"name": "agent", "clear": true})
	if v, _ := srv.projectSettings(p.ID).OwnText("model"); v != "opus" {
		t.Errorf("taking that agent off left the model %q", v)
	}
	set(map[string]any{"name": "agent", "value": "codex"})
	if v, _ := srv.projectSettings(p.ID).OwnText("model"); v != "" {
		t.Errorf("another agent has the model %q", v)
	}
	set(map[string]any{"name": "model", "value": "large"})
	for _, tc := range []struct {
		name, value string // "" clears
		is, was     any
	}{
		{"about", "Rings when the eggs are done.", "Rings when the eggs are done.", ""},
		{"notify", "off", false, true},
		{"agent", "claude", "claude", "codex"},
		{"repo", "", "", repo},
	} {
		args := map[string]any{"name": tc.name, "value": tc.value}
		if tc.value == "" {
			args = map[string]any{"name": tc.name, "clear": true}
		}
		is, change := set(args)
		if is != tc.is || change == "" {
			t.Fatalf("%s gave %v, change %q", tc.name, is, change)
		}
		if is, change := set(args); is != tc.is || change != "" {
			t.Errorf("%s again gave %v, change %q", tc.name, is, change)
		}
		if _, fail := projectSettingsCall(t, srv, ids["outside"], map[string]any{"project": "", "undo": change}); !strings.Contains(fail, "only the user can say yes") {
			t.Errorf("a stranger undoing %s gave %q", tc.name, fail)
		}
		if was, _ := set(map[string]any{"undo": change}); was != tc.was {
			t.Errorf("undoing %s gave %v, want %v", tc.name, was, tc.was)
		}
	}
	if v, _ := srv.projectSettings(p.ID).OwnText("model"); v != "large" {
		t.Errorf("the agent came back with the model %q", v)
	}
	_, change := set(map[string]any{"name": "name", "value": "Egg timer"})
	if got, _ := srv.work.Get(p.ID); got.Name != "Egg timer" {
		t.Errorf("it's called %q", got.Name)
	}
	if _, fail := projectSettingsCall(t, srv, ids["main"], map[string]any{"project": p.ID, "name": "name", "clear": true}); !strings.Contains(fail, "always has a name") {
		t.Errorf("clearing the name gave %q", fail)
	}
	set(map[string]any{"undo": change})
	if got, _ := srv.work.Get(p.ID); got.Name != "Kitchen timer" {
		t.Errorf("it's called %q after the undo", got.Name)
	}
	// Who did it is in the list, and what main agents do is in their log.
	changes, err := settingslog.Changes(paths.SettingChanges(), 0)
	if err != nil || len(changes) == 0 {
		t.Fatal(changes, err)
	}
	for _, c := range changes {
		if c.By == "" || c.Tab != ids["main"] || c.Project != p.ID {
			t.Errorf("a change by nobody: %+v", c)
		}
	}
	if log, _ := os.ReadFile(paths.MainAgentActs()); !strings.Contains(string(log), `"did":"cleared repo"`) || !strings.Contains(string(log), `"did":"put back name"`) {
		t.Errorf("the log has\n%s", log)
	}

	// The whole list says what each is for, and has the name and repo.
	got, fail := projectSettingsCall(t, srv, ids["main"], map[string]any{"project": p.ID})
	if fail != "" {
		t.Fatal(fail)
	}
	for _, name := range []string{"name", "repo", "about", "colour", "agent", "model", "notify"} {
		at := slices.IndexFunc(got.Settings, func(v projectSetting) bool { return v.Name == name })
		if at < 0 || got.Settings[at].About == "" {
			t.Errorf("the list has no %s, or doesn't say what it's for", name)
		}
	}
}

// One that changed and couldn't go in the list of changes did change, so the
// agent isn't told it failed.
func TestASettingThatCouldntBeNotedWasSet(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "")
	if err := os.MkdirAll(paths.SettingChanges(), 0o700); err != nil { // so it can't be written
		t.Fatal(err)
	}
	for name, value := range map[string]string{"about": "Rings.", "name": "Egg timer"} {
		got, fail := projectSettingsCall(t, srv, ids["main"], map[string]any{"name": name, "value": value})
		if fail != "" || len(got.Settings) != 1 || got.Settings[0].Value.Value != value {
			t.Errorf("%s gave %+v, %q", name, got, fail)
		}
	}
}
