// Package reader is the page something opens on to be read: a card of the
// board, a post of the forum. It has the title, a few lines of facts, and the
// text laid out as markdown, scrolled by the keys and the wheel. Both views
// use it, so opening, reading and going back are the same in each.
//
// The view that shows it keeps the keys that do something to what is open, and
// these are the same in each: esc or a click on "esc ×" goes back to where it
// was opened from, left and right (h and l) open the one before and after.
package reader

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/side/draw"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

const (
	// closeLabel is what a click goes back on, as InOut's own pages have it.
	closeLabel = "esc ×"
	// widest is the most cells a line of text takes: longer ones are hard to
	// follow back to the start of the next.
	widest = 100
	// margin is the cells left empty on each side.
	margin = 1
	// leastText is the fewest rows of text worth keeping the heading still
	// for. With less room it scrolls with the text.
	leastText = 4
	// formatWait is how long a text has to be formatted before it is shown as
	// it is.
	formatWait = 150 * time.Millisecond
)

// Page is what is open.
type Page struct {
	ID     string   // which one: the same ID again keeps the place in the text
	Tag    string   // drawn before the title, such as a card's id
	Title  string   // any text: it is made safe to draw
	Struck bool     // the title is struck out: it was taken back
	Facts  []string // the lines under the title, already styled and safe
	Text   string   // markdown, any text
	Empty  string   // said when there is no Text
}

// View shows a Page.
type View struct {
	text, muted, border, hot lipgloss.Style
	styles                   draw.Styles

	page Page
	doc  *draw.Doc
	top  int // the first row of what scrolls that shows

	w, h        int
	head, body  []string // the heading, and the text, at width w; head is empty when it scrolls
	laid, drawn bool     // whether those are right, and rows is
	rows        []string
	factsAt     int  // the row of the first fact, counted from the heading's
	lit         bool // the pointer is on the way back
}

// New is an empty View in the colours InOut gives a tab's program, by name as
// #rrggbb. One missing is the terminal's own.
func New(colours map[string]string) *View {
	v := &View{}
	v.SetColours(colours)
	return v
}

// SetColours has what's open drawn in colours from now on, scrolled as it is.
func (v *View) SetColours(colours map[string]string) {
	style := func(fg, bg string) lipgloss.Style {
		s := lipgloss.NewStyle()
		if c := colours[fg]; c != "" {
			s = s.Foreground(lipgloss.Color(c))
		}
		if c := colours[bg]; c != "" {
			s = s.Background(lipgloss.Color(c))
		}
		return s
	}
	v.text, v.muted, v.border, v.hot = style("text", ""), style("muted", ""), style("border", ""), style("text", "hover")
	v.styles = draw.Styles{Text: v.text, Muted: v.muted, Heading: v.text.Bold(true), Code: style("text", "raised")}
	if v.doc != nil {
		v.doc = v.format(v.page.Text)
	}
	v.laid = false
}

// Open shows p. The one already open, by its ID, stays where it was scrolled
// to, and costs nothing when it hasn't changed.
func (v *View) Open(p Page) {
	if p.ID != v.page.ID {
		v.top, v.lit = 0, false
	} else if v.doc != nil && p.Tag == v.page.Tag && p.Title == v.page.Title && p.Struck == v.page.Struck && p.Text == v.page.Text && p.Empty == v.page.Empty {
		if !slices.Equal(p.Facts, v.page.Facts) {
			v.page.Facts = slices.Clone(p.Facts)
			v.laid = false
		}
		return
	}
	if v.doc == nil || p.Text != v.page.Text {
		v.doc = v.format(p.Text)
	}
	p.Facts = slices.Clone(p.Facts)
	v.page, v.laid = p, false
}

// format reads text as markdown, or as it is when that takes too long.
func (v *View) format(text string) *draw.Doc {
	view, err := side.New("text", keepBreaks(text), side.Markdown, time.Time{})
	if err != nil { // too long: only the start of it
		view, _ = side.New("text", text[:min(len(text), side.MaxText)], side.Text, time.Time{})
	}
	ctx, cancel := context.WithTimeout(context.Background(), formatWait)
	defer cancel()
	doc, err := draw.Parse(ctx, view, v.styles)
	if err != nil {
		return draw.Plain(view, v.styles, "")
	}
	return doc
}

