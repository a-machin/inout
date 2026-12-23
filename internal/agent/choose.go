package agent

import "fmt"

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
// session saves it whole, and every start of it goes by it.
type Choice struct {
	Agent     Definition `json:"agent"`
	AgentFrom Level      `json:"agentFrom,omitempty"`
	Model     string     `json:"model,omitempty"` // "" is the agent's own default
	ModelFrom Level      `json:"modelFrom,omitempty"`
	// RoleModel is whether a model in the session's role counts, as one
	// written for another agent doesn't.
	RoleModel bool `json:"roleModel,omitempty"`
}

// Choose is the agent and model for a new session. The nearest agent wins.
// A model counts only from the same level or a nearer one, as further out
// it was chosen for another agent. A role's also counts whenever the agent is
// the one the role was written for, whoever chose it. An agent with no file is ErrUnknown,
// never another agent.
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
	// A role file with no agent in it is one for Claude, and so is its model.
	c.RoleModel = levels.Role.Agent == d.id || levels.Role.Agent == "" && d.args["role"] != nil
	for i, p := range list {
		counts := i <= at
		if p.at == FromRole {
			counts = c.RoleModel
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
