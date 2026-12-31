// Package setupfile moves an InOut setup between computers: the user's
// settings, themes, agents and roles as one JSON file, what loading one would change
// here, and putting back what was here before.
package setupfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/unseen"
)

// Format is the version of the file. It goes up only when an InOut that
// knows the one before would get the file wrong: what it merely doesn't know
// it leaves out and says.
const Format = 2

// everyPrompt is the version of a file with no prompt left out, which an InOut
// from before those can load too. It would take away the prompt that's there
// for one that was.
const everyPrompt = 1

// maxSize is the biggest setup read.
const maxSize = 8 << 20

// From is where a setup was saved. It has no name of a person or computer,
// as the file may be passed on.
type From struct {
	OS    string `json:"os"`
	InOut string `json:"inout"`
	Saved string `json:"saved"`
}

// File is a setup.
type File struct {
	From     From
	Settings json.RawMessage
	Folders  map[string][]Item // by the folder's name
	// PromptsLeft are the always-there projects saved without their prompt, as
	// it may have a password in it.
	PromptsLeft []string
	Unknown     []string // what else was in it
}

// Item is one file of a folder.
type Item struct {
	ID   string
	Data []byte
}

// Computer is the one a setup is saved from or loaded on.
type Computer struct {
	ConfigDir, StateDir, Home string
	OS                        string // as runtime.GOOS
	Version                   string // InOut's
	// Program reports whether a program is here, by its name or path. For
	// "claude" it has to look everywhere InOut does, not only on PATH.
	Program func(name string) bool
	// Plugin reports whether a plugin is installed.
	Plugin func(id string) bool
	// Declared is what the plugins here say their settings can be.
	Declared func() settings.PluginSettings
	Now      func() time.Time
}

func (c Computer) settingsFile() string { return filepath.Join(c.ConfigDir, "settings.json") }

func (c Computer) declared() settings.PluginSettings {
	if c.Declared == nil {
		return nil
	}
	return c.Declared()
}

// dotted is p's name with dots, as plugins.tally.step.
func dotted(p settings.Part) string {
	return strings.Join(append([]string{p.Setting.Name}, p.Entry...), ".")
}

// MayBeSecret is Left's Why for a plugin's value that isn't known to be safe
// to show. Its What is the setting's name.
const MayBeSecret = "it could be a password"

// Left is something that wasn't saved or won't be loaded, and why.
type Left struct{ What, Why string }

// folder is a folder of the user's own files beside settings.json. Another
// kind is one more entry in folders.
type folder struct {
	name, one string // "themes", "theme"
	ext       string
	mode      os.FileMode
	// check is why data won't do as the file id, in config folder dir.
	check func(dir, id string, data []byte) error
	// ours reports whether InOut put the file there and nobody changed it.
	ours func(id string, data []byte) bool
	// pack and unpack are a file as the setup has it, and back.
	pack   func(data []byte) (json.RawMessage, error)
	unpack func(raw json.RawMessage) ([]byte, error)
	// about describes a file in a line.
	about func(id string, data []byte) string
	// needs, when set, is what a file that will do still lacks in config
	// folder dir, which has the setup's items too, or what it would break. It
	// stops one being loaded, not saved.
	needs func(c Computer, dir, id string, data []byte, items []Item) error
	// run, when set, is what a file has InOut start, or tell what it starts,
	// with config folder dir.
	run func(c Computer, dir, id string, data []byte) Run
}

// packJSON, unpackJSON and aboutJSON are for files that are JSON already.
func packJSON(data []byte) (json.RawMessage, error) {
	return bytes.TrimPrefix(data, []byte("\ufeff")), nil
}

