package claudewire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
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
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then cat " + r.home + "/version 2>/dev/null; exit; fi\nif [ \"$2\" = get ]; then " + get + "; fi\necho \"$@\" >> " + r.log + "\n"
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

// pluginHooksJSON is settings with inout hook at command on each of
// HookEvents and inout plugin-hook at pluginCommand on each of
// PluginHookEvents.
func pluginHooksJSON(command, pluginCommand string) string {
	var b strings.Builder
	b.WriteString(`{"hooks":{`)
	events := append(slices.Clone(HookEvents), "PreToolUse")
	for i, e := range events {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"` + e + `":[`)
		var hs []string
		if slices.Contains(HookEvents, e) {
			hs = append(hs, `{"hooks":[{"type":"command","command":`+strconv.Quote(command)+`}]}`)
		}
		if slices.Contains(PluginHookEvents, e) {
			hs = append(hs, `{"hooks":[{"type":"command","command":`+strconv.Quote(pluginCommand)+`}]}`)
		}
		b.WriteString(strings.Join(hs, ",") + "]")
	}
	b.WriteString("}}")
	return b.String()
}

// commandsIn is every hook command in the settings at path, by event.
func commandsIn(t *testing.T, path string) map[string][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	out := map[string][]string{}
	for e, groups := range s.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				out[e] = append(out[e], h.Command)
			}
		}
	}
	return out
}

// A plugin-hook left at an InOut that has gone is re-pointed too, even when
// inout hook itself is fine.
func TestRepairPointsAMissingPluginHookAtThisInout(t *testing.T) {
	other := filepath.Join(t.TempDir(), "inout")
	os.WriteFile(other, []byte("x"), 0o755)
	gone := "/nowhere/bin/inout"
	r := newRig(t, pluginHooksJSON(`"`+other+`" hook`, `"`+gone+`" plugin-hook`), "")
	exe := filepath.Join(r.home, "inout")
	moved, err := Repair(exe, r.env, r.home)
	if err != nil || !moved {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	cmds := commandsIn(t, r.settings)
	for _, e := range PluginHookEvents {
		if !slices.Contains(cmds[e], `"`+exe+`" plugin-hook`) {
			t.Errorf("%s runs %q", e, cmds[e])
		}
	}
	for e, cs := range cmds {
		for _, c := range cs {
			if strings.Contains(c, gone) {
				t.Errorf("%s still runs %q", e, c)
			}
		}
	}
}

// Settings from before plugin-hook (inout hook only) get plugin-hook beside
// it, at the same inout, so A needn't run install-claude again.
func TestRepairAddsPluginHookBesideInoutHook(t *testing.T) {
	other := filepath.Join(t.TempDir(), "inout")
	os.WriteFile(other, []byte("x"), 0o755)
	r := newRig(t, hooksJSON(`"`+other+`" hook`), "")
	if _, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home); err != nil {
		t.Fatal(err)
	}
	cmds := commandsIn(t, r.settings)
	for _, e := range PluginHookEvents {
		if !slices.Contains(cmds[e], `"`+other+`" plugin-hook`) {
			t.Errorf("%s runs %q, want plugin-hook at %s", e, cmds[e], other)
		}
	}
	for _, e := range HookEvents {
		if !slices.Contains(cmds[e], `"`+other+`" hook`) {
			t.Errorf("%s lost inout hook: %q", e, cmds[e])
		}
	}
	// Once added, a second repair changes nothing.
	before, _ := os.ReadFile(r.settings)
	if _, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(r.settings); string(after) != string(before) {
		t.Errorf("second repair changed\n%s\nto\n%s", before, after)
	}
}

// Without inout hook (InOut was never installed, or was uninstalled),
// plugin-hook isn't added.
func TestRepairAddsNoPluginHookWithoutInoutHook(t *testing.T) {
	settings := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"\"/x/floatterm\""}]}]}}`
	r := newRig(t, settings, "")
	if _, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(r.settings); string(data) != settings {
		t.Errorf("settings changed: %s", data)
	}
}

func TestRepairLeavesAPathThatExists(t *testing.T) {
	other := filepath.Join(t.TempDir(), "inout")
	os.WriteFile(other, []byte("x"), 0o755)
	settings := pluginHooksJSON(`"`+other+`" hook`, `"`+other+`" plugin-hook`)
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

// Settings from before inout hook was on PreToolUse get it there, at the
// same inout as the existing hooks, and it isn't reported as a move.
func TestRepairAddsMissingHookEvents(t *testing.T) {
	other := filepath.Join(t.TempDir(), "inout")
	os.WriteFile(other, []byte("x"), 0o755)
	var old []string
	for _, e := range HookEvents {
		if e != "PreToolUse" {
			old = append(old, e)
		}
	}
	var b strings.Builder
	b.WriteString(`{"hooks":{`)
	for _, e := range old {
		b.WriteString(`"` + e + `":[{"hooks":[{"type":"command","command":` + strconv.Quote(`"`+other+`" hook`) + `}]}],`)
	}
	b.WriteString(`"PreToolUse":[{"hooks":[{"type":"command","command":` + strconv.Quote(`"`+other+`" plugin-hook`) + `}]}],`)
	s := strings.TrimSuffix(b.String(), ",") + "}}"
	r := newRig(t, s, "")
	moved, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home)
	if err != nil || moved {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	cmds := commandsIn(t, r.settings)
	if !slices.Contains(cmds["PreToolUse"], `"`+other+`" hook`) || !slices.Contains(cmds["PreToolUse"], `"`+other+`" plugin-hook`) {
		t.Errorf("PreToolUse runs %q", cmds["PreToolUse"])
	}
	before, _ := os.ReadFile(r.settings)
	if _, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(r.settings); string(after) != string(before) {
		t.Errorf("second repair changed\n%s\nto\n%s", before, after)
	}
}

// Settings from before the hooks that say a turn stopped get them once Claude
// Code is new enough to know them, and not before.
func TestRepairAddsStopHooksOnceClaudeKnowsThem(t *testing.T) {
	other := filepath.Join(t.TempDir(), "inout")
	os.WriteFile(other, []byte("x"), 0o755)
	r := newRig(t, hooksJSON(`"`+other+`" hook`), "")
	for _, c := range []struct {
		version string
		want    bool
	}{{"", false}, {"what", false}, {"2.1.334 (Claude Code)", false}, {"2.0.400 (Claude Code)", false}, {"2.1.335 (Claude Code)", true}, {"3.0.0 (Claude Code)", true}} {
		os.WriteFile(r.settings, []byte(hooksJSON(`"`+other+`" hook`)), 0o644)
		os.WriteFile(filepath.Join(r.home, "version"), []byte(c.version), 0o644)
		moved, err := Repair(filepath.Join(r.home, "inout"), r.env, r.home)
		if err != nil || moved {
			t.Fatalf("%q: moved %v, err %v", c.version, moved, err)
		}
		cmds := commandsIn(t, r.settings)
		for _, e := range StopHookEvents {
			if got := slices.Contains(cmds[e], `"`+other+`" hook`); got != c.want {
				t.Errorf("%q: %s has the hook: %v", c.version, e, got)
			}
		}
	}
}

// Settings saved by someone else while claude is asked its version aren't
// written over: the next start adds the hooks.
func TestRepairLeavesSettingsChangedMeanwhile(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "inout")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settings, []byte(hooksJSON(`"`+exe+`" hook`)), 0o600); err != nil {
		t.Fatal(err)
	}
	const theirs = `{"theirs":true}`
	if _, err := repairHooks(exe, settings, func() bool {
		if err := os.WriteFile(settings, []byte(theirs), 0o600); err != nil {
			t.Error(err)
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(settings); string(b) != theirs {
		t.Fatalf("their change was written over: %s", b)
	}
}

// Moving the hooks moves the stop hooks already there, even when claude
// doesn't answer its version.
func TestRepairMovesStopHooksWithoutAVersion(t *testing.T) {
	gone, exe := "/nowhere/bin/inout", filepath.Join(t.TempDir(), "inout")
	settings := filepath.Join(t.TempDir(), "settings.json")
	if _, err := UpdateSettings(settings, `"`+gone+`" hook`, false, true); err != nil {
		t.Fatal(err)
	}
	if moved, err := repairHooks(exe, settings, func() bool { return false }); err != nil || !moved {
		t.Fatalf("moved %v, %v", moved, err)
	}
	if b, _ := os.ReadFile(settings); strings.Contains(string(b), gone) || !strings.Contains(string(b), "StopFailure") {
		t.Fatalf("settings: %s", b)
	}
}

// An older InOut's uninstall doesn't know the newest hook, so it leaves it. That
// one alone doesn't mean the user has InOut's hooks: it goes, and none come back.
func TestRepairTakesAwayAHookAnOlderUninstallLeft(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	for _, at := range []string{"/no/such/inout", "/bin/inout"} {
		os.WriteFile(settings, []byte(`{"hooks": {"PostToolUseFailure": [
			{"matcher": "Bash", "hooks": [{"type": "command", "command": "mine"}]},
			{"hooks": [{"type": "command", "command": "\"`+at+`\" hook"}]}]}}`), 0o600)
		if moved, err := repairHooks("/new/inout", settings, func() bool { return true }); moved || err != nil {
			t.Fatal(moved, err)
		}
		b, _ := os.ReadFile(settings)
		if strings.Contains(string(b), "inout") || !strings.Contains(string(b), `"mine"`) || !strings.Contains(string(b), `"Bash"`) {
			t.Errorf("the settings are now\n%s", b)
		}
	}
}

// The user's own PostToolUseFailure hooks stay as they are, before InOut's,
// and one in a shape InOut doesn't know stops nothing else.
func TestTheUsersOwnFailureHooksStay(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte(`{"hooks": {"PostToolUseFailure": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "one"}, {"type": "command", "command": "two"}]}]}}`), 0o600)
	if _, err := UpdateSettings(settings, `"/new/inout" hook`, false, true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(settings)
	s := string(b)
	if one, two, own := strings.Index(s, `"one"`), strings.Index(s, `"two"`), strings.Index(s[strings.Index(s, "PostToolUseFailure"):], "/new/inout"); one < 0 || two < one || own < 0 {
		t.Errorf("the settings are now\n%s", s)
	}
	if _, err := UpdateSettings(settings, `"/new/inout" hook`, true, true); err != nil {
		t.Fatal(err)
	}
	if b, _ = os.ReadFile(settings); strings.Contains(string(b), "inout") || !strings.Contains(string(b), `"two"`) {
		t.Errorf("after an uninstall they are\n%s", b)
	}
	os.WriteFile(settings, []byte(`{"hooks": {"PostToolUseFailure": "odd"}}`), 0o600)
	lines, err := UpdateSettings(settings, `"/new/inout" hook`, false, true)
	if b, _ = os.ReadFile(settings); err != nil || len(lines) == 0 || !strings.Contains(string(b), `"odd"`) || !strings.Contains(string(b), "SessionStart") {
		t.Errorf("%v, and the settings are now\n%s", err, b)
	}
}
