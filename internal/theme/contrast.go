package theme

import (
	"image/color"
	"math"
)

// ReadableRatio is the least contrast text needs with what's behind it.
const ReadableRatio = 4.5

// middling is the brightness above which black reads better than white.
const middling = 0.18

// Contrast is how far a and b are apart in brightness, from 1 to 21, as the
// web's guidelines measure it.
func Contrast(a, b color.Color) float64 {
	x, y := brightness(a), brightness(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func brightness(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	part := func(v uint32) float64 {
		x := float64(v>>8) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*part(r) + 0.7152*part(g) + 0.0722*part(b)
}

// Readable is c, lighter on a dark background and darker on a light one by as
// much as it takes to read on it. Red, green and blue move together, so it
// still looks like c.
func Readable(c, on color.Color) color.Color {
	step := 4
	if brightness(on) > middling {
		step = -4
	}
	r, g, b, _ := c.RGBA()
	at := func(v uint32, by int) uint8 { return uint8(max(min(int(v>>8)+by, 255), 0)) }
	for by := 0; Contrast(c, on) < ReadableRatio && by > -256 && by < 256; {
		by += step
		c = color.RGBA{R: at(r, by), G: at(g, by), B: at(b, by), A: 255}
	}
	return c
}

// IsLight reports whether t is dark words on a light background.
func IsLight(t Theme) bool { return brightness(t.Background) > brightness(t.Text) }
