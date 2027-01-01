package server

// This file is several goes at one job (internal/goes): two to four sessions
// started on it at once, each going about it differently in a worktree of its
// own, which the user compares and picks from. It costs several times one
// session, so only the user starts a set, or says yes to an agent's, each time
// and whichever agent it is. Nothing here merges anything or closes a session
// by itself.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/gitstate"
	"github.com/AaronMachin/inout/internal/goes"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

const (
	// goesKept is how long a set with no session open is kept after it was made.
	goesKept = 7 * 24 * time.Hour
	// goReplyMost is how much of a reply a card is sent.
	goReplyMost = 4000
	// goLookWait is the most time git gets for one look at a go.
	goLookWait = 10 * time.Second
)

// goLooksAgain is how long after a look that found a finished session's last
// reply not written yet the next ones come. A var so tests can shorten it.
var goLooksAgain = []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond, 4 * time.Second}

// goSet is a set as it's saved. It's only ever changed under goesList.mu.
type goSet struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Job     string  `json:"job"`
	Project string  `json:"project,omitempty"`
	From    string  `json:"from"` // the commit the goes started from
	Made    int64   `json:"made"` // unix seconds
	Picked  int     `json:"picked,omitempty"`
	Goes    []goRow `json:"goes"`

	looks, shown int // the last look started, and the last one shown
}

// goRow is one go. Tab is "" until its session has started.
type goRow struct {
	Tab    string `json:"tab,omitempty"`
	Way    string `json:"way"`
	Branch string `json:"branch"`
	Dir    string `json:"dir"`
	// Said is the file of its session's conversation, so its last reply can
	// still be read once the session is closed.
	Said string `json:"said,omitempty"`

	seen protocol.Go // what the last look found
}

// goesList is every set, the newest last.
type goesList struct {
	mu       sync.Mutex
	sets     []*goSet
	starting sync.Mutex // one set at a time
	sending  sync.Mutex // so nothing older goes to a window last
}

func goesFile() string { return filepath.Join(paths.StateDir(), "goes.json") }

func (s *Server) loadGoes() {
	b, err := os.ReadFile(goesFile())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var sets []*goSet
	if err == nil {
		err = json.Unmarshal(b, &sets)
	}
	if err != nil {
		log.Printf("server: can't read %s, so which sessions were goes at one job is lost: %v", goesFile(), err)
		return
	}
	s.goes.mu.Lock()
	s.goes.sets = slices.DeleteFunc(sets, func(x *goSet) bool { return x == nil })
	s.goes.mu.Unlock()
}

// changeGoes makes a change to the sets, saves them and tells every window.
func (s *Server) changeGoes(f func(g *goesList) error) error {
	g := &s.goes
	g.mu.Lock()
	sets, was := slices.Clone(g.sets), make([]goSet, len(g.sets))
	for i, x := range sets {
		was[i] = *x
		was[i].Goes = slices.Clone(x.Goes)
	}
	err := f(g)
	if err == nil {
		var b []byte
		if b, err = json.Marshal(g.sets); err == nil {
			err = store.WriteFile(goesFile(), b)
		}
	}
	if err != nil { // the windows show what's saved
		for i, x := range sets {
			*x = was[i]
		}
		g.sets = sets
	}
	g.mu.Unlock()
	s.goesNews() // when it failed too, as a window shows a pick before it's saved
	return err
}

// find is set id. g.mu must be held.
func (g *goesList) find(id string) *goSet {
	if i := slices.IndexFunc(g.sets, func(x *goSet) bool { return x.ID == id }); i >= 0 {
		return g.sets[i]
	}
	return nil
}

// together reports whether the worktrees at a and b are goes of one set, which
// change the same places on purpose.
func (s *Server) together(a, b string) bool {
	s.goes.mu.Lock()
	defer s.goes.mu.Unlock()
	return slices.ContainsFunc(s.goes.sets, func(x *goSet) bool {
		in := func(dir string) bool {
			return slices.ContainsFunc(x.Goes, func(r goRow) bool { return r.Dir == dir })
		}
		return in(a) && in(b)
	})
}

