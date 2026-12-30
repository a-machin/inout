package server

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// A post's affects names sessions by key. Most sessions in a project with no
// plan have none, so a tab's id or its title will do too. Which session that is
// is settled as the post is made and kept in it (Tabs in work.Post), so it still
// reaches it after a rename or a restart.

// whoMost is the most sessions whoThereIs names.
const whoMost = 20

// keyLike is a name that means a workstream or a session with that key.
var keyLike = regexp.MustCompile(`^(?i:main|all|a|inout|[0-9]+[a-z]+[0-9]*)$`)

// addressed is affects as a post keeps it: each tab's id or title as its key,
// and one with no key by its title, with its tab in tabs. none is the names no
// open session among records has, or more than one does.
func addressed(records []store.TabRecord, affects []string) (names, tabs, none []string) {
	for _, a := range affects {
		if a == "" || a == "all" || hasKey(records, a) {
			names = append(names, a)
			continue
		}
		found := called(records, a)
		if len(found) != 1 {
			names, none = append(names, a), append(none, a)
			continue
		}
		r := found[0]
		name := sessionName(r)
		if r.Key == "" {
			tabs = append(tabs, r.ID)
			if hasKey(records, name) { // it would reach that one too
				name = r.ID
			}
		}
		names = append(names, name)
	}
	return names, tabs, none
}

// laterFor is names with each tab's id or title as its key, or as its id when it
// has none.
func laterFor(records []store.TabRecord, names []string) []string {
	out := slices.Clone(names)
	for i, a := range names {
		if a == "" || a == "all" || hasKey(records, a) {
			continue
		}
		if found := called(records, a); len(found) == 1 {
			out[i] = cmp.Or(found[0].Key, found[0].ID)
		}
	}
	return out
}

// hasKey is whether a is the key of a session among records ("1B1", "main") or
// a workstream with one open ("1B").
func hasKey(records []store.TabRecord, a string) bool {
	return slices.ContainsFunc(records, func(r store.TabRecord) bool {
		return r.Key != "" && work.Names([]string{a}, r.Key, true)
	})
}

// called is the sessions among records that a is for when it isn't a key: the one
// whose tab's id it is, or else those with that title, or else those whose tab
// has that name, as a rename changes only the name. One that would do for a key
// never counts, so that nobody can be given what was for the main agent by being
// called main.
func called(records []store.TabRecord, a string) []store.TabRecord {
	a = work.OneLine(a)
	var byTitle, byName []store.TabRecord
	for _, r := range records {
		switch {
		case !takesPosts(r):
		case r.ID == a:
			return []store.TabRecord{r}
		case a == "" || keyLike.MatchString(a):
		case strings.EqualFold(work.OneLine(r.Title), a):
			byTitle = append(byTitle, r)
		case strings.EqualFold(work.OneLine(r.Name), a):
			byName = append(byName, r)
		}
	}
	if len(byTitle) > 0 {
		return byTitle
	}
	return byName
}

// namedNobody says that none, names from affects, reached no session in where,
// and why.
func namedNobody(records []store.TabRecord, none []string, where string) string {
	var missing, says []string
	for _, a := range none {
		if n := len(called(records, a)); n > 1 {
			says = append(says, fmt.Sprintf("%d open sessions in %s are named %s, so give one's id: none was woken for it", n, where, a))
		} else {
			missing = append(missing, a)
		}
	}
	if len(missing) > 0 {
		says = slices.Insert(says, 0, fmt.Sprintf("no open session in %s is named %s, so nobody was woken for it", where, strings.Join(missing, " or ")))
	}
	return strings.Join(says, ", and ")
}

// takesPosts is whether r is an agent's own tab, which a post can be for.
func takesPosts(r store.TabRecord) bool {
	return (r.Kind == "claude" || r.Kind == agentKind) && r.InBar() && !r.Closing
}

// sessionTitle is r's title, or its tab's name when it has none.
func sessionTitle(r store.TabRecord) string {
	if t := work.OneLine(r.Title); t != "" {
		return t
	}
	return work.OneLine(r.Name)
}

// sessionName is what the forum calls r: its key, or its title, or its id when
// that could be taken for a key.
func sessionName(r store.TabRecord) string {
	if r.Key != "" {
		return r.Key
	}
	if t := sessionTitle(r); t != "" && !keyLike.MatchString(t) {
		return t
	}
	return r.ID
}

// whoThereIs is a sentence with the names that would reach a session among
// records, for one in tab from that named nobody, or "" when it's alone. Two
// with one title are given by their ids.
func whoThereIs(records []store.TabRecord, from string) string {
	var out []string
	more := 0
	for _, r := range records {
		if !takesPosts(r) || r.ID == from {
			continue
		}
		if len(out) == whoMost {
			more++
			continue
		}
		name := sessionName(r)
		says := fmt.Sprintf("%q", name)
		if r.Key == "" && (hasKey(records, name) || len(called(records, name)) != 1) {
			says = fmt.Sprintf("%q (%s)", r.ID, name)
		}
		out = append(out, says)
	}
	if len(out) == 0 {
		return ""
	}
	who := ". These would do: " + strings.Join(out, ", ")
	if more > 0 {
		who += fmt.Sprintf(" and %d more, which list_tabs has", more)
	}
	return who
}
