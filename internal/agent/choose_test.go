package agent_test

import (
	"errors"
	"slices"
	"strings"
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
				counts := i <= agentAt
				if order[i] == agent.FromRole {
					// It goes with the role's agent, which is Claude when it
					// names none. Every agent named here is codex.
					counts = picks[i].Agent != "" || agentAt == len(order)
				}
				if counts {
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
	if got := argv(t, c, agent.Launch{Role: &agent.Role{Agent: "codex", Name: "x", Text: "t", Model: "gpt-9"}}); !slices.Contains(got, "gpt-9") {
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

// A role's model counts whenever the session runs the agent the role was
// written for, whoever chose that agent.
func TestARolesModelWithTheAgentNamedOnTheSession(t *testing.T) {
	l := own(t, map[string]string{
		"mine":  `{"extends":"claude"}`,
		"other": `{"command":["o"],"model":["--model","{model}"]}`,
	})
	pick := func(id string) agent.Pick { return agent.Pick{Agent: id} }
	haiku := func(id string) agent.Pick { return agent.Pick{Agent: id, Model: "haiku"} }
	for what, c := range map[string]struct {
		levels agent.Levels
		want   string
		from   agent.Level
	}{
		"claude, the role names none":     {agent.Levels{Session: pick("claude"), Role: haiku("")}, "haiku", agent.FromRole},
		"claude, the role names it":       {agent.Levels{Session: pick("claude"), Role: haiku("claude")}, "haiku", agent.FromRole},
		"one that extends claude":         {agent.Levels{Session: pick("mine"), Role: haiku("")}, "haiku", agent.FromRole},
		"one that extends claude, named":  {agent.Levels{Session: pick("mine"), Role: haiku("claude")}, "haiku", agent.FromRole},
		"codex, the role names none":      {agent.Levels{Session: pick("codex"), Role: haiku("")}, "", ""},
		"codex, the role names claude":    {agent.Levels{Session: pick("codex"), Role: haiku("claude")}, "", ""},
		"claude, the role names another":  {agent.Levels{Session: pick("claude"), Role: haiku("other")}, "", ""},
		"other, named by both":            {agent.Levels{Session: pick("other"), Role: haiku("other")}, "haiku", agent.FromRole},
		"the session's own model wins":    {agent.Levels{Session: agent.Pick{Agent: "claude", Model: "opus"}, Role: haiku("")}, "opus", agent.FromSession},
		"the session asks for no model":   {agent.Levels{Session: agent.Pick{Agent: "claude", NoModel: true}, Role: haiku("")}, "", agent.FromSession},
		"a project's model still doesn't": {agent.Levels{Session: pick("claude"), Project: agent.Pick{Model: "opus"}}, "", ""},
	} {
		got, err := l.Choose(c.levels)
		if err != nil || got.Model != c.want || got.ModelFrom != c.from {
			t.Errorf("%s: %q from %q, %v", what, got.Model, got.ModelFrom, err)
			continue
		}
		launch := agent.Launch{Role: &agent.Role{Name: "scout", Description: "d", Text: "t", Agent: c.levels.Role.Agent, Model: c.levels.Role.Model}}
		if got.Agent.Can(agent.PicksSession) {
			launch.Session = "s"
		}
		line := strings.Join(argv(t, got, launch), " ")
		if strings.Contains(line, "haiku") != (c.want == "haiku") || strings.Contains(line, "opus") != (c.want == "opus") {
			t.Errorf("%s: %s", what, line)
		}
	}
}
