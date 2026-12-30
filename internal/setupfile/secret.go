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
	// One of these words with something after it on the line, and a line that ends
	// with one and a colon, so it's on the lines below.
	givenSecret = onUse(`(?i)((key|token|secret|credential|password|passwd|passphrase|passcode|pwd)s?[^a-z\n]|pass["'*` + "`" + `]*[ \t]*[:=])[^\n]*\S`)
	secretBelow = onUse(`(?i)(key|token|secret|credential|password|passwd|passphrase|passcode|pwd|pass)s?["'*` + "`" + `]*[ \t]*[:=]["'*` + "`" + ` \t]*$`)
	tellingKey  = onUse(`(?i)"[^"]*(passphrase|credential|private[_-]?key)[^"]*"\s*:`)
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
	if secretLine(string(data)) > 0 {
		return true
	}
	if json.Valid(data) {
		return secretIn(allOf(json.NewDecoder(bytes.NewReader(data))))
	}
	return secretArg(string(data)) // text by text above, as two fields side by side can look like one
}

// FileSaid is text, all of the agent or role file at path (in the config folder)
// on this computer, without what may be a password. In doubt it isn't said, as
// somebody can open the file itself: an agent's goes whole, and so does one that
// can't be read as JSON. A role loses the lines that may have one.
func FileSaid(path, text string) string {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "\ufeff"), "<U+FEFF>"))
	if strings.HasPrefix(path, "agents/") {
		switch {
		case !json.Valid([]byte(text)):
			return "not shown, as it can't be read as JSON"
		case givenSecret().MatchString(text) || fileSecret([]byte(text)):
			return NotSaid
		}
		return Said(text)
	}
	lines := strings.Split(text, "\n")
	below, some := false, false // in what a line ending with "password:" is about
	for i, l := range lines {
		blank := strings.TrimSpace(l) == ""
		if blank && some {
			below = false
		}
		hide := !blank && (below || givenSecret().MatchString(l) || fileSecret([]byte(l)) || Said(l) == NotSaid)
		some = below && (some || !blank)
		if secretBelow().MatchString(strings.TrimSpace(l)) {
			below, some = true, false
		}
		if hide {
			lines[i] = "(a line " + NotSaid + ")"
		}
	}
	if text = strings.Join(lines, "\n"); fileSecret([]byte(text)) { // one that goes over lines
		return NotSaid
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
