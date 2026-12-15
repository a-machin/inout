package app

// This file is what a new window opens on: the tab it was asked to open on,
// else the session that has waited on A longest, else the main harness. The
// main harness opens as its float, over another tab, whichever of those it
// is. It happens once, with the first tabs the window gets: a reconnect or
// a later list changes nothing.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// startTab is the tab a new window opens on as its first tabs come, the one
// under the main harness when it opens on that. It's "" for a later list,
// and when nothing waits on A and there's no main harness yet.
func (m *Model) startTab() string {
	openOn, first := m.openOn, m.starting
	m.openOn, m.starting = "", false
	on := ""
	if openOn != "" && m.isTab(openOn) {
		on = openOn
	} else if first {
		on = m.topHarnessID()
		if waiting := m.waitingOrder(); len(waiting) > 0 {
			on = waiting[0]
		}
	}
	if on == "" || on != m.topHarnessID() {
		return on
	}
	m.startHarness = m.pendingNew == 0 // not over a new tab A has asked for
	return m.underHarness()
}

// underHarness is the tab a window that opens on the main harness has under
// it: the first at the top level that isn't the harness, so closing it shows
// something else, or the harness's own when there's no other.
func (m *Model) underHarness() string {
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ProjectID == "" && t.Role != "harness" }); i >= 0 {
		return m.allTabs[i].ID
	}
	return m.topHarnessID()
}

// startOnHarness opens the main harness when the window is to open on it
// and has a size, which can come after the tabs. A window too small for it
// opens without it, and so does one where A has opened something already.
func (m *Model) startOnHarness() {
	if !m.startHarness || m.w == 0 || m.h == 0 {
		return
	}
	m.startHarness = false
	if m.shell.float == nil && !m.floatShown && m.mode == modeTab && m.harnessFits() {
		m.OpenHarness("")
	}
}
