package agent

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/AaronMachin/inout/internal/configfile"
)

//go:embed shipped/*.json
var shipped embed.FS

// ErrUnknown is wrapped when no file has an agent's id.
var ErrUnknown = errors.New("there is no such agent")

// Library is the agents there are: InOut's own and a person's, whose file
// wins over InOut's with the same id. The zero value has only InOut's.
type Library struct{ own string }

// Shipped is the agents that come with InOut.
func Shipped() Library { return Library{} }

// Open is those and the ones in own, the person's folder. It must never be
// a folder of a repo or a project, as a file names a program to run. Files
// are read each time they're asked for, so an edit counts from then on.
func Open(own string) Library { return Library{own} }

func (l Library) folder() configfile.Folder {
	files, err := fs.Sub(shipped, "shipped")
	if err != nil {
		panic(err) // the folder is built in
	}
	// Known is left out: set warns about the fields it doesn't know.
	return configfile.Folder{Own: l.own, Shipped: files}
}

// Get is the agent with an id, and what in its file this build doesn't know.
func (l Library) Get(id string) (Definition, []error, error) {
	f, err := l.folder().Read(id)
	if errors.Is(err, configfile.ErrMissing) {
		return Definition{}, nil, fmt.Errorf("%w: %q", ErrUnknown, id)
	}
	if err != nil {
		return Definition{}, nil, err
	}
	// at is err at the line it's about.
	at := func(err error) error {
		var field *FieldError
		if errors.As(err, &field) {
			return f.Problem(field.Field, field.Error())
		}
		return err
	}
	var warnings []error
	for _, w := range f.Warnings {
		warnings = append(warnings, &w)
	}
	d, unknown, err := Parse(id, f.JSON)
	for _, w := range unknown {
		warnings = append(warnings, at(w))
	}
	if err != nil {
		return Definition{}, warnings, at(err)
	}
	return d, warnings, nil
}

// Agents is every agent that can be chosen, and an error for each file that
// can't be used. Get has the warnings about a file.
func (l Library) Agents() (list []Option, errs []error) {
	for _, e := range l.folder().List() {
		d, _, err := l.Get(e.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		list = append(list, Option{e.ID, d.name})
	}
	return list, errs
}
