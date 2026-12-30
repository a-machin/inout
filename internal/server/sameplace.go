package server

// This file works out which sessions have changed the same place as each
// other: it tells a Claude about to edit there, and marks both rows. What
// each has changed is read from git in the background, never while a hook
// waits. The comparing itself is internal/sameplace.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// afterEdit and afterOther are the least time between two reads of a
	// repo's sessions: after an edit, and after anything else that may have
	// changed files or merged a branch.
	afterEdit  = 5 * time.Second
	afterOther = 30 * time.Second
	// mostMarked is how many other sessions one is marked with, and
	// mostTold how many it's told of in one go.
	mostMarked = 4
	mostTold   = 3
)

// openSession is a Claude session with a tab, and the folder it works in.
type openSession struct {
	tab, name, root, repo string
	// apart is set in the main checkout until it has edited there: what's
	// changed there is as likely the user's own, so it isn't compared.
	apart bool
}

// samePlaces is what the server knows of what sessions have changed.
type samePlaces struct {
	tabs    func() []*Tab // the open ones, in order
	changed func()        // called when a mark comes or goes
	begin   func() bool   // counts a read among what the server waits for as it closes
	end     func()
	done    <-chan struct{}
	now     func() time.Time
	edit    time.Duration // afterEdit, or a test's
	other   time.Duration // afterOther, or a test's
	// together is whether two roots are goes at one job, which change the same
	// places on purpose. nil is never.
	together func(a, b string) bool
	low      func() bool // whether token use is low, when no session is told

	mu    sync.Mutex
	asked time.Time         // when again last had the marked ones read
	in    map[string]string // the working tree each tab last edited a file in
	repos map[string]*sameRepo
	told  map[[3]string]bool // two tabs, by id, and a file
}

// sameRepo is one repo's sessions, by the git folder they share.
type sameRepo struct {
	sessions []openSession
	known    changesKnown
	marks    map[string][]protocol.SamePlace
	stale    map[string]bool // roots to read again
	failed   map[string]bool // roots whose last read failed, which is logged once
	reading  bool
	due      time.Time // when the next read is, zero for none
	timer    *time.Timer
	ended    time.Time // when the last one did
}

func newSamePlaces(s *Server) *samePlaces {
	p := &samePlaces{changed: s.resendTabs, begin: s.begin, end: s.wg.Done, done: s.done, now: time.Now, edit: afterEdit, other: afterOther,
		in: map[string]string{}, repos: map[string]*sameRepo{}, told: map[[3]string]bool{}}
	p.tabs = s.tabs.Listed
	p.together = s.together
	p.low = func() bool { return s.spend.Level() == spend.Low }
	return p
}

// comparable is whether r is a Claude session that's open.
func comparable(r store.TabRecord) bool {
	return r.Kind == "claude" && r.InBar() && !r.Closing
}

// openIn is the Claude sessions among tabs, each with the folder it works in:
// the working tree it last edited a file in, when that's of the repo it
// started in or it started outside git, else the one it started in. It opens a
// few files for each, which can take milliseconds, so what Claude waits for
// never asks it about more than one session.
func (p *samePlaces) openIn(tabs []*Tab) []openSession {
	p.mu.Lock()
	edited := make([]string, len(tabs))
	for i, t := range tabs {
		edited[i] = p.in[t.Record.ID]
	}
	p.mu.Unlock()
	var out []openSession
	for i, t := range tabs {
		r := t.Record
		if !comparable(r) {
			continue
		}
		o := openSession{tab: r.ID, name: claude.OneLine(r.Name)}
		o.root, o.repo = sameplace.Find(r.Cwd)
		here := false
		// One that's been removed may have been inside another checkout, which
		// isn't where the session works.
		if edited[i] != "" && there(filepath.Join(edited[i], ".git")) {
			if root, repo := sameplace.Find(edited[i]); root != "" && (o.repo == "" || o.repo == repo) {
				o.root, o.repo, here = root, repo, true
			}
		}
		o.apart = !here && o.repo == filepath.Join(o.root, ".git")
		if o.root != "" {
			out = append(out, o)
		}
	}
	return out
}

// hook takes a hook of tab's Claude, and gives what to tell it: that another
// session has changed the place it's about to edit, or "". It runs no git.
func (p *samePlaces) hook(tab string, e claude.Event) string {
	if p == nil {
		return ""
	}
	switch e.Name {
	case "PreToolUse":
		if e.Edit != nil {
			return p.editing(tab, *e.Edit)
		}
	case "PostToolUse":
		switch e.ToolName {
		case "Edit", "Write", "NotebookEdit":
			p.touched(tab, p.edit)
		case "Bash":
			p.touched(tab, p.other)
		}
	case "SessionStart", "Stop":
		p.touched(tab, p.other)
	}
	return ""
}

