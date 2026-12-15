package app

// This file is what a new window opens on: the tab it was asked to open on,
// else the session that has waited on A longest, else the main harness over
// the tab it would have opened on. It happens once, with the first tabs
// the window gets: a reconnect or a later list changes nothing.

// startTab is the tab a new window opens on as its first tabs come, "" for
// a later list or when nothing waits on A. The main harness opens then,
// unless there's none yet or A has already asked for a new tab.
func (m *Model) startTab() string {
	openOn, first := m.openOn, m.starting
	m.openOn, m.starting = "", false
	if openOn != "" && m.isTab(openOn) {
		return openOn
	}
	if !first {
		return ""
	}
	if waiting := m.waitingOrder(); len(waiting) > 0 {
		return waiting[0]
	}
	m.startHarness = m.pendingNew == 0 && m.topHarnessID() != ""
	return ""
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
