package app

// This file is how the shortcuts editor is drawn, and what it says.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
)

// sessionKeys is what the ctrl keys people press in a session are for, as far
// as shells and Claude Code go: zsh's and bash's own keys, and Claude's docs.
var sessionKeys = map[string]string{
	"ctrl+a": "Shells and Claude use it to go to the start of the line.",
	"ctrl+d": "It closes a shell, and pressing it twice leaves Claude.",
	"ctrl+e": "Shells and Claude use it to go to the end of the line.",
	"ctrl+g": "Claude uses it to open what you're typing in your editor.",
	"ctrl+j": "Claude uses it to start a new line.",
	"ctrl+k": "Shells and Claude use it to delete to the end of the line.",
	"ctrl+l": "It clears a shell's screen, and redraws Claude's.",
	"ctrl+o": "Claude uses it to show or hide the details of what it did.",
	"ctrl+r": "Shells and Claude use it to search what you've typed before.",
	"ctrl+u": "Shells and Claude use it to delete what's typed on the line.",
	"ctrl+v": "Claude uses it to paste a picture.",
	"ctrl+w": "Shells and Claude use it to delete the word before.",
	"ctrl+z": "It pauses a program, Claude included, and goes back to the shell.",
}

// sessionsLose is what sessions no longer get once k is a's direct key, with
// the keymap as now. A key a comes with isn't said, nor is one that something
// else had, as sessions didn't get it before either.
func (e *keyEditor) sessionsLose(a keys.Action, k string, now keys.Keymap) string {
	letter, ok := strings.CutPrefix(k, "ctrl+")
	if !ok || len(letter) != 1 || letter[0] < 'a' || letter[0] > 'z' {
		return ""
	}
	if _, had := e.km.Direct(k); had {
		return ""
	}
	if own, _ := e.usual.Direct(k); a != "" && own == a {
		return ""
	}
	say := "Your sessions don't get " + shortKey(k) + " any more."
	if used := sessionKeys[k]; used != "" {
		say += " " + used
	}
	if does, _ := now.AfterPrefix(k); does == keys.SendToTab {
		say += " " + keyWords(now, keys.AfterKey, k) + " still sends it."
	}
	return say
}

// sessionsMiss is what the row's any-time key keeps from sessions that they'd
// use, for someone wondering why it does nothing there. "" when it comes with it.
func (e *keyEditor) sessionsMiss() string {
	r := e.row()
	if e.prefix {
		return ""
	}
	for _, k := range r.Direct {
		used := sessionKeys[k]
		if own, _ := e.usual.Direct(k); used == "" || own == r.Action {
			continue
		}
		say := "While this has " + shortKey(k) + ", your sessions don't get it. " + used
		if does, _ := e.km.AfterPrefix(k); does == keys.SendToTab {
			say += " " + keyWords(e.km, keys.AfterKey, k) + " still sends it."
		}
		return say
	}
	return ""
}

// sessionsLoseAfter is what's said when k after the prefix was the only way
// left to send it to a session, as k by itself does something.
func (e *keyEditor) sessionsLoseAfter(k string, now keys.Keymap) string {
	if does, _ := e.km.AfterPrefix(k); k == "" || does != keys.SendToTab {
		return ""
	}
	does, taken := now.Direct(k)
	if !taken {
		return ""
	}
	say := "Your sessions can't get " + shortKey(k) + " at all now, as by itself it does " + e.name(does) + "."
	if used := sessionKeys[k]; used != "" {
		say += " " + used
	}
	return say
}

