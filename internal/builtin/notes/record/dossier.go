// Package record is the small Claude's run that keeps Claude's record of each
// session: reading the latest turn from Claude Code's transcript, redacting it, the
// prompts and schemas it's given, and the record it replies with. It's a port of the
// floatterm's claude_notes.lua, whose prompts, schemas and text format it keeps.
package record

import (
	"fmt"
	"regexp"
	"strings"
)

// Dossier is Claude's record of a tab's session, as the small Claude replies with it
// (DossierSchema) and as it's kept in <note>.claude.json.
type Dossier struct {
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Now       string   `json:"now"`
	Hashtags  []string `json:"hashtags"`
	Tasks     []Task   `json:"tasks"`
	Links     []Link   `json:"links"`
	Decisions []string `json:"decisions"`
	Details   []string `json:"details"`
	ForYou    string   `json:"for_you"`
	Mark      string   `json:"mark"`
	// Session is the Claude Code session the record is from (its transcript's
	// file name without .jsonl) and At when the update began, in unix seconds.
	// Run sets both; they aren't in the schema or the text.
	Session string `json:"session,omitempty"`
	At      int64  `json:"at,omitempty"`
}

// Task is one step of the session's plan.
type Task struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// Link is a ticket or pull request the session worked on.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Note  string `json:"note"`
}

// AskCard is an Ask's answer card (AskSchema): the latest question, a one-line
// answer and what A might ask next.
type AskCard struct {
	Title     string   `json:"title"`
	Question  string   `json:"question"`
	Answer    string   `json:"answer"`
	FollowUps []string `json:"follow_ups"`
	Now       string   `json:"now"`
	ForYou    string   `json:"for_you"`
	Mark      string   `json:"mark"`
	// Session and At are as the Dossier's.
	Session string `json:"session,omitempty"`
	At      int64  `json:"at,omitempty"`
}

// The plan's states, and how each is written in the text.
var stateWords = map[string]string{
	"done":        "done",
	"in_progress": "in progress",
	"pending":     "pending",
	"blocked":     "blocked",
}

const maxHashtags = 10
const maxFollowUps = 2

// luaSpace is Lua's %s: ASCII whitespace, vertical tab included.
const luaSpace = "\t\n\v\f\r "

func trim(s string) string { return strings.Trim(s, luaSpace) }

var (
	newlineRun = regexp.MustCompile(`[\t\n\v\f\r ]*\n[\t\n\v\f\r ]*`)
	spaceRun   = regexp.MustCompile(`[\t\n\v\f\r ]+`)
	bullet     = regexp.MustCompile(`^[-*][\t\n\v\f\r ]*`)
	leadHashes = regexp.MustCompile(`^#+`)
)

// oneLine is s trimmed and on one line: only the summary may span lines.
func oneLine(s string) string { return newlineRun.ReplaceAllString(trim(s), " ") }

