package sameplace

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// near is how many lines apart two changes can be and still count as in the
// same place: what git shows round a change.
const near = 3

// Tree is what one working tree has that main doesn't. It's never changed
// once made.
type Tree struct {
	Root string // its folder
	Main string // main's commit when it was read

	base    string               // the commit where it left main
	head    string               // its last commit, "" when main has it
	commits map[string]bool      // its commits that main doesn't have
	files   map[string][]change  // from base to its files as they are, by path from Root
	edited  map[string]time.Time // when each of those was last written
	// moved is what main has changed since base, for the files asked for so
	// far: a file with no changes is there with none.
	moved map[string][]change
}

// Place is somewhere two trees have both changed: a file, and the function,
// "" when it's only lines near each other.
type Place struct{ File, Func string }

// Span is lines First to Last of a file, in the Go function Func ("" for
// none).
type Span struct {
	First, Last int
	Func        string
}

// Files are the files the tree has changed.
func (t *Tree) Files() []string { return slices.Sorted(maps.Keys(t.files)) }

// Edited is when the tree's copy of file was last written, zero when the tree
// hasn't changed it or has deleted it.
func (t *Tree) Edited(file string) time.Time { return t.edited[file] }

// comparable reports whether what t and o have changed can be compared: they
// are two folders, read against the same commit.
func (t *Tree) comparable(o *Tree) bool { return t.Root != o.Root && t.Main == o.Main }

// Related reports whether t and o share commits main doesn't have: they were
// started from the same unmerged branch, or one is built on or merged into the
// other. What they share is no clash, so they're compared from where they
// split (see Split and From), not from main.
func (t *Tree) Related(o *Tree) bool {
	for c := range t.commits {
		if o.commits[c] {
			return true
		}
	}
	return false
}

// Heads are the last commits of t and o, in the same order whichever is which.
func (t *Tree) Heads(o *Tree) [2]string { return [2]string{min(t.head, o.head), max(t.head, o.head)} }

// now is lines first to last of file at t's base as lines of main now. ok is
// false when what main has changed there isn't known yet.
func (t *Tree) now(file string, first, last int) (lo, hi int, ok bool) {
	if t.base == t.Main {
		return first, last, true
	}
	moved, ok := t.moved[file]
	if !ok {
		return 0, 0, false
	}
	lo, hi = carry(moved, first, last, false)
	return lo, hi, true
}

// spot is a change as lines of main now.
type spot struct {
	lo, hi int
	placed bool // lo and hi are known
	funcs  []string
	sum    uint64
}

// spots are t's changes to file.
func (t *Tree) spots(file string) []spot {
	var out []spot
	for _, c := range t.files[file] {
		if c.Mains {
			continue
		}
		s := spot{funcs: c.Funcs, sum: c.Sum}
		s.lo, s.hi, s.placed = t.now(file, c.Old, c.Old+max(c.OldN-1, 0))
		out = append(out, s)
	}
	return out
}

// same reports whether s and o are one change made in both trees.
func (s spot) same(o spot) bool {
	return s.sum == o.sum && s.placed && o.placed && s.lo == o.lo && s.hi == o.hi
}

// meets reports whether s and o are in the same place, and the function they
// are both in, if there's one.
func (s spot) meets(o spot) (fn string, ok bool) {
	for _, f := range s.funcs {
		if slices.Contains(o.funcs, f) {
			return f, true
		}
	}
	return "", s.placed && o.placed && s.lo-o.hi <= near && o.lo-s.hi <= near
}

// Shares are the places t and o have both changed, one for each file, those
// in the same function first.
func (t *Tree) Shares(o *Tree) []Place {
	if !t.comparable(o) {
		return nil
	}
	var out []Place
	for _, file := range t.Files() {
		if len(o.files[file]) == 0 {
			continue
		}
		mine, theirs := t.spots(file), o.spots(file)
		if fn, ok := meet(without(mine, theirs), without(theirs, mine)); ok {
			out = append(out, Place{file, fn})
		}
	}
	slices.SortStableFunc(out, func(a, b Place) int {
		switch {
		case (a.Func == "") == (b.Func == ""):
			return 0
		case a.Func != "":
			return -1
		}
		return 1
	})
	return out
}

// Meets reports whether an edit of t's file at spans, lines of the file as it
// is in t, is in the same place as something o has changed, and the function
// if there's one. No spans is a file about to be made.
func (t *Tree) Meets(o *Tree, file string, spans []Span) (fn string, ok bool) {
	if !t.comparable(o) || len(o.files[file]) == 0 {
		return "", false
	}
	var edit []spot
	for _, s := range spans {
		e := spot{}
		if s.Func != "" {
			e.funcs = []string{s.Func}
		}
		first, last := carry(t.files[file], s.First, s.Last, true)
		e.lo, e.hi, e.placed = t.now(file, first, last)
		edit = append(edit, e)
	}
	if len(spans) == 0 {
		// Only a file main hasn't got is the same new file.
		theirs := o.files[file]
		return "", len(theirs) == 1 && theirs[0].Old == 0 && theirs[0].OldN == 0 && !theirs[0].Mains
	}
	return meet(edit, without(o.spots(file), t.spots(file)))
}

// without is the spots in list that aren't also in other.
func without(list, other []spot) []spot {
	return slices.DeleteFunc(slices.Clone(list), func(s spot) bool { return slices.ContainsFunc(other, s.same) })
}

// meet is the first place where one of a and one of b are the same, a shared
// function before lines near each other.
func meet(a, b []spot) (fn string, ok bool) {
	for _, s := range a {
		for _, o := range b {
			f, met := s.meets(o)
			if met && f != "" {
				return f, true
			}
			ok = ok || met
		}
	}
	return "", ok
}

// FuncTitle is what to call a function: its name without its receiver.
func FuncTitle(fn string) string { return fn[strings.LastIndex(fn, ".")+1:] }
