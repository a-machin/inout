package agent

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Role is a role as a session is given it.
type Role struct {
	Agent             string // the agent its file names, "" for none
	Name, Description string
	Text              string
	Model             string   // the role's own, whether or not it's used
	PluginsOff        []string // the plugins to turn off for it
}

// Launch is what a session starts with, beside the agent and model chosen
// for it. Anything may be left out.
type Launch struct {
	// Session is the id InOut picked for a new session (only for an agent
	// that Can PicksSession), or with Resume the one to carry on.
	Session string
	Resume  bool

	Role         *Role
	Instructions string
	Folders      []string
	Tools        []string // the command that runs InOut's tools: {"/path/inout", "mcp"}
	Extra        []string // arguments a plugin gave for this very agent, as they are
	Name         string
	Prompt       string
}

// Command is a session's command line, and what the agent couldn't be given
// of what was asked: Definition.Why has the words for each.
type Command struct {
	Argv    []string
	LeftOut []Ability
}

// Command is the command line that starts or resumes a session. Agents keep
// little of it across a resume, so every start gives it all. The first
// message is only what's to be said now.
func (c Choice) Command(l Launch) (Command, error) {
	d := c.Agent
	switch {
	case d.IsZero():
		return Command{}, errors.New("there's no agent to start")
	case d.err != nil:
		return Command{}, fmt.Errorf("%s can't be started: %w", d.name, d.err)
	case l.Resume && !d.Can(Resume):
		return Command{}, errors.New(d.Why(Resume))
	case l.Session == "" && (l.Resume || d.Can(PicksSession)):
		return Command{}, fmt.Errorf("starting %s needs a session id", d.name)
	case l.Session != "" && !l.Resume && !d.Can(PicksSession):
		return Command{}, errors.New(d.Why(PicksSession))
	case !plain(l.Session):
		return Command{}, fmt.Errorf("%q can't be a session id", l.Session)
	}
	model := c.model(l.Role)

	out := Command{Argv: append([]string{}, d.command...)}
	// add puts in a field's arguments, when there's something to give.
	add := func(field string, a Ability, given bool, values map[string]any) {
		switch args := d.args[field]; {
		case !given:
		case args == nil:
			out.LeftOut = append(out.LeftOut, a)
		default:
			out.Argv = append(out.Argv, expand(args, values)...)
		}
	}

	instructions, prompt := l.Instructions, l.Prompt
	if l.Role != nil {
		role := *l.Role
		if d.args["role"] != nil {
			role.Model = ""
			if c.fromRole(l.Role) {
				role.Model, model = model, ""
			}
			add("role", Roles, true, map[string]any{"role": role, "roleName": role.Name})
		} else if d.Can(Roles) {
			instructions = join(role.Text, instructions)
		} else {
			out.LeftOut = append(out.LeftOut, Roles)
		}
		add("rolePlugins", RolePlugins, len(role.PluginsOff) > 0, map[string]any{"pluginsOff": role.PluginsOff})
	}
	if d.args["instructions"] == nil && d.args["prompt"] != nil {
		if !l.Resume { // else it's in the conversation already
			prompt = join(instructions, prompt)
		}
		instructions = ""
	}

	field := "session"
	if l.Resume {
		field = "resume"
	}
	add(field, PicksSession, l.Session != "", map[string]any{"session": l.Session})
	if len(l.Tools) > 0 {
		add("tools", Tools, true, map[string]any{"toolsCommand": l.Tools[0], "toolsArgs": l.Tools[1:]})
	}
	add("instructions", Instructions, instructions != "", map[string]any{"instructions": instructions})
	for i, f := range l.Folders {
		if i == 0 || d.Can(Folders) { // said to be left out once
			add("folder", Folders, true, map[string]any{"folder": f})
		}
	}
	if !plain(model) {
		return Command{}, fmt.Errorf("%q can't be a model", model)
	}
	add("model", Models, model != "", map[string]any{"model": model})
	out.Argv = append(out.Argv, l.Extra...)
	add("sessionName", SessionName, l.Name != "", map[string]any{"name": l.Name})
	add("prompt", FirstMessage, prompt != "", map[string]any{"prompt": prompt})
	return out, nil
}

// fromRole is whether the model to start on is the role's own.
func (c Choice) fromRole(r *Role) bool {
	return c.ModelFrom != FromSession && r != nil && r.Model != "" && c.Agent.isRoles(r.Agent)
}

// model is the model to start on. The role's is read from the role as it is
// now, so an edit to it counts from the next start.
func (c Choice) model(r *Role) string {
	switch {
	case c.fromRole(r):
		return r.Model
	case c.ModelFrom == FromRole:
		return ""
	}
	return c.Model
}

// join is two pieces of text with a blank line between, either of them
// allowed to be empty.
func join(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return strings.TrimRight(a, "\n") + "\n\n" + b
}

// Readable is whether this build can use d. One saved by another build may be in
// a form it can't.
func (d Definition) Readable() bool { return d.err == nil && d.odd == nil }

// StartsLike is whether d is started and resumed just as o is, whatever else
// their files say.
func (d Definition) StartsLike(o Definition) bool {
	return d.err == nil && o.err == nil && slices.Equal(d.command, o.command) &&
		maps.EqualFunc(d.args, o.args, slices.Equal[[]string])
}

// Resumes is whether argv, a command of d's, carries on session.
func (d Definition) Resumes(argv []string, session string) bool {
	if session == "" || !d.Can(Resume) {
		return false
	}
	args := expand(d.args["resume"], map[string]any{"session": session})
	for i := range argv {
		if len(argv)-i >= len(args) && slices.Equal(argv[i:i+len(args)], args) {
			return true
		}
	}
	return false
}

// ModelArgs is the arguments that start d on model, as Command gives them. None
// is nil.
func (d Definition) ModelArgs(model string) []string {
	if model == "" || d.args["model"] == nil {
		return nil
	}
	return expand(d.args["model"], map[string]any{"model": model})
}

// NameArgs is the arguments that call d's session name, as Command gives them.
func (d Definition) NameArgs(name string) []string {
	if name == "" || d.args["sessionName"] == nil {
		return nil
	}
	return expand(d.args["sessionName"], map[string]any{"name": name})
}

// ModelIn is the first of d's arguments for a model in args, whichever model
// it is, nil for none.
func (d Definition) ModelIn(args []string) []string {
	want := d.args["model"]
	if len(want) == 0 {
		return nil
	}
	for i := 0; i+len(want) <= len(args); i++ {
		got := args[i : i+len(want)]
		if slices.EqualFunc(got, want, func(arg, w string) bool {
			before, after, hole := strings.Cut(w, "{model}")
			if !hole {
				return arg == w
			}
			return len(arg) >= len(before)+len(after) && strings.HasPrefix(arg, before) && strings.HasSuffix(arg, after)
		}) {
			return slices.Clone(got)
		}
	}
	return nil
}