// refusal is why k can't be a's key, in words.
func (e *keyEditor) refusal(a keys.Action, kind keys.Kind, k, why string) string {
	key, prefix := shortKey(k), shortKey(e.km.Prefix())
	switch why {
	case keys.WhyTyping:
		if e.prefix {
			return key + " on its own can't be used here. You couldn't type it in a session any more. Add ctrl or alt."
		}
		say := key + " on its own can't be used here. You couldn't type it in a session any more. Add ctrl, alt or cmd"
		if after := e.setup.Try(a, keys.AfterKey, k); after.Why == "" && !after.Same {
			say += ", or use " + key + " after " + prefix + " instead"
		}
		return say + "."
	case keys.WhyStops:
		return key + " can't be used. It's how you stop a program that's running."
	case keys.WhyPrefix:
		if kind == keys.AfterKey {
			return "Press only the key that comes after " + prefix + "."
		}
		return key + " can't be used. It starts InOut's other shortcuts."
	case keys.WhyPalette:
		return key + " after " + prefix + " always opens the palette, so there's always a way back."
	case keys.WhyNoModifier:
		return "It needs ctrl or alt, as ^b has. Some terminals keep cmd for themselves."
	case keys.WhyUnknown:
		return "InOut can't use that key."
	}
	return key + " can't be used: " + cleanWhole(why) + "."
}

// name is what a is called, a plugin's that isn't here included.
func (e *keyEditor) name(a keys.Action) string {
	if name := e.label[a]; name != "" && e.rowOf(a).Group != keys.GroupUnknown {
		return name
	}
	return cleanWhole(settings.Shown(string(a))) + " (unknown here)"
}

// stays is what a keeps when nothing is changed.
func (e *keyEditor) stays(a keys.Action, kind keys.Kind) string {
	if has := e.km.KeysOf(a, kind); len(has) > 0 {
		return e.label[a] + " stays on " + keyWords(e.km, kind, has[0])
	}
	return e.label[a] + " stays without one"
}

// leftWords is the keys a would have in now.
func (e *keyEditor) leftWords(now keys.Keymap, a keys.Action) string {
	var left []string
	for _, kind := range []keys.Kind{keys.DirectKey, keys.AfterKey} {
		if ks := now.KeysOf(a, kind); len(ks) > 0 {
			left = append(left, keyWords(now, kind, ks[0]))
		}
	}
	if len(left) > 0 {
		return e.name(a) + " still has " + strings.Join(left, " and ")
	}
	return e.name(a) + " will have no key" + inThePalette(a)
}

// inThePalette says that a can still be run, when the palette has it.
func inThePalette(a keys.Action) string {
	if slices.Contains(keys.All(), a) {
		return ". It's still in the palette"
	}
	return ""
}

// lossWords is what each action but skip loses, a sentence or two each.
func (e *keyEditor) lossWords(all []keys.Loss, skip keys.Action) []string {
	return e.lossWordsIn(e.km, all, skip)
}

// lossWordsIn is lossWords with now's prefix for the keys they keep.
func (e *keyEditor) lossWordsIn(now keys.Keymap, all []keys.Loss, skip keys.Action) (out []string) {
	seen := map[keys.Action]bool{skip: true}
	for _, l := range all {
		if seen[l.Action] {
			continue
		}
		seen[l.Action] = true
		var gone, left []string
		for _, same := range only(all, l.Action) {
			gone = append(gone, lossKey(e.km, same.Key))
		}
		for _, k := range l.Left {
			left = append(left, lossKey(now, k))
		}
		say := e.name(l.Action) + " loses " + strings.Join(gone, " and ") + "."
		if len(left) > 0 {
			say += " It still has " + strings.Join(left, " and ") + "."
		} else if in := inThePalette(l.Action); in != "" {
			say += " It will have no key" + in + "."
		}
		out = append(out, say)
	}
	return out
}

// lossKey is a key as keys.Loss has it, "prefix t", in words.
func lossKey(km keys.Keymap, k string) string {
	if after, ok := strings.CutPrefix(k, "prefix "); ok {
		return keyWords(km, keys.AfterKey, after)
	}
	return keyWords(km, keys.DirectKey, k)
}

// keyWords is a key as you'd press it: "^t", or "^b then t".
func keyWords(km keys.Keymap, kind keys.Kind, k string) string {
	if kind == keys.AfterKey {
		return shortKey(km.Prefix()) + " then " + shortKey(k)
	}
	return shortKey(k)
}

