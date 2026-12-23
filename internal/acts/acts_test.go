package acts

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
)

// Every action with a key is one an agent can run, or says why not. A new one
// in keys.go fails here until somebody decides.
func TestEveryActionIsDecided(t *testing.T) {
	all := append(keys.All(), keys.ListDown, keys.ListUp, keys.ListTop, keys.ListBottom, keys.ListOpen, keys.ListFold,
		keys.ListBack, keys.Search, keys.NewProject, keys.Archive, keys.Restore, keys.Record, keys.NextLink, keys.PrevLink,
		keys.SendToTab)
	for _, a := range all {
		_, can := Find(string(a))
		why := WhyNot(string(a))
		if can == (why != "") {
			t.Errorf("%s: an agent can run it: %v, why not: %q; give it one or the other", a, can, why)
		}
	}
}

func TestWhatAsksFirstOrIsNeverAnAgentsIsNotInTheList(t *testing.T) {
	for _, name := range []string{"quit-all", "detach", "reload-tab", "reload-all-tabs", "send-to-tab", "load-setup", "undo-setup", "improve-prompt", "palette"} {
		if _, can := Find(name); can {
			t.Errorf("an agent can run %s", name)
		}
	}
}

func TestTheListReadsWell(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range All() {
		if a.Name == "" || a.What == "" || seen[a.Name] {
			t.Errorf("%+v needs a name of its own and what it does", a)
		}
		seen[a.Name] = true
		if strings.HasSuffix(a.What, ".") {
			t.Errorf("%s: %q ends with a full stop", a.Name, a.What)
		}
	}
	if len(seen) == 0 {
		t.Fatal("no actions")
	}
}

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{"beta": "beta", "No repo": "'No repo'", "": "''", "it's $(x)": `'it'\''s $(x)'`, "a&b": "'a&b'"} {
		if got := Quote(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}
