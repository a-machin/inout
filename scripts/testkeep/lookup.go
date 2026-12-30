package main

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	lastRuns = 30 // of other sessions, that are counted
	toldOf   = 10 // failing tests that are looked up
)

// tally is how a test did over some runs.
type tally struct {
	ran, failed int
	elsewhere   int   // times it failed in other parts than those that failed now
	last        int64 // when the newest was, in unix seconds
}

func (t *tally) add(r record, how outcome) {
	t.ran++
	t.last = max(t.last, r.At)
	switch how {
	case failed:
		t.failed++
	case failedElsewhere:
		t.elsewhere++
	}
}

type outcome int

const (
	notRun outcome = iota
	passed
	failed
	failedElsewhere // in another part of it
)

// how is how f's test did in r: failed when all that failed now failed then.
func (f failure) how(r record) outcome {
	p := r.Packages[f.pkg]
	parts, ok := p.Fail[f.test]
	switch {
	case !ok && slices.Contains(p.Pass, f.test):
		return passed
	case !ok:
		return notRun
	case len(f.parts) == 0 && len(parts) > 0:
		return failedElsewhere
	}
	for _, part := range f.parts {
		if !slices.Contains(parts, part) {
			return failedElsewhere
		}
	}
	return failed
}

// finding is what's known of a test that failed.
type finding struct {
	failure
	now      bool // this run was of the commit the branch started from, so there's nothing to compare
	base     tally
	from     start // what they're compared with
	baseAway int   // how many commits before that one base's runs were
	others   tally
	sessions int // that others failed in
	own      tally
	both     bool     // it has passed and failed on one commit
	flags    []string // that this run and all of those had
}

// lookUp is what runs, newest first, know of the failures of this run. Only
// those with its flags count: a race isn't seen without -race, so a pass without
// it says nothing.
func lookUp(runs []record, this record, failures []failure, b start) []finding {
	runs = slices.DeleteFunc(slices.Clone(runs), func(r record) bool { return r.Flags == nil || !slices.Equal(r.Flags, this.Flags) })
	var out []finding
	for _, f := range failures {
		out = append(out, f.lookUp(runs, this, b))
	}
	return out
}

func (f failure) lookUp(runs []record, this record, b start) finding {
	found := finding{failure: f, from: b, flags: this.Flags, now: this.Clean && this.Commit == b.commit}
	near := map[int]*tally{}
	passes, fails := map[string]bool{}, map[string]bool{}
	if this.Clean {
		fails[this.Commit] = true
	}
	in := map[string]bool{}
	for _, r := range runs {
		how := f.how(r)
		if how == notRun {
			continue
		}
		if r.Clean {
			passes[r.Commit] = passes[r.Commit] || how == passed
			fails[r.Commit] = fails[r.Commit] || how == failed
			if n, ok := b.away[r.Commit]; ok {
				if near[n] == nil {
					near[n] = &tally{}
				}
				near[n].add(r, how)
			}
		}
		switch {
		case r.Session == this.Session:
			if !r.Clean || r.Commit != b.commit { // those are said above
				found.own.add(r, how)
			}
		case found.others.ran < lastRuns:
			found.others.add(r, how)
			if how == failed {
				in[r.Session] = true
			}
		}
	}
	found.sessions = len(in)
	for c := range fails {
		found.both = found.both || fails[c] && passes[c]
	}
	first := true
	for n, t := range near {
		if first || n < found.baseAway {
			found.base, found.baseAway, first = *t, n, false
		}
	}
	return found
}

// failsToo reports whether it's known to fail without the change: each time, on
// the very commit.
func (f finding) failsToo() bool {
	return !f.now && !f.from.mixed && f.base.ran > 0 && f.base.failed == f.base.ran && f.baseAway == 0
}

// sometimes reports whether it fails now and then.
func (f finding) sometimes() bool {
	return f.both || f.others.failed > 0 && f.others.failed < f.others.ran
}

// words is what the session reads after its failures. canRun is that -base can
// run these tests.
func words(found []finding, b start, module string, canRun bool, now time.Time) string {
	var s strings.Builder
	s.WriteString("\nWhat earlier runs say about these failures. It goes by the test's name, so the cause can differ, and a failure is still a failure.\n")
	for i, f := range found {
		if i == toldOf {
			fmt.Fprintf(&s, "  %s more failed, not looked up here.\n", count(len(found)-i, "test"))
			break
		}
		at := f.pkg
		if rest, ok := strings.CutPrefix(f.pkg, module); ok && module != "" && (rest == "" || rest[0] == '/') {
			at = "." + rest
		}
		fmt.Fprintf(&s, "  %s (%s)\n    Without your change: %s\n    Other sessions: %s\n", f.test, at, f.without(b, at, canRun, now), f.elsewhere())
		if f.own.ran > 0 {
			fmt.Fprintf(&s, "    This session before now: failed in %d of %s.\n", f.own.failed, count(f.own.ran, "run")+with(f.flags))
		}
	}
	return s.String()
}

