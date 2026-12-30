package server

// This file is which agent a new session runs, how its tab is started, and
// what a tab's agent is. The agents themselves, and their command lines, are
// internal/agent's.

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/store"
)

// agentKind is the kind of a tab running any agent but Claude. Claude's is
// "claude", which is also what a person's own Claude has.
const agentKind = "agent"

// shippedClaude is Claude as it comes with InOut.
var shippedClaude = sync.OnceValue(func() agent.Definition {
	d, _, err := agent.Shipped().Get(agent.Default)
	if err != nil {
		panic(err) // it's built in, and its tests read it
	}
	return d
})

// agentIn is the agent whose tab r is, the zero Definition for a tab that
// isn't one. What InOut can do with it is its Can. The kind says whether it's
// still an agent's tab: one that came back as a shell keeps its Agent.
func agentIn(r store.TabRecord) agent.Definition {
	switch {
	case r.Kind != agentKind && r.Kind != "claude":
		return agent.Definition{}
	case r.Agent != nil:
		return r.Agent.Agent
	case r.Kind == "claude":
		return shippedClaude()
	}
	return agent.Definition{}
}

// isClaude reports whether d is Claude, or a person's own version of it: one
// that says how it's doing through Claude's hooks.
func isClaude(d agent.Definition) bool {
	return d.ID() == agent.Default || slices.Contains(d.StateSources(), "claude-hooks")
}

// projectPick is what project's own settings, and those of its repo's home,
// ask for. An agent or model there that won't do is an error.
func (s *Server) projectPick(project string) (own, home agent.Pick, err error) {
	if project == "" || s.work == nil {
		return own, home, nil
	}
	if own, err = s.settingsPick(project); err != nil {
		return own, home, err
	}
	p, ok := s.work.Get(project)
	if !ok {
		return own, home, nil
	}
	if h, ok := s.work.HomeOf(repoOfProject(p, s.tabs.List())); ok && h.ID != project {
		home, err = s.settingsPick(h.ID)
	}
	return own, home, err
}

// settingsPick is the agent and model in project's own settings.
func (s *Server) settingsPick(project string) (agent.Pick, error) {
	set := s.projectSettings(project)
	if err := pickProblem(set.Problems); err != nil {
		return agent.Pick{}, fmt.Errorf("the settings of project %s: %w", project, err)
	}
	var pick agent.Pick
	pick.Agent, _ = set.OwnText("agent")
	model, own := set.OwnText("model")
	pick.Model, pick.NoModel = model, own && model == "" // cleared, it's the agent's own choice
	return pick, nil
}

// chooseAgent is the agent and model of a new session in project started as
// role, when asked is what was asked for it. It fails, saying why, when there
// is no such agent or it can't be started, so nothing is made for a session
// that won't be.
func (s *Server) chooseAgent(asked agent.Pick, role roles.Role, project string) (agent.Choice, error) {
	c, err := s.pickAgent(asked, role, project)
	if err == nil {
		err = canStart(c, role)
	}
	if err != nil {
		return agent.Choice{}, err
	}
	return c, nil
}

// chooseForAgent is chooseAgent for an agent, which is told why it fails
// without what may be a password in a file here.
func (s *Server) chooseForAgent(asked agent.Pick, role roles.Role, project string) (agent.Choice, error) {
	c, err := s.chooseAgent(asked, role, project)
	if err == nil {
		return c, nil
	}
	id := cmp.Or(asked.Agent, role.Agent)
	if id == "" {
		own, home, _ := s.projectPick(project)
		id = cmp.Or(own.Agent, home.Agent, s.tabs.cfg().Agent, agent.Default)
	}
	return c, startWhy(err, id)
}

// startWhy is err, why agent id can't be started, as an agent is told it.
func startWhy(err error, id string) error {
	text := err.Error()
	var p *settings.Problem
	switch {
	case errors.As(err, &p) && filepath.Dir(p.Path) != paths.Agents():
		text = setupfile.Said(strings.ReplaceAll(text, p.Error(), setupfile.ProblemSaid(*p)))
	case notInstalled(err): // it only names the program
		text = setupfile.Said(text)
	default:
		text = setupfile.FileWhy(paths.ConfigDir(), "agent", id, err)
	}
	if text == err.Error() {
		return err
	}
	return errors.New(text)
}

