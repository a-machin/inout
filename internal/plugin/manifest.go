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
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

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
	Spaces      []Space      `toml:"spaces"`
	Lists       []List       `toml:"lists"`
	Selections  []Selection  `toml:"selections"`
	Settings    []Setting    `toml:"settings"`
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
// or hide that panel, Space open or hide that space tab, and List drop that
// list. A command has at most one of the three.
type Command struct {
	ID    string `toml:"id"`
	Title string `toml:"title"`
	When  When   `toml:"when"`
	Panel string `toml:"panel"`
	Space string `toml:"space"`
	List  string `toml:"list"`
	// Typed offers the command as the palette's last row once something is
	// typed there ("✳ Ask Claude: “what you typed”"), and command/run then
	// has what was typed as text.
	Typed string `toml:"typed"`
	// Agents says an agent may run it without the user being asked, once the
	// user has agreed to that (see Plugin.AgentsMayRun).
	Agents bool `toml:"agents"`
	// AgentsText is what an agent has to give as text ("the line to add"),
	// which command/run then has. An agent can't run the command without it,
	// or give text to one that doesn't have this.
	AgentsText string `toml:"agentsText"`
}

// ForAgents is the ids of the commands m says agents may run unasked.
func (m *Manifest) ForAgents() []string {
	var out []string
	for _, c := range m.Commands {
		if c.Agents {
			out = append(out, c.ID)
		}
	}
	return out
}

// MaxTyped is how many characters a command's typed row title may have.
const MaxTyped = 30

// Key binds a key to one of the plugin's commands. Group is the group of the
// prefix menu a key after the prefix shows in, one of KeyGroups, or "" for
// Session for a built-in and Plugins for any other. The names in oldKeyGroups
// still load, and mean the same as "". A key
// "bar <k>", from when InOut had a tab bar, is checked and then left out of
// Manifest.Keys: it does nothing.
type Key struct {
	Key     string `toml:"key"`
	Command string `toml:"command"`
	When    When   `toml:"when"`
	Group   string `toml:"group"`
	// Label is the key's short label in the prefix menu, "" for the command's
	// title.
	Label string `toml:"label"`
}

// MaxKeyLabel is how many characters a key's or selection's label may have.
const MaxKeyLabel = 16

// checkKeyLabel checks a key's or selection's short label: at most
// MaxKeyLabel characters, on one line.
func checkKeyLabel(label string) error {
	if strings.ContainsFunc(label, unicode.IsControl) {
		return fmt.Errorf("label %q: give it one line", label)
	}
	if utf8.RuneCountInString(label) > MaxKeyLabel {
		return fmt.Errorf("label %q: give it at most %d characters", label, MaxKeyLabel)
	}
	return nil
}

// KeyGroups are the groups of the prefix menu a plugin's key can show in.
var KeyGroups = []string{string(keys.GroupGlobal), string(keys.GroupProject), string(keys.GroupSession), string(keys.GroupView)}

// oldKeyGroups are the groups from before the menu went by level, which a
// manifest may still name.
var oldKeyGroups = []string{"Tabs", "Claude"}

// Space is a kind of space tab: its program runs as a float of a tab.
// Title is its name in the space's row, Icon one character before it.
// Kind is "" or "space" for a space tab, or SpaceKindPopover for a popover
// float, which is Width columns by Height rows and has no icon, or
// SpaceKindTab for a permanent tab of the float Scope names, which belongs to
// no tab.
type Space struct {
	ID      string   `toml:"id"`
	Title   string   `toml:"title"`
	Kind    string   `toml:"kind"`
	Scope   string   `toml:"scope"`
	Width   int      `toml:"width"`
	Height  int      `toml:"height"`
	Icon    string   `toml:"icon"`
	Command []string `toml:"command"`
}

// SpaceKindPopover is the kind of a space that floats as a popover.
const SpaceKindPopover = "popover"

