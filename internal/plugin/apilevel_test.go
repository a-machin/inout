package plugin

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// levelRow is one name in a Level table and what its Needs column says:
// the permission in backticks, "" for none, or "-" when the column is empty.
type levelRow struct{ name, needs string }

// levelNames is the names in the first column of the table under the
// "### Level <level>" heading of docs/plugins.md, each in backticks, with
// its Needs (third) column.
func levelNames(t *testing.T, doc, level string) []levelRow {
	t.Helper()
	heading := "### Level " + level
	_, after, ok := strings.Cut(doc, "\n"+heading+"\n")
	if !ok {
		t.Fatalf("docs/plugins.md has no %q heading", heading)
	}
	code := regexp.MustCompile("`([^`]+)`")
	var names []levelRow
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
		needs := "-"
		if len(cells) > 4 {
			cell := strings.TrimSpace(cells[3])
			switch m := code.FindStringSubmatch(cell); {
			case m != nil:
				needs = m[1]
			case strings.HasPrefix(cell, "none"):
				needs = ""
			}
		}
		for _, m := range code.FindAllStringSubmatch(cells[1], -1) {
			names = append(names, levelRow{m[1], needs})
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
	rows := levelNames(t, string(data), "1")
	var documented []string
	for _, r := range rows {
		documented = append(documented, r.name)
	}

	// The Needs column says the permission the host checks.
	for _, r := range rows {
		want, isMethod := MethodPermission[r.name]
		if perm, isEvent := EventPermission[r.name]; isEvent {
			want = perm
		} else if !isMethod {
			if !slices.Contains(OwnNotifications, r.name) {
				continue // a request InOut sends: nothing is checked on it
			}
			want = ""
		}
		if r.needs != want {
			t.Errorf("the Level 1 table says %s needs %q, but the host checks %q", r.name, r.needs, want)
		}
	}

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
