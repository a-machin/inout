package setupfile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/unseen"
)

func init() { settings.SetLooksSecret(LooksSecret) }

// LooksSecret is whether value, as JSON, looks like a password, key or token
// when it's what the setting called name has.
func LooksSecret(name string, value json.RawMessage) bool {
	if len(value) == 0 {
		return false
	}
	// Any part of the name can say so: plugins.tally.secrets.github.
	return tellingKey().Match(value) || slices.ContainsFunc(strings.Split(name, "."), func(part string) bool {
		return tellingName().MatchString(part) || secretPart(settings.Part{Entry: []string{part}, Raw: value})
	})
}

// Names for a secret that Redact doesn't know, and one as a key in JSON.
var (
	tellingName = onUse(`(?i)^secrets?$|passphrase|credential|private[_-]?key`)
	// Any word somebody would write beside a password, for FileSaid, with what
	// can be told by itself: a name and password in a link, and "-pX".
	secretWord = onUse(`(?i)secret|credential|passw|passphrase|passcode|pwd|bearer|(key|token|pass)[a-z0-9_-]*["'*` + "`" + `]*[ \t]*[:=]|(key|token)s?([^a-z]|$)|(^|[^a-z])(pin|auth|creds|logon|log[ -]?in(to)?|sign[ -]?in(to)?)([^a-z]|$)|--?pass|//[^/\s@]+:[^/\s@]+@|"-p[^"\s]+"`)
	tellingKey = onUse(`(?i)"[^"]*(passphrase|credential|private[_-]?key)[^"]*"\s*:`)
)

// NotSaid is said for a value already on this computer that looks like a
// password. What's put into words here is printed, to an agent too. What a
// setup brings is said whole, as somebody has to see what it would start
// before they say yes.
const NotSaid = "not shown, as it looks like it has a password in it"

// Said is text, unless it looks like it has a password in it.
func Said(text string) string {
	if raw, err := json.Marshal(text); err != nil || LooksSecret("", raw) {
		return NotSaid
	}
	return text
}

// PromptNotSaid is what's said for an always-there project's prompt that may
// have a password in it.
const PromptNotSaid = "not shown, as it has a word like password, key or token in it"

// mayHaveSecret is whether text, which somebody wrote for an agent to read, has
// a word in it that's written beside a password. Which words are the password
// can't be told ("log in with the password X").
func mayHaveSecret(text string) bool { return secretWord().MatchString(text) || Said(text) == NotSaid }

// StandingSaid is raw, the standingProjects setting on this computer, with
// PromptNotSaid for each prompt that may have a password in it, and whether any
// has. It's nil when it isn't laid out as a list of projects and may have one.
// Of two with one name in a project it has the last, the one that counts.
func StandingSaid(raw json.RawMessage) (safe json.RawMessage, hidden bool) {
	var list []map[string]json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		if mayHaveSecret(plainJSON(raw)) {
			return nil, true
		}
		return raw, false
	}
	for _, e := range list {
		for key, v := range e {
			// A key that's misspelt, or there twice, may be a prompt too.
			if ownField(key) {
				continue
			}
			if mayHaveSecret(key) {
				return nil, true
			}
			if mayHaveSecret(string(v)) || mayHaveSecret(plainJSON(v)) {
				e[key], _ = json.Marshal(PromptNotSaid)
				hidden = true
			}
		}
	}
	safe, err := json.Marshal(list)
	if err != nil {
		return nil, true
	}
	return safe, hidden
}

// standingEntry is an always-there project as its settings are written, read as
// InOut reads them: names in any case, and spaces round its own.
type standingEntry struct {
	name, prompt string
	// other is what else in it StandingSaid doesn't show, as a misspelt prompt,
	// each with the name it's under.
	other []string
}

func (e standingEntry) hidden() bool { return mayHaveSecret(e.prompt) || len(e.other) > 0 }

func standingEntries(raw json.RawMessage) (out []standingEntry) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	for _, item := range list {
		var p settings.StandingProject
		_ = json.Unmarshal(item, &p) // one with a value of the wrong kind has the rest
		e := standingEntry{name: strings.TrimSpace(p.Name), prompt: p.Prompt}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(item, &fields)
		for key, v := range fields {
			if !ownField(key) && !(isPrompt(key) && p.Prompt != "") && mayHaveSecret(plainJSON(v)) {
				e.other = append(e.other, key+": "+plainJSON(v))
			}
		}
		out = append(out, e)
	}
	return out
}

// OverHiddenPrompt is whether to, a new value for the standingProjects setting
// was, would write over a prompt StandingSaid doesn't show without anybody having
// said so: it has what's said in its place, or the project with no prompt.
func OverHiddenPrompt(was, to json.RawMessage) bool {
	if strings.Contains(plainJSON(to), PromptNotSaid) {
		return true
	}
	old := standingEntries(was)
	return slices.ContainsFunc(standingEntries(to), func(e standingEntry) bool {
		return strings.TrimSpace(e.prompt) == "" && slices.ContainsFunc(old, func(o standingEntry) bool {
			return o.hidden() && unseen.Alike(o.name, e.name)
		})
	})
}

