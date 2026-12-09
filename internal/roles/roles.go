// Package roles reads roles: Claude Code agent files (Markdown with YAML
// frontmatter) with a few InOut fields of their own under `inout:`, which
// InOut turns into the `claude` command that starts a session as the role.
package roles

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Role is one role file.
type Role struct {
	Name, Description, Model string
	Tools, DisallowedTools   []string
	MCP                      []string // inout.mcp: MCP servers the role may call
	Plugins                  []string // inout.plugins: plugins left on; nil leaves every plugin as it is
	Label                    string   // inout.label: the name shown on the tab
	NoSkills                 bool     // inout.skills: false - no Skill tool, so no skills at all
	Prompt                   string   // the body
	Path                     string
}

// validName is a role's name: also its file name, so nothing that could
// leave the roles folder.
var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func checkName(name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("%q isn't a role name: use lower-case letters, digits and -", name)
	}
	return nil
}

// toolList is a tools field, written either as one line (`Read, Grep`, as
// Claude Code's agent files have it) or as a YAML list.
type toolList []string

func (l *toolList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*l = splitTools(n.Value)
		return nil
	case yaml.SequenceNode:
		var list []string
		if err := n.Decode(&list); err != nil {
			return err
		}
		*l = list
		return nil
	}
	return fmt.Errorf("line %d: tools must be a line like \"Read, Grep\" or a list", n.Line)
}

// splitTools splits a tools line at its commas, except those inside
// brackets, which belong to a rule such as `Bash(ls -a, -l)`.
func splitTools(line string) []string {
	var tools []string
	depth, start := 0, 0
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			tools = append(tools, s)
		}
	}
	for i, c := range line {
		switch c {
		case '(':
			depth++
		case ')':
			depth = max(depth-1, 0)
		case ',':
			if depth == 0 {
				add(line[start:i])
				start = i + 1
			}
		}
	}
	add(line[start:])
	return tools
}

type frontmatter struct {
	Name            string   `yaml:"name"`
	Description     string   `yaml:"description"`
	Model           string   `yaml:"model"`
	Tools           toolList `yaml:"tools"`
	DisallowedTools toolList `yaml:"disallowedTools"`
	InOut           struct {
		MCP     []string `yaml:"mcp"`
		Plugins []string `yaml:"plugins"`
		Label   string   `yaml:"label"`
		Skills  *bool    `yaml:"skills"`
	} `yaml:"inout"`
}

// fields is every frontmatter field a role may have: InOut's own, then the
// other fields of a Claude Code agent file. Those others are accepted, so an
// agent file can be used as a role as it is, but they stay in the file only:
// the command is built from InOut's fields alone, and a role written by
// Claude can't give itself hooks or a permission mode that way.
var fields = []string{"name", "description", "model", "tools", "disallowedTools", "inout",
	"color", "permissionMode", "maxTurns", "skills", "mcpServers", "hooks", "memory",
	"background", "effort", "isolation", "initialPrompt"}

// inoutFields is every field under `inout:`.
var inoutFields = []string{"mcp", "plugins", "label", "skills"}

// checkFields refuses a field a role can't have, at the top level or under
// `inout:`, so a misspelt field isn't skipped without a word.
func checkFields(doc *yaml.Node) error {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil
	}
	top := doc.Content[0]
	if top.Kind != yaml.MappingNode {
		return errors.New("the frontmatter must be fields, one per line")
	}
	for i := 0; i+1 < len(top.Content); i += 2 {
		key, val := top.Content[i].Value, top.Content[i+1]
		if !slices.Contains(fields, key) {
			return fmt.Errorf("line %d: a role has no field %q", top.Content[i].Line, key)
		}
		if key != "inout" || val.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(val.Content); j += 2 {
			if k := val.Content[j].Value; !slices.Contains(inoutFields, k) {
				return fmt.Errorf("line %d: inout has no field %q", val.Content[j].Line, k)
			}
		}
	}
	return nil
}