// roleWhy is err, why the file of the role called name can't be read, without
// what may be a password in it.
func roleWhy(name string, err error) string {
	return setupfile.FileWhy(paths.ConfigDir(), "role", name, err)
}

// pickAgent is chooseAgent without looking at whether it can be started.
func (s *Server) pickAgent(asked agent.Pick, role roles.Role, project string) (agent.Choice, error) {
	lib := agent.Open(paths.Agents())
	set := s.tabs.cfg()
	levels := agent.Levels{Session: asked, Role: role.Pick(), Global: agent.Pick{Agent: set.Agent, Model: set.Model}}
	var err error
	if asked.Agent == "" && role.Agent == "" { // else nothing further out counts
		if levels.Project, levels.Home, err = s.projectPick(project); err != nil {
			return agent.Choice{}, err
		}
	}
	c, err := lib.Choose(levels)
	if errors.Is(err, agent.ErrUnknown) {
		there, _ := lib.Agents()
		var ids []string
		for _, a := range there {
			ids = append(ids, a.ID)
		}
		return agent.Choice{}, fmt.Errorf("%w (there are %s)", err, strings.Join(ids, ", "))
	}
	if err == nil && (c.AgentFrom == agent.FromGlobal || c.AgentFrom == agent.FromDefault) {
		// One the settings' checks refused isn't passed over for Claude.
		err = pickProblem(set.Problems)
	}
	return c, err
}

// pickListed is the agent called id, picked from a window's list, for a new
// session in project. The default one is what a session there gets with
// nothing picked, so it keeps the default model.
func (s *Server) pickListed(id, project string) (agent.Choice, error) {
	if c, err := s.pickAgent(agent.Pick{}, roles.Role{}, project); err == nil && c.Agent.ID() == id {
		return c, nil
	}
	return s.pickAgent(agent.Pick{Agent: id}, roles.Role{}, project)
}

// newClaude is the Claude that "New Claude" starts in project: on the model a
// session there gets, when that one runs Claude too.
func (s *Server) newClaude(project string) agent.Choice {
	if c, err := s.pickAgent(agent.Pick{}, roles.Role{}, project); err == nil && c.Agent.ID() == agent.Default {
		return c
	}
	return s.tabs.claudeChoice(roles.Role{})
}

// startListed is pickListed for a session about to start: it fails when the
// agent can't.
func (s *Server) startListed(id, project string) (agent.Choice, error) {
	c, err := s.pickListed(id, project)
	if err == nil {
		err = canStart(c, roles.Role{})
	}
	return c, err
}

// canStart is why c can't be started as role, nil when it can.
func canStart(c agent.Choice, role roles.Role) error {
	try := agent.Launch{Role: plainRole(role, c.Agent)}
	if c.Agent.Can(agent.PicksSession) {
		try.Session = newUUID()
	}
	cmd, err := c.Command(try)
	if err != nil {
		return err
	}
	return cantRun(c.Agent.Name(), cmd.Argv[0])
}

// cantRun is why a tab can't start program, which is name's, nil when it can.
// The tab's holder has the server's PATH and looks nowhere else, so neither
// does this. The error is exec.ErrNotFound for one that isn't on the
// computer. inout setup looks for claude in more folders, and one it knows of
// that a tab can't start is said to be there.
func cantRun(name, program string) error {
	if strings.Contains(program, "/") && !filepath.IsAbs(program) {
		return nil // it's looked for in the tab's folder, which isn't known here
	}
	_, err := exec.LookPath(program)
	if err == nil {
		return nil
	}
	if program == "claude" {
		home, _ := os.UserHomeDir()
		if at, err := claudewire.FindClaude(os.Getenv, home, claudewire.DefaultSystemDirs); err == nil {
			return fmt.Errorf("%s is in %s, not on InOut's PATH", name, tildePath(filepath.Dir(at), home))
		}
	}
	return fmt.Errorf("%s can't be started: %w", name, err)
}