// bothKeys is all of a's keys in km: "^t any time, t after ^b".
func (e *keyEditor) bothKeys(km keys.Keymap, a keys.Action) string {
	var out []string
	if ks := km.KeysOf(a, keys.DirectKey); len(ks) > 0 {
		out = append(out, keyList(ks)+" any time")
	}
	if ks := km.KeysOf(a, keys.AfterKey); len(ks) > 0 {
		out = append(out, keyList(ks)+" after "+shortKey(km.Prefix()))
	}
	if len(out) == 0 {
		return "without a key"
	}
	return strings.Join(out, ", ")
}

// keyList is several keys that do the same.
func keyList(ks []string) string {
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = shortKey(k)
	}
	return strings.Join(out, " or ")
}

// oneKey is the first of ks, drawn, or "no key".
func oneKey(ks []string) string {
	if len(ks) == 0 {
		return "no key"
	}
	return shortKey(ks[0])
}

// The columns at the right of a row in the list.
const (
	keyDirectW = 11
	keyAfterW  = 8
)

func keyColumns(direct, after string) string {
	after = ansi.Truncate(after, keyAfterW, "…")
	return fit(direct, keyDirectW) + strings.Repeat(" ", keyAfterW-ansi.StringWidth(after)) + after
}

// keyValue is a row's keys at its right. One with no any-time key has only the
// other, as its name needs the room.
func keyValue(direct, after []string) string {
	if len(direct) == 0 {
		return oneKey(after)
	}
	return keyColumns(oneKey(direct), oneKey(after))
}

// keyLine is a line of the editor's room. When there's no room for them all,
// those with the highest spare go first.
type keyLine struct {
	text  string
	hits  []placeHit
	spare int
}

const (
	spareGap  = 1 + iota // between two things
	spareBox             // what waits
	spareTell            // what explains
)

