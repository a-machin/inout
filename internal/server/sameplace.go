package server

// This file works out which sessions have changed the same place as each
// other: it tells a Claude about to edit there, and marks both rows. What
// each has changed is read from git in the background, never while a hook
// waits. The comparing itself is internal/sameplace.

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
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
type openSession struct{ tab, name, root, repo string }

// samePlaces is what the server knows of what sessions have changed.
type samePlaces struct {
	sessions func() []openSession // in the tabs' order, less those outside git
	changed  func()               // called when a mark comes or goes
	begin    func() bool          // counts a read among what the server waits for as it closes
	end      func()
	done     <-chan struct{}
	now      func() time.Time
	edit     time.Duration // afterEdit, or a test's
	other    time.Duration // afterOther, or a test's

	mu    sync.Mutex
	in    map[string]string // the file each tab last edited, for the folder it's in
	repos map[string]*sameRepo
	told  map[[3]string]bool // two tabs, by id, and a file
}

// sameRepo is one repo's sessions, by the git folder they share.
type sameRepo struct {
	sessions []openSession
	trees    map[string]*sameplace.Tree // by root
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
	p.sessions = func() []openSession { return p.openIn(s.tabs.Listed()) }
	return p
}

// openIn is the Claude sessions among tabs, each with the folder it works in:
// the working tree it last edited a file in, when that's of the repo it
// started in or it started outside git, else the one it started in.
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
		if r.Kind != "claude" || !r.InBar() || r.Closing {
			continue
		}
		o := openSession{tab: r.ID, name: claude.OneLine(r.Name)}
		o.root, o.repo = sameplace.Find(r.Cwd)
		if edited[i] != "" {
			if root, repo := sameplace.Find(edited[i]); root != "" && (o.repo == "" || o.repo == repo) {
				o.root, o.repo = root, repo
			}
		}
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
	all := p.sessions()
	i := slices.IndexFunc(all, func(o openSession) bool { return o.tab == tab })
	if i < 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.repos[all[i].repo]
	if r == nil {
		r = &sameRepo{failed: map[string]bool{}}
		p.repos[all[i].repo] = r
	}
	if r.stale == nil {
		r.stale = map[string]bool{}
	}
	r.stale[all[i].root] = true
	at := r.ended.Add(rest)
	if r.due.IsZero() || at.Before(r.due) {
		r.due = at
		p.arm(all[i].repo, r)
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
	stale, had := r.stale, r.trees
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
	sessions := slices.DeleteFunc(p.sessions(), func(o openSession) bool { return o.repo != repo })
	trees, failed := readTrees(ctx, sessions, had, stale)
	marks := marksOf(sessions, trees)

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
	r.sessions, r.trees, r.marks = sessions, trees, marks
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

// readTrees reads the working trees of sessions, keeping those in had that
// aren't stale and whose main hasn't moved. With fewer than two there's
// nothing to compare, and none is read.
func readTrees(ctx context.Context, sessions []openSession, had map[string]*sameplace.Tree, stale map[string]bool) (map[string]*sameplace.Tree, map[string]error) {
	var roots []string
	for _, o := range sessions {
		if !slices.Contains(roots, o.root) {
			roots = append(roots, o.root)
		}
	}
	trees, failed := map[string]*sameplace.Tree{}, map[string]error{}
	if len(roots) < 2 {
		return trees, failed
	}
	fresh := map[string]bool{}
	read := func(root string) string {
		fresh[root] = true
		t, err := sameplace.Read(ctx, root)
		if err != nil {
			delete(trees, root)
			failed[root] = err
			return ""
		}
		trees[root] = t
		return t.Main
	}
	main := ""
	for _, root := range roots {
		if t := had[root]; t != nil && !stale[root] {
			trees[root] = t
		} else if m := read(root); m != "" {
			main = m
		}
	}
	for _, root := range roots {
		if t := trees[root]; t != nil && !fresh[root] && main != "" && t.Main != main {
			read(root)
		}
	}
	// Each needs to know what main has done to the files the others changed.
	for _, root := range roots {
		t := trees[root]
		if t == nil {
			continue
		}
		var files []string
		for other, o := range trees {
			if other != root {
				files = append(files, o.Files()...)
			}
		}
		slices.Sort(files)
		next, err := t.Follow(ctx, had[root], slices.Compact(files))
		if err != nil {
			failed[root] = err
			continue // it can still be compared by function
		}
		trees[root] = next
	}
	return trees, failed
}

// marksOf is the sessions each has changed the same place as, by tab. Two in
// one folder can't be told apart, so the first stands for both.
func marksOf(sessions []openSession, trees map[string]*sameplace.Tree) map[string][]protocol.SamePlace {
	marks := map[string][]protocol.SamePlace{}
	first := oneEach(sessions)
	for i, a := range first {
		for _, b := range first[i+1:] {
			if trees[a.root] == nil || trees[b.root] == nil {
				continue
			}
			places := trees[a.root].Shares(trees[b.root])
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

	p.mu.Lock()
	p.in[tab] = edit.File
	r := p.repos[repo]
	if r == nil || r.trees[root] == nil {
		p.mu.Unlock()
		p.touched(tab, p.edit) // its first edit here
		return ""
	}
	type clash struct {
		with   openSession
		fn     string
		edited time.Time
	}
	var clashes []clash
	mine := r.trees[root]
	for _, o := range oneEach(r.sessions) {
		theirs := r.trees[o.root]
		if o.tab == tab || o.root == root || theirs == nil || len(clashes) == mostTold {
			continue
		}
		pair := [3]string{min(tab, o.tab), max(tab, o.tab), file}
		if p.told[pair] {
			continue
		}
		if fn, ok := mine.Meets(theirs, file, edit.Spans); ok {
			p.told[pair] = true
			clashes = append(clashes, clash{o, sameplace.FuncTitle(fn), theirs.Edited(file)})
		}
	}
	now := p.now()
	p.mu.Unlock()

	if len(clashes) == 0 {
		return ""
	}
	open := p.sessions()
	var lines []string
	for _, c := range clashes {
		// It may have closed, or been renamed, since they were last read.
		i := slices.IndexFunc(open, func(o openSession) bool { return o.tab == c.with.tab })
		if i < 0 {
			continue
		}
		what := "next to these lines in " + file
		switch {
		case c.fn != "":
			what = "to the same function (" + c.fn + ") in " + file
		case len(edit.Spans) == 0:
			what = "that add this same new file, " + file
		}
		line := "InOut: another session, " + open[i].name + ", has unmerged changes " + what
		if !c.edited.IsZero() {
			line += ", last changed " + agoText(now.Sub(c.edited))
		}
		if b := branchOf(c.with.root); b != "" {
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