// linesOf is a list's items on one line each, without a leading bullet, the empty
// ones left out.
func linesOf(list []string) []string {
	out := []string{}
	for _, line := range list {
		line = bullet.ReplaceAllString(oneLine(line), "")
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// Normalise tidies the small Claude's reply as the floatterm did: every field
// trimmed and on one line (but the summary), hashtags as "#one-word" (up to 10),
// tasks without a name left out and an unknown state taken for pending, links only
// with an http or https URL and each URL once. A missing title falls back to the
// summary's first line, and now to the task under way. ForYou and Mark are left as
// they came: the floatterm passed them on as Claude wrote them.
func (d *Dossier) Normalise() {
	d.Title = oneLine(d.Title)
	d.Summary = trim(d.Summary)
	d.Now = oneLine(d.Now)
	d.Decisions = linesOf(d.Decisions)
	d.Details = linesOf(d.Details)

	tags := []string{}
	for _, tag := range d.Hashtags {
		tag = spaceRun.ReplaceAllString(leadHashes.ReplaceAllString(trim(tag), ""), "-")
		if tag != "" && len(tags) < maxHashtags {
			tags = append(tags, "#"+tag)
		}
	}
	d.Hashtags = tags

	tasks := []Task{}
	for _, task := range d.Tasks {
		if trim(task.Name) == "" {
			continue
		}
		state := task.State
		if _, ok := stateWords[state]; !ok {
			state = "pending"
		}
		tasks = append(tasks, Task{Name: oneLine(task.Name), State: state, Detail: oneLine(task.Detail)})
	}
	d.Tasks = tasks

	// Only entries with a real URL, each once: a link without one isn't worth showing.
	links := []Link{}
	seen := map[string]bool{}
	for _, link := range d.Links {
		url := trim(link.URL)
		if !(strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")) || seen[url] {
			continue
		}
		seen[url] = true
		title := oneLine(link.Title)
		if title == "" {
			title = url
		}
		links = append(links, Link{Title: title, URL: url, Note: oneLine(link.Note)})
	}
	d.Links = links

	if d.Title == "" {
		first, _, _ := strings.Cut(d.Summary, "\n")
		d.Title = trim(first)
	}
	if d.Now == "" {
		for _, task := range d.Tasks {
			if task.State == "in_progress" {
				d.Now = task.Name
				break
			}
		}
	}
}

// Normalise tidies an Ask's card as the floatterm did: each field trimmed and on one
// line, and up to two follow-ups. ForYou and Mark are left as they came.
func (c *AskCard) Normalise() {
	c.Title = oneLine(c.Title)
	c.Question = oneLine(c.Question)
	c.Answer = oneLine(c.Answer)
	c.Now = oneLine(c.Now)
	c.FollowUps = linesOf(c.FollowUps)
	if len(c.FollowUps) > maxFollowUps {
		c.FollowUps = c.FollowUps[:maxFollowUps]
	}
}

// percentOf is the plan's percentage: a task done counts 1 and one in progress a
// half. Rounded down, so 100% only once everything is done.
func percentOf(tasks []Task) int {
	if len(tasks) == 0 {
		return 0
	}
	halves := 0
	for _, task := range tasks {
		switch task.State {
		case "done":
			halves += 2
		case "in_progress":
			halves++
		}
	}
	return halves * 100 / (2 * len(tasks))
}

// Progress is the plan's progress: the percentage, how many tasks are done and how
// many there are.
func (d Dossier) Progress() (percent, done, total int) {
	for _, task := range d.Tasks {
		if task.State == "done" {
			done++
		}
	}
	return percentOf(d.Tasks), done, len(d.Tasks)
}

// sheet builds the plain text a record is written out as, in the floatterm's format.
type sheet struct{ lines []string }

func (s *sheet) add(line ...string) { s.lines = append(s.lines, line...) }

// section adds a heading and its items, after a blank line unless it's first, and
// nothing when there are no items.
func (s *sheet) section(heading string, items []string) {
	if len(items) == 0 {
		return
	}
	if len(s.lines) > 0 {
		s.add("")
	}
	s.add(heading)
	s.add(items...)
}

func bullets(items []string) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = "- " + item
	}
	return out
}

// Text is the record as plain text with the URLs written out, as the floatterm wrote
// <note>.claude.md: for Claude in the tab to read and as the next run's current
// record.
func (d Dossier) Text() string {
	d.Normalise()
	var s sheet
	if d.Title != "" {
		s.add(d.Title)
	}
	if d.Summary != "" {
		s.add(strings.Split(d.Summary, "\n")...)
	}
	if d.Now != "" {
		s.add("Now: " + d.Now)
	}
	if len(d.Hashtags) > 0 {
		s.add(strings.Join(d.Hashtags, " "))
	}
	links := make([]string, len(d.Links))
	for i, link := range d.Links {
		note := ""
		if link.Note != "" {
			note = " (" + link.Note + ")"
		}
		links[i] = fmt.Sprintf("- %s%s: %s", link.Title, note, link.URL)
	}
	s.section("Links", links)
	tasks := make([]string, len(d.Tasks))
	for i, task := range d.Tasks {
		detail := ""
		if task.Detail != "" {
			detail = ": " + task.Detail
		}
		tasks[i] = fmt.Sprintf("- [%s] %s%s", stateWords[task.State], task.Name, detail)
	}
	s.section(fmt.Sprintf("Plan (%d%% done)", percentOf(d.Tasks)), tasks)
	s.section("Decisions", bullets(d.Decisions))
	s.section("Details", bullets(d.Details))
	return strings.Join(s.lines, "\n")
}

// Text is the Ask's card as plain text, in the floatterm's format.
func (c AskCard) Text() string {
	c.Normalise()
	var s sheet
	if c.Title != "" {
		s.add(c.Title)
	}
	if c.Question != "" {
		s.add("Question: " + c.Question)
	}
	if c.Answer != "" {
		s.add("Answer: " + c.Answer)
	}
	if c.Now != "" {
		s.add("Now: " + c.Now)
	}
	s.section("Ask next", bullets(c.FollowUps))
	return strings.Join(s.lines, "\n")
}
