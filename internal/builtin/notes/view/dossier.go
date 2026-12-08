package view

// This file draws a tab's record as the floatterm's large view did: the
// ticket key's badge and the title, the tab it's part of, the summary,
// the state with what Claude is doing and the plan's bar, the hashtags,
// then Links, Workstreams, Plan, and Decisions and Details folded.

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// ticketKey is the ticket key a title starts with ("SD-494 · Console
// sign-in"), and what comes between it and the rest.
var (
	ticketKey = regexp.MustCompile(`^[A-Z][A-Z0-9]*-[0-9]+`)
	keyJoin   = regexp.MustCompile(`^\s*(·\s*|[:|\-]\s*)?`)
)

// planFold is how many task rows the plan shows at most: past it the done
// ones fold into one row, and then the last ones into a count.
const planFold = 6

// gap is between the two columns of Links and Plan.
const gap = 2

// folds are the folded sections at the bottom, in order, with their keys.
var folds = []struct{ name, title, key string }{
	{"decisions", "Decisions", "d"},
	{"details", "Details", "t"},
}

// states are a tab's states as the tab bar shows them: a symbol, a word
// and its colour.
var states = map[string]struct{ symbol, word, colour string }{
	"needs_you": {"●", "needs you", "needs_you"},
	"working":   {"◌", "working", "working"},
	"done":      {"✓", "done", "done"},
}

// dossier draws d, the record of the tab s.self, with s's workstreams and
// folds.
func (c *canvas) dossier(d record.Dossier, s snapshot) {
	c.title(d.Title)
	if s.parent != nil {
		c.row().put(" ↳ part of ", c.p.fg("muted")).
			target(target{kind: targetTab, tab: s.parent.ID, title: s.parent.Name},
				seg{fit(s.parent.Name, c.w-12), c.p.fg("text").Underline(true)}).end()
	}
	if d.Summary != "" {
		c.rule()
		for _, line := range wrap(strings.Join(strings.Fields(d.Summary), " "), c.w, c.w) {
			c.row().put(line, c.p.fg("text")).end()
		}
		c.rule()
	}
	c.state(d, s.self)
	c.hashtags(d.Hashtags)
	c.links(d.Links)
	c.workstreams(s.streams)
	c.plan(d.Tasks)
	c.folds(d, s.folds)
}

// title is the ticket key's badge and the rest of the title, or ✳ and the
// title, wrapped under itself.
func (c *canvas) title(title string) {
	if title == "" {
		return
	}
	badge, badgeSt := "✳", c.p.fg("muted")
	if key := ticketKey.FindString(title); key != "" {
		badge, badgeSt = " "+key+" ", c.p.badge("accent")
		title = keyJoin.ReplaceAllString(title[len(key):], "")
	}
	first := 1 + ansi.StringWidth(badge) + 1
	lines := wrap(title, c.w-first, c.w-3)
	if len(lines) == 0 {
		lines = []string{""}
	}
	bold := c.p.fg("text").Bold(true)
	for i, line := range lines {
		r := c.row()
		if i == 0 {
			r.put(" ", lipgloss.Style{}).put(badge, badgeSt).put(" ", lipgloss.Style{})
		} else {
			r.put("   ", lipgloss.Style{})
		}
		r.put(line, bold).end()
	}
}

// state is the tab's state as a badge, then what Claude is doing (or
// asking) wrapped under it, then the plan's bar at the right.
func (c *canvas) state(d record.Dossier, self Tab) {
	said, saidSt := d.Now, c.p.fg("text")
	badge, badgeSt := "", lipgloss.Style{}
	if st, ok := states[self.State]; ok {
		badge, badgeSt = " "+st.symbol+" "+st.word+" ", c.p.badge(st.colour)
		if self.State == "needs_you" {
			said, saidSt = strings.Join(strings.Fields(self.NeedsYou), " "), c.p.fg("needs_you")
		}
	}
	if badge != "" || said != "" {
		first := 1
		if badge != "" {
			first += ansi.StringWidth(badge) + 1
		}
		lines := wrap(said, c.w-first, c.w-3)
		if len(lines) == 0 {
			lines = []string{""}
		}
		for i, line := range lines {
			r := c.row()
			switch {
			case i == 0 && badge != "":
				r.put(" ", lipgloss.Style{}).put(badge, badgeSt).put(" ", lipgloss.Style{})
			case i == 0:
				r.put(" ", lipgloss.Style{})
			default:
				r.put("   ", lipgloss.Style{})
			}
			r.put(line, saidSt).end()
		}
	}
	if len(d.Tasks) == 0 {
		return
	}
	percent, done, total := d.Progress()
	colour := barColour(d.Tasks, self.State)
	cells := max(6, min(16, c.w/6))
	pct, count := fmt.Sprintf(" %d%%", percent), fmt.Sprintf(" %d/%d", done, total)
	r := c.row().pad(c.w - cells - ansi.StringWidth(pct+count))
	r.bar(percent, cells, colour).put(pct, c.p.fg(colour).Bold(true)).put(count, c.p.fg("muted")).end()
}