func unpackJSON(raw json.RawMessage) ([]byte, error) {
	var out bytes.Buffer
	if !bytes.HasPrefix(raw, []byte("{")) {
		return nil, errors.New("this has to be an object, { ... }")
	}
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func aboutJSON(id string, data []byte) string {
	if name := textField(data, "name"); name != "" {
		return quoted(name)
	}
	return ""
}

// fileFields is the fields of a file as InOut reads them. A struct would
// also take "Name" for "name", which InOut ignores.
func fileFields(data []byte) (fields map[string]json.RawMessage) {
	_ = json.Unmarshal(bytes.TrimPrefix(data, []byte("\ufeff")), &fields) // none when it can't be read
	return fields
}

func textField(data []byte, name string) (text string) {
	_ = json.Unmarshal(fileFields(data)[name], &text) // "" when it isn't text
	return text
}

// roleRun is a role in a line, and all of its text.
func roleRun(c Computer, dir, id string, data []byte) Run {
	r, err := roles.Parse(id, string(data))
	if err != nil {
		return Run{} // it was checked
	}
	text := cleanText(string(data))
	does := fmt.Sprintf("Claude can be started as this. %s", roleAbout(id, r))
	if r.Agent != "" {
		does = fmt.Sprintf("the agent %s can be started as this. %s", clean(r.Agent), roleAbout(id, r))
		if d, _, err := agentsIn(dir).Get(r.Agent); err == nil && c.notHere(d) != "" {
			does += " It can't start yet: " + c.notHere(d) + "."
		}
	}
	return Run{Does: fmt.Sprintf("%s (%d lines of instructions)", does, strings.Count(strings.TrimSpace(text), "\n")+1), Text: text}
}

func roleAbout(id string, r roles.Role) string {
	about := quoted(r.Description)
	if r.Model != "" {
		about += " Model: " + clean(r.Model) + "."
	}
	if id == roles.Harness {
		about += " This is the main harness, which can read every tab."
	}
	return about
}

var folders = []folder{
	{
		name: "themes", one: "theme", ext: ".json", mode: 0o644,
		check: func(dir, id string, data []byte) error {
			_, err := theme.Preview(theme.Files(dir), id, data)
			return err
		},
		ours: func(string, []byte) bool { return false }, // InOut's aren't in the folder
		pack: packJSON, unpack: unpackJSON,
		about: aboutJSON,
	},
	{ // before the roles, as one can be for one of these
		name: "agents", one: "agent", ext: ".json", mode: 0o644,
		check: checkAgent,
		ours:  func(string, []byte) bool { return false }, // as with themes
		pack:  packJSON, unpack: unpackJSON,
		about: aboutJSON,
		needs: Computer.agentNeeds,
		run:   Computer.agentRun,
	},
	{
		name: "roles", one: "role", ext: ".md", mode: 0o600,
		check: func(_, id string, data []byte) error {
			_, err := roles.Parse(id, string(data))
			return err
		},
		needs: Computer.roleNeeds,
		ours:  roles.Shipped,
		// Its lines, as one long string couldn't be read or compared.
		pack: func(data []byte) (json.RawMessage, error) {
			if !utf8.Valid(data) {
				return nil, errors.New("it isn't UTF-8 text")
			}
			return marshal(strings.Split(string(data), "\n"))
		},
		unpack: func(raw json.RawMessage) ([]byte, error) {
			var lines []string
			if json.Unmarshal(raw, &lines) != nil {
				return nil, errors.New("a role has to be a list of its lines, [ ... ]")
			}
			return []byte(strings.Join(lines, "\n")), nil
		},
		about: func(id string, data []byte) string {
			r, err := roles.Parse(id, string(data))
			if err != nil {
				return ""
			}
			return roleAbout(id, r)
		},
		run: roleRun,
	},
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

// goodID is a file's name before its ending. No separator and no dot at the
// front, so nothing in a setup is written outside its folder.
var goodID = onUse(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,99}$`)

// own is the user's files in f, and what is there and can't be saved.
func (c Computer) own(f folder) (items []Item, left []Left, err error) {
	dir := filepath.Join(c.ConfigDir, f.name)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), f.ext)
		if !ok || strings.HasPrefix(id, ".") {
			continue
		}
		what := f.one + " " + id
		if !goodID().MatchString(id) {
			left = append(left, Left{what, "its name can only have letters, digits, -, _ and ."})
			continue
		}
		path := filepath.Join(dir, e.Name())
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
			left = append(left, Left{what, "it isn't a file under 1 MB"})
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			left = append(left, Left{what, err.Error()})
			continue
		}
		if f.ours(id, data) {
			continue
		}
		if err := f.check(c.ConfigDir, id, data); err != nil {
			left = append(left, Left{what, c.whyNot(err, c.ConfigDir, f, id)})
			continue
		}
		if line := secretLine(string(data)); line > 0 {
			left = append(left, Left{what, fmt.Sprintf("line %d looks like it has a password, key or token in it", line)})
			continue
		}
		if f.ext == ".json" && secretIn(allOf(json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff")))))) {
			left = append(left, Left{what, "it looks like it has a password, key or token in it"})
			continue
		}
		items = append(items, Item{id, data})
	}
	return items, left, nil
}

// reason is err without the file's name, which is said beside it.
func reason(err error) string {
	var p *configfile.Problem
	if errors.As(err, &p) {
		if p.Line > 0 {
			return fmt.Sprintf("line %d: %s", p.Line, p.Text)
		}
		return p.Text
	}
	return err.Error()
}

// secretLine is the first line of text that looks like it holds a secret, 0
// for none.
func secretLine(text string) int {
	text = strings.NewReplacer("\u2028", " ", "\u2029", " ").Replace(text) // which no editor counts as a line
	clean := record.Redact(text)
	if clean == text {
		return 0
	}
	was, now := strings.Split(text, "\n"), strings.Split(clean, "\n")
	seen := strings.Split(unseen.Seen(text), "\n") // what's hidden is taken out too, which isn't a secret
	for i := range was {
		if i >= len(now) || was[i] != now[i] && (i >= len(seen) || seen[i] != now[i]) {
			return i + 1
		}
	}
	return len(was)
}

// secretPart is whether a setting's value looks like a secret.
func secretPart(p settings.Part) bool {
	name := p.Setting.Name
	if len(p.Entry) > 0 {
		name = p.Entry[len(p.Entry)-1]
	}
	if secretLine(fmt.Sprintf("%q: %s", name, p.Raw)) > 0 {
		return true
	}
	var v any
	return json.Unmarshal(p.Raw, &v) == nil && secretIn(v)
}

// secretish is a program's option or variable that is likely to be given a
// secret, such as --access-key abc or PGPASS=abc, a password in an address,
// and a key by its usual start.
var secretish = onUse(`(?i)(?:(?:^|\s)--?[a-z0-9_-]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth)[= ]|\b[a-z0-9_]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth|_pwd|_pat)=|\bpassphrase:\s*)["']?(?:[^\s{"'-]|-[^\s-])|://[^/\s:@]*:[^/\s@{]+@|\bsk-[a-z0-9_-]{8,}`)

// secretArg is whether a command line looks like it has a secret in it.
// Codex's env_key is the name of a variable, not what's in it.
func secretArg(line string) bool {
	return slices.ContainsFunc(secretish().FindAllString(line, -1), func(m string) bool { return !strings.Contains(strings.ToLower(m), "env_key") })
}

// allOf is the next JSON value with every entry of an object, each on its
// own, as a name can be there twice and only the last would be read.
func allOf(dec *json.Decoder) any {
	t, err := dec.Token()
	if err != nil {
		return nil
	}
	list := []any{}
	switch t {
	case json.Delim('{'):
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return list
			}
			list = append(list, map[string]any{name: allOf(dec)})
		}
	case json.Delim('['):
		for dec.More() {
			at := dec.InputOffset()
			list = append(list, allOf(dec))
			if dec.InputOffset() == at {
				return list // it can't be read, and there would always be more
			}
		}
	default:
		return t
	}
	_, _ = dec.Token() // its end
	return list
}

