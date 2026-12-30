package keys

import (
	"regexp"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

// The names follow "Names and values" in docs/design-guidelines.md: somebody
// who has never used InOut knows from a row what it does.
func TestNamesMakeSenseToSomebodyNew(t *testing.T) {
	number := regexp.MustCompile(`(?i)\bcolumns? [12]\b`)
	seen := map[string]Action{}
	for _, r := range setup(nil).Rows() {
		if other, twice := seen[r.Label]; twice {
			t.Errorf("%s and %s are both called %q", other, r.Action, r.Label)
		}
		seen[r.Label] = r.Action
		for _, text := range []string{r.Label, r.About} {
			if number.MatchString(text) || strings.ContainsAny(text, "—–") || strings.Contains(text, "Focus the") {
				t.Errorf("%s says %q", r.Action, text)
			}
		}
		if !strings.HasSuffix(r.About, ".") {
			t.Errorf("%s doesn't say what it does: %q", r.Action, r.About)
		}
		for word, is := range map[string]string{"harness": "the Claude that looks after", "float": "a pop-up shell"} {
			if strings.Contains(strings.ToLower(r.Label), word) && !strings.Contains(r.About, is) {
				t.Errorf("%s has %q in its name and doesn't say it's %s: %q", r.Action, word, is, r.About)
			}
		}
	}
	for _, g := range Resolve(settings.Shipped()).Menu() {
		for _, it := range g.Items {
			if number.MatchString(it.Label) {
				t.Errorf("the menu says %q", it.Label)
			}
		}
	}
}

// A name somebody learnt before still finds its row.
func TestOldNamesFindTheirRow(t *testing.T) {
	rows := setup(nil).Rows()
	var entries []settings.Entry
	for _, r := range rows {
		entries = append(entries, settings.Entry{Name: string(r.Action), Label: r.Label, About: r.About, Find: r.Find})
	}
	find := settings.NewFinder(entries)
	for _, r := range rows {
		for _, was := range r.Action.OldLabels() {
			found := false
			for _, i := range find.Whole(was) {
				found = found || rows[i].Action == r.Action
			}
			if !found {
				t.Errorf("%q doesn't find %q", was, r.Label)
			}
		}
	}
}
