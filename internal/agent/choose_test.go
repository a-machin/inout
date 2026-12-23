package agent_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/agent"
)

var order = []agent.Level{agent.FromSession, agent.FromRole, agent.FromProject, agent.FromHome, agent.FromGlobal}

// Every combination of levels with an agent, a model and neither.
func TestChooseAtEveryLevel(t *testing.T) {
	const each = 1 << 5
	for agents := range each {
		for models := range each {
			var picks [5]agent.Pick
			agentAt, modelAt := len(order), len(order)
			for i := len(order) - 1; i >= 0; i-- {
				if agents&(1<<i) != 0 {
					picks[i].Agent, agentAt = "codex", i
				}
			}
			for i := len(order) - 1; i >= 0; i-- {
				if models&(1<<i) == 0 {
					continue
				}
				picks[i].Model = "m-" + string(order[i])
				// A role's model with no agent beside it is Claude's.
				if i <= agentAt && (order[i] != agent.FromRole || picks[i].Agent != "" || agentAt == len(order)) {
					modelAt = i
				}
			}
			got, err := agent.Shipped().Choose(agent.Levels{Session: picks[0], Role: picks[1], Project: picks[2], Home: picks[3], Global: picks[4]})
			if err != nil {
				t.Fatal(err)
			}
			wantAgent, wantFrom := "claude", agent.FromDefault
			if agentAt < len(order) {
				wantAgent, wantFrom = "codex", order[agentAt]
			}
			var wantModel string
			var wantModelFrom agent.Level
			if modelAt < len(order) {
				wantModel, wantModelFrom = "m-"+string(order[modelAt]), order[modelAt]
			}
			if got.Agent.ID() != wantAgent || got.AgentFrom != wantFrom || got.Model != wantModel || got.ModelFrom != wantModelFrom {
				t.Errorf("%+v\ngot  %s from %s, %q from %q\nwant %s from %s, %q from %q", picks,
					got.Agent.ID(), got.AgentFrom, got.Model, got.ModelFrom, wantAgent, wantFrom, wantModel, wantModelFrom)
			}
		}
	}
}

func TestARolesModel(t *testing.T) {
	scout := &agent.Role{Name: "scout", Description: "d", Text: "t", Model: "haiku"}
	pick := agent.Pick{Model: "haiku"}

	// Never on another agent, unless the role names that agent too.
	c, err := agent.Shipped().Choose(agent.Levels{Role: pick, Global: agent.Pick{Agent: "codex", Model: "gpt-9"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := argv(t, c, agent.Launch{Role: scout}); slices.Contains(got, "haiku") || !slices.Contains(got, "gpt-9") {
		t.Errorf("%q", got)
	}
	c, _ = agent.Shipped().Choose(agent.Levels{Role: agent.Pick{Agent: "codex", Model: "gpt-9"}})
	if got := argv(t, c, agent.Launch{Role: &agent.Role{Name: "x", Text: "t", Model: "gpt-9"}}); !slices.Contains(got, "gpt-9") {
		t.Errorf("%q", got)
	}

	// It's read at every start, so an edit to the role counts, and one that
	// has gone takes its model with it.
	c, _ = agent.Shipped().Choose(agent.Levels{Role: pick, Global: agent.Pick{Model: "opus"}})
	scout.Model = "sonnet"
	if got := argv(t, c, agent.Launch{Session: "s", Role: scout}); got[2] != `{"scout":{"description":"d","prompt":"t","model":"sonnet"}}` || slices.Contains(got, "--model") {
		t.Errorf("%q", got)
	}
	same(t, argv(t, c, agent.Launch{Session: "s"}), []string{"claude", "--session-id", "s"})
}

func TestALevelCanAskForNoModel(t *testing.T) {
	c, err := agent.Shipped().Choose(agent.Levels{Project: agent.Pick{NoModel: true}, Global: agent.Pick{Model: "opus"}})
	if err != nil || c.Model != "" || c.ModelFrom != agent.FromProject {
		t.Errorf("%q from %q, %v", c.Model, c.ModelFrom, err)
	}
}

func TestChooseSaysWhatIsWrong(t *testing.T) {
	for _, l := range []agent.Levels{{Session: agent.Pick{Agent: "codx"}}, {Global: agent.Pick{Agent: "../claude"}}} {
		if c, err := agent.Shipped().Choose(l); !errors.Is(err, agent.ErrUnknown) || !c.Agent.IsZero() {
			t.Errorf("%+v: %v, %v", l, c.Agent.ID(), err)
		}
	}
	if _, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Model: "--print"}}); err == nil {
		t.Error("a model that is an option was taken")
	}
}

func TestAgents(t *testing.T) {
	got, errs := agent.Shipped().Agents()
	want := []agent.Option{{ID: "claude", Name: "Claude"}, {ID: "codex", Name: "Codex"}}
	if len(errs) > 0 || !slices.Equal(got, want) {
		t.Errorf("%v, %v", got, errs)
	}
}
