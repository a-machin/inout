package roles

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/agent"
)

const codexRole = "---\nname: digger\ndescription: Digs.\nagent: codex\nmodel: some-model\n---\nDig.\n"

func TestRoleNamesItsAgent(t *testing.T) {
	r, err := parse(codexRole)
	if err != nil {
		t.Fatal(err)
	}
	if r.Agent != "codex" || r.Pick() != (agent.Pick{Agent: "codex", Model: "some-model"}) {
		t.Fatalf("agent %q, pick %+v", r.Agent, r.Pick())
	}
}

// A role for another agent keeps its model from Claude, which wouldn't know it.
func TestArgvLeavesOutAnotherAgentsModel(t *testing.T) {
	r, err := parse(codexRole)
	if err != nil {
		t.Fatal(err)
	}
	if argv := strings.Join(claudeArgv(t, r, ""), " "); strings.Contains(argv, "some-model") {
		t.Fatalf("Claude is given Codex's model: %s", argv)
	}
	r.Agent = "claude"
	if argv := strings.Join(claudeArgv(t, r, ""), " "); !strings.Contains(argv, "some-model") {
		t.Fatalf("Claude isn't given its own model: %s", argv)
	}
}

// What an agent is given of a role is what's in its command, and the
// plugins to turn off are only looked for when the agent can turn them off.
func TestForAgent(t *testing.T) {
	asked := 0
	old := InstalledPlugins
	InstalledPlugins = func() []string { asked++; return []string{"keep@x", "drop@x"} }
	defer func() { InstalledPlugins = old }()
	r := Role{Name: "scout", Description: "Finds.", Model: "haiku", Plugins: []string{"keep"}, Prompt: "Look."}

	claude, _, err := agent.Shipped().Get("claude")
	if err != nil {
		t.Fatal(err)
	}
	given := r.ForAgent(claude)
	if !slices.Equal(given.PluginsOff, []string{"drop@x"}) || given.Text != "Look." || given.Model != "haiku" {
		t.Fatalf("Claude's: %+v", given)
	}
	c, err := agent.Shipped().Choose(agent.Levels{Role: r.Pick()})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := c.Command(agent.Launch{Session: "s1", Role: &given})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude", "--agents", `{"scout":{"description":"Finds.","prompt":"Look.","model":"haiku"}}`, "--agent", "scout",
		"--settings", `{"enabledPlugins":{"drop@x":false}}`, "--session-id", "s1"}; !slices.Equal(cmd.Argv, want) {
		t.Fatalf("got %q, want %q", cmd.Argv, want)
	}

	asked = 0
	codex, _, err := agent.Shipped().Get("codex")
	if err != nil {
		t.Fatal(err)
	}
	if given := r.ForAgent(codex); asked != 0 || given.PluginsOff != nil {
		t.Fatalf("Claude's plugins were looked up for Codex: %+v", given)
	}
}

// claudeArgv is InOut's Claude started as r, or resuming session resume when it
// isn't "". The new session's id is left off.
func claudeArgv(t *testing.T, r Role, resume string) []string {
	t.Helper()
	d, _, err := agent.Shipped().Get(agent.Default)
	if err != nil {
		t.Fatal(err)
	}
	given := r.ForAgent(d)
	l := agent.Launch{Session: "new", Role: &given}
	if resume != "" {
		l.Session, l.Resume = resume, true
	}
	cmd, err := agent.Choice{Agent: d}.Command(l)
	if err != nil {
		t.Fatal(err)
	}
	if resume != "" {
		return cmd.Argv
	}
	return cmd.Argv[:len(cmd.Argv)-2]
}
