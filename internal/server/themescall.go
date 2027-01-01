package server

// This file is the themes call: an agent listing themes, and making, changing,
// renaming or deleting one of the user's when they ask. What each file was is
// kept, so any of it can be undone. Which theme is used is a setting (see
// settingscall.go), and InOut's own themes are never changed.

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/theme"
)

// themesAsked is what the themes call is sent. With no Action it lists them, or
// says more of the one with ID.
type themesAsked struct {
	Action  string            `json:"action"`
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Colours map[string]string `json:"colours"` // key colours by name, #rrggbb
	Change  string            `json:"change"`  // the one undo puts back
}

// themeListed is a theme in the list.
type themeListed struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Own   bool   `json:"own,omitempty"` // the user's, so it can be changed
	InUse bool   `json:"inUse,omitempty"`
	Wrong string `json:"wrong,omitempty"` // why it can't be read
}

// themeAnswer is one theme, and the change that was made to it.
type themeAnswer struct {
	themeListed
	Colours map[string]string `json:"colours,omitempty"`
	Notes   []string          `json:"notes,omitempty"` // such as a colour that's hard to read
	Change  string            `json:"change,omitempty"`
	Said    string            `json:"said,omitempty"`
}

// themeChange is a change to a theme's file. A nil text is no file.
type themeChange struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	Theme  string    `json:"theme"`
	Before []byte    `json:"before"`
	After  []byte    `json:"after"`
}

// themeChangesKept is how many changes can be undone.
const themeChangesKept = 50

func themeChangesFile() string { return filepath.Join(paths.StateDir(), "theme-changes.json") }

func (s *Server) themesCall(caller string, raw json.RawMessage) (any, error) {
	var a themesAsked
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	out, err := s.themesDone(caller, a)
	if err != nil { // it can quote a theme's file
		return nil, errors.New(setupfile.FileWhy(s.themeDir(), "theme", cmp.Or(a.ID, s.tabs.cfg().Theme.For(s.lightSide())), err))
	}
	return out, nil
}

func (s *Server) themesDone(caller string, a themesAsked) (any, error) {
	r, err := s.callerRecord("themes", caller)
	if err != nil {
		return nil, err
	}
	if s.themeDir() == "" {
		return nil, errors.New("there's no settings folder to keep themes in")
	}
	files := theme.Files(s.themeDir())
	s.themeFilesMu.Lock()
	defer s.themeFilesMu.Unlock()
	switch a.Action {
	case "", "list":
		if a.ID != "" {
			return s.themeSaid(files, a.ID, "", "")
		}
		return s.themeList(files), nil
	case "make", "change", "rename", "delete", "undo":
	default:
		return nil, fmt.Errorf("no action is called %q: make, change, rename, delete or undo, and none lists them", a.Action)
	}
	if err := showsAll(a.Name); err != nil {
		return nil, err
	}
	if a.Action != "undo" && a.Change != "" {
		return nil, errors.New("change goes with undo")
	}
	for name, typed := range a.Colours {
		if a.Action != "make" && a.Action != "change" {
			return nil, errors.New("colours go with make or change")
		}
		if !slices.Contains(theme.KeyNames(), name) {
			return nil, fmt.Errorf("a theme has no colour called %q, only %s: the rest are worked out from those", name, strings.Join(theme.KeyNames(), ", "))
		}
		if a.Colours[name], err = theme.ReadColour(typed); err != nil {
			return nil, err
		}
	}
	by := cmp.Or(r.Name, "an agent")
	if a.Action == "undo" {
		return s.undoTheme(files, a.Change, by)
	}
	if a.Action == "make" {
		set := s.tabs.cfg().Theme
		from := cmp.Or(a.ID, set.For(s.lightSide()))
		id, err := makeTheme(files, from, a.Name, a.Colours)
		if err != nil {
			return nil, err
		}
		return s.themeChanged(files, id, nil, by, "made from "+from+": the settings tool's theme setting is what uses it")
	}
	if a.ID == "" {
		return nil, errors.New("say which theme, by its id")
	}
	// By its exact name: a Mac's disk finds warm.json for Warm too.
	f, err := files.Read(a.ID)
	switch {
	case errors.Is(err, configfile.ErrMissing):
		return nil, err
	case err == nil && !f.Own:
		return nil, fmt.Errorf("%s comes with InOut, so it stays as it is: make one from it instead", a.ID)
	}
	before, err := ownTheme(files, a.ID)
	switch {
	case err != nil:
		return nil, err
	case before == nil:
		return nil, fmt.Errorf("%s has just gone", a.ID)
	}
	said := ""
	switch a.Action {
	case "change":
		if len(a.Colours) == 0 {
			return nil, errors.New("say which colours to change")
		}
		var d *theme.Draft
		if d, err = theme.Edit(files, a.ID); err != nil {
			return nil, err
		}
		for name, c := range a.Colours {
			d.Set(name, c)
		}
		if gone := d.Dropped(); len(gone) > 0 {
			said = "changed, and these it had of its own went, as they matched a colour that changed: " + strings.Join(gone, ", ")
		}
		_, err = d.Save("")
	case "rename":
		if theme.CleanName(a.Name) == "" {
			return nil, errors.New("give the new name")
		}
		err = theme.Rename(files, a.ID, a.Name)
	case "delete":
		path := filepath.Join(files.Own, a.ID+".json")
		if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is a link or can't be looked at, and undo couldn't make it again: it's the user's to delete", path)
		}
		if err := s.themeNeeded(files, a.ID); err != nil {
			return nil, err
		}
		if err = files.Remove(a.ID); err == nil {
			said = "deleted"
		}
	}
	if err != nil {
		return nil, err
	}
	return s.themeChanged(files, a.ID, before, by, said)
}

