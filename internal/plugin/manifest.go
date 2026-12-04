// Package plugin reads and checks plugin manifests, and (in later files) runs
// the plugins they describe.
package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/AaronMachin/inout/internal/keys"
)

const (
	// ManifestFile is the manifest's name at the root of a plugin's folder.
	ManifestFile = "inout-plugin.toml"
	// SchemaVersion is the manifest format this build reads.
	SchemaVersion = 1
	// APILevel is the plugin API level this build serves, and APICompatible
	// the lowest level a plugin may ask for.
	APILevel      = 1
	APICompatible = 1
)

// Manifest is an inout-plugin.toml. Dir is the folder it was read from.
type Manifest struct {
	Schema      int      `toml:"schema"`
	ID          string   `toml:"id"`
	Name        string   `toml:"name"`
	Version     string   `toml:"version"`
	Description string   `toml:"description"`
	Authors     []string `toml:"authors"`
	Repository  string   `toml:"repository"`
	API         int      `toml:"api"`
	Activation  []string `toml:"activation"`
	Permissions []string `toml:"permissions"`
	Run         struct {
		Command []string          `toml:"command"`
		Env     map[string]string `toml:"env"`
	} `toml:"run"`
	Build struct {
		Command []string `toml:"command"`
	} `toml:"build"`
	Commands    []Command    `toml:"commands"`
	Keys        []Key        `toml:"keys"`
	Panels      []Panel      `toml:"panels"`
	Decorations []Decoration `toml:"decorations"`
	MCPTools    []Tool       `toml:"mcpTools"`
	// ClaudeHooks are Claude Code hooks the plugin runs itself (see
	// inout plugin-hook).
	ClaudeHooks []ClaudeHook `toml:"claudeHooks"`
	// Instructions is a path inside the plugin's folder to a file of text for
	// Claude, read at load into InstructionsText.
	Instructions string `toml:"instructions"`

	InstructionsText string `toml:"-"`
	Dir              string `toml:"-"`
}

// Command is an entry in the palette. Panel, when set, makes running it show
// or hide that panel.
type Command struct {
	ID    string `toml:"id"`
	Title string `toml:"title"`
	When  When   `toml:"when"`
	Panel string `toml:"panel"`
}

// Key binds a key to one of the plugin's commands.
type Key struct {
	Key     string `toml:"key"`
	Command string `toml:"command"`
	When    When   `toml:"when"`
}

// Panel is a program docked beside a tab. PerWindow runs it once for each
// window that docks it, rather than once shared by every window.
type Panel struct {
	ID        string   `toml:"id"`
	Title     string   `toml:"title"`
	Command   []string `toml:"command"`
	Dock      string   `toml:"dock"`
	Width     string   `toml:"width"`
	PerWindow bool     `toml:"perWindow"`
}

// Decoration declares a slot the plugin writes.
type Decoration struct {
	Slot string `toml:"slot"`
}

// Tool is a tool added to inout mcp. Schema is the parsed InputSchema file.
type Tool struct {
	Name        string `toml:"name"`
	Description string `toml:"description"`
	InputSchema string `toml:"inputSchema"`

	Schema json.RawMessage `toml:"-"`
}

// ClaudeHook is a command InOut runs for a Claude Code hook event in an
// InOut tab. Matcher, when set, must equal the tool's name (tool_name) for
// it to run. Timeout is in seconds.
type ClaudeHook struct {
	Event   string   `toml:"event"`
	Matcher string   `toml:"matcher"`
	Command []string `toml:"command"`
	Timeout int      `toml:"timeout"`
}

// ClaudeHookEvents are the events a plugin's hook can be for.
var ClaudeHookEvents = []string{"PreToolUse", "Stop", "SessionStart"}

// Timeouts a claudeHooks entry may ask for, in seconds, and the one it gets
// when it says nothing.
const (
	MaxHookTimeout     = 30
	DefaultHookTimeout = 10
)

// When is a context, or a list of contexts that must all hold. In the file it
// is a string or a list of strings.
type When []string

