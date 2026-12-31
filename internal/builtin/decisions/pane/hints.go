package pane

import (
	"fmt"
	"slices"
	"strings"
)

// The keys that work now, for InOut's bottom bar, which takes them with its
// tab-hints call: at most maxHints, each key and label at most 20 characters.
// The tab sends them (tabhints.go).

// maxHints is the most hints InOut takes.
const maxHints = 8

// Hint is a key and what it does. Press is the key a click on it sends, as
// InOut names keys ("a", "enter", "shift+enter"), "" for none.
type Hint struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Press string `json:"press,omitempty"`
}

// letter is the hint for a key that is named as it is pressed.
func letter(key, label string) Hint { return Hint{Key: key, Label: label, Press: key} }

// nextView is the tab's own key, on each of its views.
var nextView = letter("g", "next view")

// checkHint is v, on a decision no model has checked (canCheck).
var checkHint = letter("v", "check it once")

func enterHint(label string) Hint { return Hint{Key: "⏎", Label: label, Press: "enter"} }

// keyHint is the hint for keys a click can't send.
func keyHint(key, label string) Hint { return Hint{Key: key, Label: label} }

// withOut is hs with the way out after them, as many as InOut takes: the
// last, the moves, go first.
func withOut(hs []Hint, out Hint) []Hint {
	return append(hs[:min(len(hs), maxHints-1)], out)
}

// Hints is the keys that do something now: what acts on the row or decision
// first, then the moves, and the way out last. g is the tab's own key.
func (m OverlayModel) Hints() []Hint {
	out := letter("esc", "close")
	if !m.have {
		return []Hint{out}
	}
	if d, g, ok := m.panelDecision(); ok {
		if m.panel.Box != "" {
			return m.boxHints()
		}
		tabs, _ := answerTabs(d, g)
		hidden := slices.Contains(m.hideCard, g.Session) || !m.panel.Expanded && m.folds(d, g, *m.panel)
		hs := panelHints(d, g.Tab.Key, len(tabs) > 1, hidden, len(m.running()) > 0, unpicked(d, m.panel.Picked, m.panel.Own), m.cfg.ownHints(d, mustPick(d, m.panel.Picked, m.panel.Own, m.orderNow(d))))
		if v := m.asGiven(*m.panel, d); v.Done || v.Call {
			hs = settledHints(d, v, hs)
		}
		if !m.cfg.vim() {
			for i, h := range hs {
				hs[i].Key = strings.NewReplacer("j/k", "↑/↓", "h/l", "←/→").Replace(h.Key)
			}
		}
		return hs
	}
	return withOut(m.listHints(), out)
}

// listHints is the keys on the list or the big picture, for the row the ring
// is on.
func (m OverlayModel) listHints() []Hint {
	if !m.board {
		return m.waitingHints()
	}
	var hs []Hint
	at, on := m.body().At[m.ring]
	if on && at.Fold != "" {
		hs, on = append(hs, m.foldHint(at.Fold)), false
	}
	if on {
		if at.Dec.State != "clarity-check" {
			hs = append(hs, enterHint("open"))
		}
		if !at.Call && at.Group.Session != "" {
			hs = append(hs, letter("s", "send"))
		}
		if at.Group.Off != "" {
			hs = append(hs, letter("x", "not needed"))
		}
	}
	if len(m.running()) > 0 {
		hs = append(hs, letter("u", "undo"))
	}
	hs = append(hs, letter("p", "pane"))
	if on && !at.Call && at.Group.Session != "" && !at.Group.Closed {
		hs = append(hs, letter("o", "go to tab"))
	}
	by := "by kind"
	if m.byKind {
		by = "by project"
	}
	hs = append(hs, letter("tab", by), nextView)
	if len(m.body().Stops) > 1 {
		hs = append(hs, keyHint("↑/↓", "move"))
	}
	return hs
}

// panelHints is the keys on an open decision: the strip's, and where to go.
func panelHints(d Decision, key string, others, cardHidden, holding, mustPick bool, own []Hint) []Hint {
	var hs []Hint
	n := min(choices(d), 9)
	if isOwn(d) {
		n = 0
	}
	switch {
	case holding:
		hs = append(hs, letter("u", "undo"))
	case n > 0:
		hs = append(hs, keyHint("j/k", "options"))
	}
	if isOwn(d) {
		hs = append(hs, own...)
	} else if n > 0 {
		hs = append(hs, pickHint(n))
		if !mustPick {
			hs = append(hs, enterHint("send"))
		}
	} else {
		hs = append(hs, enterHint("answer"))
	}
	hs = append(hs, letter("t", "talk"))
	if !isShort(d) {
		label := "hide details"
		if cardHidden {
			label = "show details"
		}
		hs = append(hs, letter("m", label))
	}
	if others {
		label := "other decisions"
		if key != "" {
			label += " in " + key
		}
		hs = append(hs, keyHint("h/l", label))
	}
	return append(hs, letter("o", "go to the session"), letter("esc", "back to the list"))
}

// pickHint is the digits that pick one of n options.
func pickHint(n int) Hint {
	if n == 1 {
		return letter("1", "pick")
	}
	return keyHint(fmt.Sprintf("1-%d", n), "pick")
}

// boxHints is the keys in the open box.
func (m OverlayModel) boxHints() []Hint {
	stop := letter("esc", "stop typing")
	f := m.openField(fieldName(*m.panel))
	if m.panel.Box == "withdraw" {
		return []Hint{enterHint("mark not needed"), letter("esc", "keep it")}
	}
	if m.panel.Box == "reason" {
		if f.text() == "" {
			return []Hint{enterHint("send, no reason"), letter("backspace", "go back"), stop}
		}
		return []Hint{enterHint("send"), stop}
	}
	enter := enterHint("send")
	if isBlank(f.text()) && !f.emptied() {
		enter.Label = "close the box"
	}
	return []Hint{enter, {Key: "shift+⏎", Label: "new line", Press: "shift+enter"}, letter("ctrl+v", "paste"), stop}
}

// Hints is the keys that do something on the dashboard now, as the other
// views' are.
func (m DashModel) Hints() []Hint {
	out := letter("esc", "close")
	if !m.loaded {
		return []Hint{nextView, out}
	}
	vim := m.cfg.vim()
	name := func(letters, arrows string) string {
		if vim {
			return letters
		}
		return arrows
	}
	hs := []Hint{keyHint(name("j/k ↑/↓", "↑/↓"), "move")}
	if m.focusLeft {
		if strings.HasPrefix(m.cursor, "wk:") {
			label := "open the week"
			if m.opened[m.cursor] {
				label = "close the week"
			}
			hs = append(hs, enterHint(label))
		}
		hs = append(hs, Hint{Key: name("tab/→/l", "tab/→"), Label: "decisions", Press: "right"})
	} else {
		label := "open"
		if items := m.items(); len(items) > 0 {
			if it := items[m.selIndex(items)]; it.Fold > 0 && it.Open {
				label = "hide"
			} else if it.Fold > 0 {
				label = "show"
			}
		}
		hs = append(hs, enterHint(label), Hint{Key: name("h/←", "←"), Label: "work", Press: "left"})
	}
	return withOut(append(hs, letter("a", "answers"), letter("c", "Claude's calls"), letter("s", "superseded"), nextView), out)
}
