package keys

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

// Two actions given one key: the same one has it every time, and it's said.
func TestAKeyGivenToTwoActions(t *testing.T) {
	own := map[string]string{"zoom": "ctrl+n", "palette": "ctrl+n", "board": "ctrl+n", "forum": "ctrl+n", "detach": "ctrl+n"}
	first, _ := Resolve(settings.Settings{Prefix: "ctrl+b", Keys: own}).Direct("ctrl+n")
	for range 50 {
		if got, _ := Resolve(settings.Settings{Prefix: "ctrl+b", Keys: own}).Direct("ctrl+n"); got != first {
			t.Fatalf("ctrl+n was %s's, and is now %s's", first, got)
		}
	}
	problems := OwnProblems(settings.Settings{Prefix: "ctrl+b", Keys: own})
	if len(problems) != 4 {
		t.Fatalf("problems %+v", problems)
	}
	for _, p := range problems {
		if Action(p.Name) == first || !strings.Contains(p.Text, string(first)+" has it") {
			t.Errorf("%s: %s, but %s has it", p.Name, p.Text, first)
		}
	}
}

func TestProblemsWithOwnKeys(t *testing.T) {
	for name, tc := range map[string]struct {
		own  map[string]string
		want string // "" for no problem
	}{
		"a slip":                         {map[string]string{"new-tba": "ctrl+n"}, "new-tba isn't an action: did you mean new-tab?"},
		"nothing like it":                {map[string]string{"xyzzy": "ctrl+n"}, "xyzzy isn't an action"},
		"the prefix":                     {map[string]string{"zoom": "ctrl+b"}, "it's the prefix"},
		"a plugin's command":             {map[string]string{"tally.reset": "ctrl+n"}, ""},
		"an old name":                    {map[string]string{"notes.open": "ctrl+n"}, ""},
		"another's default":              {map[string]string{"zoom": "ctrl+t"}, ""},
		"none":                           {map[string]string{"zoom": "", "palette": ""}, ""},
		"the same key, written two ways": {map[string]string{"zoom": "shift+ctrl+n", "palette": "ctrl+shift+n"}, "has it"},
	} {
		got := OwnProblems(settings.Settings{Prefix: "ctrl+b", Keys: tc.own})
		if tc.want == "" {
			if len(got) != 0 {
				t.Errorf("%s: %+v", name, got)
			}
		} else if len(got) != 1 || !strings.Contains(got[0].Text, tc.want) {
			t.Errorf("%s: %+v, want %q", name, got, tc.want)
		}
	}
}
