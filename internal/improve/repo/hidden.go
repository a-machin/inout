package repo

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file keeps the secrets in settings files out of the repo. walk blanks
// each one as it reads a file, so the history, a run's folder and its diff
// have <hidden by InOut: env.TOKEN> where the value was, and put puts the
// real values back, from the file as it is then, when it writes one.

const (
	blankStart = "<hidden by InOut: "
	blankEnd   = ">"
	// shortest is the shortest hidden value Scrub looks for: a shorter one is
	// in too many other words.
	shortest = 8
)

// Why a settings file stays out, or a change to one can't be made.
const (
	notJSON       = "it isn't valid JSON, so InOut can't tell what to hide in it"
	blankInFile   = "it has " + blankStart + "..." + blankEnd + " where a real value should be: put the value back"
	setsHidden    = "it sets a value InOut keeps hidden (anything under env, say, or text that looks like it has a secret in it), which a run can't do"
	changesHidden = "it adds, copies or takes out a value shown as " + blankStart + "..." + blankEnd + ", which a run can't do"
	losesHidden   = "on its own it would lose or copy a hidden value: accept the change it goes with too"
	showsHidden   = "it would put a hidden value where it isn't hidden"
	breaksJSON    = "on its own it would leave the file not valid JSON: accept the change it goes with too"
)

// text is a value in a settings file that isn't an object or a list.
type text struct {
	at       []string // the names down to it, "[]" for a list. Only good while it's visited
	before   string   // the text before it in its list
	value    string   // what it says, or as written when it isn't text
	quoted   bool     // it is text
	raw      []byte   // as written
	from, to int      // where it is in the file, quotes included
}

// rule is which values of a settings file are hidden.
type rule func(text) bool

// ruleFor is what is hidden in the file at rel, or nil when it isn't a
// settings file.
func ruleFor(rel string) rule {
	rel = strings.ToLower(rel)
	if dir, name := path.Split(rel); path.Base(dir) == ".claude" && (name == "settings.json" || name == "settings.local.json") {
		return claudeHides
	}
	if rel == inoutSettings {
		return inoutHides(declared())
	}
	return nil
}

// inoutSettings is InOut's own settings.
const inoutSettings = ".config/inout/settings.json"

// inoutHides is for InOut's settings, where plugins keep theirs. Of those, only
// what the plugin declares as a switch, a number or a choice is shown: InOut's
// settings page goes by the same rule.
func inoutHides(plugins settings.PluginSettings) rule {
	return func(t text) bool {
		switch {
		case strings.EqualFold(t.at[0], "plugins"): // InOut reads it in any case
			name := strings.Join(append([]string{"plugins"}, t.at[1:]...), ".")
			return !plugins.Shows(name, t.raw)
		case strings.EqualFold(t.at[0], "keys"): // what a key does, by the command's id
			return false
		}
		return t.tellsSecret()
	}
}

// declared is what the plugins here say their settings can be. One that can't
// be read declares nothing, so all it has is hidden.
func declared() settings.PluginSettings {
	out := settings.PluginSettings{}
	add := func(id string, m *plugin.Manifest, err error) {
		if err != nil || m == nil {
			return
		}
		for _, s := range m.Settings {
			out["plugins."+id+"."+s.Key] = settings.PluginSetting{Type: s.Type, Choices: s.Choices, Min: s.Min, Max: s.Max}
		}
	}
	for _, b := range plugin.Builtins() {
		m, err := plugin.BuiltinManifest(b)
		add(b.ID, m, err)
	}
	installed, _ := plugin.LoadRegistry(paths.PluginsFile())
	for id := range installed.Plugins {
		if !plugin.IsBuiltin(id) {
			m, err := plugin.ReadManifest(paths.PluginDir(id))
			add(id, m, err)
		}
	}
	return out
}

// claudeHides is for Claude Code's settings. What is there to hold a secret
// is always hidden. Commands and permissions are only when they look like they
// have one in them, or the history would have next to nothing of the hooks.
func claudeHides(t text) bool {
	top := t.at[0]
	for i, name := range t.at {
		switch name {
		case "env", "headers", "headersHelper":
			return true
		case "url": // a webhook's address is often its password
			if top != "extraKnownMarketplaces" {
				return true
			}
		case "input":
			if top == "hooks" {
				return true
			}
		case "apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "gcpAuthRefresh", "otelHeadersHelper", "proxyAuthHelper", "pluginConfigs":
			if i == 0 {
				return true
			}
		}
	}
	return t.tellsSecret()
}