func (w *When) UnmarshalTOML(v any) error {
	switch v := v.(type) {
	case string:
		*w = When{v}
	case []any:
		out := make(When, 0, len(v))
		for _, e := range v {
			s, ok := e.(string)
			if !ok {
				return fmt.Errorf("when: want a string or a list of strings, got %v in the list", e)
			}
			out = append(out, s)
		}
		*w = out
	default:
		return fmt.Errorf("when: want a string or a list of strings, got %v", v)
	}
	return nil
}

// Permissions are the eleven a manifest may ask for, in the order the spec
// lists them.
var Permissions = []string{
	"tabs.read", "tabs.read-screen", "tabs.write", "tabs.input", "tabs.decorate",
	"claude.events", "claude.tools", "claude.deliver", "claude.hooks", "ui.notify", "ui.popup",
}

// Slots are the places a plugin can write text.
var Slots = []string{"tab.badge", "strip", "topbar"}

// EventPermission is every event a plugin can subscribe to, with the
// permission that allows it.
var EventPermission = map[string]string{
	"tab/opened":              "tabs.read",
	"tab/changed":             "tabs.read",
	"tab/closed":              "tabs.read",
	"window/focus":            "tabs.read",
	"claude/state":            "tabs.read",
	"claude/sessionStart":     "claude.events",
	"claude/userPromptSubmit": "claude.events",
	"claude/notification":     "claude.events",
	"claude/postToolUse":      "claude.events",
	"claude/stop":             "claude.events",
	"claude/sessionEnd":       "claude.events",
}

// Events are the names in EventPermission, sorted.
var Events = func() []string {
	names := make([]string, 0, len(EventPermission))
	for n := range EventPermission {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}()

// Styles are the theme colours a decoration can use.
var Styles = []string{"muted", "accent", "needs-you", "working", "done", "running"}

var staticContexts = []string{"tab.claude", "tab.shell", "tab.needs-you", "float"}

var (
	idPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	widthColumn = regexp.MustCompile(`^[0-9]+$`)
	toolName    = regexp.MustCompile(`^[a-z0-9_-]+$`)
)

// MCPToolPrefix is what Claude Code puts before every inout mcp tool's name.
const MCPToolPrefix = "mcp__inout__"

// validDottedID is a plugin id, or a plugin id and ".<name>".
func validDottedID(s string) bool {
	id, name, dotted := strings.Cut(s, ".")
	return idPattern.MatchString(id) && (!dotted || namePattern.MatchString(name))
}

// ValidContext reports whether c is a context a command or key can name.
func ValidContext(c string) bool {
	if slices.Contains(staticContexts, c) {
		return true
	}
	rest, ok := strings.CutPrefix(c, "panel.")
	if !ok {
		return false
	}
	for _, suffix := range []string{".open", ".focused"} {
		if id, ok := strings.CutSuffix(rest, suffix); ok {
			return validDottedID(id)
		}
	}
	return false
}

// Read reads dir/inout-plugin.toml and checks it.
func Read(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return nil, err
	}
	m, err := Parse(data, dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, ManifestFile), err)
	}
	return m, nil
}

// Parse decodes and checks a manifest, reading its input schemas from dir.
func Parse(data []byte, dir string) (*Manifest, error) {
	return ParseFS(data, dir, os.DirFS(dir))
}

// ParseFS is Parse with the input schemas read from files, so a manifest
// compiled into the binary can name schema files that are too.
func ParseFS(data []byte, dir string, files fs.FS) (*Manifest, error) {
	return parseFS(data, dir, files, nil)
}

// parseFS is ParseFS with run, when it isn't nil, as the run command
// whatever the manifest says, set before the checks.
func parseFS(data []byte, dir string, files fs.FS, run []string) (*Manifest, error) {
	return parseManifest(data, dir, files, run, true)
}

// ReadManifest is Read without reading the input schemas or the instructions
// file: the manifest alone, decoded and checked. For commands that run often
// and need nothing else.
func ReadManifest(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return nil, err
	}
	m, err := parseManifest(data, dir, nil, nil, false)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, ManifestFile), err)
	}
	return m, nil
}

