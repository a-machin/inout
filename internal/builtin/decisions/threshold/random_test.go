package threshold

import (
	"cmp"
	"flag"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

var sequences = flag.Int("sequences", 100, "how many random sequences to try")

// Whatever the person and the agents do, in any order: no agent raises a step, the
// one the person set stays, their move gives the project's, and InOut was last told
// what each session is on. What is right is worked out here from the README's
// table, never asked of Steps. Run with -sequences 5000 after a change here.
func TestRandomSequencesKeepTheRules(t *testing.T) {
	for seed := range *sequences {
		if said := randomSequence(t, int64(seed)); said != "" {
			t.Fatalf("seed %d\n%s", seed, said)
		}
	}
}

// aTab is a session, and what the person did about its step.
type aTab struct {
	id, project string
	placed      Placed
	reopened    string
	set         Step // by the person, 0 for none
	// Once closed: the step it was on, whether that was below its project's, and
	// whether an agent has reopened it as the person's.
	step        Step
	held, given bool
	off         bool // it closed with the plugin off
	// One started by an unknown session waits for it, and so does one that starts,
	// which is worked out again when the first is changed. by is that starter.
	waits bool
	by    *aTab
}

func randomSequence(t *testing.T, seed int64) (said string) {
	r := rand.New(rand.NewSource(seed))
	dir := t.TempDir()
	s := NewSteps(dir)
	projects := []string{"", "a", "b", "c"}
	set := map[string]Step{} // by the person, for each project
	projectOn := func(p string) Step { return cmp.Or(set[p], DefaultStep) }
	var open, closed []*aTab
	var did []string
	var toldProjects, toldTabs map[string]Step
	at, n := int64(0), 0
	on := func(x *aTab) Step { return s.For(x.id, x.project) }
	tell := func() { toldProjects, toldTabs = s.All() }
	place := func(x *aTab) {
		if s.Place(x.id, x.project, x.placed, x.reopened) {
			tell()
		}
	}
	add := func(project string, p Placed, reopened string) *aTab {
		n++
		x := &aTab{id: fmt.Sprintf("t%d", n), project: project, placed: p, reopened: reopened}
		place(x)
		open = append(open, x)
		return x
	}
	fail := func(format string, a ...any) string {
		return strings.Join(did, "\n") + "\n-> " + fmt.Sprintf(format, a...)
	}
	// mostFor is the highest a waiting session may be on now, by its starter.
	mostFor := func(x *aTab) Step {
		most := projectOn(x.project)
		if by := x.by; by.set != 0 || on(by) < projectOn(by.project) || set[x.project] == 0 {
			most = min(most, on(by))
		}
		return most
	}
	restart := func() {
		s = NewSteps(dir)
		s.TakeIn(func() {
			for range 2 {
				for _, o := range open {
					place(o)
				}
			}
		})
		tell()
	}
	tell()
	add("a", Placed{}, "")
	for range 25 {
		p := projects[r.Intn(len(projects))]
		if len(open) == 0 {
			add(p, Placed{}, "")
		}
		x := open[r.Intn(len(open))]
		before := map[string]Step{}
		for _, o := range open {
			before[o.id] = on(o)
		}
		excused := func(*aTab) bool { return false } // by what the person did
		switch r.Intn(10) {
		case 0:
			x.set, x.waits = Step(r.Intn(5)), false
			did = append(did, fmt.Sprintf("the person sets %s to %d", x.id, x.set))
			s.SetTab(x.id, x.set)
			tell()
			excused = func(o *aTab) bool { return o == x }
		case 1:
			if p == "" {
				continue
			}
			set[p] = Step(r.Intn(5))
			did = append(did, fmt.Sprintf("the person sets project %s to %d", p, set[p]))
			s.SetProject(p, set[p])
			tell()
			excused = func(o *aTab) bool { return o.project == p }
		case 2:
			if x.project == p {
				continue
			}
			did = append(did, fmt.Sprintf("the person moves %s from %q to %q", x.id, x.project, p))
			x.project, x.placed, x.waits = p, Placed{}, false
			place(x)
			if want := cmp.Or(x.set, projectOn(p)); on(x) != want {
				return fail("%s is on %d, want %d", x.id, on(x), want)
			}
			excused = func(o *aTab) bool { return o == x }
		case 3, 4:
			if x.project == p {
				continue
			}
			at++
			did = append(did, fmt.Sprintf("an agent moves %s from %q to %q", x.id, x.project, p))
			x.placed = Placed{How: "moved", By: "main", Was: x.project, At: at}
			x.project, x.waits = p, false
			place(x)
			if want := min(before[x.id], projectOn(p)); x.set == 0 && on(x) != want {
				return fail("%s is on %d, want %d", x.id, on(x), want)
			}
		case 5:
			at++
			most, by := projectOn(p), x.id
			if r.Intn(4) == 0 {
				by, most = "unknown", min(most, DefaultStep)
			} else if x.set != 0 || before[x.id] < projectOn(x.project) || set[p] == 0 {
				most = min(most, before[x.id])
			}
			y := add(p, Placed{How: "started", By: by, At: at}, "")
			if y.waits = by == "unknown" || x.waits; by != "unknown" {
				y.by = x
			}
			did = append(did, fmt.Sprintf("%s starts %s in %q", by, y.id, p))
			if on(y) > most {
				return fail("%s is on %d, want at most %d", y.id, on(y), most)
			}
		case 6:
			did = append(did, "close "+x.id)
			x.step, x.held = before[x.id], before[x.id] < projectOn(x.project)
			open = slices.DeleteFunc(open, func(o *aTab) bool { return o == x })
			closed = append(closed, x)
			if x.off = r.Intn(4) == 0; x.off {
				did = append(did, "with the plugin off")
				restart()
			} else if s.Closed(x.id) {
				tell()
			}
		case 7, 8:
			old, isOpen := x, true
			if len(closed) > 0 && r.Intn(3) > 0 {
				old, isOpen = closed[r.Intn(len(closed))], false
			}
			step, held := old.step, old.held
			if isOpen {
				step, held = before[old.id], before[old.id] < projectOn(old.project)
			} else if old.off && !held {
				step = cmp.Or(old.set, projectOn(old.project)) // it's taken as still open
			}
			if r.Intn(3) > 0 {
				p = old.project
			}
			var by Placed
			who, carries := "the person", old.set != 0
			if r.Intn(2) == 0 {
				at++
				who, by = "an agent", Placed{How: "started", By: x.id, At: at}
				carries = carries && !isOpen && !old.off && !old.given
				old.given = old.given || carries
			}
			y := add(p, by, old.id)
			if by.How != "" && x.waits {
				y.waits, y.by = true, x
			}
			did = append(did, fmt.Sprintf("%s reopens %s as %s in %q", who, old.id, y.id, p))
			if carries {
				y.set = old.set // checked below
				break
			}
			most := projectOn(p)
			if held || old.set != 0 || p != old.project {
				most = min(most, step)
			}
			if on(y) > most {
				return fail("%s is on %d, want at most %d", y.id, on(y), most)
			}
		case 9:
			did = append(did, "restart")
			restart()
		}
		// The plugin works those out again as each tab changes.
		for range 2 {
			for _, o := range open {
				place(o)
			}
		}
		for _, o := range open {
			if b, was := before[o.id]; was && !excused(o) && on(o) != b && !(o.waits && o.by != nil && on(o) <= mostFor(o)) && (on(o) > b || o != x) {
				return fail("%s went from %d to %d", o.id, b, on(o))
			}
			if o.set != 0 && on(o) != o.set {
				return fail("%s is on %d, and the person set %d", o.id, on(o), o.set)
			}
			if told := cmp.Or(toldTabs[o.id], toldProjects[o.project], DefaultStep); told != on(o) {
				return fail("%s is on %d, and InOut was told %d", o.id, on(o), told)
			}
		}
		if !maps.Equal(toldProjects, notZero(set)) {
			return fail("InOut was told %v of the projects, want %v", toldProjects, set)
		}
	}
	return ""
}

func notZero(m map[string]Step) map[string]Step {
	m = maps.Clone(m)
	maps.DeleteFunc(m, func(_ string, st Step) bool { return st == 0 })
	return m
}
