package app

// This file is what a session's row and its Session block say when another
// session has unmerged changes in the same place.

import (
	"path"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// sameMark is at the right of a session's row when another session has
// unmerged changes in the same place, with that one's number ("≈2").
const sameMark = "≈"

// sameShown is how many other sessions a row and the block name.
const sameShown = 2

// sameRoom is how many lines the block needs to say it in full.
const sameRoom = 10

// samePlace is one other session, as the block says it.
type samePlace struct {
	name string // with its number in column 2 when it's in the same list
	protocol.SamePlace
}

// sameNumber is the number of t's other session in column 2, 0 when it isn't
// in the same list as t or has none.
func (m *Model) sameNumber(t protocol.TabInfo, s protocol.SamePlace) int {
	if o, ok := m.tabInfo(s.Tab); !ok || o.ProjectID != t.ProjectID {
		return 0
	}
	return m.tabNumber(s.Tab)
}

// sameRight is t's mark for its row: "≈2", "≈2,3", "≈2,3+" with more, "≈" for
// one that has no number here, "" when there's none.
func sameRight(m *Model, t protocol.TabInfo) string {
	if len(t.SamePlace) == 0 {
		return ""
	}
	var numbers []string
	for _, s := range t.SamePlace {
		if n := m.sameNumber(t, s); n > 0 && len(numbers) < sameShown {
			numbers = append(numbers, strconv.Itoa(n))
		}
	}
	mark := sameMark + strings.Join(numbers, ",")
	if len(numbers) > 0 && len(t.SamePlace) > len(numbers) {
		mark += "+"
	}
	return mark
}

// samePlaces is t's other sessions by name, for its Session block.
func (m *Model) samePlaces(t protocol.TabInfo) []samePlace {
	var out []samePlace
	for _, s := range t.SamePlace {
		o, ok := m.tabInfo(s.Tab)
		if !ok {
			continue
		}
		name := sessionName(m.projects, o)
		if n := m.sameNumber(t, s); n > 0 {
			name = strconv.Itoa(n) + " " + name
		}
		out = append(out, samePlace{name, s})
	}
	return out
}

// sameLines is two lines for each of same, up to sameShown: which session, and
// where. Then how many more there are, and with untold that no session is told
// of it: a click on that opens Settings.
func sameLines(th theme.Theme, same []samePlace, untold bool) []styledLine {
	mark := lipgloss.NewStyle().Foreground(th.Running)
	text := lipgloss.NewStyle().Foreground(th.Text)
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	var out []styledLine
	for i, s := range same {
		if i == sameShown {
			out = append(out, styledLine{{text: "  and " + plural(len(same)-i, "more session"), style: muted}})
			break
		}
		what, where := "Near the same lines as ", cleanWhole(path.Base(s.File))
		if fn := cleanWhole(s.Func); fn != "" {
			what, where = "Same function as ", where+", "+fn
		}
		if s.More > 0 {
			where += " and " + plural(s.More, "more file")
		}
		out = append(out,
			styledLine{{text: sameMark + " ", style: mark}, {text: what + s.name, style: text}},
			styledLine{{text: "  " + where, style: muted}})
	}
	if untold && len(same) > 0 {
		out = append(out, styledLine{{text: "  "}, {text: "Off: token use is low", style: muted, act: actTokenUse}})
	}
	return out
}
