package pane

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
)

// The pane draws lines of styled pieces. A piece's colour is named as the
// mod names it, and drawing maps each name to one of
// InOut's theme colours, which a panel is given as INOUT_COLOUR_*.

// Style is how one piece of text looks.
type Style struct {
	// Colour is a mod colour name: suggestion, warning, claude, error,
	// success, subtle, or "" for the text colour.
	Colour   string
	Bold     bool
	Dim      bool
	Selected bool // the ring is on it
	// Faded is the selection of the side the keys aren't on: a calmer fill,
	// with the text as clear as ever.
	Faded bool
	// Label draws the text as a label: the theme's background colour on
	// Colour, as the decision screen draws its kind.
	Label bool
	// Fill is what a button or a key cap is drawn on, and Hover that the
	// pointer is over it (look.go).
	Fill  string
	Hover bool
}

// Seg is one piece of a line.
type Seg struct {
	Text  string
	Style Style
	// Press is the key a click on it presses, and Zone what lights up with
	// it under the pointer: a button is its own (look.go).
	Press, Zone string
}

// Line is one row of the pane. Key is the stop the ring can land on, and
// Hotkeys the keys this line offers (n, o, s, h). Name tells lines apart in
// tests ("under:d1").
type Line struct {
	Key     string
	Name    string
	Hotkeys []string
	Segs    []Seg
	// TextRow is which row of an edit's text it is, from 1, and Foot that it
	// stays in view under whatever scrolls (ownkinds.go).
	TextRow int
	Foot    bool
	// Item is the first row of an order's item, which isn't scrolled out of
	// view without a row saying there's more that way.
	Item bool
	// Zone is what the row lights up with under the pointer, up to column
	// ZoneTo (look.go).
	Zone   string
	ZoneTo int
}

// Text is the line as plain text.
func (l Line) Text() string {
	var b strings.Builder
	for _, s := range l.Segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

func (l *Line) selected() bool {
	for _, s := range l.Segs {
		if s.Style.Selected {
			return true
		}
	}
	return false
}

func plain(text string, st Style) Line { return Line{Segs: []Seg{{Text: text, Style: st}}} }

// kindColour is a kind's own colour; "" is the theme's text colour.
func kindColour(kind string) string {
	switch kind {
	case "choice", kinds.Edit, kinds.Order:
		return "suggestion"
	case "go-ahead":
		return "warning"
	case "finding":
		return "claude"
	case "question":
		return "error"
	}
	return ""
}

// barColour is the bar's colour: by kind while it waits, success once
// answered, dim once sent (or handed to Claude) or parked.
func barColour(d Decision) Style {
	switch d.State {
	case "ready":
		if d.ToldAt != "" {
			// Handed to Claude: it reads as sent.
			return Style{Dim: true}
		}
		return Style{Colour: "success"}
	case "sent", "parked", "superseded", "withdrawn":
		return Style{Dim: true}
	}
	return Style{Colour: kindColour(d.Kind)}
}

// bar is the one-column bar every row draws on the left.
func bar(d Decision) Seg { return Seg{Text: "▌", Style: barColour(d)} }

// themeName is the InOut theme colour a mod colour is drawn in.
var themeName = map[string]string{
	"suggestion": "accent",
	"warning":    "working",
	"claude":     "look",
	"error":      "red",
	"you":        "needs_you",
	"success":    "done",
	"subtle":     "border",
}

// Theme is InOut's colours, keyed as INOUT_COLOUR_<NAME> in lower case.
type Theme map[string]string

// ThemeFrom reads InOut's colours from the environment.
func ThemeFrom(getenv func(string) string) Theme {
	t := Theme{}
	for _, name := range []string{"background", "surface", "raised", "border", "muted", "text", "accent", "selected", "highlight", "running", "needs_you", "working", "done", "look", "red", fillButton, fillCap, fillHover, fillHoverRow} {
		if v := getenv("INOUT_COLOUR_" + strings.ToUpper(name)); v != "" {
			t[name] = v
		}
	}
	return t
}

// modColour is the theme value a mod colour is drawn in. A theme with no red
// draws error in the needs_you colour.
func (t Theme) modColour(mod string) string {
	name := themeName[mod]
	if v := t[name]; v != "" {
		return v
	}
	if mod == "error" {
		return t["needs_you"]
	}
	return ""
}

func (t Theme) colour(name string) color.Color {
	if c := t[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}

// colourOf is a mod colour as a drawable colour.
func (t Theme) colourOf(mod string) color.Color {
	if c := t.modColour(mod); c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}

// render draws one piece in the theme's colours.
func (t Theme) render(s Seg) string {
	st := lipgloss.NewStyle().Foreground(t.colour("text"))
	switch {
	case s.Style.Colour != "":
		st = st.Foreground(t.colourOf(s.Style.Colour))
	case s.Style.Dim:
		st = st.Foreground(t.colour("muted"))
	}
	if s.Style.Bold {
		st = st.Bold(true)
	}
	if bg, ok := t.background(s.Style); ok {
		st = st.Background(bg)
	}
	if s.Style.Label {
		st = st.Foreground(t.colour("background")).Background(t.colourOf(s.Style.Colour))
	}
	return st.Render(s.Text)
}

// Render draws a line, each piece styled on its own so the selected
// background runs the whole row.
func (t Theme) Render(l Line) string {
	var b strings.Builder
	for _, s := range l.Segs {
		b.WriteString(t.render(s))
	}
	return b.String()
}
