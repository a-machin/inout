package theme

// This file works a whole theme out from its seven key colours. It takes
// today's dark or light as its model: a surface is as far from the
// background as the model's is, a tint as strong, and every colour words are
// drawn in is then moved lighter or darker until it reads on all it's drawn
// on. It is only run when a theme is read, never while drawing.

import (
	"image/color"
	"math"
)

// The key colours, by their names in a theme file.
const (
	keyBackground = "background"
	keyText       = "text"
	keyAccent     = "accent"
	keyNeedsYou   = "needsYou"
	keyWorking    = "working"
	keyDone       = "done"
	keyError      = "error"
)

// keyNames is every key colour, in the order they're listed in.
var keyNames = []string{keyBackground, keyText, keyAccent, keyNeedsYou, keyWorking, keyDone, keyError}

// slot is the colour of t with a name in a theme file, nil for none. The
// accent is Focus, and what plugins call the accent is pluginAccent.
func (t *Theme) slot(name string) *color.Color {
	switch name {
	case keyBackground:
		return &t.Background
	case keyText:
		return &t.Text
	case keyAccent:
		return &t.Focus
	case keyNeedsYou:
		return &t.NeedsYou
	case keyWorking:
		return &t.Working
	case keyDone:
		return &t.Done
	case keyError:
		return &t.Red
	case "surface":
		return &t.Surface
	case "raised":
		return &t.Raised
	case "border":
		return &t.Border
	case "muted":
		return &t.Muted
	case "pluginAccent":
		return &t.Accent
	case "selected":
		return &t.Selected
	case "highlight":
		return &t.Highlight
	case "copyBadge":
		return &t.CopyBadge
	case "running":
		return &t.Running
	case "look":
		return &t.Look
	case "plan":
		return &t.Plan
	case "bar":
		return &t.Bar
	case "button":
		return &t.Button
	case "keyCap":
		return &t.KeyCap
	case "came":
		return &t.Came
	case "gone":
		return &t.Gone
	case "waits":
		return &t.Waits
	case "hover":
		return &t.Hover
	case "hoverRow":
		return &t.HoverRow
	case "open":
		return &t.Open
	}
	return nil
}

// madeFrom is every colour that isn't a key one, and the key colours it is
// worked out from. An override goes when one of those changes in a file that
// extends the one it's in.
var madeFrom = map[string][]string{
	"surface": {keyBackground}, "raised": {keyBackground}, "border": {keyBackground},
	"selected": {keyBackground}, "bar": {keyBackground}, "button": {keyBackground},
	"keyCap": {keyBackground}, "hover": {keyBackground}, "hoverRow": {keyBackground},
	"muted": {keyBackground, keyText}, "plan": {keyBackground}, "symbols": {keyBackground},
	"pluginAccent": {keyBackground, keyNeedsYou}, "highlight": {keyBackground, keyNeedsYou},
	"look": {keyBackground, keyNeedsYou}, "waits": {keyBackground, keyNeedsYou},
	"running": {keyBackground, keyWorking}, "copyBadge": {keyBackground, keyWorking},
	"came": {keyBackground, keyDone}, "gone": {keyBackground, keyError},
	"open": {keyBackground, keyAccent},
}

// spec is what a theme's files say, read: colours by name.
type spec struct {
	colours   map[string]color.Color
	overrides map[string]color.Color
	symbols   []color.Color // nil when they're to be worked out
	// theirs is the overrides from a file of the person's, which are used as
	// they are. A shipped file's is moved like any other colour when the
	// person has changed what it's drawn on.
	theirs map[string]bool
}

// neutral and tinted are the surfaces: one the background's own hue, the
// other a key colour's.
var neutral = []string{"surface", "raised", "border", "selected", "bar", "button", "keyCap", "hover", "hoverRow"}

var tinted = []struct{ name, key string }{
	{"open", keyAccent}, {"waits", keyNeedsYou}, {"highlight", keyNeedsYou}, {"came", keyDone}, {"gone", keyError},
}

// rows are the backgrounds any words can be on. drawnOn adds what only some
// colours are drawn on. The two are what the contrast tests go by.
var rows = []string{keyBackground, "surface", "raised", "bar", "selected", "open", "waits", "button", "hoverRow"}

