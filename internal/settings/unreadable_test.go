package settings

import (
	"errors"
	"strings"
	"testing"
)

// A file that isn't JSON says which line, and none of what's there.
func TestWhereAFileStopsBeingJSON(t *testing.T) {
	for data, line := range map[string]int{
		"{\n  \"motion\": \"off\",\n  \"vim\": on\n}\n":  3,
		"{\n  \"motion\": \"off\"\n  \"vim\": true\n}\n": 3,
		"{\"vim\": false, nope":                          1,
		"{\n  \"keys\": {\"zoom\": tru}\n}":              2,
		"{\n  \"wheelLines\": 4,\n}":                     3,
		"{\n  \"wheelLines\": 4":                         2,
		"{\n  \"token\": Qwerty-made-up-1\n}":            2,
		"{\n  \"token\": \"Qwerty\\made-up-1\"\n}":       2,
	} {
		_, err := Reload(write(t, data), Settings{})
		var p *Problem
		if !errors.As(err, &p) || p.Line != line {
			t.Errorf("%q: %+v", data, p)
			continue
		}
		_, wrote := changed("settings.json", []byte(data), nil, nil)
		if said := err.Error() + wrote.Error(); strings.Contains(said, "character") || strings.Contains(said, "made-up") || strings.Contains(said, "Qwerty") {
			t.Errorf("%q says %s", data, said)
		}
	}
}
