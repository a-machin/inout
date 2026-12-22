package repo

import (
	"bytes"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/improve"
)

// This file is about changes that touch ones answered before. Git makes edits
// within a few lines of each other one change, so when the session edits near
// a change the user has answered, the two come back as one with no answer.
// What was answered is known by the lines it is on in the file as the run
// found it, which stay the same for the whole run.

// parts are the edits in a change, without the lines around them.
func (h Hunk) parts() []improve.Part {
	if h.kind != someLines {
		return nil
	}
	var out []improve.Part
	var texts [][]byte // each part's Text, which can be a million lines
	add := func(p improve.Part) { out, texts = append(out, p), append(texts, nil) }
	from, _ := h.was()
	at := max(from, 1) // the next line of the file as it was
	open := false
	last := byte(' ')
	_, body, _ := bytes.Cut(h.raw, []byte("\n"))
	for _, line := range splitLines(body) {
		switch line[0] {
		case ' ':
			at, open = at+1, false
		case '-':
			if !open {
				add(improve.Part{From: at})
				open = true
			}
			out[len(out)-1].Count++
			at++
		case '+':
			if !open {
				add(improve.Part{From: at - 1})
				open = true
			}
			texts[len(texts)-1] = append(texts[len(texts)-1], line[1:]...)
		case '\\':
			if last == '+' {
				texts[len(texts)-1] = bytes.TrimSuffix(texts[len(texts)-1], []byte("\n"))
			}
		}
		last = line[0]
	}
	for i, text := range texts {
		out[i].Text = string(text)
	}
	return out
}

// touches is whether a and b are on the same lines. Lines added next to a
// line that changes touch it, as git can't tell those apart.
func touches(a, b improve.Part) bool {
	switch {
	case a.Count == 0 && b.Count == 0:
		return a.From == b.From
	case a.Count == 0:
		return b.From-1 <= a.From && a.From < b.From+b.Count
	case b.Count == 0:
		return touches(b, a)
	}
	return a.From < b.From+b.Count && b.From < a.From+a.Count
}

func anyTouches(list []improve.Part, p improve.Part) bool {
	return slices.ContainsFunc(list, func(q improve.Part) bool { return touches(q, p) })
}

// holds is whether p does what an accepted part a did, and maybe more.
func holds(p, a improve.Part) bool {
	if !touches(a, p) || a.Count > 0 && (a.From < p.From || a.From+a.Count > p.From+p.Count) {
		return false
	}
	left := splitLines([]byte(a.Text))
	for _, line := range splitLines([]byte(p.Text)) {
		if len(left) > 0 && strings.TrimSuffix(left[0], "\n") == strings.TrimSuffix(line, "\n") {
			left = left[1:]
		}
	}
	return len(left) == 0
}

// acceptedIn is the parts accepted before that are in the change h. ok is
// false when one is on h's lines and h doesn't have it: the session has
// rewritten it or taken it back, and the diff doesn't show that it would go
// from the user's file.
func (f DiffFile) acceptedIn(h Hunk) (in []improve.Part, ok bool) {
	from, count := h.was()
	parts := h.parts()
	for _, a := range f.accepted {
		if slices.ContainsFunc(parts, func(p improve.Part) bool { return holds(p, a) }) {
			in = append(in, a)
			continue
		}
		// Lines added at either end of what h covers are outside it.
		inside := a.Count == 0 && from <= a.From && a.From < from+count-1
		if inside || a.Count > 0 && touches(a, improve.Part{From: from, Count: count}) || anyTouches(parts, a) {
			return nil, false
		}
	}
	return in, true
}

// withParts is lines, the first of which is line from of the file as it was,
// with parts done to them.
func withParts(lines []string, from int, parts []improve.Part) []string {
	var out []string
	from = max(from, 1)
	for at := from; ; {
		for _, p := range parts {
			if p.Count == 0 && p.From == at-1 {
				out = append(out, splitLines([]byte(p.Text))...)
			}
		}
		if at >= from+len(lines) {
			return out
		}
		i := slices.IndexFunc(parts, func(p improve.Part) bool { return p.Count > 0 && p.From == at })
		if i < 0 {
			out = append(out, lines[at-from])
			at++
			continue
		}
		out = append(out, splitLines([]byte(parts[i].Text))...)
		at += parts[i].Count
	}
}

// placeOver is place for lines the parts in have been done to already. The
// caller checks that the lines there are the ones it expects.
func placeOver(from, count int, since []span, in []improve.Part) (at int, ok bool) {
	if count == 0 {
		return 0, true
	}
	atTop := slices.ContainsFunc(in, func(p improve.Part) bool { return p.Count == 0 && p.From == from-1 })
	at = from - 1
	for _, s := range since {
		first, last := s.from, s.from+s.count-1
		if s.count == 0 {
			first, last = s.from+1, s.from
		}
		switch {
		case atTop && s.count == 0 && s.from == from-1:
		case last < from:
			at += s.after - s.count
		case first < from || last >= from+count && first < from+count:
			return 0, false
		}
	}
	return at, true
}

// judgeParts goes over the changes with no answer for the lines answered in
// verdicts, whose own changes the branch no longer proposes. A rejection with
// no lines (of a binary or empty file, or of permissions) covers the whole
// file, and so does a change with none: either may bring back what was rejected.
func (d *Diff) judgeParts(verdicts []improve.Verdict) {
	for i := range d.Files {
		f := &d.Files[i]
		var rejected []improve.Part
		some, whole := false, false // rejections: any, and any with no lines
		for _, v := range verdicts {
			switch {
			case v.Path != f.Path || d.verdictOn(v) != nil:
			case v.Verdict == improve.Accepted:
				f.accepted = append(f.accepted, v.Parts...)
			case v.Verdict == improve.Rejected:
				rejected = append(rejected, v.Parts...)
				some, whole = true, whole || len(v.Parts) == 0
			}
		}
		for j := range f.Hunks {
			h := &f.Hunks[j]
			parts := h.parts()
			if h.Verdict != "" {
				continue
			}
			if whole || some && h.kind == allContent {
				h.RejectedBefore = true
				continue
			}
			if len(parts) == 0 {
				continue
			}
			if !slices.ContainsFunc(parts, func(p improve.Part) bool { return !slices.Contains(f.accepted, p) }) {
				h.Verdict = improve.Accepted // all of it is in the file
				continue
			}
			h.RejectedBefore = slices.ContainsFunc(parts, func(p improve.Part) bool { return anyTouches(rejected, p) })
		}
	}
}

// answeredSince is v without the parts that are in a change accepted since,
// and whether anything is left of it.
func (d *Diff) answeredSince(v improve.Verdict) (improve.Verdict, bool) {
	if len(v.Parts) == 0 {
		return v, true
	}
	var now []improve.Part
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			if f.Path == v.Path && h.Verdict == improve.Accepted {
				now = append(now, h.parts()...)
			}
		}
	}
	v.Parts = slices.DeleteFunc(slices.Clone(v.Parts), func(p improve.Part) bool { return anyTouches(now, p) })
	return v, len(v.Parts) > 0
}
