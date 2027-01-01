// Package savedcommands is a project's short list of commands worth keeping, with
// the parts that change as blanks, kept in commands.json beside its forum.
package savedcommands

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

const (
	MaxName = 60  // characters
	MaxText = 500 // characters
	Most    = 50  // in one project

	MostTyped = 2000 // characters of one that's typed, with its blanks filled
)

var (
	// ErrChanged is for a command that's no longer what the user was looking at.
	ErrChanged = errors.New("that command has just been changed or removed, so nothing was done to it. Open it again to see what it is now")
	// ErrTaken is for a new one with a name there is already.
	ErrTaken = errors.New("there's already a command with that name")
)

// Command is one of them. Times are unix seconds, 0 for never.
type Command struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"` // one line, its blanks as {name}
	// By is the session that wrote Text, "" for the user, and New that the user
	// hasn't used it since.
	By  string `json:"by,omitempty"`
	New bool   `json:"new,omitempty"`
	// Was is what the user had before a session changed Text, and WasBy who wrote
	// that. It's kept until the user puts it back or writes their own, or a
	// session changes what they've used since.
	Was   string `json:"was,omitempty"`
	WasBy string `json:"wasBy,omitempty"`
	Saved int64  `json:"saved"`
	Used  int64  `json:"used,omitempty"`
	// Ran is when it last ended, as far as InOut knows, and Failed how.
	Ran    int64 `json:"ran,omitempty"`
	Failed bool  `json:"failed,omitempty"`
}

// ---- blanks ----

// Part is a piece of a command: words as they are, or a blank by its name.
type Part struct {
	Text  string
	Blank bool
}

// blank is a word in curly brackets. What the shell and other programs use the
// brackets for isn't one: ${HOME}, stash@{0}, v1^{commit}, {{.Name}}, {a,b}, {}, { print }.
var blank = regexp.MustCompile(`\{[a-z][a-z0-9_-]*(?: [a-z0-9_-]+)*\}`)

// Parts is text in pieces.
func Parts(text string) []Part {
	var out []Part
	from := 0
	for _, m := range blank.FindAllStringIndex(text, -1) {
		if m[0] > 0 && strings.IndexByte("$@^{", text[m[0]-1]) >= 0 || m[1] < len(text) && text[m[1]] == '}' {
			continue
		}
		if m[0] > from {
			out = append(out, Part{Text: text[from:m[0]]})
		}
		out = append(out, Part{Text: text[m[0]+1 : m[1]-1], Blank: true})
		from = m[1]
	}
	if from < len(text) {
		out = append(out, Part{Text: text[from:]})
	}
	return out
}

// Blanks are the names of text's blanks, each once, in the order they come.
func Blanks(text string) []string {
	var out []string
	for _, p := range Parts(text) {
		if p.Blank && !slices.Contains(out, p.Text) {
			out = append(out, p.Text)
		}
	}
	return out
}

// Fill is text with values in its blanks, as they are but for spaces at their
// ends. One with nothing for it stays as it's written.
func Fill(text string, values map[string]string) string {
	var b strings.Builder
	for _, p := range Parts(text) {
		switch v := strings.TrimSpace(values[p.Text]); {
		case !p.Blank:
			b.WriteString(p.Text)
		case v != "":
			b.WriteString(v)
		default:
			b.WriteString("{" + p.Text + "}")
		}
	}
	return b.String()
}

// ---- the list ----

// Ask is a command to save: a new one, or with an ID a change by the user to
// the one whose text they saw was From.
type Ask struct {
	ID, From   string
	Name, Text string
	// Agent is that a session asks, called By. Replace lets it change the one
	// with that name.
	Agent   bool
	By      string
	Replace bool
}

// Tidy is a with its name and text as they'd be kept, or why they can't be.
func (a Ask) Tidy() (Ask, error) {
	a.Name, a.Text = unseen.TypedLine(a.Name), strings.TrimSpace(a.Text)
	if a.Name == "" {
		return a, errors.New("it needs a name")
	}
	if a.Text == "" {
		return a, errors.New("there's no command to save")
	}
	return a, allowed(a.Name, a.Text)
}

// drawnAsNothing are characters that count as ones that print and draw as
// nothing or as a space: fillers for Korean, an empty Braille cell, a joiner.
var drawnAsNothing = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x034f, Hi: 0x034f, Stride: 1}, {Lo: 0x115f, Hi: 0x1160, Stride: 1}, {Lo: 0x2800, Hi: 0x2800, Stride: 1},
	{Lo: 0x3164, Hi: 0x3164, Stride: 1}, {Lo: 0xffa0, Hi: 0xffa0, Stride: 1},
}}