// touched has the folder of tab's session read again, at least rest after its
// repo was last read.
func (p *samePlaces) touched(tab string, rest time.Duration) {
	its := p.openIn(slices.DeleteFunc(p.tabs(), func(t *Tab) bool { return t.Record.ID != tab }))
	if len(its) == 0 {
		return
	}
	o := its[0]
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.repos[o.repo]
	if r == nil {
		r = &sameRepo{failed: map[string]bool{}}
		p.repos[o.repo] = r
	}
	if r.stale == nil {
		r.stale = map[string]bool{}
	}
	r.stale[o.root] = true
	for repo, other := range p.repos {
		// It has moved here from another repo, whose marks it's still in.
		if other != r && other.due.IsZero() && slices.ContainsFunc(other.sessions, func(o openSession) bool { return o.tab == tab }) {
			other.due = p.now()
			p.arm(repo, other)
		}
	}
	at := p.now()
	if !r.ended.IsZero() {
		at = r.ended.Add(rest)
	}
	if r.due.IsZero() || at.Before(r.due) {
		r.due = at
		p.arm(o.repo, r)
	}
}

// again has the sessions with a mark read again, every stageAgain, as a branch
// merged from elsewhere fires no hook. With no marks it does nothing.
func (p *samePlaces) again(now time.Time) {
	p.mu.Lock()
	if now.Sub(p.asked) < stageAgain {
		p.mu.Unlock()
		return
	}
	p.asked = now
	var marked []string
	for _, r := range p.repos {
		for tab, marks := range r.marks {
			if len(marks) > 0 {
				marked = append(marked, tab)
			}
		}
	}
	p.mu.Unlock()
	for _, tab := range marked {
		p.touched(tab, p.other)
	}
}

// arm sets the timer for r's next read, unless one is running, which does it
// as it ends. p.mu must be held.
func (p *samePlaces) arm(repo string, r *sameRepo) {
	if r.reading {
		return
	}
	if r.timer != nil {
		r.timer.Stop()
	}
	r.timer = time.AfterFunc(max(r.due.Sub(p.now()), 0), func() { p.read(repo) })
}

// read brings what's known of repo's sessions up to date and works the marks
// out again.
func (p *samePlaces) read(repo string) {
	if !p.begin() {
		return
	}
	defer p.end()
	p.mu.Lock()
	r := p.repos[repo]
	if r.reading || r.due.IsZero() {
		p.mu.Unlock()
		return
	}
	r.reading, r.due = true, time.Time{}
	stale, had := r.stale, r.known
	r.stale = nil
	p.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-p.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	sessions := slices.DeleteFunc(p.openIn(p.tabs()), func(o openSession) bool { return o.repo != repo || o.apart })
	known, failed := readChanges(ctx, sessions, had, stale)
	marks := p.marksOf(sessions, known)

	p.mu.Lock()
	for root, err := range failed {
		if !r.failed[root] && ctx.Err() == nil {
			log.Printf("server: comparing what sessions have changed in %s: %v", root, err)
		}
	}
	r.failed = map[string]bool{}
	for root := range failed {
		r.failed[root] = true
	}
	moved := !sameMarks(r.marks, marks)
	r.sessions, r.known, r.marks = sessions, known, marks
	r.reading, r.ended = false, p.now()
	if !r.due.IsZero() {
		if soonest := r.ended.Add(p.edit); r.due.Before(soonest) {
			r.due = soonest
		}
		p.arm(repo, r)
	}
	p.mu.Unlock()
	if moved && ctx.Err() == nil {
		p.changed()
	}
}

// changesKnown is what each session of a repo has changed. It's never changed
// once made.
type changesKnown struct {
	main  string                     // main's commit
	trees map[string]*sameplace.Tree // by root, against main
	// splits are where two related trees split, by their last commits, and
	// views a tree against such a commit, by its root and the commit.
	splits map[[2]string]string
	views  map[[2]string]*sameplace.Tree
	// big are those with too much changed to compare, by root and what they
	// were read against ("" for main).
	big map[[2]string]bool
}

// pair is the trees at roots a and b as they're compared with each other: from
// main, or when they're related from where they split. Both are nil when that
// isn't known.
func (k changesKnown) pair(a, b string) (as, bs *sameplace.Tree) {
	as, bs = k.trees[a], k.trees[b]
	if as == nil || bs == nil {
		return nil, nil
	}
	if !as.Related(bs) {
		return as, bs
	}
	split := k.splits[as.Heads(bs)]
	as, bs = k.views[[2]string{a, split}], k.views[[2]string{b, split}]
	if as == nil || bs == nil {
		return nil, nil
	}
	return as, bs
}

