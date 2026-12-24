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
		"none":                {HasDirect: true},
		"none prefix F":       {After: "F", HasDirect: true, HasAfter: true},
		"prefix none":         {HasAfter: true},
		"ctrl+n prefix none":  {Direct: "ctrl+n", HasDirect: true, HasAfter: true},
		"none prefix none":    {HasDirect: true, HasAfter: true},
	} {
		if got, err := ParseOwn(text); err != nil || got != want {
			t.Errorf("%q is %+v, %v; want %+v", text, got, err, want)
		}
		if back, err := ParseOwn(want.String()); err != nil || back != want {
			t.Errorf("%+v is written %q, which reads as %+v, %v", want, want.String(), back, err)
		}
	}
	for text, want := range map[string]string{
		"prefix":                    "needs a key",
		"prefix F prefix G":         "one key after the prefix",
		"ctrl+n ctrl+m":             "one direct key",
		"none ctrl+m":               "one direct key",
		"prefix none none prefix F": "one key after the prefix",
		"prefix hyperspace":         "isn't a key",
		"nonsense":                  "isn't a key",
		"prefix shift+1":            "write the character",
	} {
		if _, err := ParseOwn(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}
