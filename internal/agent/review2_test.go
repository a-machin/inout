package agent_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/agent"
)

// A role can be edited while a session that has it is closed. Its model
// follows it only while it's for the agent that's running.
func TestARoleMovedToAnotherAgentKeepsItsModelToItself(t *testing.T) {
	for _, c := range []struct {
		agent    string
		was, now agent.Pick
	}{
		{"claude", agent.Pick{Model: "haiku"}, agent.Pick{Agent: "codex", Model: "gpt-9"}},
		{"codex", agent.Pick{Agent: "codex", Model: "gpt-9"}, agent.Pick{Model: "haiku"}},
		{"codex", agent.Pick{Agent: "codex", Model: "gpt-9"}, agent.Pick{Agent: "claude", Model: "haiku"}},
	} {
		got, err := agent.Shipped().Choose(agent.Levels{Role: c.was})
		if err != nil || got.Agent.ID() != c.agent || got.Model != c.was.Model {
			t.Fatalf("%s on %q, %v", got.Agent.ID(), got.Model, err)
		}
		line := argv(t, got, agent.Launch{Session: "s", Resume: true,
			Role: &agent.Role{Agent: c.now.Agent, Name: "r", Description: "d", Text: "t", Model: c.now.Model}})
		if text := strings.Join(line, " "); strings.Contains(text, "haiku") || strings.Contains(text, "gpt-9") {
			t.Errorf("%s was given %s", c.agent, text)
		}
	}
}

func TestAClaudeOfTheirOwnTakesARolesModel(t *testing.T) {
	l := own(t, map[string]string{"claude": `{"command":["my-claude"],"model":["--model","{model}"]}`})
	c, err := l.Choose(agent.Levels{Role: agent.Pick{Model: "haiku"}})
	if err != nil || c.Model != "haiku" {
		t.Errorf("%q, %v", c.Model, err)
	}
}

func TestASavedChoiceInAnotherShape(t *testing.T) {
	for _, in := range []string{`"claude"`, `{"agent":{"id":"a","file":{"command":["a"]}},"model":{"id":"x"}}`, `{"agentFrom":7}`} {
		var tabs []struct {
			Choice agent.Choice `json:"choice"`
		}
		if err := json.Unmarshal([]byte(`[{"choice":`+in+`},{"choice":{"agent":{"id":"a","file":{"command":["a"]}}}}]`), &tabs); err != nil {
			t.Errorf("%s stopped the rest: %v", in, err)
			continue
		}
		same(t, argv(t, tabs[1].Choice, agent.Launch{}), []string{"a"})
		if _, err := tabs[0].Choice.Command(agent.Launch{}); err == nil || tabs[0].Choice.Agent.IsZero() {
			t.Errorf("%s started, or is no agent: %v", in, err)
		}
		if b, err := json.Marshal(tabs[0].Choice); err != nil || string(b) != in {
			t.Errorf("%s saved as %s, %v", in, b, err)
		}
	}
}

func TestTyposAreNoticed(t *testing.T) {
	for text, want := range map[string]string{
		`{"command":["a"],"tools":["--mcp={tools_command}"]}`: "{tools_command}",
		`{"command":["a"],"tools":["--mcp={toolsCommand}"]}`:  "{toolsArgs}",
		`{"command":["a"],"tools":["{toolsArgs:toml}"]}`:      "{toolsCommand}",
		`{"command":["a"],"role":["--agent","{roleName}"]}`:   "{role}",
		`{"command":["a","{name}"]}`:                          "{name}",
	} {
		if _, _, err := agent.Parse("mine", []byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q in it", text, err, want)
		}
	}
	for text, want := range map[string]string{
		`{"command":["a"],"resmue":null}`:                    "resmue",
		`{"command":["a"],"models":[{"id":"x","nmae":"X"}]}`: "nmae",
	} {
		_, warnings, err := agent.Parse("mine", []byte(text))
		if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0].Error(), want) {
			t.Errorf("%s: warnings %v, %v", text, warnings, err)
		}
	}
	// Warnings come with an error too, and so do the reader's own.
	l := own(t, map[string]string{"mine": `{"name":"A","name":"B","colour":1,"command":[]}`})
	if _, warnings, err := l.Get("mine"); err == nil || len(warnings) != 2 {
		t.Errorf("warnings %v, %v", warnings, err)
	}
}

func TestAnAgentThatCantStartHasNoSources(t *testing.T) {
	var d agent.Definition
	if err := json.Unmarshal([]byte(`{"id":"n","file":{"command":["n"],"state":["signal"],"conversation":"claude","prompt":["{prompt:cbor}"]}}`), &d); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.StateSources(), nil) || d.Conversation() != "" {
		t.Errorf("%q, %q", d.StateSources(), d.Conversation())
	}
}
