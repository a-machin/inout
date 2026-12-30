package app

// This file is the shortcuts editor in Settings: everything InOut can do is a
// row with its keys, and a new key is set by pressing it. What a change would
// do is worked out by internal/keys, on a copy of the settings, so it's the
// same as for a hand edit of the file. keyeditorview.go has how it's drawn
// and its words. It's also the editor of the first key of shortcuts, the
// prefix, which has a row of its own.

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
)

func init() {
	placeEditors["keys"] = func(*Model, string) placeEditor { return &keyEditor{} }
	placeEditors["prefix"] = func(*Model, string) placeEditor { return &keyEditor{prefix: true} }
}

// placeEntered is an editor that starts on something as its setting is gone
// into, by k: "enter", "right", or "" for a click. EnterHints is what the bar
// says those do while the keys are in the list.
type placeEntered interface {
	Entered(m *Model, k string)
	EnterHints(m *Model) []Hint
}

// keyStep is where a key editor is.
type keyStep int

const (
	keyRow  keyStep = iota // its keys, and what can be done to them
	keyWait                // the next key pressed is the new one
	keyAsk                 // it costs something, so it asks
)

// keyEditor changes what one action's keys are, or the prefix.
type keyEditor struct {
	prefix bool // it's the prefix that it changes

	setup keys.Setup
	km    keys.Keymap
	rows  []keys.Row
	items []placeItem
	label map[keys.Action]string
	usual keys.Keymap // with nothing changed
	first string      // the prefix InOut comes with

	on    int // the row of rows
	step  keyStep
	kind  keys.Kind // which of the two keys
	at    int       // the choice the keys are on
	no    string    // why the key just pressed won't do
	other string    // that key, when it would do after the prefix
	asked func() (ask keyAsking, still bool)
	ask   keyAsking
	done  []string        // what the last change here means
	means string          // the keys it was about, as done goes once they are others
	since time.Time       // when that was
	waits int             // how many times it has waited for a key
	wrote json.RawMessage // what that change made the setting
	mine  string          // that change in the list of them, "" until it's saved
	odd   []string        // what has an entry that could be a password, by name
	lost  bool            // it isn't kept there, so it can't be undone
	none  [2]bool         // whether each of the row's two keys can be taken away
	noned keys.Action     // the row none is of, "" for not worked out
	w, h  int             // as last drawn, which is what a click was on
}

// keyAsking is what's asked before a change that costs something.
type keyAsking struct {
	title   string
	costs   []string
	choices []keyChoice
}

// keyChoice is a line that does something. Its button does less, or more.
type keyChoice struct {
	label, under string
	do           func(m *Model)
	keys         *[2]string // for one of its two keys: when it works, and the key
	none         func(m *Model)
}

