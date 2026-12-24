package plugin

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// BuiltinTools are the tools inout mcp serves itself. A plugin's tool can't
// take one of these names.
var BuiltinTools = []string{"whoami", "list_tabs", "flag", "session_notes", "open_side_view", "close_side_view", "new_tab", "goto_tab", "run_action", "update_tab", "close_tab", "read_tab", "pins", "send_to_tab", "notes_path", "offer_file", "start_session", "forum_post", "forum_read", "board_add", "board_list", "board_update", "project_path", "project_set_repo",
	"projects_list", "project_status", "project_create", "move_tab", "roles_list", "settings", "role_write", "project_grow", "project_restore", "project_close", "harness_history", "repo_home_create", "repo_memory",
	"board_delete", "board_restore", "board_move", "sessions_find", "session_open", "notifications_list", "agents_list"}

// Reserved is what InOut already uses: direct keys, keys after the prefix
// (without the "prefix " word), command names and tool names.
type Reserved struct {
	Direct, AfterPrefix, Commands, Tools map[string]bool
}

// ReservedFor is what InOut uses under settings s.
func ReservedFor(s settings.Settings) Reserved {
	km := keys.Resolve(s)
	r := Reserved{Direct: map[string]bool{}, AfterPrefix: map[string]bool{}, Commands: map[string]bool{}, Tools: map[string]bool{}}
	for _, k := range km.DirectKeys() {
		r.Direct[k] = true
	}
	for _, k := range km.PrefixKeys() {
		r.AfterPrefix[k] = true
	}
	for _, a := range keys.All() {
		r.Commands[string(a)] = true
	}
	for _, t := range BuiltinTools {
		r.Tools[t] = true
	}
	return r
}

// Plugin is an accepted plugin with what survived the clash checks.
type Plugin struct {
	Manifest  *Manifest
	Installed Installed
	// Builtin is set for a plugin compiled into InOut (see RegisterBuiltin).
	Builtin    bool
	Commands   []Command
	Keys       []Key
	Panels     []Panel
	Tools      []Tool
	Spaces     []Space
	Lists      []List
	Selections []Selection
}

// AgentsMayRun is whether an agent may run cmd, one of p's commands, without
// the user being asked: p marks it so and, unless it's built in, the user has
// agreed.
func (p *Plugin) AgentsMayRun(cmd Command) bool {
	return cmd.Agents && (p.Builtin || slices.Contains(p.Installed.Agents, cmd.ID))
}

// Refusal is a plugin left out whole. Reason is one line; Detail is every
// problem found, one per line, for doctor.
type Refusal struct {
	ID, Reason, Detail string
}

// Drop is one key, command or tool a plugin loses to a clash. What is like
// "key prefix T", "command tally.reset" or "tool tally_get"; ByInOut says
// the other side is InOut's own.
type Drop struct {
	Plugin, What, Reason string
	ByInOut              bool
}

// Catalogue is what the accepted plugins add, what was refused and what
// was dropped.
type Catalogue struct {
	Plugins []Plugin
	Refused []Refusal
	Dropped []Drop
}

// Find is the accepted plugin with this id.
func (c Catalogue) Find(id string) *Plugin {
	for i := range c.Plugins {
		if c.Plugins[i].Manifest.ID == id {
			return &c.Plugins[i]
		}
	}
	return nil
}

// Command is the accepted command with this id, and its plugin.
func (c Catalogue) Command(id string) (*Plugin, Command, bool) {
	for i := range c.Plugins {
		for _, cmd := range c.Plugins[i].Commands {
			if cmd.ID == id {
				return &c.Plugins[i], cmd, true
			}
		}
	}
	return nil, Command{}, false
}

// Tool is the accepted tool with this name, and its plugin.
func (c Catalogue) Tool(name string) (*Plugin, Tool, bool) {
	for i := range c.Plugins {
		for _, t := range c.Plugins[i].Tools {
			if t.Name == name {
				return &c.Plugins[i], t, true
			}
		}
	}
	return nil, Tool{}, false
}

// Panel is the panel with this id, and its plugin.
func (c Catalogue) Panel(id string) (*Plugin, Panel, bool) {
	for i := range c.Plugins {
		for _, p := range c.Plugins[i].Panels {
			if p.ID == id {
				return &c.Plugins[i], p, true
			}
		}
	}
	return nil, Panel{}, false
}

// Space is the accepted space with this id, and its plugin.
func (c Catalogue) Space(id string) (*Plugin, Space, bool) {
	for i := range c.Plugins {
		for _, s := range c.Plugins[i].Spaces {
			if s.ID == id {
				return &c.Plugins[i], s, true
			}
		}
	}
	return nil, Space{}, false
}

// List is the plugin declaring list id, and the list.
func (c Catalogue) List(id string) (*Plugin, List, bool) {
	for i := range c.Plugins {
		for _, l := range c.Plugins[i].Lists {
			if l.ID == id {
				return &c.Plugins[i], l, true
			}
		}
	}
	return nil, List{}, false
}

