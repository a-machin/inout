package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
		out = append(out, entry{k.(string), v, at})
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
		if e.key != path[0] {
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
	raw, err := marshal(value)
	if err != nil {
		return err
	}
	return change(path, func(entries []entry) ([]entry, error) {
		return putPath(entries, strings.Split(key, "."), raw)
	})
}

// change rewrites the settings file at path as edit leaves its entries, in
// one step, as Set says.
func change(path string, edit func([]entry) ([]entry, error)) error {
	// A settings file kept as a link (a dotfiles setup) stays a link: the
	// change goes to the file it points at.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	var entries []entry
	mode := os.FileMode(0o644)
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		}
		if entries, err = parseObject(data); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrUnreadable, path, err)
		}
	}
	if entries, err = edit(entries); err != nil {
		return fmt.Errorf("settings %s: %w", path, err)
	}
	flat, err := encodeObject(entries)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, flat, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// A temporary file of its own, so two writers at once never share one.
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(out.Bytes())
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
