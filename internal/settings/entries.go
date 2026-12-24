package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// This file is changing one entry of a setting that is a table or a list, for
// an editor of it. Whatever it isn't asked to change stays as it's written, a
// mistake and names InOut doesn't know included.

// TableEntry is one of a table's, as it's written.
type TableEntry struct {
	Name  string
	Value json.RawMessage
}

// Entries is what the table raw has, in its order, the last of two with one
// name being the one that counts. ok is false when raw isn't an object. None is
// an empty one.
func Entries(raw json.RawMessage) (out []TableEntry, ok bool) {
	if raw == nil {
		return nil, true
	}
	entries, err := parseObject(raw)
	if err != nil {
		return nil, false
	}
	for _, e := range entries {
		if i := slices.IndexFunc(out, func(o TableEntry) bool { return o.Name == e.key }); i >= 0 {
			out[i].Value = e.value
			continue
		}
		out = append(out, TableEntry{e.key, e.value})
	}
	return out, true
}

// WithEntry is the table raw with name at value, or without it for a nil one,
// and nil when that leaves nothing in it. A raw that isn't an object is
// replaced.
func WithEntry(raw json.RawMessage, name string, value any) (json.RawMessage, error) {
	entries, err := parseObject(raw)
	if err != nil {
		entries = nil
	}
	if value == nil {
		entries = slices.DeleteFunc(entries, func(e entry) bool { return e.key == name })
	} else {
		text, err := marshal(value)
		if err != nil {
			return nil, err
		}
		entries = put(entries, name, text)
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return encodeObject(entries)
}

// Items is what the list raw has, each as it's written. ok is false when raw
// isn't a list. None is an empty one.
func Items(raw json.RawMessage) (out []json.RawMessage, ok bool) {
	if raw == nil {
		return nil, true
	}
	return out, json.Unmarshal(raw, &out) == nil
}

// ErrMoved is WithItem's error when the item isn't in the list any more.
var ErrMoved = errors.New("it has been changed somewhere else meanwhile")

// WithItem is the list raw with the item was, which is at or near place at, as
// to: added last when was is nil, taken out when to is nil. It's nil when that
// leaves nothing in it.
func WithItem(raw json.RawMessage, at int, was, to json.RawMessage) (json.RawMessage, error) {
	items, _ := Items(raw)
	if was == nil {
		items = append(items, to)
	} else {
		if at < 0 || at >= len(items) || !bytes.Equal(items[at], was) {
			at = slices.IndexFunc(items, func(i json.RawMessage) bool { return bytes.Equal(i, was) })
		}
		switch {
		case at < 0:
			return nil, ErrMoved
		case to == nil:
			items = slices.Delete(items, at, at+1)
		default:
			items[at] = to
		}
	}
	if len(items) == 0 {
		return nil, nil
	}
	return marshal(items)
}
