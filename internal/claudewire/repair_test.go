package claudewire

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type rig struct {
	home, settings, log string
	env                 func(string) string
}

// newRig is a temp home with a settings file and a fake claude on a temp PATH
// whose `mcp get inout` shows mcpPath (none when empty) and which logs the
// other mcp commands it is given.
func newRig(t *testing.T, settings, mcpPath string) *rig {
	t.Helper()
	home := t.TempDir()
	r := &rig{home: home, settings: filepath.Join(home, "settings.json"), log: filepath.Join(home, "claude.log")}
	if err := os.WriteFile(r.settings, []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "bin")
	os.MkdirAll(bin, 0o755)
	get := "exit 1"
	if mcpPath != "" {
		get = "printf 'inout:\\n  Command: " + mcpPath + "\\n  Args: mcp\\n'; exit 0"
	}
	script := "#!/bin/sh\nif [ \"$2\" = get ]; then " + get + "; fi\necho \"$@\" >> " + r.log + "\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := DefaultSystemDirs
	DefaultSystemDirs = []string{t.TempDir()}
	t.Cleanup(func() { DefaultSystemDirs = old })
	r.env = func(k string) string {
		switch k {
		case "PATH":
			return bin
		case "CLAUDE_SETTINGS_FILE":
			return r.settings
		}
		return ""
	}
	return r
}

func hooksJSON(command string) string {
	var b strings.Builder
	b.WriteString(`{"hooks":{`)
	for i, e := range HookEvents {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"` + e + `":[{"hooks":[{"type":"command","command":` + strconv.Quote(command) + `}]}]`)
	}
	b.WriteString("}}")
	return b.String()
}

func TestRepairPointsMissingHooksAndMCPAtThisInout(t *testing.T) {
	gone := "/nowhere/bin/inout"
	r := newRig(t, hooksJSON(`"`+gone+`" hook`), gone)
	exe := filepath.Join(r.home, "inout")
	moved, err := Repair(exe, r.env, r.home)
	if err != nil || !moved {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	data, _ := os.ReadFile(r.settings)
	if strings.Contains(string(data), gone) || !strings.Contains(string(data), exe) {
		t.Errorf("settings: %s", data)
	}
	log, _ := os.ReadFile(r.log)
	if !strings.Contains(string(log), "mcp add --scope user inout -- "+exe+" mcp") {
		t.Errorf("claude was run with %q", log)
	}
}

func TestRepairLeavesAPathThatExists(t *testing.T) {
	other := filepath.Join(t.TempDir(), "inout")
	os.WriteFile(other, []byte("x"), 0o755)
	settings := hooksJSON(`"` + other + `" hook`)
	r := newRig(t, settings, other)
	moved, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home)
	if err != nil || moved {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	if data, _ := os.ReadFile(r.settings); string(data) != settings {
		t.Errorf("settings changed: %s", data)
	}
	if _, err := os.Stat(r.log); err == nil {
		t.Error("claude was asked to change something")
	}
}

func TestRepairLeavesAMissingMCPServerAndAMissingSettingsFile(t *testing.T) {
	r := newRig(t, "{}", "")
	os.Remove(r.settings)
	moved, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home)
	if err != nil || moved {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	if _, err := os.Stat(r.settings); err == nil {
		t.Error("made a settings file")
	}
}

func TestRepairLeavesABareMCPCommand(t *testing.T) {
	r := newRig(t, "{}", "inout")
	moved, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home)
	if err != nil || moved {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	if _, err := os.Stat(r.log); err == nil {
		t.Error("claude was asked to change something")
	}
}