// tagColours are the hashtags' colours, in turn.
var tagColours = []string{"accent", "working", "done", "running"}

// hashtags are pills, each in the next colour, until the line is full.
func (c *canvas) hashtags(tags []string) {
	if len(tags) == 0 {
		return
	}
	r := c.row().put(" ", lipgloss.Style{})
	for i, tag := range tags {
		pill := " " + tag + " "
		extra := ansi.StringWidth(pill)
		if i > 0 {
			extra++
		}
		if r.col+extra > c.w {
			break
		}
		if i > 0 {
			r.put(" ", lipgloss.Style{})
		}
		r.put(pill, c.p.fg(tagColours[i%len(tagColours)]).Background(c.p.colour("selected")))
	}
	r.end()
}

// colRow is a row of two columns: a prefix and the left side, which can be
// a target, then the right side, with PR and ticket references picked out
// when refs is set.
type colRow struct {
	prefix   string
	prefixSt lipgloss.Style
	left     string
	leftSt   lipgloss.Style
	right    string
	rightSt  lipgloss.Style
	refs     bool
	target   *target
}

// columns draws rows with the right side starting in one column. The left
// side is cut first, as the notes are short, then the right with … to
// what's left.
func (c *canvas) columns(rows []colRow) {
	avail := c.w - 2
	widestLeft, widestRight := 0, 0
	for _, r := range rows {
		widestLeft = max(widestLeft, ansi.StringWidth(r.prefix+r.left))
		widestRight = max(widestRight, ansi.StringWidth(r.right))
	}
	column := widestLeft
	if widestLeft+gap+widestRight > avail {
		rightRoom := min(widestRight, max(6, avail*4/10))
		column = max(1, min(widestLeft, avail-gap-rightRoom))
	}
	for _, cr := range rows {
		r := c.row().put("  ", lipgloss.Style{}).put(cr.prefix, cr.prefixSt)
		left := fit(cr.left, max(1, column-ansi.StringWidth(cr.prefix)))
		if cr.target != nil {
			r.target(*cr.target, seg{left, cr.leftSt})
		} else {
			r.put(left, cr.leftSt)
		}
		if rightRoom := avail - column - gap; cr.right != "" && rightRoom >= 2 {
			r.pad(2 + column + gap)
			right := fit(cr.right, rightRoom)
			if cr.refs {
				c.references(r, right, cr.rightSt)
			} else {
				r.put(right, cr.rightSt)
			}
		}
		r.end()
	}
}

// reference is a PR or ticket reference in a task's note: "PR #41",
// "SD-494" or "#41".
var reference = regexp.MustCompile(`PR\s*#\d+|\b[A-Z][A-Z0-9]*-\d+\b|\B#\d+`)

// references adds s in st with its references in the working colour.
func (c *canvas) references(r *row, s string, st lipgloss.Style) {
	from := 0
	for _, at := range reference.FindAllStringIndex(s, -1) {
		r.put(s[from:at[0]], st).put(s[at[0]:at[1]], c.p.fg("working"))
		from = at[1]
	}
	r.put(s[from:], st)
}

// noteColours colour a link's note by what it says happened, the first
// that matches the start of a word winning.
var noteColours = []struct {
	words  *regexp.Regexp
	colour string
}{
	{regexp.MustCompile(`(?i)\b(merged|ready|done|approved)`), "done"},
	{regexp.MustCompile(`(?i)\bfailed`), "red"},
	{regexp.MustCompile(`(?i)\b(hold|blocked|waiting)`), "running"},
	{regexp.MustCompile(`(?i)\bclosed`), "muted"},
	{regexp.MustCompile(`(?i)\b(opened|open|in\s+development|review|created|pushed)`), "working"},
}

func noteColour(note string) string {
	for _, nc := range noteColours {
		if nc.words.MatchString(note) {
			return nc.colour
		}
	}
	return "muted"
}

var (
	pullRequest = regexp.MustCompile(`^https?://github\.com/[^/]+/[^/]+/pull/\d+`)
	prWord      = regexp.MustCompile(`\bPR\b`)
	ticketWord  = regexp.MustCompile(`\b[A-Z][A-Z0-9]*-\d+\b`)
	ticketURL   = regexp.MustCompile(`atlassian\.net|/browse/[A-Z][A-Z0-9]*-\d+`)
)

// linkColour is a link's mark's colour by what it points at: a pull
// request, a ticket, elsewhere on GitHub, or anything.
func linkColour(l record.Link) string {
	switch {
	case pullRequest.MatchString(l.URL) || prWord.MatchString(l.Title):
		return "accent"
	case ticketWord.MatchString(l.Title) || ticketURL.MatchString(l.URL):
		return "working"
	case strings.HasPrefix(l.URL, "https://github.com/") || strings.HasPrefix(l.URL, "http://github.com/"):
		return "text"
	}
	return "muted"
}