// notInstalled reports whether err, from canStart, is for a program that isn't
// on the computer.
func notInstalled(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)
}

// plainClaude is why no tab could start the Claude that a window's key, main
// agents, the harness and the weekly look run (see claudeChoice), nil when one
// can. It looks each time, so a Claude installed since is found.
func (ts *Tabs) plainClaude() error {
	c, _ := ts.pickClaude(roles.Role{})
	err := canStart(c, roles.Role{})
	if err == nil {
		return nil
	}
	why := err.Error()
	var missing *exec.Error
	_, _, wrong := agent.Open(paths.Agents()).Get(agent.Default)
	switch {
	case wrong != nil: // so InOut's own was tried, and isn't there
		why = setupfile.FileWhy(paths.ConfigDir(), "agent", agent.Default, wrong)
	case !notInstalled(err):
	case errors.As(err, &missing) && missing.Name != "claude": // a person's own claude.json names it
		why = fmt.Sprintf("%s runs %s, which isn't installed", c.Agent.Name(), missing.Name)
	default:
		why = c.Agent.Name() + " isn't installed"
	}
	return errors.New(setupfile.Said(why))
}

// noClaude is that there's no Claude for a harness (the main one or a
// project's main agent) to run on. A window is sent it alone (see
// client.failFor), and it's short, as the bottom bar may have hints or "Pause
// to type again" beside it.
type noClaude struct{ why error }

func (e noClaude) Error() string {
	return "No harness: " + e.why.Error() + ". README: inout setup."
}

// harnessNeeds is a noClaude when no harness can open, as plainClaude says,
// else nil.
func (ts *Tabs) harnessNeeds() error {
	if why := ts.plainClaude(); why != nil {
		return noClaude{why}
	}
	return nil
}

// noHarness is why the main harness couldn't be opened (see ensureHarness).
func (ts *Tabs) noHarness() error {
	if err := ts.harnessNeeds(); err != nil {
		return err
	}
	return errors.New("the harness couldn't be opened")
}

// agentChoices is every agent for a window to list: the one a new session in
// project runs, then the rest that can start, then those that can't, each with
// why. A default that can't be worked out marks none.
func (s *Server) agentChoices(project string) []protocol.AgentChoice {
	def := ""
	if c, err := s.pickAgent(agent.Pick{}, roles.Role{}, project); err == nil {
		def = c.Agent.ID()
	}
	list, wrong := agent.Open(paths.Agents()).Agents()
	var out []protocol.AgentChoice
	for _, a := range list {
		row := protocol.AgentChoice{ID: a.ID, Name: a.Name, Default: a.ID == def}
		c, err := s.startListed(a.ID, project)
		switch {
		case notInstalled(err):
			row.Why = "not installed"
		case err != nil:
			row.Why = err.Error()
		}
		for _, m := range c.Agent.ModelChoices() {
			row.Models = append(row.Models, protocol.AgentModel{ID: m.ID, Name: m.Name})
		}
		out = append(out, row)
	}
	for _, err := range wrong {
		row := protocol.AgentChoice{Why: err.Error()}
		var p *configfile.Problem
		if errors.As(err, &p) {
			row.ID = strings.TrimSuffix(filepath.Base(p.Path), ".json")
		}
		row.Name = row.ID
		out = append(out, row)
	}
	place := func(a protocol.AgentChoice) int {
		switch {
		case a.Why != "":
			return 2
		case a.Default:
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b protocol.AgentChoice) int { return place(a) - place(b) })
	return out
}

// pickProblem is what's wrong with the agent or model in a settings file, nil
// for nothing.
func pickProblem(problems []settings.Problem) error {
	for i := range problems {
		if p := problems[i]; p.Key == "agent" || p.Key == "model" {
			return &p
		}
	}
	return nil
}

