package app

// This file is choosing one colour: three dials, for its hue, lightness and
// strength. Each cell of a dial is the colour you'd have with it there, so a
// dial is something to click as well as to turn with the keys.

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
)

const (
	dialHue = iota
	dialLight
	dialStrength
	dials

	dialCells  = 24 // the cells of a dial
	dialLabelW = 11 // its name, before them
)

var dialNames = [dials]string{"Hue", "Lightness", "Strength"}

// colourDials is a colour being chosen. What it draws is worked out when the
// colour changes, never while drawing.
type colourDials struct {
	tone  theme.Tone
	on    int // the dial the keys turn
	cells [dials][dialCells]color.Color
	at    [dials]int         // the cell each dial is on
	mark  [dials]color.Color // of the mark there
}

func newColourDials(hex string) colourDials {
	d := colourDials{tone: theme.ToneOf(hex)}
	d.work()
	return d
}

// hex is the colour chosen, #rrggbb.
func (d *colourDials) hex() string { return d.tone.Hex() }

// turned is the colour with a dial at cell i.
func (d *colourDials) turned(dial, i int) theme.Tone {
	t, part := d.tone, float64(i)/(dialCells-1)
	switch dial {
	case dialHue:
		t.Hue = float64(i) * 360 / dialCells
	case dialLight:
		t.Light = part
	case dialStrength:
		t.Strength = part * theme.MaxStrength
	}
	return t
}

func (d *colourDials) work() {
	d.at = [dials]int{
		int(math.Round(d.tone.Hue*dialCells/360)) % dialCells,
		int(math.Round(d.tone.Light * (dialCells - 1))),
		int(math.Round(min(d.tone.Strength/theme.MaxStrength, 1) * (dialCells - 1))),
	}
	for dial := range d.cells {
		for i := range d.cells[dial] {
			hex := d.turned(dial, i).Hex()
			d.cells[dial][i] = lipgloss.Color(hex)
			if i == d.at[dial] {
				d.mark[dial] = theme.OnColour(hex)
			}
		}
	}
}

// next goes to the dial by after the one the keys turn, round the ends.
func (d *colourDials) next(by int) { d.on = (d.on + by + dials) % dials }

// turn moves the dial the keys are on by steps.
func (d *colourDials) turn(steps int) {
	by := float64(steps)
	switch d.on {
	case dialHue:
		d.tone.Hue = math.Mod(math.Mod(d.tone.Hue+5*by, 360)+360, 360)
	case dialLight:
		d.tone.Light = min(max(d.tone.Light+0.02*by, 0), 1)
	case dialStrength:
		// No further than the screen can show, or turning it back would do
		// nothing at first.
		had := theme.ToneOf(d.hex()).Strength
		d.tone.Strength = max(min(d.tone.Strength, had+0.005)+0.01*by, 0)
		if steps > 0 {
			d.tone.Strength = min(d.tone.Strength, max(theme.ToneOf(d.hex()).Strength+0.005, had))
		}
	}
	d.work()
}

// put sets a dial to cell i, and has the keys turn it.
func (d *colourDials) put(dial, i int) {
	d.on = dial
	d.tone = d.turned(dial, i)
	d.work()
}

// value is what a dial is at, as a person reads it.
func (d *colourDials) value(dial int) string {
	switch dial {
	case dialHue:
		return strconv.Itoa(int(math.Round(d.tone.Hue))%360) + "°"
	case dialLight:
		return strconv.Itoa(int(math.Round(d.tone.Light*100))) + "%"
	}
	return strconv.Itoa(int(math.Round(d.tone.Strength/theme.MaxStrength*100))) + "%"
}

// rows draws the dials in inner cells, the one the keys turn lit.
func (d *colourDials) rows(t theme.Theme, inner int) []string {
	var out []string
	for dial, name := range dialNames {
		bg := lipgloss.NewStyle().Background(t.Raised)
		words := bg.Foreground(t.Muted)
		if dial == d.on {
			bg = lipgloss.NewStyle().Background(t.Selected)
			words = bg.Foreground(t.Text)
		}
		var b strings.Builder
		b.WriteString(words.Render(name + strings.Repeat(" ", dialLabelW-ansi.StringWidth(name))))
		for i, c := range d.cells[dial] {
			cell := lipgloss.NewStyle().Background(c)
			if i == d.at[dial] {
				b.WriteString(cell.Foreground(d.mark[dial]).Render("●"))
			} else {
				b.WriteString(cell.Render(" "))
			}
		}
		b.WriteString(words.Render(" " + d.value(dial)))
		out = append(out, fitStyled(ansi.Truncate(b.String(), inner, "…"), inner, bg))
	}
	return out
}

// cellAt is the cell of a dial that column x of its row is on, or -1.
func (d *colourDials) cellAt(x int) int {
	if x -= dialLabelW; x >= 0 && x < dialCells {
		return x
	}
	return -1
}