// secretShapes are the secrets record.Redact doesn't know. A value that starts
// with $ is a variable's name.
var secretShapes = []*regexp.Regexp{
	regexp.MustCompile(`://[^/\s:@]*:[^/\s@$]+@`), // a password in an address
	regexp.MustCompile(`(?i)https?://[^/\s@$]+@`), // or a token
	regexp.MustCompile(`(?i)[?&](?:sig|signature|key|token|code|auth)=[^\s$&"']`),
	regexp.MustCompile(`(?i)\bhooks\.[a-z0-9.-]+/|webhook|//ntfy\.sh/|api\.telegram\.org/bot`), // addresses that are passwords
	regexp.MustCompile(`(?i)\bbearer\s+[a-z0-9._~+/=-]{8,}`),
	regexp.MustCompile(`\b(?:sk-|glpat-|npm_|xapp-|xox[a-z]-|gh[pousr]_|github_pat_|hf_|whsec_|[rs]k_(?:live|test)_)[A-Za-z0-9_-]{6,}`),
	regexp.MustCompile(`(?i)(?:^|[\s"'_-])(?:pass|passphrase|passcode|auth|pat|cookie|session|credentials?|\w*key)["']?\s*[:=]\s*["']?[^\s"'$]`),
	regexp.MustCompile(`(?i)--(?:auth|key|pass)\s+["']?[^\s"'$-]`),
	regexp.MustCompile(`\bcurl\b.*\s(?:-u|--user|-U|--proxy-user)[\s=]*["']?[^\s:"'$]+:[^\s"'$]`),
	regexp.MustCompile(`\b(?:mysql\w*|sshpass)\b.*\s-p\s?["']?[^\s"'$-]|\bredis-cli\b.*\s-a\s+["']?[^\s"'$]`),
}

// anyArguments is the end of a permission for a command with any arguments,
// which would read as a name and its value: Bash(npm token:*).
var anyArguments = regexp.MustCompile(`:\*\)$`)

// tellsSecret is whether t looks like it has a secret in it, by its own text,
// its name or the flag before it in a list of arguments.
func (t text) tellsSecret() bool {
	if !t.quoted || t.value == "" {
		return false
	}
	found := func(s string) bool {
		return record.Redact(s) != s || slices.ContainsFunc(secretShapes, func(re *regexp.Regexp) bool { return re.MatchString(s) })
	}
	value := anyArguments.ReplaceAllString(t.value, ")")
	return found(value) || found(fmt.Sprintf("%q: %q", t.at[len(t.at)-1], value)) ||
		strings.HasPrefix(t.before, "-") && !strings.HasPrefix(value, "-") && found(t.before+" "+value)
}

// scan calls visit for each value in data, which has to be valid JSON, and
// key for each name.
func scan(data []byte, visit func(text), key func(string)) {
	i := 0
	space := func() {
		for i < len(data) && strings.IndexByte(" \t\r\n,:", data[i]) >= 0 {
			i++
		}
	}
	str := func() string {
		from := i
		for i++; data[i] != '"'; i++ {
			if data[i] == '\\' {
				i++
			}
		}
		i++
		var s string
		_ = json.Unmarshal(data[from:i], &s) // it is valid
		return s
	}
	var value func(at []string, before string) string
	value = func(at []string, before string) string {
		space()
		from := i
		switch data[i] {
		case '{':
			for i++; ; {
				if space(); data[i] == '}' {
					i++
					return ""
				}
				name := str()
				key(name)
				value(append(at, name), "")
			}
		case '[':
			i++
			last := ""
			for {
				if space(); data[i] == ']' {
					i++
					return ""
				}
				last = value(append(at, "[]"), last)
			}
		case '"':
			s := str()
			visit(text{at, before, s, true, data[from:i], from, i})
			return s
		}
		for i < len(data) && strings.IndexByte(" \t\r\n,]}", data[i]) < 0 {
			i++
		}
		visit(text{at, before, string(data[from:i]), false, data[from:i], from, i})
		return ""
	}
	value(nil, "")
}