// readChanges reads the working trees of sessions, keeping those in had that
// aren't stale and whose main hasn't moved. One that failed is tried again,
// unless it was too big and nothing has changed since. With fewer than two
// there's nothing to compare, and none is read.
func readChanges(ctx context.Context, sessions []openSession, had changesKnown, stale map[string]bool) (changesKnown, map[string]error) {
	var roots []string
	for _, o := range sessions {
		if !slices.Contains(roots, o.root) {
			roots = append(roots, o.root)
		}
	}
	known := changesKnown{trees: map[string]*sameplace.Tree{}, splits: map[[2]string]string{}, views: map[[2]string]*sameplace.Tree{}, big: map[[2]string]bool{}}
	failed := map[string]error{}
	if len(roots) < 2 {
		return known, failed
	}
	// Main may have moved with none of these stale, when it was merged into
	// from elsewhere. With no answer each read says for itself.
	main, _ := sameplace.Main(ctx, roots[0])
	known.main = main // as it was first: one too big for it is tried again if it moves meanwhile
	read := func(root string) {
		t, err := sameplace.Read(ctx, root)
		if err != nil {
			delete(known.trees, root)
			failed[root] = err
			known.big[[2]string{root, ""}] = errors.Is(err, sameplace.ErrTooBig)
			return
		}
		known.trees[root], main = t, t.Main
	}
	for _, root := range roots {
		switch t := had.trees[root]; {
		case t != nil && !stale[root]:
			known.trees[root] = t
		case t == nil && !stale[root] && had.big[[2]string{root, ""}] && had.main == main:
			failed[root] = sameplace.ErrTooBig
			known.big[[2]string{root, ""}] = true
		default:
			read(root)
		}
	}
	// Main may have moved since the others were read, or while these were.
	for range 2 {
		for _, root := range roots {
			if t := known.trees[root]; t != nil && main != "" && t.Main != main {
				read(root)
			}
		}
	}

	view := func(root, split string) error {
		key := [2]string{root, split}
		t := known.trees[root]
		if known.views[key] != nil {
			return nil
		}
		if v := had.views[key]; v != nil && had.trees[root] == t {
			known.views[key] = v
			return nil
		}
		if known.big[key] || had.big[key] && had.trees[root] == t {
			known.big[key] = true
			return sameplace.ErrTooBig
		}
		v, err := t.From(ctx, split)
		if err != nil {
			known.big[key] = errors.Is(err, sameplace.ErrTooBig)
			return err
		}
		known.views[key] = v
		return nil
	}
	// Two that aren't related are compared as lines of main now, so each needs
	// to know what main has done to the files the other changed.
	follow := map[string][]string{}
	for i, a := range roots {
		for _, b := range roots[i+1:] {
			as, bs := known.trees[a], known.trees[b]
			if as == nil || bs == nil {
				continue
			}
			if !as.Related(bs) {
				follow[a] = append(follow[a], bs.Files()...)
				follow[b] = append(follow[b], as.Files()...)
				continue
			}
			heads := as.Heads(bs)
			split := cmp.Or(known.splits[heads], had.splits[heads])
			if split == "" {
				var err error
				if split, err = as.Split(ctx, bs); err != nil {
					failed[a] = err
					continue
				}
			}
			known.splits[heads] = split
			for _, root := range []string{a, b} {
				if err := view(root, split); err != nil {
					failed[root] = err
				}
			}
		}
	}
	followed := map[string]*sameplace.Tree{}
	for root, files := range follow {
		slices.Sort(files)
		next, err := known.trees[root].Follow(ctx, had.trees[root], slices.Compact(files))
		if err != nil {
			failed[root] = err
			continue // it can still be compared by function
		}
		followed[root] = next
	}
	maps.Copy(known.trees, followed)
	return known, failed
}

// marksOf is the sessions each has changed the same place as, by tab. Two in
// one folder can't be told apart, so the first stands for both.
func (p *samePlaces) marksOf(sessions []openSession, known changesKnown) map[string][]protocol.SamePlace {
	marks := map[string][]protocol.SamePlace{}
	first := oneEach(sessions)
	for i, a := range first {
		for _, b := range first[i+1:] {
			if p.apart(a.root, b.root) {
				continue
			}
			as, bs := known.pair(a.root, b.root)
			if as == nil || bs == nil {
				continue
			}
			places := as.Shares(bs)
			if len(places) == 0 {
				continue
			}
			mark := protocol.SamePlace{File: places[0].File, Func: sameplace.FuncTitle(places[0].Func), More: len(places) - 1}
			for _, pair := range [][2]openSession{{a, b}, {b, a}} {
				mark.Tab = pair[1].tab
				for _, o := range sessions {
					if o.root == pair[0].root && len(marks[o.tab]) < mostMarked {
						marks[o.tab] = append(marks[o.tab], mark)
					}
				}
			}
		}
	}
	return marks
}

