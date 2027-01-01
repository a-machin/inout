package theme

// This file reads themes: the shipped ones, and the person's own in the
// themes folder beside settings.json.

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/configfile"
)

//go:embed shipped
var embedded embed.FS

// known is the keys a theme file can have.
var known = func() []string {
	out := []string{"name", "appearance", "author", "source"}
	for _, k := range keyNames {
		out = append(out, "colours."+k)
	}
	for _, k := range keyNames[1:] {
		out = append(out, "overrides."+k)
	}
	for k := range madeFrom {
		out = append(out, "overrides."+k)
	}
	return out
}()

// Files is the themes there are. dir is the folder settings.json is in, ""
// for the shipped ones only.
func Files(dir string) configfile.Folder {
	in, err := fs.Sub(embedded, "shipped")
	if err != nil {
		panic(err) // only for a path that isn't one
	}
	f := configfile.Folder{Shipped: in, Known: known}
	if dir != "" {
		f.Own = filepath.Join(dir, "themes")
	}
	return f
}

// Resolved is a theme read and worked out.
type Resolved struct {
	ID, Name string
	Own      bool // from a file of the person's
	Theme    Theme
	// Given is the key colours the files have, #rrggbb, before any was moved
	// to be readable.
	Given map[string]string
	// Warnings are what's worth telling them that didn't stop it.
	Warnings []configfile.Problem
}

// noTheme says no file has an id, in fewer words than the reader does.
type noTheme struct {
	id  string
	err error
}

func (n noTheme) Error() string { return fmt.Sprintf("there is no theme called %q", n.id) }
func (n noTheme) Unwrap() error { return n.err }

// Load is the theme with an id, the person's before the shipped one.
func Load(dir, id string) (Resolved, error) { return LoadFrom(Files(dir), id) }

// LoadFrom is Load from files, which may be held.
func LoadFrom(files configfile.Folder, id string) (Resolved, error) {
	f, err := files.Read(id)
	if errors.Is(err, configfile.ErrMissing) {
		return Resolved{}, noTheme{id, err}
	}
	if err != nil {
		return Resolved{}, err
	}
	return resolve(f)
}

// Start is Load for a program that has no theme yet: when the one with an id
// can't be read it is the shipped one of that id, or dark, and err says why.
func Start(dir, id string) (Resolved, error) {
	r, err := Load(dir, id)
	if err == nil {
		return r, nil
	}
	if r, serr := Load("", id); serr == nil {
		return r, err
	}
	return Resolved{ID: "dark", Name: "Dark", Theme: Default()}, err
}

// Preview is the theme id would be if the person's file of it held data.
func Preview(files configfile.Folder, id string, data []byte) (Resolved, error) {
	f, err := files.Parse(id, data)
	if err != nil {
		return Resolved{}, err
	}
	return resolve(f)
}

// shipped is a theme InOut can't be without. Its files are tested.
func shipped(id string) Theme {
	f, err := Files("").ReadShipped(id)
	if err != nil {
		panic(err)
	}
	s, err := read(f)
	if err != nil {
		panic(err)
	}
	// Every colour is given, so nothing is worked out from a model, which
	// these two are.
	t := Theme{Edge: lipgloss.RoundedBorder(), Paint: id != "dark"}
	for name, c := range s.colours {
		*t.slot(name) = c
	}
	for name, c := range s.overrides {
		*t.slot(name) = c
	}
	copy(t.Symbols[:], s.symbols)
	t.Hardest = t.Selected
	return t
}

func resolve(f configfile.File) (Resolved, error) {
	s, err := read(f)
	if err != nil {
		return Resolved{}, err
	}
	out := Resolved{ID: f.ID, Name: f.Name, Own: f.Own, Warnings: f.Warnings, Given: map[string]string{}}
	for name, c := range s.colours {
		out.Given[name] = hex(c)
	}
	if !f.Own && (f.ID == "dark" || f.ID == "light") {
		if out.Theme = Default(); f.ID == "light" {
			out.Theme = Light()
		}
		return out, nil
	}
	t, said := s.make()
	out.Theme = t
	for _, r := range said {
		out.Warnings = append(out.Warnings, *f.Problem(r.key, r.text))
	}
	top := f.Layers[len(f.Layers)-1]
	var is map[string]any
	_ = json.Unmarshal(top.JSON, &is) // it was read once already
	if want := map[bool]string{true: "light", false: "dark"}[IsLight(t)]; is["appearance"] != nil && is["appearance"] != want {
		out.Warnings = append(out.Warnings, *f.Problem("appearance", "appearance should be \""+want+"\", which is what these colours are"))
	}
	return out, nil
}