// parse reads a role file's content.
func parse(content string) (Role, error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	rest, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		return Role{}, errors.New("a role starts with a --- line, then its frontmatter")
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		head, ok = strings.CutSuffix(rest, "\n---")
		if !ok {
			return Role{}, errors.New("the frontmatter has no closing --- line")
		}
	}
	var doc yaml.Node
	if err := yaml.NewDecoder(strings.NewReader(head)).Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return Role{}, fmt.Errorf("the frontmatter: %w", err)
	}
	if err := checkFields(&doc); err != nil {
		return Role{}, fmt.Errorf("the frontmatter: %w", err)
	}
	var fm frontmatter
	if doc.Kind != 0 {
		if err := doc.Decode(&fm); err != nil {
			return Role{}, fmt.Errorf("the frontmatter: %w", err)
		}
	}
	r := Role{
		Name: fm.Name, Description: strings.TrimSpace(fm.Description), Model: fm.Model,
		Tools: fm.Tools, DisallowedTools: fm.DisallowedTools,
		MCP: fm.InOut.MCP, Plugins: fm.InOut.Plugins, Label: fm.InOut.Label,
		Prompt:   strings.TrimSpace(body),
		NoSkills: fm.InOut.Skills != nil && !*fm.InOut.Skills,
	}
	switch {
	case r.Name == "":
		return Role{}, errors.New("the frontmatter has no name")
	case r.Description == "":
		return Role{}, errors.New("the frontmatter has no description")
	case r.Prompt == "":
		return Role{}, errors.New("the role has no prompt after its frontmatter")
	case len(r.MCP) > 0 && len(r.Tools) == 0:
		// With no tools listed the role has every tool, MCP ones included,
		// and an MCP server can only be chosen by listing tools.
		return Role{}, errors.New("inout.mcp only limits MCP servers when tools are listed too")
	case r.NoSkills && len(r.Tools) == 0:
		return Role{}, errors.New("inout.skills: false only takes skills away when tools are listed too")
	case r.NoSkills && slices.Contains(r.Tools, "Skill"):
		return Role{}, errors.New("inout.skills is false but tools has Skill")
	}
	if err := checkName(r.Name); err != nil {
		return Role{}, err
	}
	return r, nil
}

func file(dir, name string) string { return filepath.Join(dir, name+".md") }

// Load reads role name from dir.
func Load(dir, name string) (Role, error) {
	if err := checkName(name); err != nil {
		return Role{}, err
	}
	path := file(dir, name)
	b, err := os.ReadFile(path)
	if err != nil {
		return Role{}, err
	}
	r, err := parse(string(b))
	if err != nil {
		return Role{}, fmt.Errorf("%s: %w", path, err)
	}
	if r.Name != name {
		return Role{}, fmt.Errorf("%s: its name field says %q", path, r.Name)
	}
	r.Path = path
	return r, nil
}

// List is every role in dir, by name. A file that isn't a role is left out
// and named in the error; the rest are still returned.
func List(dir string) ([]Role, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var (
		list []Role
		errs []error
	)
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || e.IsDir() {
			continue
		}
		r, err := Load(dir, name)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		list = append(list, r)
	}
	slices.SortFunc(list, func(a, b Role) int { return strings.Compare(a.Name, b.Name) })
	return list, errors.Join(errs...)
}

// Harness is the harness's role. A tab with it may read every tab, so only
// InstallBuiltins writes its file: Write refuses the name even when the file
// has gone.
const Harness = "harness"

// Write saves content as role name in dir, once it parses as a role of that
// name. It never replaces a role that is there, and never writes Harness.
func Write(dir, name, content string) (Role, error) {
	if err := checkName(name); err != nil {
		return Role{}, err
	}
	if name == Harness {
		return Role{}, errors.New("the harness role is InOut's own and can't be written")
	}
	r, err := parse(content)
	if err != nil {
		return Role{}, err
	}
	if r.Name != name {
		return Role{}, fmt.Errorf("its name field says %q, not %q", r.Name, name)
	}
	if err := writeNew(dir, file(dir, name), []byte(content)); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return Role{}, fmt.Errorf("a role called %s is already there", name)
		}
		return Role{}, err
	}
	r.Path = file(dir, name)
	return r, nil
}