// lines is what the room has, h of them at most.
func (e *keyEditor) lines(m *Model, w, h int) []keyLine {
	if w < 4 || h < 1 {
		return nil
	}
	p, t := m.settingsPage, m.theme
	plain := lipgloss.NewStyle()
	text, muted, red, focus := plain.Foreground(t.Text), plain.Foreground(t.Muted), plain.Foreground(t.Red), plain.Foreground(t.Focus)
	var out []keyLine
	say := func(s string, style lipgloss.Style, spare int) {
		for _, one := range strings.Split(ansi.Wrap(s, w, ""), "\n") {
			out = append(out, keyLine{text: style.Render(one), spare: spare})
		}
	}
	gap := func() { out = append(out, keyLine{spare: spareGap}) }
	button := func(s string) string { return plain.Background(t.Button).Foreground(t.Text).Render(" " + s + " ") }
	prefix := shortKey(e.km.Prefix())
	from, to := 0, 0 // the lines of the choice the keys are on
	choose := func(all []keyChoice, apart bool) {
		at := max(min(e.at, len(all)-1), 0)
		for i, c := range all {
			if apart && i > 0 {
				gap()
			}
			mark, style := " ", text
			on := p.inside && i == at
			if on {
				mark, style, from = focus.Render(yoursMark), text.Bold(true), len(out)
			}
			do := func(m *Model) tea.Cmd { c.do(m); return nil }
			line := keyLine{hits: []placeHit{{0, w, do}}}
			if c.keys != nil {
				right := button("change")
				if c.none != nil {
					right += " " + button("Remove key")
					line.hits = append([]placeHit{{w - 12, 12, func(m *Model) tea.Cmd { c.none(m); return nil }}}, line.hits...)
				}
				room := w - 1 - 10 - ansi.StringWidth(right) - 1
				key := ansi.Truncate(c.keys[0], max(room, 0), "…")
				left := style.Render(fit(c.label, 10)) + text.Bold(true).Render(key)
				if more := room - ansi.StringWidth(key) - 3; c.keys[1] != "" && more >= ansi.StringWidth(c.keys[1]) {
					left += muted.Render("   " + c.keys[1])
				}
				line.text = mark + fitStyled(left, w-1-ansi.StringWidth(right), plain) + right
				out = append(out, line)
			} else {
				for _, one := range strings.Split(ansi.Wrap(c.label, max(w-1, 1), ""), "\n") {
					out = append(out, keyLine{text: mark + style.Render(one), hits: line.hits})
				}
				if c.under != "" {
					for _, one := range strings.Split(ansi.Wrap(c.under, max(w-1, 1), ""), "\n") {
						out = append(out, keyLine{text: " " + muted.Render(one), hits: line.hits})
					}
				}
			}
			if on {
				to = len(out)
			}
		}
	}
	switch e.stepNow(m) {
	case keyWait:
		name := e.label[e.row().Action]
		title := "Press the new key for " + name
		if e.prefix {
			title = "Press the new first key"
		} else if e.kind == keys.AfterKey {
			title = "Press the key to follow " + prefix + " for " + name
		}
		say(title, focus.Bold(true), 0)
		gap()
		if e.no != "" {
			say(e.no, red, 0)
			if k := e.other; k != "" {
				label := "Use " + shortKey(k) + " after " + prefix
				out = append(out, keyLine{text: button(label), hits: []placeHit{{0, ansi.StringWidth(label) + 2, func(m *Model) tea.Cmd {
					e.kind = keys.AfterKey
					e.pressed(m, k)
					return nil
				}}}})
			}
		} else {
			say("The next key you press is the new one, even if InOut uses it for something. It won't do what it normally does.", muted, spareTell)
		}
		gap()
		for _, one := range []string{"╭──────────────────────╮", "│   waiting for a key  │", "╰──────────────────────╯"} {
			out = append(out, keyLine{text: focus.Render(ansi.Truncate(one, w, "")), spare: spareBox})
		}
		gap()
		stays := "It has no key until you've pressed one."
		if e.prefix {
			stays = "It stays " + prefix + " until you've pressed one."
		} else if has := e.km.KeysOf(e.row().Action, e.kind); len(has) > 0 {
			stays = "It stays " + keyWords(e.km, e.kind, has[0]) + " until you've pressed one."
		}
		say(stays, muted, spareBox)
		gap()
		say("Nothing happens when you press it? The Mac or your terminal is keeping that key for itself, so pick another.", muted, spareTell)
		gap()
		end := keyLine{text: button("Cancel"), hits: []placeHit{{0, 8, func(*Model) tea.Cmd { e.back(); return nil }}}}
		at := 8
		if a, kind := e.row().Action, e.kind; !e.prefix && w >= 21 && e.canNone(kind) && len(e.km.KeysOf(a, kind)) > 0 {
			end.text += " " + button("Remove key")
			end.hits = append(end.hits, placeHit{9, 12, func(m *Model) tea.Cmd {
				e.offer(m, func() (keyAsking, *keys.Way) { return e.trying(a, kind, "") })
				return nil
			}})
			at = 21
		}
		if or := " or esc, which can't be a key itself"; ansi.StringWidth(or) <= w-at { // the bottom bar has esc
			end.text += muted.Render(or)
		}
		out = append(out, end)
	case keyAsk:
		say(e.ask.title, text.Bold(true), 0)
		for _, c := range e.ask.costs {
			say(c, text, 0)
		}
		gap()
		choose(e.ask.choices, true)
	default:
		if p.inside && !p.entering { // a click from outside is on what was drawn then
			says := e.done
			if says != nil && e.lost {
				why := "This one can't be undone, as what was there before could have been a password. What you change next can be."
				if len(e.odd) > 0 {
					why = "This one can't be undone, as what settings.json has for " + e.odd[0] + " could be a password. Put that right, and what you change after that can be."
				}
				says = append(slices.Clone(says), why)
			}
			for i, one := range says {
				style := text
				if i == 0 {
					style = focus
				}
				say(one, style, 0)
			}
			if len(says) > 0 {
				gap()
			}
		}
		choose(e.choices(m), false)
		gap()
		if took := e.sessionsMiss(); took != "" && (e.done == nil || !p.inside || p.entering) {
			say(took, text, 0)
			gap()
		}
		switch {
		case p.broken != nil:
		case e.prefix:
			say("It needs ctrl or alt in it. You're shown what changes before it does.", muted, spareTell)
		case e.settable():
			say("A key that works any time needs ctrl, alt or cmd, or it'd get in the way of typing. After "+prefix+", any key will do.", muted, spareTell)
		}
	}
	// without is the lines but those of that spare, and never two gaps together.
	without := func(spare int) {
		var kept []keyLine
		f, l := from, to
		for i, one := range out {
			gap := one.spare == spareGap && (len(kept) == 0 || kept[len(kept)-1].spare == spareGap || i == len(out)-1)
			if one.spare != spare && !gap {
				kept = append(kept, one)
				continue
			}
			if i < f {
				from--
			}
			if i < l {
				to--
			}
		}
		out = kept
	}
	without(-1)
	for spare := spareTell; spare > 0 && len(out) > h; spare-- {
		without(spare)
	}
	if len(out) > h { // the choice the keys are on is what has to be seen
		top := min(max(to-h, 0), from)
		all := out
		out = slices.Clone(all[top:min(top+h, len(all))])
		if last := len(out) - 1; top+h < len(all) && top+last >= to {
			out[last] = keyLine{text: muted.Render(ansi.Truncate("↓ more", w, ""))}
		}
		if top > 0 && top < from {
			out[0] = keyLine{text: muted.Render(ansi.Truncate("↑ more", w, ""))}
		}
	}
	return out
}

