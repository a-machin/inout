// Package goes is a set of sessions on one job, each going about it
// differently: what a set may be, what its sessions are told, and what a card
// shows of a reply. The server starts them and the window shows them.
package goes

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Least and Most are how many goes a set may have.
const (
	Least = 2
	Most  = 4

	maxName = 40
	maxWay  = 200
	maxJob  = 8000
)

// Stock is the ways the user's own form starts with.
var Stock = []string{
	"The smallest change that does it",
	"The cleanest design, though it may touch more",
	"The boldest version you'd stand behind",
}

// Sizes an agent can say the job is.
const (
	Small = "small"
	Large = "large"
)

// Ask is a set somebody wants started. Size and Direction are only an agent's:
// why it's worth several sessions.
type Ask struct {
	Name      string   `json:"name"`
	Job       string   `json:"job"`
	Ways      []string `json:"ways"`
	Size      string   `json:"size,omitempty"`
	Direction string   `json:"direction,omitempty"`
}

// oneLine is s on one line, without control or invisible characters.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// Tidy is a with its words on one line each and the empty ways left out, or
// why it can't be a set.
func (a Ask) Tidy() (Ask, error) {
	a.Name, a.Job, a.Direction = oneLine(a.Name), strings.TrimSpace(Plain(a.Job)), oneLine(a.Direction)
	var ways []string
	for _, w := range a.Ways {
		if w = oneLine(w); w != "" {
			ways = append(ways, w)
		}
	}
	a.Ways = ways
	switch {
	case a.Name == "":
		return a, errors.New("it needs a short name")
	case len([]rune(a.Name)) > maxName:
		return a, fmt.Errorf("the name is longer than %d characters", maxName)
	case Slug(a.Name) == "":
		return a, errors.New("the name needs a letter or a number in it, for the branches")
	case a.Job == "":
		return a, errors.New("it needs the job")
	case len(a.Job) > maxJob:
		return a, fmt.Errorf("the job is longer than %d characters: put the detail in a file and name it", maxJob)
	case len(ways) < Least:
		return a, fmt.Errorf("it needs at least %d ways to go about it", Least)
	case len(ways) > Most:
		return a, fmt.Errorf("it can have at most %d ways to go about it", Most)
	}
	for i, w := range ways {
		if len([]rune(w)) > maxWay {
			return a, fmt.Errorf("way %d is longer than %d characters", i+1, maxWay)
		}
		for j := range i {
			if strings.EqualFold(w, ways[j]) {
				return a, fmt.Errorf("ways %d and %d are the same", j+1, i+1)
			}
		}
	}
	return a, nil
}

// WorthIt is why an agent may not ask for a: it has to say that one go is
// small, or give the user's own words on where a larger job should go.
func (a Ask) WorthIt() error {
	switch {
	case a.Size == Small:
		return nil
	case a.Size == Large && a.Direction != "":
		return nil
	case a.Size == Large:
		return errors.New("a large job needs --direction with what the user said about where it should go: if they haven't said, ask them that first, as several goes at it cost several times as much")
	}
	return errors.New("say how big one go is with --size small or --size large")
}

// Slug is name as part of a branch: lower case letters, numbers and dashes.
func Slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// Branch is the branch go n of the set called name works on.
func Branch(name string, n int) string { return Slug(name) + "-go-" + strconv.Itoa(n) }

// TabName is what go n's session is called.
func TabName(name, way string, n int) string {
	const most = 32
	if r := []rune(way); len(r) > most {
		way = string(r[:most-1])
		if i := strings.LastIndexByte(way, ' '); i > most/2 {
			way = way[:i] // at a word's end
		}
		way = strings.TrimSpace(way) + "…"
	}
	return name + " " + strconv.Itoa(n) + " · " + way
}

// Prompt is what go n, counted from 1, of a is told first, working in dir on
// branch.
func Prompt(a Ask, n int, dir, branch string) string {
	var others []string
	for i, w := range a.Ways {
		if i != n-1 {
			others = append(others, w)
		}
	}
	return a.Job + "\n\nGo about it this way: " + a.Ways[n-1] + "\n\n" + Words(n, len(a.Ways), others, dir, branch)
}

// Words is InOut's own part of Prompt.
func Words(n, of int, others []string, dir, branch string) string {
	who := "Another session is doing the same job another way: "
	if len(others) > 1 {
		who = strconv.Itoa(len(others)) + " other sessions are doing the same job other ways: "
	}
	return fmt.Sprintf("This is go %d of %d at the job, and the user will compare them. %s%s. "+
		"Keep to your own way, don't wait for them, and don't read or merge their branches.\n"+
		"Work in %s, on branch %s. Commit there as you finish. Don't merge, push or install.\n"+
		"End with a reply that says in a few lines what you did, and what's good and bad about going this way. "+
		"If there's something to look at, start that reply with a picture of it in plain text, in a code block at most %d characters wide and %d lines high. "+
		"If one command run in your folder shows it for real, make the last line Run: and that command.",
		n, of, who, strings.Join(others, "; "), dir, branch, PictureW, PictureH)
}

