package theme

// This file changes a theme's key colours. A shipped theme is never written
// to: changing one makes a file that extends it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/unseen"
)

// Draft is a theme with key colours changed and not saved.
type Draft struct {
	files configfile.Folder
	id    string
	// New is whether saving makes a file rather than changing one.
	New  bool
	Name string
	path string
	text []byte            // the file it started as
	was  map[string]string // each key colour as it started
	set  map[string]string // and those that are different now
	keep map[string]bool   // overrides written by hand since
}

// Edit starts changing the theme with an id.
func Edit(files configfile.Folder, id string) (*Draft, error) {
	f, err := files.Read(id)
	if err != nil {
		return nil, err
	}
	r, err := resolve(f)
	if err != nil {
		return nil, err
	}
	top := f.Layers[len(f.Layers)-1]
	d := &Draft{files: files, id: id, Name: f.Name, path: top.Path, text: top.JSON, was: Keys(r.Theme), set: map[string]string{}}
	maps.Copy(d.was, r.Given)
	if !f.Own {
		d.New = true
		d.id, d.Name = Free(files, "My "+f.Name)
		if d.text, err = json.Marshal(map[string]string{"name": d.Name, "extends": id}); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// Colour is the key colour name as it is now, as given.
func (d *Draft) Colour(name string) string {
	if c, ok := d.set[name]; ok {
		return c
	}
	return d.was[name]
}

// Set changes the key colour name to hex, #rrggbb.
func (d *Draft) Set(name, hex string) {
	if d.set[name] = hex; hex == d.was[name] {
		delete(d.set, name)
	}
}

// Reset puts the key colour name back as it was.
func (d *Draft) Reset(name string) { delete(d.set, name) }

// Changed reports whether name, or with "" any key colour, is different.
func (d *Draft) Changed(name string) bool {
	if name == "" {
		return len(d.set) > 0
	}
	_, ok := d.set[name]
	return ok
}

// Dropped is the overrides in the file that go when it's saved, as they were
// made to match a colour that's changed.
func (d *Draft) Dropped() []string {
	var out []string
	for name := range overridesIn(d.text) {
		if d.keep[name] {
			continue
		}
		goes := d.Changed(name)
		for _, from := range madeFrom[name] {
			goes = goes || d.Changed(from)
		}
		if goes {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Text is the file as it would be saved under a name.
func (d *Draft) Text(name string) ([]byte, error) {
	var set []configfile.Change
	if d.New {
		set = append(set, configfile.Change{Key: "name", Value: name})
	}
	for _, k := range keyNames {
		if c, ok := d.set[k]; ok {
			set = append(set, configfile.Change{Key: "colours." + k, Value: c})
		}
	}
	var clear []string
	for _, k := range d.Dropped() {
		clear = append(clear, "overrides."+k)
	}
	text, err := configfile.Edit(d.path, d.text, set, clear)
	if err != nil {
		return nil, err
	}
	r, err := Preview(d.files, d.id, text)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(r.Warnings, func(p configfile.Problem) bool { return p.Key == "appearance" }) {
		is := "dark"
		if IsLight(r.Theme) {
			is = "light"
		}
		return configfile.Edit(d.path, text, []configfile.Change{{Key: "appearance", Value: is}}, nil)
	}
	return text, nil
}

// Preview is the theme as it is now, worked out.
func (d *Draft) Preview() (Resolved, error) {
	text, err := d.Text(d.Name)
	if err != nil {
		return Resolved{}, err
	}
	return Preview(d.files, d.id, text)
}

// Save writes the theme to the disk, under name when it's new, and gives its
// id. It goes by the files as they are then, and leaves d as it was.
func (d Draft) Save(name string) (id string, err error) {
	d.files = d.files.Now()
	id = d.id
	if d.New {
		id, name = Free(d.files, name)
	} else {
		if err := d.again(); err != nil {
			return "", err
		}
	}
	text, err := d.Text(name)
	if err != nil {
		return "", err
	}
	return id, d.files.Write(id, text)
}

// again reads the file being changed as it is now, so that what's been
// written to it since stays. One that has gone is saved as it was.
func (d *Draft) again() error {
	if _, err := d.files.OwnText(d.id); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	f, err := d.files.Read(d.id)
	if err != nil {
		return err
	}
	was, goes := overridesIn(d.text), d.Dropped()
	d.text, d.keep = f.Layers[len(f.Layers)-1].JSON, map[string]bool{}
	for name, value := range overridesIn(d.text) {
		// Only what saving was going to clear goes.
		d.keep[name] = !slices.Contains(goes, name) || !bytes.Equal(value, was[name])
	}
	return nil
}

func overridesIn(text []byte) map[string]json.RawMessage {
	var file struct{ Overrides map[string]json.RawMessage }
	_ = json.Unmarshal(bytes.TrimPrefix(text, []byte("\ufeff")), &file) // it was read once already
	return file.Overrides
}

// Rename changes the name people see. The file keeps its own, which
// settings.json has.
func Rename(files configfile.Folder, id, name string) error {
	files = files.Now()
	f, err := files.Read(id)
	if err != nil {
		return err
	}
	if !f.Own {
		return errShipped
	}
	top := f.Layers[len(f.Layers)-1]
	text, err := configfile.Edit(top.Path, top.JSON, []configfile.Change{{Key: "name", Value: KeptName(name)}}, nil)
	if err != nil {
		return err
	}
	return files.Write(id, text)
}

// Users is the names of the person's themes that extend their theme id.
func Users(files configfile.Folder, id string) []string {
	var out []string
	for _, e := range files.List() {
		if !e.Own || e.ID == id {
			continue
		}
		f, err := files.Read(e.ID)
		if err != nil { // such as when the one it's made from can't be read
			// Two that extend each other are both broken, and either can go.
			if extendsBy(files, e.ID, id) && !extendsBy(files, id, e.ID) {
				out = append(out, CleanName(e.Name))
			}
			continue
		}
		if slices.ContainsFunc(f.Layers, func(l configfile.Layer) bool {
			return l.Own && strings.HasSuffix(l.Path, string('/')+id+".json")
		}) {
			out = append(out, CleanName(e.Name))
		}
	}
	return out
}

// saysExtends finds what a file extends, even one with a mistake in it.
var saysExtends = regexp.MustCompile(`"extends"\s*:\s*"([^"]*)"`)

// extendsBy reports whether the person's file of id extends base, by way of
// others too, going by its text alone.
func extendsBy(files configfile.Folder, id, base string) bool {
	for range 64 { // they may go round
		text, err := files.OwnText(id)
		on := saysExtends.FindSubmatch(text)
		if err != nil || on == nil || string(on[1]) == id {
			return false
		}
		if id = string(on[1]); id == base {
			return true
		}
	}
	return false
}

// Origin is the shipped theme id was made from, or dark.
func Origin(files configfile.Folder, id string) string {
	f, err := files.Read(id)
	if err == nil && len(f.Layers) > 0 && !f.Layers[0].Own {
		return strings.TrimSuffix(f.Layers[0].Path, ".json")
	}
	if _, err := Files("").ReadShipped(id); err == nil {
		return id
	}
	return "dark"
}

// longest is the most characters a theme's name keeps.
const longest = 40

// TooLong is why name can't be a theme's as it is, "" when it can.
func TooLong(name string) string {
	if n := utf8.RuneCountInString(name); n > longest {
		return fmt.Sprintf("A name is at most %d characters, and this is %d.", longest, n)
	}
	return ""
}

// KeptName is a name as its theme's file has it: as it was typed, on one line.
func KeptName(name string) string {
	if r := []rune(unseen.TypedLine(name)); len(r) > longest {
		return strings.TrimRight(string(r[:longest]), " ")
	} else {
		return string(r)
	}
}

// CleanName is a name as one short line that's safe to draw.
func CleanName(name string) string {
	if r := []rune(drawn(name)); len(r) > longest {
		return strings.TrimSpace(string(r[:longest]))
	} else {
		return string(r)
	}
}

// drawn is CleanName without the cut.
func drawn(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) && r != '\u200c' && r != '\u200d' { // Out leaves the joiners that show
			return -1
		}
		return r
	}, unseen.Out(name))
	return strings.Join(strings.Fields(name), " ")
}

// plainLetters writes the accented letters of European names without their
// accents, for a file's name.
var plainLetters = func() *strings.Replacer {
	var pairs []string
	for plain, accented := range map[string]string{"a": "àáâãäåā", "c": "çćč", "e": "èéêëēę", "i": "ìíîïī", "l": "ł", "n": "ñńň",
		"o": "òóôõöøō", "s": "śš", "u": "ùúûüūů", "y": "ýÿ", "z": "źżž", "ae": "æ", "oe": "œ", "ss": "ß"} {
		for _, r := range accented {
			pairs = append(pairs, string(r), plain)
		}
	}
	return strings.NewReplacer(pairs...)
}()

// Free is an id and a name for a new theme that no theme has, from the name
// asked for: with a number after it when that's taken.
func Free(files configfile.Folder, name string) (id, free string) {
	if name = KeptName(name); name == "" {
		name = "My theme"
	}
	var b strings.Builder
	for _, r := range plainLetters.Replace(strings.ToLower(name)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "theme"
	}
	all := files.List()
	for n := 1; ; n++ {
		id, free = slug, name
		if n > 1 {
			id, free = slug+"-"+strconv.Itoa(n), name+" "+strconv.Itoa(n)
		}
		if !slices.ContainsFunc(all, func(e configfile.Entry) bool {
			return strings.EqualFold(e.ID, id) || strings.EqualFold(drawn(e.Name), drawn(free))
		}) {
			return id, free
		}
	}
}