// isGoFolder reports whether dir is a go's, which is saved with links resolved.
func (s *Server) isGoFolder(dir string) bool {
	s.goes.mu.Lock()
	defer s.goes.mu.Unlock()
	return slices.ContainsFunc(s.goes.sets, func(x *goSet) bool {
		return slices.ContainsFunc(x.Goes, func(r goRow) bool { return r.Dir == dir })
	})
}

// goTab is the open session of r: the one it started in, else one in its
// folder, as a closed one that's opened again is another tab.
func (s *Server) goTab(r goRow) *Tab {
	if t := s.tabs.Get(r.Tab); t != nil {
		return t
	}
	for _, t := range s.tabs.List() {
		if c := t.Record; (c.Kind == "claude" || c.Kind == agentKind) && c.InBar() && sameplace.Real(c.Cwd) == r.Dir {
			return t
		}
	}
	return nil
}

// goesPlan is a set that can be started: what's asked for, and where.
type goesPlan struct {
	goes.Ask
	opener  string // the agent's tab, "" for the user
	by      string // whose doing it is, when opener is a shell (see whoseDoing)
	project string
	root    string // the checkout it's asked from
	main    string // the repo's main checkout, which the worktrees go beside
	on      string // the branch root is on, "" for none
}

// planGoes is a as it would be started from folder cwd, or why it can't be.
// It changes nothing.
func planGoes(a goes.Ask, opener, project, cwd string) (p goesPlan, err error) {
	if p.Ask, err = a.Tidy(); err != nil {
		return p, err
	}
	p.opener, p.project = opener, project
	root, repo := sameplace.Find(cwd)
	if root == "" {
		return p, errors.New("each go has a worktree of its own, so it has to start in a git repo")
	}
	p.root, p.main = root, root
	if filepath.Base(repo) == ".git" {
		p.main = filepath.Dir(repo)
	}
	if _, err := gitSays(context.Background(), root, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return p, errors.New("the repo has no commit to start from yet")
	}
	p.on = branchOf(root)
	for n := range p.Ways {
		branch := goes.Branch(p.Name, n+1)
		if _, err := gitSays(context.Background(), root, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
			return p, fmt.Errorf("there's a branch %s already: use another name", branch)
		}
		if dir := p.main + "-" + branch; there(dir) {
			return p, fmt.Errorf("there's a folder %s already: use another name", dir)
		}
	}
	return p, nil
}

// shown is all of p that q told the user, and the checkout, whose name alone
// q has. A yes is only to a p that gives the same.
func (p goesPlan) shown(q questionArgs) string { return p.root + "\n" + q.Title + "\n" + q.Body }

// question is what the user is asked before p starts, theirs or an agent's.
func (s *Server) goesQuestion(p goesPlan) questionArgs {
	n := len(p.Ways)
	var ways strings.Builder
	for i, w := range p.Ways {
		fmt.Fprintf(&ways, "%d. %s\n", i+1, w)
	}
	why := ""
	switch p.Size {
	case goes.Small:
		why = "\n\nThe session that asked says this is a small job."
	case goes.Large:
		why = "\n\nThe session that asked says the job is large, and that you said about it: “" + p.Direction + "”"
	}
	from := cmp.Or(p.on, "the last commit") + " in " + filepath.Base(p.main)
	cost := "It costs " + goes.Times(n) + ". Each works in a folder and branch of its own, from " + from + ". Nothing is merged, and you pick one."
	q := questionArgs{
		Title: fmt.Sprintf("Start %d sessions on %s, each going about it differently?", n, p.Name),
		Yes:   "start " + strconv.Itoa(n),
		Body:  cutTo(strings.Join(strings.Fields(p.Job), " "), 160) + "\n" + strings.TrimSpace(ways.String()) + why + "\n\n" + cost,
	}
	q.now = s.goesNow(p)
	branch := goes.Branch(p.Name, 1)
	q.after = "What go 1 is told, and the others the same with their own way:\n" + goes.Prompt(p.Ask, 1, p.main+"-"+branch, branch)
	return q
}

// cutTo is s cut to n characters.
func cutTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

