package server

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// A post's affects names sessions by key. Most sessions in a project with no
// plan have none, so a tab's id or its title will do too. Which session that is
// is settled as the post is made and kept in it (Tabs in work.Post), so it still
// reaches it after a rename or a restart.

// whoMost is the most sessions whoThereIs names.
const whoMost = 20

// keyLike is a name that means a workstream or a session with that key.
var keyLike = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^(?i:main|all|a|inout|[0-9]+[a-z]+[0-9]*)$`)
})

// addressed is affects as a post keeps it: each tab's id or title as its key, or
// as its title with its tab in tabs. none is the names no open session among
// records has, or more than one does.
func addressed(records []store.TabRecord, affects []string) (names, tabs, none []string) {
	add := func(to *[]string, name string) {
		if !slices.Contains(*to, name) {
			*to = append(*to, name)
		}
	}
	for _, a := range affects {
		if a == "" || a == "all" || hasKey(records, a) {
			add(&names, a)
			continue
		}
		found := called(records, a)
		if len(found) != 1 {
			add(&names, a)
			if !slices.ContainsFunc(none, func(n string) bool { return strings.EqualFold(n, a) }) {
				none = append(none, a)
			}
			continue
		}
		r := found[0]
		name := sessionName(r)
		alone := !reachesOthers(records, name, r)
		if !alone {
			name = r.ID
		}
		if r.Key == "" || !alone {
			add(&tabs, r.ID)
		}
		add(&names, name)
	}
	return names, tabs, none
}

// reachesOthers is whether name, taken as a key, is for another session than r.
func reachesOthers(records []store.TabRecord, name string, r store.TabRecord) bool {
	return name == "all" || slices.ContainsFunc(records, func(o store.TabRecord) bool {
		return o.ID != r.ID && o.Key != "" && work.Names([]string{name}, o.Key, true)
	})
}

// laterFor is names with each tab's id or title as its key, or as its id when it
// has none or its key is for others too.
func laterFor(records []store.TabRecord, names []string) []string {
	out := slices.Clone(names)
	for i, a := range names {
		if a == "" || a == "all" || hasKey(records, a) {
			continue
		}
		if found := called(records, a); len(found) == 1 {
			out[i] = found[0].ID
			if key := found[0].Key; key != "" && !reachesOthers(records, key, found[0]) {
				out[i] = key
			}
		}
	}
	return out
}

// reached is the tabs of the sessions among records that a post is for when it
// affects names.
func reached(records []store.TabRecord, names []string) (out []string) {
	p := work.Post{}
	p.Affects, p.Tabs, _ = addressed(records, names)
	for _, r := range records {
		if p.Names(r.ID, r.Key, newestOnWorkstream(records, r.Key)) {
			out = append(out, r.ID)
		}
	}
	return out
}

// hasKey is whether a is the key of a session among records ("1B1", "main") or
// a workstream with one open ("1B").
func hasKey(records []store.TabRecord, a string) bool {
	return slices.ContainsFunc(records, func(r store.TabRecord) bool {
		return r.Key != "" && !r.Closing && work.Names([]string{a}, r.Key, true)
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
		case a == "" || keyLike().MatchString(a):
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
	if t := sessionTitle(r); t != "" && !keyLike().MatchString(t) {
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
		if to := reached(records, []string{name}); len(to) != 1 || to[0] != r.ID || unseen.First(name) != "" { // cleaned on its way, it would be nobody's
			says = fmt.Sprintf("%q (%s)", r.ID, unseen.Out(name))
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
