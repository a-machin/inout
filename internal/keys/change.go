package keys

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file says what changing a key would do before it's changed, for the
// keys editor. It makes the change on a copy of the settings and asks the
// keymap the window would make from it, so it can't disagree with a hand edit
// of the file.

// Kind is which of an action's two keys is meant.
type Kind int

const (
	DirectKey Kind = iota // works by itself, at any time
	AfterKey              // pressed after the prefix
)

// Why a key can't be had.
const (
	WhyPrefix     = "it's the prefix"
	WhyLetsGo     = "it lets go of the prefix"
	WhyPalette    = "the palette always keeps it"
	WhyTyping     = "it's ordinary typing, which would no longer reach your sessions"
	WhyStops      = "it's what stops a running program, which would no longer reach your sessions"
	WhyNoModifier = "the prefix needs ctrl or alt in it"
	WhyYours      = "you gave it to something else"
	WhyUnknown    = "it isn't a key InOut knows"
)

// neverDirect is why nothing should have k as its direct key, "" when it's
// fine. A function key types nothing, so it needs no ctrl, alt or cmd.
func neverDirect(k string) string {
	if k == "" {
		return ""
	}
	if k == "ctrl+c" {
		return WhyStops
	}
	parts := strings.Split(k, "+")
	for _, mod := range parts[:len(parts)-1] {
		if mod != "shift" && mod != "" {
			return ""
		}
	}
	if last := parts[len(parts)-1]; len(last) > 1 && last[0] == 'f' {
		return ""
	}
	return WhyTyping
}

// neverAfter is why a can't have k after the prefix, whoever has it now.
func (km Keymap) neverAfter(a Action, k string) string {
	switch {
	case k == km.prefix:
		return WhyPrefix
	case k == "esc":
		return WhyLetsGo
	case k == paletteKey && a != Palette:
		return WhyPalette
	}
	return ""
}

// Setup is what the keymap is made from.
type Setup struct {
	Settings settings.Settings
	Plugins  []PluginKey // nil until the plugins are known
	Commands []PluginCommand
	Written  []string // the names in the file whose entries can't be read
}

// Keymap is the keymap the window makes from u.
func (u Setup) Keymap() Keymap {
	km := Resolve(u.Settings)
	km.quiet = true
	return km.WithPlugins(u.Plugins, u.Commands...)
}

// Edit is one entry of the keys setting to write, or to take out when Gone.
type Edit struct {
	Name, Text string
	Gone       bool
}

// Loss is a key an action has now and wouldn't have. Keys are as the keys
// setting writes them: "ctrl+t", "prefix t".
type Loss struct {
	Action Action
	Key    string
	Left   []string // the keys it would still have
}

// Way is one way to make a change: what to write, and what it does.
type Way struct {
	Edits  []Edit
	Keymap Keymap   // as it would be
	Loses  []Loss   // what other actions lose
	Drops  []string // the action's own keys that go as well as the one replaced
}

// Trial is what giving an action a key would do.
type Trial struct {
	Action Action
	Kind   Kind
	Key    string // "" for none
	Same   bool   // it's how things are already
	Why    string // why it can't be, "" when it can
	Holder Action // what has the key now, "" when it's free
	Use    *Way   // take it, from Holder if it has one
	Swap   *Way   // Holder gets the key this gives up; nil when that's no use
	// Leave, for Default, puts back what can be and leaves Holder its key.
	Leave *Way
}