// goesNow is what counts in saying yes and can change meanwhile: who is at
// work, the week's usage, and what the goes won't have.
func (s *Server) goesNow(p goesPlan) string {
	n := len(s.tabsWhere(func(r store.TabRecord) bool {
		return r.Kind == "claude" && r.Claude != nil && r.PanelOf == "" && finishDoes(r, false) == protocol.FinishWorking
	}))
	said := "No session is working now, so there would be " + strconv.Itoa(len(p.Ways)) + "."
	if n > 0 {
		said = plural(n, "session") + map[bool]string{true: " is", false: " are"}[n == 1] + " working now, so there would be " + strconv.Itoa(n+len(p.Ways)) + "."
	}
	if u, why := s.usageNow(); why == "" {
		said += fmt.Sprintf(" The week is at %d%%.", int(u.Week))
	}
	if s.spend.Level() == spend.Low {
		said += " InOut's token use is low."
	}
	home, _ := os.UserHomeDir()
	if g, err := gitstate.Of(context.Background(), p.root, home); err == nil && g.Files > 0 {
		said += " " + plural(g.Files, "file") + " in " + filepath.Base(p.root) + map[bool]string{true: " isn't", false: " aren't"}[g.Files == 1] + " committed, so the new sessions won't have that work."
	}
	return said
}

// goesChoice is the agent a project's goes run, or why it can start none.
func (s *Server) goesChoice(project string) (agent.Choice, error) {
	if s.budgetStopped(project) {
		return agent.Choice{}, errors.New("the project is stopped by its budget for this week")
	}
	return s.chooseForAgent(agent.Pick{}, roles.Role{}, project)
}

// startGoes starts p, which the user has said yes to, and gives its set. The
// worktrees are all made before any session starts, and with one that can't be
// they're all taken away again.
func (s *Server) startGoes(p goesPlan) (started goSet, err error) {
	s.goes.starting.Lock()
	defer s.goes.starting.Unlock()
	choice, err := s.goesChoice(p.project)
	if err != nil {
		return started, err
	}
	at, err := gitSays(context.Background(), p.root, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return started, errors.New("the repo has no commit to start from")
	}
	set := &goSet{ID: newID(), Name: p.Name, Job: p.Job, Project: p.project, From: strings.TrimSpace(at), Made: s.now().Unix()}
	for i, way := range p.Ways {
		branch := goes.Branch(p.Name, i+1)
		dir, err := "", error(errStopping)
		if !s.goingAway() { // the next server waits for this one to go
			dir, err = addWorktree(p.main, branch, set.From)
		}
		if err != nil {
			for _, r := range set.Goes {
				dropWorktree(p.main, r.Dir, r.Branch, set.From)
			}
			return started, fmt.Errorf("go %d couldn't have a worktree, so none was started: %w", i+1, err)
		}
		set.Goes = append(set.Goes, goRow{Way: way, Branch: branch, Dir: sameplace.Real(dir)})
	}
	var over []string
	for _, x := range s.goesCopy() {
		if s.goesOver(x) {
			over = append(over, x.ID)
		}
	}
	rows := slices.Clone(set.Goes) // set is everybody's from here
	// Saved first, so that no session of it is ever without its set.
	if err := s.changeGoes(func(g *goesList) error {
		g.sets = append(slices.DeleteFunc(g.sets, func(x *goSet) bool { return slices.Contains(over, x.ID) }), set)
		return nil
	}); err != nil {
		for _, r := range rows {
			dropWorktree(p.main, r.Dir, r.Branch, set.From)
		}
		return started, fmt.Errorf("the set couldn't be saved, so none was started: %w", err)
	}
	for i := range p.Ways {
		r, c := rows[i], choice
		// They're the user's to close, whoever asked for them.
		tab, err := s.tabs.Open(p.opener, Opening{Kind: "claude", Cwd: r.Dir, Name: goes.TabName(p.Name, r.Way, i+1),
			Prompt: s.spend.Text(spend.Goes, goes.Prompt(p.Ask, i+1, r.Dir, r.Branch), ""), Own: p.opener == "",
			Group: p.Name, Under: p.opener != "", Project: p.project, Unowned: true, Choice: &c, PlacedBy: p.by, ByUser: p.opener == ""})
		if err != nil {
			return s.goesCutShort(p, set.ID, rows, i, err)
		}
		if err := s.changeGoes(func(*goesList) error { set.Goes[i].Tab = tab.Record.ID; return nil }); err != nil {
			log.Printf("server: can't save which session is go %d: %v", i+1, err)
		}
	}
	return s.goSetNow(set.ID), nil
}

