package pane

import (
	"cmp"
	"fmt"
	"slices"
)

// The strip has the decisions of its project's other sessions too, as the user
// is often with one session when another asks. Under the project's main agent
// they are always there. Under any other session they are only while it has none of
// its own, and the line says they're from elsewhere. An answer goes to the
// session that asked.

// withOthers is m with the project's other decisions among its own, or not, by
// the session it is under. In the strip that stays as it was: answering the
// last of a session's own gives the keys back to it, and one it asks meanwhile
// doesn't take away the one the user is on.
func (m Model) withOthers(stepping bool) Model {
	if !m.cfg.Strip {
		return m
	}
	own := m.ownDecisions()
	if stepping || m.blurred {
		m.others = m.snap.Main || len(stripTabs(own)) == 0
	}
	m.snap.Decisions = own
	if m.others {
		m.snap.Decisions = append(own, m.snap.Others...)
	}
	return m
}

// ownDecisions is this session's own decisions, every state.
func (m Model) ownDecisions() []Decision {
	return slices.DeleteFunc(slices.Clone(m.snap.Decisions), func(d Decision) bool { return d.From != nil })
}

// elsewhere is how many wait in the project when all in the strip are other
// sessions' and this one isn't the main agent, so the line says where they are.
func (m Model) elsewhere() int {
	if m.snap.Main {
		return 0
	}
	n := 0
	for _, d := range stripTabs(m.snap.Decisions) {
		switch {
		case d.From == nil:
			return 0
		case waitsForUser(d):
			n++
		}
	}
	return n
}

// elsewhereText is what the line says of them.
func elsewhereText(n int) string { return fmt.Sprintf("None here · %d waiting in this project", n) }

// fromText is who asked d, "" for this session.
func fromText(d Decision) string {
	if d.From == nil {
		return ""
	}
	return "from " + cmp.Or(d.From.Name, "another session")
}

// askedBy is the line over an open decision another session asked, nil for none.
func askedBy(d Decision, width int) []Line {
	if d.From == nil {
		return nil
	}
	by := "Asked by " + cmp.Or(d.From.Name, "another session") + ". Your answer goes there."
	return wrapped(by, 0, width, Style{Dim: true}, "")
}

// askedIn is the tab and session a question about d goes to.
func (m Model) askedIn(d Decision) (tab, session string) {
	if d.From != nil {
		return d.From.Tab, d.Session
	}
	return m.snap.Tab.ID, m.snap.Session
}
