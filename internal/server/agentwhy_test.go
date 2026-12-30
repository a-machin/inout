package server

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
)

// A password in one of the user's own agents or roles isn't in why a session
// can't be started, the list of roles or the log. What's harmless is said.
func TestWhyASessionCantStartSaysNoPassword(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	srv, _, ids, dir, _ := harnessServer(t, "main")
	config := paths.ConfigDir()
	if !strings.HasPrefix(config, dir) {
		t.Fatalf("the settings folder is %s", config)
	}
	for file, text := range map[string]string{
		"agents/model.json":   `{"name": "Mine", "command": ["sh"], "prompt": ["{prompt}"], "models": [{"id": "-sk-Madeup-12345678", "name": "Big"}]}`,
		"agents/broken.json":  `{"command": ["--token", Madeup-1]}`,
		"agents/program.json": `{"name": "Mine", "command": ["API_TOKEN=Madeup-2 goose"], "prompt": ["{prompt}"]}`,
		"agents/plain.json":   `{"name": "Mine", "command": ["no-such-program"], "prompt": ["{prompt}"]}`,
		"roles/cut.md":        "---\nname: cut\ndescription: Helps.\ninout:\n  plugins: sk-Madeup-12345\n---\nHelp.\n",
		"roles/field.md":      "---\nname: field\nsk-Madeup-12345678: x\n---\nHelp.\n",
		"agents/claude.json":  `{"command": ["claude", Madeup-3]}`,
		"roles/valid.md":      "---\nname: valid\ndescription: \"Uses password: Madeup-4\"\n---\nHelp.\n",
		"roles/plain.md":      "---\nname: plain\ncolours: x\n---\nNever write a password: ask the user.\n",
	} {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(config, file)), 0o700))
		must(t, os.WriteFile(filepath.Join(config, file), []byte(text), 0o600))
	}
	said := map[string]string{}
	call := func(name, op string, args map[string]any) {
		raw, _ := json.Marshal(args)
		by := srv.callsBy[op]
		if by == nil {
			by = func(caller string, _ int, raw json.RawMessage) (any, error) { return srv.calls[op](caller, raw) }
		}
		out, err := by(ids["harness"], 0, raw)
		text, _ := json.Marshal(out)
		said[name] = string(text)
		if err != nil {
			said[name] = err.Error()
		}
	}
	for _, id := range []string{"model", "broken", "program", "plain"} {
		call("agent "+id, "start-session", map[string]any{"role": "builder", "prompt": "Go.", "agent": id})
	}
	for _, id := range []string{"cut", "field", "plain"} {
		call("role "+id, "start-session", map[string]any{"role": id, "prompt": "Go."})
		loadRole(id)
	}
	for _, id := range []string{"model", "broken", "program", "plain"} {
		call("a tab on "+id, "new-tab", map[string]any{"kind": "agent", "agent": id})
	}
	for _, id := range []string{"model", "broken"} {
		call("a project on "+id, "project-create", map[string]any{"name": "Kitchen timer", "shape": "single", "role": "builder", "prompt": "Go.", "agent": id})
	}
	call("agents", "agents-list", nil)
	t.Setenv("PATH", t.TempDir())
	call("a claude tab", "new-tab", map[string]any{"kind": "claude"})
	call("roles", "roles-list", nil)
	said["the log"] = logged.String()
	for what, text := range said {
		if strings.Contains(text, "Madeup") || strings.Contains(text, "sk-M") || strings.Contains(text, "'M'") {
			t.Errorf("%s says one: %s", what, text)
		}
	}
	for what, want := range map[string]string{"agent plain": "no-such-program", "role plain": "colours", "roles": "colours", "agents": "not installed", "a claude tab": "claude.json", "agent model": "not shown, as it looks like", "a project on model": "not shown, as it looks like"} {
		if !strings.Contains(said[what], want) {
			t.Errorf("%s doesn't say %q: %s", what, want, said[what])
		}
	}
}
