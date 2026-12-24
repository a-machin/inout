package improvements

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/timetext"
)

// indent is where a change's text starts, under its number.
const indent = 6

// highlightsRows is the fewest rows the tab has for the highlights to show: in
// fewer the diff needs them.
const highlightsRows = 12

// doc is the diff laid out for a width: its lines, and which each change has.
type doc struct {
	lines []line
	spans []span // by change
}

// line is one line of the diff, and the change it belongs to, -1 for none.
type line struct {
	text   string // without the bar at its left
	change int
	head   bool // the change's own line, with its number
}

// span is a change's lines, from..to. top is where to scroll to for it,
// which takes in the file's line when it is the file's first.
type span struct{ top, from, to int }

func (m *Model) style(name string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(m.colour(name))
}

// layout is the diff as laid out, made again once it has changed.
func (m *Model) layout() *doc {
	if m.doc != nil {
		return m.doc
	}
	d := &doc{}
	text, muted, red := m.style("text"), m.style("muted"), m.style("red")
	wide := max(m.w-indent-1, 1)
	i := 0
	for f := range m.review.Diff.Files {
		file := &m.review.Diff.Files[f]
		if f > 0 {
			d.lines = append(d.lines, line{change: -1})
		}
		top := len(d.lines)
		name := " " + text.Bold(true).Render(visible(file.Path))
		switch file.Status {
		case "added":
			name += muted.Render("  new file")
		case "deleted":
			name += muted.Render("  deleted")
		}
		switch { // one of them: a narrow window has no room for both
		case file.CloserLook:
			name += red.Render("  look closely: this can run something on this machine")
		case file.Executable:
			name += red.Render("  can be run as a program")
		}
		d.lines = append(d.lines, line{text: name, change: -1})
		if file.Blocked != "" {
			for _, l := range wrap("can't be applied: "+clean(file.Blocked), m.w-2) {
				d.lines = append(d.lines, line{text: " " + red.Render(l), change: -1})
			}
		}
		for h := range file.Hunks {
			if h > 0 {
				d.lines = append(d.lines, line{change: -1})
			}
			c := m.list[i]
			s := span{top: top, from: len(d.lines)}
			if h > 0 {
				s.top = s.from
			}
			d.lines = append(d.lines, line{text: m.header(c), change: i, head: true})
			under := func(l string, st lipgloss.Style) {
				d.lines = append(d.lines, line{text: strings.Repeat(" ", indent-2) + st.Render(l), change: i})
			}
			if why := m.skipped[c.key]; why != "" {
				for _, l := range wrap("couldn't apply: "+why, wide) {
					under(l, red)
				}
			}
			if c.hunk.RejectedBefore {
				for _, l := range wrap("You rejected a change to these lines before.", wide) {
					under(l, red)
				}
			}
			if why := m.review.Why[c.ref()]; why != "" {
				for _, l := range wrap(why, wide) {
					under(l, muted)
				}
			}
			if c.hunk.unseen() {
				for _, l := range wrap("What's in it can't be shown here.", wide) {
					under(l, red)
				}
			}
			for _, l := range body(c.hunk) {
				st := muted
				switch l[0] {
				case '+':
					st = m.style("done")
				case '-':
					st = red
				}
				for n, part := range wrap(l[1:], wide-1) {
					sign := l[:1]
					if n > 0 {
						sign = " "
					}
					under(sign+part, st)
				}
			}
			s.to = len(d.lines)
			d.spans = append(d.spans, s)
			i++
		}
	}
	m.doc = d
	return d
}

// header is a change's own line: its number, its verdict and where it is.
func (m *Model) header(c change) string {
	s := m.style("muted").Render(fmt.Sprintf("%-*d", indent-2, c.hunk.Hunk))
	colour := func(v string) lipgloss.Style {
		if v == rejected {
			return m.style("red")
		}
		return m.style("done")
	}
	switch v := m.marks[c.key]; {
	case v == accepted:
		s += colour(v).Bold(true).Render("will accept") + "  "
	case v == rejected:
		s += colour(v).Bold(true).Render("will reject") + "  "
	case c.hunk.Verdict != "":
		s += colour(c.hunk.Verdict).Render(clean(c.hunk.Verdict)) + "  "
	}
	return s + m.style("text").Render(visible(c.hunk.Header))
}

