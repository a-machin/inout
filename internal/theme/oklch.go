package theme

// This file is colour as lightness, chroma (how strong) and hue in OKLCH,
// where equal steps look equal and a colour can be made lighter without its
// hue moving. See https://bottosson.github.io/posts/oklab.

import (
	"image/color"
	"math"
)

type lch struct{ l, c, h float64 }

func rgb8(c color.Color) (r, g, b float64) {
	x, y, z, _ := c.RGBA()
	return float64(x>>8) / 255, float64(y>>8) / 255, float64(z>>8) / 255
}

// lab is c in OKLab, where the distance between two colours is how
// different they look.
func lab(col color.Color) (l, a, b float64) {
	line := func(x float64) float64 {
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, bl := rgb8(col)
	r, g, bl = line(r), line(g), line(bl)
	x := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*bl)
	y := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*bl)
	z := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*bl)
	return 0.2104542553*x + 0.7936177850*y - 0.0040720468*z,
		1.9779984951*x - 2.4285922050*y + 0.4505937099*z,
		0.0259040371*x + 0.7827717662*y - 0.8086757660*z
}

func toLCH(col color.Color) lch {
	l, a, b := lab(col)
	return lch{l, math.Hypot(a, b), math.Atan2(b, a)}
}

// linear is c as linear red, green and blue, outside 0 to 1 when the screen
// can't show it.
func (c lch) linear() [3]float64 {
	a, b := c.c*math.Cos(c.h), c.c*math.Sin(c.h)
	x := c.l + 0.3963377774*a + 0.2158037573*b
	y := c.l - 0.1055613458*a - 0.0638541728*b
	z := c.l - 0.0894841775*a - 1.2914855480*b
	x, y, z = x*x*x, y*y*y, z*z*z
	return [3]float64{
		4.0767416621*x - 3.3077115913*y + 0.2309699292*z,
		-1.2684380046*x + 2.6097574011*y - 0.3413193965*z,
		-0.0041960863*x - 0.7034186147*y + 1.7076147010*z,
	}
}

func (c lch) shows() bool {
	for _, v := range c.linear() {
		if v < -0.0005 || v > 1.0005 {
			return false
		}
	}
	return true
}

// colour is c on a screen, less strong when that lightness can't be shown
// as strong as it is.
func (c lch) colour() color.Color {
	c.l = min(max(c.l, 0), 1)
	if !c.shows() {
		low, high := 0.0, c.c
		for range 14 {
			c.c = (low + high) / 2
			if c.shows() {
				low = c.c
			} else {
				high = c.c
			}
		}
		c.c = low
	}
	return fromLinear(c.linear())
}

func fromLinear(rgb [3]float64) color.Color {
	at := func(v float64) uint8 {
		v = min(max(v, 0), 1)
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		return uint8(math.Round(min(v, 1) * 255))
	}
	return color.RGBA{R: at(rgb[0]), G: at(rgb[1]), B: at(rgb[2]), A: 255}
}

// apart is how different two colours look, from 0 to about 1.
func apart(a, b color.Color) float64 {
	al, aa, ab := lab(a)
	bl, ba, bb := lab(b)
	return math.Sqrt((al-bl)*(al-bl) + (aa-ba)*(aa-ba) + (ab-bb)*(ab-bb))
}

// aside is how different two colours are when one's lightness is left out.
func aside(a, b color.Color) float64 {
	_, aa, ab := lab(a)
	_, ba, bb := lab(b)
	return math.Hypot(aa-ba, ab-bb)
}
