// Package roles reads roles: Claude Code agent files (Markdown with YAML
// frontmatter) with a few InOut fields of their own under `inout:`, which
// InOut turns into the `claude` command that starts a session as the role.
package roles

import (
	"bytes"
	"context"
	"crypto/sha256"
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

	"github.com/AaronMachin/inout/internal/agent"
	"gopkg.in/yaml.v3"

	"github.com/AaronMachin/inout/internal/perflog"
)

// Role is one role file.
type Role struct {
	Name, Description, Model string
	Plugins                  []string // inout.plugins: plugins left on; nil leaves every plugin as it is
	Agent                    string   // agent: the agent it's for, by id; "" for none named, which is Claude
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

type frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Model       string `yaml:"model"`
	Agent       string `yaml:"agent"`
	InOut       struct {
		Plugins []string `yaml:"plugins"`
		Label   string   `yaml:"label"`
	} `yaml:"inout"`
}

// fields is every frontmatter field a role may have: the ones InOut uses
// (name, description, model, agent, inout), then the other fields of a Claude Code
// agent file. Those others are accepted, so an agent file can be used as a
// role as it is, but they stay in the file only: the command is built from
// InOut's fields alone, and a role written by Claude can't give itself
// hooks or a permission mode that way. tools and disallowedTools are
// ignored the same way: every role is a full agent, and its prompt says
// what it mustn't do.
var fields = []string{"name", "description", "model", "agent", "inout",
	"tools", "disallowedTools", "color", "permissionMode", "maxTurns", "skills", "mcpServers",
	"hooks", "memory", "background", "effort", "isolation", "initialPrompt"}

// inoutFields is every field under `inout:`. mcp and skills used to limit a
// role's tools; they're still accepted, so older role files load, and
// ignored like tools and disallowedTools.
var inoutFields = []string{"plugins", "label", "mcp", "skills"}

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
		Name: fm.Name, Description: strings.TrimSpace(fm.Description), Model: fm.Model, Agent: strings.TrimSpace(fm.Agent),
		Plugins: fm.InOut.Plugins, Label: fm.InOut.Label,
		Prompt: strings.TrimSpace(body),
	}
	switch {
	case r.Name == "":
		return Role{}, errors.New("the frontmatter has no name")
	case r.Description == "":
		return Role{}, errors.New("the frontmatter has no description")
	case r.Prompt == "":
		return Role{}, errors.New("the role has no prompt after its frontmatter")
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

// Parse reads content as the role called name, which has no Path.
func Parse(name, content string) (Role, error) {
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
	return r, nil
}

// Harness is the harness's role. A tab with it may read every tab, so only
// InstallBuiltins writes its file: Write refuses the name even when the file
// has gone.
const Harness = "harness"

// Write saves content as role name in dir, once it parses as a role of that
// name. It never replaces a role that is there, and never writes Harness.
func Write(dir, name, content string) (Role, error) {
	if name == Harness {
		return Role{}, errors.New("the harness role is InOut's own and can't be written")
	}
	r, err := Parse(name, content)
	if err != nil {
		return Role{}, err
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

// shipped has a line for every version of each role InOut has shipped: its
// name and the SHA-256 of its file. InstallBuiltins never replaces a file, so
// one nobody changed can be any of them.
//
//go:embed shipped.txt
var shipped string

// Shipped reports whether content is a version of role name that InOut
// shipped, so not one the user wrote or changed.
func Shipped(name string, content []byte) bool {
	return slices.Contains(strings.Split(shipped, "\n"), shippedLine(name, content))
}

func shippedLine(name string, content []byte) string {
	return fmt.Sprintf("%s %x", name, sha256.Sum256(content))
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
	defer perflog.Ran("claude")()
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

// pluginsOff is the plugins on now that the role doesn't keep. A role that
// lists none leaves them all as they are, and Claude isn't asked.
func (r Role) pluginsOff() []string {
	if r.Plugins == nil {
		return nil
	}
	var off []string
	for _, id := range InstalledPlugins() {
		if !r.keeps(id) {
			off = append(off, id)
		}
	}
	return off
}

// Pick is the agent and model the role asks for.
func (r Role) Pick() agent.Pick { return agent.Pick{Agent: r.Agent, Model: r.Model} }

// ForAgent is the role as d is given it. Claude is only asked for its plugins
// when d can turn them off, as that can take seconds.
func (r Role) ForAgent(d agent.Definition) agent.Role {
	out := agent.Role{Agent: r.Agent, Name: r.Name, Description: r.Description, Text: r.Prompt, Model: r.Model}
	if d.Can(agent.RolePlugins) {
		out.PluginsOff = r.pluginsOff()
	}
	return out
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
// <name>`, then, when the role lists plugins, `--settings` turning off every
// plugin it doesn't keep, then `--resume <id>`. Claude Code keeps none of
// these across a resume, so every start passes them all.
//
// The agent is the role's description, prompt and model only: every role is
// a full agent, with no tools taken away on top of what Claude Code gives.
//
// A model the role gives for another agent is left out.
func (r Role) Argv(resume string) []string {
	model := r.Model
	if r.Agent != "" && r.Agent != agent.Default {
		model = ""
	}
	type agent struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
		Model       string `json:"model,omitempty"`
	}
	agents := marshal(map[string]agent{r.Name: {r.Description, r.Prompt, model}})
	argv := []string{"claude", "--agents", agents, "--agent", r.Name}
	settings := map[string]any{}
	if ids := r.pluginsOff(); len(ids) > 0 {
		off := map[string]bool{}
		for _, id := range ids {
			off[id] = false
		}
		settings["enabledPlugins"] = off
	}
	if len(settings) > 0 {
		argv = append(argv, "--settings", marshal(settings))
	}
	if resume != "" {
		argv = append(argv, "--resume", resume)
	}
	return argv
}

// Describe is the role in a line, for the tab popup: "Writer: Opus, all
// tools, plugins: decisions (and A's own skills)". Every role has every tool;
// plugins only limit plugin skills, so a role that lists them says A's own
// skills are there too.
func (r Role) Describe() string {
	label := r.Label
	if label == "" {
		label = r.Name
	}
	var parts []string
	if r.Model != "" {
		parts = append(parts, upperFirst(r.Model))
	}
	parts = append(parts, "all tools")
	if len(r.Plugins) > 0 {
		parts = append(parts, "plugins: "+strings.Join(r.Plugins, ", ")+" (and A's own skills)")
	}
	return label + ": " + strings.Join(parts, ", ")
}

func upperFirst(s string) string {
	c, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(c)) + s[n:]
}
