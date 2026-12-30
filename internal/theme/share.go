package theme

// This file is a theme as text to send to someone, and back.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/configfile"
)

var errShipped = errors.New("a theme InOut comes with can't be changed")

// Share is the theme with an id as text that needs none of the person's
// other files: its own file, or every colour written out when it extends
// another of theirs.
func Share(files configfile.Folder, id string) ([]byte, error) {
	f, err := files.Read(id)
	if err != nil {
		return nil, err
	}
	r, err := resolve(f)
	if err != nil {
		return nil, err
	}
	name := configfile.Change{Key: "name", Value: CleanName(f.Name)}
	own := 0
	for _, l := range f.Layers {
		if l.Own {
			own++
		}
	}
	// One that extends InOut's own of the same name would extend this one,
	// where it's read.
	n := len(f.Layers)
	itself := n > 1 && !f.Layers[n-2].Own && strings.TrimSuffix(f.Layers[n-2].Path, ".json") == id
	if own < 2 && !itself {
		return configfile.Edit(id+".json", f.Layers[len(f.Layers)-1].JSON, []configfile.Change{name}, nil)
	}
	is := "dark"
	if IsLight(r.Theme) {
		is = "light"
	}
	set := []configfile.Change{name, {Key: "appearance", Value: is}}
	for _, k := range keyNames {
		set = append(set, configfile.Change{Key: "colours." + k, Value: hex(*r.Theme.slot(k))})
	}
	made := make([]string, 0, len(madeFrom))
	for k := range madeFrom {
		if k != "symbols" {
			made = append(made, k)
		}
	}
	slices.Sort(made)
	for _, k := range made {
		set = append(set, configfile.Change{Key: "overrides." + k, Value: hex(*r.Theme.slot(k))})
	}
	var symbols []string
	for _, c := range r.Theme.Symbols {
		symbols = append(symbols, hex(c))
	}
	set = append(set, configfile.Change{Key: "overrides.symbols", Value: symbols})
	return configfile.Edit(id+".json", []byte("{}"), set, nil)
}

// Shared is a theme read from text someone sent, not saved.
type Shared struct {
	Resolved        // ID and Name are ones no theme has
	Asked    string // the name it came with, "" for none
	files    configfile.Folder
	text     []byte
}

// maxShared is the most text looked through for a theme.
const maxShared = 1 << 20

// ReadShared finds the theme in text, which can have words or a code fence
// round it, and be what a chat made of it: curly quotes and spaces that
// aren't plain ones. An error says what's wrong and on which line of text.
func ReadShared(files configfile.Folder, text string) (Shared, error) {
	if len(text) > maxShared {
		return Shared{}, errors.New("that's over 1 MB, which is too long for a theme")
	}
	// A terminal pastes a new line as \r.
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	at, body, ok := findTheme(text)
	if !ok {
		plain := strings.NewReplacer("“", `"`, "”", `"`, "„", `"`, "\u00a0", " ", "\u202f", " ").Replace(text)
		if a, b, found := findTheme(plain); found {
			text, at, body = plain, a, b
		}
	}
	if body == "" {
		return Shared{}, errors.New("there's no theme in that: it should have a { and a } round it")
	}
	// Blank lines in front, so a mistake's line is the one in the text.
	padded := []byte(strings.Repeat("\n", strings.Count(text[:at], "\n")) + body)
	said := func(err error) error {
		var p *configfile.Problem
		if errors.As(err, &p) {
			if p.Line > 0 {
				return fmt.Errorf("line %d: %s", p.Line, p.Text)
			}
			return errors.New(p.Text)
		}
		return err
	}
	f, err := files.Parse("shared", padded)
	if err != nil {
		return Shared{}, said(err)
	}
	var named struct{ Name string }
	_ = json.Unmarshal([]byte(body), &named) // it parsed just now
	out := Shared{Asked: CleanName(named.Name), files: files, text: []byte(body)}
	if out.Resolved, err = resolve(f); err != nil {
		return Shared{}, said(err)
	}
	out.ID, out.Name = Free(files, out.Asked)
	return out, nil
}

// Save writes the theme under a name, with a number after it when another
// theme has that by then, and gives its id.
func (s Shared) Save(name string) (id string, err error) {
	files := s.files.Now()
	id, name = Free(files, name)
	text, err := configfile.Edit(id+".json", s.text, []configfile.Change{{Key: "name", Value: name}}, nil)
	if err != nil {
		return "", err
	}
	return id, files.Write(id, text)
}

// findTheme is the JSON object in text that looks like a theme, and where it
// starts. With none that reads it's from the first { on, for its mistake to
// be found, and ok is false.
func findTheme(text string) (at int, body string, ok bool) {
	from := 0
	for range 50 { // text with more braces than that isn't a theme
		i := strings.IndexByte(text[from:], '{')
		if i < 0 {
			break
		}
		i += from
		dec := json.NewDecoder(strings.NewReader(text[i:]))
		var raw json.RawMessage
		var has map[string]json.RawMessage
		if dec.Decode(&raw) == nil && json.Unmarshal(raw, &has) == nil {
			if has["colours"] != nil || has["extends"] != nil || has["overrides"] != nil {
				return i, string(bytes.TrimSpace(raw)), true
			}
		}
		from = i + 1
	}
	at = strings.IndexByte(text, '{')
	if at < 0 {
		return 0, "", false
	}
	body = text[at:]
	if end := strings.Index(body, "\n```"); end >= 0 {
		body = body[:end]
	}
	return at, body, false
}
