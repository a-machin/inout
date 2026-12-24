package settings

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// This file is finding a setting by typing: its label, its name in the file,
// what it does, its choices, or another word for it.

// Entry is something typing can find.
type Entry struct {
	Name, Label, About string
	Find               string   // more words for it, never shown
	Choices            []string // as they're shown
	Last               bool     // of two found as well, the other is first
}

// Entry is s as typing finds it.
func (s Setting) Entry() Entry {
	e := Entry{Name: s.Name, Label: s.Label, About: s.About, Find: s.Find}
	if s.Choices != nil {
		for _, c := range s.Choices() {
			e.Choices = append(e.Choices, c.Label)
		}
	}
	return e
}

// Finder finds entries. It has their words ready, so it's made once and asked
// at each key.
type Finder struct {
	entries []findWords
	names   []string // as in the file, in lower case
	last    []bool
}

// findWords is an entry's words in the order they count for, best first.
type findWords [findFields][]string

const (
	inLabel = iota
	inFind
	inChoices
	inName
	inAbout
	findFields
)

func NewFinder(entries []Entry) *Finder {
	f := &Finder{}
	for _, e := range entries {
		f.names, f.last = append(f.names, strings.ToLower(e.Name)), append(f.last, e.Last)
		f.entries = append(f.entries, findWords{
			inLabel:   findSplit(e.Label),
			inFind:    findSplit(e.Find),
			inChoices: findSplit(strings.Join(e.Choices, " ")),
			// As one word too, for someone typing it as it is in the file.
			inName:  append(findSplit(apart(e.Name)), findSplit(e.Name)...),
			inAbout: findSplit(e.About),
		})
	}
	return f
}

// idle is words that say nothing of which setting is meant.
var idle = map[string]bool{"a": true, "an": true, "and": true, "change": true, "do": true, "does": true, "for": true, "go": true,
	"how": true, "i": true, "in": true, "is": true, "it": true, "make": true, "me": true, "my": true, "of": true, "on": true,
	"set": true, "setting": true, "settings": true, "stop": true, "the": true, "to": true, "turn": true, "what": true, "when": true, "with": true}

// Find is which entries what was typed finds, best first: those with every
// word, else those with the most of them, else those a slip away. It's nil
// when nothing is typed.
func (f *Finder) Find(typed string) []int {
	words := findSplit(typed)
	if len(words) == 0 {
		return nil
	}
	if out := f.having(words, len(words), startsWith); out != nil {
		// One typed as it is in the file is the one meant.
		if i := slices.Index(f.names, strings.ToLower(strings.TrimSpace(typed))); i >= 0 {
			out = append([]int{i}, slices.DeleteFunc(out, func(o int) bool { return o == i })...)
		}
		return out
	}
	// "change the colour" is a colour, whatever else is in it.
	if telling := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return idle[w] }); len(telling) > 0 {
		words = telling
	}
	for _, like := range []func(a, b string) bool{startsWith, slip} {
		for n := len(words); n > 0; n-- {
			if out := f.having(words, n, like); out != nil {
				return out
			}
		}
	}
	return nil
}

// Whole is which entries have every word typed, best first, the idle ones aside.
// It's Find without the near misses.
func (f *Finder) Whole(typed string) []int {
	words := findSplit(typed)
	telling := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return idle[w] })
	if len(telling) == 0 {
		return nil
	}
	if out := f.having(words, len(words), startsWith); out != nil {
		return out
	}
	return f.having(telling, len(telling), startsWith)
}

// Word is which entries have typed, one short word, as a whole word of their
// name, their other words or their choices.
func (f *Finder) Word(typed string) (out []int) {
	words := findSplit(typed)
	if len(words) != 1 || idle[words[0]] {
		return nil
	}
	for _, i := range f.having(words, 1, func(string, string) bool { return false }) {
		if e := f.entries[i]; e.cost(words[0], func(string, string) bool { return false }) < 2*inName {
			out = append(out, i)
		}
	}
	return out
}

// having is the entries with at least n of words, best first.
func (f *Finder) having(words []string, n int, like func(word, typed string) bool) []int {
	type found struct{ at, cost int }
	var out []found
	for i, e := range f.entries {
		has, cost := 0, 0
		for _, w := range words {
			if c := e.cost(w, like); c >= 0 {
				has, cost = has+1, cost+c
			}
		}
		if has >= n {
			out = append(out, found{i, cost})
		}
	}
	slices.SortStableFunc(out, func(a, b found) int {
		if c := cmp.Compare(a.cost, b.cost); c != 0 || f.last[a.at] == f.last[b.at] {
			return c
		}
		if f.last[a.at] {
			return 1
		}
		return -1
	})
	var at []int
	for _, o := range out {
		at = append(at, o.at)
	}
	return at
}

// cost is how far down e's words the best one like typed is, a whole word
// (or more than one of it) before the start of one, or -1 for none.
func (e findWords) cost(typed string, like func(word, typed string) bool) int {
	for field, words := range e {
		if slices.Contains(words, typed) || slices.Contains(words, typed+"s") {
			return 2 * field
		}
		if slices.ContainsFunc(words, func(w string) bool { return like(w, typed) }) {
			return 2*field + 1
		}
	}
	return -1
}

func startsWith(word, typed string) bool { return strings.HasPrefix(word, typed) }

// slip reports whether typed is word, or its start, with a letter or two wrong.
func slip(word, typed string) bool {
	n := len([]rune(typed))
	if n < 4 {
		return false
	}
	most := 1
	if n > 7 {
		most = 2
	}
	r := []rune(word)
	return distance(word, typed) <= most || len(r) > n && distance(string(r[:n]), typed) <= most
}

// findSplit is text's words as they're compared: lower case, in one spelling.
func findSplit(text string) []string {
	text = strings.NewReplacer("'", "", "’", "").Replace(strings.ToLower(text))
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range words {
		words[i] = oneSpelling(w)
	}
	return words
}

// spellings are the UK's and the US's, and the one both become. Each works on
// the start of a word, as it's being typed.
var spellings = strings.NewReplacer("colou", "colo", "behaviou", "behavio", "favou", "favo", "grey", "gray", "centre", "center", "dialogue", "dialog")

func oneSpelling(w string) string {
	w = spellings.Replace(w)
	for _, end := range []string{"ise", "ised", "ises", "iser", "ising", "isation"} {
		if stem, ok := strings.CutSuffix(w, end); ok && len(stem) > 3 {
			return stem + "iz" + end[2:]
		}
	}
	return w
}

// apart is a setting's name in the file as words: "sleep After Hours".
func apart(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.IsUpper(r) {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}