// links is the Links section, each link a target.
func (c *canvas) links(links []record.Link) {
	if len(links) == 0 {
		return
	}
	c.heading("Links")
	rows := make([]colRow, len(links))
	for i, l := range links {
		rows[i] = colRow{prefix: "↗ ", prefixSt: c.p.fg(linkColour(l)), left: l.Title,
			leftSt: c.p.fg("text").Underline(true), right: l.Note, rightSt: c.p.fg(noteColour(l.Note)),
			target: &target{kind: targetLink, url: l.URL, title: l.Title}}
	}
	c.columns(rows)
}

// planRow is a task the plan shows, or a row standing for folded ones.
type planRow struct {
	task         record.Task
	folded, more int
}

// planRows is the tasks the plan shows: past planFold the done ones fold
// into one row and the last ones into a count.
func planRows(tasks []record.Task) []planRow {
	var rows []planRow
	if len(tasks) <= planFold {
		for _, t := range tasks {
			rows = append(rows, planRow{task: t})
		}
		return rows
	}
	var shown []record.Task
	for _, t := range tasks {
		if t.State != "done" {
			shown = append(shown, t)
		}
	}
	if folded := len(tasks) - len(shown); folded > 0 {
		rows = append(rows, planRow{folded: folded})
	}
	room := planFold - len(rows)
	if len(shown) > room {
		for _, t := range shown[:room-1] {
			rows = append(rows, planRow{task: t})
		}
		return append(rows, planRow{more: len(shown) - (room - 1)})
	}
	for _, t := range shown {
		rows = append(rows, planRow{task: t})
	}
	return rows
}

// symbols are each task state's mark and colour.
var symbols = map[string]struct{ mark, colour string }{
	"done":        {"✓", "done"},
	"in_progress": {"▶", "accent"},
	"pending":     {"·", "muted"},
	"blocked":     {"✗", "needs_you"},
}

// blocked says whether a task is blocked, by its state or what it says.
func blocked(t record.Task) bool {
	return t.State == "blocked" || strings.Contains(strings.ToLower(t.Name+" "+t.Detail), "blocked")
}

// plan is the Plan section.
func (c *canvas) plan(tasks []record.Task) {
	if len(tasks) == 0 {
		return
	}
	c.heading("Plan")
	var rows []colRow
	for _, pr := range planRows(tasks) {
		switch {
		case pr.folded > 0:
			rows = append(rows, colRow{prefix: "✓ ", prefixSt: c.p.fg("done"), left: fmt.Sprintf("%d done", pr.folded), leftSt: c.p.fg("muted")})
		case pr.more > 0:
			rows = append(rows, colRow{prefix: "· ", prefixSt: c.p.fg("muted"), left: fmt.Sprintf("%d more", pr.more), leftSt: c.p.fg("muted")})
		default:
			t := pr.task
			isBlocked := blocked(t)
			sym := symbols[t.State]
			if isBlocked {
				sym = symbols["blocked"]
			}
			leftSt, rightSt := c.p.fg("text"), c.p.fg("muted")
			switch {
			case isBlocked:
				leftSt, rightSt = c.p.fg("needs_you").Bold(true), c.p.fg("needs_you")
			case t.State == "pending":
				leftSt = c.p.fg("muted")
			}
			right := t.Detail
			if t.State == "blocked" {
				right = "blocked"
				if t.Detail != "" {
					right += ": " + t.Detail
				}
			}
			rows = append(rows, colRow{prefix: sym.mark + " ", prefixSt: c.p.fg(sym.colour), left: t.Name, leftSt: leftSt,
				right: right, rightSt: rightSt, refs: true})
		}
	}
	c.columns(rows)
}

// folds is a button for each of Decisions and Details that has something
// in it, with its key, then whichever are open.
func (c *canvas) folds(d record.Dossier, open map[string]bool) {
	items := map[string][]string{"decisions": d.Decisions, "details": d.Details}
	var shown []int
	for i, f := range folds {
		if len(items[f.name]) > 0 {
			shown = append(shown, i)
		}
	}
	if len(shown) == 0 {
		return
	}
	c.blank()
	r := c.row().put(" ", lipgloss.Style{})
	for n, i := range shown {
		f := folds[i]
		arrow := "▸"
		if open[f.name] {
			arrow = "▾"
		}
		label := fmt.Sprintf(" %s %s %d ", arrow, f.title, len(items[f.name]))
		key := " " + f.key + " "
		if n > 0 {
			// Too narrow for both on one line: a line each.
			if r.col+2+ansi.StringWidth(label+key) > c.w {
				r.end()
				r = c.row().put(" ", lipgloss.Style{})
			} else {
				r.put("  ", lipgloss.Style{})
			}
		}
		r.target(target{kind: targetFold, fold: f.name, title: f.title}, seg{label, c.p.fg("text").Background(c.p.colour("selected"))})
		r.put(key, c.p.badge("running"))
	}
	r.end()
	for _, i := range shown {
		f := folds[i]
		if !open[f.name] {
			continue
		}
		c.heading(f.title)
		for _, item := range items[f.name] {
			for j, line := range wrap(item, c.w-4, c.w-4) {
				lead := "  - "
				if j > 0 {
					lead = "    "
				}
				c.row().put(lead, c.p.fg("muted")).put(line, c.p.fg("text")).end()
			}
		}
	}
}