// goingAway is whether this server is on its way out.
func (s *Server) goingAway() bool {
	select {
	case <-s.done:
		return true
	default:
		return s.tabs.isLeaving()
	}
}

// goesCutShort leaves set id with its first n goes, as the next one couldn't
// start for why, and takes away the worktrees of the rest, where nothing ran.
func (s *Server) goesCutShort(p goesPlan, id string, rows []goRow, n int, why error) (goSet, error) {
	from := s.goSetNow(id).From
	stopped := fmt.Errorf("go %d of %d didn't start: %w", n+1, len(rows), why)
	// It did start, or the next server may start it: found by its folder then.
	if errors.Is(why, errLeftRunning) || s.tabs.isLeaving() && !errors.Is(why, errStopping) {
		stopped = fmt.Errorf("InOut stopped or restarted while go %d of %d was starting, so look at which are there", n+1, len(rows))
		n++
	}
	if err := s.changeGoes(func(g *goesList) error {
		if x := g.find(id); x != nil && n > 0 {
			x.Goes = x.Goes[:n]
		} else {
			g.sets = slices.DeleteFunc(g.sets, func(x *goSet) bool { return x.ID == id })
		}
		return nil
	}); err != nil {
		return s.goSetNow(id), fmt.Errorf("%w. The set couldn't be saved either, so the folders of all %d are still there: %w", stopped, len(rows), err)
	}
	for _, r := range rows[n:] {
		dropWorktree(p.main, r.Dir, r.Branch, from)
	}
	if n == 0 {
		return goSet{}, fmt.Errorf("the first go didn't start, so none was started: %w", why)
	}
	return s.goSetNow(id), fmt.Errorf("%w. Of the %d, %d started", stopped, len(rows), n)
}

// goSetNow is set id as it is, empty for none.
func (s *Server) goSetNow(id string) goSet {
	sets := s.goesCopy()
	if i := slices.IndexFunc(sets, func(x goSet) bool { return x.ID == id }); i >= 0 {
		return sets[i]
	}
	return goSet{}
}

// goesOver reports whether set x can be forgotten: it's a week old and none of
// its sessions is open. Its branches and folders stay.
func (s *Server) goesOver(x goSet) bool {
	return s.now().Sub(time.Unix(x.Made, 0)) > goesKept && !slices.ContainsFunc(x.Goes, func(r goRow) bool { return s.goTab(r) != nil })
}

// dropWorktree takes away a worktree made a moment ago, and its branch while
// that is still at from. Git keeps a folder that has anything new in it.
func dropWorktree(repo, dir, branch, from string) {
	ctx := context.Background()
	if _, err := gitSaysIn(ctx, worktreeWait, repo, "worktree", "remove", dir); err != nil {
		log.Printf("server: can't take away the worktree %s: %v", dir, err)
		return
	}
	if _, err := gitSays(ctx, repo, "update-ref", "-d", "refs/heads/"+branch, from); err != nil {
		log.Printf("server: can't take away the branch %s: %v", branch, err)
	}
}

// goesArgs is what the goes call is sent. Do is "start" or "list".
type goesArgs struct {
	Do string `json:"do"`
	goes.Ask
	Cwd string `json:"cwd,omitempty"`
}

func (s *Server) registerGoes() {
	s.callsBy["goes"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		p, a, err := s.agentsGoes(caller, raw)
		switch {
		case err != nil:
			return nil, err
		case a.Do == "list":
			return s.listGoes(p.project), nil
		case !s.hasYes("goes", caller):
			return nil, needsYes{error: errors.New("only the user can say yes to several sessions on one job, in InOut's window")}
		}
		p.by = s.whoseDoing(caller, pid)
		set, err := s.startGoes(p)
		if err != nil && len(set.Goes) > 0 {
			err = fmt.Errorf("%w:\n%s", err, s.goLines(set))
		}
		if err != nil {
			return nil, err
		}
		return fmt.Sprintf("Started %d goes at %s:\n%s\nThe user compares them and picks one in InOut's window. inout goes list says how they're getting on and which was picked. Don't merge or close any before that.",
			len(set.Goes), set.Name, s.goLines(set)), nil
	}
}

