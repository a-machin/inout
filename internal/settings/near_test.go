package settings

import (
	"errors"
	"testing"
)

// A file that isn't JSON says which line, and what's there.
func TestWhereAFileStopsBeingJSON(t *testing.T) {
	for data, want := range map[string]Problem{
		"{\n  \"motion\": \"off\",\n  \"vim\": on\n}\n":  {Line: 3, Near: "on"},
		"{\n  \"motion\": \"off\"\n  \"vim\": true\n}\n": {Line: 3, Near: "vim"},
		"{\"vim\": false, nope":                          {Line: 1, Near: "nope"},
		"{\n  \"keys\": {\"zoom\": tru}\n}":              {Line: 2, Near: "tru"},
		"{\n  \"wheelLines\": 4,\n}":                     {Line: 3, Near: "}"},
		"{\n  \"wheelLines\": 4":                         {Line: 2},
	} {
		_, err := Reload(write(t, data), Settings{})
		var p *Problem
		if !errors.As(err, &p) || p.Line != want.Line || p.Near != want.Near {
			t.Errorf("%q: %+v", data, p)
		}
	}
}