func (e *keyEditor) Took(m *Model) {
	e.setup = m.keySetup()
	var written map[string]json.RawMessage
	_ = json.Unmarshal(m.asWritten("keys"), &written) // what isn't a table has no entries
	for name, raw := range written {
		// One mistyped while InOut runs has its old key until the next start.
		var text string
		_, ok := e.setup.Settings.Keys[name]
		if ok = ok && json.Unmarshal(raw, &text) == nil; ok && !keys.BarKey(text) {
			_, err := keyname.ParseOwn(text)
			ok = err == nil
		}
		if !ok {
			e.setup.Written = append(e.setup.Written, name)
		}
	}
	slices.Sort(e.setup.Written)
	was := e.row().Action
	e.km, e.rows = e.setup.Keymap(), e.setup.Rows()
	plain := e.setup
	plain.Settings.Keys, plain.Written = nil, nil
	e.usual = plain.Keymap()
	e.first, _ = m.settingsPage.usually["prefix"].(string)
	e.label, e.items = map[keys.Action]string{}, nil
	for i, r := range e.rows {
		r.Label = cleanWhole(r.Label)
		if r.About = cleanWhole(r.About); r.Group == keys.GroupUnknown {
			r.About = "Your settings.json has keys for this, but nothing that's on here does it. It may be from a plugin that isn't on, or a name that's mistyped."
		}
		e.rows[i], e.label[r.Action] = r, r.Label
		if r.Action == was {
			e.on = i
		}
		e.items = append(e.items, placeItem{
			Entry:   settings.Entry{Name: string(r.Action), Label: r.Label, About: r.About, Find: r.Find, Last: true},
			Heading: string(r.Group) + "\t" + keyColumns("ANY TIME", "AFTER "+shortKey(e.km.Prefix())),
			Value:   keyValue(r.Direct, r.After), Changed: r.Changed})
	}
	if e.on >= len(e.rows) || !e.prefix && e.row().Action != was {
		e.on, e.step = 0, keyRow
	}
	if e.done != nil && e.means != e.keysNow() {
		e.done = nil // it's been undone, or changed somewhere else
	}
	e.odd, e.noned = nil, ""
	for _, name := range slices.Sorted(maps.Keys(written)) {
		one, err := json.Marshal(map[string]json.RawMessage{name: written[name]})
		if err != nil || !settingslog.Keeps(settings.Move{Name: "keys", To: one}, nil) {
			label := e.label[keys.ActionOf(name)]
			if one, _ = json.Marshal(map[string]string{name: ""}); label == "" || !settingslog.Keeps(settings.Move{Name: "keys", To: one}, nil) {
				label = "one entry" // its name could be the password
			}
			e.odd = append(e.odd, label)
		}
	}
	e.findMine(m)
	if e.step == keyAsk {
		// What it would do may be different now.
		if ask, still := e.asked(); still {
			e.ask, e.at = ask, min(e.at, len(ask.choices)-1)
		} else {
			e.step, e.at = keyRow, 0
		}
	}
}

// findMine finds the last change made here in the list of changes, so that its
// Undo never takes back somebody else's.
func (e *keyEditor) findMine(m *Model) {
	e.mine, e.lost = "", false
	if e.done == nil {
		return
	}
	name := "keys"
	if e.prefix {
		name = "prefix"
	}
	for _, c := range m.files.changes {
		if c.Name != name || c.Project != "" || c.Undone || c.Undoes != "" || len(c.With) > 0 {
			continue
		}
		if c.Hidden {
			e.lost = true
			return
		}
		if c.At.Before(e.since) {
			return // it isn't in the list, and one before it isn't it
		}
		if len(c.To) == 0 && len(e.wrote) == 0 || len(c.To) > 0 && len(e.wrote) > 0 && settings.SameValue(c.To, e.wrote) {
			e.mine = c.ID
			return
		}
	}
}

func (e *keyEditor) Items() []placeItem {
	if e.prefix {
		return nil
	}
	return e.items
}

func (e *keyEditor) Goto(_ *Model, name string) {
	e.on = max(slices.IndexFunc(e.rows, func(r keys.Row) bool { return string(r.Action) == name }), 0)
	e.toRow()
	e.done = nil
}

// row is the action it's on.
func (e *keyEditor) row() keys.Row {
	if e.on < len(e.rows) {
		return e.rows[e.on]
	}
	return keys.Row{}
}

// settable reports whether the row can be given a key.
func (e *keyEditor) settable() bool { return e.prefix || e.row().Group != keys.GroupUnknown }

func (e *keyEditor) toRow() { e.step, e.at, e.no, e.other = keyRow, 0, "", "" }

func (e *keyEditor) Entered(m *Model, k string) {
	e.toRow()
	if k == "" || !e.settable() || m.settingsPage.broken != nil {
		return
	}
	kind := keys.DirectKey
	if k == "right" && !e.prefix {
		kind = keys.AfterKey
	}
	e.wait(kind)
}

// wait has the next key be the new one.
func (e *keyEditor) wait(kind keys.Kind) {
	e.waits++
	e.step, e.kind, e.at, e.no, e.other, e.done = keyWait, kind, 0, "", "", nil
}

