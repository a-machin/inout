package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// A window keeps every project's settings, and says once what's wrong in a
// project's file, naming the project.
func TestProjectSettingsArrive(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	send := func(problems ...string) {
		h.server(protocol.Message{Type: protocol.TypeProjectSettings, ProjectSettings: []protocol.ProjectSettings{{ID: "kitchen-timer",
			Name: "Kitchen timer", Settings: []settings.Value{{Name: "colour", Value: "#88c0d0", From: settings.FromProject}}, Problems: problems}}})
	}
	send()
	if got := h.m.projectSettings; len(got) != 1 || got[0].Settings[0].Value != "#88c0d0" || h.m.notice != "" {
		t.Fatalf("kept %+v, notice %q", got, h.m.notice)
	}
	send("settings.json line 3: shell can't be set for one project")
	if want := "Kitchen timer's settings.json line 3: shell can't be set for one project"; h.m.notice != want {
		t.Fatalf("notice %q, want %q", h.m.notice, want)
	}
	h.m.notice = ""
	send("settings.json line 3: shell can't be set for one project")
	if h.m.notice != "" {
		t.Errorf("it's said again: %q", h.m.notice)
	}
	send("settings.json line 3: shell can't be set for one project", "settings.json line 4: a", "settings.json line 5: b")
	if !strings.HasSuffix(h.m.notice, "line 4: a (and 1 more)") {
		t.Errorf("notice %q", h.m.notice)
	}
}
