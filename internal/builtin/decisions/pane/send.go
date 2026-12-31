package pane

import tea "charm.land/bubbletea/v2"

// Sending: s sends every ready answer of this tab's session, with any ready
// overrule, in one go. Serve
// sends them and says where they went: to Claude at once, or with the user's next
// message in the tab when Claude there is idle.

// SettledOverrule is whether a decision is a call of Claude's that the user overruled,
// and that hasn't reopened since. The strip leaves those to Claude's calls.
func SettledOverrule(overruled, reopened bool) bool { return overruled && !reopened }

func settledOverrule(d Decision) bool { return SettledOverrule(d.Overruled, d.ReopenedBy != nil) }

// ReadyToSend is whether s would send a decision in this state: answered
// (or overruled), not already held for a delivery, and not already handed to
// Claude. A handed answer stays "ready" in the store until Claude reads it,
// but it counts as sent: s doesn't send it again and nothing counts it
// as not sent. The badges, the strip, the pane and serve all count with this.
func ReadyToSend(state string, held, told bool) bool { return state == "ready" && !held && !told }

// readyOf is the answers s would send.
func readyOf(all []Decision) []Decision {
	var out []Decision
	for _, d := range all {
		if !d.Holding && ReadyToSend(d.State, d.HeldFor != nil, d.ToldAt != "") {
			out = append(out, d)
		}
	}
	return out
}

// sendReady asks serve to send this tab's ready answers. It goes even when
// this snapshot shows none, as one chosen a moment ago may not be in it
// yet; serve reads them from the store and says when there's nothing.
func (m Model) sendReady() (tea.Model, tea.Cmd) {
	if m.snap.Tab.ID == "" {
		m.status = "This pane isn't on a Claude tab, so there's nowhere to send."
		return m, nil
	}
	var refs []Ref
	for _, d := range readyOf(m.snap.Decisions) {
		if m.cfg.Strip && settledOverrule(d) {
			continue // serve would refuse the lot
		}
		refs = append(refs, Ref{Folder: d.Folder, ID: d.ID})
	}
	if d, on := m.under(); on && d.State == "ready" {
		m.own = ownNow(d.Folder, d.ID)
	}
	if m.cfg.Strip {
		return m, m.stripSend(refs)
	}
	return m.settle(), m.act(Action{Do: "send", Tab: m.snap.Tab.ID, Session: m.snap.Session, Decisions: refs})
}