// apart reports whether the sessions in worktrees a and b are left uncompared.
func (p *samePlaces) apart(a, b string) bool { return p.together != nil && p.together(a, b) }

// there is whether path exists.
func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// oneEach is the first of sessions in each folder.
func oneEach(sessions []openSession) []openSession {
	var out []openSession
	for _, o := range sessions {
		if !slices.ContainsFunc(out, func(x openSession) bool { return x.root == o.root }) {
			out = append(out, o)
		}
	}
	return out
}

func sameMarks(a, b map[string][]protocol.SamePlace) bool {
	if len(a) != len(b) {
		return false
	}
	for tab, m := range a {
		if !slices.Equal(m, b[tab]) {
			return false
		}
	}
	return true
}

// all is the marks of every tab in list, less those with a session that has
// closed since.
func (p *samePlaces) all(list []*Tab) map[string][]protocol.SamePlace {
	if p == nil {
		return nil
	}
	open := map[string]bool{}
	for _, t := range list {
		open[t.Record.ID] = t.Record.Kind == "claude"
	}
	out := map[string][]protocol.SamePlace{}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.repos {
		for tab, marks := range r.marks {
			for _, m := range marks {
				if open[tab] && open[m.Tab] {
					out[tab] = append(out[tab], m)
				}
			}
		}
	}
	return out
}

// editing is what to tell tab's Claude as it's about to make edit: who else
// has changed the same place, once for each pair of sessions and file.
func (p *samePlaces) editing(tab string, edit claude.Edit) string {
	root, repo := sameplace.Find(edit.File)
	if root == "" {
		return ""
	}
	file, err := filepath.Rel(root, sameplace.Real(edit.File))
	if err != nil {
		return ""
	}
	file = filepath.ToSlash(file)

	low, open := p.low(), p.tabs()
	p.mu.Lock()
	p.in[tab] = root
	r := p.repos[repo]
	if r == nil || r.known.trees[root] == nil {
		p.mu.Unlock()
		p.touched(tab, p.edit) // its first edit here
		return ""
	}
	type clash struct {
		name   string
		root   string
		fn     string
		edited time.Time
	}
	var clashes []clash
	still := slices.DeleteFunc(slices.Clone(r.sessions), func(o openSession) bool {
		return !slices.ContainsFunc(open, func(t *Tab) bool { return t.Record.ID == o.tab && comparable(t.Record) })
	})
	for _, o := range oneEach(still) {
		// On low nothing is noted as told either, so it can be once it's high.
		if low || o.tab == tab || o.root == root || p.apart(root, o.root) || len(clashes) == mostTold {
			continue
		}
		mine, theirs := r.known.pair(root, o.root)
		// It may have closed, or been renamed, since it was last read.
		i := slices.IndexFunc(open, func(t *Tab) bool { return t.Record.ID == o.tab && comparable(t.Record) })
		if mine == nil || theirs == nil || i < 0 {
			continue
		}
		pair := [3]string{min(tab, o.tab), max(tab, o.tab), file}
		if p.told[pair] {
			continue
		}
		if fn, ok := mine.Meets(theirs, file, edit.Spans); ok {
			p.told[pair] = true
			clashes = append(clashes, clash{claude.OneLine(open[i].Record.Name), o.root, sameplace.FuncTitle(fn), theirs.Edited(file)})
		}
	}
	now := p.now()
	p.mu.Unlock()

	if len(clashes) == 0 {
		return ""
	}
	var lines []string
	for _, c := range clashes {
		what := "next to these lines in " + file
		switch {
		case c.fn != "":
			what = "to the same function (" + c.fn + ") in " + file
		case len(edit.Spans) == 0:
			what = "that add this same new file, " + file
		}
		line := "InOut: another session, " + c.name + ", has unmerged changes " + what
		if !c.edited.IsZero() {
			line += ", last changed " + agoText(now.Sub(c.edited))
		}
		if b := branchOf(c.root); b != "" {
			line += " on branch " + b
		}
		lines = append(lines, line+". Your edit goes ahead, and this is said once for this file.")
	}
	return strings.Join(lines, "\n")
}

// agoText is how long ago something was: "just now", "40m ago", "3h ago",
// "2d ago".
func agoText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
}
