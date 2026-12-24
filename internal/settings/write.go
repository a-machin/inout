package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrUnreadable is wrapped by Set when the settings file exists but isn't a
// JSON object, so Set leaves it alone rather than lose what's in it.
var ErrUnreadable = errors.New("settings file can't be read")

// entry is one key of a JSON object with its value kept as written.
type entry struct {
	key   string
	value json.RawMessage
	at    int // where the key ends in what was parsed
	from  int // where the value starts
}

// parseObject reads a JSON object into its entries, in file order.
func parseObject(data []byte) ([]entry, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("not a JSON object")
	}
	var out []entry
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		at := int(dec.InputOffset())
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, entry{k.(string), v, at, int(dec.InputOffset()) - len(v)})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("text after the JSON object")
	}
	return out, nil
}

// encodeObject writes entries back as a JSON object, in order.
func encodeObject(entries []entry) ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range entries {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := marshal(e.key)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(e.value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// put replaces key's value in place, or adds it last. With a key that is
// there twice it's the last one's, which is the one that counts.
func put(entries []entry, key string, value json.RawMessage) []entry {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].key == key {
			entries[i].value = value
			return entries
		}
	}
	return append(entries, entry{key: key, value: value})
}

// putPath sets the value at path inside entries, each name but the last an
// object holding the next, made when missing.
func putPath(entries []entry, path []string, value json.RawMessage) ([]entry, error) {
	if len(path) == 1 {
		return put(entries, path[0], value), nil
	}
	var inner []entry
	for _, e := range entries {
		if e.key != path[0] || string(e.value) == "null" { // null is not set
			continue
		}
		var err error
		if inner, err = parseObject(e.value); err != nil {
			return nil, fmt.Errorf("%s is not an object: %w", path[0], err)
		}
	}
	inner, err := putPath(inner, path[1:], value)
	if err != nil {
		return nil, err
	}
	raw, err := encodeObject(inner)
	if err != nil {
		return nil, err
	}
	return put(entries, path[0], raw), nil
}

// marshal encodes value as JSON without turning <, > and & into escapes, so a
// string reads in the file as it was typed.
func marshal(value any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// Set changes one setting in the file at path and leaves the rest as it was:
// the other keys keep their order, and keys InOut doesn't know are kept. key
// is a top-level name, or a dotted path to one inside objects
// (keyPopup.corner, plugins.notes.askHours), whose missing objects are made.
// A missing file is made. A file that doesn't parse gives an error wrapping
// ErrUnreadable and isn't touched.
func Set(path, key string, value any) error {
	edit, err := setting(key, value)
	if err != nil {
		return err
	}
	return change(path, edit)
}

// setting is the edit that gives key a value.
func setting(key string, value any) (func([]entry) ([]entry, error), error) {
	raw, err := marshal(value)
	if err != nil {
		return nil, err
	}
	return func(entries []entry) ([]entry, error) { return withValue(entries, key, raw) }, nil
}

// withValue is entries with key at value, under that name only.
func withValue(entries []entry, key string, value json.RawMessage) ([]entry, error) {
	entries, err := putPath(entries, strings.Split(key, "."), value)
	if s, ok := Named(key); err == nil && ok && s.Name == key {
		entries = without(entries, func(name string, _ json.RawMessage) bool { return name != key && s.called(name) })
	}
	return entries, err
}

// Clear takes the setting called key out of the file at path, by any name it
// goes by, so it's its default again. An object left with nothing in it goes
// too. Otherwise it is as Set.
func Clear(path, key string) error {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return change(path, clearing(key))
}

// clearing is the edit that takes key out.
func clearing(key string) func([]entry) ([]entry, error) {
	return func(entries []entry) ([]entry, error) { return withoutKey(entries, key), nil }
}

// withoutKey is entries without key, by any name it goes by.
func withoutKey(entries []entry, key string) []entry {
	s, ok := Named(key)
	return without(entries, func(name string, _ json.RawMessage) bool { return name == key || ok && s.called(name) })
}

// taken is every value withoutKey would take out of entries for key. There's
// more than one when it's there twice, or by an old name too.
func taken(entries []entry, key string) (values []json.RawMessage) {
	s, ok := Named(key)
	without(entries, func(name string, value json.RawMessage) bool {
		if name != key && !(ok && s.called(name)) {
			return false
		}
		if string(value) != "null" { // null is not set
			values = append(values, value)
		}
		return true
	})
	return values
}

// called reports whether name is one s goes by, whatever its case.
func (s Setting) called(name string) bool { return strings.EqualFold(s.Name, name) || s.isOld(name) }

// without is entries less those whose full name, dotted inside an object,
// gone reports, and less an object that leaves empty.
func without(entries []entry, gone func(name string, value json.RawMessage) bool) []entry {
	var in func(entries []entry, under string) []entry
	in = func(entries []entry, under string) []entry {
		var out []entry
		for _, e := range entries {
			if gone(under+e.key, e.value) {
				continue
			}
			if inner, err := parseObject(e.value); err == nil && len(inner) > 0 {
				if left := in(inner, under+e.key+"."); len(left) == 0 {
					continue
				} else if len(left) < len(inner) || !sameValues(left, inner) {
					e.value, _ = encodeObject(left) // names and values that were read encode
				}
			}
			out = append(out, e)
		}
		return out
	}
	return in(entries, "")
}

func sameValues(a, b []entry) bool {
	return slices.EqualFunc(a, b, func(x, y entry) bool { return bytes.Equal(x.value, y.value) })
}

// change rewrites the settings file at path as edit leaves its entries, in
// one step, as Set says.
func change(path string, edit func([]entry) ([]entry, error)) error {
	// A settings file kept as a link (a dotfiles setup) stays a link: the
	// change goes to the file it points at.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// The folder is locked, so of two programs changing the file at once the
	// second reads what the first wrote.
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := Lock(dir); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	data, err := os.ReadFile(path)
	if err == nil {
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		}
	}
	text, err := changed(path, data, err, edit)
	if err != nil {
		return err
	}
	// A temporary file of its own, so two writers at once never share one.
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, mode)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// changed is the text of a settings file as edit leaves it, from what reading
// the one at path gave.
func changed(path string, data []byte, err error, edit func([]entry) ([]entry, error)) ([]byte, error) {
	var entries []entry
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if entries, err = parseObject(data); err != nil {
			return nil, unreadable(path, data, err)
		}
	}
	if entries, err = edit(entries); err != nil {
		return nil, fmt.Errorf("settings %s: %w", path, err)
	}
	return fileText(entries)
}

// fileText is entries as settings.json has them, two spaces in for each level.
func fileText(entries []entry) ([]byte, error) {
	flat, err := encodeObject(entries)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, flat, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}
