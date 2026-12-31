// Package prompt rewrites a draft prompt into a full brief with a small
// Claude. What must not go wrong (a command, an image, a pasted log) is
// checked here rather than left to the model.
package prompt

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/oneshot"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/unseen"
)

// Timeout is how long the model has before it's stopped.
var Timeout = time.Minute

// ErrNothing is Improve's error for a draft with nothing in it to rewrite.
var ErrNothing = errors.New("there's no draft to improve")

// numberFrom is how many lines a draft has before they're numbered, so the
// model can keep some by number instead of writing them out again.
const numberFrom = 12

// Job is one draft to rewrite. Style is how the person likes things written.
type Job struct {
	Draft  string
	Shown  Shown
	Style  string
	Model  string
	Claude string
	Cwd    string
	Permit *spend.Permit // leave to spend the tokens
}

// Shown is what the session already shows, each "" when there's none. Recent
// is its last few messages.
type Shown struct {
	Project, Repo, Branch, Title, Summary, Recent string
}

// Brief is the rewritten draft. Strange is the file names, links, tickets
// and numbers in it that were in nothing the model was given.
type Brief struct {
	Text    string
	Strange []string
}

//go:embed instructions.md
var instructions string

var schema = []byte(`{"type":"object","properties":{"brief":{"type":"string"}},"required":["brief"],"additionalProperties":false}`)

// command is a slash command at the start of a draft, with the space after.
var command = regexp.MustCompile(`^\s*/[A-Za-z][\w:-]*(\s+|$)`)

// Improve asks the model for the job's draft as a brief. It stops when the
// job's Permit ends.
func Improve(j Job) (Brief, error) {
	head := command.FindString(j.Draft)
	draft := j.Draft[len(head):]
	if strings.TrimSpace(draft) == "" {
		return Brief{}, ErrNothing
	}
	lines := strings.Split(draft, "\n")
	numbered := len(lines) >= numberFrom
	shown := record.Redact(j.Shown.text())

	var in strings.Builder
	fmt.Fprintf(&in, "<session>\n%s</session>\n\n<style>\n%s\n</style>\n\n", shown, strings.TrimSpace(j.Style))
	if head != "" {
		fmt.Fprintf(&in, "The draft is what follows the command %s, which stays where it is. Don't write the command.\n\n", strings.TrimSpace(head))
	}
	in.WriteString("<draft>\n")
	if numbered {
		for i, l := range lines {
			fmt.Fprintf(&in, "%d| %s\n", i+1, l)
		}
	} else {
		in.WriteString(draft + "\n")
	}
	in.WriteString("</draft>\n")

	data, err := oneshot.Run(oneshot.Ask{Permit: j.Permit, Claude: j.Claude, From: oneshot.NotesSetting, Model: j.Model, Prompt: "Rewrite the draft as a brief.",
		System: instructions, Schema: schema, Input: in.String(), Cwd: j.Cwd, Timeout: Timeout})
	if err != nil {
		return Brief{}, err
	}
	var out struct {
		Brief string `json:"brief"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Brief{}, errors.New("claude's reply couldn't be read")
	}
	// What's shown is what lands in the box: nothing in it that can't be seen.
	text := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, unseen.Out(ansi.Strip(out.Brief))))
	if text == "" {
		return Brief{}, errors.New("claude's reply was empty")
	}
	odd := strange(text, draft+"\n"+shown+"\n"+j.Style)
	if numbered {
		if text, err = fill(text, lines); err != nil {
			return Brief{}, err
		}
	}
	for _, m := range mention.FindAllString(draft, -1) {
		if !strings.Contains(text, m) {
			return Brief{}, fmt.Errorf("the brief left out %s", m)
		}
	}
	return Brief{Text: head + text, Strange: odd}, nil
}

func (s Shown) text() string {
	var b strings.Builder
	for _, f := range [][2]string{{"Project", s.Project}, {"Repo", s.Repo}, {"Branch", s.Branch}, {"Session", s.Title},
		{"Summary", s.Summary}, {"Last messages, oldest first", s.Recent}} {
		if v := strings.TrimSpace(f[1]); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", f[0], v)
		}
	}
	return b.String()
}

// mention is something in a draft that Claude Code acts on: an image or a
// file.
var mention = regexp.MustCompile(`\[Image #\d+\]|@[\w~./-]*[\w/]`)

var kept = regexp.MustCompile(`(?m)^[ \t]*\[\[lines? (\d+)(?:-(\d+))?\]\][ \t]*$`)

// fill puts the draft's own lines where text names them by number.
func fill(text string, lines []string) (string, error) {
	var bad error
	parts := kept.FindAllStringSubmatchIndex(text, -1)
	var b strings.Builder
	at := 0
	for _, p := range parts {
		from, _ := strconv.Atoi(text[p[2]:p[3]])
		to := from
		if p[4] >= 0 {
			to, _ = strconv.Atoi(text[p[4]:p[5]])
		}
		if from < 1 || to < from || to > len(lines) {
			bad = errKept
			break
		}
		rest := text[at:p[0]]
		b.WriteString(rest + strings.Join(lines[from-1:to], "\n"))
		if strings.Contains(rest, "[[line") {
			bad = errKept
		}
		at = p[1]
	}
	if bad != nil || strings.Contains(text[at:], "[[line") {
		return "", errKept
	}
	return b.String() + text[at:], nil
}

var errKept = errors.New("the brief named lines your draft doesn't have")

// facts are the things in a brief worth checking: links, tickets, file
// names, code in backticks and numbers of two digits or more.
var facts = regexp.MustCompile("https?://[^\\s)>\\]]+|\\b[A-Z]{2,}-\\d+\\b|`[^`\n]+`|~?[\\w.-]*(?:/[\\w.-]+)+|\\b[\\w-]+\\.[a-z]{2,5}\\b|\\b\\d{2,}\\b")

// strange is each fact in brief that isn't in source.
func strange(brief, source string) []string {
	source = strings.ToLower(source)
	var out []string
	for _, f := range facts.FindAllString(kept.ReplaceAllString(brief, ""), -1) {
		f = strings.TrimRight(strings.Trim(f, "`"), ".,;:")
		if f != "" && !strings.Contains(source, strings.ToLower(f)) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}
