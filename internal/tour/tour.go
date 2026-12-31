// Package tour is a tour of a finished change: a few stops the session that
// made it wrote, each at a line of the code. It checks that each line is there,
// as it's written and each time it's read.
package tour

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
)

// Most is the most stops a tour has.
const Most = 6

// Around is how many lines of code come with a stop's, before it and after.
const Around = 60

const (
	maxFile  = 4 << 20 // the largest file that's read
	maxCells = 400     // of a line of code
)

// The most characters each part has. The session is asked for half as much, so
// one that runs over a little isn't sent back to write it again.
const maxTitle, maxWhy, maxCheck, maxCode = 120, 600, 400, 1000

// Stop is one place a tour stops at.
type Stop struct {
	Title string `json:"title"`
	Why   string `json:"why"`
	Check string `json:"check,omitempty"`
	File  string `json:"file"` // from the top of the checkout
	Line  int    `json:"line"`
	Code  string `json:"code"` // the line itself
	// Round stands for the two lines before it and the two after it when it was
	// written, to tell it from another with the same words. Checked fills it in.
	// It's sums, as those lines aren't checked for secrets.
	Round []string `json:"round,omitempty"`
	// Twice is that its words were in the file more than once. Of is how many of
	// those had the same lines round them too, and Nth which of them it was, from 0.
	Twice bool `json:"twice,omitempty"`
	Of    int  `json:"of,omitempty"`
	Nth   int  `json:"nth,omitempty"`
}

// State is how a stop's line is now.
type State string

const (
	Same    State = ""        // where it was
	Moved   State = "moved"   // at another number
	Changed State = "changed" // not in its file any more
	Unsure  State = "unsure"  // its words are there, and may be another line's
	Gone    State = "gone"    // its file can't be read
)

// View is a stop as it's shown: with where its line is now, and the code round it.
type View struct {
	Stop
	State State    `json:"state,omitempty"`
	Was   int      `json:"was,omitempty"`   // the number it had, when it has moved
	From  int      `json:"from,omitempty"`  // the number of the first of Lines
	Lines []string `json:"lines,omitempty"` // none unless Same or Moved
}

// Checked is stops as they're kept, each at the number its line really has in
// the checkout at root. An error says which stop is wrong, for the session that
// wrote it.
func Checked(root string, stops []Stop) ([]Stop, error) {
	if len(stops) == 0 || len(stops) > Most {
		return nil, fmt.Errorf("a tour has one to six stops, and this has %d", len(stops))
	}
	out := make([]Stop, len(stops))
	for i, s := range stops {
		n := i + 1
		for _, p := range []struct {
			name string
			text *string
			most int
			must bool
		}{{"title", &s.Title, maxTitle, true}, {"why", &s.Why, maxWhy, true}, {"check", &s.Check, maxCheck, false}, {"code", &s.Code, maxCode, true}, {"file", &s.File, maxCode, true}} {
			*p.text = strings.TrimSpace(ansi.Strip(*p.text))
			size := utf8.RuneCountInString(*p.text)
			if size == 0 && p.must {
				return nil, fmt.Errorf("stop %d has no %s", n, p.name)
			}
			if size > p.most {
				return nil, fmt.Errorf("stop %d's %s is %d characters: make it shorter", n, p.name, size)
			}
		}
		if telling(s.Code) < 3 {
			return nil, fmt.Errorf("stop %d's code is too little to find it by: give a line that says something", n)
		}
		file, err := inside(root, s.File)
		if err != nil {
			return nil, fmt.Errorf("stop %d: %w, %s", n, err, root)
		}
		s.File = file
		lines, err := read(root, file)
		if err != nil {
			return nil, fmt.Errorf("stop %d: %s can't be read in %s", n, file, root)
		}
		at := find(lines, s.Code)
		switch {
		case len(at) == 0:
			return nil, fmt.Errorf("stop %d: %s in %s hasn't that line. Give one whole line of it as it is now", n, file, root)
		case len(at) == 1:
			s.Line = at[0]
		case !slices.Contains(at, s.Line):
			return nil, fmt.Errorf("stop %d: %s has that line %d times, and not at %d. Give the number of the one you mean", n, file, len(at), s.Line)
		}
		s.Round, _ = round(lines, s.Line)
		alike := alikeOf(lines, at, s.Round)
		s.Twice, s.Of, s.Nth = len(at) > 1, len(alike), slices.Index(alike, s.Line)
		out[i] = s
	}
	return out, nil
}