// writeNew writes data to path, which must not be there yet.
func writeNew(dir, path string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

//go:embed builtin/*.md
var builtins embed.FS

// InstallBuiltins copies each role InOut ships into dir when no file of
// that name is there. It never replaces one, so A's edits stay.
func InstallBuiltins(dir string) error {
	files, err := fs.Glob(builtins, "builtin/*.md")
	if err != nil {
		return err
	}
	for _, f := range files {
		data, err := builtins.ReadFile(f)
		if err != nil {
			return err
		}
		err = writeNew(dir, filepath.Join(dir, filepath.Base(f)), data)
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// InstalledPlugins is the ids of the Claude Code plugins turned on now
// (`superpowers@claude-plugins-official`), the synced and built-in copies
// included. A variable so tests can give a fixed list.
var InstalledPlugins = claudePlugins

// claudePlugins asks `claude plugin list --json`: Claude Code's settings
// file doesn't list the synced and built-in plugins, and turning off only
// the ones it lists lets a synced copy load in their place. It is empty
// (and the reason logged) when claude can't be asked.
func claudePlugins() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "claude", "plugin", "list", "--json").Output()
	if err != nil {
		log.Printf("roles: couldn't list Claude Code's plugins, so a role's plugins aren't limited: %v", err)
		return nil
	}
	var list []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		log.Printf("roles: couldn't read Claude Code's plugin list, so a role's plugins aren't limited: %v", err)
		return nil
	}
	var ids []string
	for _, p := range list {
		if p.Enabled && p.ID != "" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// keeps reports whether the role leaves plugin id on. An entry is an id
// (`superpowers@synced`) or a plugin's name, which keeps every copy of it.
func (r Role) keeps(id string) bool {
	name, _, _ := strings.Cut(id, "@")
	return slices.Contains(r.Plugins, id) || slices.Contains(r.Plugins, name)
}

// agentTools is the agent's tools: none when the role lists none (it has
// every tool), otherwise the role's, then each MCP server as
// `mcp__<server>` (every tool on it), then Skill unless the role has no
// skills. Without Skill a session has no skills at all.
func (r Role) agentTools() []string {
	if len(r.Tools) == 0 {
		return nil
	}
	tools := slices.Clone(r.Tools)
	for _, s := range r.MCP {
		tools = append(tools, "mcp__"+s)
	}
	if !r.NoSkills && !slices.Contains(tools, "Skill") {
		tools = append(tools, "Skill")
	}
	return tools
}

// marshal is v as JSON without HTML escaping, so a prompt's < and & stay
// readable in the saved command.
func marshal(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err) // maps of strings and string lists always encode
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// isRule reports whether a tools entry is a rule for some uses of a tool,
// such as `Bash(git push:*)`, rather than a tool's name.
func isRule(entry string) bool { return strings.Contains(entry, "(") }

// splitDisallowed splits disallowedTools into the tools taken away whole
// (`Edit`) and the rules for some uses of a tool (`Bash(git push:*)`).
func (r Role) splitDisallowed() (tools, rules []string) {
	for _, e := range r.DisallowedTools {
		if isRule(e) {
			rules = append(rules, e)
		} else {
			tools = append(tools, e)
		}
	}
	return tools, rules
}

// Argv is the command that starts a Claude as this role, resuming session
// resume when it isn't "": `claude --agents <this role as JSON> --agent
// <name>`, then `--settings` with the role's deny rules and turning off
// every plugin the role doesn't keep (when it lists plugins), then `--resume
// <id>`. Claude Code keeps none of these across a resume, so every start
// passes them all.
//
// A disallowedTools rule such as `Bash(git push:*)` goes in the settings as
// a permission deny rule, not in the agent: in an agent's disallowedTools
// Claude Code takes the whole tool away for a rule, so the role would have
// no Bash at all. A deny rule refuses only the matching commands, for the
// session and its subagents.
func (r Role) Argv(resume string) []string {
	type agent struct {
		Description     string   `json:"description"`
		Prompt          string   `json:"prompt"`
		Model           string   `json:"model,omitempty"`
		Tools           []string `json:"tools,omitempty"`
		DisallowedTools []string `json:"disallowedTools,omitempty"`
	}
	disallowed, deny := r.splitDisallowed()
	agents := marshal(map[string]agent{r.Name: {r.Description, r.Prompt, r.Model, r.agentTools(), disallowed}})
	argv := []string{"claude", "--agents", agents, "--agent", r.Name}
	settings := map[string]any{}
	if len(deny) > 0 {
		settings["permissions"] = map[string]any{"deny": deny}
	}
	if r.Plugins != nil {
		off := map[string]bool{}
		for _, id := range InstalledPlugins() {
			if !r.keeps(id) {
				off[id] = false
			}
		}
		if len(off) > 0 {
			settings["enabledPlugins"] = off
		}
	}
	if len(settings) > 0 {
		argv = append(argv, "--settings", marshal(settings))
	}
	if resume != "" {
		argv = append(argv, "--resume", resume)
	}
	return argv
}

// Describe is the role in a line, for the tab popup: "Writer: Opus, tools
// Read Grep, MCP: Slack, Jira". Plugins only limit plugin skills, so a role
// that lists them says A's own skills are there too; a role with no skills
// says so.
func (r Role) Describe() string {
	label := r.Label
	if label == "" {
		label = r.Name
	}
	var parts []string
	if r.Model != "" {
		parts = append(parts, upperFirst(r.Model))
	}
	if len(r.Tools) == 0 {
		parts = append(parts, "all tools")
	} else {
		parts = append(parts, "tools "+strings.Join(r.Tools, " "))
	}
	if len(r.MCP) > 0 {
		var names []string
		for _, s := range r.MCP {
			names = append(names, strings.ReplaceAll(strings.TrimPrefix(s, "claude_ai_"), "_", " "))
		}
		parts = append(parts, "MCP: "+strings.Join(names, ", "))
	}
	switch {
	case r.NoSkills:
		parts = append(parts, "no skills")
	case len(r.Plugins) > 0:
		parts = append(parts, "plugins: "+strings.Join(r.Plugins, ", ")+" (and A's own skills)")
	}
	return label + ": " + strings.Join(parts, ", ")
}

func upperFirst(s string) string {
	c, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(c)) + s[n:]
}
