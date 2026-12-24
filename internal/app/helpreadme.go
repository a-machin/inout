package app

import (
	"regexp"
	"strings"

	"github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
)

// readme is the README as help shows it, with the keys that are set.
func (m *Model) readme() string {
	// Another plugin's key isn't one the README is about, whatever it is.
	var own []keys.PluginKey
	for _, k := range m.pluginKeys {
		if c, ok := m.pluginCommand(k.Command); ok && (c.Builtin || c.Plugin == "decisions") {
			own = append(own, k)
		}
	}
	was := keys.Setup{Settings: settings.Shipped(), Plugins: own, Commands: m.keymapCommands()}
	return readmeWithKeys(inout.Readme, was.Keymap(), m.keymap, func(a keys.Action) string {
		if c, ok := m.pluginCommand(string(a)); ok {
			return c.Title
		}
		return a.Label()
	})
}

// readmeWithKeys is the README md with the keys that are set, now, in place of
// the default ones it's written with, was: `ctrl+t`, the prefix then `f`,
// `ctrl+b` `f`, or several that share their ctrl and shift (`ctrl+shift+h` /
// `j`). An action with no key any more is named, with where to find it. A key
// that's still the default is left as it's written, and so is a block of code.
// label is what the palette calls an action.
func readmeWithKeys(md string, was, now keys.Keymap, label func(keys.Action) string) string {
	prefix := "`" + regexp.QuoteMeta(was.Prefix()) + "`"
	named := regexp.MustCompile("(?:[Tt]he prefix then |" + prefix + "(?: then)? )`([^`]+)`" +
		"|`((?:ctrl|alt|cmd|shift)\\+[^`]+)`((?: / `[^`+]{1,2}`)*)")
	lines := strings.Split(md, "\n")
	fenced := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if fenced {
			continue
		}
		table := strings.HasPrefix(line, "|")
		changed := false
		var put []string
		swapped := named.ReplaceAllStringFunc(line, func(text string) string {
			m := named.FindStringSubmatch(text)
			if table { // where a | in a cell is written \|
				for i := range m {
					m[i] = strings.ReplaceAll(m[i], `\|`, "|")
				}
			}
			out, other := keysNamed(m, was, now, label)
			if out == "" {
				return text
			}
			if table {
				out = strings.ReplaceAll(out, "|", `\|`)
			}
			changed = changed || other
			put = append(put, out)
			return out
		})
		if !changed {
			continue
		}
		// Two ways to press it may be one now: "X (or X)".
		for _, k := range put {
			for _, or := range []string{" (or " + k + ")", ", or take " + k, ", or " + k, " or " + k, " (" + k + ")"} {
				swapped = strings.ReplaceAll(swapped, k+or, k)
			}
			swapped = strings.ReplaceAll(swapped, k+" (or "+k+", or ", k+" (or ")
		}
		lines[i] = swapped
	}
	return strings.Join(lines, "\n")
}

// keysNamed is what readmeWithKeys puts for one match of its pattern: a key
// after the prefix, or a direct key and the letters that share its ctrl and
// shift. changed is whether that's another key than the README's. "" is for
// one that isn't an action's.
func keysNamed(m []string, was, now keys.Keymap, label func(keys.Action) string) (out string, changed bool) {
	if after := m[1]; after != "" {
		a, ok := was.AfterPrefix(after)
		if !ok || a == keys.SendToTab {
			if was.Prefix() == now.Prefix() || strings.Contains(m[0], "he prefix then ") {
				return "", false
			}
			return codeKey(now.Prefix() + " " + after), true
		}
		if does, _ := now.AfterPrefix(after); does == a && was.Prefix() == now.Prefix() {
			return codeKey(now.Prefix() + " " + after), false
		}
		return keyOrLabel(prefixKey(now, a), a, now, label), true
	}
	first := m[2]
	if keys.CanonKey(first) == was.Prefix() {
		switch now.Prefix() {
		case was.Prefix():
			return "", false
		case "":
			return "the prefix", true
		}
		return codeKey(now.Prefix()) + m[3], true
	}
	all := []string{first}
	mods := first[:strings.LastIndex(first, "+")+1]
	for _, more := range strings.Split(m[3], " / ")[1:] {
		all = append(all, mods+strings.Trim(more, "`"))
	}
	for i, k := range all {
		a, ok := was.Direct(k)
		if !ok {
			return "", false // a key of a list's or a box's own
		}
		if does, _ := now.Direct(k); does == a {
			all[i] = "`" + k + "`"
			continue
		}
		changed = true
		all[i] = keyOrLabel(now.DirectKey(a), a, now, label)
	}
	return strings.Join(all, " / "), changed
}

// keyOrLabel is k, or a's other key when it has none of that kind, or for one
// with no key at all where to find it.
func keyOrLabel(k string, a keys.Action, now keys.Keymap, label func(keys.Action) string) string {
	if k == "" {
		k = now.KeyFor(a)
	}
	if k == "" {
		return `"` + label(a) + `" in the palette`
	}
	return codeKey(k)
}

// backtick stands for the key ` between two of the README's own.
const backtick = "\x01"

// codeKey is key k as the README writes one.
func codeKey(k string) string {
	return "`" + strings.ReplaceAll(cmdNames(k), "`", backtick) + "`"
}

// prefixKey is a's key after the prefix, a plugin command's too.
func prefixKey(km keys.Keymap, a keys.Action) string {
	if !km.IsPlugin(a) {
		return km.PrefixKeyFor(a)
	}
	for _, k := range km.PluginKeys(a) {
		if strings.HasPrefix(k, km.Prefix()+" ") {
			return k
		}
	}
	return ""
}
