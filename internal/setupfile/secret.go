package setupfile

import (
	"encoding/json"
	"regexp"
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
	return tellingKey.Match(value) || slices.ContainsFunc(strings.Split(name, "."), func(part string) bool {
		return tellingName.MatchString(part) || secretPart(settings.Part{Entry: []string{part}, Raw: value})
	})
}

// Names for a secret that Redact doesn't know, and one as a key in JSON.
var (
	tellingName = regexp.MustCompile(`(?i)^secrets?$|passphrase|credential|private[_-]?key`)
	tellingKey  = regexp.MustCompile(`(?i)"[^"]*(passphrase|credential|private[_-]?key)[^"]*"\s*:`)
)
