package setupfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// This file writes a plan, keeping what was there, and puts it back.

// write is one file to change, by its path in the config folder.
type write struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Was     []byte `json:"was,omitempty"`
	// Gone is a file that isn't there afterwards.
	Gone bool `json:"gone,omitempty"`
	// Linked is a link that was there before the file it is to. Taking the
	// file away again leaves the link.
	Linked bool   `json:"linked,omitempty"`
	Now    []byte `json:"now,omitempty"`
	mode   os.FileMode
}

// kept is what was here before a setup was loaded, as before.json has it.
type kept struct {
	Files []write `json:"files"`
}

const keptName = "before.json"

func (c Computer) keptDir() string { return filepath.Join(c.StateDir, "setups") }

// resolved is where path really is, through links to links, and one to a file
// that isn't there yet. The folder is resolved at each step, as a link in it
// is relative to where the folder really is.
func resolved(path string) (string, error) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real, nil
	}
	for range 20 {
		if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
			path = filepath.Join(dir, filepath.Base(path))
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		to, err := os.Readlink(path)
		if err != nil {
			return path, nil // it isn't a link
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		path = to
	}
	return "", fmt.Errorf("%s is a link that goes round in a loop", path)
}

// put is the file w leaves, or takes away. It is one step, and a file kept
// as a link stays a link.
func (c Computer) put(w write, data []byte, gone bool) error {
	path := filepath.Join(c.ConfigDir, w.Path)
	if !gone || w.Linked {
		var err error
		if path, err = resolved(path); err != nil {
			return err
		}
	}
	if gone {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	mode := w.mode
	if mode == 0 {
		mode = 0o600
	}
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".setup-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Chmod(tmp.Name(), mode)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// is reports whether w's file is as data, or gone.
func (c Computer) is(w write, data []byte, there bool) bool {
	now, err := os.ReadFile(filepath.Join(c.ConfigDir, w.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return !there
	}
	return err == nil && there && bytes.Equal(now, data)
}

// ErrMoved is for a file that changed after a plan was made from it.
var ErrMoved = errors.New("changed while you were reading this, so nothing was loaded: try again")

// Load does what plan says. What was here is kept first. If a file can't be
// written, those already written are put back.
func (c Computer) Load(plan Plan) error { return c.write(plan.writes) }

func (c Computer) write(writes []write) error {
	if len(writes) == 0 {
		return nil
	}
	for _, w := range writes {
		if !c.is(w, w.Was, w.Existed) {
			return fmt.Errorf("%s %w", w.Path, ErrMoved)
		}
	}
	writes = slices.Clone(writes)
	for i, w := range writes {
		if st, err := os.Lstat(filepath.Join(c.ConfigDir, w.Path)); !w.Existed && err == nil && st.Mode()&os.ModeSymlink != 0 {
			writes[i].Linked = true
		}
	}
	dir, err := c.keep(writes)
	if err != nil {
		return fmt.Errorf("can't keep a copy of what is here, so nothing was changed: %w", err)
	}
	for i, w := range writes {
		err := c.put(w, w.Now, w.Gone)
		if err == nil {
			continue
		}
		for _, done := range writes[:i] {
			if back := c.put(done, done.Was, !done.Existed); back != nil {
				return fmt.Errorf("%w, and %s couldn't be put back: %w. What was there is in %s", err, done.Path, back, dir)
			}
		}
		os.RemoveAll(dir) // nothing changed, so there's nothing to undo
		return fmt.Errorf("nothing was changed: %w", err)
	}
	return nil
}

// keep saves what writes would replace, in a folder of its own named by the
// time.
func (c Computer) keep(writes []write) (string, error) {
	data, err := json.MarshalIndent(kept{writes}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(c.keptDir(), 0o700); err != nil {
		return "", err
	}
	name := c.Now().UTC().Format("20060102-150405.000000")
	if had, _ := c.keptNames(); len(had) > 0 && had[len(had)-1] >= name {
		name = had[len(had)-1] + "+" // the clock went back: this is still the last
	}
	dir := filepath.Join(c.keptDir(), name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, keptName), data, 0o600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// keptNames is the folders of what was kept, the oldest first.
func (c Computer) keptNames() ([]string, error) {
	entries, err := os.ReadDir(c.keptDir())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(c.keptDir(), e.Name(), keptName)); err == nil {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out, nil
}

// Back is what undoing the last load, or the last undo, would do.
type Back struct {
	Files []string // what is put back or taken away, in words
	// Edited is the files that have changed since, whose changes would go.
	Edited []string
	// Settings is what changes in settings.json, Runs what that can start, and
	// Unread the names in it, before or after, that this InOut can't read.
	// Texts is each other file that comes back, all of it in Now, which can hold
	// a secret.
	Settings, Texts []Change
	Runs            []Run
	Unread          []string
	writes          []write
}

// ErrNothingKept is for an undo with no setup loaded before it.
var ErrNothingKept = errors.New("no setup has been loaded on this computer, so there is nothing to undo")

// Back works out an undo, and changes nothing.
func (c Computer) Back() (Back, error) {
	names, err := c.keptNames()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Back{}, err
	}
	if len(names) == 0 {
		return Back{}, ErrNothingKept
	}
	path := filepath.Join(c.keptDir(), names[len(names)-1], keptName)
	data, err := os.ReadFile(path)
	if err != nil {
		return Back{}, err
	}
	var k kept
	if err := json.Unmarshal(data, &k); err != nil {
		return Back{}, fmt.Errorf("%s isn't a setup InOut kept, or has been changed", path) // never what's in it
	}
	var out Back
	for _, w := range k.Files {
		if !filepath.IsLocal(w.Path) {
			return Back{}, fmt.Errorf("%s names a file outside the config folder", path)
		}
		if c.is(w, w.Was, w.Existed) {
			continue // the load stopped before it, or it was put back by hand
		}
		now, err := os.ReadFile(filepath.Join(c.ConfigDir, w.Path))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Back{}, err
		}
		if !c.is(w, w.Now, !w.Gone) {
			out.Edited = append(out.Edited, w.Path)
		}
		does := w.Path + " put back"
		if !w.Existed {
			does = w.Path + " taken away"
		}
		out.Files = append(out.Files, does)
		if w.Path == "settings.json" {
			c.between(&out, now, w.Was, k.Files)
		} else if w.Existed {
			out.Texts = append(out.Texts, Change{What: clean(w.Path), Now: cleanText(string(w.Was))})
		}
		out.writes = append(out.writes, write{Path: w.Path, Existed: err == nil, Was: now, Gone: !w.Existed, Linked: w.Linked, Now: w.Was, mode: modeOf(w.Path)})
	}
	// The other way round, so the settings never name a theme that has gone.
	slices.Reverse(out.Files)
	slices.Reverse(out.writes)
	return out, nil
}

// Undo does what b says, keeping what it replaces, so the next undo is of
// this one.
func (c Computer) Undo(b Back) error { return c.write(b.writes) }

func modeOf(path string) os.FileMode {
	for _, kind := range folders {
		if strings.HasPrefix(path, kind.name+string(filepath.Separator)) {
			return kind.mode
		}
	}
	return 0o644
}

// between adds to b what changes in settings.json as was becomes now. files are
// all that come back with it, which a theme's name may be in.
func (c Computer) between(b *Back, was, now []byte, files []write) {
	parts := func(data []byte) (ps []settings.Part) {
		if len(data) == 0 {
			return nil
		}
		ps, unknown, err := settings.Parts(data)
		if err != nil {
			unknown = []string{"all of it"}
		}
		for _, p := range ps {
			if p.Wrong != "" {
				unknown = append(unknown, label(p))
			}
		}
		for _, name := range unknown {
			if name = Said(clean(name)); !slices.Contains(b.Unread, name) {
				b.Unread = append(b.Unread, name)
			}
		}
		return slices.DeleteFunc(ps, func(p settings.Part) bool { return p.Wrong != "" })
	}
	before, after, declared := parts(was), parts(now), c.declared()
	here := nameIn(c.ConfigDir)
	comes := func(id string) string {
		for _, w := range files {
			var said struct{ Name string }
			if w.Existed && w.Path == filepath.Join("themes", id+".json") && json.Unmarshal(w.Was, &said) == nil && said.Name != "" {
				return clean(Said(theme.CleanName(said.Name)))
			}
		}
		return here(id)
	}
	in := func(ps []settings.Part, p settings.Part) int {
		return slices.IndexFunc(ps, func(o settings.Part) bool { return samePart(o, p) })
	}
	for _, p := range after {
		old := p.Default()
		if i := in(before, p); i >= 0 {
			old = before[i].Value()
		}
		if !reflect.DeepEqual(old, p.Value()) {
			change := changed(p, showHere(p, old, declared), showHere(p, p.Value(), declared))
			if p.Setting.Name == "theme" && !change.unsaid() {
				change = themeChange(p, old, p.Value(), here, comes)
			}
			b.Settings = append(b.Settings, change)
			b.Runs = addRuns(b.Runs, p, change, declared, true)
		}
	}
	for _, p := range before {
		if in(after, p) < 0 && !reflect.DeepEqual(p.Value(), p.Default()) {
			change := changed(p, showHere(p, p.Value(), declared), show(p, p.Default(), declared))
			change.Costs = "" // it goes back to off
			if p.Setting.Name == "theme" && !change.unsaid() {
				change = themeChange(p, p.Value(), p.Default(), here, comes)
			}
			b.Settings = append(b.Settings, change)
			if p.Setting.Name == "plugins" { // its own default can start something too
				b.Runs = addRuns(b.Runs, p, change, nil, true)
			}
		}
	}
}
