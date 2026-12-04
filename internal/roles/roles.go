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
	} `yaml:"inout"`
}

// parse reads a role file's content. Any field it doesn't know is refused,
// so a Claude Code field InOut would leave out of the command isn't dropped
// without a word.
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
	var fm frontmatter
	dec := yaml.NewDecoder(strings.NewReader(head))
	dec.KnownFields(true)
	if err := dec.Decode(&fm); err != nil && !errors.Is(err, io.EOF) {
		return Role{}, fmt.Errorf("the frontmatter: %w", err)
	}
	r := Role{
		Name: fm.Name, Description: strings.TrimSpace(fm.Description), Model: fm.Model,
		Tools: fm.Tools, DisallowedTools: fm.DisallowedTools,
		MCP: fm.InOut.MCP, Plugins: fm.InOut.Plugins, Label: fm.InOut.Label,
		Prompt: strings.TrimSpace(body),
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

// Write saves content as role name in dir, once it parses as a role of that
// name. It never replaces a role that is there.
func Write(dir, name, content string) (Role, error) {
	if err := checkName(name); err != nil {
		return Role{}, err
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

// agentTools is the agent's tools: the role's, then each MCP server as
// `mcp__<server>`, which lets the session call every tool on it.
func (r Role) agentTools() []string {
	tools := slices.Clone(r.Tools)
	for _, s := range r.MCP {
		tools = append(tools, "mcp__"+s)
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

// Argv is the command that starts a Claude as this role, resuming session
// resume when it isn't "": `claude --agents <this role as JSON> --agent
// <name>`, then `--settings` turning off every plugin the role doesn't keep
// (when it lists plugins), then `--resume <id>`. Claude Code keeps none of
// these across a resume, so every start passes them all.
func (r Role) Argv(resume string) []string {
	type agent struct {
		Description     string   `json:"description"`
		Prompt          string   `json:"prompt"`
		Model           string   `json:"model,omitempty"`
		Tools           []string `json:"tools,omitempty"`
		DisallowedTools []string `json:"disallowedTools,omitempty"`
	}
	agents := marshal(map[string]agent{r.Name: {r.Description, r.Prompt, r.Model, r.agentTools(), r.DisallowedTools}})
	argv := []string{"claude", "--agents", agents, "--agent", r.Name}
	if r.Plugins != nil {
		off := map[string]bool{}
		for _, id := range InstalledPlugins() {
			if !r.keeps(id) {
				off[id] = false
			}
		}
		if len(off) > 0 {
			argv = append(argv, "--settings", marshal(map[string]any{"enabledPlugins": off}))
		}
	}
	if resume != "" {
		argv = append(argv, "--resume", resume)
	}
	return argv
}

// Describe is the role in a line, for the tab popup: "Writer: Opus, tools
// Read Grep, MCP: Slack, Jira". Plugins only limit plugin skills, so a role
// that lists them says A's own skills are there too.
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
	if len(r.Plugins) > 0 {
		parts = append(parts, "plugins: "+strings.Join(r.Plugins, ", ")+" (and A's own skills)")
	}
	return label + ": " + strings.Join(parts, ", ")
}

func upperFirst(s string) string {
	c, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(c)) + s[n:]
}