// read is what f's files say, the overrides that were made to match a key
// colour going when a later file changes it.
func read(f configfile.File) (spec, error) {
	s := spec{colours: map[string]color.Color{}, overrides: map[string]color.Color{}, theirs: map[string]bool{}}
	for _, layer := range f.Layers {
		var file, colours, overrides map[string]json.RawMessage
		_ = json.Unmarshal(layer.JSON, &file) // the reader has read it, so it's an object
		if file["colours"] != nil && json.Unmarshal(file["colours"], &colours) != nil {
			return s, f.Problem("colours", "colours has to be an object, in { }")
		}
		if file["overrides"] != nil && json.Unmarshal(file["overrides"], &overrides) != nil {
			return s, f.Problem("overrides", "overrides has to be an object, in { }")
		}
		for _, name := range keyNames {
			raw, ok := colours[name]
			if !ok {
				continue
			}
			c, err := colourOf(raw)
			if err != nil {
				return s, f.Problem("colours."+name, err.Error())
			}
			if was := s.colours[name]; was != nil && hex(was) != hex(c) {
				delete(s.overrides, name)
				for made, from := range madeFrom {
					if slices.Contains(from, name) {
						delete(s.overrides, made)
						if made == "symbols" {
							s.symbols = nil
						}
					}
				}
			}
			s.colours[name] = c
		}
		for name, raw := range overrides {
			s.theirs[name] = layer.Own
			if name == "symbols" {
				var list []json.RawMessage
				if json.Unmarshal(raw, &list) != nil || len(list) != len(Theme{}.Symbols) {
					return s, f.Problem("overrides.symbols", "symbols has to be a list of 8 colours")
				}
				s.symbols = nil
				for _, one := range list {
					c, err := colourOf(one)
					if err != nil {
						return s, f.Problem("overrides.symbols", err.Error())
					}
					s.symbols = append(s.symbols, c)
				}
				continue
			}
			if name == keyBackground || (*Theme).slot(&Theme{}, name) == nil {
				continue // the reader has warned about it
			}
			c, err := colourOf(raw)
			if err != nil {
				return s, f.Problem("overrides."+name, err.Error())
			}
			s.overrides[name] = c
		}
	}
	for _, name := range keyNames[:2] {
		if s.colours[name] == nil {
			return s, f.Problem("colours", "a theme needs colours."+name+", or \"extends\" to take it from another")
		}
	}
	return s, nil
}

// colourOf reads a colour written "#rrggbb" or "#rgb".
func colourOf(raw json.RawMessage) (color.Color, error) {
	bad := fmt.Errorf("%s isn't a colour: write it as \"#rrggbb\"", raw)
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return nil, bad
	}
	digits, ok := strings.CutPrefix(strings.TrimSpace(s), "#")
	if len(digits) == 3 {
		digits = string([]byte{digits[0], digits[0], digits[1], digits[1], digits[2], digits[2]})
	}
	n, err := strconv.ParseUint(digits, 16, 32)
	if !ok || err != nil || len(digits) != 6 {
		return nil, bad
	}
	return color.RGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}, nil
}

// All is every colour t has a name for in a theme file, #rrggbb.
func All(t Theme) map[string]string {
	out := Keys(t)
	for name := range madeFrom {
		if c := t.slot(name); c != nil {
			out[name] = hex(*c)
		}
	}
	return out
}

// Repos is how each of RepoColours is drawn in t, #rrggbb, as repo1 and so on.
// It's for the web page, and a test in internal/app keeps it what the window
// draws.
func Repos(t Theme) map[string]string {
	out := map[string]string{}
	mr, mg, mb, _ := t.Muted.RGBA()
	for i, c := range RepoColours {
		r, g, b, _ := lipgloss.Color(c).RGBA()
		mix := func(a, b uint32) uint8 { return uint8((a>>8*3 + b>>8*2) / 5) }
		out[fmt.Sprintf("repo%d", i+1)] = hex(Readable(color.RGBA{R: mix(r, mr), G: mix(g, mg), B: mix(b, mb), A: 255}, t.Hardest))
	}
	return out
}

// Keys is t's key colours as it draws them, #rrggbb by their names in a
// theme file.
func Keys(t Theme) map[string]string {
	out := map[string]string{}
	for _, name := range keyNames {
		out[name] = hex(*t.slot(name))
	}
	return out
}