// Try is what giving a the key k would do. An empty k leaves it without a key
// of that kind.
func (u Setup) Try(a Action, kind Kind, k string) Trial {
	km := u.Keymap()
	t := Trial{Action: a, Kind: kind, Key: CanonKey(k)}
	if k != "" {
		own, err := keyname.ParseOwn(entryOf(kind, t.Key).String())
		if err != nil {
			t.Why = WhyUnknown
			return t
		}
		if t.Key = own.Direct; kind == AfterKey {
			t.Key = own.After
		}
		if t.Why = km.never(a, kind, t.Key); t.Why != "" {
			return t
		}
	}
	had := km.keysOf(a, kind)
	if t.Key == "" && a == Palette { // the one it always keeps can't go
		had = slices.DeleteFunc(had, func(k string) bool { return kind == AfterKey && k == paletteKey })
	}
	if t.Same = t.Key == "" && len(had) == 0 || t.Key != "" && km.has(a, kind, t.Key); t.Same {
		if len(u.unread(a)) > 0 { // only the entry that can't be read is put right
			t.Same, t.Use = false, u.way(km, u, a, "")
		}
		return t
	}
	base := u
	if kind == DirectKey && t.Key != "" {
		base = u.unblocked(km, a, t.Key)
	}
	then := base.with(a, kind, t.Key)
	var holders []Action
	if t.Key != "" {
		holders = u.holders(km, a, kind, t.Key)
		for _, h := range holders {
			t.Holder = cmp.Or(t.Holder, h)
			got := then.Keymap()
			if !got.has(a, kind, t.Key) || then.gives(h, kind, t.Key) || len(others(got.keysOf(h, kind), t.Key)) < len(got.keysOf(h, kind)) {
				then = then.without(km, h, kind, t.Key)
			}
		}
		then = then.onlyFor(km, a, kind, t.Key).free(a, kind, t.Key)
	}
	then = then.settle(km, a).trim(u.wanting(a, kind, t.Key)...)
	if got := then.Keymap(); t.Key != "" && !got.has(a, kind, t.Key) {
		// Only a plugin's command gets here: InOut's own actions take any key.
		if t.Why = got.noAfter(t.Key); kind == DirectKey || t.Why == "" {
			t.Why = "something else has it"
		}
		return t
	}
	replaced := ""
	if len(had) > 0 {
		replaced = entryOf(kind, had[0]).String()
	}
	t.Use = u.way(km, then, a, replaced)
	if len(holders) != 1 || len(others(km.keysOf(t.Holder, kind), t.Key)) > 0 {
		return t
	}
	for _, give := range had {
		// A press with several names can't be given whole, as an entry has one.
		if km.never(t.Holder, kind, give) != "" || kind == DirectKey && (km.names(a, give) > 1 || press(give) == press(t.Key)) {
			continue
		}
		swapped := base.with(a, kind, t.Key).with(t.Holder, kind, give)
		swapped = swapped.onlyFor(km, a, kind, t.Key).onlyFor(km, t.Holder, kind, give).free(a, kind, t.Key).settle(km, a, t.Holder)
		swapped = swapped.trim(append(u.wanting(a, kind, t.Key), u.wanting(t.Holder, kind, give)...)...)
		if got := swapped.Keymap(); got.has(a, kind, t.Key) && got.has(t.Holder, kind, give) {
			t.Swap = u.way(km, swapped, a, entryOf(kind, give).String())
		}
		break
	}
	return t
}

// Default is what putting a back to the keys it comes with would do. Holder is
// what has one of them now: Use takes it back.
func (u Setup) Default(a Action) Trial {
	km, t := u.Keymap(), Trial{Action: a}
	plain := u
	plain.Settings.Keys = nil
	usual := plain.Keymap()
	back := u.set(a, keyname.Own{})
	leave, got := back, back.Keymap()
	var wanted []Action
	for _, kind := range []Kind{DirectKey, AfterKey} {
		keys := usual.keysOf(a, kind)
		if kind == DirectKey {
			keys = usual.DirectKeysOf(a) // by every name
		}
		for _, k := range keys {
			if km.has(a, kind, k) {
				if !got.has(a, kind, k) { // only its own entry kept it from another's
					wanted = append(wanted, back.wanting(a, kind, k)...)
					back = back.onlyFor(km, a, kind, k)
				}
				continue
			}
			if kind == DirectKey {
				back = back.unblocked(km, a, k)
			}
			holders := append(u.holders(km, a, kind, k), back.holders(got, a, kind, k)...)
			for _, h := range holders {
				if back.gives(h, kind, k) || !got.has(a, kind, k) {
					back = back.without(km, h, kind, k)
				}
			}
			wanted = append(wanted, back.wanting(a, kind, k)...)
			back = back.onlyFor(km, a, kind, k)
			if now := back.Keymap(); kind == AfterKey && !now.has(a, kind, k) && now.direct[k] != "" {
				// A plugin's: after the prefix it goes to the tab, as that has it.
				holders = append(holders, now.direct[k])
				back = back.without(now, now.direct[k], DirectKey, k)
				wanted = append(wanted, back.wanting(a, DirectKey, k)...)
				back = back.onlyFor(km, a, DirectKey, k) // or the next in line has it
			}
			if len(holders) == 0 {
				continue
			}
			t.Holder = cmp.Or(t.Holder, holders[0])
			if now := leave.Keymap(); now.has(a, kind, k) { // it would take k from them
				leave = leave.without(now, a, kind, k)
			}
		}
	}
	back = back.settle(km, a).trim(wanted...)
	if t.Same = t.Holder == "" && maps.Equal(back.Settings.Keys, u.Settings.Keys) && len(u.unread(a)) == 0; t.Same {
		return t
	}
	t.Use = u.way(km, back, a, "")
	if t.Holder != "" {
		if t.Leave = u.way(km, leave.settle(km, a), a, ""); len(u.unread(a)) == 0 && maps.Equal(t.Leave.Keymap.bindings(), km.bindings()) {
			t.Leave = nil
		}
	}
	return t
}

