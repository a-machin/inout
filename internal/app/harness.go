package app

// This file is which tabs are the harnesses, and the server's answers about
// the main one. It shows in the global float (floatscope.go), and a project's
// in that project's. Their rows, and a project's key, show them in the main
// area (places.go). Opening the main one asks the server for it: the server
// may start it fresh first, and only says which tab it is once it's ready to
// show.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// harnessStarting is the line a float shows, and the bottom bar says, until
// the server says the main harness is ready, which can take a few seconds when
// it starts fresh.
const harnessStarting = "Starting the harness…"

// mainAgentID is the window's project's main agent tab, "" outside a project
// or when the project has none.
func (m *Model) mainAgentID() string { return m.mainAgentOf(m.project) }

// mainAgentOf is project's main agent tab, which is its harness, "" when it
// has none or project is "".
func (m *Model) mainAgentOf(project string) string {
	if project == "" {
		return ""
	}
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID != "" && t.ProjectID == project && t.Key == "main" }); i >= 0 {
		return m.allTabs[i].ID
	}
	return ""
}

// topHarnessID is the main harness's tab, "" when there is none yet.
func (m *Model) topHarnessID() string {
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.Role == "harness" }); i >= 0 {
		return m.allTabs[i].ID
	}
	return ""
}

// mainHarnessUp reports whether the open float shows the main harness.
func (m *Model) mainHarnessUp() bool {
	scope, tab, ok := m.ScopeOpen()
	return ok && scope == GlobalFloat && tab == "harness"
}

// harnessArrived is the server's answer to a harness message: the harness
// is ready, and is tab msg.Tab. An answer for a harness A has since closed
// or swapped away from shows nothing.
func (m *Model) harnessArrived(msg protocol.Message) {
	if m.fixedCame(msg.ID, msg.Tab) {
		return // it's in the main area
	}
	if msg.Tab == "" {
		m.harnessRefused(msg.ID) // nothing to show
		return
	}
	if s := m.spaceWaitsOn(msg.ID); s != nil {
		s.harnessCame(m, msg.Tab)
		return
	}
	if !m.scopeArrived(msg.ID, msg.Tab) {
		// The server counts it as shown from its answer: say it isn't.
		m.sendShow()
	}
}

// harnessRefused closes the float that asked for the harness with id, which
// the server couldn't open (the bottom bar says why), or the floating space
// waiting on it.
func (m *Model) harnessRefused(id string) {
	if m.fixedRefused(id) {
		return
	}
	m.floatSpaceRefused(id)
	m.scopeRefused(id)
}