// SpaceKindTab is the kind of a space that is a permanent tab of one of the
// two floats: the global one with the scope ScopeGlobal, each project's with
// ScopeProject.
const (
	SpaceKindTab = "tab"
	ScopeGlobal  = "global"
	ScopeProject = "project"
)

// Tab reports whether the space is a permanent tab of a float rather than a
// space of a tab.
func (s Space) Tab() bool { return s.Kind == SpaceKindTab }

// Popover reports whether the space is a popover rather than a space tab.
func (s Space) Popover() bool { return s.Kind == SpaceKindPopover }

// Limits on a popover's size, in columns and rows.
const (
	minPopoverWidth  = 20
	maxPopoverWidth  = 200
	minPopoverHeight = 3
	maxPopoverHeight = 60
)

// List is a list the window drops, with rows the plugin sets. Empty is what
// it says with no rows, and Keys are its keys besides Enter. MarkKey is the
// key (one of Keys) a click on a row's mark picks the row with.
type List struct {
	ID      string    `toml:"id"`
	Title   string    `toml:"title"`
	Empty   string    `toml:"empty"`
	Keys    []ListKey `toml:"keys"`
	MarkKey string    `toml:"mark_key"`
	// Filter makes typing filter the rows on their text, and Groups are
	// what Tab cycles through after All.
	Filter bool        `toml:"filter"`
	Groups []ListGroup `toml:"groups"`
}

// ListGroup is one of a list's groups: rows with Group ID show under Label.
type ListGroup struct {
	ID    string `toml:"id"`
	Label string `toml:"label"`
}

// ListKey is a key in a dropped list. Stay keeps the list open after it.
type ListKey struct {
	Key   string `toml:"key"`
	Label string `toml:"label"`
	Stay  bool   `toml:"stay"`
}

// Selection is a key in copy mode that sends Command the selection.
type Selection struct {
	Key     string `toml:"key"`
	Command string `toml:"command"`
	// Label is the key's short label in copy mode's strip, "" for the
	// command's title.
	Label string `toml:"label"`
}

// Setting is a row on the settings page, saved under plugins.<id>.<Key>.
// Type is one of SettingTypes. Default is a bool, a string or an int64, as
// the type says, or nil.
type Setting struct {
	Key     string   `toml:"key"`
	Title   string   `toml:"title"`
	About   string   `toml:"about"`
	Type    string   `toml:"type"`
	Choices []string `toml:"choices"`
	Min     int      `toml:"min"`
	Max     int      `toml:"max"`
	Default any      `toml:"default"`
	// Shown says a text's value may be shown and kept, as a folder's may.
	// Without it the text could be a password, so it isn't. Runs says a text
	// is a program the plugin runs, so whoever approves a change is shown it.
	Shown bool `toml:"shown"`
	Runs  bool `toml:"runs"`
}

// SettingTypes are the kinds of settings row.
var SettingTypes = []string{"bool", "choice", "number", "text"}

// Limits on a space.
const maxSpaceTitle = 20

// Panel is a program shown in a float. PerWindow runs it once for each
// window that opens it, rather than once shared by every window.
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

// Permissions are the twelve a manifest may ask for, in the order the spec
// lists them.
var Permissions = []string{
	"tabs.read", "tabs.read-screen", "tabs.write", "tabs.input", "tabs.type", "tabs.decorate",
	"claude.events", "claude.tools", "claude.deliver", "claude.hooks", "ui.notify", "ui.popup",
}

// Slots are the places a plugin can write text.
var Slots = []string{"tab.badge", "tab.label", "strip", "topbar"}

