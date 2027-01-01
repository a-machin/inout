// Package threshold decides which of Claude's decisions it may take itself
// and which wait for the user. The user's step for each project,
// or for one session, sets how far Claude may go.
package threshold

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Step is how much Claude may decide alone, from 1 (nothing) to 4 (auto).
type Step int

// DefaultStep applies to a project the user has not set a step for.
const DefaultStep Step = 2

// Takes reports whether Claude may take decision d itself at this step. A
// task, a question or a decision with no recommendation is never taken, and
// neither is one whose impact is unknown or empty (it errs towards asking the user), one
// that leaves the machine, or one that asks for a higher step.
func Takes(step Step, d *store.Decision) bool {
	if d == nil || d.AskStep != 0 || d.IsTask || d.Kind == "question" || d.Recommendation == nil {
		return false
	}
	switch d.Impact {
	case "easy-to-undo":
		return step >= 2
	case "changes-outcome":
		return step >= 3
	case "hard-to-undo":
		return step >= 4
	}
	return false
}

// names say what Claude decides by itself, as InOut's sliders do.
var names = [...]string{"", "Nothing", "The easy ones", "All but what's hard to undo", "Everything it can"}

// Name is a step's name: "The easy ones".
func Name(s Step) string {
	if s < 1 || s > 4 {
		return "Unknown"
	}
	return names[s]
}

// Decides is a step as the user reads it, in the words of InOut's own notices: "decides
// the easy ones". It has no number, which beside a plan's "4 of 6" reads as progress.
// Claude is told the number, as it asks for a step by that.
func Decides(s Step) string {
	n := Name(s)
	return "decides " + strings.ToLower(n[:1]) + n[1:]
}

// Allows is what a step lets Claude do, after its name, in words that suit
// both the person and Claude.
func Allows(s Step) string {
	switch s {
	case 1:
		return "Claude takes none of its own calls."
	case 2:
		return "Claude takes its own calls on what's easy to undo."
	case 3:
		return "Claude takes its own calls on anything else."
	case 4:
		return "Claude takes its own calls on everything that stays on this Mac."
	}
	return ""
}

// AllowsYou is Allows as Claude is told it.
func AllowsYou(s Step) string {
	return strings.NewReplacer("Claude takes its own calls", "You can take your own calls", "Claude takes none of its own calls", "Ask about every decision").Replace(Allows(s))
}

// File is where Steps are kept, in the plugin's data folder.
const File = "session-steps.json"

// Steps keeps the step of each InOut project and of each session that has one
// of its own, by its tab. The file is read once: the plugin's serve is the only
// one that writes it, so an edit to it while serve runs changes nothing.
type Steps struct {
	mu   sync.Mutex
	path string
	kept kept
	// first is whether nothing had been kept here before, so the old file's
	// steps go to sessions in no project too.
	first bool
	// moving are the projects whose step came from the old file as this first run
	// goes on, and what it is.
	moving map[string]Step
	// before is the step each tab was on when the plugin last stopped, while it
	// takes in where they are now.
	before map[string]was
	// says is whether this InOut always says who put a tab where it is.
	says bool
}

// was is the step a tab was on, and its own if it had one.
type was struct{ step, own Step }

// chosen is what kept.Placed has for a tab the person set a step on before an
// agent's starting it was acted on. They have the last word, so it won't be.
const chosen = -1

// pending is what kept.Placed has for a tab started by a session not seen yet. It is
// on no higher step than the default until that one is.
const pending = -2

// unsure is what kept.Placed has for a new tab nobody is known to have opened, until
// InOut says who did.
const unsure = -3

// openBefore is the at InOut gives a tab that was open before it said who put each
// one where it is. Nobody has just done so.
const openBefore = 1

