package pane

import (
	"slices"
	"strings"
)

// paneHints is the panel's keys, for InOut's bottom bar.
func (m Model) paneHints() []Hint {
	if _, typing := m.activeField(); typing && m.screen != screenDecision {
		return []Hint{enterHint("send"), {Key: "shift+⏎", Label: "new line", Press: "shift+enter"}, letter("esc", "stop typing")}
	}
	var hs []Hint
	switch {
	case m.screen == screenDecision:
		for _, h := range decisionHints(m.dv.dec, m.dv, m.decisionCtx()) {
			switch {
			case h.key == "enter":
				hs = append(hs, enterHint(h.label))
			case len(h.key) == 1 || h.key == "tab":
				hs = append(hs, letter(h.key, h.label))
			default:
				hs = append(hs, keyHint(h.key, h.label))
			}
		}
	case m.screen == screenCalls:
		hs = []Hint{letter("a", "agree"), letter("e", "type an answer"), letter("b", "back"), letter("h", "hide")}
	case m.every:
		hs = []Hint{enterHint("open"), letter("g", "go to tab"), letter("t", "step"), letter("h", "hide"), {Key: "tab", Label: "this tab", Press: "tab"}}
	default:
		hs = []Hint{enterHint("open")}
		if strings.HasPrefix(m.list.Ring, "row:") {
			hs = append(hs, letter("p", "park"))
		}
		if len(m.snap.Calls) > 0 {
			hs = append(hs, letter("C", "calls"))
		}
		hs = append(hs, letter("s", "send"), letter("h", "hide"), Hint{Key: "tab", Label: "every session", Press: "tab"})
	}
	// On a decision with more than InOut takes, what hides or parks it goes.
	for _, k := range []string{"h", "p"} {
		if len(hs) > maxHints {
			hs = slices.DeleteFunc(hs, func(h Hint) bool { return h.Key == k })
		}
	}
	return hs[:min(len(hs), maxHints)] // InOut adds the float's esc
}