// makeTheme makes a theme from the one with id from, with colours set, and
// gives its id.
func makeTheme(files configfile.Folder, from, name string, colours map[string]string) (string, error) {
	d, err := theme.Edit(files, from)
	if err != nil {
		return "", err
	}
	if !d.New {
		// One of the user's own is copied whole, so changing or deleting it
		// later doesn't change the copy.
		text, err := theme.Share(files, from)
		if err != nil {
			return "", err
		}
		copied, err := theme.ReadShared(files, string(text))
		if err != nil {
			return "", err
		}
		called := "My " + d.Name
		for _, e := range files.List() {
			if e.ID == from && themeNamed(e.Name) == setupfile.NotSaid {
				called = "My theme" // its id comes from it
			}
		}
		id, err := copied.Save(cmp.Or(theme.KeptName(name), called))
		if err != nil || len(colours) == 0 {
			return id, err
		}
		if d, err = theme.Edit(files, id); err == nil {
			for name, c := range colours {
				d.Set(name, c)
			}
			_, err = d.Save("")
		}
		if err != nil {
			return "", errors.Join(err, files.Remove(id))
		}
		return id, nil
	}
	for name, c := range colours {
		d.Set(name, c)
	}
	return d.Save(cmp.Or(theme.KeptName(name), d.Name))
}

// ownTheme is the text of the user's file for theme id, nil for none.
func ownTheme(files configfile.Folder, id string) ([]byte, error) {
	text, err := files.OwnText(id)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return append([]byte{}, text...), nil // an empty file is one
}

func sameText(a, b []byte) bool { return (a == nil) == (b == nil) && bytes.Equal(a, b) }

// themeInUse is whether the theme setting names id.
func (s *Server) themeInUse(id string) bool {
	set := s.tabs.cfg().Theme
	return set.For(true) == id || set.For(false) == id
}

// themeNamed is a theme's name as an agent is told it, which looks at all of it
// before it's cut short.
func themeNamed(name string) string {
	if said := setupfile.Said(name); said != name {
		return said
	}
	return theme.CleanName(name)
}

// themeNeeded is why the user's file for theme id can't go.
func (s *Server) themeNeeded(files configfile.Folder, id string) error {
	if by := theme.Users(files, id); len(by) > 0 {
		name := by[0]
		for _, e := range files.List() {
			if e.Own && theme.CleanName(e.Name) == name {
				name = themeNamed(e.Name)
				break
			}
		}
		return fmt.Errorf("%s is made from it, so it has to stay", name)
	}
	if _, err := files.ReadShipped(id); err != nil && s.themeInUse(id) {
		return errors.New("it's the theme in use: change the theme setting first")
	}
	return nil
}