// replace is data with what swap gives for each value in place of it. nil
// leaves the value as it is.
func replace(data []byte, swap func(text) []byte) []byte {
	var out bytes.Buffer
	last := 0
	scan(data, func(t text) {
		if s := swap(t); s != nil {
			out.Write(data[last:t.from])
			out.Write(s)
			last = t.to
		}
	}, func(string) {})
	out.Write(data[last:])
	return out.Bytes()
}

// blankIn is the name in the blank t is, and whether it is one.
func (t text) blankIn() (name string, ok bool) {
	rest, ok := strings.CutPrefix(t.value, blankStart)
	if !ok || !t.quoted {
		return "", false
	}
	return strings.CutSuffix(rest, blankEnd)
}

// blank is what stands for the value called name.
func blank(name string) []byte {
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false) // < and > read better as they are
	_ = e.Encode(blankStart + name + blankEnd)
	return bytes.TrimSpace(out.Bytes())
}

// blanked is a settings file's text with its hidden values blanked.
type blanked struct {
	data []byte
	real map[string][]byte // each value blanked, as written, by its blank's name
	made []string          // the names of the blanks made, sorted: one for each value
	had  []string          // those of the blanks that were there already, sorted
	odd  bool              // a blank was in a name or inside other text
}

// blankOut hides what hides says in data. Every line stays the line it is, as
// a value has no line break in it. ok is false when data can't be read.
//
// A blank is named after where its value is, as in env.TOKEN. In a list that
// isn't enough to know it by: hooks can differ in nothing but what is hidden,
// and one added above would give each the name of the next, so git would see a
// change to the wrong one. There, and for a name used twice, the blank has a
// tag that goes with the value. It is made with key, so it says nothing of what
// the value is.
func blankOut(hides rule, key, data []byte) (b blanked, ok bool) {
	b = blanked{data: data, real: map[string][]byte{}}
	if len(bytes.TrimSpace(data)) == 0 {
		return b, true
	}
	if !json.Valid(data) {
		return blanked{}, false
	}
	where := func(t text) string { return strings.ReplaceAll(strings.Join(t.at, "."), ".[", "[") }
	hidden := func(t text) bool {
		_, already := t.blankIn()
		return !already && (t.value != "null" || t.quoted) && len(t.at) > 0 && hides(t)
	}
	named := map[string]int{}
	start := strings.TrimSpace(blankStart)
	scan(data, func(t text) {
		if name, ok := t.blankIn(); ok {
			b.had = append(b.had, name)
		} else if strings.Contains(t.value, start) {
			b.odd = true
		}
		if hidden(t) {
			named[where(t)]++
		}
	}, func(name string) { b.odd = b.odd || strings.Contains(name, start) })
	b.data = replace(data, func(t text) []byte {
		if !hidden(t) {
			return nil
		}
		name, raw := where(t), bytes.Clone(t.raw)
		if named[name] > 1 || slices.Contains(t.at, "[]") {
			tag := hmac.New(sha256.New, key)
			tag.Write(raw)
			name += " " + hex.EncodeToString(tag.Sum(nil)[:6])
		}
		b.real[name] = raw
		b.made = append(b.made, name)
		return blank(name)
	})
	slices.Sort(b.had)
	slices.Sort(b.made)
	return b, true
}

// hide is the file at rel as it may be kept, or why it can't be. One that
// isn't a settings file is as it was.
func hide(rel string, key, data []byte) (b blanked, why string) {
	hides := ruleFor(rel)
	if hides == nil {
		return blanked{data: data}, ""
	}
	b, ok := blankOut(hides, key, data)
	switch {
	case !ok:
		return blanked{}, notJSON
	case b.odd || len(b.had) > 0:
		return blanked{}, blankInFile
	}
	return b, ""
}