// Look is stops with the code as it is now.
func Look(root string, stops []Stop) []View {
	out := make([]View, len(stops))
	for i, s := range stops {
		v := View{Stop: s}
		lines, err := read(root, s.File)
		at := now(lines, s)
		switch {
		case err != nil:
			v.State = Gone
		case at == 0 && len(find(lines, s.Code)) > 0:
			v.State = Unsure
		case at == 0:
			v.State = Changed
		default:
			if at != s.Line {
				v.State, v.Was, v.Line = Moved, s.Line, at
			}
			first := max(at-Around, 1)
			v.From = first
			for _, l := range lines[first-1 : min(at+Around, len(lines))] {
				v.Lines = append(v.Lines, shown(l))
			}
		}
		out[i] = v
	}
	return out
}

// inside is file from root, or that it's outside.
func inside(root, file string) (string, error) {
	in := file
	if filepath.IsAbs(file) {
		// root has its links followed, and file may not.
		if real, err := filepath.EvalSymlinks(filepath.Dir(file)); err == nil {
			file = filepath.Join(real, filepath.Base(file))
		}
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return "", fmt.Errorf("%s is outside the checkout this tour is of", in)
		}
		file = rel
	}
	if file = filepath.Clean(file); !filepath.IsLocal(file) {
		return "", fmt.Errorf("%s is outside the checkout this tour is of", in)
	}
	return file, nil
}

// read is the lines of file in root. It follows no link out of root.
func read(root, file string) ([]string, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Stat(file) // first, as opening a pipe would wait
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return nil, errors.New("not a file to read")
	}
	f, err := dir.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile))
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), nil
}

// now is the number s's line has in lines, 0 when it isn't there any more, or
// when it can't be told from another with the same words.
func now(lines []string, s Stop) int {
	at := find(lines, s.Code)
	if len(at) == 1 && !s.Twice {
		// It needs only one side as it was, as an edit may touch the other.
		is, tells := round(lines, at[0])
		if at[0] == s.Line || len(s.Round) == 2 && (tells[0] && is[0] == s.Round[0] || tells[1] && is[1] == s.Round[1]) {
			return at[0]
		}
		return 0
	}
	if alike := alikeOf(lines, at, s.Round); len(alike) > 0 && len(alike) == s.Of {
		return alike[s.Nth]
	}
	return 0
}

// alikeOf is those of the lines at that have sums round them.
func alikeOf(lines []string, at []int, sums []string) []int {
	var out []int
	for _, n := range at {
		if is, _ := round(lines, n); slices.Equal(is, sums) {
			out = append(out, n)
		}
	}
	return out
}

// find is the numbers of the lines that are code, whatever their spacing.
func find(lines []string, code string) []int {
	code = spaced(code)
	var at []int
	for i, l := range lines {
		if spaced(l) == code {
			at = append(at, i+1)
		}
	}
	return at
}

// round is a sum of the two lines before line n and one of the two after it,
// and whether each pair says enough to know a place by.
func round(lines []string, n int) (sums []string, tells [2]bool) {
	for side, first := range []int{n - 3, n} {
		var pair [2]string
		for i := range pair {
			if at := first + i; at >= 0 && at < len(lines) {
				pair[i] = spaced(lines[at])
			}
		}
		text := strings.Join(pair[:], "\n")
		sum := sha256.Sum256([]byte(text))
		sums = append(sums, hex.EncodeToString(sum[:8]))
		tells[side] = telling(text) >= 3 || side == 0 && n == 1 || side == 1 && n == len(lines) // the file's own ends do
	}
	return sums, tells
}

func spaced(s string) string { return strings.Join(strings.Fields(s), " ") }

// telling is how many letters and digits s has.
func telling(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

// shown is a line of code safe to draw.
func shown(l string) string {
	l = ansi.Strip(strings.ReplaceAll(strings.TrimRight(l, "\r"), "\t", "    "))
	l = strings.Map(func(r rune) rune {
		if claude.Unsafe(r) { // one that turns text round, too
			return -1
		}
		return r
	}, l)
	return ansi.Truncate(l, maxCells, "…")
}