// claudeChoice is Claude for a session that is always on it (a main agent, the
// harness, a plugin's), whatever the default agent is. The default model
// counts when the default agent is Claude. A person's own claude.json that
// can't be used is logged and InOut's own is used, as these sessions have to
// start.
func (ts *Tabs) claudeChoice(role roles.Role) agent.Choice {
	c, err := ts.pickClaude(role)
	if err != nil {
		log.Printf("server: the person's own claude can't be used, so InOut's is: %s", setupfile.FileWhy(paths.ConfigDir(), "agent", "claude", err))
	}
	return c
}

// pickClaude is claudeChoice, with why the person's own can't be used when
// that's so.
func (ts *Tabs) pickClaude(role roles.Role) (agent.Choice, error) {
	levels := agent.Levels{Session: agent.Pick{Agent: agent.Default}, Role: role.Pick()}
	if set := ts.cfg(); set.Agent == "" || set.Agent == agent.Default {
		levels.Session = agent.Pick{}
		levels.Global = agent.Pick{Agent: set.Agent, Model: set.Model}
		if role.Agent != "" && role.Agent != agent.Default {
			levels.Role = agent.Pick{} // the role is for another agent, and so is its model
		}
	}
	c, wrong := agent.Open(paths.Agents()).Choose(levels)
	if wrong != nil {
		var err error
		if c, err = agent.Shipped().Choose(levels); err != nil {
			wrong = fmt.Errorf("%w, and it's given no model: %v", wrong, err)
			c = agent.Choice{Agent: shippedClaude()}
		}
	}
	return c, wrong
}

// plainRole is role as an agent is given it, without the plugins to turn off,
// which can take seconds to find out. nil is no role.
func plainRole(role roles.Role, d agent.Definition) *agent.Role {
	if role.Name == "" {
		return nil
	}
	return &agent.Role{Agent: role.Agent, Name: role.Name, Description: role.Description, Text: role.Prompt, Model: role.Model}
}

// asRole is role as d is given it, nil for no role.
func asRole(role roles.Role, d agent.Definition) *agent.Role {
	if role.Name == "" {
		return nil
	}
	r := role.ForAgent(d)
	return &r
}

// startOnClaude has rec, a Claude's record, start a new session as role on c,
// with extra (a plugin's arguments) and prompt. The model goes in rec's
// ClaudeArgs, which each resume gives again, unless the role gives its own.
func startOnClaude(rec *store.TabRecord, c agent.Choice, role roles.Role, extra []string, prompt string) error {
	l := agent.Launch{Role: asRole(role, c.Agent), Extra: extra, Prompt: prompt}
	rec.ClaudeSession = ""
	if c.Agent.Can(agent.PicksSession) {
		rec.ClaudeSession = newUUID()
		l.Session = rec.ClaudeSession
	}
	cmd, err := c.Command(l)
	if err != nil {
		return err
	}
	if cmd.Argv[0] != "claude" && rec.Renamed {
		// launchArgv names only a program called claude.
		l.Name = rec.Name
		if cmd, err = c.Command(l); err != nil {
			return err
		}
	}
	rec.Kind, rec.Role, rec.Agent, rec.Argv = "claude", role.Name, &c, cmd.Argv
	rec.ClaudeArgs = nil
	rolesOwn := c.ModelFrom == agent.FromRole && (role.Agent == "" || role.Agent == agent.Default)
	if c.Model != "" && !rolesOwn {
		// In this form whichever Claude it is, as older builds have it.
		rec.ClaudeArgs = shippedClaude().ModelArgs(c.Model)
	}
	rec.ClaudeArgs = append(rec.ClaudeArgs, extra...)
	return nil
}

