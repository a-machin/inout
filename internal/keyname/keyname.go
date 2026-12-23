// Package keyname is how keys are named, such as "ctrl+shift+n". It knows
// nothing of what they do, so the settings can check a key without knowing
// InOut's actions.
package keyname

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var modifiers = []string{"ctrl", "alt", "shift", "meta", "hyper", "super"}

// cutModifier is k's first modifier, with cmd read as super, and what comes
// after it. ok is false when k starts with none.
func cutModifier(k string) (mod, rest string, ok bool) {
	mod, rest, found := strings.Cut(k, "+")
	if mod == "cmd" {
		mod = "super"
	}
	if !found || rest == "" || !slices.Contains(modifiers, mod) {
		return "", k, false
	}
	return mod, rest, true
}

// Canon is k as a key press is named: its modifiers in the decoder's order
// (ctrl, alt, shift, meta, hyper, super), cmd read as super. Settings and
// manifests may have them in any order.
func Canon(k string) string {
	has := map[string]bool{}
	for {
		mod, rest, ok := cutModifier(k)
		if !ok {
			break
		}
		has[mod], k = true, rest
	}
	out := ""
	for _, mod := range modifiers {
		if has[mod] {
			out += mod + "+"
		}
	}
	return out + k
}

var namedKeys = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range []string{"tab", "enter", "esc", "space", "backspace", "delete", "insert", "up", "down", "left", "right", "home", "end", "pgup", "pgdown"} {
		m[n] = true
	}
	for i := 1; i <= 63; i++ {
		m["f"+strconv.Itoa(i)] = true
	}
	return m
}()

// Valid reports whether k is a key name the keys setting accepts: any
// modifiers (ctrl, alt, shift, super or cmd, meta, hyper, each once, in any
// order) joined with "+",
// then one printable character or a named key such as "tab" or "f12".
func Valid(k string) bool {
	seen := map[string]bool{}
	for {
		mod, rest, ok := cutModifier(k)
		if !ok {
			break
		}
		if seen[mod] {
			return false
		}
		seen[mod] = true
		k = rest
	}
	if namedKeys[k] {
		return true
	}
	r, size := utf8.DecodeRuneInString(k)
	return k != "" && size == len(k) && r != utf8.RuneError && unicode.IsPrint(r) && r != ' '
}
