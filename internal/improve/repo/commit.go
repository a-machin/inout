package repo

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Committed is what a Commit did.
type Committed struct {
	Commit  string // "" when nothing had changed
	Message string
	Skipped []Skipped // what stayed out, whether or not there was a commit
}

// Commit commits every edit made to the tracked files since the last commit,
// making the repo first if it isn't there. It never changes the files.
func (r *Repo) Commit(ctx context.Context) (Committed, error) {
	unlock, err := r.lock(ctx)
	if err != nil {
		return Committed{}, err
	}
	defer unlock()
	return r.commit(ctx)
}

// commit is Commit for a caller that has the lock.
func (r *Repo) commit(ctx context.Context) (Committed, error) {
	if err := r.setUp(ctx); err != nil {
		return Committed{}, err
	}
	r.clearLocks()
	l, err := readList()
	if err != nil {
		return Committed{}, err
	}
	parent, err := r.tip(ctx, mainRef)
	if err != nil {
		return Committed{}, err
	}
	was, err := r.tree(ctx, parent)
	if err != nil {
		return Committed{}, err
	}
	key, err := r.hideKey()
	if err != nil {
		return Committed{}, err
	}
	now := walk(r.home, l, key)
	changes := map[string]*file{}
	for p, f := range now.files {
		if was[p] != (entry{f.mode, blobID(f.data)}) {
			changes[p] = &f
		}
	}
	for p := range was {
		if _, there := now.files[p]; !there && !(l.refuses(p) == "" && now.keeps(p)) {
			changes[p] = nil
		}
	}
	c := Committed{Skipped: now.skippedList()}
	if len(changes) == 0 && parent != "" {
		return c, nil
	}
	c.Message = "Initial snapshot"
	if parent != "" {
		c.Message = handEdit(slices.Sorted(maps.Keys(changes)))
	}
	c.Commit, err = r.commitFiles(ctx, parent, changes, c.Message)
	return c, err
}

// handEdit is the message of a commit of edits InOut didn't make itself. It
// can't tell whether the user or a Claude made them.
func handEdit(changed []string) string {
	const most = 5
	var names []string
	for _, p := range changed[:min(len(changed), most)] {
		if strings.ContainsFunc(p, unicode.IsControl) {
			p = strconv.Quote(p)
		}
		names = append(names, p)
	}
	m := "Hand edit: " + strings.Join(names, ", ")
	if n := len(changed) - most; n > 0 {
		m += fmt.Sprintf(" and %d more", n)
	}
	return m
}