// SpaceInstalled says whether space ("<plugin id>/<space id>") is declared
// by a plugin plugins.json has turned on: a built-in not turned off, or an
// installed plugin whose manifest reads. It is for before the host has
// loaded, so it doesn't check what the catalogue would refuse.
func SpaceInstalled(space string) bool {
	id, sp, ok := strings.Cut(space, "/")
	if !ok {
		return false
	}
	reg, err := LoadRegistry(paths.PluginsFile())
	if err != nil {
		return false
	}
	in, listed := reg.Plugins[id]
	var m *Manifest
	if b, builtin := FindBuiltin(id); builtin {
		if listed && !in.Enabled {
			return false
		}
		m, err = BuiltinManifest(b)
	} else {
		if !listed || !in.Enabled {
			return false
		}
		m, err = readInstalled(id)
	}
	return err == nil && m.ID == id && m.hasSpace(sp)
}

// Problem is one thing Check found. A Problem that Refuses means the plugin
// can't be used at all; any other is a clash that costs it one key, command
// or tool, named by Kind ("key", "command" or "tool") and Name.
type Problem struct {
	Refuses bool
	Kind    string
	Name    string
	Message string
	ByInOut bool
}

// What is the item as a Drop names it.
func (p Problem) What() string { return p.Kind + " " + p.Name }

// Check is the one set of rules for a manifest m installed as in: the
// manifest's own checks, the API level, the permissions granted, and what
// clashes with InOut (res) or with the plugins already in c. A plugin with
// m's id in c is ignored, so an update doesn't clash with itself. Build,
// install and doctor all call it.
func Check(m *Manifest, in Installed, c Catalogue, res Reserved) []Problem {
	var out []Problem
	refuse := func(msg string) { out = append(out, Problem{Refuses: true, Message: msg}) }
	if m.API < APICompatible || m.API > APILevel {
		refuse(fmt.Sprintf("needs plugin API %d; this InOut speaks %d to %d", m.API, APICompatible, APILevel))
	}
	if err := m.check(); err != nil {
		for _, e := range splitJoined(err) {
			refuse(e.Error())
		}
	}
	for _, p := range m.Permissions {
		if !slices.Contains(in.Granted, p) {
			refuse(fmt.Sprintf("declares %s, which wasn't granted: run inout plugin install again", p))
		}
	}
	return append(out, clashes(m, c, res)...)
}