type kept struct {
	// A 0 is one put back to having none, which the old file's step for its
	// repository doesn't change again.
	Projects map[string]Step `json:"projects"`
	Tabs     map[string]Step `json:"tabs"`
	// Repos is the file from before projects had their own (steps.json), by
	// the repository's folder.
	Repos map[string]Step `json:"repos,omitempty"`
	// Told is each session that hasn't heard of a change to its step.
	Told map[string]Told `json:"told,omitempty"`
	// Kept is why a tab has a step of its own that the person didn't give it:
	// "moved", "started" or "unknown" (see Place).
	Kept map[string]string `json:"kept,omitempty"`
	// Placed is when each tab was last put where it is, once acted on, or chosen,
	// pending or unsure.
	Placed map[string]int64 `json:"placed,omitempty"`
	// In is the project each tab was last seen in.
	In map[string]string `json:"in,omitempty"`
	// Ran is whether each tab has ever had a session in it. One from before this was
	// kept goes by what is in it when it is next placed.
	Ran map[string]bool `json:"ran,omitempty"`
	// Said is whether InOut last named who put each tab where it is.
	Said map[string]bool `json:"said,omitempty"`
	// Gone are tabs that have closed, for one that is reopened and for those
	// their sessions started.
	Gone map[string]gone `json:"gone,omitempty"`
}

type gone struct {
	Placed int64  `json:"placed,omitempty"` // as kept.Placed had it
	Step   Step   `json:"step"`             // the one it was on
	Own    Step   `json:"own,omitempty"`    // its own, if it had one
	In     string `json:"in,omitempty"`     // the project it was in
	Kept   string `json:"kept,omitempty"`
	Shell  bool   `json:"shell,omitempty"` // it never had a session in it
	// Given is whether an agent has reopened it with the step the person set.
	Given bool      `json:"given,omitempty"`
	At    time.Time `json:"at"`
}

// goneKept is how many closed tabs are kept.
const goneKept = 500

// Told is a session waiting to be told its step changed: the step it knows of, and
// the id of the line that tells it.
type Told struct {
	Knows Step   `json:"knows"`
	ID    string `json:"id"`
}

func (k kept) clone() kept {
	return kept{maps.Clone(k.Projects), maps.Clone(k.Tabs), k.Repos, maps.Clone(k.Told), maps.Clone(k.Kept), maps.Clone(k.Placed), maps.Clone(k.In), maps.Clone(k.Ran), maps.Clone(k.Said), maps.Clone(k.Gone)}
}

// NewSteps is the steps kept in dir. A file that is missing or can't be read
// means nothing has one.
func NewSteps(dir string) *Steps {
	s := &Steps{path: filepath.Join(dir, File), moving: map[string]Step{}}
	b, err := store.ReadFile(s.path)
	if s.first = errors.Is(err, os.ErrNotExist); s.first {
		if b, err := store.ReadFile(filepath.Join(dir, "steps.json")); err == nil && json.Unmarshal(b, &s.kept.Repos) != nil {
			s.kept.Repos = nil
		}
	} else if err == nil && json.Unmarshal(b, &s.kept) != nil {
		s.kept = kept{}
	}
	if s.kept.Told == nil {
		s.kept.Told = map[string]Told{}
	}
	if s.kept.Kept == nil {
		s.kept.Kept = map[string]string{}
	}
	if s.kept.Placed == nil {
		s.kept.Placed = map[string]int64{}
	}
	if s.kept.In == nil {
		s.kept.In = map[string]string{}
	}
	if s.kept.Ran == nil {
		s.kept.Ran = map[string]bool{}
	}
	if s.kept.Said == nil {
		s.kept.Said = map[string]bool{}
	}
	if s.kept.Gone == nil {
		s.kept.Gone = map[string]gone{}
	}
	for _, m := range []*map[string]Step{&s.kept.Projects, &s.kept.Tabs, &s.kept.Repos} {
		if *m == nil {
			*m = map[string]Step{}
		}
		maps.DeleteFunc(*m, func(_ string, st Step) bool { return st < 0 || st > 4 })
	}
	return s
}

// For is the step of a session in tab, in the InOut project with that id ("" at
// the top level): its own, else its project's, else DefaultStep. When it was last
// seen in another project it is the lower of the two, until InOut has said who
// moved it.
func (s *Steps) For(tab, project string) Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kept.of(tab, project)
}

func (k kept) of(tab, project string) Step {
	own, st := k.Tabs[tab], k.project(project)
	in, seen := k.In[tab]
	switch {
	case own != 0 && k.Kept[tab] != "":
		return min(own, st) // not the person's, so theirs for the project is over it
	case own != 0:
		return own
	case seen && in != project:
		return min(st, k.project(in))
	}
	return st
}

func (k kept) project(id string) Step { return cmp.Or(k.Projects[id], DefaultStep) }