// EventPermission is every event a plugin can subscribe to, with the
// permission that allows it.
var EventPermission = map[string]string{
	"tab/opened":              "tabs.read",
	"tab/changed":             "tabs.read",
	"tab/closed":              "tabs.read",
	"window/focus":            "tabs.read",
	"space/shown":             "tabs.read",
	"claude/state":            "tabs.read",
	"claude/sessionStart":     "claude.events",
	"claude/userPromptSubmit": "claude.events",
	"claude/notification":     "claude.events",
	"claude/postToolUse":      "claude.events",
	"claude/stop":             "claude.events",
	"claude/sessionEnd":       "claude.events",
	"theme/changed":           "", // colours are no secret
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

var staticContexts = []string{"tab.claude", "tab.shell", "tab.needs-you", "tab.mine", "float"}

var (
	idPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	widthColumn = regexp.MustCompile(`^[0-9]+$`)
	toolName    = regexp.MustCompile(`^[a-z0-9_-]+$`)
	settingKey  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]*$`)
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
		if m.API > APILevel {
			return nil, fmt.Errorf("it needs a newer InOut: it's made for plugin API %d, and this one has %d", m.API, APILevel)
		}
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
		if ev, ok := strings.CutPrefix(a, "event:"); ok && !permitted(m.Permissions, EventPermission[ev]) {
			return fmt.Errorf("activation %q: %s needs the %s permission, which it doesn't declare", a, ev, EventPermission[ev])
		}
	}
	for _, p := range m.Permissions {
		if !slices.Contains(Permissions, p) {
			return fmt.Errorf("permission %q: want one of %s", p, strings.Join(Permissions, ", "))
		}
	}
	return errors.Join(m.checkPanels(), m.checkSpaces(), m.checkLists(), m.checkPlaceIDs(), m.checkCommands(), m.checkKeys(),
		m.checkSelections(), m.checkSettings(), m.checkDecorations(), m.checkTools(), m.checkClaudeHooks())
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
		if p.Dock != "right" && p.Dock != "below" {
			return fmt.Errorf("panel %q: dock %q: right or below are the only places for now", p.ID, p.Dock)
		}
		if p.Dock == "below" && !p.PerWindow {
			return fmt.Errorf("panel %q: dock below needs perWindow, as it shows what its window is on", p.ID)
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

func (m *Manifest) hasSpace(id string) bool {
	return slices.ContainsFunc(m.Spaces, func(s Space) bool { return s.ID == id })
}

func (m *Manifest) hasList(id string) bool {
	return slices.ContainsFunc(m.Lists, func(l List) bool { return l.ID == id })
}

func (m *Manifest) hasCommand(id string) bool {
	return slices.ContainsFunc(m.Commands, func(c Command) bool { return c.ID == id })
}

func (m *Manifest) checkSpaces() error {
	for _, s := range m.Spaces {
		if err := m.checkOwnID("space", s.ID); err != nil {
			return err
		}
		if s.Title == "" {
			return fmt.Errorf("space %q: title is missing", s.ID)
		}
		if utf8.RuneCountInString(s.Title) > maxSpaceTitle {
			return fmt.Errorf("space %q: title %q: at most %d characters", s.ID, s.Title, maxSpaceTitle)
		}
		if s.Kind != "" && s.Kind != "space" && !s.Popover() && !s.Tab() {
			return fmt.Errorf("space %q: kind %q must be \"space\", \"popover\" or \"tab\"", s.ID, s.Kind)
		}
		if s.Tab() && s.Scope != ScopeGlobal && s.Scope != ScopeProject {
			return fmt.Errorf("space %q: scope %q: a tab's must be %q or %q", s.ID, s.Scope, ScopeGlobal, ScopeProject)
		}
		if !s.Tab() && s.Scope != "" {
			return fmt.Errorf("space %q: scope is only for a tab", s.ID)
		}
		if s.Popover() {
			if s.Width == 0 || s.Height == 0 {
				return fmt.Errorf("space %q: a popover needs width and height", s.ID)
			}
			if s.Width < minPopoverWidth || s.Width > maxPopoverWidth {
				return fmt.Errorf("space %q: width %d: must be %d to %d", s.ID, s.Width, minPopoverWidth, maxPopoverWidth)
			}
			if s.Height < minPopoverHeight || s.Height > maxPopoverHeight {
				return fmt.Errorf("space %q: height %d: must be %d to %d", s.ID, s.Height, minPopoverHeight, maxPopoverHeight)
			}
		} else {
			if s.Width != 0 || s.Height != 0 {
				return fmt.Errorf("space %q: width and height are only for a popover", s.ID)
			}
			if !oneSymbol(s.Icon) {
				return fmt.Errorf("space %q: icon %q must be one printable character, one or two columns wide", s.ID, s.Icon)
			}
		}
		if len(s.Command) == 0 {
			return fmt.Errorf("space %q: command is missing", s.ID)
		}
	}
	return nil
}

// oneSymbol reports whether s is one printable character (one grapheme,
// so an emoji with its joiners and variation selectors counts as one), one
// or two columns wide, like ⌗ or 📌.
func oneSymbol(s string) bool {
	if uniseg.GraphemeClusterCount(s) != 1 {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) && !unicode.In(r, unicode.Mn, unicode.Me) && r != '\u200d' {
			return false
		}
		if unicode.IsSpace(r) {
			return false
		}
	}
	w := ansi.StringWidth(s)
	return w == 1 || w == 2
}

func (m *Manifest) checkLists() error {
	for li, l := range m.Lists {
		if err := m.checkOwnID("list", l.ID); err != nil {
			return err
		}
		if l.Title == "" {
			return fmt.Errorf("list %q: title is missing", l.ID)
		}
		seen := map[string]bool{}
		for i, k := range l.Keys {
			if !keys.ValidName(k.Key) {
				return fmt.Errorf("list %q: key %q isn't a key name the keys setting accepts", l.ID, k.Key)
			}
			k.Key = keys.CanonKey(k.Key)
			l.Keys[i].Key = k.Key
			// A list that filters may take ctrl+p, the second key for up,
			// since its letters type and the arrows are how it moves.
			if keys.IsNavKey(k.Key, false) && !(l.Filter && k.Key == "ctrl+p") {
				return fmt.Errorf("list %q: key %q moves through the list or closes it, so a plugin can't have it", l.ID, k.Key)
			}
			if seen[k.Key] {
				return fmt.Errorf("list %q: key %q is declared twice", l.ID, k.Key)
			}
			seen[k.Key] = true
			if k.Label == "" {
				return fmt.Errorf("list %q: key %q: label is missing", l.ID, k.Key)
			}
		}
		for _, k := range l.Keys {
			// Typing goes to the filter, and Tab and shift+Tab to the
			// groups, so the list would never see such a key.
			if l.Filter && (k.Key == "space" || utf8.RuneCountInString(k.Key) == 1) {
				return fmt.Errorf("list %q: key %q types, and typing filters this list (filter = true)", l.ID, k.Key)
			}
			if l.Filter && (k.Key == "backspace" || k.Key == "ctrl+w" || k.Key == "alt+backspace") {
				return fmt.Errorf("list %q: key %q deletes from the filter of this list (filter = true)", l.ID, k.Key)
			}
			if len(l.Groups) > 0 && (k.Key == "tab" || k.Key == "shift+tab") {
				return fmt.Errorf("list %q: key %q moves between the list's groups", l.ID, k.Key)
			}
		}
		groups := map[string]bool{}
		for _, g := range l.Groups {
			if g.ID == "" {
				return fmt.Errorf("list %q: a group has no id", l.ID)
			}
			if g.Label == "" {
				return fmt.Errorf("list %q: group %q: label is missing", l.ID, g.ID)
			}
			if groups[g.ID] {
				return fmt.Errorf("list %q: group %q is declared twice", l.ID, g.ID)
			}
			groups[g.ID] = true
		}
		l.MarkKey = keys.CanonKey(l.MarkKey)
		m.Lists[li].MarkKey = l.MarkKey
		if l.MarkKey != "" && !seen[l.MarkKey] {
			return fmt.Errorf("list %q: mark_key %q must be one of the list's keys", l.ID, l.MarkKey)
		}
	}
	return nil
}

// checkPlaceIDs refuses a panel, space or list with the id of another: a
// window finds each by its id alone.
func (m *Manifest) checkPlaceIDs() error {
	seen := map[string]string{}
	add := func(kind, id string) error {
		if other, ok := seen[id]; ok && other != kind {
			return fmt.Errorf("id %q is declared twice, as a %s and a %s", id, other, kind)
		} else if ok {
			return fmt.Errorf("%s %q is declared twice", kind, id)
		}
		seen[id] = kind
		return nil
	}
	for _, p := range m.Panels {
		if err := add("panel", p.ID); err != nil {
			return err
		}
	}
	for _, s := range m.Spaces {
		if err := add("space", s.ID); err != nil {
			return err
		}
	}
	for _, l := range m.Lists {
		if err := add("list", l.ID); err != nil {
			return err
		}
	}
	return nil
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
		if c.Space != "" && !m.hasSpace(c.Space) {
			return fmt.Errorf("command %q: space %s isn't one of this plugin's", c.ID, c.Space)
		}
		if c.List != "" && !m.hasList(c.List) {
			return fmt.Errorf("command %q: list %s isn't one of this plugin's", c.ID, c.List)
		}
		if (c.Panel != "" && c.Space != "") || (c.Panel != "" && c.List != "") || (c.Space != "" && c.List != "") {
			return fmt.Errorf("command %q: give it one of panel, space and list, not more", c.ID)
		}
		if c.Agents && (c.Panel != "" || c.Space != "") {
			return fmt.Errorf("command %q: agents is for a command an agent can run, not one that opens a panel or a space", c.ID)
		}
		if c.AgentsText != "" {
			if c.Panel != "" || c.Space != "" || c.List != "" {
				return fmt.Errorf("command %q: agentsText is for a command the plugin runs itself, not one with panel, space or list", c.ID)
			}
			if strings.ContainsFunc(c.AgentsText, unicode.IsControl) || utf8.RuneCountInString(c.AgentsText) > MaxTyped {
				return fmt.Errorf("command %q: agentsText %q: give it one line of at most %d characters", c.ID, c.AgentsText, MaxTyped)
			}
		}
		if c.Typed != "" {
			if c.Panel != "" || c.Space != "" || c.List != "" {
				return fmt.Errorf("command %q: typed is for a command the plugin runs itself, not one with panel, space or list", c.ID)
			}
			if strings.ContainsFunc(c.Typed, unicode.IsControl) {
				return fmt.Errorf("command %q: typed %q: give it one line", c.ID, c.Typed)
			}
			if utf8.RuneCountInString(c.Typed) > MaxTyped {
				return fmt.Errorf("command %q: typed %q: at most %d characters", c.ID, c.Typed, MaxTyped)
			}
		}
	}
	return nil
}

func (m *Manifest) checkKeys() error {
	for i, k := range m.Keys {
		if bar, ok := strings.CutPrefix(k.Key, "bar "); ok {
			if !oneKey(bar) {
				return fmt.Errorf("key %q: after bar give one character, without ctrl, alt or cmd", k.Key)
			}
		} else {
			name, after := strings.CutPrefix(k.Key, "prefix ")
			if !keys.ValidName(name) {
				return fmt.Errorf("key %q isn't a key name the keys setting accepts", k.Key)
			}
			if !after {
				if err := CheckDirectKey(name); err != nil {
					return err
				}
			}
			// As a key press is named, for whatever compares the two.
			m.Keys[i].Key = strings.TrimSuffix(k.Key, name) + keys.CanonKey(name)
		}
		if !m.hasCommand(k.Command) {
			return fmt.Errorf("key %q: command %q isn't its own", k.Key, k.Command)
		}
		if k.Group != "" && !slices.Contains(KeyGroups, k.Group) && !slices.Contains(oldKeyGroups, k.Group) {
			return fmt.Errorf("key %q: group %q: want one of %s, or leave it out for Plugins", k.Key, k.Group, strings.Join(KeyGroups, ", "))
		}
		if err := checkKeyLabel(k.Label); err != nil {
			return fmt.Errorf("key %q: %w", k.Key, err)
		}
		if err := m.checkWhen("key "+k.Key, k.When); err != nil {
			return err
		}
	}
	m.Keys = slices.DeleteFunc(m.Keys, func(k Key) bool { return keys.BarKey(k.Key) })
	return nil
}

// copyTaken are the keys copy mode uses itself, besides the moves a text
// Nav reads (see internal/app's copyKey).
var copyTaken = []string{"q", "v", "V", "o", "y", "p", "/", "[", "]", "n", "N", "i"}

// oneKey reports whether k is one printable character other than a space,
// as a key in copy mode must be.
func oneKey(k string) bool {
	r := []rune(k)
	return len(r) == 1 && unicode.IsPrint(r[0]) && !unicode.IsSpace(r[0])
}

func (m *Manifest) checkSelections() error {
	seen := map[string]bool{}
	for _, s := range m.Selections {
		if !oneKey(s.Key) {
			return fmt.Errorf("selection key %q: give one character, without ctrl, alt or cmd", s.Key)
		}
		if slices.Contains(copyTaken, s.Key) || keys.IsNavKey(s.Key, true) {
			return fmt.Errorf("selection key %q: copy mode uses it itself", s.Key)
		}
		if seen[s.Key] {
			return fmt.Errorf("selection key %q is declared twice", s.Key)
		}
		seen[s.Key] = true
		if !m.hasCommand(s.Command) {
			return fmt.Errorf("selection key %q: command %q isn't its own", s.Key, s.Command)
		}
		if err := checkKeyLabel(s.Label); err != nil {
			return fmt.Errorf("selection key %q: %w", s.Key, err)
		}
	}
	return nil
}

func (m *Manifest) checkSettings() error {
	seen := map[string]bool{}
	for _, s := range m.Settings {
		if !settingKey.MatchString(s.Key) {
			return fmt.Errorf("setting %q: a key is letters and digits, starting with a letter", s.Key)
		}
		if seen[s.Key] {
			return fmt.Errorf("setting %q is declared twice", s.Key)
		}
		seen[s.Key] = true
		if s.Title == "" {
			return fmt.Errorf("setting %q: title is missing", s.Key)
		}
		if err := s.checkType(); err != nil {
			return fmt.Errorf("setting %q: %w", s.Key, err)
		}
	}
	return nil
}

// checkType checks a setting's choices, range and default against its type.
func (s Setting) checkType() error {
	switch {
	case s.Type == "text" || !slices.Contains(SettingTypes, s.Type):
	case s.Shown:
		return errors.New("shown is only for a text")
	case s.Runs:
		return errors.New("runs is only for a text")
	}
	switch s.Type {
	case "bool":
		if len(s.Choices) != 0 && len(s.Choices) != 2 {
			return fmt.Errorf("a bool's choices are its off and on words, two of them, or leave them out")
		}
		if _, ok := s.Default.(bool); s.Default != nil && !ok {
			return fmt.Errorf("default %v: a bool's default is true or false", s.Default)
		}
	case "choice":
		if len(s.Choices) < 2 {
			return fmt.Errorf("a choice needs at least two choices")
		}
		if s.Default != nil {
			if d, ok := s.Default.(string); !ok || !slices.Contains(s.Choices, d) {
				return fmt.Errorf("default %q: want one of its choices, %s", fmt.Sprint(s.Default), strings.Join(s.Choices, ", "))
			}
		}
	case "number":
		if s.Min >= s.Max {
			return fmt.Errorf("min %d, max %d: min must be less than max", s.Min, s.Max)
		}
		if s.Default != nil {
			if d, ok := s.Default.(int64); !ok || d < int64(s.Min) || d > int64(s.Max) {
				return fmt.Errorf("default %v: a number's default is a whole number from %d to %d", s.Default, s.Min, s.Max)
			}
		}
	case "text":
		if _, ok := s.Default.(string); s.Default != nil && !ok {
			return fmt.Errorf("default %v: a text's default is a string", s.Default)
		}
	default:
		return fmt.Errorf("type %q: want one of %s", s.Type, strings.Join(SettingTypes, ", "))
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
	parts := strings.Split(keys.CanonKey(key), "+")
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