// waitingEditor is the shortcuts editor while it waits for a key, or nil.
func (m *Model) waitingEditor() *keyEditor {
	if m.settingsPage == nil || !m.settingsPage.inside {
		return nil
	}
	if e, ok := m.editorNow().(*keyEditor); ok && e.step == keyWait {
		return e
	}
	return nil
}

// Fills is while it asks: what the setting is has been read by then, and what
// the change costs has to be.
func (e *keyEditor) Fills() bool { return e.step == keyAsk }

func (e *keyEditor) Unsaved() string                { return "" } // a change is made at once or not at all
func (e *keyEditor) Paste(*Model, string)           {}            // only a key that's pressed is one
func (e *keyEditor) Wheel(*Model, int)              {}
func (e *keyEditor) Cursor(*Model) (int, int, bool) { return 0, 0, false }

func (e *keyEditor) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	if e.step == keyWait {
		if name == "esc" {
			e.back()
		} else {
			e.pressed(m, name)
		}
		return true, nil
	}
	choices := e.choices(m)
	e.at = max(min(e.at, len(choices)-1), 0)
	switch {
	case name == "up", name == "shift+tab", m.set.Vim && name == "k":
		e.at = max(e.at-1, 0)
	case name == "down", name == "tab", m.set.Vim && name == "j":
		e.at = max(min(e.at+1, len(choices)-1), 0)
	case name == "enter" && len(choices) > 0:
		choices[e.at].do(m)
	case (name == "backspace" || name == "delete") && len(choices) > 0 && choices[e.at].none != nil:
		choices[e.at].none(m)
	case name == "ctrl+z" && e.step == keyRow:
		e.undo(m)
	case name == "esc" && e.step == keyAsk:
		e.back()
	case k.Text != "" || name == "space":
		// Someone who thinks they're typing: no letter does anything here, nor
		// goes on to the page, where it could open the file or put this back.
	default:
		return false, nil
	}
	return true, nil
}

// back is out of waiting or being asked, to the line it was for.
func (e *keyEditor) back() {
	kind := e.kind
	if e.toRow(); !e.prefix {
		e.at = int(kind)
	}
}

func (e *keyEditor) undo(m *Model) {
	id := ""
	if e.done != nil && !m.saving() {
		if id = e.mine; id == "" && !e.lost {
			m.settingsPage.said = "That change isn't in the list of changes, so it can't be undone here."
			return
		}
	}
	if e.done != nil && e.lost || id == "" && m.settingsPage.hiddenLast() != "" { // it'd take back the one before
		m.settingsPage.said = "Your last change can't be undone, as something in it could be a password. Changed has the ones before it."
		return
	}
	if !m.saving() {
		e.done = nil
	}
	e.at = 0 // Undo's line goes, and another enter mustn't be for the one that's last then
	m.placeUndo(id)
}

// pressed is the new key being pressed.
func (e *keyEditor) pressed(m *Model, k string) {
	e.no, e.other = "", ""
	if e.prefix {
		e.tryPrefix(m, k)
		return
	}
	a, kind := e.row().Action, e.kind
	t := e.setup.Try(a, kind, k)
	switch {
	case t.Same:
		e.no = e.label[a] + " has " + keyWords(e.km, kind, t.Key) + " already."
		return
	case t.Why != "":
		e.no = e.refusal(a, kind, k, t.Why)
		if after := e.setup.Try(a, keys.AfterKey, k); t.Why == keys.WhyTyping && after.Why == "" && !after.Same {
			e.other = k
		}
		return
	}
	e.offer(m, func() (keyAsking, *keys.Way) { return e.trying(a, kind, k) })
}

