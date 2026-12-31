package pane

import (
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// How the strip and the decisions tab look, the parts they share: the fills,
// key caps, buttons, and what lights up under the pointer.
//
// A piece of a line with Press is a button: a click on it is that key, so
// nothing is only for the mouse. A piece or a line with Zone lights up as one
// while the pointer is over any of it.

// The fills behind text, by the names InOut's theme has for them.
const (
	fillButton   = "button"
	fillCap      = "key_cap"
	fillHover    = "hover"     // a button or a chosen row under the pointer
	fillHoverRow = "hover_row" // any other row under it
	fillBand     = "highlight" // the option or row the user is on
)

// inOuts is those of InOut's own colours (its internal/theme/theme.go) that it
// doesn't tell a plugin, on its dark background and its light one. One it does
// tell is used instead.
var inOuts = map[string]struct{ dark, light string }{
	fillButton:   {"#282b3b", "#dcdfeb"},
	fillCap:      {"#35394f", "#cbd0e1"},
	fillHover:    {"#4a5070", "#b9c0da"},
	fillHoverRow: {"#232636", "#e6e9f3"},
}

func (t Theme) fill(name string) color.Color {
	own, ok := inOuts[name]
	if t[name] != "" || !ok || t["background"] == "" {
		return t.colour(name)
	}
	if dark(t["background"]) {
		return lipgloss.Color(own.dark)
	}
	return lipgloss.Color(own.light)
}

// dark is whether text on background, #rrggbb, is the light one.
func dark(background string) bool {
	r, g, b, _ := lipgloss.Color(background).RGBA()
	return 299*r+587*g+114*b < 1000*0x8000
}

// background is what a style is drawn on, if anything.
func (t Theme) background(s Style) (color.Color, bool) {
	switch {
	case s.Hover && (s.Fill != "" || s.Selected || s.Faded):
		return t.fill(fillHover), true
	case s.Hover:
		return t.fill(fillHoverRow), true
	case s.Fill != "":
		return t.fill(s.Fill), true
	case s.Selected:
		return t.fill(fillBand), true
	case s.Faded:
		return t.fill(fillButton), true
	}
	return lipgloss.NoColor{}, false
}

// keyCap is a key drawn as a cap, such as h on the strip's tab row.
func keyCap(key string) Seg {
	return Seg{Text: " " + key + " ", Style: Style{Colour: "suggestion", Fill: fillCap}}
}

// band is l, the row of the option the user is on, as a filled band width columns
// across.
func band(l Line, width int) Line {
	l = padLine(l, width)
	segs := make([]Seg, len(l.Segs))
	for i, s := range l.Segs {
		s.Style.Selected = true
		segs[i] = s
	}
	l.Segs = segs
	return l
}

// button is what a click on it does in words, then its key on a cap, and the
// key it presses. A button with no key names none, while the keys are
// elsewhere.
type button struct{ words, key, press string }

func (b button) segs(roomy bool) []Seg {
	words, key := Style{Fill: fillButton}, Style{Colour: "suggestion", Fill: fillCap}
	segs := []Seg{{Text: " " + b.words + " ", Style: words}}
	switch {
	case b.key == "":
	case roomy:
		segs = append(segs, Seg{Text: " " + b.key + " ", Style: key})
	default:
		segs = []Seg{{Text: b.words + " ", Style: words}, {Text: b.key, Style: key}}
	}
	if b.key == "" && !roomy {
		segs[0].Text = b.words
	}
	for i := range segs {
		segs[i].Press = b.press
	}
	return segs
}

// shorter is a button's words where a row of them is short of room.
var shorter = map[string]string{
	"Talk it through with Claude": "Talk",
	"Your own answer":             "Own answer",
	"Type your answer":            "Answer",
}

// buttonRow is bs on one row, then after, with space in and between them when
// width has room for it. Short of room it is the words alone, then fewer
// words, and then it's cut.
func buttonRow(bs []button, after []Seg, width int) Line {
	var l Line
	for _, how := range []struct{ roomy, short bool }{{true, false}, {false, false}, {false, true}} {
		roomy := how.roomy
		l = Line{}
		for i, b := range bs {
			if s := shorter[b.words]; how.short && s != "" {
				b.words = s
			}
			if i > 0 {
				l.Segs = append(l.Segs, Seg{Text: "  "})
			}
			l.Segs = append(l.Segs, b.segs(roomy)...)
		}
		l.Segs = append(l.Segs, after...)
		if DisplayWidth(l.Text()) <= width {
			break
		}
	}
	return cutLine(l, width)
}

// keyLine is keys and what each does on one row: caps with space round them
// when they fit in width, else the keys as words with dots between.
func keyLine(hs []Hint, width int) Line {
	var l, tight Line
	for i, h := range hs {
		if i > 0 {
			l.Segs = append(l.Segs, Seg{Text: "  "})
			tight.Segs = append(tight.Segs, Seg{Text: " · ", Style: Style{Dim: true}})
		}
		c := keyCap(h.Key)
		c.Press = h.Press
		label := Seg{Text: " " + h.Label, Style: Style{Dim: true}, Press: h.Press}
		l.Segs = append(l.Segs, c, label)
		tight.Segs = append(tight.Segs, Seg{Text: h.Key, Style: Style{Colour: "suggestion"}, Press: h.Press}, label)
	}
	if DisplayWidth(l.Text()) > width {
		return cutLine(tight, width)
	}
	return l
}

// keyRows is keyLine over as many rows as it takes: caps when they all fit on
// one, else the keys as words, so no key is cut.
func keyRows(hs []Hint, width int) []Line {
	var out []Line
	for i := 0; i < len(hs); {
		n := len(hs)
		for n > i+1 && tightWidth(hs[i:n]) > width {
			n--
		}
		room := width
		if i > 0 || n < len(hs) {
			room = min(width, tightWidth(hs[i:n])) // all the rows look alike
		}
		out = append(out, keyLine(hs[i:n], room))
		i = n
	}
	return out
}

func tightWidth(hs []Hint) int {
	w := 0
	for i, h := range hs {
		if i > 0 {
			w += 3
		}
		w += DisplayWidth(h.Key + " " + h.Label)
	}
	return w
}

// zone is l lighting up as one, as far as column to.
func zone(l Line, name string, to int) Line {
	l.Zone, l.ZoneTo = name, to
	return l
}

// lightTogether puts pieces in one zone, for a row that shares its line with
// something else.
func lightTogether(segs []Seg, name string) {
	for i := range segs {
		segs[i].Zone = name
	}
}

func (s Seg) zone() string {
	if s.Zone == "" && s.Press != "" {
		return "press:" + s.Press
	}
	return s.Zone
}

// segAt is the piece at column x of row y.
func segAt(lines []Line, x, y int) (Seg, bool) {
	if x < 0 || y < 0 || y >= len(lines) {
		return Seg{}, false
	}
	for _, s := range lines[y].Segs {
		if x -= DisplayWidth(s.Text); x < 0 {
			return s, true
		}
	}
	return Seg{}, false
}

// zoneAt is what is under the pointer at x, y: a piece's own zone, else its
// line's, "" for nothing that lights up.
func zoneAt(lines []Line, x, y int) string {
	if s, ok := segAt(lines, x, y); ok && s.zone() != "" {
		return s.zone()
	}
	if x >= 0 && y >= 0 && y < len(lines) && x < lines[y].ZoneTo {
		return lines[y].Zone
	}
	return ""
}

// pressAt is the key of the button drawn at x, y, "" for none.
func pressAt(lines []Line, x, y int) string {
	s, _ := segAt(lines, x, y)
	return s.Press
}

// inert is lines with no button but those that press one of but: while a box is
// open the others' keys are typed in it. A dead button isn't drawn as one.
func inert(lines []Line, but ...string) []Line {
	out := make([]Line, len(lines))
	for i, l := range lines {
		segs := make([]Seg, len(l.Segs))
		for j, s := range l.Segs {
			if s.Press != "" && !slices.Contains(but, s.Press) {
				s.Press, s.Style = "", Style{Dim: true}
			}
			segs[j] = s
		}
		l.Segs = segs
		out[i] = l
	}
	return out
}

// pointer is the cell the mouse is over, once it has moved. InOut says when it
// leaves with a cell outside the program's own. A key takes it off, so nothing
// stays lit while the user types.
type pointer struct {
	x, y int
	on   bool
}

// lit is lines with what is under the pointer lit up.
func (p pointer) lit(lines []Line) []Line {
	if !p.on {
		return lines
	}
	over := zoneAt(lines, p.x, p.y)
	if over == "" {
		return lines
	}
	out := make([]Line, len(lines))
	for i, l := range lines {
		out[i] = light(l, over)
	}
	return out
}

func light(l Line, over string) Line {
	whole := l.Zone == over
	if whole && DisplayWidth(l.Text()) < l.ZoneTo {
		l = padLine(l, l.ZoneTo)
	}
	segs := make([]Seg, 0, len(l.Segs)+1)
	x := 0
	for _, s := range l.Segs {
		w := DisplayWidth(s.Text)
		if s.zone() == over || whole && s.zone() == "" && x < l.ZoneTo {
			s.Style.Hover = true
		}
		segs = append(segs, s)
		x += w
	}
	l.Segs = segs
	return l
}

// keyPress is k as the user pressing it, for a click on a button.
func keyPress(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "shift+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	case "shift+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

// groupsApart is a list with a blank row over each heading but the first, a
// heading being a row the ring can't land on. It's as it was when that isn't
// all in room rows.
func groupsApart(lines []Line, room int) []Line {
	var out []Line
	for i, l := range lines {
		if i > 0 && l.Key == "" && lines[i-1].Key != "" {
			out = append(out, Line{})
		}
		out = append(out, l)
	}
	if len(out) > room {
		return lines
	}
	return out
}

// questionGaps is where a question has space, the most wanted first.
var questionGaps = []string{optKey(1), actsRow}

// spaced is lines with a blank row before each named row in turn, for as many
// as fit in room rows, so nothing is lost to the space.
func spaced(lines []Line, room int, before ...string) []Line {
	for _, name := range before {
		if len(lines) >= room {
			break
		}
		for i, l := range lines {
			if l.Name == name && i > 0 && strings.TrimSpace(lines[i-1].Text()) != "" {
				lines = append(append(append([]Line(nil), lines[:i]...), Line{}), lines[i:]...)
				break
			}
		}
	}
	return lines
}