// known is the step tab is on, or was when it closed, false for one never seen.
func (k kept) known(tab string) (Step, bool) {
	if in, seen := k.In[tab]; seen {
		return k.of(tab, in), true
	}
	g, ok := k.Gone[tab]
	return g.Step, ok
}

// own is the step of its own tab has, or had when it closed, 0 for none.
func (k kept) own(tab string) Step {
	if _, seen := k.In[tab]; seen {
		return k.Tabs[tab]
	}
	return k.Gone[tab].Own
}

// shell is whether tab has never had a session in it, or hadn't when it closed.
func (k kept) shell(tab string) bool {
	if ran, ok := k.Ran[tab]; ok {
		return !ran
	}
	return k.Gone[tab].Shell
}

// Kept is why each session that has its own step without the person setting it
// has one: "moved", "started" or "unknown".
func (s *Steps) Kept() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := maps.Clone(s.kept.Kept)
	maps.DeleteFunc(kept, func(tab, _ string) bool { return !s.kept.holds(tab) })
	return kept
}

// holds is whether tab's own step counts. One the person didn't give it is only
// there to keep it below its project's.
func (k kept) holds(tab string) bool {
	own := k.Tabs[tab]
	in, seen := k.In[tab]
	return own != 0 && (k.Kept[tab] == "" || !seen || own < k.project(in))
}

// Own is whether tab has a step of its own.
func (s *Steps) Own(tab string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kept.holds(tab)
}

// All is every step set, by project and by tab.
func (s *Steps) All() (projects, tabs map[string]Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	projects, tabs = maps.Clone(s.kept.Projects), maps.Clone(s.kept.Tabs)
	maps.DeleteFunc(projects, func(_ string, st Step) bool { return st == 0 })
	maps.DeleteFunc(tabs, func(tab string, _ Step) bool { return !s.kept.holds(tab) })
	return projects, tabs
}

// SetProject sets a project's step, 0 for the default.
func (s *Steps) SetProject(project string, st Step) error {
	s.mu.Lock()
	delete(s.moving, project)
	s.mu.Unlock()
	return s.set(func(k kept) map[string]Step { return k.Projects }, project, st)
}

// SetTab sets a session's own step, 0 for its project's, as the person chose.
func (s *Steps) SetTab(tab string, st Step) error {
	return s.set(func(k kept) map[string]Step {
		if delete(k.Kept, tab); k.Placed[tab] <= 0 {
			k.Placed[tab] = chosen
		}
		return k.Tabs
	}, tab, st)
}

func (s *Steps) set(in func(kept) map[string]Step, id string, st Step) error {
	if id == "" {
		return errors.New("a step needs a project or a session")
	}
	if st < 0 || st > 4 {
		return fmt.Errorf("step %d is outside 1 to 4", int(st))
	}
	return s.change(func(k kept) { in(k)[id] = st })
}

// change is one change to what is kept, which is as it was if it can't be saved.
func (s *Steps) change(f func(kept)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.kept.clone()
	f(next)
	if err := s.save(next); err != nil {
		return err
	}
	s.kept = next
	return nil
}

// Seen is a tab in a project ("" at the top level) and a repository. The first time
// the plugin runs with an old file, the project gets the step that repository had,
// the lowest if it has tabs in several, unless a step is set for it meanwhile. So
// does the tab of a session in no project. After that only a step that asks more than
// the default is moved: a project not seen until then may be new, and nobody chose
// to have it decide more. Nor does a tab an agent put there (byAgent) bring one that
// decides more.
func (s *Steps) Seen(tab, project, repo string, byAgent bool) (moved bool) {
	s.mu.Lock()
	st := s.kept.Repos[repo]
	if byAgent && st > DefaultStep {
		s.mu.Unlock()
		return false
	}
	_, had := s.kept.Projects[project]
	_, own := s.kept.Tabs[tab]
	low, moving := s.moving[project]
	if s.first && len(s.kept.Repos) > 0 && project != "" && repo != "" && (moving || !had) {
		// One with no step was on the default.
		if st = cmp.Or(st, DefaultStep); moving && st >= low {
			s.mu.Unlock()
			return false
		}
		s.moving[project] = st
		s.mu.Unlock()
		return (had || st != DefaultStep) && s.change(func(k kept) { k.Projects[project] = st }) == nil
	}
	s.mu.Unlock()
	switch {
	case st == 0 || tab == "" || !s.first && st >= DefaultStep:
		return false
	case project != "" && !had:
		return s.SetProject(project, st) == nil
	case project == "" && !own:
		return s.SetTab(tab, st) == nil
	}
	return false
}