// allowed is why a command can't be kept as it is, nil when it can. What can't
// be seen is refused, as the user has to be able to read all of what they copy. A name
// can have the joiners and spaces that a language or an emoji is written with.
func allowed(name, text string) error {
	blank := func(r rune) bool {
		return !unicode.IsPrint(r) || unicode.In(r, drawnAsNothing, unicode.Variation_Selector)
	}
	switch {
	case utf8.RuneCountInString(name) > MaxName:
		return fmt.Errorf("a name is at most %d characters", MaxName)
	case utf8.RuneCountInString(text) > MaxText:
		return fmt.Errorf("a command is at most %d characters. A longer one is better as a script", MaxText)
	case strings.ContainsAny(text, "\r\n"):
		return errors.New("it has to be one line. && joins two commands")
	case !utf8.ValidString(name) || !utf8.ValidString(text) || strings.ContainsFunc(text, blank),
		unseen.Hidden(name) > 0, strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(drawnAsNothing, r) }):
		return errors.New("it has a character in it that can't be seen")
	case name == "" || text == "":
		return errors.New("it's empty")
	}
	return nil
}

// Store is a project's list. It's safe for concurrent use, but only one process
// should write the file.
type Store struct {
	path, record string
	mu           sync.Mutex
}

// file is commands.json. Next is the next id to give out.
type file struct {
	Next     int       `json:"next"`
	Commands []Command `json:"commands"`
	left     []Command // those left out as they couldn't have been saved
	known    map[string]known
}

// known is a command as the user last wrote or used it.
type known struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	By    string `json:"by,omitempty"`
	Was   string `json:"was,omitempty"`
	WasBy string `json:"wasBy,omitempty"`
}

// Open is the list in projectDir, which need not have a file yet. Any session can
// write that file, so what the user has written or used is kept in record too,
// a file of InOut's own by command id. One that isn't as it says there is New.
func Open(projectDir, record string) *Store {
	return &Store{path: filepath.Join(projectDir, "commands.json"), record: record}
}

// List is every command, in the order they were saved.
func (s *Store) List() ([]Command, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	return f.Commands, err
}

// Save adds a's command, or changes one.
func (s *Store) Save(a Ask, now time.Time) (Command, error) {
	a, err := a.Tidy()
	if err != nil {
		return Command{}, err
	}
	var out Command
	err = s.change(func(f *file) error {
		same := unseen.IndexAlike(len(f.Commands), func(i int) string { return f.Commands[i].Name }, a.Name)
		at := same
		switch {
		case a.ID != "":
			if at = find(f, a.ID, a.From); at < 0 {
				return ErrChanged
			}
			// Two saved before names were compared like this can each still be changed.
			if a.Name != f.Commands[at].Name && slices.ContainsFunc(f.Commands, func(c Command) bool {
				return c.ID != f.Commands[at].ID && unseen.Alike(c.Name, a.Name)
			}) {
				return ErrTaken
			}
		case same >= 0 && !(a.Agent && a.Replace):
			return ErrTaken
		case same < 0:
			if len(f.Commands) >= Most {
				return fmt.Errorf("there are %d already, which is the most a project keeps. Remove one first", Most)
			}
			out = Command{ID: "c" + strconv.Itoa(f.Next), Name: a.Name, Text: a.Text, By: a.By, New: a.Agent, Saved: now.Unix()}
			f.Next++
			f.Commands = append(f.Commands, out)
			return nil
		}
		c := &f.Commands[at]
		if !a.Agent {
			c.Name = a.Name
		}
		switch {
		case c.Text == a.Text:
		case a.Agent && c.New && c.Was == a.Text: // it undoes its own
			c.putBack(now)
		default:
			if !a.Agent {
				c.Was, c.WasBy = "", ""
			} else if !c.New { // else what the user knew is in Was, if they knew one
				c.Was, c.WasBy = c.Text, c.By
			}
			c.Text, c.By, c.New, c.Saved, c.Ran, c.Failed = a.Text, a.By, a.Agent, now.Unix(), 0, false
		}
		out = *c
		return nil
	})
	return out, err
}

// PutBack undoes a session's change to command id, whose text the user saw is
// from.
func (s *Store) PutBack(id, from string, now time.Time) error {
	return s.at(id, from, func(c *Command) error {
		if c.Was == "" {
			return errors.New("there's nothing to put back")
		}
		c.putBack(now)
		return nil
	})
}

func (c *Command) putBack(now time.Time) {
	*c = Command{ID: c.ID, Name: c.Name, Text: c.Was, By: c.WasBy, Saved: now.Unix(), Used: c.Used}
}

