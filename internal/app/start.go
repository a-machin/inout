package app

// This file is what a new window opens on: the tab it was asked to open on,
// else the session that has waited on A longest, else the main harness. The
// main harness opens in the global float and a shell in its own, over another
// tab. It happens once, with the first tabs the window gets: a reconnect or
// a later list changes nothing. With focus mode on all of that is within its
// project, whatever waits elsewhere.

import "cmp"

// startTab is the tab a new window opens on as its first tabs come, the one
// under the float when it opens on the main harness or a shell. It's
// "" for a later list, and when nothing waits on A and there's no main
// harness yet.
func (m *Model) startTab() string {
	openOn, first := m.openOn, m.starting
	m.openOn, m.starting = "", false
	if t, ok := m.toastTab(openOn); ok && !m.tabInFocus(&t) {
		openOn = "" // from a server that doesn't look at focus mode
	}
	on := ""
	if openOn != "" && m.isTab(openOn) {
		on = m.waitingIn(openOn)
	} else if openOn != "" && tabIndex(m.openSpaceTabs(), openOn) >= 0 {
		on = openOn
	} else if first {
		on = m.topHarnessID()
		if m.focusOn != nil {
			on = m.focusStart()
		}
		if waiting := m.waitingOrder(); len(waiting) > 0 {
			on = waiting[0]
		}
		if on == "" && m.focusOn != nil {
			m.askProject(m.focusOn.Project) // with nothing open there
		}
	}
	asked := len(m.newAsks) > 0 // for a new tab, which nothing opens over
	switch {
	case tabIndex(m.FloatingSpaceTabs(), on) >= 0:
		if !asked {
			m.startShell = on
		}
	case on == "" || on != m.topHarnessID():
		return on
	default:
		m.startHarness = !asked
	}
	if m.focusOn != nil {
		return m.focusStart()
	}
	return m.underHarness()
}

// waitingIn is what to open for tab id, which the server says waits on A:
// the server counts a session's pin as the session, so it's the one of the
// two waiting longest, else the tab itself.
func (m *Model) waitingIn(id string) string {
	pins := m.FloatingSpaceTabs()
	for _, w := range m.waitingOrder() {
		if i := tabIndex(pins, w); w == id || i >= 0 && pins[i].FloatOf == id {
			return w
		}
	}
	return id
}

// underHarness is the tab a window that opens on the main harness has under
// it: the first at the top level that isn't the harness, so closing it shows
// something else, or the harness's own when there's no other. The notes are
// only under it when they're all there is, as what A typed on closing the
// harness would be written in them.
func (m *Model) underHarness() string {
	notes := ""
	for _, t := range m.allTabs {
		switch {
		case t.ProjectID != "" || t.Role == "harness":
		case t.Kind == "notes":
			notes = t.ID
		default:
			return t.ID
		}
	}
	return cmp.Or(notes, m.topHarnessID())
}

// startOnHarness opens the main harness, or the float of a shell waiting on A
// (in its project, for a project's), when the window is to open on it and has a
// size, which can come after the tabs. A window too small for it opens without
// it, and so does one where A has opened something already.
func (m *Model) startOnHarness() {
	harness, shell := m.startHarness, m.startShell
	if !harness && shell == "" || m.w == 0 || m.h == 0 {
		return
	}
	m.startHarness, m.startShell = false, ""
	if m.shell.float != nil || m.mode != modeTab || m.searching() != nil {
		return
	}
	if harness && m.scopeFits() {
		m.OpenScope(GlobalFloat, "harness")
	} else if m.scopeFits() {
		m.goToShell(shell)
	}
	m.startedOn = m.shell.float
}