// keepBreaks has each line of text end where it does. Markdown runs the lines
// of a paragraph together, but these are typed as notes, where a new line is
// meant as one. Two spaces at the end of a line say so.
func keepBreaks(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	lines := strings.Split(text, "\n")
	fence := ""
	for i, l := range lines {
		in := strings.TrimLeft(l, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(in, fence) && strings.Trim(in, fence[:1]+" ") == "" {
				fence = ""
			}
		case strings.HasPrefix(in, "```"), strings.HasPrefix(in, "~~~"):
			fence = in[:len(in)-len(strings.TrimLeft(in, in[:1]))]
		case strings.TrimSpace(l) != "" && i < len(lines)-1:
			lines[i] = strings.TrimRight(l, " ") + "  "
		}
	}
	return strings.Join(lines, "\n")
}

// Key scrolls the text for a key that does, and reports whether k is one. vim
// says whether vim's keys are on.
func (v *View) Key(k string, vim bool) bool {
	if vim {
		switch k {
		case "j":
			k = "down"
		case "k":
			k = "up"
		case "ctrl+d":
			k = "pgdown"
		case "ctrl+u":
			k = "pgup"
		case "g":
			k = "home"
		case "G":
			k = "end"
		}
	}
	v.lay()
	switch k {
	case "down":
		v.scroll(1)
	case "up":
		v.scroll(-1)
	case "pgdown", "space":
		v.scroll(max(v.room()-2, 1))
	case "pgup", "shift+space":
		v.scroll(-max(v.room()-2, 1))
	case "home":
		v.scroll(-len(v.body))
	case "end":
		v.scroll(len(v.body))
	default:
		return false
	}
	return true
}

// Wheel scrolls the text for a turn of the mouse's wheel.
func (v *View) Wheel(b tea.MouseButton) {
	v.lay()
	switch b {
	case tea.MouseWheelUp:
		v.scroll(-wheelstep.Lines())
	case tea.MouseWheelDown:
		v.scroll(wheelstep.Lines())
	}
}

// Top is how many rows of the page have gone off the top.
func (v *View) Top() int { return v.top }

// ScrollTo has n rows of the page off the top, as far as it goes.
func (v *View) ScrollTo(n int) { v.top, v.laid = n, false }

func (v *View) scroll(by int) {
	was := v.top
	v.top += by
	v.clamp()
	v.drawn = v.drawn && v.top == was
}

func (v *View) clamp() { v.top = max(min(v.top, len(v.body)-v.room()), 0) }

// room is the rows what scrolls has: all but the heading and the line at the
// bottom.
func (v *View) room() int { return max(v.h-len(v.head)-1, 0) }

// Scrolls reports whether there is more text than shows.
func (v *View) Scrolls() bool {
	v.lay()
	return len(v.body) > v.room()
}

// OnClose reports whether x, y, in the cells of Rows, is on the way back.
func (v *View) OnClose(x, y int) bool {
	v.lay()
	return v.headRow(y) == 0 && x >= v.w-margin-ansi.StringWidth(closeLabel) && x < v.w-margin
}

// FactAt is the fact and the cell of it at x, y, ok only on one.
func (v *View) FactAt(x, y int) (fact, cell int, ok bool) {
	v.lay()
	r := v.headRow(y)
	if r < 0 {
		return 0, 0, false
	}
	fact, cell = r-v.factsAt, x-margin
	return fact, cell, fact >= 0 && fact < len(v.page.Facts) && cell >= 0
}

// headRow is the row of the heading at row y, or -1.
func (v *View) headRow(y int) int {
	if len(v.head) == 0 && y >= 0 && y < v.room() {
		y += v.top // the heading scrolls
	}
	if y < 0 || y > v.factsAt+len(v.page.Facts) {
		return -1
	}
	return y
}

