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
	// shell is no session being in it now, and ran that one has been.
	// old is the tab it was opened for, which can still be open and get one later.
	shell, ran bool
	// unnamed is a new tab nobody is known to have opened, until somebody is.
	unnamed bool
	old     *aTab
}

func randomSequence(t *testing.T, seed int64) (said string) {
	r := rand.New(rand.NewSource(seed))
	dir := t.TempDir()
	s := NewSteps(dir)
	// Every other one has an InOut that always says who, which can lose it.
	says := seed%2 == 1
	s.SaysWho(says)
	projects := []string{"", "a", "b", "c"}
	set := map[string]Step{} // by the person, for each project
	projectOn := func(p string) Step { return cmp.Or(set[p], DefaultStep) }
	var open, closed []*aTab
	var did []string
	var toldProjects, toldTabs map[string]Step
	at, n := int64(openBefore), 0
	byPerson := func() Placed {
		if !says {
			return Placed{}
		}
		at++
		return Placed{How: "user", At: at}
	}
	byNobody := func() Placed {
		if at++; r.Intn(2) == 0 {
			return Placed{How: "plugin", By: "x", At: at}
		}
		return Placed{}
	}
	on := func(x *aTab) Step { return s.For(x.id, x.project) }
	tell := func() { toldProjects, toldTabs = s.All() }
	place := func(x *aTab) {
		put := s.Place
		if x.shell {
			put = s.PlaceShell
		}
		if put(x.id, x.project, x.placed, x.reopened) {
			tell()
		}
	}
	add := func(project string, p Placed, reopened string) *aTab {
		n++
		x := &aTab{id: fmt.Sprintf("t%d", n), project: project, placed: p, reopened: reopened, shell: r.Intn(4) == 0}
		x.ran = !x.shell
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
		if says && !x.by.ran {
			most = min(most, DefaultStep)
		}
		return most
	}
	restart := func() {
		s = NewSteps(dir)
		s.SaysWho(says)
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
	add("a", byPerson(), "")
	for range 25 {
		p := projects[r.Intn(len(projects))]
		if len(open) == 0 {
			add(p, byPerson(), "")
		}
		x := open[r.Intn(len(open))]
		before := map[string]Step{}
		for _, o := range open {
			before[o.id] = on(o)
		}
		excused := func(*aTab) bool { return false } // by what the person did
		switch r.Intn(14) {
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
			x.project, x.placed, x.waits, x.unnamed = p, byPerson(), false, false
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
			x.project, x.waits, x.unnamed = p, false, false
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
			if by == x.id && says && !x.ran {
				most = min(most, DefaultStep)
			}
			if y.waits = by == "unknown" || x.waits || says && !x.ran; by != "unknown" {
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
			by := byPerson()
			who, carries := "the person", old.set != 0
			if n := r.Intn(3); n == 0 || n == 1 && says {
				at++
				who, by = "an agent", Placed{How: "started", By: x.id, At: at}
				if n == 1 {
					who, by = "nobody known", byNobody()
				}
				carries = carries && !isOpen && !old.off && !old.given
				old.given = old.given || carries
			}
			y := add(p, by, old.id)
			y.old = old
			if by.How == "started" && (x.waits || says && !x.ran) {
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
		case 10:
			if !says {
				continue
			}
			by := byNobody()
			y := add(p, by, "")
			y.unnamed = true
			did = append(did, fmt.Sprintf("nobody known opens %s in %q (%s)", y.id, p, by.How))
			if want := min(DefaultStep, projectOn(p)); on(y) != want {
				return fail("%s is on %d, want %d", y.id, on(y), want)
			}
		case 11:
			if !says || x.project == p {
				continue
			}
			x.placed = byNobody()
			did = append(did, fmt.Sprintf("nobody known moves %s from %q to %q (%s)", x.id, x.project, p, x.placed.How))
			x.project, x.waits, x.unnamed = p, false, false
			place(x)
			if want := min(before[x.id], projectOn(p)); x.set == 0 && on(x) != want {
				return fail("%s is on %d, want %d", x.id, on(x), want)
			}
		case 12:
			if !says {
				continue
			}
			did = append(did, "InOut loses who put "+x.id+" there")
			named := x.placed.How != ""
			x.placed, x.waits = Placed{}, false
			place(x)
			if want := min(before[x.id], DefaultStep); named && x.set == 0 && on(x) != want {
				return fail("%s is on %d, want %d", x.id, on(x), want)
			}
		case 13:
			first := !x.ran
			if x.shell = !x.shell; x.shell {
				did = append(did, "the session in "+x.id+" ends")
				place(x)
				break
			}
			if y := open[r.Intn(len(open))]; y != x && r.Intn(2) == 0 {
				// Something in y's tab starts it there, its session or what that left.
				at++
				most := projectOn(x.project)
				if y.set != 0 || before[y.id] < projectOn(y.project) || set[x.project] == 0 {
					most = min(most, before[y.id])
				}
				if says && !y.ran {
					most = min(most, DefaultStep)
				}
				waited := x.waits || x.unnamed
				x.unnamed = false
				x.ran, x.placed = true, Placed{How: "started", By: y.id, At: at}
				x.waits, x.by = y.waits || says && !y.ran, y
				did = append(did, fmt.Sprintf("%s starts a session in %s", y.id, x.id))
				place(x)
				if x.set == 0 && on(x) > most {
					return fail("%s is on %d, want at most %d", x.id, on(x), most)
				}
				excused = func(o *aTab) bool { return o == x && waited }
				break
			}
			x.ran = true
			unknown := says && r.Intn(2) == 0
			if unknown {
				named := x.placed.How != ""
				x.placed, x.waits = byNobody(), false
				first = first && (x.old == nil || !x.old.ran) || named && x.placed.How == ""
			}
			did = append(did, fmt.Sprintf("a session starts in %s (nobody known: %v)", x.id, unknown))
			place(x)
			if unknown && first && x.set == 0 && on(x) > DefaultStep {
				return fail("%s is on %d, with a new session nobody's", x.id, on(x))
			}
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