// offer makes the change that work says costs nothing, and asks about one
// that does. It's worked out again when the settings change meanwhile.
func (e *keyEditor) offer(m *Model, work func() (keyAsking, *keys.Way)) {
	ask, free := work()
	if free != nil {
		e.take(m, free)
		return
	}
	if len(ask.choices) == 0 {
		return // there's nothing to change
	}
	e.ask, e.step, e.at, e.done = ask, keyAsk, 0, nil
	e.asked = func() (keyAsking, bool) {
		ask, _ := work()
		return ask, len(ask.choices) > 0
	}
}

// trying is what giving a the key k takes: what to ask, or the change to make
// when it costs nothing. With neither it's so already, or can't be.
func (e *keyEditor) trying(a keys.Action, kind keys.Kind, k string) (ask keyAsking, free *keys.Way) {
	t := e.setup.Try(a, kind, k)
	if t.Use == nil {
		return ask, nil
	}
	name, key := e.label[a], keyWords(e.km, kind, t.Key)
	lost := ""
	if kind == keys.DirectKey {
		lost = e.sessionsLose(a, t.Key, t.Use.Keymap)
	} else {
		lost = e.sessionsLoseAfter(t.Key, t.Use.Keymap)
	}
	if t.Holder == "" && len(t.Use.Loses) == 0 && len(t.Use.Drops) == 0 && !(lost != "" && (t.Key == "ctrl+d" || t.Key == "ctrl+z")) {
		return ask, t.Use
	}
	for _, d := range t.Use.Drops {
		ask.costs = append(ask.costs, lossKey(e.km, d)+" stops working for this too.")
	}
	ask.costs = append(ask.costs, e.lossWords(t.Use.Loses, t.Holder)...)
	if lost != "" {
		ask.costs = append(ask.costs, lost)
	}
	other := keyChoice{label: "Press a different key", under: "Nothing has changed yet", do: func(*Model) { e.wait(kind) }}
	leave := keyChoice{label: "Leave it as it was", under: e.stays(a, kind), do: func(*Model) { e.back() }}
	switch {
	case k == "":
		when := "any-time key"
		if kind == keys.AfterKey {
			when = "key after " + shortKey(e.km.Prefix())
		}
		ask.title = "No " + when + " for " + name
		ask.choices = []keyChoice{{label: "Take it away", do: e.taking(t.Use)}, leave}
	case t.Holder == "":
		ask.title = key + " for " + name
		if len(t.Use.Drops) > 0 && kind == keys.DirectKey {
			ask.title = key + " would be the only any-time key for this"
		}
		ask.choices = []keyChoice{{label: "Use " + key, do: e.taking(t.Use)}, other, leave}
	default:
		holder := e.name(t.Holder)
		ask.title = key + " already does " + holder
		ask.choices = []keyChoice{{label: "Use it for " + name, under: e.leftWords(t.Use.Keymap, t.Holder), do: e.taking(t.Use)}}
		if t.Swap != nil {
			gets := oneKey(gained(e.km, t.Swap.Keymap, t.Holder, kind))
			under := holder + " gets " + keyWords(e.km, kind, gets)
			under = strings.Join(append([]string{under}, e.lossWords(t.Swap.Loses, t.Holder)...), ". ")
			ask.choices = append(ask.choices, keyChoice{label: "Swap them", under: under, do: func(m *Model) { e.take(m, t.Swap, t.Holder) }})
		}
		leave.label = "Leave both as they were"
		ask.choices = append(ask.choices, other, leave)
	}
	return ask, nil
}

