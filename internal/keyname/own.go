package keyname

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Own is an entry of the keys setting: a direct key, a key after the prefix,
// or both. One that isn't named (HasDirect, HasAfter) stays as it was.
type Own struct {
	Direct    string // "" with HasDirect is none
	After     string // "" with HasAfter is none
	HasDirect bool
	HasAfter  bool
}

// None stands where a key would, for none: "none prefix F", "prefix none".
const None = "none"

// String is o as the keys setting writes it.
func (o Own) String() string {
	direct, after := o.Direct, ""
	if o.HasAfter {
		after = "prefix " + cmp.Or(o.After, None)
		if o.HasDirect {
			direct = cmp.Or(o.Direct, None)
		}
	}
	return strings.TrimSpace(direct + " " + after)
}

// ParseOwn reads an entry of the keys setting: "ctrl+n", "prefix F" or
// "ctrl+n prefix F", and "" for no direct key. None in place of either key is
// no key of that kind.
func ParseOwn(text string) (Own, error) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return Own{HasDirect: true}, nil
	}
	var o Own
	for i := 0; i < len(words); i++ {
		w := words[i]
		if w == "prefix" {
			if i++; i == len(words) {
				return Own{}, errors.New(`needs a key after "prefix", such as "prefix F"`)
			}
			if o.HasAfter {
				return Own{}, errors.New("can only have one key after the prefix")
			}
			if words[i] == None {
				o.HasAfter = true
				continue
			}
			if !Valid(words[i]) {
				return Own{}, notAKey(text, words[i])
			}
			// Which character shift makes of it is up to the keyboard.
			if c, ok := strings.CutPrefix(Canon(words[i]), "shift+"); ok && utf8.RuneCountInString(c) == 1 && typed("shift+"+c) == "shift+"+c {
				return Own{}, fmt.Errorf("can't be %q after the prefix: write the character it types, such as ! for shift+1", words[i])
			}
			o.After, o.HasAfter = typed(Canon(words[i])), true
			continue
		}
		if o.HasDirect {
			return Own{}, errors.New("can only have one direct key")
		}
		if w == None {
			o.HasDirect = true
			continue
		}
		if !Valid(w) {
			return Own{}, notAKey(text, w)
		}
		o.Direct, o.HasDirect = Canon(w), true
	}
	return o, nil
}

// Nearly reports whether an entry of the keys setting is a shortcut or a slip
// in one, such as "ctlr+g". Anything else could be a password pasted in the
// wrong place, so it isn't quoted in a message or kept in the list of changes.
func Nearly(text string) bool {
	text = strings.TrimPrefix(text, "bar ") // from the tab bar InOut used to have
	return !slices.ContainsFunc(strings.Fields(text), func(w string) bool {
		if w == None || w == "prefix" || Valid(w) {
			return false
		}
		parts := strings.Split(w, "+")
		last := parts[len(parts)-1]
		return len(parts) < 2 || !namedKeys[last] && utf8.RuneCountInString(last) != 1 ||
			slices.ContainsFunc(parts[:len(parts)-1], func(p string) bool { return !nearModifier(strings.ToLower(p)) })
	})
}

// nearModifier reports whether p is a modifier, as some write it too, or one
// with a letter wrong, missing, added or out of order.
func nearModifier(p string) bool {
	sorted := func(s string) string {
		b := []byte(s)
		slices.Sort(b)
		return string(b)
	}
	return slices.ContainsFunc(append([]string{"cmd", "control", "option", "opt", "command"}, modifiers...), func(m string) bool {
		if p == m || sorted(p) == sorted(m) {
			return true
		}
		same := 0 // from the start
		for same < min(len(p), len(m)) && p[same] == m[same] {
			same++
		}
		wrong, missing, added := false, false, false
		if same < len(p) && same < len(m) {
			wrong = p[same+1:] == m[same+1:]
		}
		if same < len(m) {
			missing = p[same:] == m[same+1:]
		}
		if same < len(p) {
			added = p[same+1:] == m[same:]
		}
		return wrong || missing || added
	})
}

// notAKey is what's wrong with k, a word of the entry text.
func notAKey(text, k string) error {
	if !Nearly(text) {
		return errors.New("has something that isn't a key InOut knows")
	}
	k = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, k)
	if r := []rune(k); len(r) > 40 {
		k = string(r[:40]) + "…"
	}
	return fmt.Errorf("can't be %q, which isn't a key InOut knows", k)
}

// typed is k as pressing it is named: shift+f is F.
func typed(k string) string {
	rest, ok := strings.CutPrefix(k, "shift+")
	if r, size := utf8.DecodeRuneInString(rest); ok && size == len(rest) && unicode.IsLetter(r) {
		return strings.ToUpper(rest)
	}
	return k
}
