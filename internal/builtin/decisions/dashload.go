package decisions

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// dashLoader reads every decision in the store through the per-file cache,
// which rereads only the files that changed, and says whether the set
// differs from the last one it returned.
type dashLoader struct {
	home  string
	every func(home string) ([]store.Located, int, error)
	last  []pane.DashDecision
	have  bool
	// mapped is each decision as last mapped, with the store copy it was
	// mapped from, so one that hasn't changed isn't mapped again (the cache
	// hands out fresh copies, so they are compared by value).
	mapped map[string]mappedDecision
}

type mappedDecision struct {
	from store.Decision
	to   pane.DashDecision
}

func newDashLoader(home string) *dashLoader {
	return &dashLoader{home: home, every: newEveryCache().Every, mapped: map[string]mappedDecision{}}
}

// scan returns the full set sorted by Repo, then Number, then store folder,
// and whether it differs from the last scan. A file that fails to parse is
// left out until it parses, except that a file read well before keeps its
// last good copy (the cache does this).
func (l *dashLoader) scan() ([]pane.DashDecision, bool) {
	located, _, err := l.every(l.home)
	if err != nil {
		// Keep showing what we had.
		return l.last, false
	}
	root := store.Root(l.home)
	out := make([]pane.DashDecision, 0, len(located))
	seen := make(map[string]mappedDecision, len(located))
	for _, loc := range located {
		if loc.Decision == nil {
			continue
		}
		key := loc.Repo + "/" + loc.Decision.ID
		if m, ok := l.mapped[key]; ok && reflect.DeepEqual(m.from, *loc.Decision) {
			seen[key] = m
			out = append(out, m.to)
			continue
		}
		b, err := json.Marshal(loc.Decision)
		if err != nil {
			continue
		}
		var d pane.DashDecision
		if json.Unmarshal(b, &d) != nil {
			continue
		}
		d.Repo = store.RepoName(loc.Repo)
		d.Folder = filepath.Join(root, loc.Repo)
		seen[key] = mappedDecision{from: *loc.Decision, to: d}
		out = append(out, d)
	}
	l.mapped = seen
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		if out[i].Number != out[j].Number {
			return out[i].Number < out[j].Number
		}
		return out[i].Folder < out[j].Folder
	})
	changed := !l.have || !reflect.DeepEqual(out, l.last)
	l.last, l.have = out, true
	return out, changed
}

// runTab runs the decisions tab, whose dashboard reads the store itself.
func runTab(getenv func(string) string) error {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return errors.New("no home folder, so no decisions folder to read")
	}
	return pane.RunTab(getenv, newDashLoader(home).scan)
}