func (e *keyEditor) View(m *Model, w, h int) string {
	e.w, e.h = w, h
	var rows []string
	for _, l := range e.lines(m, w, h) {
		rows = append(rows, l.text)
	}
	return boxed(strings.Join(rows, "\n"), w, h)
}

func (e *keyEditor) Mouse(m *Model, b BlockMouse) tea.Cmd {
	if b.Kind != MousePress || b.Button != tea.MouseLeft {
		return nil
	}
	if all := e.lines(m, e.w, e.h); b.Y >= 0 && b.Y < len(all) {
		for _, hit := range all[b.Y].hits {
			if b.X >= hit.x && b.X < hit.x+hit.w {
				return hit.do(m)
			}
		}
	}
	if e.stepNow(m) == keyWait {
		e.back() // a click anywhere stops it
	}
	return nil
}

func (e *keyEditor) EnterHints(m *Model) []Hint {
	if m.settingsPage.broken != nil || !e.settable() {
		return nil
	}
	out := []Hint{{Key: "⏎", Label: "press a new key", Press: "enter"}}
	if !e.prefix {
		out = append(out, Hint{Key: "→", Label: "after " + shortKey(e.km.Prefix()), Press: "right"})
	}
	return out
}

func (e *keyEditor) Hints(m *Model) []Hint {
	if e.step == keyWait {
		return []Hint{{Key: "press", Label: "the new key"}, {Key: "esc", Label: "cancel", Press: "esc"}}
	}
	choices := e.choices(m)
	if len(choices) == 0 {
		return nil
	}
	c := choices[max(min(e.at, len(choices)-1), 0)]
	if e.step == keyAsk {
		return []Hint{{Key: "⏎", Label: "do it", Press: "enter"}, {Key: "↑/↓", Label: "move"}, {Key: "esc", Label: "cancel", Press: "esc"}}
	}
	out := []Hint{{Key: "⏎", Label: "do it", Press: "enter"}, {Key: "↑/↓", Label: "move"}}
	if c.keys != nil {
		out[0].Label = "press a new key"
	}
	if c.none != nil {
		out = append(out, Hint{Key: "⌫", Label: "remove key", Press: "backspace"})
	}
	if e.done != nil {
		if e.mine != "" {
			out = append(out, Hint{Key: "^z", Label: "undo", Press: "ctrl+z"})
		}
	} else if u, ok := m.settingsPage.toUndo(); ok && m.settingsPage.hiddenLast() == "" && m.settingsPage.canUndo(u) {
		out = append(out, Hint{Key: "^z", Label: "undo", Press: "ctrl+z"})
	}
	return out
}