// agentsGoes is what an agent asks for, checked, but not that the user has
// said yes.
func (s *Server) agentsGoes(caller string, raw json.RawMessage) (p goesPlan, a goesArgs, err error) {
	if err = json.Unmarshal(raw, &a); err != nil {
		return p, a, err
	}
	r, err := s.callerRecord("goes", caller)
	if err != nil {
		return p, a, err
	}
	if t := s.tabs.Get(s.lookTab(caller)); t != nil {
		p.project = t.Record.ProjectID
	}
	switch a.Do {
	case "list":
		return p, a, nil
	case "start":
	default:
		return p, a, fmt.Errorf("goes does start or list, not %q", a.Do)
	}
	if a.Ask, err = saidGoes(a.Ask); err != nil {
		return p, a, err
	}
	if p, err = planGoes(a.Ask, caller, p.project, cmp.Or(a.Cwd, r.Cwd)); err != nil {
		return p, a, err
	}
	if _, err := s.goesChoice(p.project); err != nil {
		return p, a, err
	}
	return p, a, p.WorthIt()
}

// saidGoes is a, a session's, with what doesn't show taken out and said to be. A name
// is refused with any, as the branches and folders are called by it.
func saidGoes(a goes.Ask) (goes.Ask, error) {
	if err := showsAll(a.Name); err != nil {
		return a, err
	}
	said := func(s string) string {
		if strings.TrimSpace(unseen.Out(s)) == "" {
			return "" // nothing but the note would be left
		}
		return unseen.Said(s)
	}
	a.Job, a.Direction, a.Ways = said(a.Job), said(a.Direction), slices.Clone(a.Ways)
	for i, w := range a.Ways {
		a.Ways[i] = said(w)
	}
	return a, nil
}

func askToStartGoes(s *Server, r store.TabRecord, raw json.RawMessage) (questionArgs, error) {
	p, _, err := s.agentsGoes(r.ID, raw)
	if err != nil {
		return questionArgs{}, err
	}
	return s.goesQuestion(p), nil
}

// listGoes is a project's sets as an agent reads them.
func (s *Server) listGoes(project string) string {
	var out []string
	for _, x := range s.goesCopy() {
		if x.Project == project {
			picked := "none picked yet"
			if x.Picked > 0 {
				picked = "the user picked go " + strconv.Itoa(x.Picked)
			}
			out = append(out, x.Name+": "+picked+"\n"+s.goLines(x))
		}
	}
	return cmp.Or(strings.Join(out, "\n\n"), "There are no goes in this project.")
}

