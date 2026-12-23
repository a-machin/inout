// Package configfile reads the JSON files a person can write to add to what
// InOut ships: a folder of <id>.json, each able to start from another with
// "extends". It says the file, line and column of a mistake. What a file
// means is up to whoever asks for it.
package configfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// Folder is one kind of file, such as themes.
type Folder struct {
	// Own is the person's folder, "" for none. Never a folder of a repo or a
	// project: what's in one of those isn't theirs.
	Own string
	// Shipped has InOut's own files, <id>.json at its top.
	Shipped fs.FS
	// Known is the keys a file can have, such as "name", "colours.accent" and
	// "env". Everything inside one that's listed whole ("env") is known. Any
	// other key is kept and warned about. With no Known, nothing is.
	Known []string
}

// Entry is a file as List gives it.
type Entry struct {
	ID, Name string
	Own      bool // the person's file is the one used
	Shipped  bool // there's a shipped one, hidden by the person's when Own
	Err      error
}

// File is a file with what it extends merged in.
type File struct {
	ID, Name string // Name is the id when the file has none
	Own      bool
	// JSON is the whole merged object, with a name and without "extends".
	JSON json.RawMessage
	// Layers are the files it was made from, the furthest one extended first.
	Layers   []Layer
	Warnings []Problem
	merged   *object
}

// Layer is one file as written.
type Layer struct {
	Path string
	Own  bool
	JSON json.RawMessage
}

// Problem is something wrong in a file. Line and Column count from 1, and
// are 0 when it isn't about one place.
type Problem struct {
	Path         string
	Line, Column int
	Key, Text    string
}

func (p *Problem) Error() string {
	if p.Line == 0 {
		return filepath.Base(p.Path) + ": " + p.Text
	}
	return fmt.Sprintf("%s line %d: %s", filepath.Base(p.Path), p.Line, p.Text)
}

// ErrMissing is wrapped when no file has an id.
var ErrMissing = errors.New("there is no such file")

// maxSize is the biggest file read, so naming the wrong one can't fill the
// memory.
const maxSize = 1 << 20

func tooBig(path string) error { return &Problem{Path: path, Text: "the file is over 1 MB"} }