// putBack is what giving a the keys it comes with takes, as trying is.
func (e *keyEditor) putBack(a keys.Action) (ask keyAsking, free *keys.Way) {
	t := e.setup.Default(a)
	switch {
	case t.Use == nil:
		return ask, nil
	case t.Holder == "" && len(t.Use.Loses) == 0:
		return ask, t.Use
	}
	ask.title = "Something else has a key " + e.label[a] + " comes with"
	ask.costs = e.lossWords(t.Use.Loses, "")
	told := map[keys.Action]bool{}
	for _, l := range t.Use.Loses { // as after a swap, when it doesn't get its own back
		if told[l.Action] {
			continue
		}
		told[l.Action] = true
		for _, k := range e.usual.KeysOf(l.Action, keys.DirectKey) {
			if _, taken := t.Use.Keymap.Direct(k); !taken {
				ask.costs = append(ask.costs, e.name(l.Action)+" comes with "+shortKey(k)+". Use default on its own row brings that back.")
				break
			}
		}
	}
	ask.choices = []keyChoice{{label: "Take it back", under: e.label[a] + " gets " + e.bothKeys(e.usual, a), do: e.taking(t.Use)}}
	leave := keyChoice{label: "Leave it", under: "Nothing changes", do: func(*Model) { e.back() }}
	if t.Holder != "" {
		leave.label = "Leave it with " + e.name(t.Holder)
	}
	if t.Leave != nil {
		leave.under, leave.do = e.label[a]+" gets "+e.bothKeys(t.Leave.Keymap, a), e.taking(t.Leave)
	}
	ask.choices = append(ask.choices, leave)
	return ask, nil
}

func (e *keyEditor) taking(w *keys.Way) func(m *Model) { return func(m *Model) { e.take(m, w) } }

// take makes the change w. Only the entries it changes are different in the
// file: a mistake in another is left as it's written. Others are the actions
// that get a key as well.
func (e *keyEditor) take(m *Model, w *keys.Way, others ...keys.Action) {
	table := map[string]json.RawMessage{}
	_ = json.Unmarshal(m.asWritten("keys"), &table) // what isn't a table is replaced by one
	if table == nil {
		table = map[string]json.RawMessage{}
	}
	table = maps.Clone(table)
	for _, one := range w.Edits {
		if delete(table, one.Name); !one.Gone {
			table[one.Name], _ = json.Marshal(one.Text)
		}
	}
	var to any
	if len(table) > 0 {
		to = table
	}
	a, was := e.row().Action, e.km
	var lost []string
	for _, k := range gained(was, w.Keymap, a, keys.DirectKey) {
		if say := e.sessionsLose(a, k, w.Keymap); say != "" {
			lost = append(lost, say)
		}
	}
	for _, k := range gained(was, w.Keymap, a, keys.AfterKey) {
		if say := e.sessionsLoseAfter(k, w.Keymap); say != "" {
			lost = append(lost, say)
		}
	}
	for _, r := range e.rows { // what this lets go of can be another's
		if r.Action == a || slices.Contains(others, r.Action) {
			continue
		}
		for _, kind := range []keys.Kind{keys.DirectKey, keys.AfterKey} {
			for _, k := range gained(was, w.Keymap, r.Action, kind) {
				lost = append(lost, e.name(r.Action)+" has "+keyWords(w.Keymap, kind, k)+" now.")
			}
		}
	}
	e.changed(m, placeChange{Name: "keys", To: to, Whole: true}, func() []string {
		var out []string
		for _, one := range append([]keys.Action{a}, others...) {
			out = append(out, e.name(one)+" is now "+e.bothKeys(e.km, one)+".")
		}
		return append(out, lost...)
	})
}

// changed makes the change c, and has the row say what it means.
func (e *keyEditor) changed(m *Model, c placeChange, say func() []string) {
	e.back()
	e.since = time.Now()
	c.Refused = func(*Model) { e.done = nil } // the row then says why it wasn't saved
	if err := m.changeInPlace(c); err != nil {
		m.settingsPage.said = err.Error()
		return
	}
	e.done, e.means, e.wrote = say(), e.keysNow(), nil
	if c.To != nil {
		e.wrote, _ = json.Marshal(c.To)
	}
	e.findMine(m)
}

// keysNow is the keys of what it's on, the prefix included.
func (e *keyEditor) keysNow() string {
	return e.km.Prefix() + " " + e.bothKeys(e.km, e.row().Action)
}