// body is a change's lines without its header, each with the character that
// says what it is.
func body(h *Hunk) []string {
	var out []string
	for i, l := range strings.Split(strings.TrimSuffix(h.Text, "\n"), "\n") {
		if i == 0 && strings.HasPrefix(l, "@@") {
			continue
		}
		if l = visible(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// wrap breaks s into lines no wider than w, between words where it can.
func wrap(s string, w int) []string {
	return strings.Split(ansi.Wrap(s, max(w, 1), " "), "\n")
}

// followKey is where the cursor's change is and the size of the window: follow
// scrolls when any of it changes. The rows the diff has aren't in it, so the
// question or a status opening under it leaves it where it was.
type followKey struct {
	key  string
	at   span
	w, h int
}

// follow scrolls so the cursor's change shows, as much of it as fits. It only
// does so when the cursor, the change or the window has changed, so scrolling
// away stays.
func (m *Model) follow() {
	rows, d := m.bodyRows(), m.layout()
	if m.cur < len(d.spans) {
		s := d.spans[m.cur]
		if now := (followKey{m.list[m.cur].key, s, m.w, m.h}); now != m.followed {
			m.followed = now
			switch {
			case s.top < m.top:
				m.top = s.top
			case s.to > m.top+rows:
				m.top = max(s.to-rows, 0)
				if m.top > s.top {
					m.top = s.top
				}
				if s.from >= m.top+rows {
					m.top = s.from // too low for the file's line as well
				}
			}
		}
	}
	m.top = max(min(m.top, len(d.lines)-rows), 0)
}

func (m *Model) scroll(by int) {
	m.follow()
	m.top = max(min(m.top+by, len(m.layout().lines)-m.bodyRows()), 0)
}

// click puts the cursor on the change drawn at y.
func (m *Model) click(y int) {
	i := m.top + y - len(m.above())
	if d := m.layout(); y >= len(m.above()) && y < len(m.above())+m.bodyRows() && i < len(d.lines) && d.lines[i].change >= 0 {
		m.status = ""
		m.cur = d.lines[i].change
	}
}

// bodyRows is the rows the diff has.
func (m *Model) bodyRows() int { return max(m.h-len(m.above())-len(m.below()), 1) }

// whenOf is a time out of run.json as it's shown.
func whenOf(s string) string {
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return "at an unknown time"
	}
	return timetext.DayTime(at.Local())
}

// newer is the line about a run newer than the one shown, "" for none.
func (m *Model) newer() string {
	r := m.review.Newer
	switch {
	case r == nil:
		return ""
	case r.done() && len(m.marks) == 0 && len(m.skipped) > 0:
		return "A newer run, " + clean(r.ID) + ", is ready. It shows once what couldn't be applied here is rejected."
	case r.done():
		return "A newer run, " + clean(r.ID) + ", is ready. It shows once your marks here are applied or taken off."
	case r.State == "failed":
		s := "The run that started " + whenOf(r.Started) + " " + improve.EndedAs(r.Error)
		if r.Error != "" {
			s += ": " + clean(r.Error)
		}
		return s
	}
	s := "A new run started " + whenOf(r.Started)
	if m.review.NewerChanges >= 0 {
		s += ", " + count(m.review.NewerChanges, "change") + " so far"
	}
	return s
}

// above is the lines over the diff: the title, anything to know, the
// highlights and a rule.
func (m *Model) above() []string {
	r := m.review.Run
	if r == nil {
		return nil
	}
	muted := m.style("muted")
	lines := []string{m.title(r)}
	if s := m.offLine(); s != "" {
		lines = append(lines, " "+muted.Render(s))
	}
	if s := m.newer(); s != "" {
		lines = append(lines, " "+muted.Render(s))
	}
	if r.Session.Tab != "" && !m.open {
		lines = append(lines, " "+muted.Render("The session that made these changes is closed."))
	}
	if n := len(m.review.Broken); n == 1 {
		lines = append(lines, " "+muted.Render(clean(m.review.Broken[0])+" is left out: its run.json can't be read."))
	} else if n > 1 {
		lines = append(lines, " "+muted.Render(fmt.Sprintf("%d runs are left out: their run.json can't be read.", n)))
	}
	if m.h < highlightsRows {
		return append(lines, m.rule())
	}
	most := m.h / 3
	var points []string
	for _, h := range m.review.Highlights {
		for i, l := range wrap(h, m.w-4) {
			before := " - "
			if i > 0 {
				before = "   "
			}
			points = append(points, m.style("text").Render(before+l))
		}
	}
	if len(points) > most {
		points = append(points[:most-1], muted.Render("   …"))
	}
	if len(m.review.Highlights) == 0 {
		points = []string{" " + muted.Render("This run has no summary.")}
	}
	return append(append(lines, points...), m.rule())
}

func (m *Model) rule() string {
	return m.style("border").Render(strings.Repeat("─", max(m.w, 1)))
}

// title is the run at the left and what's been decided at the right, without
// the run's date when both don't fit.
func (m *Model) title(r *Run) string {
	total, accept, reject, left := 0, 0, 0, 0
	for _, c := range m.list {
		if c.file.Blocked != "" {
			continue
		}
		total++
		switch {
		case m.marks[c.key] == accepted:
			accept++
		case m.marks[c.key] == rejected:
			reject++
		case m.left(c):
			left++
		}
	}
	parts := []string{count(total, "change")}
	if accept > 0 {
		parts = append(parts, fmt.Sprintf("%d to accept", accept))
	}
	if reject > 0 {
		parts = append(parts, fmt.Sprintf("%d to reject", reject))
	}
	switch {
	case left > 0:
		parts = append(parts, fmt.Sprintf("%d left", left))
	case total > 0 && accept+reject == 0:
		parts = append(parts, "all decided")
	}
	right := strings.Join(parts, " · ") + " "
	name, date := " Weekly improvements "+clean(r.ID), ""
	if r.Finished != "" {
		date = " · ready " + whenOf(r.Finished)
	}
	if ansi.StringWidth(name+date+right)+2 > m.w {
		date = ""
	}
	if ansi.StringWidth(name+right)+2 > m.w {
		name = " " + clean(r.ID)
	}
	gap := max(m.w-ansi.StringWidth(name+date+right), 1)
	return m.style("text").Bold(true).Render(name) + m.style("muted").Render(date+strings.Repeat(" ", gap)+right)
}

// below is the lines under the diff: a rule and the question, the status or
// why the last read failed, and none without any of those.
func (m *Model) below() []string {
	s := ""
	switch {
	case m.confirm:
		s = m.question()
	case m.askOn:
		s = m.turnOnQuestion()
	case m.busy:
		s = "Applying…"
	case m.status != "":
		s = m.status
	case m.failed != "":
		s = "Can't read the run: " + m.failed
	default:
		return nil
	}
	lines := []string{m.rule()}
	for _, l := range wrap(s, m.w-2) {
		lines = append(lines, " "+m.style("text").Render(l))
	}
	return lines
}

func (m *Model) question() string {
	accept, reject, look, left := 0, 0, 0, 0
	for _, c := range m.list {
		switch {
		case m.marks[c.key] == accepted:
			accept++
			if c.file.CloserLook {
				look++
			}
		case m.marks[c.key] == rejected:
			reject++
		case m.left(c):
			left++
		}
	}
	var s string
	switch {
	case accept == 0:
		s = "Reject " + count(reject, "change") + "?"
	case reject == 0:
		s = "Write " + count(accept, "change") + " to your files?"
	default:
		s = fmt.Sprintf("Write %s to your files and reject %d?", count(accept, "change"), reject)
	}
	if look > 0 {
		s += fmt.Sprintf(" This includes %d that can run something on this machine.", look)
	}
	if r := m.review.Newer; left > 0 && r != nil && r.done() {
		s += fmt.Sprintf(" %d more won't be shown again, as %s takes over.", left, clean(r.ID))
	} else if left == 1 {
		s += " 1 stays for later."
	} else if left > 1 {
		s += fmt.Sprintf(" %d stay for later.", left)
	}
	return s + " y/n"
}

// empty is what's said in place of a diff.
func (m *Model) empty() []string {
	switch {
	case !m.loaded && m.failed != "":
		return nil // the line under it says
	case !m.loaded:
		return []string{"Reading the run…"}
	case m.review.Run != nil:
		return []string{"This run proposes no changes."}
	case m.newer() != "":
		return []string{m.newer()}
	case len(m.review.Broken) > 0:
		return []string{"Can't read run.json for " + clean(strings.Join(m.review.Broken, ", ")) + "."}
	}
	return []string{"No weekly review yet.", "",
		"Once a week InOut looks for what kept going wrong in your sessions and suggests changes to your instruction files. They show here to accept or reject."}
}

func (m *Model) View() tea.View {
	m.follow()
	above, below, rows := m.above(), m.below(), m.bodyRows()
	d := m.layout()
	out := append([]string{}, above...)
	if len(d.lines) == 0 {
		for _, s := range m.empty() {
			for _, l := range wrap(s, m.w-2) {
				out = append(out, " "+m.style("muted").Render(l))
			}
		}
		if s := m.offLine(); s != "" && m.review.Run == nil && m.loaded {
			out = append(out, "", " "+m.style("text").Render(s))
		}
	}
	for i := m.top; i < min(m.top+rows, len(d.lines)); i++ {
		out = append(out, m.draw(d.lines[i]))
	}
	// The question and the status always show, however short the window.
	fit := max(m.h-len(below), 0)
	out = out[:min(len(out), fit)]
	for len(out) < fit {
		out = append(out, "")
	}
	out = append(out, below...)
	out = out[:min(len(out), max(m.h, 1))]
	for i := range out {
		out[i] = ansi.Truncate(out[i], max(m.w, 1), "…")
	}
	v := tea.NewView(strings.Join(out, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true // so it reads the run as it's shown, and not while it's hidden
	return v
}

// draw is a line with the bar the cursor's change has down its side, and the
// selected background on that change's own line.
func (m *Model) draw(l line) string {
	if l.change < 0 {
		return l.text
	}
	if l.change != m.cur {
		return "  " + l.text
	}
	bar := m.style("text").Render("▎")
	if !l.head {
		return bar + " " + l.text
	}
	bg := lipgloss.NewStyle().Background(m.colour("selected"))
	s := ansi.Truncate(bar+" "+l.text, max(m.w, 1), "…")
	s += strings.Repeat(" ", max(m.w-ansi.StringWidth(s), 0))
	return background(s, bg)
}

// background is s, which has colours of its own, on st's background: each
// reset in it would end the background too, so it's started again after.
func background(s string, st lipgloss.Style) string {
	on, off, ok := strings.Cut(st.Render("x"), "x")
	if !ok || on == "" {
		return s
	}
	return on + strings.ReplaceAll(s, off, off+on) + off
}
