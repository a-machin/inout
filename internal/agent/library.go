package agent

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed shipped/*.json
var shipped embed.FS

// ErrUnknown is wrapped when no file has an agent's id.
var ErrUnknown = errors.New("there is no such agent")

// Library is the agents there are. The zero value has the shipped ones.
type Library struct{ files fs.FS }

// Shipped is the agents that come with InOut.
func Shipped() Library {
	files, err := fs.Sub(shipped, "shipped")
	if err != nil {
		panic(err) // the folder is built in
	}
	return Library{files}
}

// Get is the agent with an id, and what in its file this build doesn't know.
func (l Library) Get(id string) (Definition, []error, error) {
	if l.files == nil {
		l = Shipped()
	}
	data, err := fs.ReadFile(l.files, id+".json")
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
		return Definition{}, nil, fmt.Errorf("%w: %q", ErrUnknown, id)
	}
	if err != nil {
		return Definition{}, nil, err
	}
	d, warnings, err := Parse(id, data)
	if err != nil {
		err = fmt.Errorf("%s.json: %w", id, err)
	}
	return d, warnings, err
}

// Agents is every agent that can be chosen, and an error for each file that
// can't be used.
func (l Library) Agents() (list []Option, errs []error) {
	if l.files == nil {
		l = Shipped()
	}
	names, err := fs.Glob(l.files, "*.json")
	if err != nil {
		return nil, []error{err}
	}
	for _, n := range names {
		id := strings.TrimSuffix(n, ".json")
		d, _, err := l.Get(id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		list = append(list, Option{id, d.name})
	}
	return list, errs
}
