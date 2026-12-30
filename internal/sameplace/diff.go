// Package sameplace finds where two working trees of one repo have changed
// the same place: the same function, or lines near each other.
package sameplace

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// change is one hunk of a diff: OldN lines from Old became NewN lines from
// New. As git has it, with none on a side the line is the one before.
type change struct {
	Old, OldN, New, NewN int
	Funcs                []string // the Go functions it's in, or adds or takes out
	Sum                  uint64   // of the lines taken out and added
	Mains                bool     // main has made it too, so it's not the tree's own
}

// funcLine is a line that starts a Go function: its receiver's type, if it
// has one, and its name. This and hunkLine are made when they're first used, as
// this package is in every inout process and few of them look at a diff.
var funcLine = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^func\s+(?:\(\s*(?:[\pL\pN_]+\s+)?\*?([\pL\pN_]+)[^)]*\)\s*)?([\pL\pN_]+)`)
})

// funcName is the function that line starts, "Model.handleKey" for a method,
// or "" when it starts none.
func funcName(line string) string {
	m := funcLine().FindStringSubmatch(line)
	switch {
	case m == nil:
		return ""
	case m[1] != "":
		return m[1] + "." + m[2]
	}
	return m[2]
}

// indented reports whether line is inside something: it starts with a space.
func indented(line string) bool { return line[0] == ' ' || line[0] == '\t' }

var hunkLine = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)`)
})

// parseDiff is each file's changes in what git diff -U0 printed, in order.
func parseDiff(r io.Reader) (map[string][]change, error) {
	in := bufio.NewReaderSize(r, 64<<10)
	files := map[string][]change{}
	old, file := "", ""
	for {
		line, err := diffLine(in)
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			old, file = "", ""
		case strings.HasPrefix(line, "--- "):
			old = diffName(line[4:], "a/")
		case strings.HasPrefix(line, "+++ "):
			if file = diffName(line[4:], "b/"); file == "" {
				file = old // it was deleted
			}
		case strings.HasPrefix(line, "@@ "):
			c, err := parseHunk(line, in, strings.HasSuffix(file, ".go"))
			if err != nil {
				return nil, err
			}
			if file != "" {
				files[file] = append(files[file], c)
			}
		}
	}
}

// parseHunk is the hunk that head starts, whose lines are next in in.
func parseHunk(head string, in *bufio.Reader, goFile bool) (change, error) {
	m := hunkLine().FindStringSubmatch(head)
	if m == nil {
		return change{}, fmt.Errorf("not a hunk: %q", head)
	}
	count := func(s string) int { // git leaves out a count of one
		if s == "" {
			return 1
		}
		n, _ := strconv.Atoi(s)
		return n
	}
	c := change{OldN: count(m[2]), NewN: count(m[4])}
	c.Old, _ = strconv.Atoi(m[1])
	c.New, _ = strconv.Atoi(m[3])
	sum := fnv.New64a()
	first := "" // the first line that isn't blank
	for left := c.OldN + c.NewN; left > 0; {
		line, err := diffLine(in)
		if err != nil {
			return change{}, fmt.Errorf("a hunk cut short: %w", err)
		}
		if strings.HasPrefix(line, `\`) { // "\ No newline at end of file"
			continue
		}
		left--
		io.WriteString(sum, line+"\n")
		if !goFile || len(line) < 2 {
			continue
		}
		text := line[1:]
		if first == "" && strings.TrimSpace(text) != "" {
			first = text
		}
		if name := funcName(text); name != "" && !slices.Contains(c.Funcs, name) {
			c.Funcs = append(c.Funcs, name)
		}
	}
	c.Sum = sum.Sum64()
	// git names the last function that starts above the hunk, which it may
	// come after: only a line inside something is still in it.
	if name := funcName(m[5]); goFile && name != "" && first != "" && indented(first) && !slices.Contains(c.Funcs, name) {
		c.Funcs = append([]string{name}, c.Funcs...)
	}
	return c, nil
}

// diffLine is the next line of in without its end, cut to what in holds.
func diffLine(in *bufio.Reader) (string, error) {
	b, err := in.ReadSlice('\n')
	line := string(bytes.TrimSuffix(b, []byte("\n")))
	for errors.Is(err, bufio.ErrBufferFull) {
		_, err = in.ReadSlice('\n')
	}
	if errors.Is(err, io.EOF) && line != "" {
		err = nil
	}
	return line, err
}

// diffName is the file a --- or +++ line names, "" for /dev/null.
func diffName(s, prefix string) string {
	s = strings.TrimSuffix(s, "\t") // git ends a name with a space in it so
	if strings.HasPrefix(s, `"`) {
		if plain, err := strconv.Unquote(s); err == nil {
			s = plain
		}
	}
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}

// carry is where lines first to last of the old version of a file are in the
// new one, changes being what differs, or with back the other way round. A
// line that was changed is anywhere in what replaced it.
func carry(changes []change, first, last int, back bool) (int, int) {
	lo, _ := carryLine(changes, first, back)
	_, hi := carryLine(changes, last, back)
	return lo, max(lo, hi)
}

func carryLine(changes []change, line int, back bool) (lo, hi int) {
	shift := 0
	for _, c := range changes {
		from, n, to, m := c.Old, c.OldN, c.New, c.NewN
		if back {
			from, n, to, m = to, m, from, n
		}
		if n > 0 && line >= from && line < from+n {
			return to, to + max(m-1, 0)
		}
		if line <= from {
			break
		}
		shift += m - n
	}
	return line + shift, line + shift
}