var drawnOn = map[string][]string{
	keyAccent: {"keyCap"}, keyDone: {"came"}, keyError: {"gone"}, keyText: {"highlight", "hover"}, "muted": {"highlight"},
}

// words are the colours things are written in, the symbols aside.
var words = []string{keyText, "muted", keyAccent, keyNeedsYou, keyWorking, keyDone, keyError, "running", "copyBadge", "look", "plan", "pluginAccent"}

// tellApart are the colours that each say something on their own, and
// apartBy how different two must look for that.
var tellApart = []string{keyAccent, keyNeedsYou, keyWorking, keyDone, keyError}

const apartBy = 0.08

// textRatio is the least contrast ordinary words have, where there's room for
// it, on every row. It's more than the rest need so muted ones still look muted.
const textRatio = 6

// farBy is how far a colour can move to be readable without the person being
// told. The yellow of a light theme moves 0.2.
const farBy = 0.3

// roomy is the least contrast black or white has with the furthest surface
// before the surfaces go the other way, away from the words.
const roomy = 7.5

// make is the theme s says, and what a person should know about it.
func (s spec) make() (Theme, []remark) {
	var said []remark
	bg := s.colours[keyBackground]
	// Whether the words are the dark ones is up to the background: on one this
	// bright white can't be read, and on a darker one black can't.
	light := brightness(bg) > middling
	model, far := Default(), white
	if light {
		model, far = Light(), black
	}

	t := Theme{Edge: model.Edge, Background: bg, Paint: true}
	// How big the steps between surfaces are: smaller with less room between
	// the background and the words, and towards the words while there's some.
	room := math.Log(Contrast(far, bg)) / math.Log(Contrast(far, model.Background))
	dir := room * room
	if Contrast(far, bg)/Contrast(model.Selected, model.Background) < roomy {
		dir = -1
	}
	if light {
		dir = -dir
	}
	from, was := toLCH(bg), toLCH(model.Background)
	step := func(name string, c lch) color.Color {
		by := Contrast(*model.slot(name), model.Background)
		return c.asBrightAs((brightness(bg)+0.05)*math.Pow(by, dir) - 0.05)
	}
	set := func(name string, c color.Color) {
		if o := s.overrides[name]; o != nil {
			c = o
		}
		*t.slot(name) = c
	}
	for _, name := range neutral {
		m := toLCH(*model.slot(name))
		set(name, step(name, lch{c: max(from.c+(m.c-was.c)*min(from.c/was.c, 1), 0), h: from.h}))
	}
	// A key colour the file leaves out is the model's.
	key := func(name string) color.Color {
		if c := s.colours[name]; c != nil {
			return c
		}
		return *model.slot(name)
	}
	for _, x := range tinted {
		// The background with as much of the key colour in it as the model has.
		much := aside(*model.slot(x.name), model.Background) / toLCH(*model.slot(x.key)).c
		_, ka, kb := lab(key(x.key))
		_, ba, bb := lab(bg)
		ca, cb := ba+ka*much, bb+kb*much
		set(x.name, step(x.name, lch{c: math.Hypot(ca, cb), h: math.Atan2(cb, ca)}))
	}

	// The words, each moved until it reads on everything it's drawn on.
	fit := func(name string, c color.Color) {
		if o := s.overrides[name]; o != nil && !s.theirs[name] {
			c = o
		} else if o != nil {
			*t.slot(name) = o
			if on, by := t.worst(name, o); by < ReadableRatio {
				said = append(said, remark{"overrides." + name, hex(o) + " is hard to read on " + on + ", where it's drawn as you gave it"})
			}
			return
		}
		got, ok := fitted(c, far, t.behind(name), ReadableRatio)
		if name == keyText && ok {
			got, ok = fitted(got, far, t.behind(""), textRatio)
		}
		if !ok || apart(c, got) > farBy {
			said = append(said, remark{"colours." + name, hex(c) + " can't be read on this theme's backgrounds, so it's drawn as " + hex(got)})
		}
		*t.slot(name) = got
	}
	for _, name := range keyNames[1:] {
		fit(name, key(name))
	}
	fit("muted", between(bg, t.Text, math.Pow(Contrast(t.Text, bg), math.Log(Contrast(model.Muted, model.Background))/math.Log(Contrast(model.Text, model.Background)))))
	fit("running", t.Working)
	fit("copyBadge", t.Working)
	fit("look", t.NeedsYou)
	fit("plan", model.Plan)
	// What plugins call the accent is a neighbour of needs you, not the same.
	near, a, n := toLCH(t.NeedsYou), toLCH(model.Accent), toLCH(model.NeedsYou)
	near.l, near.c, near.h = near.l+a.l-n.l, near.c*a.c/n.c, near.h+a.h-n.h
	fit("pluginAccent", near.colour())
	for i := range t.Symbols {
		c := model.Symbols[i]
		if s.symbols != nil {
			c = s.symbols[i]
		}
		if !s.theirs["symbols"] {
			t.Symbols[i], _ = fitted(c, far, t.behind("symbols"), ReadableRatio)
			continue
		}
		t.Symbols[i] = c
		if on, by := t.worst("symbols", c); by < ReadableRatio {
			said = append(said, remark{"overrides.symbols", hex(c) + " is hard to see on " + on + ", where it's drawn as you gave it"})
		}
	}

	t.Hardest = t.Background
	for _, name := range rows {
		if c := *t.slot(name); Contrast(far, c) < Contrast(far, t.Hardest) {
			t.Hardest = c
		}
	}
	for i, a := range tellApart {
		for _, b := range tellApart[i+1:] {
			if apart(*t.slot(a), *t.slot(b)) < apartBy {
				said = append(said, remark{"colours." + b, a + " and " + b + " are hard to tell apart"})
			}
		}
	}
	return t, said
}