func (f finding) without(b start, at string, canRun bool, now time.Time) string {
	if f.now {
		return "can't be told: this run is of " + b.where(0) + ", with nothing uncommitted. If your change is already in there, it counts too."
	}
	t := f.base
	find := ""
	if canRun {
		find = " To find out: scripts/test -base " + at + " -run '^" + regexp.QuoteMeta(f.test) + "$'"
		if len(f.flags) > 0 {
			find += " " + shown(f.flags)
		}
	}
	if t.ran == 0 {
		if b.commit == "" {
			return "not known, as the commit this branch started from wasn't found."
		}
		return "not known, as nobody has run it" + with(f.flags) + " on " + b.where(0) + "." + find
	}
	on := fmt.Sprintf("%s on %s, most recently %s", count(t.ran, "run")+with(f.flags), b.where(f.baseAway), ago(now.Sub(time.Unix(t.last, 0))))
	switch {
	case t.failed > 0 && f.from.mixed:
		return fmt.Sprintf("not known. It failed, %d of %s, but some of this branch's earlier work, or of one it was cut from, is in there, so it may be yours.", t.failed, on)
	case t.failed == t.ran:
		return fmt.Sprintf("it failed too, %d of %s.", t.failed, on)
	case t.failed > 0:
		return fmt.Sprintf("it failed sometimes, %d of %s.", t.failed, on)
	case f.baseAway > 0:
		return fmt.Sprintf("not known. It passed, %d of %s, and something since may have broken it.%s", t.ran-t.elsewhere, on, find)
	case b.others:
		return fmt.Sprintf("not known. It passed, %d of %s, so what broke it is your change or something this branch has merged.", t.ran-t.elsewhere, on)
	case t.elsewhere > 0:
		return fmt.Sprintf("another part of it failed, not this one, in %d of %s. Look at your change first.", t.elsewhere, on)
	}
	return fmt.Sprintf("passed, %d of %s. Look at your change first.", t.ran, on)
}

func (f finding) elsewhere() string {
	t, s := f.others, ""
	switch {
	case t.ran == 0:
		s = "none has run it" + with(f.flags) + " lately."
	case t.failed == 0:
		s = fmt.Sprintf("failed in 0 of their last %s.", count(t.ran, "run")+with(f.flags))
	default:
		s = fmt.Sprintf("failed in %d of their last %s, in %s.", t.failed, count(t.ran, "run")+with(f.flags), count(f.sessions, "session"))
	}
	if f.both {
		s += " It has both passed and failed on the same commit."
	}
	return s
}

// with is " with -race", "" for no flags.
func with(flags []string) string {
	if len(flags) == 0 {
		return ""
	}
	return " with " + shown(flags)
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return count(int(d/time.Minute), "minute") + " ago"
	case d < 48*time.Hour:
		return count(int(d/time.Hour), "hour") + " ago"
	}
	return count(int(d/(24*time.Hour)), "day") + " ago"
}

// baseWords is what a run on b's commit ends with.
func baseWords(this record, code int, b start) string {
	pass, fail := 0, 0
	for _, p := range this.Packages {
		pass, fail = pass+len(p.Pass), fail+len(p.Fail)
	}
	on := "\nOn " + b.where(0) + b.without() + with(this.Flags) + ": "
	switch {
	case pass+fail > 0:
		s := fmt.Sprintf("%s%d failed, %d passed.\n", on, fail, pass)
		if pass > 0 && b.others {
			s += "This branch has merged others' work that isn't in there, so what passed may have been broken by that.\n"
		}
		return s
	case code != 0:
		return on + "it didn't get as far as a test.\n"
	}
	return on + "no test ran. It may be one that isn't there yet.\n"
}

// summary is the failures of a run of scripts/test in numbers, for InOut.
type summary struct {
	Tests     int
	One       string // the last test's name
	Too       int    // fail without the change
	Before    int    // have failed without it, not always or not lately
	Not       int    // pass without it
	Sometimes int
	Broke     bool // go test failed without a test that did
	// Ran is how many tests ran, Tree what they ran on, and Changed that the
	// files changed meanwhile.
	Ran     int
	Tree    string
	Changed bool
}

func (s *summary) add(found []finding, failed bool) {
	s.Broke = s.Broke || failed && len(found) == 0
	for _, f := range found {
		s.Tests++
		s.One = f.test
		switch {
		case f.now, f.from.mixed && f.base.failed > 0: // it isn't known
		case f.failsToo():
			s.Too++
		case f.base.failed > 0:
			s.Before++
		case f.base.ran > 0 && f.baseAway == 0 && !f.from.others: // otherwise it may not be the change
			s.Not++
		}
		if f.sometimes() {
			s.Sometimes++
		}
	}
}

// line is what a finished session's block says, "" when nothing failed.
func (s summary) line() string {
	var out string
	switch {
	case s.Tests == 0 && s.Broke:
		return "the run failed before any test did"
	case s.Tests == 0:
		return ""
	case s.Tests == 1:
		out = s.One + " failed, and "
		switch {
		case s.Too > 0:
			out += "fails without its change too"
		case s.Before > 0:
			out += "has failed without its change before"
		case s.Not > 0:
			out += "passes without its change"
		default:
			out += "it isn't known whether it does without its change"
		}
		if s.Sometimes > 0 {
			out += ". It fails now and then"
		}
		return out
	}
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{{s.Too, "without its change too"}, {s.Before, "before without its change"}, {s.Not, "only with its change"}, {s.Tests - s.Too - s.Before - s.Not, "not known"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.what))
		}
	}
	out = fmt.Sprintf("%d tests failed: %s", s.Tests, strings.Join(parts, ", "))
	if s.Sometimes > 0 {
		out += fmt.Sprintf(". %d of them now and then", s.Sometimes)
	}
	return out
}

// tellWait is all the time InOut is given to take the line.
const tellWait = 2 * time.Second

// tell gives InOut what a run in tab did. One from before it took any answers
// with an error, and that's all right.
func tell(socket, tab string, args map[string]any) {
	if socket == "" || tab == "" {
		return
	}
	conn, err := net.DialTimeout("unix", socket, tellWait)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(tellWait))
	if json.NewEncoder(conn).Encode(map[string]any{"type": "call", "op": "tests", "caller": tab, "args": args}) != nil {
		return
	}
	conn.Read(make([]byte, 1)) // the server drops a call whose caller has gone
}
