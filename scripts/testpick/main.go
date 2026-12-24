// Command testpick says how many tests a narrowed run of scripts/test picked in
// each package, on stderr. It's given that run's arguments, and reads the
// tests' names from their files, so it builds nothing. A low number gives away
// a pattern that means less than it looks to.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// few is how many packages are all listed. With more, as in ./..., it's only
// those with a test picked.
const few = 10

func main() {
	a := parseArgs(os.Args[1:])
	if !a.narrowed {
		return
	}
	// -e: a package that can't be read is go test's to complain about.
	list := []string{"list", "-e", "-tags", a.tags, "-f",
		`{{.ImportPath}}{{$d := .Dir}}{{range .TestGoFiles}}{{"\t"}}{{$d}}/{{.}}{{end}}{{range .XTestGoFiles}}{{"\t"}}{{$d}}/{{.}}{{end}}`}
	out, err := exec.Command("go", append(append(list, "--"), a.packages...)...).Output()
	if err != nil {
		return
	}
	some := false
	lines := slices.Collect(strings.Lines(string(out)))
	for _, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		names, err := testsIn(parts[1:])
		if err != nil {
			continue
		}
		n, err := picks(names, a.run, a.skip)
		if err != nil {
			return
		}
		some = some || n > 0
		if n > 0 || len(names) > 0 && len(lines) <= few {
			fmt.Fprintf(os.Stderr, "picked %d of %d tests in %s\n", n, len(names), parts[0])
		}
	}
	if !some && len(lines) > few {
		fmt.Fprintln(os.Stderr, "picked no tests")
	}
}

// asked is what of a go test command line says which tests run.
type asked struct {
	run, skip, tags string
	narrowed        bool
	packages        []string
}

// alone are go test's flags that take no value after them.
var alone = strings.Fields(`a artifacts asan benchmem c cover failfast fullpath i json linkshared
	modcacherw msan n race short trimpath v work x`)

func parseArgs(args []string) (a asked) {
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			a.packages = append(a.packages, args[i])
			continue
		}
		name, value, given := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		name = strings.TrimPrefix(name, "test.")
		if name == "args" {
			break
		}
		if !given && !slices.Contains(alone, name) && i+1 < len(args) {
			i++
			value = args[i]
		}
		switch name {
		case "run":
			a.run, a.narrowed = value, true
		case "skip":
			a.skip, a.narrowed = value, true
		case "tags":
			a.tags = value
		}
	}
	return a
}

var testFunc = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)(?:[^\p{Ll}(]\w*)?)\(\w+ \*testing\.[TF]\)`)

// testsIn is the names of the tests in files, fuzz tests included, as -run
// picks those too.
func testsIn(files []string) ([]string, error) {
	var names []string
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for _, m := range testFunc.FindAllSubmatch(b, -1) {
			names = append(names, string(m[1]))
		}
	}
	return names, nil
}

// picks is how many of the tests called names go test runs. A test counts when
// only some of its subtests do.
func picks(names []string, run, skip string) (int, error) {
	runs, err := split(run)
	if err != nil {
		return 0, err
	}
	skips, err := split(skip)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, name := range names {
		in := slices.ContainsFunc(runs, func(p part) bool { return p.test.MatchString(name) })
		out := skip != "" && slices.ContainsFunc(skips, func(p part) bool { return !p.subtests && p.test.MatchString(name) })
		if in && !out {
			n++
		}
	}
	return n, nil
}

// part is one of the patterns a | separates.
type part struct {
	test     *regexp.Regexp // for the test's own name
	subtests bool           // there's more, for its subtests
}

// split takes a pattern apart as the testing package does: at each | and /
// that isn't in brackets, before any of it is read as a regular expression.
func split(pattern string) ([]part, error) {
	var parts []part
	var bad error
	square, round, start, first := 0, 0, 0, -1
	end := func(at int) {
		p := part{subtests: first >= 0}
		if first < 0 {
			first = at
		}
		re, err := regexp.Compile(pattern[start:first])
		if err != nil {
			bad = err
		}
		p.test = re
		parts = append(parts, p)
		start, first = at+1, -1
	}
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == '\\':
			i++
		case c == '[':
			square++
		case c == ']':
			square = max(square-1, 0)
		case square > 0:
		case c == '(':
			round++
		case c == ')':
			round--
		case round != 0:
		case c == '/' && first < 0:
			first = i
		case c == '|':
			end(i)
		}
	}
	end(len(pattern))
	return parts, bad
}