func (s *Server) themeList(files configfile.Folder) []themeListed {
	out := []themeListed{}
	for _, e := range files.List() {
		t := themeListed{ID: e.ID, Name: themeNamed(e.Name), Own: e.Own, InUse: s.themeInUse(e.ID)}
		if e.Err != nil {
			t.Wrong = setupfile.FileWhy(s.themeDir(), "theme", e.ID, e.Err)
		}
		out = append(out, t)
	}
	return out
}

// themeSaid is theme id as it is now, with the change that was just made. Of
// one that has gone it's only that.
func (s *Server) themeSaid(files configfile.Folder, id, change, said string) (themeAnswer, error) {
	out := themeAnswer{themeListed: themeListed{ID: id, InUse: s.themeInUse(id)}, Change: change, Said: said}
	t, err := theme.LoadFrom(files, id)
	switch {
	case err != nil && change != "":
		return out, nil
	case err != nil:
		return out, err
	}
	out.Name, out.Own, out.Colours = themeNamed(t.Name), t.Own, theme.Keys(t.Theme)
	for _, w := range t.Warnings {
		out.Notes = append(out.Notes, setupfile.Said(w.Text))
	}
	return out, nil
}

// themeChanged notes that theme id's file was before and isn't now.
func (s *Server) themeChanged(files configfile.Folder, id string, before []byte, by, said string) (any, error) {
	after, err := ownTheme(files, id)
	if err != nil {
		return nil, err
	}
	if sameText(before, after) {
		return s.themeSaid(files, id, "", "it was that already")
	}
	random := make([]byte, 8)
	rand.Read(random)
	c := themeChange{ID: hex.EncodeToString(random), At: s.now(), By: by, Theme: id, Before: before, After: after}
	list, err := themeChanges()
	if err == nil {
		err = saveThemeChanges(append(list, c))
	}
	if err != nil {
		// With no undo it isn't to be left changed.
		if back := putTheme(files, id, before); back != nil {
			return nil, fmt.Errorf("it was changed and can't be undone: %w", errors.Join(err, back))
		}
		return nil, fmt.Errorf("undo couldn't bring it back, so nothing was changed: %w", err)
	}
	return s.themeSaid(files, id, c.ID, said)
}

// undoTheme puts back what change id changed, unless the theme has changed
// since.
func (s *Server) undoTheme(files configfile.Folder, id, by string) (any, error) {
	list, err := themeChanges()
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(list, func(c themeChange) bool { return c.ID == id })
	if at < 0 {
		return nil, fmt.Errorf("there's no change to undo with that id: only the last %d are kept", themeChangesKept)
	}
	c := list[at]
	now, err := ownTheme(files, c.Theme)
	if err != nil {
		return nil, err
	}
	if !sameText(now, c.After) {
		return nil, fmt.Errorf("%s has been changed since, or that has been undone already, so it's left as it is", c.Theme)
	}
	if c.Before == nil {
		if err := s.themeNeeded(files, c.Theme); err != nil {
			return nil, err
		}
	}
	if err := putTheme(files, c.Theme, c.Before); err != nil {
		return nil, err
	}
	return s.themeChanged(files, c.Theme, now, by, "put back as it was")
}

// putTheme makes text the user's file for theme id, or takes it away.
func putTheme(files configfile.Folder, id string, text []byte) error {
	if text == nil {
		return files.Remove(id)
	}
	return files.PutBack(id, text)
}

// themeChanges is the changes kept, oldest first.
func themeChanges() ([]themeChange, error) {
	data, err := os.ReadFile(themeChangesFile())
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []themeChange
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("the changes to themes can't be read (%s): %w", themeChangesFile(), err)
	}
	return list, nil
}

func saveThemeChanges(list []themeChange) error {
	if n := len(list); n > themeChangesKept {
		list = list[n-themeChangesKept:]
	}
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	path := themeChangesFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