// HiddenPromptsGone are the projects whose prompt StandingSaid doesn't show, and
// which to, a new value for the standingProjects setting was, takes away or
// changes. to is nil when the setting is cleared.
func HiddenPromptsGone(was, to json.RawMessage) (names []string) {
	now := standingEntries(to)
	for _, o := range standingEntries(was) {
		if o.hidden() && !slices.ContainsFunc(now, func(e standingEntry) bool {
			return unseen.Alike(e.name, o.name) && (e.prompt == o.prompt || !mayHaveSecret(o.prompt)) &&
				!slices.ContainsFunc(o.other, func(v string) bool { return !slices.Contains(e.other, v) })
		}) {
			names = append(names, Said(clean(o.name)))
		}
	}
	return names
}

// plainJSON is raw with each letter written as itself, as JSON can give one as
// its number, and a text without its quotes.
func plainJSON(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	if text, ok := v.(string); ok {
		return text
	}
	plain, _ := json.Marshal(v)
	return string(plain)
}

// whyNot is err, about the file id of f in config folder dir, in words. dir can
// be this computer's with a setup's files put in, and only what's from here
// makes it hide any.
func (c Computer) whyNot(err error, dir string, f folder, id string) string {
	var here [][]byte
	for _, one := range chain(dir, f, id) {
		if mine, err := readFile(filepath.Join(c.ConfigDir, f.name, one.ID+f.ext)); err == nil && bytes.Equal(mine, one.Data) {
			here = append(here, one.Data)
		}
	}
	return quiet(clean(reason(err)), here)
}

// FileWhy is err, about the theme or agent id in this computer's config folder
// dir, with kind saying which, without what may be a password.
func FileWhy(dir, kind, id string, err error) string {
	i := slices.IndexFunc(folders, func(f folder) bool { return f.one == kind })
	var files [][]byte
	for _, one := range chain(dir, folders[i], id) {
		files = append(files, one.Data)
	}
	return quiet(err.Error(), files)
}

// quiet is text, what's wrong with files. It's not said when one of them looks
// like it has a password in it, as an error can quote a part of one too short to
// look like it.
func quiet(text string, files [][]byte) string {
	if slices.ContainsFunc(files, fileSecret) {
		return "what's wrong with it is " + NotSaid
	}
	if i := strings.Index(text, "invalid character"); i >= 0 {
		text = text[:i] + "it isn't JSON that can be read" // Go's words have a letter of the file
	}
	return Said(text)
}

// fileSecret is whether a file, or a line of one, looks like it has a password
// in it.
func fileSecret(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if head, ok := bytes.CutPrefix(data, []byte("---")); ok { // a role, and nothing wrong is ever its prompt
		data, _, _ = bytes.Cut(head, []byte("\n---"))
	}
	if secretLine(string(data)) > 0 {
		return true
	}
	if json.Valid(data) {
		return secretIn(allOf(json.NewDecoder(bytes.NewReader(data))))
	}
	return secretArg(string(data)) // text by text above, as two fields side by side can look like one
}

// FileSaid is text, all of the agent or role file at path (in the config folder)
// on this computer, unless it may have a password in it. In doubt none of it is
// said, as somebody can open the file itself, and there are too many ways to lay
// out a password to find the lines it's on.
func FileSaid(path, text string) string {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "\ufeff"), "<U+FEFF>"))
	switch {
	case strings.HasPrefix(path, "agents/") && !json.Valid([]byte(text)):
		return "not shown, as it can't be read as JSON"
	case secretWord().MatchString(text) || fileSecret([]byte(text)) || Said(text) == NotSaid:
		return "not shown, as it has a word like password, key or token in it. Open the file once it's back to read it"
	}
	return text
}

// ProblemSaid is a problem with a settings file on this computer, without its
// words when what they're about looks like it has a password in it.
func ProblemSaid(p settings.Problem) string {
	name, _, _ := strings.Cut(p.Key, ".")
	raw, _ := settings.RawValue(p.Path, name)
	line := ""
	if data, err := os.ReadFile(p.Path); err == nil && p.Line > 0 {
		if lines := strings.Split(string(data), "\n"); p.Line <= len(lines) {
			line = lines[p.Line-1]
		}
	}
	if LooksSecret(name, raw) || line != "" && fileSecret([]byte(line)) || Said(p.Error()) == NotSaid {
		return fmt.Sprintf("%s line %d: what's wrong is %s", filepath.Base(p.Path), p.Line, NotSaid)
	}
	return p.Error()
}

// secretHere is whether v, a value of p's on this computer, looks like one. A
// switch, a number or one of a list of choices never does.
func secretHere(p settings.Part, v any) bool {
	switch v := v.(type) {
	case nil, bool, int, float64:
		return false
	case string:
		if p.Setting.Name == "keys" && p.Entry != nil && keyname.Nearly(v) {
			return false // whatever words are in the name it's for
		}
		if v == "" || p.Entry == nil && p.Setting.Choices != nil && slices.ContainsFunc(p.Setting.Choices(), func(c settings.Choice) bool { return c.Value == v }) {
			return false
		}
	}
	raw, err := json.Marshal(v)
	name := dotted(p)
	if p.Setting.Name == "standingProjects" {
		name = p.Setting.Name // the rest is what somebody called it
	}
	return err != nil || LooksSecret(name, raw)
}

// showHere is show for a value that's on this computer.
func showHere(p settings.Part, v any, declared settings.PluginSettings) string {
	if secretHere(p, v) && show(p, v, declared) != hiddenValue {
		return NotSaid
	}
	return show(p, v, declared)
}
