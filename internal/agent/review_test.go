package agent_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/agent"
)

// A model written for the role's own agent never reaches the one the
// session chose.
func TestARolesModelStaysWithItsAgent(t *testing.T) {
	for _, role := range []agent.Pick{{Model: "haiku"}, {Agent: "claude", Model: "haiku"}} {
		c, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Agent: "codex"}, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		if c.RoleModel || c.Model != "" {
			t.Errorf("%+v: chose %q, role model %v", role, c.Model, c.RoleModel)
		}
		if got := argv(t, c, agent.Launch{Role: &agent.Role{Name: "scout", Text: "t", Model: "haiku"}}); slices.Contains(got, "haiku") {
			t.Errorf("%+v: %q", role, got)
		}
	}
}

func TestNearestOfTwoAgents(t *testing.T) {
	c, err := agent.Shipped().Choose(agent.Levels{Project: agent.Pick{Agent: "codex"}, Global: agent.Pick{Agent: "claude", Model: "opus"}})
	if err != nil || c.Agent.ID() != "codex" || c.Model != "" {
		t.Errorf("%s on %q, %v", c.Agent.ID(), c.Model, err)
	}
}

func TestARoleCanAskForNoModel(t *testing.T) {
	c, err := agent.Shipped().Choose(agent.Levels{Role: agent.Pick{NoModel: true}, Global: agent.Pick{Model: "opus"}})
	if err != nil || c.Model != "" || c.ModelFrom != agent.FromRole {
		t.Errorf("%q from %q, %v", c.Model, c.ModelFrom, err)
	}
}

// Inside --agents a model can't be read as an option, and Claude starts with
// it today.
func TestAnOddModelInARoleStillStarts(t *testing.T) {
	c, err := agent.Shipped().Choose(agent.Levels{Role: agent.Pick{Model: "opus\n"}})
	if err != nil {
		t.Fatal(err)
	}
	got := argv(t, c, agent.Launch{Session: "s", Role: &agent.Role{Name: "r", Description: "d", Text: "t", Model: "opus\n"}})
	if got[2] != `{"r":{"description":"d","prompt":"t","model":"opus\n"}}` {
		t.Errorf("%q", got)
	}
	c = agent.Choice{Agent: get(t, "codex"), RoleModel: true}
	if _, err := c.Command(agent.Launch{Role: &agent.Role{Name: "r", Text: "t", Model: "-x"}}); err == nil {
		t.Error("Codex was given -x as its model")
	}
}

func TestAPluginsArgumentsComeAfterTheModel(t *testing.T) {
	c := claude(t)
	c.Model, c.ModelFrom = "opus", agent.FromSession
	same(t, argv(t, c, agent.Launch{Session: "s", Extra: []string{"--x"}, Name: "n"}),
		[]string{"claude", "--session-id", "s", "--model", "opus", "--x", "--name=n"})
}

func TestAnOptionBeforeAMessageDoesntMakeItSafe(t *testing.T) {
	c := agent.Choice{Agent: parse(t, `{"command":["a"],"prompt":["--message","{prompt}"]}`)}
	same(t, argv(t, c, agent.Launch{Prompt: "-x"}), []string{"a", "--message", " -x"})
}

func TestANulIsRefused(t *testing.T) {
	if _, err := claude(t).Command(agent.Launch{Session: "a\x00b"}); err == nil {
		t.Error("it was taken")
	}
}

func TestFoldersAreLeftOutOnce(t *testing.T) {
	got, err := agent.Choice{Agent: parse(t, `{"command":["a"]}`)}.Command(agent.Launch{Folders: []string{"/a", "/b"}})
	if err != nil || !slices.Equal(got.LeftOut, []agent.Ability{agent.Folders}) {
		t.Errorf("%q, %v", got.LeftOut, err)
	}
}

func TestWhatAFileCanHold(t *testing.T) {
	// The command has no values to put in, so shell and awk text is left be.
	d := parse(t, `{"command":["sh","-c","exec foo ${ARGS}","{print}"],"tools":["--allow-tool","inout"]}`)
	same(t, argv(t, agent.Choice{Agent: d}, agent.Launch{Tools: []string{"inout", "mcp"}}),
		[]string{"sh", "-c", "exec foo ${ARGS}", "{print}", "--allow-tool", "inout"})

	d = parse(t, `{"command":["a"],"role":["--as","{role:claude-agents}"]}`)
	if !d.Can(agent.Roles) {
		t.Error("an agent with only role can't take one")
	}
	d = parse(t, `{"command":["a"],"prompt":["--","{prompt}"]}`)
	if !d.Can(agent.Instructions) {
		t.Error("instructions go in the first message, so it can take them")
	}

	if d, _, err := agent.Parse("mine", []byte(`{"command":["a",null]}`)); err == nil || !d.IsZero() {
		t.Errorf("null in a list: %v, and gave %q", err, d.ID())
	}
	if _, warnings, _ := agent.Parse("mine", []byte(`{"command":["a"],"state":["x","y"]}`)); len(warnings) != 2 {
		t.Errorf("warnings %v", warnings)
	}
}

func TestALibraryLeftUnsetHasTheShippedOnes(t *testing.T) {
	if c, err := (agent.Library{}).Choose(agent.Levels{}); err != nil || c.Agent.ID() != "claude" {
		t.Errorf("%v", err)
	}
}

// Whatever shape it's in, a saved agent loads, does nothing and is saved
// again as it was.
func TestASavedAgentInAnotherShape(t *testing.T) {
	for _, in := range []string{`"claude"`, `{"id":7,"file":{}}`, `{"file":{"command":["a"]}}`, `[1]`, `{"id":"a"}`} {
		var c agent.Choice
		if err := json.Unmarshal([]byte(`{"agent":`+in+`}`), &c); err != nil {
			t.Errorf("%s stopped the rest: %v", in, err)
			continue
		}
		if _, err := c.Command(agent.Launch{}); err == nil || c.Agent.IsZero() || c.Agent.Can(agent.State) || c.Agent.Name() == "" {
			t.Errorf("%s: %v, named %q", in, err, c.Agent.Name())
		}
		if b, err := json.Marshal(c); err != nil || !strings.Contains(string(b), in) {
			t.Errorf("%s saved as %s, %v", in, b, err)
		}
	}
	// One field it can't use is enough for a no to everything.
	var c agent.Choice
	_ = json.Unmarshal([]byte(`{"agent":{"id":"n","file":{"command":["n"],"state":["signal"],"prompt":["{prompt:cbor}"]}}}`), &c)
	if c.Agent.Can(agent.State) {
		t.Error("an agent that can't start can say its state")
	}
}
