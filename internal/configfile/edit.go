package configfile

// This file changes the person's files, keeping what it isn't asked to change.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Change is a value to put at a key, such as "colours.accent".
type Change struct {
	Key   string
	Value any
}

// Edit is data, a file's text, with changes made and the keys in clear taken
// out. The rest stays as it was, in its order, keys nobody knows too. path
// is only for saying where a mistake is.
func Edit(path string, data []byte, set []Change, clear []string) ([]byte, error) {
	o, _, err := parse(path, bytes.TrimPrefix(data, []byte("\ufeff")))
	if err != nil {
		return nil, err
	}
	for _, c := range set {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(c.Value); err != nil {
			return nil, err
		}
		in, last := o, c.Key
		if at, key, ok := strings.Cut(c.Key, "."); ok {
			v := o.get(at)
			if v == nil {
				o.add(at, value{object: &object{}})
				v = o.get(at)
			}
			if v.object == nil {
				return nil, v.problem(at, at+" has to be an object, in { }")
			}
			in, last = v.object, key
		}
		v := value{raw: bytes.TrimSpace(b.Bytes())}
		if was := in.get(last); was != nil {
			*was = v
		} else {
			in.add(last, v)
		}
	}
	for _, k := range clear {
		at, key, ok := strings.Cut(k, ".")
		if !ok {
			o.remove(k)
			continue
		}
		if v := o.get(at); v != nil && v.object != nil && v.object.get(key) != nil {
			if v.object.remove(key); len(v.object.members) == 0 {
				o.remove(at)
			}
		}
	}
	var flat, out bytes.Buffer
	o.write(&flat)
	if err := json.Indent(&out, flat.Bytes(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// Remove deletes the person's file with an id. A shipped one stays.
func (f Folder) Remove(id string) error {
	if f.Own == "" || !goodID.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrMissing, id)
	}
	return os.Remove(filepath.Join(f.Own, id+".json"))
}
