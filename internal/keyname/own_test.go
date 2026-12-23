package keyname

import (
	"strings"
	"testing"
)

func TestParseOwn(t *testing.T) {
	for text, want := range map[string]Own{
		"":                    {HasDirect: true},
		"ctrl+n":              {Direct: "ctrl+n", HasDirect: true},
		"shift+ctrl+n":        {Direct: "ctrl+shift+n", HasDirect: true},
		"prefix F":            {After: "F", HasAfter: true},
		"prefix shift+f":      {After: "F", HasAfter: true},
		"prefix shift+tab":    {After: "shift+tab", HasAfter: true},
		"prefix ,":            {After: ",", HasAfter: true},
		"ctrl+n prefix F":     {"ctrl+n", "F", true, true},
		"prefix cmd+j ctrl+n": {"ctrl+n", "super+j", true, true},
	} {
		if got, err := ParseOwn(text); err != nil || got != want {
			t.Errorf("%q is %+v, %v; want %+v", text, got, err, want)
		}
	}
	for text, want := range map[string]string{
		"prefix":            "needs a key",
		"prefix F prefix G": "one key after the prefix",
		"ctrl+n ctrl+m":     "one direct key",
		"prefix hyperspace": "isn't a key",
		"nonsense":          "isn't a key",
		"prefix shift+1":    "write the character",
	} {
		if _, err := ParseOwn(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}
