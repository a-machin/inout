package pane

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// The strip while the keys are in Claude: one line, always there, saying what
// waits and the key that goes to it. What stepping in opens is chosen then, so
// InOut has the rows for it before the keys arrive.

// hasLine is whether the strip shows on this tab at all. Claude's always have a
// line; a shell has the strip only once the user asks for it.
func (m Model) hasLine() bool {
	return m.have && m.snap.Tab.ID != "" && (m.snap.Session != "" || m.snap.Tab.Claude || m.opened)
}

// toRest puts the strip on what stepping in opens: the first decision waiting,
// or this session's list when none is. One the user is in the middle of typing on
// stays, and so does one the user is on the way to.
func (m Model) toRest() Model {
	if timeNow().Sub(m.jumped) < jumpFor {
		return m
	}
	if key, typing := m.activeField(); typing && m.screen == screenDecision && !m.dv.call {
		// The box asking why has an answer in it, whatever is typed.
		asks := m.dv.box != nil && (m.dv.box.kind == "reason" || m.dv.box.kind == "withdraw")
		if slices.Contains(m.stripKeys(), tabKey(m.dv.dec)) && (asks || !isBlank(m.openField(key).text())) {
			return m
		}
		m = m.closeBox()
	}
	m = m.leaveList()
	switch {
	case len(m.stripKeys()) > 0:
		return m.toAnswer(0)
	case len(m.listed()) > 0:
		return m.toggleList(listSel)
	}
	return m
}

// jumpFor is how long InOut takes to give a jump the keys, if it does.
const jumpFor = 15 * time.Second

// closeBox closes the open text box. What was typed stays as its draft.
func (m Model) closeBox() Model {
	m.dv.box, m.dv.ring = nil, optKey(m.dv.highlight)
	return m
}

// lineTitleMin is the columns of a title worth having before the key's words go.
const lineTitleMin = 12

// restLine is that line.
func (m Model) restLine() Line {
	if text := m.busyText(); text != "" {
		return plain(CutToWidth(text, m.width), Style{Bold: true})
	}
	tabs := stripTabs(m.snap.Decisions)
	text, from, more, verb := "None pending", "", "", "view decisions"
	style := Style{Dim: true}
	if n := m.elsewhere(); n > 0 {
		text, style, verb = elsewhereText(n), Style{}, "answer"
	} else if len(tabs) > 0 {
		d := tabs[min(max(m.stripAt, 0), len(tabs)-1)]
		text, style, verb = "◆ "+d.Title, Style{}, "answer"
		from = fromText(d)
		if !waitsForUser(d) {
			verb = "send"
		}
		if len(tabs) > 1 {
			more = fmt.Sprintf("  +%d more", len(tabs)-1)
		}
	}
	var right []Seg
	if key := m.stripKey(); key != "" {
		right = []Seg{keyCap(key), {Text: " " + verb, Style: Style{Dim: true}}}
	}
	least := min(DisplayWidth(text), lineTitleMin)
	room := func() int {
		n := m.width
		if len(right) > 0 {
			n -= DisplayWidth(Line{Segs: right}.Text()) + capsGap
		}
		return n
	}
	for len(right) > 0 && room() < least {
		right = right[:len(right)-1]
	}
	if room()-DisplayWidth(more) < least {
		more = ""
	}
	// Who asked has a third of the line at most, and goes before the title does.
	if from != "" {
		from = CutToWidth("  "+from, room()/3)
		if room()-DisplayWidth(more)-DisplayWidth(from) < least {
			from = ""
		}
	}
	l := Line{Zone: "strip", Segs: []Seg{{Text: CutToWidth(text, max(0, room()-DisplayWidth(more)-DisplayWidth(from))), Style: style}}}
	if from != "" {
		l.Segs = append(l.Segs, Seg{Text: from, Style: Style{Dim: true}})
	}
	if more != "" {
		l.Segs = append(l.Segs, Seg{Text: more, Style: Style{Dim: true}})
	}
	if len(right) > 0 {
		l = padLine(l, room()+capsGap)
		l.Segs = append(l.Segs, right...)
	}
	return cutLine(l, m.width)
}

// busyText is what the line says while answers are on their way, else "".
func (m Model) busyText() string {
	if h := m.undoable(); h != nil {
		first := h.Until
		for _, x := range m.snap.StripHolds {
			if x.Until.Before(first) {
				first = x.Until
			}
		}
		text := UndoLeft(first.Sub(timeNow()), m.still) + " " + holdsDoing(m.snap.StripHolds)
		if key := m.stripKey(); key != "" {
			text += " · " + key + " then u to undo"
			if len(m.snap.StripHolds) > 1 {
				text += " " + strings.Join(h.Decisions, ", ")
			}
		}
		return text
	}
	if anyHolding(m.snap.Decisions) {
		return "Sending answers…"
	}
	return ""
}

// holdsDoing is what the holds are about to do: "sending 2 answers".
func holdsDoing(holds []Hold) string {
	answers, notNeeded := 0, false
	for _, h := range holds {
		if h.Kind == "withdraw" {
			notNeeded = true
		} else {
			answers += len(h.Decisions)
		}
	}
	var doing []string
	if answers > 0 {
		doing = append(doing, "sending "+plural(answers, "answer", "answers"))
	}
	if notNeeded {
		doing = append(doing, "marking not needed")
	}
	return strings.Join(doing, ", ")
}

// stripKey is the key that steps into the strip, "" with none.
func (m Model) stripKey() string {
	if m.snap.StripKey == nil {
		return shortKey(stripEnterKey)
	}
	return *m.snap.StripKey
}

// The strip's command and key as the manifest has them, and InOut's own key for
// the block below, which steps in too.
const (
	stripCommand  = "decisions.session"
	stripEnterKey = "ctrl+shift+d"
	blockBelow    = "focus-down"
	blockBelowKey = "ctrl+shift+j"
)

// StripKey is InOut's key that steps into the strip, as InOut writes it, by its
// settings file: the strip's own, else the one for the block below, or "" with
// neither. A key the settings give to something else isn't the strip's.
func StripKey(settings string) string {
	var s struct{ Keys map[string]string }
	if b, err := os.ReadFile(settings); err != nil || json.Unmarshal(b, &s) != nil {
		s.Keys = nil
	}
	keyOf := func(command, usual string) string {
		if k, set := s.Keys[command]; set && !strings.HasPrefix(k, "bar ") {
			return k
		}
		for _, k := range s.Keys {
			if sameKey(k, usual) {
				return ""
			}
		}
		return usual
	}
	return shortKey(cmp.Or(keyOf(stripCommand, stripEnterKey), keyOf(blockBelow, blockBelowKey)))
}

// sameKey is whether a and b are one key, with the modifiers in any order.
func sameKey(a, b string) bool { return shortKey(a) == shortKey(b) }

// shortKey is k as InOut writes it: ctrl+shift+d is ^⇧d.
func shortKey(k string) string {
	parts := strings.Split(k, "+")
	last := len(parts) - 1
	if last == 0 || parts[last] == "" {
		return k
	}
	has := map[string]bool{}
	for _, p := range parts[:last] {
		if p == "cmd" {
			p = "super"
		}
		has[p] = true
	}
	out := ""
	for _, mod := range []struct{ name, sign string }{{"ctrl", "^"}, {"alt", "⌥"}, {"shift", "⇧"}, {"super", "⌘"}} {
		if has[mod.name] {
			out += mod.sign
			delete(has, mod.name)
		}
	}
	if len(has) > 0 {
		return k
	}
	return out + parts[last]
}
