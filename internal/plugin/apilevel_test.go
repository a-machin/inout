package plugin

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// levelNames is the names in the first column of the table under the
// "### Level <level>" heading of docs/plugins.md, each in backticks.
func levelNames(t *testing.T, doc, level string) []string {
	t.Helper()
	heading := "### Level " + level
	_, after, ok := strings.Cut(doc, "\n"+heading+"\n")
	if !ok {
		t.Fatalf("docs/plugins.md has no %q heading", heading)
	}
	code := regexp.MustCompile("`([^`]+)`")
	var names []string
	inTable := false
	for _, line := range strings.Split(after, "\n") {
		if !strings.HasPrefix(line, "|") {
			if inTable {
				break
			}
			continue
		}
		inTable = true
		cells := strings.Split(line, "|")
		if len(cells) < 3 || strings.HasPrefix(strings.TrimSpace(cells[1]), "---") {
			continue
		}
		for _, m := range code.FindAllStringSubmatch(cells[1], -1) {
			names = append(names, m[1])
		}
	}
	if len(names) == 0 {
		t.Fatalf("the table under %q names nothing", heading)
	}
	return names
}

// TestAPILevelDocMatches checks docs/plugins.md's Level 1 table against
// what the host serves and sends: every method a plugin calls, every event,
// the plugin's own notifications and the requests InOut sends, both ways.
func TestAPILevelDocMatches(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "plugins.md"))
	if err != nil {
		t.Fatal(err)
	}
	documented := levelNames(t, string(data), "1")

	var served []string
	for m := range MethodPermission {
		served = append(served, m)
	}
	for e := range EventPermission {
		served = append(served, e)
	}
	served = append(served, OwnNotifications...)
	served = append(served, ServerRequests...)

	for _, name := range served {
		if !slices.Contains(documented, name) {
			t.Errorf("%s is served but not in the Level 1 table", name)
		}
	}
	for _, name := range documented {
		if !slices.Contains(served, name) {
			t.Errorf("the Level 1 table has %s, which the host doesn't serve or send", name)
		}
	}
	slices.Sort(documented)
	if d := slices.Compact(slices.Clone(documented)); len(d) != len(documented) {
		t.Errorf("the Level 1 table names something twice: %v", documented)
	}
}