// parseManifest decodes and checks a manifest, and with withFiles reads its
// input schemas and instructions from files.
func parseManifest(data []byte, dir string, files fs.FS, run []string, withFiles bool) (*Manifest, error) {
	var m Manifest
	meta, err := toml.Decode(string(data), &m)
	if err != nil {
		return nil, err
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("unknown field %s", undecoded[0])
	}
	m.Dir = dir
	if run != nil {
		m.Run.Command = run
	}
	if err := m.check(); err != nil {
		return nil, err
	}
	if !withFiles {
		return &m, nil
	}
	if err := m.readSchemas(files); err != nil {
		return nil, err
	}
	if err := m.readInstructions(files); err != nil {
		return nil, err
	}
	return &m, nil
}

func (m *Manifest) check() error {
	if m.Schema != SchemaVersion {
		return fmt.Errorf("schema %d: this InOut knows %d", m.Schema, SchemaVersion)
	}
	if !idPattern.MatchString(m.ID) {
		return fmt.Errorf("id %q: use lowercase letters, digits and -, starting with a letter, at most 32 characters", m.ID)
	}
	if strings.HasPrefix(m.ID, "builtin-") {
		return fmt.Errorf("id %q: ids starting builtin- are kept for InOut's own plugins", m.ID)
	}
	if m.Name == "" {
		return errors.New("name is missing")
	}
	if m.Version == "" {
		return errors.New("version is missing")
	}
	if m.API < 1 {
		return fmt.Errorf("api %d: give the lowest plugin API level it needs, 1 or more", m.API)
	}
	if len(m.Run.Command) == 0 {
		return errors.New("run.command is missing")
	}
	for _, a := range m.Activation {
		if err := checkActivation(a); err != nil {
			return err
		}
		if ev, ok := strings.CutPrefix(a, "event:"); ok && !slices.Contains(m.Permissions, EventPermission[ev]) {
			return fmt.Errorf("activation %q: %s needs the %s permission, which it doesn't declare", a, ev, EventPermission[ev])
		}
	}
	for _, p := range m.Permissions {
		if !slices.Contains(Permissions, p) {
			return fmt.Errorf("permission %q: want one of %s", p, strings.Join(Permissions, ", "))
		}
	}
	return errors.Join(m.checkPanels(), m.checkCommands(), m.checkKeys(), m.checkDecorations(), m.checkTools(), m.checkClaudeHooks())
}

func checkActivation(a string) error {
	if a == "startup" {
		return nil
	}
	kind, arg, ok := strings.Cut(a, ":")
	if ok && arg != "" {
		switch kind {
		case "command", "panel", "tool":
			return nil
		case "event":
			if _, known := EventPermission[arg]; known {
				return nil
			}
			return fmt.Errorf("activation %q: no event %s (events are %s)", a, arg, strings.Join(Events, ", "))
		}
	}
	return fmt.Errorf("activation %q: want startup, command:<id>, panel:<id>, tool:<name> or event:<name>", a)
}

// checkOwnID checks an id that must be the plugin's id or start with "<id>.".
func (m *Manifest) checkOwnID(what, id string) error {
	if id != m.ID && !strings.HasPrefix(id, m.ID+".") {
		return fmt.Errorf("%s id %q must be %q or start with %q", what, id, m.ID, m.ID+".")
	}
	if !validDottedID(id) {
		return fmt.Errorf("%s id %q: use lowercase letters, digits and - after the dot", what, id)
	}
	return nil
}

func (m *Manifest) checkPanels() error {
	seen := map[string]bool{}
	for i := range m.Panels {
		p := &m.Panels[i]
		if err := m.checkOwnID("panel", p.ID); err != nil {
			return err
		}
		if seen[p.ID] {
			return fmt.Errorf("panel %q is declared twice", p.ID)
		}
		seen[p.ID] = true
		if p.Title == "" {
			return fmt.Errorf("panel %q: title is missing", p.ID)
		}
		if len(p.Command) == 0 {
			return fmt.Errorf("panel %q: command is missing", p.ID)
		}
		if p.Dock == "" {
			p.Dock = "right"
		}
		if p.Dock != "right" {
			return fmt.Errorf("panel %q: dock %q: right is the only place for now", p.ID, p.Dock)
		}
		if p.Width == "" {
			p.Width = "40%"
		}
		if !validWidth(p.Width) {
			return fmt.Errorf("panel %q: width %q: give columns (48) or a share of the window (40%%)", p.ID, p.Width)
		}
	}
	return nil
}