// PrefixTrial is what changing the prefix would do.
type PrefixTrial struct {
	Key    string
	Same   bool
	Why    string // why it can't be, "" when it can
	Holder Action // with WhyYours, what you gave it to
	Loses  []Loss // the actions that have it as a direct key
	Keymap Keymap
}

// TryPrefix is what making k the prefix would do. cmd alone won't do: many
// terminals keep those keys, and with the prefix gone so is prefix : for the
// palette, which is the way back from any other change.
func (u Setup) TryPrefix(k string) PrefixTrial {
	km := u.Keymap()
	t := PrefixTrial{Key: CanonKey(k)}
	if t.Same = t.Key == km.prefix; t.Same {
		return t
	}
	switch {
	case !ValidName(k):
		t.Why = WhyUnknown
	case neverDirect(t.Key) != "":
		t.Why = neverDirect(t.Key)
	case !strings.Contains(t.Key, "ctrl+") && !strings.Contains(t.Key, "alt+"):
		t.Why = WhyNoModifier
	}
	if t.Why != "" {
		return t
	}
	own := renamed(u.Settings.Keys)
	for _, name := range slices.Sorted(maps.Keys(own)) {
		if o := ownKey(own[name]); o.Direct != "" && press(o.Direct) == press(t.Key) || o.After == t.Key {
			t.Why, t.Holder = WhyYours, Action(name)
			return t
		}
	}
	then := u
	then.Settings.Prefix = t.Key
	t.Keymap = then.Keymap()
	t.Loses = km.losses(t.Keymap, "", "")
	h := km.holder(DirectKey, t.Key)
	if h != "" && !slices.ContainsFunc(t.Loses, func(l Loss) bool { return l.Action == h }) {
		// It still has the press by another name, which this terminal doesn't send.
		l := Loss{Action: h, Key: t.Key, Left: others(t.Keymap.keysOf(h, DirectKey), t.Key)}
		for _, k := range t.Keymap.keysOf(h, AfterKey) {
			l.Left = append(l.Left, "prefix "+k)
		}
		t.Loses = append(t.Loses, l)
	}
	return t
}

// never is why a can't have k, whoever has it now.
func (km Keymap) never(a Action, kind Kind, k string) string {
	if kind == AfterKey {
		return km.neverAfter(a, k)
	}
	if press(k) == press(km.prefix) {
		return WhyPrefix
	}
	return neverDirect(k)
}

// entryOf is an entry with only the one key.
func entryOf(kind Kind, k string) keyname.Own {
	if kind == AfterKey {
		return keyname.Own{After: k, HasAfter: true}
	}
	return keyname.Own{Direct: k, HasDirect: true}
}

