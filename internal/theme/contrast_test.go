package theme

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"slices"
	"testing"

	"charm.land/lipgloss/v2"
)

// unreadable is every word of th that can't be read on something it's drawn
// on, as "muted on bar is 3.9".
func unreadable(th Theme) []string {
	var out []string
	for _, w := range words {
		if on, by := th.worst(w, *th.slot(w)); by < ReadableRatio {
			out = append(out, fmt.Sprintf("%s %s on %s is %.2f", w, hex(*th.slot(w)), on, by))
		}
	}
	for i, c := range th.Symbols {
		if on, by := th.worst("symbols", c); by < ReadableRatio {
			out = append(out, fmt.Sprintf("symbol %d on %s is %.2f", i, on, by))
		}
	}
	// Words cut out of a block of colour: the logo, copied text, the COPY badge.
	for _, name := range []string{keyAccent, "copyBadge"} {
		if by := Contrast(th.Background, *th.slot(name)); by < ReadableRatio {
			out = append(out, fmt.Sprintf("background on %s is %.2f", name, by))
		}
	}
	for _, repo := range RepoColours {
		c := Readable(lipgloss.Color(repo), th.Hardest)
		for _, on := range rows {
			if by := Contrast(c, *th.slot(on)); by < ReadableRatio {
				out = append(out, fmt.Sprintf("repo %s on %s is %.2f", repo, on, by))
			}
		}
	}
	return out
}

func eachShipped(t *testing.T, do func(t *testing.T, r Resolved)) {
	for _, e := range Files("").List() {
		t.Run(e.ID, func(t *testing.T) {
			r, err := Load("", e.ID)
			if err != nil {
				t.Fatal(err)
			}
			do(t, r)
		})
	}
}

// Everything written on a row can be read, whatever the row's colour says.
func TestEveryShippedThemeReads(t *testing.T) {
	light := 0
	eachShipped(t, func(t *testing.T, r Resolved) {
		for _, w := range r.Warnings {
			t.Error(w.Error())
		}
		for _, u := range unreadable(r.Theme) {
			t.Error(u)
		}
		if IsLight(r.Theme) {
			light++
		}
		if by := apart(r.Theme.Text, r.Theme.Muted); by < 0.05 {
			t.Errorf("muted words look like the rest: %.3f", by)
		}
		if r.Name == r.ID {
			t.Error("has no name")
		}
	})
	if light < 3 {
		t.Errorf("%d light themes", light)
	}
}

func TestStatesCanBeToldApart(t *testing.T) {
	eachShipped(t, func(t *testing.T, r Resolved) {
		least, which := 9.0, ""
		for i, a := range tellApart {
			for _, b := range tellApart[i+1:] {
				if by := apart(*r.Theme.slot(a), *r.Theme.slot(b)); by < least {
					least, which = by, a+" and "+b
				}
			}
		}
		t.Logf("closest: %s, %.3f", which, least)
		if least < apartBy {
			t.Errorf("%s are %.3f apart", which, least)
		}
	})
}

// seenBy is c as someone without red or green cones sees it (Machado and
// others, 2009, at full strength).
func seenBy(m [9]float64, c color.Color) color.Color {
	v := toLCH(c).linear()
	var o [3]float64
	for i := range o {
		o[i] = m[3*i]*v[0] + m[3*i+1]*v[1] + m[3*i+2]*v[2]
	}
	return fromLinear(o)
}

func TestColourBlindThemeIsToldApart(t *testing.T) {
	r, err := Load("", "colour-blind")
	if err != nil {
		t.Fatal(err)
	}
	for kind, m := range map[string][9]float64{
		"no red cones":   {0.152286, 1.052583, -0.204868, 0.114503, 0.786281, 0.099216, -0.003882, -0.048116, 1.051998},
		"no green cones": {0.367322, 0.860646, -0.227968, 0.280085, 0.672501, 0.047413, -0.011820, 0.042940, 0.968881},
	} {
		for i, a := range tellApart {
			for _, b := range tellApart[i+1:] {
				if by := apart(seenBy(m, *r.Theme.slot(a)), seenBy(m, *r.Theme.slot(b))); by < apartBy {
					t.Errorf("%s: %s and %s are %.3f apart", kind, a, b, by)
				}
			}
		}
	}
}

// Any key colours at all, sensible or not, make a theme that reads.
func TestAnyKeyColoursRead(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	any := func() color.Color {
		return color.RGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(r.IntN(256)), 255}
	}
	grey := func(v int) color.Color { return color.RGBA{uint8(v), uint8(v), uint8(v), 255} }
	try := func(s spec) {
		t.Helper()
		th, _ := s.make()
		for _, u := range unreadable(th) {
			t.Errorf("%s: %s", Keys(th), u)
		}
	}
	for v := range 256 { // every grey, with words nobody could read on it
		try(spec{colours: map[string]color.Color{keyBackground: grey(v), keyText: grey(v)}})
		try(spec{colours: map[string]color.Color{keyBackground: grey(v), keyText: grey(255 - v)}})
	}
	for range 400 {
		s := spec{colours: map[string]color.Color{}}
		for _, k := range keyNames {
			if k == keyBackground || k == keyText || r.IntN(4) > 0 {
				s.colours[k] = any()
			}
		}
		try(s)
	}
}

// What a person overrides is used as given, and said when it can't be read.
// Whatever they override, it's worked out.
func TestAnyOverridesDontFail(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		s := spec{colours: map[string]color.Color{}, overrides: map[string]color.Color{}}
		for _, k := range keyNames {
			s.colours[k] = color.RGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(r.IntN(256)), 255}
		}
		for name := range madeFrom {
			if name != "symbols" && r.IntN(3) == 0 {
				s.overrides[name] = color.RGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(r.IntN(256)), 255}
			}
		}
		s.theirs = map[string]bool{}
		for name := range s.overrides {
			s.theirs[name] = true
		}
		th, remarks := s.make()
		told := map[string]bool{}
		for _, r := range remarks {
			told[r.key] = true
		}
		for name, c := range s.overrides {
			if hex(*th.slot(name)) != hex(c) {
				t.Fatalf("%s is %s, given %s", name, hex(*th.slot(name)), hex(c))
			}
			if !slices.Contains(words, name) {
				continue
			}
			if on, by := th.worst(name, c); by < ReadableRatio && !told["overrides."+name] {
				t.Errorf("nothing says %s on %s is %.2f", name, on, by)
			}
		}
	}
}

func TestReadable(t *testing.T) {
	eachShipped(t, func(t *testing.T, r Resolved) {
		th := r.Theme
		seen := map[string]string{}
		for _, repo := range RepoColours {
			c := Readable(lipgloss.Color(repo), th.Hardest)
			if was, ok := seen[hex(c)]; ok {
				t.Errorf("%s and %s are both %s", was, repo, hex(c))
			}
			seen[hex(c)] = repo
		}
		if c := Readable(th.Text, th.Background); hex(c) != hex(th.Text) {
			t.Errorf("text that reads became %s", hex(c))
		}
	})
}

// Hue is what tells one colour from another, so a colour made readable
// keeps its own.
func TestFittingKeepsTheHue(t *testing.T) {
	r, err := Load("", "nord")
	if err != nil {
		t.Fatal(err)
	}
	was, is := toLCH(lipgloss.Color("#bf616a")), toLCH(r.Theme.Red)
	if d := was.h - is.h; d > 0.08 || d < -0.08 || is.c < was.c/2 {
		t.Errorf("Nord's red %v became %v", was, is)
	}
}