func validWidth(w string) bool {
	if n, ok := strings.CutSuffix(w, "%"); ok {
		v, err := strconv.Atoi(n)
		return err == nil && widthColumn.MatchString(n) && v >= 1 && v <= 100
	}
	v, err := strconv.Atoi(w)
	return err == nil && widthColumn.MatchString(w) && v >= 1
}

func (m *Manifest) hasPanel(id string) bool {
	return slices.ContainsFunc(m.Panels, func(p Panel) bool { return p.ID == id })
}

func (m *Manifest) checkWhen(what string, w When) error {
	for _, c := range w {
		if !ValidContext(c) {
			return fmt.Errorf("%s: when %q is not a context (see the manifest's list)", what, c)
		}
	}
	return nil
}

func (m *Manifest) checkCommands() error {
	seen := map[string]bool{}
	for _, c := range m.Commands {
		if err := m.checkOwnID("command", c.ID); err != nil {
			return err
		}
		if seen[c.ID] {
			return fmt.Errorf("command %q is declared twice", c.ID)
		}
		seen[c.ID] = true
		if c.Title == "" {
			return fmt.Errorf("command %q: title is missing", c.ID)
		}
		if err := m.checkWhen("command "+c.ID, c.When); err != nil {
			return err
		}
		if c.Panel != "" && !m.hasPanel(c.Panel) {
			return fmt.Errorf("command %q: panel %s isn't one of this plugin's", c.ID, c.Panel)
		}
	}
	return nil
}

func (m *Manifest) checkKeys() error {
	for _, k := range m.Keys {
		name, after := strings.CutPrefix(k.Key, "prefix ")
		if !keys.ValidName(name) {
			return fmt.Errorf("key %q isn't a key name the keys setting accepts", k.Key)
		}
		if !after {
			if err := CheckDirectKey(name); err != nil {
				return err
			}
		}
		if !slices.ContainsFunc(m.Commands, func(c Command) bool { return c.ID == k.Command }) {
			return fmt.Errorf("key %q: command %q isn't its own", k.Key, k.Command)
		}
		if err := m.checkWhen("key "+k.Key, k.When); err != nil {
			return err
		}
	}
	return nil
}

// CheckDirectKey refuses a direct key a plugin can't have: one without
// ctrl, alt or cmd (super), which would take ordinary typing from every
// tab, and ctrl+c, which stops what runs in a tab. Shift alone doesn't
// count. key is a name keys.ValidName accepts.
func CheckDirectKey(key string) error {
	if key == "ctrl+c" {
		return fmt.Errorf("key %q stops what runs in a tab; a plugin can't have it", key)
	}
	parts := strings.Split(key, "+")
	for _, mod := range parts[:len(parts)-1] {
		if mod == "ctrl" || mod == "alt" || mod == "super" {
			return nil
		}
	}
	return fmt.Errorf("key %q is ordinary typing; a plugin's direct key needs ctrl, alt or cmd", key)
}

func (m *Manifest) checkDecorations() error {
	for _, d := range m.Decorations {
		if !slices.Contains(Slots, d.Slot) {
			return fmt.Errorf("slot %q: want one of %s", d.Slot, strings.Join(Slots, ", "))
		}
	}
	if len(m.Decorations) > 0 && !slices.Contains(m.Permissions, "tabs.decorate") {
		return errors.New("[[decorations]] needs the tabs.decorate permission")
	}
	return nil
}