// secretIn looks in each text of v, as it is and not as JSON writes it, and
// at a list's as one line, for a program's --token abc.
func secretIn(v any) bool {
	switch v := v.(type) {
	case string:
		return secretLine(v) > 0 || secretArg(v)
	case []any:
		var words []string
		for _, item := range v {
			if secretIn(item) {
				return true
			}
			if w, ok := item.(string); ok {
				words = append(words, w)
			}
		}
		line := strings.Join(words, " ")
		return secretLine(line) > 0 || secretArg(line)
	case map[string]any:
		for key, item := range v {
			if text, ok := item.(string); ok && secretLine(key+": "+strings.Join(strings.Fields(text), " ")) > 0 || secretIn(key) || secretIn(item) {
				return true
			}
		}
	}
	return false
}

// Save is this computer's setup as a file, and what was left out of it. The
// error is for settings that can't be read.
func (c Computer) Save() (data []byte, f File, left []Left, err error) {
	text, err := os.ReadFile(c.settingsFile())
	if errors.Is(err, os.ErrNotExist) {
		text, err = []byte("{}"), nil
	}
	if err != nil {
		return nil, File{}, nil, err
	}
	parts, unknown, err := settings.Parts(text)
	if err != nil {
		return nil, File{}, nil, err
	}
	for _, name := range unknown {
		left = append(left, Left{Said(clean(name)), "it isn't a setting this InOut knows"})
	}
	parts, prompts := withoutPrompts(parts)
	for _, p := range prompts {
		left = append(left, Left{promptOf(p), "it has a word like password, key or token in it. Loading the file keeps the prompt that computer has"})
	}
	declared := c.declared()
	parts = slices.DeleteFunc(parts, func(p settings.Part) bool {
		switch {
		case p.Setting.Name == "plugins" && !declared.Shows(dotted(p), p.Raw):
			left = append(left, Left{Said(clean(strings.TrimPrefix(dotted(p), "plugins."))), MayBeSecret})
		case secretPart(p) || secretHere(p, p.Value()) || slices.ContainsFunc(p.Entry, func(name string) bool { return secretIn(name) }) || p.Wrong != "" && LooksSecret(dotted(p), p.Raw):
			left = append(left, Left{label(p), "it looks like it has a password, key or token in it"})
		case p.Wrong != "":
			left = append(left, Left{label(p), Said(clean(p.Wrong))})
		default:
			return false
		}
		return true
	})
	f = File{From: From{OS: osName(c.OS), InOut: c.Version, Saved: c.Now().Format("2006-01-02")}, Folders: map[string][]Item{}}
	for _, p := range prompts {
		if slices.ContainsFunc(parts, func(q settings.Part) bool { return samePart(p, q) }) {
			f.PromptsLeft = append(f.PromptsLeft, p.Entry[0])
		}
	}
	if f.Settings, err = settings.Join(nil, parts); err != nil {
		return nil, File{}, nil, err
	}
	for _, kind := range folders {
		items, l, err := c.own(kind)
		if err != nil {
			return nil, File{}, nil, err
		}
		f.Folders[kind.name], left = items, append(left, l...)
	}
	data, err = f.text()
	return data, f, left, err
}