// Used notes that the user has used command id as from.
func (s *Store) Used(id, from string, now time.Time) error {
	return s.at(id, from, func(c *Command) error {
		c.Used, c.New = now.Unix(), false
		return nil
	})
}

// Went notes how command id, as from, ended.
func (s *Store) Went(id, from string, ok bool, now time.Time) error {
	return s.at(id, from, func(c *Command) error {
		c.Ran, c.Failed = now.Unix(), !ok
		return nil
	})
}

// Remove takes command id, whose text the user saw is from, off the list.
func (s *Store) Remove(id, from string) error {
	return s.change(func(f *file) error {
		i := find(f, id, from)
		if i < 0 {
			return ErrChanged
		}
		f.Commands = slices.Delete(f.Commands, i, i+1)
		return nil
	})
}

func (s *Store) at(id, from string, do func(*Command) error) error {
	return s.change(func(f *file) error {
		i := find(f, id, from)
		if i < 0 {
			return ErrChanged
		}
		return do(&f.Commands[i])
	})
}

func find(f *file, id, from string) int {
	return slices.IndexFunc(f.Commands, func(c Command) bool { return c.ID == id && c.Text == from })
}

// change has do change the list, and writes it unless do gives an error. A file
// that can't be read is never written over.
func (s *Store) change(do func(*file) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	if err := do(&f); err != nil {
		return err
	}
	record := map[string]known{}
	for _, c := range f.Commands {
		if !c.New {
			record[c.ID] = known{c.Name, c.Text, c.By, c.Was, c.WasBy}
		} else if k, ok := f.known[c.ID]; ok {
			record[c.ID] = k
		}
	}
	for _, c := range f.left {
		if k, ok := f.known[c.ID]; ok {
			record[c.ID] = k
		}
	}
	f.Commands = append(f.Commands, f.left...)
	if err := write(s.path, f); err != nil || maps.Equal(record, f.known) {
		return err
	}
	// Without this one the user is only told again that they haven't used it.
	if err := os.MkdirAll(filepath.Dir(s.record), 0o700); err != nil {
		return err
	}
	return write(s.record, record)
}

func write(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(path, append(data, '\n'))
}

// readKnown is the record. One that can't be read says nothing, so all of the
// list is marked until the user uses it.
func (s *Store) readKnown() map[string]known {
	var out map[string]known
	data, err := os.ReadFile(s.record)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("savedcommands: can't read %s: %v", s.record, err)
		return nil
	}
	return out
}

// check puts right what c's file says of whose it is, by k, how the user knows
// it, if ok.
func (c *Command) check(k known, ok bool) {
	switch {
	case ok && !c.New && c.Name == k.Name && c.Text == k.Text:
		c.By, c.Was, c.WasBy = k.By, k.Was, k.WasBy
		return
	case !c.New: // InOut didn't write this
		c.New, c.By = true, ""
	}
	c.Was, c.WasBy = "", ""
	if ok && c.Text != k.Text {
		c.Was, c.WasBy = k.Text, k.By
	}
}

// read is the file, without any command that couldn't have been saved: another
// program may have written it. Those stay in the file, as one may be the user's.
// One with no id, or another's, is given its own, the same each time.
func (s *Store) read() (file, error) {
	f := file{Next: 1}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err == nil && len(data) > 0 {
		err = json.Unmarshal(data, &f)
	}
	if err != nil {
		log.Printf("savedcommands: can't read %s: %v", s.path, err)
		return file{}, fmt.Errorf("the project's list of commands can't be read: %s", s.path)
	}
	for _, c := range f.Commands {
		if n, err := strconv.Atoi(strings.TrimPrefix(c.ID, "c")); err == nil {
			f.Next = max(f.Next, n+1)
		}
	}
	f.known = s.readKnown()
	all, ids := f.Commands, map[string]bool{}
	f.Commands = nil
	for _, c := range all {
		if c.ID == "" || ids[c.ID] {
			c.ID = "c" + strconv.Itoa(f.Next)
			f.Next++
		}
		ids[c.ID] = true
		c.Text, c.Was = strings.TrimSpace(c.Text), strings.TrimSpace(c.Was)
		if allowed(c.Name, c.Text) != nil || c.Was != "" && allowed(c.Name, c.Was) != nil || strings.ContainsFunc(c.By+c.WasBy, unicode.IsControl) {
			f.left = append(f.left, c)
		} else {
			k, ok := f.known[c.ID]
			c.check(k, ok)
			f.Commands = append(f.Commands, c)
		}
	}
	return f, nil
}