// stepNow is where it is: on the row, once the keys are back in the list.
func (e *keyEditor) stepNow(m *Model) keyStep {
	if !m.settingsPage.inside {
		return keyRow
	}
	return e.step
}

// tryPrefix is a new prefix being pressed. It always asks, as it moves nearly
// every shortcut there is.
func (e *keyEditor) tryPrefix(m *Model, k string) {
	t := e.setup.TryPrefix(k)
	switch {
	case t.Same:
		e.no = "It's " + shortKey(k) + " already."
		return
	case t.Why != "" && t.Why != keys.WhyYours:
		e.no = e.refusal("", keys.DirectKey, k, t.Why)
		return
	}
	e.offer(m, func() (keyAsking, *keys.Way) { return e.tryingPrefix(k), nil })
}

func (e *keyEditor) tryingPrefix(k string) (ask keyAsking) {
	t := e.setup.TryPrefix(k)
	was, to := shortKey(e.km.Prefix()), shortKey(t.Key)
	other := keyChoice{label: "Press a different key", under: "Nothing has changed yet", do: func(*Model) { e.wait(keys.DirectKey) }}
	leave := keyChoice{label: "Leave it as " + was, do: func(*Model) { e.back() }}
	switch {
	case t.Why == keys.WhyYours:
		h := t.Holder
		ask.title = "You've given " + to + " to " + e.name(h) + ". Change that first."
		ask.choices = []keyChoice{{label: "Go to " + e.name(h), do: func(m *Model) { m.placeGoToItem("keys", string(h)) }}, other, leave}
		return ask
	case t.Same || t.Why != "":
		return ask
	}
	ask.title = to + " instead of " + was
	say := "Every shortcut that starts with " + was + " starts with " + to + " instead."
	if r := e.rowOf(keys.NewTab); len(r.After) > 0 {
		next := shortKey(r.After[0])
		say += " " + was + " then " + next + " becomes " + to + " then " + next + "."
	}
	ask.costs = append([]string{say}, e.lossWordsIn(t.Keymap, t.Loses, "")...)
	lost := e.sessionsLose("", t.Key, keys.Keymap{})
	if lost != "" {
		lost += " Pressing " + to + " twice still sends it."
	}
	if _, taken := t.Keymap.Direct(e.km.Prefix()); !taken {
		if lost == "" {
			lost = "Your sessions get " + was + " again."
		} else {
			lost += " They get " + was + " again."
		}
	}
	if lost != "" {
		ask.costs = append(ask.costs, lost)
	}
	ask.choices = []keyChoice{{label: "Use " + to, do: func(m *Model) { e.takePrefix(m, t.Key) }}, other, leave}
	return ask
}

func (e *keyEditor) takePrefix(m *Model, k string) {
	c := placeChange{Name: "prefix", To: k}
	if k == e.first {
		c.To = nil
	}
	e.changed(m, c, func() []string {
		now := shortKey(e.km.Prefix())
		return []string{"Shortcuts start with " + now + " now.", "If you get stuck: " + now + " then : opens the palette, and Settings is in it."}
	})
}

// rowOf is the row of action a.
func (e *keyEditor) rowOf(a keys.Action) keys.Row {
	if i := slices.IndexFunc(e.rows, func(r keys.Row) bool { return r.Action == a }); i >= 0 {
		return e.rows[i]
	}
	return keys.Row{}
}