// Placed is who put a tab where it is, as InOut's tab record has it. The zero one is
// the person with an InOut from before it always said who, else nobody known.
type Placed struct {
	How string `json:"how"` // "moved" or "started" by an agent, "user" or "plugin"
	By  string `json:"by"`  // the tab of the session that did, or the plugin's id
	Was string `json:"was"` // the project it was moved from
	At  int64  `json:"at"`
}

// SaysWho is whether this InOut always says who put a tab where it is.
func (s *Steps) SaysWho(says bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.says = says
}

// ByPerson is whether p is the person having put a tab where it is.
func (s *Steps) ByPerson(p Placed) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return p.byPerson(s.says)
}

func (p Placed) byPerson(says bool) bool { return p.How == "user" || !says && p.At == 0 }

func (p Placed) byAgent() bool { return p.How == "moved" || p.How == "started" }

// TakeIn has f place the tabs there are when the plugin starts. As they are placed,
// a session that started another counts as it was before, if that is lower.
func (s *Steps) TakeIn(f func()) {
	s.mu.Lock()
	s.before = map[string]was{}
	for tab := range s.kept.In {
		st, _ := s.kept.known(tab)
		s.before[tab] = was{st, s.kept.Tabs[tab]}
	}
	s.mu.Unlock()
	f()
	s.mu.Lock()
	s.before = nil
	s.mu.Unlock()
}

// Place is tab being in project, put there as p says. An agent never raises a step
// by it: a session it moves to a project on a higher one keeps the step it was on,
// and one it starts in a project with none set is on no higher one than the session
// that started it. In any project it is on no higher one than a step the session
// that started it has of its own. Moved by the person, it has the project's. One that
// nobody is known to have put there is held too: a new one to the default or, for a
// closed one brought back, the step that was on, and a moved one to the step it was on.
// reopened is the closed tab this one was, "" for a new one, whose own step it gets.
// Each is acted on once. It reports whether a step changed.
func (s *Steps) Place(tab, project string, p Placed, reopened string) (changed bool) {
	return s.place(tab, project, p, reopened, false)
}

// PlaceShell is Place for a tab with no session in it now. An agent of another kind can
// be, and asks as the tab, so the shell is held as a session is. If it has never had
// a session, what is started from it is on no higher step than the default either.
func (s *Steps) PlaceShell(tab, project string, p Placed, reopened string) (changed bool) {
	return s.place(tab, project, p, reopened, true)
}

func (s *Steps) place(tab, project string, p Placed, reopened string, shell bool) (changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.kept.clone()
	// A session can be new in a tab that isn't: the first in a shell, and one in a
	// tab InOut named somebody for and now can't. It shouldn't do that, so that's held.
	in, seen := k.In[tab]
	first := !shell && s.says && k.shell(tab)
	if s.says && seen && in == project && k.Said[tab] && p == (Placed{}) {
		first, reopened = true, ""
	}
	k.Said[tab] = p.How != ""
	if _, ok := k.Ran[tab]; !ok || !shell {
		k.Ran[tab] = !shell
	}
	k.place(tab, project, p, reopened, s.before[p.By], s.says, first)
	if reflect.DeepEqual(k, s.kept) || s.save(k) != nil {
		return false
	}
	changed = k.Tabs[tab] != s.kept.Tabs[tab] || k.Kept[tab] != s.kept.Kept[tab] || k.holds(tab) != s.kept.holds(tab)
	s.kept = k
	return changed
}

