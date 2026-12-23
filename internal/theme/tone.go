package theme

// This file is one colour being chosen: as lightness, strength and hue, as
// typed, and the nearest to it that works in a theme.

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// Tone is a colour as dials turn it. Light goes from 0 to 1, Strength from 0
// (grey) to MaxStrength, and Hue is in degrees. A strength the screen can't
// show at that lightness is drawn as strong as it can.
type Tone struct{ Light, Strength, Hue float64 }

// MaxStrength is about as strong as any colour a screen shows.
const MaxStrength = 0.32

// ToneOf is the colour written as hex, #rrggbb.
func ToneOf(hex string) Tone {
	c := toLCH(colourAt(hex))
	h := c.h * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return Tone{Light: c.l, Strength: c.c, Hue: h}
}

// Hex is t as #rrggbb.
func (t Tone) Hex() string {
	return hex(lch{l: t.Light, c: t.Strength, h: t.Hue * math.Pi / 180}.colour())
}

// ReadColour is a colour a person typed, "#88c0d0", "88c0d0" or "#8cd", as
// #rrggbb.
func ReadColour(typed string) (string, error) {
	digits := strings.TrimPrefix(strings.TrimSpace(typed), "#")
	c, err := colourOf([]byte(strconv.Quote("#" + digits)))
	if err != nil {
		return "", fmt.Errorf("%q isn't a colour: type six digits, as #88c0d0", strings.TrimSpace(typed))
	}
	return hex(c), nil
}

// colourAt is a colour written #rrggbb, black when it isn't one.
func colourAt(s string) color.Color {
	c, err := colourOf([]byte(strconv.Quote(s)))
	if err != nil {
		return black
	}
	return c
}

// OnColour is black or white, whichever reads better on a colour written
// #rrggbb.
func OnColour(hex string) color.Color {
	if brightness(colourAt(hex)) > middling {
		return black
	}
	return white
}

// KeyNames is the key colours by their names in a theme file, in the order
// they're listed.
func KeyNames() []string { return append([]string(nil), keyNames...) }

// Alike is each of t's key colours that's hard to tell from others, and which.
func Alike(t Theme) map[string][]string {
	out := map[string][]string{}
	for i, a := range tellApart {
		for _, b := range tellApart[i+1:] {
			if apart(*t.slot(a), *t.slot(b)) < apartBy {
				out[a], out[b] = append(out[a], b), append(out[b], a)
			}
		}
	}
	return out
}

// Nearest is the colour most like t's key colour name that reads on all it's
// drawn on and can be told from the others. ok is false when there's none
// near it, or name is the background or the words, which have no others.
func Nearest(t Theme, name string) (near string, ok bool) {
	var others []color.Color
	mine := false
	for _, n := range tellApart {
		if n == name {
			mine = true
		} else {
			others = append(others, *t.slot(n))
		}
	}
	if !mine {
		return "", false
	}
	// A little over what's needed, as the tinted rows move with the colour.
	const readable, clear = ReadableRatio + 0.1, apartBy + 0.005
	behind := t.behind(name)
	at := *t.slot(name)
	from := toLCH(at)
	best := 1.0
	works := func(c color.Color) bool {
		for _, o := range others {
			if apart(c, o) < clear {
				return false
			}
		}
		for _, b := range behind {
			if Contrast(c, b) < readable {
				return false
			}
		}
		return true
	}
	for light := -0.3; light <= 0.3; light += 0.02 {
		for _, strong := range []float64{1, 0.8, 0.6, 1.25} {
			for turn := -90.0; turn <= 90; turn += 5 {
				c := lch{l: from.l + light, c: from.c * strong, h: from.h + turn*math.Pi/180}.colour()
				if by := apart(c, at); by < best && works(c) {
					best, near = by, hex(c)
				}
			}
		}
	}
	return near, near != ""
}