func osName(goos string) string {
	switch goos {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	}
	return goos
}

// text is the file as it's written.
func (f File) text() ([]byte, error) {
	var b bytes.Buffer
	from, err := marshal(f.From)
	if err != nil {
		return nil, err
	}
	version, leftOut := everyPrompt, ""
	if len(f.PromptsLeft) > 0 {
		names, err := marshal(f.PromptsLeft)
		if err != nil {
			return nil, err
		}
		version, leftOut = Format, `,"promptsLeftOut":`+string(names)
	}
	fmt.Fprintf(&b, `{"inoutSetup":%d,"from":%s%s,"settings":%s`, version, from, leftOut, f.Settings)
	for _, kind := range folders {
		fmt.Fprintf(&b, `,%q:{`, kind.name)
		for i, item := range f.Folders[kind.name] {
			raw, err := kind.pack(item.Data)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", kind.one, item.ID, err)
			}
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `%q:%s`, item.ID, raw)
		}
		b.WriteByte('}')
	}
	b.WriteByte('}')
	var out bytes.Buffer
	if err := json.Indent(&out, b.Bytes(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// ErrNotSetup is wrapped for text that isn't a setup at all.
var ErrNotSetup = errors.New("this isn't a setup saved from InOut")

// Parse reads a setup. An error means none of it should be used.
func Parse(data []byte) (File, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		var syntax *json.SyntaxError
		switch {
		case errors.As(err, &syntax) && int(syntax.Offset) >= len(bytes.TrimSpace(data)) && len(bytes.TrimSpace(data)) > 0 && strings.Contains(err.Error(), "unexpected end"):
			return File{}, errors.New("this file stops before its end, so it wasn't copied or saved whole")
		case errors.As(err, &syntax):
			line := 1 + bytes.Count(data[:min(int(syntax.Offset), len(data))], []byte("\n"))
			return File{}, fmt.Errorf("line %d isn't JSON, so none of it was used", line) // not what's there, which may be a password
		}
		return File{}, ErrNotSetup
	}
	if top["inoutSetup"] == nil {
		return File{}, ErrNotSetup
	}
	var version int
	if json.Unmarshal(top["inoutSetup"], &version) != nil || version < 1 {
		return File{}, ErrNotSetup
	}
	f := File{Folders: map[string][]Item{}, Settings: json.RawMessage("{}")}
	if raw := top["from"]; raw != nil && json.Unmarshal(raw, &f.From) != nil {
		return File{}, errors.New(`"from" has to be an object, { ... }`)
	}
	if version > Format {
		return File{}, fmt.Errorf("this was saved by a newer InOut (%s), and this one can't read it: update InOut here first", clean(f.From.InOut))
	}
	if raw := top["settings"]; raw != nil {
		if _, _, err := settings.Parts(raw); err != nil {
			return File{}, errors.New(`"settings" has to be an object, { ... }`)
		}
		f.Settings = raw
	}
	if raw := top["promptsLeftOut"]; raw != nil && json.Unmarshal(raw, &f.PromptsLeft) != nil {
		return File{}, errors.New(`"promptsLeftOut" has to be a list of names, [ ... ]`)
	}
	known := []string{"inoutSetup", "from", "settings", "promptsLeftOut"}
	for _, kind := range folders {
		known = append(known, kind.name)
		raw := top[kind.name]
		if raw == nil {
			continue
		}
		var files map[string]json.RawMessage
		if json.Unmarshal(raw, &files) != nil {
			return File{}, fmt.Errorf("%q has to be an object, { ... }", kind.name)
		}
		seen := map[string]bool{}
		for _, id := range sorted(files) {
			if !goodID().MatchString(id) {
				return File{}, fmt.Errorf("it has a %s called %q, which can't be the name of a file here", kind.one, clean(id))
			}
			if seen[strings.ToLower(id)] {
				return File{}, fmt.Errorf("it has two %ss called %q", kind.one, id)
			}
			seen[strings.ToLower(id)] = true
			data, err := kind.unpack(files[id])
			if err != nil {
				return File{}, fmt.Errorf("%s %s: %w", kind.one, id, err)
			}
			f.Folders[kind.name] = append(f.Folders[kind.name], Item{id, data})
		}
	}
	for _, name := range sorted(top) {
		if !slices.Contains(known, name) {
			f.Unknown = append(f.Unknown, name)
		}
	}
	return f, nil
}

// Read is Parse for the file at path.
func Read(path string) (File, error) {
	st, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	if !st.Mode().IsRegular() {
		return File{}, errors.New("this isn't a file")
	}
	if st.Size() > maxSize {
		return File{}, errors.New("this is over 8 MB, too big for a setup")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	return Parse(data)
}

func sorted[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// sameJSON is whether a and b say the same, however they're laid out.
func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