func (k kept) place(tab, project string, p Placed, reopened string, before was, says, first bool) {
	in, seen := k.In[tab]
	k.In[tab] = project
	if !seen && reopened != "" {
		k.reopen(tab, project, reopened, !p.byPerson(says))
		if says && k.asBefore(reopened, project, p) {
			k.Placed[tab] = p.At
			return
		}
	}
	own, why := k.Tabs[tab], k.Kept[tab]
	keep := func(st Step, reason string) {
		if st != k.Tabs[tab] {
			k.Tabs[tab] = st
		}
		if k.Kept[tab] = reason; reason == "" {
			delete(k.Kept, tab)
		}
	}
	moved := seen && in != project
	waits := k.Placed[tab] == pending || k.Placed[tab] == unsure
	if says && p.At == openBefore && seen && !moved && !waits {
		if k.Placed[tab] <= 0 {
			k.Placed[tab] = openBefore
		}
		return
	}
	if p.byPerson(says) {
		// The person put it here, unless it is only a new tab for a closed one.
		if at := k.Placed[tab]; why != "" && (moved || at != 0 && at != p.At) {
			keep(0, "")
		}
		if k.Placed[tab] = p.At; p.At == 0 {
			delete(k.Placed, tab)
		}
		return
	}
	if !p.byAgent() {
		k.unknown(tab, project, in, reopened, seen, first, keep)
		return
	}
	if at := k.Placed[tab]; !moved && (at == p.At || seen && at == chosen && p.How == "started") {
		k.Placed[tab] = p.At
		return // acted on
	}
	theirs := k.project(project)
	if why != "" && seen {
		own = min(own, k.project(in)) // the one it was on
	}
	by, known := k.known(p.By)
	if before.step != 0 {
		by = min(by, before.step)
	}
	switch {
	case own != 0 && why == "": // the person's
	case p.How == "moved":
		// InOut can give two moves as one, so it may have been in others since
		// it was last seen: it keeps the lowest of those known.
		was := k.project(p.Was)
		switch {
		case own != 0 && seen && in == p.Was:
			was = own // it wasn't on that project's
		case own != 0:
			was = min(was, own)
		case seen:
			was = min(was, k.project(in))
		case known:
			// The one that moves a tab this new is most likely the one that
			// started it, which InOut no longer says.
			was = min(was, by)
			if says && k.shell(p.By) {
				was = min(was, DefaultStep) // as what such a shell starts is
			}
		}
		if was < theirs {
			keep(was, "moved")
		} else if own != 0 {
			keep(0, "")
		}
	case p.How == "started":
		shell := says && k.shell(p.By)
		if !known || shell || k.Placed[p.By] == pending {
			most := DefaultStep
			if known && k.Projects[project] == 0 {
				most = min(most, by)
			}
			// One of its own holds it in a project with a step set too.
			most = min(most, cmp.Or(k.own(p.By), most), cmp.Or(before.own, most))
			if own == 0 || waits {
				keep(most, "started")
				k.Placed[tab] = pending
				return // until that session is seen
			}
			// It has one from before it was reopened, which that can only lower.
			if own > most {
				keep(most, "started")
			}
			break
		}
		if waits {
			keep(0, "")
			own = 0
		}
		if k.Projects[project] != 0 {
			// The person set this project's step, so only one the starter has of
			// its own holds it lower.
			by = k.own(p.By)
			if by == 0 || before.own != 0 && before.own < by {
				by = before.own
			}
			if by == 0 {
				break
			}
		}
		if own != 0 {
			by = min(by, own)
		}
		if by < theirs {
			keep(by, "started")
		}
	}
	k.Placed[tab] = p.At
}

// asBefore is whether p is what old was last put in project by, already acted on: InOut
// brings a tab back by itself when its Claude didn't start.
func (k kept) asBefore(old, project string, p Placed) bool {
	in, at := k.In[old], k.Placed[old]
	if g, closed := k.Gone[old]; closed {
		in, at = g.In, g.Placed
	}
	return p.At > 0 && at == p.At && in == project
}

// unknown is tab being in project, from in if it was seen there, with nobody known to
// have put it there. Seen where it is, it stays as it is, unless the session in it is a
// new one (first), which is held as one in a new tab is.
func (k kept) unknown(tab, project, in, reopened string, seen, first bool, keep func(Step, string)) {
	own, why := k.Tabs[tab], k.Kept[tab]
	moved := seen && in != project
	if seen && !moved && !first || own != 0 && why == "" || !seen && k.Placed[tab] == chosen {
		return
	}
	most := DefaultStep
	if st, ok := k.known(reopened); ok && k.shell(reopened) {
		most = min(most, st) // no session is brought back
	} else if ok {
		most = st
	}
	if moved && first {
		most = min(most, k.project(in))
	} else if moved {
		most = k.project(in)
	}
	if own != 0 {
		most = min(most, own)
	}
	switch {
	case most >= k.project(project):
		keep(0, "")
	case most != own:
		keep(most, "unknown")
	}
	if _, back := k.known(reopened); !seen && back {
		// Whoever starts a session in it later doesn't let go of the step it had.
		k.Placed[tab] = openBefore
	} else if !seen {
		k.Placed[tab] = unsure
	} else if !moved && k.Placed[tab] == unsure {
		return // who it was can still come
	} else if k.Placed[tab] <= 0 {
		// The person putting it there later counts, and an old start doesn't let it go.
		k.Placed[tab] = openBefore
	}
}