// choices is the lines that do something, where it is now.
func (e *keyEditor) choices(m *Model) []keyChoice {
	switch {
	case m.settingsPage.broken != nil:
		return nil // the file has to be put right first
	case e.stepNow(m) == keyAsk:
		return e.ask.choices
	case e.stepNow(m) == keyWait:
		return nil
	}
	var out []keyChoice
	switch r := e.row(); {
	case e.prefix:
		now := shortKey(e.km.Prefix())
		out = append(out, keyChoice{label: "Now", keys: &[2]string{now, "then another key"}, do: func(*Model) { e.wait(keys.DirectKey) }})
		if e.km.Prefix() != e.first {
			out = append(out, keyChoice{label: "Use default: " + shortKey(e.first), do: func(m *Model) {
				e.offer(m, func() (keyAsking, *keys.Way) { return e.tryingPrefix(e.first), nil })
			}})
		}
	case r.Group == keys.GroupUnknown:
		out = append(out, keyChoice{label: "Take it out of settings.json", do: func(m *Model) {
			e.offer(m, func() (keyAsking, *keys.Way) { return e.putBack(r.Action) })
		}})
	default:
		for _, kind := range []keys.Kind{keys.DirectKey, keys.AfterKey} {
			has, when, how := r.Direct, "Any time", "works wherever you are"
			if kind == keys.AfterKey {
				p := shortKey(e.km.Prefix())
				has, when, how = r.After, "After "+p, p+", let go, then "+shortKey(oneKey(r.After))
			}
			c := keyChoice{label: when, keys: &[2]string{"no key", ""}, do: func(*Model) { e.wait(kind) }}
			if len(has) > 0 {
				c.keys = &[2]string{keyList(has), how}
			}
			if e.canNone(kind) && len(has) > 0 {
				c.none = func(m *Model) {
					e.kind = kind
					e.offer(m, func() (keyAsking, *keys.Way) { return e.trying(r.Action, kind, "") })
				}
			}
			out = append(out, c)
		}
		if r.Changed {
			out = append(out, keyChoice{label: "Use default: " + e.bothKeys(e.usual, r.Action), do: func(m *Model) {
				e.offer(m, func() (keyAsking, *keys.Way) { return e.putBack(r.Action) })
			}})
		}
	}
	if e.done != nil && e.mine != "" {
		out = append(out, keyChoice{label: "Undo", do: e.undo})
	}
	return out
}

// canNone reports whether the row's key of that kind can be taken away: the
// search keeps the one that's always a way back. It's worked out once a row,
// as it's asked at every drawing.
func (e *keyEditor) canNone(kind keys.Kind) bool {
	if a := e.row().Action; e.noned != a {
		e.noned = a
		for i := range e.none {
			e.none[i] = e.setup.Try(a, keys.Kind(i), "").Use != nil
		}
	}
	return e.none[kind]
}

// gained is the keys a has in now that it hadn't in was.
func gained(was, now keys.Keymap, a keys.Action, kind keys.Kind) []string {
	had := was.KeysOf(a, kind)
	return slices.DeleteFunc(now.KeysOf(a, kind), func(k string) bool { return slices.Contains(had, k) })
}

// only is the losses of a.
func only(all []keys.Loss, a keys.Action) []keys.Loss {
	return slices.DeleteFunc(slices.Clone(all), func(l keys.Loss) bool { return l.Action != a })
}

// keyRows is which of rows have the key that's typed, "ctrl+r", "^r" or
// "^b t", as that's who someone typing one is looking for. The first key of a
// shortcut has a row of its own. none says that nothing has the key, "" when
// something does or it isn't one.
func (p *settingsPage) keyRows(typed string) (has []int, none string) {
	e, _ := p.editors["/keys"].(*keyEditor)
	if e == nil {
		return nil, ""
	}
	typed = strings.NewReplacer("^", "ctrl+", "⌥", "alt+", "⇧", "shift+", "⌘", "super+").Replace(strings.TrimSpace(typed))
	kind := keys.DirectKey
	for _, first := range []string{"prefix ", e.km.Prefix() + " ", e.km.Prefix() + " then "} {
		if len(typed) >= len(first) && strings.EqualFold(typed[:len(first)], first) {
			kind, typed = keys.AfterKey, strings.TrimPrefix(typed[len(first):], "then ")
			break
		}
	}
	if !keys.ValidName(typed) || kind == keys.DirectKey && !strings.Contains(typed, "+") {
		return nil, ""
	}
	typed = keys.CanonKey(typed)
	holder := e.km.Holder(kind, typed)
	if low := strings.ToLower(typed); holder == "" && low != typed && strings.Contains(typed, "+") && typed != e.km.Prefix() {
		typed, holder = low, e.km.Holder(kind, low) // ^R and ⌘K are how many write them
	}
	for i, r := range p.rows {
		if r.key == "prefix" && kind == keys.DirectKey && typed == e.km.Prefix() {
			has = append(has, i)
		}
		if r.key == "keys" && r.item != "" && (string(holder) == r.item || slices.Contains(e.km.KeysOf(keys.Action(r.item), kind), typed)) {
			has = append(has, i)
		}
	}
	if len(has) > 0 {
		return has, ""
	}
	if kind == keys.DirectKey {
		if holder != "" {
			return nil, ""
		}
		return nil, "Nothing has " + shortKey(typed) + "."
	}
	if _, used := e.km.AfterPrefix(typed); used { // sent on to the session, say
		return nil, ""
	}
	return nil, "Nothing has " + shortKey(typed) + " after " + shortKey(e.km.Prefix()) + "."
}