// entry is what the settings say of a, under an old name too.
func (u Setup) entry(a Action) keyname.Own {
	text, ok := renamed(u.Settings.Keys)[string(a)]
	if !ok || BarKey(text) && !slices.Contains(All(), a) { // it does nothing for a plugin's command
		return keyname.Own{}
	}
	return ownKey(text)
}

// gives reports whether the settings give a the key k.
func (u Setup) gives(a Action, kind Kind, k string) bool {
	o := u.entry(a)
	if kind == AfterKey {
		return o.After == k
	}
	return o.Direct != "" && press(o.Direct) == press(k)
}

// holders is what has k besides a, under any name of the press, the exact one
// first, and then commands of plugins that aren't here that the file gives it.
func (u Setup) holders(km Keymap, a Action, kind Kind, k string) []Action {
	var out []Action
	add := func(h Action) {
		if h != "" && h != a && h != SendToTab && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	add(km.holder(kind, k))
	if kind == DirectKey {
		for _, name := range km.DirectKeys() {
			if press(name) == press(k) {
				add(km.direct[name])
			}
		}
	}
	return append(out, u.absent(km, a, kind, k)...)
}

// absent is the commands of plugins that aren't here that the file gives k.
func (u Setup) absent(km Keymap, a Action, kind Kind, k string) []Action {
	var out []Action
	for _, name := range slices.Sorted(maps.Keys(u.Settings.Keys)) {
		n := Action(name)
		if strings.Contains(name, ".") && oldNames[name] == "" && n != a && !slices.Contains(km.actions(), n) && u.gives(n, kind, k) {
			out = append(out, n)
		}
	}
	return out
}

// wanting is every other action the file gives k, whether or not it got it.
func (u Setup) wanting(a Action, kind Kind, k string) []Action {
	var out []Action
	for _, name := range slices.Sorted(maps.Keys(u.Settings.Keys)) {
		n := cmp.Or(oldNames[name], Action(name))
		if k != "" && n != a && !slices.Contains(out, n) && u.gives(n, kind, k) {
			out = append(out, n)
		}
	}
	return out
}

// onlyFor is u with k taken from every action but a that the file gives it to.
// One that never got it would take it, or be said not to have it, once what
// has it now lets go.
func (u Setup) onlyFor(km Keymap, a Action, kind Kind, k string) Setup {
	for _, h := range u.wanting(a, kind, k) {
		u = u.without(km, h, kind, k)
	}
	return u
}

// unblocked is u without k after the prefix for commands of plugins that aren't
// here: with k a's direct key, it goes to the tab there.
func (u Setup) unblocked(km Keymap, a Action, k string) Setup {
	for _, h := range u.absent(km, a, AfterKey, k) {
		u = u.with(h, AfterKey, "")
	}
	return u
}

// unread is the names a has in the file whose entries can't be read.
func (u Setup) unread(a Action) []string {
	return slices.DeleteFunc(slices.Clone(u.Written), func(name string) bool { return name != string(a) && oldNames[name] != a })
}

// set is u with a's entry as o, or without one when o has nothing.
func (u Setup) set(a Action, o keyname.Own) Setup {
	own := map[string]string{}
	for name, text := range u.Settings.Keys {
		if name != string(a) && oldNames[name] != a {
			own[name] = text
		}
	}
	if o.HasDirect || o.HasAfter {
		own[string(a)] = o.String()
	}
	u.Settings.Keys = own
	return u
}

// with is u with k as a's key of that kind, the other kind as it was.
func (u Setup) with(a Action, kind Kind, k string) Setup {
	o := u.entry(a)
	if kind == AfterKey {
		o.After, o.HasAfter = k, true
	} else {
		o.Direct, o.HasDirect = k, true
	}
	return u.set(a, o)
}

// without is u with k taken from a, which keeps another it has of that kind.
func (u Setup) without(km Keymap, a Action, kind Kind, k string) Setup {
	return u.with(a, kind, cmp.Or(append(others(km.keysOf(a, kind), k), "")...))
}

// free is u with k off the action that has it by default, for a plugin's
// command a, which can't take one from InOut: with zoom moved off ctrl+t,
// that's a new tab's again.
func (u Setup) free(a Action, kind Kind, k string) Setup {
	now := u.Keymap()
	if holder := now.holder(kind, k); holder != "" && holder != a {
		return u.without(now, holder, kind, k)
	}
	return u
}

// settle is u with nothing in it that no longer holds: an entry of another
// action for a key it has just lost, all but one of those for a key that's let
// go, and what the entries of changed say that is so without them. The file
// then has only what differs.
func (u Setup) settle(was Keymap, changed ...Action) Setup {
	meant := slices.Clone(changed)
	for _, l := range was.losses(u.Keymap(), "", "") {
		if slices.Contains(changed, l.Action) {
			continue
		}
		kind, k := DirectKey, l.Key
		if after, ok := strings.CutPrefix(k, "prefix "); ok {
			kind, k = AfterKey, after
		}
		if u.gives(l.Action, kind, k) {
			u = u.without(was, l.Action, kind, k)
		}
		changed = append(changed, l.Action)
	}
	now := u.Keymap()
	for _, a := range meant {
		for _, kind := range []Kind{DirectKey, AfterKey} {
			for _, k := range was.keysOf(a, kind) {
				if len(others(now.keysOf(a, kind), k)) < len(now.keysOf(a, kind)) {
					continue // it still has it
				}
				gets := now.holder(kind, k)
				for _, h := range u.wanting(a, kind, k) {
					if gets != "" && h != gets && !slices.Contains(meant, h) && slices.Contains(was.actions(), h) {
						u, changed = u.without(u.Keymap(), h, kind, k), append(changed, h) // was could give back a key just taken
					}
				}
			}
		}
	}
	return u.trim(changed...)
}

// trim is u without what the entries of changed say that is so without them.
func (u Setup) trim(changed ...Action) Setup {
	km := u.Keymap()
	now, here := km.bindings(), km.actions()
	for _, a := range changed {
		if !slices.Contains(here, a) && !slices.ContainsFunc(u.Commands, func(c PluginCommand) bool { return Action(c.ID) == a }) {
			continue // a plugin's that isn't here has its keys only in the file
		}
		for _, kind := range []Kind{DirectKey, AfterKey} {
			o := u.entry(a)
			if kind == DirectKey {
				o.Direct, o.HasDirect = "", false
			} else {
				o.After, o.HasAfter = "", false
			}
			if less := u.set(a, o); maps.Equal(less.Keymap().bindings(), now) {
				u = less
			}
		}
	}
	return u
}

// way is going from u, whose keymap is km, to then, which is a change to a
// that replaces one of its keys, or "" for none.
func (u Setup) way(km Keymap, then Setup, a Action, replaced string) *Way {
	w := &Way{Keymap: then.Keymap()}
	was, now := u.Settings.Keys, then.Settings.Keys
	names := slices.Concat(slices.Collect(maps.Keys(was)), slices.Collect(maps.Keys(now)), u.unread(a))
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		before, had := was[name]
		after, has := now[name]
		if had == has && before == after && !slices.Contains(u.unread(a), name) {
			continue
		}
		w.Edits = append(w.Edits, Edit{Name: name, Text: after, Gone: !has})
	}
	w.Loses = km.losses(w.Keymap, a, "")
	for _, e := range w.Edits { // a plugin's that isn't here has its keys only in the file
		n := Action(e.Name)
		if n == a || !strings.Contains(e.Name, ".") || oldNames[e.Name] != "" || slices.Contains(km.actions(), n) {
			continue
		}
		o, left := u.entry(n), then.entry(n)
		var keep []string
		if left.Direct != "" {
			keep = append(keep, left.Direct)
		}
		if left.After != "" {
			keep = append(keep, "prefix "+left.After)
		}
		if o.Direct != left.Direct {
			w.Loses = append(w.Loses, Loss{Action: n, Key: o.Direct, Left: keep})
		}
		if o.After != left.After {
			w.Loses = append(w.Loses, Loss{Action: n, Key: "prefix " + o.After, Left: keep})
		}
	}
	for _, l := range km.losses(w.Keymap, "", a) {
		if l.Key != replaced {
			w.Drops = append(w.Drops, l.Key)
		}
	}
	return w
}