// reopen gives tab what old had, which is the same tab before it closed, or one
// still open that left this conversation with a /clear. A tab can come back late when
// InOut restarts, so old being open isn't something to go by: it keeps what it has.
// byAgent is an agent opening it, or nobody known. The person's step goes on as theirs
// only for a tab that has closed, and once, or an agent could have more sessions on
// it. Any other is held to it, as one an agent started.
func (k kept) reopen(tab, project, old string, byAgent bool) {
	g, closed := k.Gone[old]
	if !closed {
		st, seen := k.known(old)
		if !seen {
			return
		}
		g = gone{Step: st, Own: k.Tabs[old], In: k.In[old], Kept: k.Kept[old]}
	}
	theirs := k.project(project)
	if g.Kept != "" && g.In != project {
		g.Own = min(g.Own, g.Step)
	}
	if byAgent && g.Own != 0 && g.Kept == "" {
		if closed && !g.Given {
			g.Given = true
			k.Gone[old] = g
		} else {
			g.Kept = "started"
		}
	}
	switch {
	case k.Tabs[tab] != 0:
	case g.Kept != "" && g.Own >= theirs:
	case g.Own != 0:
		k.Tabs[tab] = g.Own
		if g.Kept != "" {
			k.Kept[tab] = g.Kept
		}
	case g.In != project && g.Step < theirs:
		// It was moved in between, and nothing says who by.
		k.Tabs[tab], k.Kept[tab] = g.Step, "moved"
	}
}

func (k kept) close(tab string) {
	st, seen := k.known(tab)
	if own := k.Tabs[tab]; seen || own != 0 {
		k.Gone[tab] = gone{Step: cmp.Or(st, own), Own: own, In: k.In[tab], Kept: k.Kept[tab], Placed: k.Placed[tab], Shell: k.shell(tab), At: time.Now()}
	}
	for len(k.Gone) > goneKept {
		delete(k.Gone, slices.MinFunc(slices.Collect(maps.Keys(k.Gone)), func(a, b string) int { return k.Gone[a].At.Compare(k.Gone[b].At) }))
	}
	k.forget(tab)
}

func (k kept) forget(tab string) {
	delete(k.Tabs, tab)
	delete(k.Told, tab)
	delete(k.Kept, tab)
	delete(k.Placed, tab)
	delete(k.In, tab)
	delete(k.Ran, tab)
	delete(k.Said, tab)
}

// Closed forgets a tab that has closed. It reports whether it had a step.
func (s *Steps) Closed(tab string) bool {
	s.mu.Lock()
	own := s.kept.Tabs[tab]
	s.mu.Unlock()
	s.change(func(k kept) { k.close(tab) })
	return own != 0
}

// Told is what the session in tab is waiting to be told, false when nothing.
func (s *Steps) Told(tab string) (Told, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.kept.Told[tab]
	return t, ok
}

// Untold are the tabs whose sessions haven't been told of a change.
func (s *Steps) Untold() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.kept.Told))
}

// SetTold keeps what the session in tab is waiting to be told, nothing with the
// zero Told.
func (s *Steps) SetTold(tab string, t Told) error {
	if was, _ := s.Told(tab); was == t {
		return nil
	}
	return s.change(func(k kept) {
		if k.Told[tab] = t; t == (Told{}) {
			delete(k.Told, tab)
		}
	})
}

// Close puts the file back as it should be, if something else has changed it.
func (s *Steps) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	want, err := json.Marshal(s.kept)
	if err != nil {
		return err
	}
	got, err := os.ReadFile(s.path)
	if bytes.Equal(got, want) || errors.Is(err, os.ErrNotExist) && s.first && len(s.kept.Projects)+len(s.kept.Tabs) == 0 {
		return nil
	}
	return s.save(s.kept)
}

// save writes k to the file. Called with mu held.
func (s *Steps) save(k kept) error {
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "steps-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	err = errors.Join(err, tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), s.path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