func (s *Server) goLines(x goSet) string {
	var b strings.Builder
	for i, r := range x.Goes {
		does := "closed"
		if t := s.goTab(r); t != nil {
			does = "tab " + t.Record.ID
			if c := t.Record.Claude; c != nil && c.State != "" {
				does += ", " + strings.ReplaceAll(string(c.State), "_", " ")
			}
		}
		fmt.Fprintf(&b, "%d. %s (%s, branch %s in %s)\n", i+1, r.Way, does, r.Branch, r.Dir)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// goesCopy is the sets as they are.
func (s *Server) goesCopy() []goSet {
	s.goes.mu.Lock()
	defer s.goes.mu.Unlock()
	var out []goSet
	for _, x := range s.goes.sets {
		c := *x
		c.Goes = slices.Clone(x.Goes)
		out = append(out, c)
	}
	return out
}

// goesMessage is the sets as a window shows them.
func (s *Server) goesMessage() protocol.Message {
	g := &protocol.Goes{Sets: []protocol.GoSet{}}
	for _, x := range s.goesCopy() {
		set := protocol.GoSet{ID: x.ID, Name: x.Name, Job: x.Job, Project: x.Project, Made: x.Made, Picked: x.Picked}
		for _, r := range x.Goes {
			one := r.seen
			one.Tab, one.Way, one.Branch, one.Dir = r.Tab, r.Way, r.Branch, r.Dir
			if t := s.goTab(r); t != nil {
				one.Tab = t.Record.ID
			}
			set.Goes = append(set.Goes, one)
		}
		g.Sets = append(g.Sets, set)
	}
	return protocol.Message{Type: protocol.TypeGoes, Goes: g}
}

func (s *Server) goesNews() {
	s.goes.sending.Lock()
	defer s.goes.sending.Unlock()
	m := s.goesMessage()
	for _, w := range s.windows() {
		w.send(m)
	}
}

// sendGoesTo sends window c, which has just connected, the sets, with none too,
// as it may have some from before.
func (s *Server) sendGoesTo(c *client) {
	s.goes.sending.Lock()
	defer s.goes.sending.Unlock()
	c.send(s.goesMessage())
}

// lookAtGoes reads what each go of set id has done and tells the windows, and a
// few times more while a finished one's last reply isn't there yet: Claude Code
// says it has finished before it has written that.
func (s *Server) lookAtGoes(id string) {
	if !s.lookOnce(id) {
		return
	}
	go func() {
		for _, wait := range goLooksAgain {
			select {
			case <-time.After(wait):
			case <-s.done:
				return
			}
			if !s.lookOnce(id) {
				return
			}
		}
	}()
}

// lookOnce looks at each go of set id, all at once, and tells the windows. It
// reports whether one that has finished has a reply still to come.
func (s *Server) lookOnce(id string) (late bool) {
	s.goes.mu.Lock()
	n := 0
	if x := s.goes.find(id); x != nil {
		x.looks++
		n = x.looks
	}
	s.goes.mu.Unlock()
	set := s.goSetNow(id)
	found, said := make([]protocol.Go, len(set.Goes)), make([]string, len(set.Goes))
	waits := make([]bool, len(set.Goes))
	var wg sync.WaitGroup
	for i, r := range set.Goes {
		wg.Go(func() { found[i], said[i], waits[i] = s.lookAtGo(r, set.From) })
	}
	wg.Wait()
	late = slices.Contains(waits, true)
	moved := false
	s.goes.mu.Lock()
	// One that started later may have finished first, and knows more.
	if x := s.goes.find(id); x != nil && n > x.shown {
		x.shown = n
		for i := range x.Goes {
			if i < len(set.Goes) && x.Goes[i].Dir == set.Goes[i].Dir {
				moved = moved || x.Goes[i].Said != said[i]
				x.Goes[i].seen, x.Goes[i].Said = found[i], said[i]
			}
		}
	}
	s.goes.mu.Unlock()
	if !moved {
		s.goesNews()
		return late
	}
	if err := s.changeGoes(func(*goesList) error { return nil }); err != nil {
		log.Printf("server: can't save where the goes' conversations are: %v", err)
	}
	return late
}

// lookAtGo is what go r has done since commit from, and its last reply. late is
// that it has finished and that reply isn't written yet.
func (s *Server) lookAtGo(r goRow, from string) (out protocol.Go, said string, late bool) {
	out.Looked, said = true, r.Said
	ctx, cancel := context.WithTimeout(context.Background(), goLookWait)
	defer cancel()
	// One just opened again may not have its conversation's file yet.
	done := false
	if t := s.goTab(r); t != nil && t.Record.Claude != nil && there(t.Record.Claude.Transcript) {
		said, done = t.Record.Claude.Transcript, t.Record.Claude.State == claude.Done
	}
	if said != "" {
		reply, last, err := lastReply(readers.Claude(s.tabs.homeOfClaude()), said)
		if err != nil {
			log.Printf("server: can't read what %s said last: %v", r.Branch, err)
		}
		late = done && !last && err == nil
		wrote, _ := goes.Run(reply)
		out.Run, reply = goes.Run(cleanSecrets(reply)) // before it's cut, as it comes last
		if out.Run != wrote {
			out.Run = "" // with a secret taken out it's another command
		}
		out.Picture, out.Reply = goes.Picture(cutTo(goes.Plain(reply), goReplyMost))
	}
	if !there(r.Dir) {
		out.Gone = true
		return out, said, late
	}
	// All three at once, as someone is waiting for the page.
	var stat, commits, untracked string
	var errs [3]error
	var wg sync.WaitGroup
	wg.Go(func() {
		stat, errs[0] = gitSaysIn(ctx, goLookWait, r.Dir, "diff", "--no-ext-diff", "--no-textconv", "--numstat", from, "--")
	})
	wg.Go(func() { commits, errs[1] = gitSaysIn(ctx, goLookWait, r.Dir, "rev-list", "--count", from+"..HEAD") })
	wg.Go(func() {
		untracked, errs[2] = gitSaysIn(ctx, goLookWait, r.Dir, "ls-files", "--others", "--exclude-standard", "-z")
	})
	wg.Wait()
	if errors.Join(errs[:]...) != nil {
		return out, said, late
	}
	out.Known = true
	out.Commits, _ = strconv.Atoi(strings.TrimSpace(commits))
	out.New = strings.Count(untracked, "\x00")
	for line := range strings.Lines(stat) {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		add, _ := strconv.Atoi(f[0]) // "-" for a binary file
		del, _ := strconv.Atoi(f[1])
		out.Files, out.Add, out.Del = out.Files+1, out.Add+add, out.Del+del
	}
	return out, said, late
}

// lastReply is the last thing the agent said in the conversation at path. last
// is that nothing has come after it, from the agent or for it.
func lastReply(r conversation.Reader, path string) (text string, last bool, err error) {
	after := false
	_, err = r.ReadBack(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if e.Bad || e.Provisional || e.Subagent || e.Role != conversation.RoleAgent {
			after = after || e.Provisional || !e.Subagent && e.Role == conversation.RoleUser
			return true
		}
		for _, p := range e.Parts {
			if p.Kind == conversation.Message && strings.TrimSpace(p.Text) != "" {
				text = p.Text
			}
		}
		last = text != "" && !after
		after = true
		return text == ""
	})
	return text, last, err
}

// promptWait is how long a new shell gets to be at its prompt. A var so tests
// can shorten it.
var promptWait = 5 * time.Second

// readWait is how long the user has to leave the keys alone after a command is
// typed for them before their keys work in that shell, so an enter already on
// its way can't run what they haven't seen.
const readWait = 500 * time.Millisecond

// shellReady reports whether t's program is a shell waiting at its prompt, and
// not something its start-up files put in its place, such as tmux.
func shellReady(t *Tab) bool {
	if !shellAtPrompt(t.Record, t.Term) || !t.Term.Modes().BracketedPaste {
		return false
	}
	args := proc.Args(t.Term.ProgramPID())
	return len(args) > 0 && hasShell(append([]string{strings.TrimPrefix(args[0], "-")}, args[1:]...))
}

// typeAtPrompt types what came with m, an ask for a shell, in tab, which the
// user has just had opened in dir, and never enters it: that's theirs to do. It waits for the prompt, so
// that nothing the shell starts with takes the letters as an answer, and types
// nothing in another folder or after something of theirs. Then it says so, with
// the ask's id. can says whether a command can be
// typed at all, and typed is called once it has been.
func (c *client) typeAtPrompt(m protocol.Message, tab, dir string, can func(string) bool, typed func()) {
	s, ask, command := c.srv, m.ID, m.Text
	if !can(command) {
		c.send(protocol.Message{Type: protocol.TypeInfo, ID: ask, Tab: tab, Text: "Its command wasn't typed, as a shell could run something else than it reads as"})
		return
	}
	not := func(why string) {
		c.send(protocol.Message{Type: protocol.TypeInfo, ID: ask, Tab: tab, Text: "This wasn't typed, as " + why + ": " + command})
	}
	// Any key counts, an enter on its own too.
	theirs := func(t *Tab) bool { return t.Record.Draft || !t.Typed.IsZero() || !t.Keyed.IsZero() }
	for by := time.Now().Add(promptWait); ; {
		t := s.tabs.Get(tab)
		switch {
		case t == nil:
			return // it has closed
		case theirs(t):
			not("you had pressed a key")
			return
		case shellReady(t):
			if sameplace.Real(liveCwd(t)) != dir || sameplace.Real(dir) != dir { // the folder as it was saved, and no link
				not("the shell started in another folder")
			} else if !s.input(tab, "text from Claude", func(in *tabInput) {
				// The keys come this way too, and some may have come since.
				if t := s.tabs.Get(tab); t == nil {
					return // it has closed
				} else if theirs(t) || !shellReady(t) {
					not("the shell was in use by then")
					return
				}
				// Before what shows it, so the window knows that for what it is.
				c.send(protocol.Message{Type: protocol.TypeTyped, Read: true, ID: ask, Tab: tab, Text: command})
				s.setToRead(tab, true, command)
				if _, err := in.typeText(s, command, false); err != nil {
					s.setToRead(tab, false, "")
					not("it " + err.Error())
				} else {
					in.saidQuiet = false
					in.waitFrom(time.Now())
					typed()
				}
			}) {
				not(notTakingInput)
			}
			return
		case time.Now().After(by):
			not("the shell didn't say it was ready")
			return
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-s.done:
			return
		}
	}
}

// goes is what a window asks about sets. Only a window can start one without
// being asked about it, as it has asked the user, pick one, or close the rest.
func (c *client) goes(m protocol.Message) {
	s, a := c.srv, m.Goes
	if a == nil {
		return
	}
	answer := func(g protocol.Goes, err error) {
		if g.Do = a.Do; err != nil {
			g.Why = err.Error()
		}
		c.send(protocol.Message{Type: protocol.TypeGoes, ID: m.ID, Goes: &g})
	}
	switch a.Do {
	case protocol.GoesCheck, protocol.GoesStart:
		cwd, project := "", m.Project
		if t := s.tabs.Get(m.Tab); t != nil {
			cwd = liveCwd(t)
		} else if a.Do == protocol.GoesStart && m.Tab != "" {
			answer(protocol.Goes{}, errors.New("the session they were to start from has closed, so none was started"))
			return
		} else if p, ok := s.work.Get(project); ok {
			cwd, _, _ = projectRepo(p, s.tabs.List())
		}
		p, err := planGoes(goes.Ask{Name: a.Name, Job: a.Job, Ways: a.Ways}, "", project, cwd)
		if err != nil {
			answer(protocol.Goes{}, err)
			return
		}
		if a.Do == protocol.GoesCheck {
			if _, err := s.goesChoice(project); err != nil {
				answer(protocol.Goes{}, err)
				return
			}
			q := s.goesQuestion(p)
			answer(protocol.Goes{Title: q.Title, Body: q.Body + "\n\n" + q.now, Yes: q.Yes, Plan: p.shown(q)}, nil)
			return
		}
		if a.Plan != p.shown(s.goesQuestion(p)) {
			answer(protocol.Goes{}, errors.New("what it would start has changed since you were asked, so none was started"))
			return
		}
		set, err := s.startGoes(p)
		answer(protocol.Goes{Set: set.ID}, err)
	case protocol.GoesLook:
		s.lookAtGoes(a.Set)
	case protocol.GoesPick:
		if err := s.changeGoes(func(g *goesList) error {
			x := g.find(a.Set)
			if x == nil || a.N < 0 || a.N > len(x.Goes) {
				return errors.New("that set isn't there any more")
			}
			x.Picked = a.N
			return nil
		}); err != nil {
			answer(protocol.Goes{}, err)
		}
	case protocol.GoesClose:
		if err := s.closeGoes(a.Set, a.Tabs, c); err != nil {
			answer(protocol.Goes{}, err)
		}
	}
}

// closeGoes closes tabs, sessions of set id that weren't picked, which is what
// the user was shown and said yes to. Their branches and folders stay.
func (s *Server) closeGoes(id string, tabs []string, from *client) error {
	x := s.goSetNow(id)
	if x.ID == "" {
		return errors.New("that set isn't there any more")
	}
	if x.Picked == 0 {
		return errors.New("none is picked, so none was closed")
	}
	for n, r := range x.Goes {
		if t := s.goTab(r); t != nil && n+1 != x.Picked && slices.Contains(tabs, t.Record.ID) {
			s.closeSoon(t.Record.ID, whyGo, from, false, nil)
		}
	}
	return nil
}