func (m *Manifest) checkTools() error {
	seen := map[string]bool{}
	for _, t := range m.MCPTools {
		if !strings.HasPrefix(t.Name, m.ID+"_") {
			return fmt.Errorf("tool %q: names start with %s_", t.Name, m.ID)
		}
		if !toolName.MatchString(t.Name) {
			return fmt.Errorf("tool %q: a name is made of a-z, 0-9, _ and -", t.Name)
		}
		if len(MCPToolPrefix)+len(t.Name) > 64 {
			return fmt.Errorf("tool %q: Claude sees it as %s%s, which is longer than the 64 characters a tool name can have", t.Name, MCPToolPrefix, t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("tool %q is declared twice", t.Name)
		}
		seen[t.Name] = true
		if t.Description == "" {
			return fmt.Errorf("tool %q: description is missing", t.Name)
		}
		if t.InputSchema == "" {
			return fmt.Errorf("tool %q: inputSchema is missing", t.Name)
		}
	}
	if len(m.MCPTools) > 0 && !slices.Contains(m.Permissions, "claude.tools") {
		return errors.New("[[mcpTools]] needs the claude.tools permission")
	}
	return nil
}

func (m *Manifest) checkClaudeHooks() error {
	for i := range m.ClaudeHooks {
		h := &m.ClaudeHooks[i]
		if !slices.Contains(ClaudeHookEvents, h.Event) {
			return fmt.Errorf("claudeHooks event %q: want one of %s", h.Event, strings.Join(ClaudeHookEvents, ", "))
		}
		if len(h.Command) == 0 {
			return fmt.Errorf("claudeHooks %s: command is missing", h.Event)
		}
		if h.Timeout == 0 {
			h.Timeout = DefaultHookTimeout
		}
		if h.Timeout < 1 || h.Timeout > MaxHookTimeout {
			return fmt.Errorf("claudeHooks %s: timeout %d: give seconds, 1 to %d", h.Event, h.Timeout, MaxHookTimeout)
		}
	}
	if len(m.ClaudeHooks) > 0 && !slices.Contains(m.Permissions, "claude.hooks") {
		return errors.New("[[claudeHooks]] needs the claude.hooks permission")
	}
	return nil
}

func (m *Manifest) readSchemas(files fs.FS) error {
	for i := range m.MCPTools {
		t := &m.MCPTools[i]
		name := filepath.ToSlash(filepath.Clean(t.InputSchema))
		if !fs.ValidPath(name) {
			return fmt.Errorf("tool %q: inputSchema %s must be a path inside the plugin's folder", t.Name, t.InputSchema)
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return fmt.Errorf("tool %q: reading %s: %w", t.Name, t.InputSchema, err)
		}
		var top struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(data, &top); err != nil {
			return fmt.Errorf("tool %q: %s isn't JSON: %w", t.Name, t.InputSchema, err)
		}
		if top.Type != "object" {
			return fmt.Errorf(`tool %q: %s must have "type": "object" at its top level`, t.Name, t.InputSchema)
		}
		t.Schema = json.RawMessage(data)
	}
	return nil
}

// maxInstructions is the most text a plugin may tell Claude.
const maxInstructions = 8 << 10

func (m *Manifest) readInstructions(files fs.FS) error {
	if m.Instructions == "" {
		return nil
	}
	name := filepath.ToSlash(filepath.Clean(m.Instructions))
	if !fs.ValidPath(name) {
		return fmt.Errorf("instructions %s must be a path inside the plugin's folder", m.Instructions)
	}
	data, err := fs.ReadFile(files, name)
	if err != nil {
		return fmt.Errorf("reading instructions %s: %w", m.Instructions, err)
	}
	if len(data) > maxInstructions {
		return fmt.Errorf("instructions %s is over 8 KiB", m.Instructions)
	}
	m.InstructionsText = string(data)
	return nil
}

// Argv is cmd ready to run: an absolute first element as it is, one with a
// "/" joined to the plugin's folder, and a bare name left for PATH.
func (m *Manifest) Argv(cmd []string) []string {
	if len(cmd) == 0 {
		return nil
	}
	out := slices.Clone(cmd)
	if !filepath.IsAbs(out[0]) && strings.Contains(out[0], "/") {
		out[0] = filepath.Join(m.Dir, out[0])
	}
	return out
}