// restore is want, a new text for the file b is of, with b's real values in
// place of its blanks, and that text as it may be kept. It has to have the
// blanks b has, no more and no fewer, so no value is lost, and none of them
// where it would show.
func (b blanked) restore(rel string, key, want []byte) (real, kept []byte, why string) {
	hides := ruleFor(rel)
	if hides == nil {
		return want, want, ""
	}
	w, ok := blankOut(hides, key, want)
	switch {
	case !ok:
		return nil, nil, breaksJSON
	case len(w.made) > 0:
		return nil, nil, setsHidden
	case w.odd || !slices.Equal(w.had, b.made):
		return nil, nil, losesHidden
	}
	real = replace(want, func(t text) []byte {
		if name, ok := t.blankIn(); ok {
			return b.real[name]
		}
		return nil
	})
	again, why := hide(rel, key, real)
	if why != "" {
		return nil, nil, why
	}
	// A blank that moved is named after its new place now.
	same := func(data []byte) []byte {
		return replace(data, func(t text) []byte {
			if _, ok := t.blankIn(); ok {
				return blank("")
			}
			return nil
		})
	}
	if len(w.had) > 0 && !bytes.Equal(same(again.data), same(want)) {
		return nil, nil, showsHidden
	}
	return real, again.data, ""
}

// hideKey is the key of the tags in blanks. It is made the first time, in the
// repo's folder but in no commit. With another key every tag changes: that is
// a commit of its own, and a run from before has none of its blanks known, so
// its changes near them no longer fit.
func (r *Repo) hideKey() ([]byte, error) {
	name := filepath.Join(r.dir, "hide-key")
	key, err := os.ReadFile(name)
	if err == nil && len(key) < 32 {
		return nil, fmt.Errorf("%s is damaged: delete it and InOut makes another", name)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	key = make([]byte, 32)
	_, _ = rand.Read(key) // it never fails
	// Made beside it and linked, so one being made by another InOut stands.
	tmp, err := os.CreateTemp(r.dir, "hide-key-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(key)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return nil, err
	}
	if err := os.Link(tmp.Name(), name); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return os.ReadFile(name)
}

// view is a commit with what is hidden now blanked in it, for a commit made
// before InOut hid it, or by a session that set one.
type view struct {
	tree     string // the commit itself, when there is nothing to blank
	files    map[string]entry
	settings map[string]blanked // the settings files in it
	unread   map[string]bool    // those that can't be read, which tree only says
}

func (r *Repo) view(ctx context.Context, commit string) (view, error) {
	files, err := r.tree(ctx, commit)
	if err != nil {
		return view{}, err
	}
	key, err := r.hideKey()
	if err != nil {
		return view{}, err
	}
	v := view{commit, files, map[string]blanked{}, map[string]bool{}}
	changes := map[string]*file{}
	for p, e := range files {
		hides := ruleFor(p)
		if hides == nil || e.mode != "100644" && e.mode != "100755" {
			continue
		}
		data, err := r.git(ctx, "cat-file", "blob", e.blob)
		if err != nil {
			return view{}, err
		}
		b, ok := blankOut(hides, key, data)
		if !ok {
			v.unread[p] = true
			b.data = []byte("InOut doesn't show this file: " + notJSON + ".\n")
		}
		v.settings[p] = b
		if !bytes.Equal(b.data, data) {
			changes[p] = &file{e.mode, b.data}
		}
	}
	if len(changes) > 0 {
		v.tree, err = r.writeTree(ctx, commit, changes)
	}
	return v, err
}

// hiddenSet is why the settings file at p in v can't be a run's, going by v
// alone.
func (v view) hiddenSet(p string) string {
	switch {
	case v.unread[p]:
		return notJSON
	case len(v.settings[p].made) > 0:
		return setsHidden
	case v.settings[p].odd:
		return changesHidden
	}
	return ""
}

// hiddenChange is why a run can't change the settings file at p from what it
// is in v to what it is in now.
func (v view) hiddenChange(now view, p string) string {
	if ruleFor(p) == nil || v.files[p] == now.files[p] {
		return ""
	}
	if why := now.hiddenSet(p); why != "" {
		return why
	}
	was := slices.Concat(v.settings[p].had, v.settings[p].made)
	slices.Sort(was)
	if !slices.Equal(was, now.settings[p].had) {
		return changesHidden
	}
	return ""
}

// Scrub is data with every value that is hidden in the user's settings, as
// they are now, taken out of it, and each part of one that could be the
// secret itself.
func (r *Repo) Scrub(data []byte) ([]byte, error) {
	l, err := readList()
	if err != nil {
		return nil, err
	}
	key, err := r.hideKey()
	if err != nil {
		return nil, err
	}
	for _, value := range walk(r.home, l, key).hidden {
		data = bytes.ReplaceAll(data, []byte(value), []byte("[hidden]"))
	}
	return data, nil
}