var goodID = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// read is one file's text, as the person's or the shipped one.
func (f Folder) read(id string, own bool) (path string, data []byte, err error) {
	missing := fmt.Errorf("%w: %q", ErrMissing, id)
	if !goodID.MatchString(id) {
		return "", nil, missing
	}
	path = id + ".json"
	if !own {
		if f.Shipped == nil {
			return path, nil, missing
		}
		data, err = fs.ReadFile(f.Shipped, path)
	} else {
		if f.Own == "" {
			return path, nil, missing
		}
		// The folder is asked for the name, as a Mac finds Nord.json for nord.
		in, lerr := os.ReadDir(f.Own)
		if errors.Is(lerr, fs.ErrNotExist) || errors.Is(lerr, syscall.ENOTDIR) ||
			lerr == nil && !slices.ContainsFunc(in, func(e fs.DirEntry) bool { return e.Name() == path }) {
			return path, nil, missing
		}
		path = filepath.Join(f.Own, path)
		var st os.FileInfo
		if st, err = os.Stat(path); err == nil {
			if !st.Mode().IsRegular() {
				return path, nil, &Problem{Path: path, Text: "this isn't a file"}
			}
			if st.Size() > maxSize {
				return path, nil, tooBig(path)
			}
			data, err = os.ReadFile(path)
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return path, nil, missing
	}
	return path, data, err
}

// List is every file, the shipped ids in order and then the person's own.
func (f Folder) List() []Entry {
	ids := func(entries []fs.DirEntry) []string {
		var out []string
		for _, e := range entries {
			if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && goodID.MatchString(id) && !e.IsDir() {
				out = append(out, id)
			}
		}
		slices.Sort(out)
		return out
	}
	var shipped, own []string
	if f.Shipped != nil {
		found, _ := fs.ReadDir(f.Shipped, ".")
		shipped = ids(found)
	}
	if f.Own != "" {
		found, _ := os.ReadDir(f.Own) // no folder, no files
		own = ids(found)
	}
	var out []Entry
	add := func(id string) {
		e := Entry{ID: id, Name: id, Own: slices.Contains(own, id), Shipped: slices.Contains(shipped, id)}
		file, err := f.Read(id)
		if e.Err = err; err == nil {
			e.Name = file.Name
		}
		out = append(out, e)
	}
	for _, id := range shipped {
		add(id)
	}
	for _, id := range own {
		if !slices.Contains(shipped, id) {
			add(id)
		}
	}
	return out
}

// Read is the file with an id, the person's before the shipped one.
func (f Folder) Read(id string) (File, error) {
	path, data, err := f.read(id, true)
	if errors.Is(err, ErrMissing) {
		return f.ReadShipped(id)
	}
	if err != nil {
		return File{}, err
	}
	return f.load(id, true, path, data)
}

// ReadShipped is the shipped file with an id, whatever the person has.
func (f Folder) ReadShipped(id string) (File, error) {
	path, data, err := f.read(id, false)
	if err != nil {
		return File{}, err
	}
	return f.load(id, false, path, data)
}

// Parse is the file with an id as it would be if the person's held data.
func (f Folder) Parse(id string, data []byte) (File, error) {
	return f.load(id, true, filepath.Join(f.Own, id+".json"), data)
}

// load reads data as the file id and merges it over what it extends.
func (f Folder) load(id string, own bool, path string, data []byte) (File, error) {
	out := File{ID: id, Name: id, Own: own}
	if len(data) > maxSize {
		return File{}, tooBig(path)
	}
	type step struct {
		id  string
		own bool
	}
	var been []step
	var layers []*object
	name := ""
	for at := (step{id, own}); ; {
		been = append(been, at)
		data = bytes.TrimPrefix(data, []byte("\ufeff")) // which some editors start a file with
		obj, warnings, err := parse(path, data)
		if err != nil {
			return File{}, err
		}
		if at.own {
			// A shipped file's keys are InOut's to get right, in its tests.
			warnings = append(warnings, f.unknown(obj, "")...)
			slices.SortStableFunc(warnings, func(a, b Problem) int { return a.Line - b.Line })
			out.Warnings = append(out.Warnings, warnings...)
		}
		// The name of a file of another id isn't this one's.
		if n := obj.get("name"); n != nil {
			var s string
			if json.Unmarshal(n.raw, &s) != nil {
				return File{}, n.problem("name", "name has to be text in quotes")
			}
			if name == "" && at.id == id {
				name = s
			}
		}
		layers = append(layers, obj)
		out.Layers = append(out.Layers, Layer{Path: path, Own: at.own, JSON: data})
		ext := obj.get("extends")
		if ext == nil {
			break
		}
		var next string
		if json.Unmarshal(ext.raw, &next) != nil || next == "" {
			return File{}, ext.problem("extends", "extends has to be the name of another file, in quotes")
		}
		// A person's file starts from another of theirs, or from the shipped
		// one. A shipped one, and one that names itself, from the shipped one.
		to := step{next, at.own && next != at.id}
		if to.own {
			path, data, err = f.read(next, true)
			if errors.Is(err, ErrMissing) {
				to.own = false
			}
		}
		if slices.Contains(been, to) {
			var ids []string
			for _, b := range been {
				ids = append(ids, b.id)
			}
			return File{}, ext.problem("extends", "these extend each other in a loop: "+strings.Join(append(ids, next), ", "))
		}
		if !to.own {
			path, data, err = f.read(next, false)
		}
		if errors.Is(err, ErrMissing) {
			text := fmt.Sprintf("extends %q, and there is no such file", next)
			if next == at.id {
				text = fmt.Sprintf("extends itself, and there is no shipped %q to start from", next)
			}
			return File{}, ext.problem("extends", text)
		}
		if err != nil {
			return File{}, err
		}
		at = to
	}
	slices.Reverse(layers)
	slices.Reverse(out.Layers)
	merged := &object{}
	for _, l := range layers {
		merged.merge(l)
	}
	merged.remove("extends")
	if name != "" {
		out.Name = name
	}
	text, err := json.Marshal(out.Name)
	if err != nil {
		return File{}, err
	}
	if n := merged.get("name"); n == nil {
		merged.add("name", value{raw: text})
	} else if n.raw = text; name == "" {
		n.path = "" // it's in another file, whose name isn't this one's
	}
	var b bytes.Buffer
	merged.write(&b)
	out.JSON, out.merged = b.Bytes(), merged
	return out, nil
}

// Problem is text about the value of key (such as "colours.accent"), at the
// place it was written, whichever file that is in.
func (f File) Problem(key, text string) *Problem {
	v := f.merged.find(key)
	if v == nil || v.path == "" {
		p := &Problem{Key: key, Text: text}
		if len(f.Layers) > 0 {
			p.Path = f.Layers[len(f.Layers)-1].Path
		}
		return p
	}
	return v.problem(key, text)
}

// unknown is a warning for each key of o that isn't Known, o being at under
// in the file.
func (f Folder) unknown(o *object, under string) []Problem {
	if f.Known == nil {
		return nil
	}
	var out []Problem
	for _, m := range o.members {
		key := under + m.key
		switch {
		case key == "extends", !strings.Contains(m.key, ".") && slices.Contains(f.Known, key):
		case !strings.Contains(m.key, ".") && slices.ContainsFunc(f.Known, func(k string) bool { return strings.HasPrefix(k, key+".") }):
			if m.value.object != nil {
				out = append(out, f.unknown(m.value.object, key+".")...)
			}
		default:
			out = append(out, *m.value.problem(key, fmt.Sprintf("InOut doesn't know %q, so it does nothing", key)))
		}
	}
	return out
}

// Write saves data as the person's file with an id, once it's sure it
// reads. The old file is replaced in one step, and one kept as a link stays
// a link.
func (f Folder) Write(id string, data []byte) error {
	if f.Own == "" || !goodID.MatchString(id) {
		return fmt.Errorf("%q can't be the name of a file: use letters, digits, - and _", id)
	}
	if _, err := f.Parse(id, data); err != nil {
		return err
	}
	if err := os.MkdirAll(f.Own, 0o755); err != nil {
		return err
	}
	path := filepath.Join(f.Own, id+".json")
	for range 10 { // a link can be to a link, or to a file not there yet
		to, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		path = to
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".configfile-*.tmp")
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