// PictureW and PictureH are the size of picture a session is asked for.
const (
	PictureW = 40
	PictureH = 14
)

// Picture takes the first code block out of reply: its lines, and what's left
// around it. With no whole block there's no picture and rest is reply.
func Picture(reply string) (picture []string, rest string) {
	lines := strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n")
	from, fence := -1, ""
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if from < 0 {
			if f := fenceOf(t); f != "" {
				from, fence = i, f
			}
			continue
		}
		if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
			picture = trimBlank(lines[from+1 : i])
			if len(picture) == 0 {
				return nil, strings.TrimSpace(reply)
			}
			rest = strings.TrimSpace(strings.Join(lines[:from], "\n"))
			after := strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
			if rest != "" && after != "" {
				rest += "\n\n"
			}
			return picture, rest + after
		}
	}
	return nil, strings.TrimSpace(reply)
}

// maxRun is the longest command a card shows and a shell has typed in it.
const maxRun = 200

// runLine is a line that gives the command, which may be in bold.
var runLine = regexp.MustCompile(`^(\*\*|__)?Run:(?:\*\*|__)?[ ]*(.*)$`)

// Run takes the last line that starts with Run: out of reply: the one command
// that shows what the go made, "" for none. One in a code block isn't it. One
// that isn't Typable, or that has words after a command in backticks, stays
// where it is, as what's shown and typed is never something else than was
// written.
// It goes by reply as it was written, so before Plain.
func Run(reply string) (command, rest string) {
	lines := strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n")
	fence, fenced := "", make([]bool, len(lines))
	for i, line := range lines {
		t := strings.TrimSpace(line)
		fenced[i] = fence != ""
		if fence == "" {
			fence = fenceOf(t)
		} else if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
			fence = ""
		}
	}
	for i, line := range slices.Backward(lines) {
		if fenced[i] {
			continue
		}
		m := runLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		command = strings.TrimSpace(m[2])
		if m[1] != "" {
			command = strings.TrimSpace(strings.TrimSuffix(command, m[1])) // it was all in bold
		}
		if n := len(command); n > 2 && command[0] == '`' && strings.IndexByte(command[1:], '`') == n-2 {
			command = strings.TrimSpace(command[1 : n-1])
		}
		if strings.EqualFold(strings.TrimSuffix(command, "."), "none") {
			command = ""
		}
		if command != "" && (command[0] == '`' || !Typable(command)) {
			return "", strings.TrimSpace(reply)
		}
		return command, strings.TrimSpace(strings.Join(slices.Delete(lines, i, i+1), "\n"))
	}
	return "", strings.TrimSpace(reply)
}

// misread is what makes a shell run something else than a line reads as: a !, or
// a ^ in front, takes a line from its history, and so do fc and zsh's r, and
// what's after a # is a comment to the reader and in a script, but not at zsh's
// prompt.
var misread = regexp.MustCompile("!|^\\^|(^|[\\s;&|(){}<>`])#|(^|[^\\w./=:@%+-])(r|fc)($|[^\\w./=:@%+-])")

// Typable reports whether command can be shown and typed in a shell as it is.
// A session wrote it, so what the user reads has to be what their enter runs.
// Only the characters of a plain keyboard are let through, which leaves out all
// that could enter it, act on the terminal, or draw as nothing or as something
// else, and nothing that's misread. What a program it names then does isn't
// looked at.
func Typable(command string) bool {
	return command != "" && len(command) <= maxRun && command == strings.TrimSpace(command) &&
		!strings.ContainsFunc(command, func(r rune) bool { return r < ' ' || r > '~' }) && !misread.MatchString(command)
}

// fenceOf is the run of ` or ~ that line opens a code block with, "" for none.
func fenceOf(line string) string {
	for _, c := range []string{"`", "~"} {
		if n := len(line) - len(strings.TrimLeft(line, c)); n >= 3 && !strings.Contains(line[n:], c) {
			return line[:n]
		}
	}
	return ""
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// Plain is s, a reply or a job, without anything a terminal would act on.
func Plain(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}

// Times is how much of one session's cost n goes are, in words.
func Times(n int) string {
	return "about " + cmp.Or(map[int]string{2: "twice"}[n], strconv.Itoa(n)+" times") + " what one session would use on it"
}
