package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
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
// already at their To. With none left the file isn't written.
func Put(path string, moves []Move) ([]Move, error) {
	var made []Move
	err := change(path, func(entries []entry) ([]entry, error) {
		for _, m := range moves {
			if m.From = rawIn(entries, m.Name); !SameValue(m.From, m.To) {
				made = append(made, m)
			}
		}
		return moved(entries, made)
	})
	if err != nil && !errors.Is(err, errNoMoves) {
		return nil, err
	}
	return made, nil
}

// Swap makes moves in the settings file at path, all in one write or none.
// When a setting isn't at its From the error is a *MovedOn.
func Swap(path string, moves []Move) error {
	return change(path, func(entries []entry) ([]entry, error) {
		for _, m := range moves {
			if now := rawIn(entries, m.Name); !SameValue(now, m.From) {
				return nil, &MovedOn{m.Name, now}
			}
		}
		return moved(entries, moves)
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
