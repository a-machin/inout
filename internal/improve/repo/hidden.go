package repo

import (
	"bytes"
	"cmp"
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
	otherKey      = "the key InOut knows hidden values by has changed since the run started, so it can't tell where this goes"
	beforeHiding  = "the run started before InOut hid values, so a hidden one could be anywhere in it: start another"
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
// settings page goes by the same rule. What isn't a setting at all is hidden
// too, as it can be a plugin's in the wrong place: "plugins.tally.token".
func inoutHides(plugins settings.PluginSettings) rule {
	known := map[string]bool{}
	for _, s := range settings.List() {
		first, _, _ := strings.Cut(s.Name, ".")
		known[strings.ToLower(first)] = true
	}
	return func(t text) bool {
		switch top := strings.ToLower(t.at[0]); { // InOut reads them in any case
		case top == "plugins":
			name := strings.Join(append([]string{"plugins"}, t.at[1:]...), ".")
			return !plugins.Shows(name, t.raw)
		case !known[top]:
			return true
		case top == "keys": // what a key does, by the command's id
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
	regexp.MustCompile(`://[^/\s:@]*:[^/\s@$][^/\s@]*@`), // a password in an address
	regexp.MustCompile(`(?i)https?://[^/\s@$]+@`),        // or a token
	regexp.MustCompile(`(?i)[?&](?:sig|signature|key|token|code|auth)=[^\s$&"']`),
	regexp.MustCompile(`(?i)\bhooks\.[a-z0-9.-]+/|://[^\s"']*webhook|//ntfy\.sh/|//hc-ping\.com/|api\.telegram\.org/bot`), // addresses that are passwords
	regexp.MustCompile(`(?i)\bbearer\s+[a-z0-9._~+/=-]{8,}`),
	regexp.MustCompile(`\b(?:sk-|glpat-|npm_|xapp-|xox[a-z]-|gh[pousr]_|github_pat_|hf_|whsec_|AIza|[rs]k_(?:live|test)_)[A-Za-z0-9_-]{6,}`),
	regexp.MustCompile(`(?i)(?:^|[\s"'_-])(?:pass|passphrase|passcode|auth|pat|cookie|session|credentials?|\w*key)(?:\s*=|\s+=\s+)["']?[^\s"'$][^\s"']`),
	// In JSON, and in a header given to curl.
	regexp.MustCompile(`["'](?:(?i:(?:[\w-]*[_-])?(?:pass|passphrase|passcode|auth|pat|cookie|session(?:[_-]?id)?|credentials?)|[\w-]*key)|\w*[a-z](?:Pass|Auth))\\?["']\s*:\s*(?:\\?["'][^\s"'$\\]|\d{4})`),
	regexp.MustCompile(`(?s)(?:(?i:curl)|\b(?:wget|xh|hey|https?))\b.*\s` + headerFlag),
	regexp.MustCompile(`^` + headerFlag), // the flag and the text after it, in a list of arguments
	// The rest go by secretWords, in more of the ways a name is given its value.
	regexp.MustCompile(`(?:^|--|[^\w-])` + secretWords + `=(?:\\*["'][^\s"'$]|[^\s"'$=])[^\s"']`),
	// {"tokens": ["..."]}. MAX_TOKENS=4096 is no secret, so tokens are only here.
	regexp.MustCompile(`["'](?:` + secretWords + `|(?i:[\w-]*tokens))\\?["']\s*:\s*(?:\[[^\]]*)?\\?["'][^\s"'$\\,\]}]`),
	// ["--password", "..."]
	regexp.MustCompile(`["']--(?:` + secretWords + `|(?i:[\w-]*token))\\?["']\s*,\s*\\?["'][^\s"'$\\-]`),
	regexp.MustCompile(`["'](?:-[a-zA-Z]*H|--header)\\?["'][\s,]+\\?["']` + secretWords + `:\s*[^\s"'$]`), // and ["-H", "key: ..."]
	// HTTPie's headers
	regexp.MustCompile(`\bhttps?\s[^|;&]*["'\s]` + secretWords + `:\s*[^\s"'$/]`),
	regexp.MustCompile(`[?&]` + secretWords + `=[^\s$&"']`),
	regexp.MustCompile(`(?i)(?:\bcookie|[_-](?:pass|auth|pat|key|session)):\s*[^\s"'$]`), // a header
	regexp.MustCompile(`(?i)--(?:auth|key|pass)\s+["']?[^\s"'$-]`),
	regexp.MustCompile(`(?s)\bcurl\b.*\s(?:-u|--user|-U|--proxy-user)[\s=]*[^\s:]+:["']?[^\s"'$]`),
	regexp.MustCompile(`(?s)\b(?:mysql\w*|sshpass)\b.*\s-p\s?["']?[^\s"'$-]|\bredis-cli\b.*\s-a\s+["']?[^\s"'$]`),
}

// secretName is a name for a secret that record.Redact doesn't know.
var secretName = regexp.MustCompile(`(?i)(?:^|[_-])(?:tokens|secrets|passwords|(?:api|access|private|secret|signing)[_-]?keys|pass|passphrase|passcode|auth|pat|cookie|credentials?|key)$|[a-z](?:Keys?|Pass|Passwords|Auth|Tokens|Secrets)$`)

// secretWords are the names of secrets, with whatever is before them: DB_PASS,
// x-api-key, dbPass. flagWords leave out session, as in tmux new --session work.
const (
	secretWords = `(?:(?i:(?:[\w-]*[_-])?(?:pass(?:word|wd|phrase|code)?s?|auth|pat|cookies?|session(?:[_-]?id)?|credentials?|secrets?|key)|(?:[\w-]*[_-])?(?:api|access|private|secret|signing)[_-]?keys?)|\w*[a-z](?:Pass(?:word)?|Auth|Pat|Key|Secret))`
	flagWords   = `(?:(?i:(?:[\w-]*[_-])?(?:pass(?:word|wd|phrase|code)?|auth|pat|cookies?|credentials?|secrets?|key))|\w*[a-z](?:Pass|Auth|Key))`
)

// grepFlags are grep's own short flags, as its -H would read as a header's.
var grepFlags = regexp.MustCompile(`(^|[|;&(]\s*|\b(?:xargs|git)\s+)([efz]?grep)(?:\s+-[a-zA-Z]{1,6})+(\s)`)

// anyHeader is a header with a secret in it given to any program.
var anyHeader = regexp.MustCompile(`(?:^|\s)(?:-[a-zA-Z]*H|--header)[\s=]*\\*["']?` + secretWords + `:\s*[^\s"'$]`)

// anyFlag is a flag with a secret after it, and plainFlags are those that only
// sound like one: --ask-pass, --no-cookies.
var (
	anyFlag    = regexp.MustCompile(`(?:^|\s)--` + flagWords + `\s+(?:\\*["'][^\s"'$-]|[^\s"'$\\-])`)
	plainFlags = regexp.MustCompile(`--(?:no-[\w-]+|(?:[\w-]+-)?ask-[\w-]+|(?:default|sort)-key)([\s=\"']|$)`)
)

// spaced is a secret given to a name with spaces around the =, and comparison is
// what only looks like that: [ $key = enter ].
var (
	spaced     = regexp.MustCompile(`(?:^|--|[^\w-])` + secretWords + `(?:\s+=(?:\\*["'][^\s"'$]|[^\s"'$=])[^\s"']|\s*=\s+(?:\\*[\"'][^\s\"'$]|[^\s\"'$&|;)=])[^\s\"'])`)
	comparison = regexp.MustCompile(`(?:\[|\btest)[ \t]+(?:![ \t]+)?\$\{?\w+\}?[ \t]+=[ \t]`)
)

// headerFlag is a header with a secret in it, given on a command line.
const headerFlag = `(?:-[a-zA-Z]*H|--header)[\s=]*["']?(?i:[\w-]*(?:pass|auth|pat|cookie|session|credentials?|key)):\s*[^\s"'$]`

// anyArguments is the end of a permission for a command with any arguments,
// which would read as a name and its value: Bash(npm token:*). So would the
// column sort goes by, which is a number: sort --key=2,2n.
var anyArguments = regexp.MustCompile(`:\*\)$|(?:^|[\s(|;&])sort(?:\s+-[a-zA-Z]{1,3})*\s+--key=\d{1,3}(?:[,.]\d{1,3})*[a-zA-Z]?\b`)

// tellsSecret is whether t looks like it has a secret in it, by its own text,
// its name or the flag before it in a list of arguments.
func (t text) tellsSecret() bool {
	if !t.quoted || t.value == "" {
		return false
	}
	found := func(s string) bool {
		return record.Redact(s) != s || anyHeader.MatchString(grepFlags.ReplaceAllString(s, "$1$2$3")) ||
			anyFlag.MatchString(plainFlags.ReplaceAllString(s, "$1")) ||
			spaced.MatchString(comparison.ReplaceAllString(s, "")) || slices.ContainsFunc(secretShapes, func(re *regexp.Regexp) bool { return re.MatchString(s) })
	}
	value := anyArguments.ReplaceAllString(t.value, "")
	name := t.name()
	return found(value) || secretName.MatchString(name) || t.namedSecret(value) ||
		strings.HasPrefix(t.before, "-") && !strings.HasPrefix(value, "-") && found(t.before+" "+value)
}

// name is what t is called: in a list, what the list is.
func (t text) name() string {
	for _, name := range slices.Backward(t.at) {
		if name != "[]" {
			return name
		}
	}
	return ""
}

// namedSecret is whether t's name says that value is a secret.
func (t text) namedSecret(value string) bool {
	pair := fmt.Sprintf("%q: %q", t.name(), value)
	return record.Redact(pair) != pair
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
// a commit of its own, and a run from before can't change settings: see keyID.
func (r *Repo) hideKey() ([]byte, error) {
	name := filepath.Join(r.dir, "hide-key")
	key, err := os.ReadFile(name)
	switch {
	case err == nil && len(key) == 32:
		return key, nil
	case err == nil: // damaged: another is as good
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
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

// keyID says which key a run's blanks were made with, in the message of the
// commit it starts from. With another, no blank in a list would be known, and
// git would line hooks up by their shape and change the wrong one.
func keyID(key []byte) string {
	id := hmac.New(sha256.New, key)
	id.Write([]byte("which key this is"))
	return "hide-key: " + hex.EncodeToString(id.Sum(nil)[:6])
}

// view is a commit with what is hidden now blanked in it, for a commit made
// before InOut hid it, or by a session that set one.
type view struct {
	tree     string // the commit itself, when there is nothing to blank
	files    map[string]entry
	settings map[string]blanked // the settings files in it
	unread   map[string]bool    // those that can't be read, which tree only says
	oldKey   bool               // it is a run's start, with blanks made with another key
	before   bool               // it is a run's start from before InOut hid values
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
	v := view{tree: commit, files: files, settings: map[string]blanked{}, unread: map[string]bool{}}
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

// sets is whether the settings file at p in v has a hidden value that isn't
// the one in was. One that is was there when the run started and has been
// hidden since: its plugin was taken out, say.
func (v view) sets(was view, p string) bool {
	for name, raw := range v.settings[p].real {
		if !bytes.Equal(was.settings[p].real[name], raw) {
			return true
		}
	}
	return false
}

// hiddenSet is why the settings file at p in v can't be in a run's commits,
// given what it was when the run started.
func (v view) hiddenSet(was view, p string) string {
	switch {
	case v.unread[p]:
		return notJSON
	case v.sets(was, p):
		return setsHidden
	case v.settings[p].odd:
		return changesHidden
	}
	return ""
}

// hiddenChange is why a run can't change the file at p from what it is in v to
// what it is in now, as far as what is hidden goes.
func (v view) hiddenChange(now view, p string) string {
	if v.before {
		return beforeHiding
	}
	if ruleFor(p) == nil || v.files[p] == now.files[p] {
		return ""
	}
	if v.oldKey && slices.ContainsFunc(v.settings[p].had, tagged.MatchString) {
		return otherKey
	}
	if why := now.hiddenSet(v, p); why != "" {
		return why
	}
	if !slices.Equal(v.settings[p].blanks(), now.settings[p].blanks()) {
		return changesHidden
	}
	return ""
}

// tagged is the name of a blank with a tag.
var tagged = regexp.MustCompile(` [0-9a-f]{12}$`)

// blanks is the name of every blank in b.data, sorted.
func (b blanked) blanks() []string {
	all := slices.Concat(b.had, b.made)
	slices.Sort(all)
	return all
}

// inQuotes is a value in a settings file that can't be read.
var inQuotes = regexp.MustCompile(`:\s*"([^"\\\n]*[0-9][^"\\\n]*)"`)

// Scrub is data with every value that is hidden in the user's settings, as
// they are now, taken out of it, and each part of one that could be the
// secret itself. It reads the settings whether or not the history has them.
func (r *Repo) Scrub(data []byte) ([]byte, error) {
	var secrets []string
	// In "Bearer abc123" the secret is the second word. A path is in too much
	// else, and is no secret.
	add := func(s string) {
		for i, part := range append([]string{s}, strings.Fields(s)...) {
			if len(part) >= shortest && !strings.HasPrefix(part, "/") && !strings.HasPrefix(part, "~") && (i == 0 || strings.ContainsAny(part, "0123456789")) {
				secrets = append(secrets, part)
			}
		}
	}
	for _, rel := range []string{claudeSettings, ".claude/settings.local.json", inoutSettings} {
		text, err := os.ReadFile(filepath.Join(r.home, filepath.FromSlash(rel)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		b, ok := blankOut(ruleFor(rel), nil, text)
		if !ok { // anything with a number in it may be one
			for _, m := range inQuotes.FindAllSubmatch(text, -1) {
				add(string(m[1]))
			}
			continue
		}
		for _, raw := range b.real {
			var s string
			if json.Unmarshal(raw, &s) != nil {
				s = string(raw)
			}
			add(s)
		}
	}
	// One can be the start of another.
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	for _, s := range secrets {
		data = bytes.ReplaceAll(data, []byte(s), []byte("[hidden]"))
	}
	return data, nil
}
