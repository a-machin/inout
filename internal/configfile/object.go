package configfile

// This file is JSON read with the place of every value, and merged.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// value is a value as written, and where. object is set when it is one.
type value struct {
	raw          json.RawMessage
	object       *object
	path         string
	line, column int
}

func (v *value) problem(key, text string) *Problem {
	return &Problem{Path: v.path, Line: v.line, Column: v.column, Key: key, Text: text}
}

type member struct {
	key   string
	value value
}

// object is a JSON object, its keys in the order they were written. Its
// zero value is empty.
type object struct {
	members []*member
	byKey   map[string]*member
}

func (o *object) get(key string) *value {
	if m := o.byKey[key]; m != nil {
		return &m.value
	}
	return nil
}

// find is the value at key, such as "colours.accent". A key can have dots of
// its own. Where the way there meets something that isn't an object, that is
// what it finds.
func (o *object) find(key string) *value {
	if o == nil {
		return nil
	}
	if v := o.get(key); v != nil {
		return v
	}
	for i := range len(key) {
		if key[i] != '.' {
			continue
		}
		if v := o.get(key[:i]); v != nil {
			if v.object == nil {
				return v
			}
			if in := v.object.find(key[i+1:]); in != nil {
				return in
			}
		}
	}
	return nil
}

func (o *object) add(key string, v value) {
	if o.byKey == nil {
		o.byKey = map[string]*member{}
	}
	m := &member{key: key, value: v}
	o.members, o.byKey[key] = append(o.members, m), m
}

func (o *object) remove(key string) {
	o.members = slices.DeleteFunc(o.members, func(m *member) bool { return m.key == key })
	delete(o.byKey, key)
}

// merge puts over's members on o: objects key by key, anything else whole.
// It copies the objects, so merging into one later leaves the file it came
// from. An object in both is said to be where over has it.
func (o *object) merge(over *object) {
	for _, m := range over.members {
		v, was := m.value, o.get(m.key)
		if v.object != nil {
			inner := &object{}
			if was != nil && was.object != nil {
				inner = was.object
			}
			inner.merge(v.object)
			v.object = inner
		}
		if was == nil {
			o.add(m.key, v)
		} else {
			*was = v
		}
	}
}

func (o *object) write(b *bytes.Buffer) {
	b.WriteByte('{')
	for i, m := range o.members {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(m.key) // a string always can be
		b.Write(key)
		b.WriteByte(':')
		if m.value.object != nil {
			m.value.object.write(b)
		} else {
			b.Write(m.value.raw)
		}
	}
	b.WriteByte('}')
}

// maxDepth is how many objects can be inside each other.
const maxDepth = 64

// source is a file being read. lines is where each line starts.
type source struct {
	path  string
	data  []byte
	lines []int
	deep  *Problem // the first object too far inside others
	warn  []Problem
}

// place is the line and column of the byte at offset.
func (s *source) place(offset int) (line, column int) {
	offset = min(max(offset, 0), len(s.data))
	line, found := slices.BinarySearch(s.lines, offset)
	if found {
		line++
	}
	// A line of a file is short, but one with no line breaks is all of it.
	from := s.lines[line-1]
	if offset-from > 10_000 {
		return line, offset - from + 1
	}
	return line, utf8.RuneCount(s.data[from:offset]) + 1
}

func (s *source) problem(offset int, text string) *Problem {
	line, column := s.place(offset)
	return &Problem{Path: s.path, Line: line, Column: column, Text: text}
}

// parse reads data as one JSON object.
func parse(path string, data []byte) (*object, []Problem, error) {
	s := &source{path: path, data: data, lines: []int{0}}
	for i, c := range data {
		if c == '\n' {
			s.lines = append(s.lines, i+1)
		}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil, s.problem(0, "the file is empty")
	}
	var whole json.RawMessage
	if err := json.Unmarshal(data, &whole); err != nil {
		var bad *json.SyntaxError
		if !errors.As(err, &bad) {
			return nil, nil, &Problem{Path: path, Text: err.Error()}
		}
		if int(bad.Offset) >= len(data) && strings.Contains(bad.Error(), "unexpected end") {
			return nil, nil, s.problem(len(bytes.TrimRight(data, " \t\r\n")), "the file ends too soon: a } or ] or \" is missing")
		}
		return nil, nil, s.problem(int(bad.Offset)-1, bad.Error())
	}
	at := s.skip(0)
	if data[at] != '{' {
		return nil, nil, s.problem(at, "the file has to be one JSON object, in { }")
	}
	o, _ := s.object(at, "", 1)
	if s.deep != nil {
		return nil, nil, s.deep
	}
	return o, s.warn, nil
}

// skip is the first byte from at that isn't a space, a comma or a colon.
// The text is known to be good JSON by now.
func (s *source) skip(at int) int {
	for at < len(s.data) && strings.IndexByte(" \t\r\n,:", s.data[at]) >= 0 {
		at++
	}
	return at
}

// object reads the object that starts at at, whose keys are under under, and
// gives where it ends.
func (s *source) object(at int, under string, depth int) (*object, int) {
	o := &object{}
	for at = s.skip(at + 1); s.data[at] != '}'; at = s.skip(at) {
		end := s.end(at)
		var key string
		_ = json.Unmarshal(s.data[at:end], &key) // good JSON, as checked
		at = s.skip(end)
		v := value{path: s.path}
		v.line, v.column = s.place(at)
		if s.data[at] == '{' && depth == maxDepth {
			if s.deep == nil {
				s.deep = v.problem("", "there are too many objects inside each other here")
			}
			end = s.end(at)
		} else if s.data[at] == '{' {
			v.object, end = s.object(at, under+key+".", depth+1)
		} else {
			end = s.end(at)
			v.raw = s.data[at:end]
			if s.deep == nil && nested(v.raw) > maxDepth {
				s.deep = v.problem("", "there are too many lists inside each other here")
			}
		}
		at = end
		if was := o.get(key); was != nil {
			s.warn = append(s.warn, *v.problem(under+key, fmt.Sprintf("%q is here twice, and the last one is used", under+key)))
			*was = v
			continue
		}
		o.add(key, v)
	}
	return o, at + 1
}

// nested is how far lists and objects are inside each other in raw.
func nested(raw []byte) int {
	depth, most, quoted := 0, 0, false
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			depth++
			most = max(most, depth)
		case c == ']' || c == '}':
			depth--
		}
	}
	return most
}

// end is where the value that starts at at stops.
func (s *source) end(at int) int {
	depth := 0
	for i := at; i < len(s.data); i++ {
		switch c := s.data[i]; {
		case c == '"':
			for i++; s.data[i] != '"'; i++ {
				if s.data[i] == '\\' {
					i++
				}
			}
			if depth == 0 {
				return i + 1
			}
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			if depth == 0 {
				return i // the end of what a number or a word is in
			}
			if depth--; depth == 0 {
				return i + 1
			}
		case depth == 0 && strings.IndexByte(" \t\r\n,:", c) >= 0:
			return i
		}
	}
	return len(s.data)
}