var black, white color.Color = color.RGBA{A: 255}, color.RGBA{255, 255, 255, 255}

// remark is something to tell the person about the value at key.
type remark struct{ key, text string }

// behind is every colour the words called name are drawn on, or for "" those
// any words are.
func (t *Theme) behind(name string) []color.Color {
	var out []color.Color
	for _, on := range append(drawnOn[name], rows...) {
		out = append(out, *t.slot(on))
	}
	return out
}

// worst is the background c, the words called name, reads worst on.
func (t *Theme) worst(name string, c color.Color) (on string, by float64) {
	by = 22
	for _, n := range append(drawnOn[name], rows...) {
		if got := Contrast(c, *t.slot(n)); got < by {
			on, by = n, got
		}
	}
	return on, by
}

// fitted is c, as much nearer to far's lightness (black or white) as it
// takes to have contrast want with all of on, its hue kept, or as much as
// far has when that's less. When not even far can be read, it is black or
// white, whichever reads better, and ok is false.
func fitted(c, far color.Color, on []color.Color, want float64) (got color.Color, ok bool) {
	least := func(c color.Color) float64 {
		by := 22.0
		for _, b := range on {
			by = min(by, Contrast(c, b))
		}
		return by
	}
	want = max(min(want, least(far)), ReadableRatio)
	if least(c) >= want {
		return c, true
	}
	if least(far) < ReadableRatio {
		other := black
		if brightness(far) == 0 {
			other = white
		}
		if least(other) > least(far) {
			far = other
		}
		return far, false
	}
	at := toLCH(c)
	bad, good := at.l, 0.0
	if brightness(far) > 0.5 {
		good = 1
	}
	got = far
	for range 16 {
		at.l = (bad + good) / 2
		if try := at.colour(); least(try) >= want {
			good, got = at.l, try
		} else {
			bad = at.l
		}
	}
	return got, true
}

// asBrightAs is c at the lightness that has a brightness, as contrast
// measures it.
func (c lch) asBrightAs(want float64) color.Color {
	low, high := 0.0, 1.0
	for range 16 {
		c.l = (low + high) / 2
		if brightness(c.colour()) < want {
			low = c.l
		} else {
			high = c.l
		}
	}
	return c.colour()
}

// between is the colour on the way from bg to text that has contrast by
// with bg.
func between(bg, text color.Color, by float64) color.Color {
	al, aa, ab := lab(bg)
	bl, ba, bb := lab(text)
	low, high := 0.0, 1.0
	got := text
	for range 16 {
		k := (low + high) / 2
		a, b := aa+(ba-aa)*k, ab+(bb-ab)*k
		try := lch{al + (bl-al)*k, math.Hypot(a, b), math.Atan2(b, a)}.colour()
		if Contrast(try, bg) >= by {
			high, got = k, try
		} else {
			low = k
		}
	}
	return got
}
