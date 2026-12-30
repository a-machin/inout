package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
)

// This file is a settings file's values as they're written in it, for the
// list of changes and undoing one (package settingslog).

// Move is one setting going from one value to another. A nil value is a
// setting that isn't in the file.
type Move struct {
	Name string          `json:"name"` // as in Set, dotted inside an object
	From json.RawMessage `json:"from,omitempty"`
	To   json.RawMessage `json:"to,omitempty"`
}

// MovedOn is why Swap changed nothing: the setting Name isn't what the move
// says it is, but Now.
type MovedOn struct {
	Name string
	Now  json.RawMessage
}

func (m *MovedOn) Error() string { return fmt.Sprintf("%s has been changed since", m.Name) }

// RawValue is what the settings file at path has for name, by any name it
// goes by, nil when it has none or there is no file.
func RawValue(path, name string) (json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := parseObject(data)
	if err != nil {
		return nil, unreadable(path, data, err)
	}
	return rawIn(entries, name), nil
}

// rawIn is name's value in entries. Its own name counts over an old one, and
// the last of two counts over the first.
func rawIn(entries []entry, name string) json.RawMessage {
	s, known := Named(name)
	known = known && s.Name == name
	var own, old json.RawMessage
	var look func(entries []entry, under string)
	look = func(entries []entry, under string) {
		for _, e := range entries {
			full := under + e.key
			switch {
			case string(e.value) == "null": // null is not set
			case strings.Contains(e.key, "."): // a name of its own, as in keys
			case full == name || known && strings.EqualFold(full, name):
				own = e.value
			case known && s.isOld(full):
				old = e.value
			default:
				if inner, err := parseObject(e.value); err == nil {
					look(inner, full+".")
				}
			}
		}
	}
	look(entries, "")
	if own == nil {
		own = old
	}
	return own
}

// Raw is value as a settings file has it.
func Raw(value any) (json.RawMessage, error) { return marshal(value) }

// Put gives each setting in moves its To in the settings file at path, all in
// one write, and is the moves with each From as the file had it, less those
// already at their To. With none left the file isn't written. before is called
// with them just before it is, and an error of its stops that.
func Put(path string, moves []Move, before func(made []Move) error) ([]Move, error) {
	return putMoves(path, moves, nil, before)
}

// putMoves is Put, once may, if there is one, has no error for the moves to be
// made in the file's entries.
func putMoves(path string, moves []Move, may func(entries []entry, made []Move) error, before func(made []Move) error) ([]Move, error) {
	var made []Move
	err := change(path, func(entries []entry) ([]entry, error) {
		for _, m := range moves {
			if m.From = rawIn(entries, m.Name); !SameValue(m.From, m.To) {
				made = append(made, m)
			}
		}
		if may != nil && len(made) > 0 {
			if err := may(entries, made); err != nil {
				return nil, err
			}
		}
		after, err := moved(entries, made)
		if err != nil {
			return nil, err
		}
		return after, before(slices.Clone(made))
	})
	if err != nil && !errors.Is(err, errNoMoves) {
		return nil, err
	}
	return made, nil
}

// NoWayBack is why PutBackable changed nothing: Swap couldn't put the setting
// Name back afterwards.
type NoWayBack struct{ Name string }

func (n *NoWayBack) Error() string {
	name := n.Name
	if s, ok := Named(name); ok {
		name = s.Name + " (" + s.Label + ")"
	}
	return "undo couldn't bring back " + name + ", so nothing was changed"
}

// PutBackable is Put of moves that Swap has to be able to take back. When it
// couldn't for one of them, none is made and the error is a *NoWayBack. returns
// is asked of each whether it could, with every value the file has for it.
func PutBackable(path string, moves []Move, returns func(m Move, had []json.RawMessage) bool, before func(made []Move) error) ([]Move, error) {
	return putMoves(path, moves, func(entries []entry, made []Move) error {
		back := make([]Move, len(made))
		for i, m := range made {
			if !returns(m, taken(entries, m.Name)) {
				return &NoWayBack{m.Name}
			}
			back[i] = Move{Name: m.Name, From: m.To, To: m.From}
		}
		after, err := moved(slices.Clone(entries), made)
		if err != nil {
			return err
		}
		if after, err = moved(after, back); err != nil && !errors.Is(err, errNoMoves) {
			return err
		}
		for _, m := range made {
			if !SameValue(rawIn(after, m.Name), m.From) {
				return &NoWayBack{m.Name}
			}
		}
		return nil
	}, before)
}

// Swap makes moves in the settings file at path, all in one write or none.
// When a setting isn't at its From the error is a *MovedOn. before is as in Put.
func Swap(path string, moves []Move, before func() error) error {
	return change(path, func(entries []entry) ([]entry, error) {
		for _, m := range moves {
			if now := rawIn(entries, m.Name); !SameValue(now, m.From) {
				return nil, &MovedOn{m.Name, now}
			}
		}
		after, err := moved(entries, moves)
		if err != nil {
			return nil, err
		}
		return after, before()
	})
}

var errNoMoves = errors.New("nothing to change")

// moved is entries with each of moves at its To.
func moved(entries []entry, moves []Move) ([]entry, error) {
	if len(moves) == 0 {
		return nil, errNoMoves
	}
	for _, m := range moves {
		var err error
		if m.To == nil {
			entries = withoutKey(entries, m.Name)
		} else if entries, err = withValue(entries, m.Name, m.To); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

// SameValue is whether a and b are one value, however they're spaced.
func SameValue(a, b json.RawMessage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	read := func(raw json.RawMessage) (v any, err error) {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber() // or two long numbers can look the same
		err = dec.Decode(&v)
		return v, err
	}
	x, errX := read(a)
	y, errY := read(b)
	return errX == nil && errY == nil && reflect.DeepEqual(x, y)
}