// keyMove is a change to the shortcuts in words: whose it is, and its keys
// before and after. Item is its row, when it's one action's.
func (m *Model) keyMove(from, to json.RawMessage) (label, before, after, item string) {
	read := func(raw json.RawMessage) map[string]string {
		var all map[string]string
		_ = json.Unmarshal(raw, &all) // an entry that isn't words is as good as none
		out := map[string]string{}
		for name, text := range all {
			now := string(keys.ActionOf(name))
			if _, both := all[now]; name == now || !both { // an old name for it
				out[now] = text
			}
		}
		return out
	}
	was, now := read(from), read(to)
	var names []string
	for _, name := range slices.Sorted(maps.Keys(was)) {
		if is, ok := now[name]; !ok || is != was[name] {
			names = append(names, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(now)) {
		if _, ok := was[name]; !ok {
			names = append(names, name)
		}
	}
	e, _ := m.editor("", "keys").(*keyEditor)
	if e == nil || len(names) == 0 {
		return "", "", "", ""
	}
	says := func(all map[string]string, name string) string {
		text, ok := all[name]
		if !ok {
			return "as it comes"
		}
		own, err := keyname.ParseOwn(text)
		if err != nil {
			return "something that isn't a key"
		}
		var out []string
		if own.HasDirect {
			out = append(out, cmp.Or(shortKey(own.Direct), "no key")+" any time")
		}
		if own.HasAfter {
			out = append(out, cmp.Or(shortKey(own.After), "no key")+" after "+shortKey(e.km.Prefix()))
		}
		return strings.Join(out, ", ")
	}
	label = "Shortcut for " + e.name(keys.Action(names[0]))
	if len(names) > 1 {
		label = "Shortcuts for " + e.name(keys.Action(names[0])) + " and " + e.name(keys.Action(names[1]))
		if more := len(names) - 2; more > 0 {
			label = strconv.Itoa(len(names)) + " shortcuts"
		}
	}
	before, after = says(was, names[0]), says(now, names[0])
	switch len(names) {
	case 1:
	case 2:
		both := func(a, b string) string {
			if a == b {
				return a
			}
			return a + " and " + b
		}
		before, after = both(before, says(was, names[1])), both(after, says(now, names[1]))
	default:
		before, after = "as they were", "changed"
	}
	return label, before, after, names[0]
}

// placeGoToItem goes to a row of the setting name's editor, or to the setting
// when that isn't there.
func (m *Model) placeGoToItem(name, item string) {
	for _, r := range m.settingsPage.rows {
		if r.key == name && r.project == "" && (r.item == item || item == "") {
			if m.placeGroup(groupOf(r)) {
				m.placeSelect(r.id())
				m.placeScroll()
			}
			return
		}
	}
	if item != "" {
		m.placeGoToItem(name, "")
	}
}