// Point is the pointer moving to x, y. It reports whether that changed what
// is lit.
func (v *View) Point(x, y int) bool {
	lit := v.OnClose(x, y)
	if lit == v.lit {
		return false
	}
	v.lit, v.laid = lit, false
	return true
}

// Rows is the page in w cells by h rows, each row alone as wide or less. The
// last is a line that says how much more there is.
func (v *View) Rows(w, h int) []string {
	if w != v.w || h != v.h {
		v.w, v.h, v.laid = w, h, false
	}
	v.lay()
	if v.drawn {
		return v.rows
	}
	rows := slices.Clone(v.head)
	end := min(v.top+v.room(), len(v.body))
	rows = append(rows, v.body[v.top:end]...)
	for len(rows) < h-1 {
		rows = append(rows, "")
	}
	rows = append(rows, v.foot(len(v.body)-end))
	v.rows, v.drawn = rows[:max(min(len(rows), h), 0)], true
	return v.rows
}

// foot is the line at the bottom, with how many rows are under it.
func (v *View) foot(more int) string {
	label := ""
	switch {
	case more == 1:
		label = " ↓ 1 more line "
	case more > 1:
		label = fmt.Sprintf(" ↓ %d more lines ", more)
	}
	label = ansi.Truncate(label, max(v.w-2, 0), "")
	left := min(2, v.w)
	return v.border.Render(strings.Repeat("─", max(left, 0))) + v.muted.Render(label) +
		v.border.Render(strings.Repeat("─", max(v.w-left-ansi.StringWidth(label), 0)))
}

// lay makes the heading and the text for the size and page there are now.
func (v *View) lay() {
	if v.laid {
		return
	}
	v.laid, v.drawn = true, false
	pad := strings.Repeat(" ", margin)
	inner := max(v.w-2*margin, 1)

	tag := oneLine(v.page.Tag)
	if tag != "" {
		tag += "  "
	}
	indent := ansi.StringWidth(tag)
	closing := ansi.StringWidth(closeLabel)
	title := strings.Split(ansi.Wrap(oneLine(v.page.Title), max(min(inner-indent-closing-2, widest), 1), ""), "\n")
	heading := v.styles.Heading.Strikethrough(v.page.Struck)
	var head []string
	for i, l := range title {
		if i > 0 {
			head = append(head, pad+strings.Repeat(" ", indent)+heading.Render(l))
			continue
		}
		way := v.muted
		if v.lit {
			way = v.hot
		}
		gap := max(inner-indent-ansi.StringWidth(l)-closing, 1)
		head = append(head, pad+v.muted.Render(tag)+heading.Render(l)+strings.Repeat(" ", gap)+way.Render(closeLabel))
	}
	v.factsAt = len(head)
	for _, f := range v.page.Facts {
		head = append(head, pad+ansi.Truncate(f, inner, "…"))
	}
	head = append(head, v.border.Render(strings.Repeat("─", max(v.w, 0))))
	for i := range head {
		head[i] = ansi.Truncate(head[i], max(v.w, 0), "")
	}

	wide := min(inner, widest)
	v.body = nil
	if v.doc != nil {
		for _, l := range v.doc.Lay(wide).Lines {
			// Code and tables come wider than asked. Here they go on under
			// themselves, so nothing is out of sight.
			for from, all := 0, ansi.StringWidth(l); ; from += wide {
				if all <= wide {
					v.body = append(v.body, pad+l)
					break
				}
				v.body = append(v.body, pad+ansi.Cut(l, from, min(from+wide, all)))
				if from+wide >= all {
					break
				}
			}
		}
	}
	if len(v.body) == 0 && v.page.Empty != "" {
		v.body = []string{pad + v.muted.Render(ansi.Truncate(v.page.Empty, inner, "…"))}
	}
	v.head = head
	if v.h-len(head)-1 < leastText {
		v.head, v.body = nil, append(head, v.body...)
	}
	v.clamp()
}

// oneLine is s safe to draw on one line.
func oneLine(s string) string {
	view, err := side.New("text", s, side.Text, time.Time{})
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(view.Text), " ")
}
