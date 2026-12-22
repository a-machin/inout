package app

// This file is the last lines of sessions the window isn't showing, which
// peek and the overview's cards draw. They're asked for as history, plain,
// so nothing is resized, focused or marked read, and asked again every couple
// of seconds only while something on screen shows them.

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	snapAsk   = "snap-" // starts the id of every ask for a snapshot
	snapLines = 80      // how many lines from the bottom are asked for
	snapEvery = 2 * time.Second
)

// snapshots is what the window holds of the sessions it has asked about.
type snapshots struct {
	lines   map[string][]string // each tab's last lines, the trailing blank ones off
	asked   map[string]snapWait // the ask each tab waits on
	seq     int
	ticking bool // snapTickMsg is on its way
}

// snapWait is an ask not answered yet: of how many lines there are, or,
// sized, of the last of them.
type snapWait struct {
	id    string
	sized bool
}

type snapTickMsg struct{}

// snapshotter is a float that shows snapshots: snapshotTabs is the tabs
// whose are on screen.
type snapshotter interface {
	snapshotTabs(m *Model) []string
}

// snapsWanted is the tabs whose snapshots are on screen.
func (m *Model) snapsWanted() []string {
	if s, ok := m.shell.float.(snapshotter); ok && m.link == linkUp {
		return s.snapshotTabs(m)
	}
	return nil
}

// askSnap asks tab how many lines it has, which snapReply follows with the
// ask for the last of them.
func (m *Model) askSnap(tab string, from, count int) {
	m.snaps.seq++
	id := snapAsk + strconv.Itoa(m.snaps.seq)
	if m.snaps.asked == nil {
		m.snaps.asked = map[string]snapWait{}
	}
	m.snaps.asked[tab] = snapWait{id: id, sized: count > 0}
	m.send(protocol.Message{Type: protocol.TypeHistory, ID: id, Tab: tab, From: from, Count: count, Plain: true})
}

// snapTick asks for what has just come on screen, and has the rest asked
// again while anything is.
func (m *Model) snapTick() tea.Cmd {
	wanted := m.snapsWanted()
	for _, tab := range wanted {
		if _, held := m.snaps.lines[tab]; !held && m.snaps.asked[tab].id == "" {
			m.askSnap(tab, 0, 0)
		}
	}
	if len(wanted) == 0 {
		// What's held goes stale once nothing shows it.
		m.snaps.lines, m.snaps.asked = nil, nil
		return nil
	}
	if m.snaps.ticking {
		return nil
	}
	m.snaps.ticking = true
	return tea.Tick(snapEvery, func(time.Time) tea.Msg { return snapTickMsg{} })
}

// snapAgain is the tick: everything on screen is asked for again.
func (m *Model) snapAgain() {
	m.snaps.ticking = false
	for _, tab := range m.snapsWanted() {
		m.askSnap(tab, 0, 0)
	}
}

// snapReply takes the answer to one of the asks.
func (m *Model) snapReply(msg protocol.Message) {
	wait := m.snaps.asked[msg.Tab]
	if wait.id != msg.ID {
		return // nothing shows it any more, or a newer ask is out
	}
	if !wait.sized && msg.Total > 0 {
		// From is the first line the tab holds.
		from := msg.From + max(msg.Total-snapLines, 0)
		m.askSnap(msg.Tab, from, msg.From+msg.Total-from)
		return
	}
	delete(m.snaps.asked, msg.Tab)
	var lines []string
	for _, l := range msg.PlainLines {
		// Made safe to draw with its indent kept.
		lines = append(lines, strings.TrimPrefix(cleanWhole("|"+l.Text), "|"))
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if m.snaps.lines == nil {
		m.snaps.lines = map[string][]string{}
	}
	m.snaps.lines[msg.Tab] = lines
}
