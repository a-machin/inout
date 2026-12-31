package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
)

// hookPlugin is a plugin installed for a test: its manifest's hooks and the
// shell scripts they run, by file name.
type hookPlugin struct {
	id      string
	hooks   string // [[claudeHooks]] tables
	scripts map[string]string
	off     bool
	noGrant bool
}

// installHookPlugins writes the plugins into a temporary InOut state and
// config folder, in the order given, and points the paths at them.
func installHookPlugins(t *testing.T, plugins ...hookPlugin) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("INOUT_CONFIG_DIR", filepath.Join(root, "config"))
	t.Setenv("INOUT_STATE_DIR", filepath.Join(root, "state"))
	var reg plugin.Registry
	for _, p := range plugins {
		dir := paths.PluginDir(p.id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := "schema = 1\nid = \"" + p.id + "\"\nname = \"" + p.id + "\"\nversion = \"0.1.0\"\napi = 1\npermissions = [\"claude.hooks\"]\n[run]\ncommand = [\"true\"]\n" + p.hooks
		if err := os.WriteFile(filepath.Join(dir, plugin.ManifestFile), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		for name, body := range p.scripts {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		granted := []string{"claude.hooks"}
		if p.noGrant {
			granted = nil
		}
		reg.Put(p.id, plugin.Installed{Source: dir, Granted: granted, Enabled: !p.off})
	}
	if err := os.MkdirAll(paths.ConfigDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}
}

var hookTab = map[string]string{"INOUT_TAB_ID": "7"}

const (
	askEvent  = `{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"AskUserQuestion","tool_input":{}}`
	bashEvent = `{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Bash","tool_input":{}}`
	stopEvent = `{"hook_event_name":"Stop","session_id":"s1"}`
)

func runPluginHook(t *testing.T, event string, env map[string]string) string {
	t.Helper()
	var out bytes.Buffer
	if code := PluginHook(strings.NewReader(event), &out, envOf(env)); code != 0 {
		t.Fatalf("exit %d", code)
	}
	return out.String()
}

// hookOutput is what plugin-hook prints, as far as the tests read it.
type hookOutput struct {
	HookSpecificOutput struct {
		HookEventName            string `json:"hookEventName"`
		AdditionalContext        string `json:"additionalContext"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func parseHookOutput(t *testing.T, out string) hookOutput {
	t.Helper()
	var h hookOutput
	if err := json.Unmarshal([]byte(out), &h); err != nil {
		t.Fatalf("output %q isn't JSON: %v", out, err)
	}
	return h
}

// ranMarker is a script line that records it ran, in the file named.
func ranMarker(file string) string { return "echo ran >> '" + file + "'\n" }

func TestPluginHookOutsideInOut(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	for name, env := range map[string]map[string]string{
		"no tab id":     {},
		"floatterm tab": {"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"},
	} {
		t.Run(name, func(t *testing.T) {
			installHookPlugins(t, hookPlugin{id: "one", hooks: "[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"./h.sh\"]\n",
				scripts: map[string]string{"h.sh": ranMarker(marker)}})
			if out := runPluginHook(t, stopEvent, env); out != "" {
				t.Errorf("printed %q", out)
			}
			if _, err := os.Stat(marker); err == nil {
				t.Error("a hook ran")
			}
		})
	}
}

func TestPluginHookNobodyWantsTheEvent(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	installHookPlugins(t,
		hookPlugin{id: "one", hooks: "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n",
			scripts: map[string]string{"h.sh": ranMarker(marker)}},
		hookPlugin{id: "two", scripts: map[string]string{}})
	if out := runPluginHook(t, stopEvent, hookTab); out != "" {
		t.Errorf("printed %q", out)
	}
	// No plugins.json at all is the same.
	os.Remove(paths.PluginsFile())
	if out := runPluginHook(t, stopEvent, hookTab); out != "" {
		t.Errorf("printed %q with nothing installed", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook ran")
	}
}

func TestPluginHookMatcher(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	installHookPlugins(t, hookPlugin{id: "one",
		hooks: "[[claudeHooks]]\nevent = \"PreToolUse\"\nmatcher = \"AskUserQuestion\"\ncommand = [\"./h.sh\"]\n",
		scripts: map[string]string{"h.sh": ranMarker(marker) +
			`echo '{"hookSpecificOutput":{"additionalContext":"asked"}}'` + "\n"}})

	if out := runPluginHook(t, bashEvent, hookTab); out != "" {
		t.Errorf("Bash printed %q", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the hook ran for Bash")
	}
	h := parseHookOutput(t, runPluginHook(t, askEvent, hookTab))
	if h.HookSpecificOutput.HookEventName != "PreToolUse" || h.HookSpecificOutput.AdditionalContext != "asked" {
		t.Errorf("output %+v", h)
	}
}

func TestPluginHookNoMatcherRunsForEveryTool(t *testing.T) {
	installHookPlugins(t, hookPlugin{id: "one",
		hooks:   "[[claudeHooks]]\nevent = \"PreToolUse\"\ncommand = [\"./h.sh\"]\n",
		scripts: map[string]string{"h.sh": `echo '{"hookSpecificOutput":{"additionalContext":"any"}}'` + "\n"}})
	for _, ev := range []string{askEvent, bashEvent} {
		if h := parseHookOutput(t, runPluginHook(t, ev, hookTab)); h.HookSpecificOutput.AdditionalContext != "any" {
			t.Errorf("%s: output %+v", ev, h)
		}
	}
}

func TestPluginHookEnvironmentAndInput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "seen")
	installHookPlugins(t, hookPlugin{id: "one",
		hooks:   "[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"./h.sh\"]\n",
		scripts: map[string]string{"h.sh": "{ echo \"$INOUT_PLUGIN_ID|$INOUT_PLUGIN_DIR|$INOUT_PLUGIN_DATA|$INOUT_TAB_ID|$(pwd -P)\"; cat; } > '" + file + "'\n"}})
	runPluginHook(t, stopEvent, hookTab)
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(paths.PluginDir("one"))
	lines := strings.SplitN(string(got), "\n", 2)
	want := "one|" + paths.PluginDir("one") + "|" + paths.PluginData("one") + "|7|" + dir
	if lines[0] != want {
		t.Errorf("environment and folder %q, want %q", lines[0], want)
	}
	if !strings.Contains(lines[1], `"hook_event_name":"Stop"`) {
		t.Errorf("stdin was %q", lines[1])
	}
}

func TestPluginHookMergesContextInInstallOrder(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n"
	say := func(text string, delay string) map[string]string {
		return map[string]string{"h.sh": delay + `echo '{"hookSpecificOutput":{"additionalContext":"` + text + `"}}'` + "\n"}
	}
	// The first plugin is the slower one, and still comes first.
	installHookPlugins(t,
		hookPlugin{id: "alpha", hooks: hook, scripts: say("from alpha", "sleep 0.3\n")},
		hookPlugin{id: "beta", hooks: hook, scripts: say("from beta", "")})
	start := time.Now()
	h := parseHookOutput(t, runPluginHook(t, `{"hook_event_name":"SessionStart","source":"startup"}`, hookTab))
	if got := h.HookSpecificOutput.AdditionalContext; got != "from alpha\n\nfrom beta" {
		t.Errorf("context %q", got)
	}
	if h.HookSpecificOutput.HookEventName != "SessionStart" {
		t.Errorf("event name %q", h.HookSpecificOutput.HookEventName)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("slow")
	}
}

func TestPluginHookFirstDenyWins(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"PreToolUse\"\ncommand = [\"./h.sh\"]\n"
	out := func(body string) map[string]string {
		return map[string]string{"h.sh": "echo '" + body + "'\n"}
	}
	installHookPlugins(t,
		hookPlugin{id: "one", hooks: hook, scripts: out(`{"hookSpecificOutput":{"additionalContext":"note one"}}`)},
		hookPlugin{id: "two", hooks: hook, scripts: out(`{"hookSpecificOutput":{"permissionDecision":"deny","permissionDecisionReason":"two says no"}}`)},
		hookPlugin{id: "three", hooks: hook, scripts: out(`{"hookSpecificOutput":{"permissionDecision":"deny","permissionDecisionReason":"three says no","additionalContext":"note three"}}`)})
	h := parseHookOutput(t, runPluginHook(t, bashEvent, hookTab)).HookSpecificOutput
	if h.PermissionDecision != "deny" || h.PermissionDecisionReason != "two says no" {
		t.Errorf("decision %q %q", h.PermissionDecision, h.PermissionDecisionReason)
	}
	if h.AdditionalContext != "note one\n\nnote three" {
		t.Errorf("context %q", h.AdditionalContext)
	}
}

func TestPluginHookFirstBlockWins(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"./h.sh\"]\n"
	out := func(body string) map[string]string {
		return map[string]string{"h.sh": "echo '" + body + "'\n"}
	}
	installHookPlugins(t,
		hookPlugin{id: "one", hooks: hook, scripts: out(`{}`)},
		hookPlugin{id: "two", hooks: hook, scripts: out(`{"decision":"block","reason":"answer d4 first"}`)},
		hookPlugin{id: "three", hooks: hook, scripts: out(`{"decision":"block","reason":"answer d9 first"}`)})
	was := call
	t.Cleanup(func() { call = was })
	var said []string
	call = func(_ context.Context, op, tab string, _, _ any) error { said = append(said, op+" "+tab); return nil }
	h := parseHookOutput(t, runPluginHook(t, stopEvent, hookTab))
	if h.Decision != "block" || h.Reason != "answer d4 first" {
		t.Errorf("output %+v", h)
	}
	if !slices.Equal(said, []string{"goes-on " + hookTab["INOUT_TAB_ID"]}) { // so nobody is told it has finished
		t.Errorf("the server is told %q", said)
	}
}

// A reply that asks the user something waits on the plugins' hooks, so the
// server is told how they took it, whichever way.
func TestPluginHookSaysHowAQuestionWasTaken(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"./h.sh\"]\n"
	ask := `{"hook_event_name":"Stop","session_id":"s1","last_assistant_message":"Which port?"}`
	for body, kept := range map[string]bool{`{}`: false, `{"decision":"block","reason":"use the pane"}`: true} {
		installHookPlugins(t, hookPlugin{id: "one", hooks: hook, scripts: map[string]string{"h.sh": "echo '" + body + "'\n"}})
		was := call
		t.Cleanup(func() { call = was })
		var said []map[string]any
		goesOn, took := false, error(nil)
		call = func(ctx context.Context, op, _ string, args, _ any) error {
			if op == "stop-took" {
				said = append(said, args.(map[string]any))
				time.Sleep(forumWait + 50*time.Millisecond) // the server is slow
			}
			goesOn = goesOn || op == "goes-on"
			took = cmp.Or(took, ctx.Err())
			return ctx.Err()
		}
		runPluginHook(t, ask, hookTab)
		if len(said) != 1 || said[0]["kept"] != kept || said[0]["key"] == "" {
			t.Errorf("with %s the server is told %v", body, said)
		}
		if goesOn != kept || took != nil {
			t.Errorf("with %s it's told Claude goes on: %v, and the first call ended with %v", body, goesOn, took)
		}
	}
}

func TestPluginHookKillsAPluginOverItsTimeout(t *testing.T) {
	hook := func(extra string) string {
		return "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n" + extra
	}
	marker := filepath.Join(t.TempDir(), "finished")
	installHookPlugins(t,
		hookPlugin{id: "slow", hooks: hook("timeout = 1\n"), scripts: map[string]string{"h.sh": "(sleep 3; echo ran >> '" + marker + "') &\nwait\n" +
			`echo '{"hookSpecificOutput":{"additionalContext":"too late"}}'` + "\n"}},
		hookPlugin{id: "quick", hooks: hook(""), scripts: map[string]string{"h.sh": `echo '{"hookSpecificOutput":{"additionalContext":"on time"}}'` + "\n"}})
	start := time.Now()
	h := parseHookOutput(t, runPluginHook(t, `{"hook_event_name":"SessionStart"}`, hookTab))
	if took := time.Since(start); took > 2500*time.Millisecond {
		t.Errorf("took %v, the slow hook wasn't killed at its 1 s", took)
	}
	if h.HookSpecificOutput.AdditionalContext != "on time" {
		t.Errorf("context %q", h.HookSpecificOutput.AdditionalContext)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the killed hook carried on to its end")
	}
}

func TestPluginHookDropsOutputThatIsNotOneJSONObject(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n"
	for name, body := range map[string]string{
		"text":       "echo hello there",
		"truncated":  `echo '{"hookSpecificOutput":{"additionalContext":"x"'`,
		"an array":   `echo '["a"]'`,
		"two":        `echo '{"decision":"block","reason":"r"}{"decision":"block","reason":"r"}'`,
		"nothing":    "true",
		"stderr":     "echo oops >&2; exit 3",
		"json null":  "echo null",
		"json value": `echo '"a string"'`,
	} {
		t.Run(name, func(t *testing.T) {
			installHookPlugins(t, hookPlugin{id: "one", hooks: hook, scripts: map[string]string{"h.sh": body + "\n"}})
			if out := runPluginHook(t, `{"hook_event_name":"SessionStart"}`, hookTab); out != "" {
				t.Errorf("printed %q", out)
			}
		})
	}
}

func TestPluginHookGarbageDoesntHideTheOthers(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n"
	installHookPlugins(t,
		hookPlugin{id: "bad", hooks: hook, scripts: map[string]string{"h.sh": "echo not json\n"}},
		hookPlugin{id: "good", hooks: hook, scripts: map[string]string{"h.sh": `echo '{"hookSpecificOutput":{"additionalContext":"fine"}}'` + "\n"}})
	h := parseHookOutput(t, runPluginHook(t, `{"hook_event_name":"SessionStart"}`, hookTab))
	if h.HookSpecificOutput.AdditionalContext != "fine" {
		t.Errorf("context %q", h.HookSpecificOutput.AdditionalContext)
	}
}

func TestPluginHookSkipsPluginsThatAreOffOrNotGranted(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	hook := "[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"./h.sh\"]\n"
	scripts := map[string]string{"h.sh": ranMarker(marker) + `echo '{"decision":"block","reason":"r"}'` + "\n"}
	installHookPlugins(t,
		hookPlugin{id: "off", hooks: hook, scripts: scripts, off: true},
		hookPlugin{id: "ungranted", hooks: hook, scripts: scripts, noGrant: true})
	if out := runPluginHook(t, stopEvent, hookTab); out != "" {
		t.Errorf("printed %q", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook ran")
	}
}

func TestPluginHookKeepsOutputToTheEvent(t *testing.T) {
	// A Stop takes a block and no context; a SessionStart takes context and
	// no block. What an event can't use is left out so Claude Code isn't
	// handed fields it ignores or rejects.
	body := `echo '{"decision":"block","reason":"r","hookSpecificOutput":{"additionalContext":"c"}}'` + "\n"
	installHookPlugins(t, hookPlugin{id: "one",
		hooks:   "[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"./h.sh\"]\n[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n",
		scripts: map[string]string{"h.sh": body}})
	if got := runPluginHook(t, stopEvent, hookTab); strings.Contains(got, "hookSpecificOutput") || !strings.Contains(got, `"decision":"block"`) {
		t.Errorf("Stop printed %q", got)
	}
	if got := runPluginHook(t, `{"hook_event_name":"SessionStart"}`, hookTab); strings.Contains(got, "decision") || !strings.Contains(got, `"additionalContext":"c"`) {
		t.Errorf("SessionStart printed %q", got)
	}
}

func TestPluginHookSkipsPluginsTheServerWouldRefuse(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	hook := "[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"./h.sh\"]\n"
	scripts := map[string]string{"h.sh": ranMarker(marker) + `echo '{"decision":"block","reason":"r"}'` + "\n"}
	// The manifest declares tabs.input, which the registry never granted.
	installHookPlugins(t, hookPlugin{id: "greedy", hooks: hook, scripts: scripts})
	path := filepath.Join(paths.PluginDir("greedy"), plugin.ManifestFile)
	data, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(data), `permissions = ["claude.hooks"]`, `permissions = ["claude.hooks", "tabs.input"]`, 1)), 0o644)
	if out := runPluginHook(t, stopEvent, hookTab); out != "" {
		t.Errorf("ungranted permission: printed %q", out)
	}
	// An API level above what this InOut speaks.
	installHookPlugins(t, hookPlugin{id: "future", hooks: hook, scripts: scripts})
	path = filepath.Join(paths.PluginDir("future"), plugin.ManifestFile)
	data, _ = os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(data), "api = 1", "api = 99", 1)), 0o644)
	if out := runPluginHook(t, stopEvent, hookTab); out != "" {
		t.Errorf("api 99: printed %q", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a refused plugin's hook ran")
	}
}

// A command that leaves a child holding its stdout still has its output
// used, and the child is killed.
func TestPluginHookKeepsOutputWhenAChildHoldsStdout(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-ran")
	installHookPlugins(t, hookPlugin{id: "one",
		hooks: "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n",
		scripts: map[string]string{"h.sh": "(sleep 2; echo ran >> '" + marker + "') &\n" +
			`echo '{"hookSpecificOutput":{"additionalContext":"kept"}}'` + "\n"}})
	h := parseHookOutput(t, runPluginHook(t, `{"hook_event_name":"SessionStart"}`, hookTab))
	if h.HookSpecificOutput.AdditionalContext != "kept" {
		t.Errorf("context %q", h.HookSpecificOutput.AdditionalContext)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the background child outlived the hook")
	}
}

// A hook whose command can't start doesn't stop the others or the exit status.
func TestPluginHookSurvivesACommandThatWontStart(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./missing.sh\"]\n"
	installHookPlugins(t,
		hookPlugin{id: "broken", hooks: hook, scripts: map[string]string{}},
		hookPlugin{id: "good", hooks: "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n",
			scripts: map[string]string{"h.sh": `echo '{"hookSpecificOutput":{"additionalContext":"still here"}}'` + "\n"}})
	h := parseHookOutput(t, runPluginHook(t, `{"hook_event_name":"SessionStart"}`, hookTab))
	if h.HookSpecificOutput.AdditionalContext != "still here" {
		t.Errorf("context %q", h.HookSpecificOutput.AdditionalContext)
	}
}

// A built-in's hooks run as any plugin's do, first, unless it's turned off. One that
// was installed before it was built in is never run beside it.
func TestPluginHookRunsABuiltIns(t *testing.T) {
	hook := "[[claudeHooks]]\nevent = \"SessionStart\"\ncommand = [\"./h.sh\"]\n"
	say := map[string]string{"h.sh": `echo '{"hookSpecificOutput":{"additionalContext":"installed"}}'` + "\n"}
	plugin.RegisterBuiltin(plugin.Builtin{ID: "pane", Manifest: []byte(`schema = 1
id = "pane"
name = "Pane"
version = "0.1.0"
api = 1
permissions = ["claude.hooks"]
[[claudeHooks]]
event = "SessionStart"
command = ["hook"]
`)})
	t.Cleanup(func() { plugin.ForgetBuiltin("pane") })
	bin := filepath.Join(t.TempDir(), "inout")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '{\"hookSpecificOutput\":{\"additionalContext\":\"'\"$*\"' for '\"$INOUT_PLUGIN_ID\"'\"}}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_BIN", bin)
	other := hookPlugin{id: "alpha", hooks: hook, scripts: say}
	for _, c := range []struct {
		name    string
		plugins []hookPlugin
		want    string
	}{
		{"a new install", nil, "builtin pane hook for pane"},
		{"beside another", []hookPlugin{other}, "builtin pane hook for pane\n\ninstalled"},
		{"installed before", []hookPlugin{{id: "pane", hooks: hook, scripts: say}}, "builtin pane hook for pane"},
		{"turned off", []hookPlugin{{id: "pane", hooks: hook, scripts: say, off: true}, other}, "installed"},
	} {
		installHookPlugins(t, c.plugins...)
		h := parseHookOutput(t, runPluginHook(t, `{"hook_event_name":"SessionStart","source":"startup"}`, hookTab))
		if got := h.HookSpecificOutput.AdditionalContext; got != c.want {
			t.Errorf("%s: context %q, want %q", c.name, got, c.want)
		}
	}
}
