package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, entry{k.(string), v})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err == nil {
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
		k, err := json.Marshal(e.key)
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

// put replaces key's value in place, or adds it last.
func put(entries []entry, key string, value json.RawMessage) []entry {
	for i := range entries {
		if entries[i].key == key {
			entries[i].value = value
			return entries
		}
	}
	return append(entries, entry{key, value})
}

// Set changes one setting in the file at path and leaves the rest as it was:
// the other keys keep their order, and keys InOut doesn't know are kept. key
// is a top-level name, or parent.child for one level down (keyPopup.corner).
// A missing file is made. A file that doesn't parse gives an error wrapping
// ErrUnreadable and isn't touched.
func Set(path, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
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
	if parent, child, nested := strings.Cut(key, "."); nested {
		var inner []entry
		for _, e := range entries {
			if e.key != parent {
				continue
			}
			if inner, err = parseObject(e.value); err != nil {
				return fmt.Errorf("settings %s: %s is not an object: %w", path, parent, err)
			}
		}
		inner = put(inner, child, raw)
		if raw, err = encodeObject(inner); err != nil {
			return err
		}
		key = parent
	}
	entries = put(entries, key, raw)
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
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out.Bytes(), mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