// startOnAgent has rec be the tab of another agent, c, started as role. It gives
// the command to start it with this once, which has prompt in it. rec's own
// command, which a reload may run again, doesn't, nor any role text the agent
// would be sent as a message.
func startOnAgent(rec *store.TabRecord, c agent.Choice, role roles.Role, prompt string) (first []string, err error) {
	l := agent.Launch{Role: asRole(role, c.Agent), Prompt: prompt}
	if exe := runningInout(); exe != "" {
		l.Tools = []string{exe, "mcp"}
	}
	if c.Agent.Can(agent.PicksSession) {
		l.Session = newUUID()
	}
	if rec.Renamed {
		l.Name = rec.Name
	}
	cmd, err := c.Command(l)
	if err != nil {
		return nil, err
	}
	l.Prompt = ""
	if l.Role != nil && roleIsMessage(c, *l.Role, l.Session) {
		r := *l.Role
		r.Text = ""
		l.Role = &r
	}
	again, err := c.Command(l)
	if err != nil {
		return nil, err
	}
	rec.Kind, rec.Role, rec.Agent, rec.Argv = agentKind, role.Name, &c, again.Argv
	rec.LastRan = ranCommand(again.Argv[:1]) // for the shell it comes back as
	if !rec.Renamed {
		rec.Name = c.Agent.Name()
	}
	return cmd.Argv, nil
}

// roleIsMessage reports whether c's agent gets role's text in its first
// message: the command with the role is the one with its text as the prompt.
func roleIsMessage(c agent.Choice, role agent.Role, session string) bool {
	if role.Text == "" {
		return false
	}
	bare := role
	bare.PluginsOff, bare.Text = nil, ""
	full := bare
	full.Text = role.Text
	with, err := c.Command(agent.Launch{Session: session, Role: &full})
	if err != nil {
		return false
	}
	as, err := c.Command(agent.Launch{Session: session, Role: &bare, Prompt: role.Text})
	return err == nil && slices.Equal(with.Argv, as.Argv)
}

// notGiven is a line for each thing asked of a new session that its agent has
// no way to be given: its first message, its role, or a model named for it.
func notGiven(d agent.Definition, prompt, role, model string) string {
	var out []string
	for _, x := range []struct {
		asked string
		a     agent.Ability
	}{{prompt, agent.FirstMessage}, {role, agent.Roles}, {model, agent.Models}} {
		if x.asked != "" && !d.Can(x.a) {
			out = append(out, d.Why(x.a)+", so it wasn't.")
		}
	}
	return strings.Join(out, "\n")
}

// answerOpened is what a call that opened tab says: its id, and on the lines
// after, what its agent couldn't be given.
func answerOpened(tab *Tab, prompt, role, model string) string {
	id := tab.Record.ID
	if missing := notGiven(agentIn(tab.Record), prompt, role, model); missing != "" {
		return id + "\n" + missing
	}
	return id
}

// untypable is why text can't be typed into tab, nil when it can. In another
// agent than Claude nothing may be sent by accident. A question there is the
// user's to answer. Without bracketed paste a line break is Enter, and one
// letter could answer a menu InOut can't see. With it a control character
// could end the paste.
func untypable(tab *Tab, text string) error {
	if !otherAgent(tab) || tab.Term == nil {
		return nil
	}
	pastes := tab.Term.Modes().BracketedPaste
	switch said := tab.Record.Said; {
	case asking(tab):
		return errHeldAsking
	case !pastes && (said == nil || !settled(said) || said.Replayed):
		return fmt.Errorf("can't take text now: %s hasn't turned on pasting and InOut can't tell that it's idle, so a letter could answer something it's asking", agentName(tab.Record))
	}
	for _, r := range text {
		switch {
		case r == '\n' || r == '\r':
			if !pastes {
				return fmt.Errorf("can't take text with a line break: %s hasn't turned on pasting, so the first line could be sent", agentName(tab.Record))
			}
		case r == '\t' && pastes:
		case unicode.IsControl(r):
			return fmt.Errorf("can't take text with control characters: they could press keys in %s", agentName(tab.Record))
		}
	}
	return nil
}

// defaultAgent is the id of the agent a new session runs when nothing nearer
// chose one, "" for Claude. A Tabs with no settings yet has Claude.
func (ts *Tabs) defaultAgent() string {
	if ts == nil {
		return ""
	}
	if set := ts.set.Load(); set != nil {
		return set.Agent
	}
	return ""
}

// shownAgent is the name of r's agent for a window to show, "" when it's the
// default one, def.
func shownAgent(r store.TabRecord, def string) string {
	if def == "" {
		def = agent.Default
	}
	if d := agentIn(r); !d.IsZero() && d.ID() != def {
		return d.Name()
	}
	return ""
}
