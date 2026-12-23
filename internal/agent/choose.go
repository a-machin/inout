package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Level is where a choice was made.
type Level string

const (
	FromSession Level = "session"
	FromRole    Level = "role"
	FromProject Level = "project"
	FromHome    Level = "repo" // the home project of the project's repo
	FromGlobal  Level = "global"
	FromDefault Level = "default" // nobody chose, so it's Default
)

// Default is the agent when nobody chose one.
const Default = "claude"

// Pick is what one level asks for. An empty field asks for nothing, and is
// left to the next level out.
type Pick struct {
	Agent, Model string
	// NoModel asks for the agent's own default model, rather than one from
	// further out.
	NoModel bool
}

// Levels is what every level asks for, the nearest first.
type Levels struct{ Session, Role, Project, Home, Global Pick }

// Choice is the agent and model a session got, and where each came from. A
// session saves it whole, and every start of it goes by it. A saved one
// always loads, as Definition does. A field a later build adds here is lost
// when this one saves it, so what's new about an agent goes in its file.
type Choice struct {
	Agent     Definition      `json:"agent"`
	AgentFrom Level           `json:"agentFrom,omitempty"`
	Model     string          `json:"model,omitempty"` // "" is the agent's own default
	ModelFrom Level           `json:"modelFrom,omitempty"`
	odd       json.RawMessage // a saved one this build can't read, as it was
}

func (c Choice) MarshalJSON() ([]byte, error) {
	if c.odd != nil {
		return c.odd, nil
	}
	type fields Choice
	return json.Marshal(fields(c))
}

func (c *Choice) UnmarshalJSON(b []byte) error {
	type fields Choice
	var f fields
	if err := json.Unmarshal(b, &f); err != nil {
		whole := bytes.Clone(b)
		*c = Choice{Agent: unreadable(whole), odd: whole}
		return nil
	}
	*c = Choice(f)
	return nil
}

// unreadable stands for a saved agent in a shape this build can't read.
func unreadable(b json.RawMessage) Definition {
	d := Definition{odd: b, err: errors.New("it was saved in a way this InOut can't read")}
	d.name = "This agent"
	return d
}

// isRoles is whether d is the agent a role was written for, going by the
// agent its file names. One that names none is for Claude, and so for any
// agent that takes roles the way Claude does.
func (d Definition) isRoles(named string) bool {
	if named == "" {
		named = Default
	}
	return named == d.id || named == Default && d.args["role"] != nil
}

// Choose is the agent and model for a new session. The nearest agent wins.
// A model counts only from the same level or a nearer one, as further out
// it was chosen for another agent. A role's also counts whenever the agent is
// the one the role was written for, whoever chose it. An agent with no file is ErrUnknown,
// never another agent. Get has the
// warnings about a file.
func (l Library) Choose(levels Levels) (Choice, error) {
	list := []struct {
		at Level
		Pick
	}{
		{FromSession, levels.Session}, {FromRole, levels.Role}, {FromProject, levels.Project},
		{FromHome, levels.Home}, {FromGlobal, levels.Global}, {FromDefault, Pick{Agent: Default}},
	}
	at := 0
	for list[at].Agent == "" {
		at++
	}
	d, _, err := l.Get(list[at].Agent)
	if err != nil {
		return Choice{}, err
	}
	c := Choice{Agent: d, AgentFrom: list[at].at}
	for i, p := range list {
		counts := i <= at
		if p.at == FromRole {
			counts = d.isRoles(p.Agent)
		}
		if !counts || p.Model == "" && !p.NoModel {
			continue
		}
		// Claude takes a role's inside the role, where it can't be an option.
		// Command checks one that goes anywhere else.
		if p.at != FromRole && !plain(p.Model) {
			return Choice{}, fmt.Errorf("%q can't be a model", p.Model)
		}
		c.Model, c.ModelFrom = p.Model, p.at
		break
	}
	return c, nil
}
