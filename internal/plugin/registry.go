package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"

	"github.com/AaronMachin/inout/internal/store"
)

// Installed is one plugin's entry in plugins.json.
type Installed struct {
	Source  string   `json:"source"`
	Tag     string   `json:"tag,omitempty"`
	Granted []string `json:"granted"`
	Enabled bool     `json:"enabled"`
	// Agents is the commands agents may run without the user being asked, as
	// the user agreed when it was installed or updated.
	Agents []string `json:"agents,omitempty"`
}

// Registry is plugins.json: what is installed, in install order (badges are
// drawn in it). On disk it is one JSON object whose keys keep IDs' order.
type Registry struct {
	IDs     []string
	Plugins map[string]Installed
}

// Put records in under id. An id already there keeps its place; a new one
// goes last.
func (r *Registry) Put(id string, in Installed) {
	if r.Plugins == nil {
		r.Plugins = map[string]Installed{}
	}
	if _, ok := r.Plugins[id]; !ok {
		r.IDs = append(r.IDs, id)
	}
	r.Plugins[id] = in
}

// Remove drops id, if it is there.
func (r *Registry) Remove(id string) {
	delete(r.Plugins, id)
	r.IDs = slices.DeleteFunc(r.IDs, func(s string) bool { return s == id })
}

// MarshalJSON writes the keys in IDs' order.
func (r Registry) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, id := range r.IDs {
		if i > 0 {
			b.WriteByte(',')
		}
		in := r.Plugins[id]
		if in.Granted == nil {
			in.Granted = []string{}
		}
		key, err := json.Marshal(id)
		if err != nil {
			return nil, err
		}
		val, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(val)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON reads the keys in the order written. A repeated key keeps
// its first place and its last value.
func (r *Registry) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return errors.New("plugins.json must be an object")
	}
	out := Registry{Plugins: map[string]Installed{}}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		id, _ := kt.(string)
		var in Installed
		if err := dec.Decode(&in); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		if in.Granted == nil {
			in.Granted = []string{}
		}
		out.Put(id, in)
	}
	*r = out
	return nil
}

// LoadRegistry reads path. A missing file is an empty registry.
func LoadRegistry(path string) (Registry, error) {
	empty := Registry{Plugins: map[string]Installed{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var r Registry
	if err := json.Unmarshal(data, &r); err != nil {
		return empty, fmt.Errorf("plugins %s: %w", path, err)
	}
	return r, nil
}

// SaveRegistry writes r to path, indented by two spaces.
func SaveRegistry(path string, r Registry) error {
	raw, err := r.MarshalJSON()
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return store.WriteFile(path, out.Bytes())
}

// Locked is one git install's entry in plugins.lock.
type Locked struct {
	URL    string `json:"url"`
	Tag    string `json:"tag"`
	Commit string `json:"commit"`
}

// LoadLock reads path. A missing file is an empty lock.
func LoadLock(path string) (map[string]Locked, error) {
	l := map[string]Locked{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(data, &l); err != nil {
		return map[string]Locked{}, fmt.Errorf("plugins lock %s: %w", path, err)
	}
	if l == nil {
		l = map[string]Locked{}
	}
	return l, nil
}

// SaveLock writes l to path with its keys sorted, indented by two spaces.
func SaveLock(path string, l map[string]Locked) error {
	ids := make([]string, 0, len(l))
	for id := range l {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b bytes.Buffer
	b.WriteByte('{')
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(id)
		val, err := json.Marshal(l[id])
		if err != nil {
			return err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(val)
	}
	b.WriteByte('}')
	var out bytes.Buffer
	if err := json.Indent(&out, b.Bytes(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return store.WriteFile(path, out.Bytes())
}
