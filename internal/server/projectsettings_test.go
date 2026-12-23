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
)

// projectSettingsCall calls project-settings as caller.
func projectSettingsCall(t *testing.T, srv *Server, caller string, args map[string]any) (projectSettingsAnswer, string) {
	t.Helper()
	raw, _ := json.Marshal(args)
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "project-settings", Caller: caller, Args: raw})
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
	other, err := srv.work.Create("Tidy up", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "Kitchen timer")
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "Bell")

	got, fail := projectSettingsCall(t, srv, ids["main"], map[string]any{"name": "agent", "value": "claude"})
	if v, from := settingOf(t, got.Settings, "agent"); fail != "" || got.Project != p.ID || v != "claude" || from != settings.FromProject {
		t.Fatalf("setting gave %+v, %q", got, fail)
	}
	// Any session in the project reads, and gets the same.
	got, fail = projectSettingsCall(t, srv, ids["worker"], nil)
	if v, from := settingOf(t, got.Settings, "agent"); fail != "" || v != "claude" || from != settings.FromProject {
		t.Fatalf("reading gave %+v, %q", got, fail)
	}
	if data, _ := os.ReadFile(paths.ProjectSettings(p.ID)); !strings.Contains(string(data), `"agent": "claude"`) {
		t.Fatalf("the file is %s", data)
	}
	got, fail = projectSettingsCall(t, srv, ids["main"], map[string]any{"name": "agent", "clear": true})
	if v, from := settingOf(t, got.Settings, "agent"); fail != "" || v != "codex" || from != settings.FromMain {
		t.Fatalf("clearing gave %+v, %q", got, fail)
	}
	// Set to empty isn't cleared.
	got, _ = projectSettingsCall(t, srv, ids["harness"], map[string]any{"project": p.ID, "name": "model", "value": ""})
	if v, from := settingOf(t, got.Settings, "model"); v != "" || from != settings.FromProject {
		t.Fatalf("setting the model to empty gave %+v", got)
	}

	for name, tc := range map[string]struct {
		caller string
		args   map[string]any
		want   string
	}{
		"an ordinary session sets":   {ids["worker"], map[string]any{"name": "colour", "value": "#000000"}, "only the harness or this project's main agent"},
		"an ordinary session clears": {ids["worker"], map[string]any{"name": "colour", "clear": true}, "only the harness or this project's main agent"},
		"a main agent, another's":    {ids["main"], map[string]any{"project": other.ID, "name": "colour", "value": "#000000"}, "only the harness or this project's main agent"},
		"a stranger reads":           {ids["outside"], map[string]any{"project": p.ID}, "only sessions in the project"},
		"the harness, no project":    {ids["harness"], nil, "name the project"},
		"a command":                  {ids["main"], map[string]any{"name": "shell", "value": "/bin/sh"}, "shell can't be set for one project"},
		"a bad colour":               {ids["main"], map[string]any{"name": "colour", "value": "teal"}, "#rrggbb"},
		"no name":                    {ids["main"], map[string]any{"value": "teal"}, "needs the setting's name"},
		"both":                       {ids["main"], map[string]any{"name": "colour", "value": "#000000", "clear": true}, "not both"},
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
		if v, _ := settingOf(t, got.Settings, "colour"); fail != "" || v != "#88c0d0" {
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
	if got := next("the colour set"); colour(got) != "#88c0d0" {
		t.Fatalf("got %+v", got)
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