// losses is the keys that actions have in km and not in then, leaving out
// those of the action but, or with only given, just that action's.
func (km Keymap) losses(then Keymap, but, only Action) []Loss {
	var out []Loss
	for _, a := range km.actions() {
		if a == but || only != "" && a != only {
			continue
		}
		for _, kind := range []Kind{DirectKey, AfterKey} {
			for _, k := range km.keysOf(a, kind) {
				if len(then.keysOf(a, kind)) > len(others(then.keysOf(a, kind), k)) {
					continue
				}
				l := Loss{Action: a, Key: entryOf(kind, k).String(), Left: then.keysOf(a, DirectKey)}
				for _, left := range then.keysOf(a, AfterKey) {
					l.Left = append(l.Left, "prefix "+left)
				}
				out = append(out, l)
			}
		}
	}
	return out
}

// actions is every action there is, InOut's and then the plugins'.
func (km Keymap) actions() []Action {
	out := All()
	for _, p := range km.plugins {
		out = append(out, p.action)
	}
	return out
}

// keysOf is a's keys of that kind that work, each press once: help's direct
// key has three names, as terminals differ.
func (km Keymap) keysOf(a Action, kind Kind) []string {
	all := km.DirectKeysOf(a)
	if kind == AfterKey {
		all = nil
		if k, ok := km.ownAfter[a]; ok {
			all = append(all, k)
		}
		for _, g := range groups {
			for _, it := range afterPrefix[g] {
				for i, does := range it.actions {
					if does == a {
						all = append(all, it.keys[i])
					}
				}
			}
		}
		for _, p := range km.menu {
			all = append(all, p.item.Keys...)
		}
		all = slices.DeleteFunc(all, func(k string) bool { return km.after[k] != a })
	}
	var out []string
	for _, k := range all {
		if len(others(out, k)) == len(out) {
			out = append(out, k)
		}
	}
	return out
}

