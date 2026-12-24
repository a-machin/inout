package setupfile

import (
	"encoding/json"
	"slices"
	"strings"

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
	tellingKey  = onUse(`(?i)"[^"]*(passphrase|credential|private[_-]?key)[^"]*"\s*:`)
)

// NotSaid is said for a value already on this computer that looks like a
// password. What's put into words here is printed, to an agent too. What a
// setup brings is said whole, as somebody has to see what it would start
// before they say yes.
const NotSaid = "not shown, as it looks like it has a password in it"

// said is text, unless it looks like it has a password in it.
func said(text string) string {
	if raw, err := json.Marshal(text); err != nil || LooksSecret("", raw) {
		return NotSaid
	}
	return text
}

// secretHere is whether v, a value of p's on this computer, looks like one. A
// switch, a number or one of a list of choices never does.
func secretHere(p settings.Part, v any) bool {
	switch v := v.(type) {
	case nil, bool, int, settings.ThemeChoice:
		return false
	case string:
		if v == "" || p.Entry == nil && p.Setting.Choices != nil && slices.ContainsFunc(p.Setting.Choices(), func(c settings.Choice) bool { return c.Value == v }) {
			return false
		}
	}
	raw, err := json.Marshal(v)
	return err != nil || LooksSecret(dotted(p), raw)
}

// showHere is show for a value that's on this computer.
func showHere(p settings.Part, v any, declared settings.PluginSettings) string {
	if secretHere(p, v) && show(p, v, declared) != hiddenValue {
		return NotSaid
	}
	return show(p, v, declared)
}