func splitJoined(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

// possessive is "A's" and "Decisions'".
func possessive(name string) string {
	if strings.HasSuffix(name, "s") {
		return name + "'"
	}
	return name + "'s"
}

// clashes is what m loses to InOut (res) or to the plugins in c. A key is
// checked against InOut's only: between plugins, the keymap (keys.WithPlugins)
// gives a key to the one installed first, with the keys setting applied, so
// that is the one place it is decided.
func clashes(m *Manifest, c Catalogue, res Reserved) []Problem {
	commandOwner := map[string]*Plugin{}
	toolOwner := map[string]*Plugin{}
	for i := range c.Plugins {
		p := &c.Plugins[i]
		if p.Manifest.ID == m.ID {
			continue
		}
		for _, cmd := range p.Commands {
			commandOwner[cmd.ID] = p
		}
		for _, t := range p.Tools {
			toolOwner[t.Name] = p
		}
	}
	var out []Problem
	for _, k := range m.Keys {
		name, after := strings.CutPrefix(k.Key, "prefix ")
		reserved := res.Direct[name]
		if after {
			reserved = res.AfterPrefix[name]
		}
		if reserved {
			out = append(out, Problem{Kind: "key", Name: k.Key, ByInOut: true, Message: k.Key + " is already InOut's"})
		}
	}
	for _, cmd := range m.Commands {
		if res.Commands[cmd.ID] {
			out = append(out, Problem{Kind: "command", Name: cmd.ID, ByInOut: true, Message: cmd.ID + " is already InOut's"})
		} else if p := commandOwner[cmd.ID]; p != nil {
			out = append(out, Problem{Kind: "command", Name: cmd.ID, Message: fmt.Sprintf("%s is already %s", cmd.ID, possessive(p.Manifest.Name))})
		}
	}
	for _, t := range m.MCPTools {
		if res.Tools[t.Name] {
			out = append(out, Problem{Kind: "tool", Name: t.Name, ByInOut: true, Message: t.Name + " is already InOut's"})
		} else if p := toolOwner[t.Name]; p != nil {
			out = append(out, Problem{Kind: "tool", Name: t.Name, Message: fmt.Sprintf("%s is already %s", t.Name, possessive(p.Manifest.Name))})
		}
	}
	return out
}

// Clashes is each way m, being installed, clashes with InOut (res) or with
// the plugins in c, as a sentence naming both sides. A key is only checked
// against InOut's (see clashes). A plugin with m's id in
// c is ignored: that is an update.
func Clashes(m *Manifest, c Catalogue, res Reserved) []string {
	var out []string
	for _, p := range clashes(m, c, res) {
		out = append(out, p.Message)
	}
	return out
}

// Build works out what each enabled plugin adds: the built-ins first, by id,
// then the plugins in reg, in registry order. A built-in is on unless reg has
// an entry for it that is disabled, and is granted what its manifest
// declares. read gives a plugin's manifest by id. A plugin that Check refuses, or
// whose manifest won't read or has another id than it was installed as, is
// left out whole and listed in Refused. A key, command or tool that clashes
// is dropped from the plugin and listed in Dropped; the rest of it carries
// on.
func Build(reg Registry, read func(id string) (*Manifest, error), res Reserved) Catalogue {
	var cat Catalogue
	for _, b := range Builtins() {
		if in, ok := reg.Plugins[b.ID]; ok && !in.Enabled {
			continue
		}
		m, err := BuiltinManifest(b)
		if err != nil {
			cat.Refused = append(cat.Refused, refusal(b.ID, []string{err.Error()}))
			continue
		}
		cat.add(m, Installed{Granted: slices.Clone(m.Permissions), Enabled: true}, res, true)
	}
	for _, id := range reg.IDs {
		in := reg.Plugins[id]
		if !in.Enabled || IsBuiltin(id) {
			continue
		}
		m, err := read(id)
		if err != nil {
			cat.Refused = append(cat.Refused, refusal(id, []string{err.Error()}))
			continue
		}
		if m.ID != id {
			cat.Refused = append(cat.Refused, refusal(id, []string{fmt.Sprintf("its manifest says id %s, but it is installed as %s", m.ID, id)}))
			continue
		}
		cat.add(m, in, res, false)
	}
	return cat
}

// add checks m installed as in and adds it to c, or lists it as refused.
func (c *Catalogue) add(m *Manifest, in Installed, res Reserved, builtin bool) {
	var fatal []string
	dropped := map[string]Problem{}
	for _, p := range Check(m, in, *c, res) {
		if p.Refuses {
			fatal = append(fatal, p.Message)
		} else {
			dropped[p.What()] = p
		}
	}
	if len(fatal) > 0 {
		c.Refused = append(c.Refused, refusal(m.ID, fatal))
		return
	}
	p := accept(m, in, dropped, c)
	p.Builtin = builtin
	c.Plugins = append(c.Plugins, p)
}

func refusal(id string, reasons []string) Refusal {
	first, _, _ := strings.Cut(reasons[0], "\n")
	return Refusal{ID: id, Reason: first, Detail: strings.Join(reasons, "\n")}
}

// accept is m's plugin without the items in dropped, which it logs to cat.
// A key or selection whose command was dropped goes too.
func accept(m *Manifest, in Installed, dropped map[string]Problem, cat *Catalogue) Plugin {
	p := Plugin{Manifest: m, Installed: in, Panels: slices.Clone(m.Panels), Spaces: slices.Clone(m.Spaces), Lists: slices.Clone(m.Lists)}
	drop := func(pr Problem) {
		cat.Dropped = append(cat.Dropped, Drop{Plugin: m.ID, What: pr.What(), Reason: pr.Message, ByInOut: pr.ByInOut})
	}
	// Report in the order the manifest lists things: keys, commands, tools.
	for _, k := range m.Keys {
		if pr, ok := dropped["key "+k.Key]; ok {
			drop(pr)
		}
	}
	for _, cmd := range m.Commands {
		if pr, ok := dropped["command "+cmd.ID]; ok {
			drop(pr)
		} else {
			p.Commands = append(p.Commands, cmd)
		}
	}
	for _, t := range m.MCPTools {
		if pr, ok := dropped["tool "+t.Name]; ok {
			drop(pr)
		} else {
			p.Tools = append(p.Tools, t)
		}
	}
	for _, k := range m.Keys {
		if _, gone := dropped["key "+k.Key]; gone {
			continue
		}
		if cmdDrop, gone := dropped["command "+k.Command]; gone {
			cat.Dropped = append(cat.Dropped, Drop{Plugin: m.ID, What: "key " + k.Key,
				Reason: fmt.Sprintf("its command %s was dropped", k.Command), ByInOut: cmdDrop.ByInOut})
			continue
		}
		p.Keys = append(p.Keys, k)
	}
	for _, sel := range m.Selections {
		if cmdDrop, gone := dropped["command "+sel.Command]; gone {
			cat.Dropped = append(cat.Dropped, Drop{Plugin: m.ID, What: "selection key " + sel.Key,
				Reason: fmt.Sprintf("its command %s was dropped", sel.Command), ByInOut: cmdDrop.ByInOut})
			continue
		}
		p.Selections = append(p.Selections, sel)
	}
	return p
}