// KeysOf is a's keys of that kind that work, each press once.
func (km Keymap) KeysOf(a Action, kind Kind) []string { return km.keysOf(a, kind) }

// others is ks without any that is the same press as k.
func others(ks []string, k string) []string {
	return slices.DeleteFunc(slices.Clone(ks), func(o string) bool { return press(o) == press(k) })
}

// names is how many names of the press k are a's.
func (km Keymap) names(a Action, k string) int {
	all := km.DirectKeysOf(a)
	return len(all) - len(others(all, k))
}

// has reports whether k does a.
func (km Keymap) has(a Action, kind Kind, k string) bool {
	if kind == AfterKey {
		return km.after[k] == a
	}
	return km.direct[k] == a
}

// holder is the action that has k, under any name of the same press.
func (km Keymap) holder(kind Kind, k string) Action {
	if kind == AfterKey {
		return km.after[k]
	}
	if a, ok := km.direct[k]; ok {
		return a
	}
	for _, name := range km.DirectKeys() {
		if press(name) == press(k) {
			return km.direct[name]
		}
	}
	return ""
}

// Holder is the action that has k, under any name of the same press, "" for
// none.
func (km Keymap) Holder(kind Kind, k string) Action { return km.holder(kind, CanonKey(k)) }

// bindings is who has each press.
func (km Keymap) bindings() map[[2]string]bool {
	out := map[[2]string]bool{}
	for k, a := range km.direct {
		out[[2]string{press(k), string(a)}] = true
	}
	for k, a := range km.after {
		out[[2]string{"prefix " + k, string(a)}] = true
	}
	return out
}

// shifted is the character shift makes of one on the keys InOut has by
// default. Terminals name such a press by either, with or without the shift.
var shifted = map[string]string{`\`: "|", "/": "?", ",": "<"}

// press is one name for a direct key that terminals name differently.
func press(k string) string {
	i := strings.LastIndex(k, "shift+")
	if i < 0 {
		return k
	}
	mods, last := k[:i], k[i+len("shift+"):]
	if s, ok := shifted[last]; ok {
		return mods + s
	}
	for _, s := range shifted {
		if s == last {
			return mods + s
		}
	}
	return k
}
