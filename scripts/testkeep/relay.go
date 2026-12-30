package main

import (
	"encoding/json"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// event is a line of go test -json.
type event struct {
	Action, Package, Test, Output string
}

// relay turns go test -json back into what go test prints, and takes the
// results from it.
type relay struct {
	out, errOut io.Writer
	verbose     bool
	going       map[string]*pkg
	results     map[string]result // by package, for those that have ended
	// ended is whether each package that ran passed, and
	// broke those that failed with tests not run: it didn't build, or stopped.
	ended, broke map[string]bool
	// failed, unless nil, is told of each test as it fails, and of each package
	// that broke, with "" for the test.
	failed func(pkg, test string)
}

// pkg is a package whose tests are running.
type pkg struct {
	lines  []printed
	tests  map[string]string // each test and subtest: "run", then how it ended
	cached bool
	hung   bool // go stopped it for taking too long
}

type printed struct{ test, text string }

func newRelay(out, errOut io.Writer, verbose bool) *relay {
	return &relay{out: out, errOut: errOut, verbose: verbose, going: map[string]*pkg{}, results: map[string]result{}, ended: map[string]bool{}, broke: map[string]bool{}}
}

func (r *relay) line(line []byte) {
	var e event
	if line[0] != '{' || json.Unmarshal(line, &e) != nil || e.Action == "" {
		r.out.Write(line) // go's own, or not go's at all
		return
	}
	if e.Action == "build-output" {
		io.WriteString(r.errOut, e.Output)
		return
	}
	if e.Package == "" {
		return
	}
	p := r.going[e.Package]
	if p == nil {
		p = &pkg{tests: map[string]string{}}
		r.going[e.Package] = p
	}
	switch e.Action {
	case "output":
		if e.Test == "" && strings.HasPrefix(e.Output, "ok  \t") && strings.Contains(e.Output, "\t(cached)") {
			p.cached = true
		}
		p.hung = p.hung || strings.HasPrefix(e.Output, "panic: test timed out")
		if r.verbose {
			io.WriteString(r.out, e.Output)
			return
		}
		p.lines = append(p.lines, printed{e.Test, e.Output})
	case "run":
		if p.tests[e.Test] != "fail" { // with -count, once is enough
			p.tests[e.Test] = "run"
		}
	case "pass", "fail", "skip":
		if e.Test != "" {
			if p.tests[e.Test] != "fail" {
				p.tests[e.Test] = e.Action
				if e.Action == "fail" && r.failed != nil && !strings.Contains(e.Test, "/") {
					r.failed(e.Package, e.Test)
				}
			}
			return
		}
		r.print(p, e.Action == "fail")
		res := p.result(e.Action == "fail")
		if !p.cached && !res.empty() {
			r.results[e.Package] = res
		}
		if e.Action != "skip" && !p.cached { // go's answer may be from before it broke
			r.ended[e.Package] = e.Action == "pass"
		}
		if e.Action == "fail" && (len(res.Fail) == 0 || p.hung || p.unfinished()) {
			r.broke[e.Package] = true
			if r.failed != nil {
				r.failed(e.Package, "")
			}
		}
		delete(r.going, e.Package)
	}
}

// end prints what there is of packages that never ended, as when go was stopped.
func (r *relay) end() {
	for _, name := range slices.Sorted(maps.Keys(r.going)) {
		p := r.going[name]
		r.print(p, true)
		// What was going isn't known, and what had ended is.
		if res := p.result(false); !res.empty() {
			r.results[name] = res
		}
		r.broke[name] = true
	}
	clear(r.going)
}

// logged is a line of t.Log, or more of one.
var logged = regexp.MustCompile(`^( {4})+\S+\.go:\d+: |^ {8}`)

// print is what go test prints of a package without -v. Of one that failed,
// that's all but what the tests that passed logged. What they printed stays, as
// a panic or a race can be put down to a test that has passed.
func (r *relay) print(p *pkg, failed bool) {
	var b strings.Builder
	for _, l := range p.lines {
		switch {
		case !failed:
			if l.test != "" || !verdict(l.text) {
				continue
			}
		case l.test != "" && framing(l.text):
			continue
		case (p.tests[l.test] == "pass" || p.tests[l.test] == "skip") && (ending(l.text) || logged.MatchString(l.text)):
			continue
		}
		b.WriteString(l.text)
	}
	io.WriteString(r.out, b.String())
}

// verdict reports whether go test prints this of a package that passed.
func verdict(line string) bool {
	return strings.HasPrefix(line, "ok  \t") || strings.HasPrefix(line, "?   \t") || strings.HasPrefix(line, "\t") ||
		strings.HasPrefix(line, "testing: warning")
}

// framing reports whether only -v prints this line.
func framing(line string) bool {
	for _, start := range []string{"=== RUN ", "=== PAUSE ", "=== CONT ", "=== NAME "} {
		if strings.HasPrefix(line, start) {
			return true
		}
	}
	return false
}

// ending reports whether line is how a test that didn't fail ended.
func ending(line string) bool {
	line = strings.TrimLeft(line, " ")
	return strings.HasPrefix(line, "--- PASS: ") || strings.HasPrefix(line, "--- SKIP: ")
}

// result is the package's tests by how they ended. The one test still going
// when a package failed is what failed, if it hung or no other did: else it was
// only waiting. With several it can't be told which.
func (p *pkg) result(failed bool) result {
	var res result
	var stopped []string
	for _, name := range slices.Sorted(maps.Keys(p.tests)) {
		if strings.Contains(name, "/") {
			continue
		}
		switch p.tests[name] {
		case "pass":
			res.Pass = append(res.Pass, name)
		case "fail":
			res.fail(name, p.parts(name))
		case "run":
			stopped = append(stopped, name)
		}
	}
	if failed && len(stopped) == 1 && (p.hung || len(res.Fail) == 0) {
		res.fail(stopped[0], p.parts(stopped[0]))
	}
	return res
}

// unfinished is whether a test was still going when the package ended.
func (p *pkg) unfinished() bool {
	for _, how := range p.tests {
		if how == "run" {
			return true
		}
	}
	return false
}

// parts is the subtests of test that failed, without those that only failed
// because one inside them did.
func (p *pkg) parts(test string) []string {
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(p.tests)) {
		sub, ok := strings.CutPrefix(name, test+"/")
		if !ok || p.tests[name] != "fail" {
			continue
		}
		inner := false
		for other, how := range p.tests {
			inner = inner || how == "fail" && strings.HasPrefix(other, name+"/")
		}
		if !inner {
			parts = append(parts, sub)
		}
	}
	return parts
}
