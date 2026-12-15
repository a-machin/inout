package app

// This file is the notes as a float (ctrl+shift+e): the project's notes and
// A's own, in the notes editor, over the terminal area. They're a space of
// the notes plugin (spacefloat.go) that belongs to the project rather than a
// session, so they're the same wherever A is in it. Esc is the window's: it
// closes them, as their key and a click outside do. The editor keeps running
// and saves as A types, and what's typed before it's there is kept for it.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// notesSpace is the notes plugin's space with the notes editor in it, and
// notesEditor the end of the command that runs it.
const (
	notesSpace  = "notes.notes"
	notesEditor = " notes notebook"
)

// typedNotes is what A typed in project's notes and closed them before their
// tab came. harness is the id of the harness message their tab waits on, ""
// once it has been asked for.
type typedNotes struct {
	project, harness string
	msgs             []protocol.Message
}

// toggleNotes is the notes key, and the notes plugin's command: it closes
// the notes when they're the open float, and otherwise opens the window's
// project's in place of any other float.
func (m *Model) toggleNotes() tea.Cmd {
	if f := m.openSpaceFloat(); f != nil && f.kind == spaceNotes {
		return m.CloseFloat()
	}
	m.openNotes()
	return nil
}

// openNotes opens the notes of the window's project, or the top level's in a
// project with no tabs, as a tab has to own them. With no tab for those
// either the server is asked for the main harness first.
func (m *Model) openNotes() {
	m.spaceOver = nil
	owner := m.notesOwner(m.project)
	m.openSpaceOf(owner, notesSpace)
	f := m.openSpaceFloat()
	if f == nil || f.kind != spaceNotes {
		return // no room
	}
	if m.project != "" && m.projectOf(owner) != m.project {
		m.notice = m.projectName(m.project) + " has no sessions yet, so these are the top level's notes."
	}
	if owner == "" {
		m.harnessSeq++
		f.harness = "harness-" + strconv.Itoa(m.harnessSeq)
		m.send(protocol.Message{Type: protocol.TypeHarness, ID: f.harness})
	}
}

// notesOwner is the tab project's notes belong to ("" for the top level):
// the one that has them already, else the main agent or at the top level the
// harness, else the open session or any other tab there. The editor finds
// the project's notes from any of its tabs, so one with an old notes tab,
// which the server would open instead, is passed over. In a project with no
// tabs it's the main harness, "" when there's none.
func (m *Model) notesOwner(project string) string {
	if t, ok := m.notesTab(project); ok {
		return t.FloatOf
	}
	main := m.mainAgentOf(project)
	if project == "" {
		main = m.topHarnessID()
	}
	tabs := []string{main, m.focused}
	for _, t := range m.allTabs {
		tabs = append(tabs, t.ID)
	}
	tabs = slices.DeleteFunc(tabs, func(id string) bool { return !m.isTab(id) || m.projectOf(id) != project })
	for _, id := range tabs {
		if !slices.ContainsFunc(m.floats, func(t protocol.TabInfo) bool { return t.FloatOf == id && oldNotes(t) }) {
			return id
		}
	}
	if len(tabs) > 0 {
		return tabs[0]
	}
	return m.topHarnessID()
}

// oldNotes reports whether t is a notes tab from before the notes were the
// project's: it has one session's note open in nvim. A tab that has just
// come doesn't say what it runs yet.
func oldNotes(t protocol.TabInfo) bool {
	return spaceID(t) == notesSpace && t.Command != "" && !strings.HasSuffix(t.Command, notesEditor)
}

// notesTab is the tab with project's notes open, whichever of the project's
// tabs it belongs to.
func (m *Model) notesTab(project string) (protocol.TabInfo, bool) {
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool {
		return spaceID(t) == notesSpace && !oldNotes(t) && m.isTab(t.FloatOf) && m.projectOf(t.FloatOf) == project
	})
	if i < 0 {
		return protocol.TabInfo{}, false
	}
	return m.floats[i], true
}

// notesTitle is the title of the notes that belong to tab owner.
func (m *Model) notesTitle(owner string) string {
	project := m.projectOf(owner)
	if project == "" {
		return "Notes · ⌂ " + topLevelHeading
	}
	return "Notes · " + m.projectName(project)
}

// notesKey is the notes' key as the bottom bar writes keys.
func (m *Model) notesKey() string { return shortPrefixKey(m.keymap.KeyFor(keys.Notes)) }

// keepTyped keeps what A typed in notes f as they close before their tab
// has come.
func (m *Model) keepTyped(f *spaceFloat) {
	if f.tab == "" && len(m.floatHeld) > 0 {
		m.notesTyped = append(m.notesTyped, typedNotes{project: m.projectOf(f.owner), harness: f.harness, msgs: m.floatHeld})
	}
}

// sendTyped follows a new list of tabs: notes whose tab is there now get
// what was typed in them before A closed them.
func (m *Model) sendTyped() {
	m.notesTyped = slices.DeleteFunc(m.notesTyped, func(n typedNotes) bool {
		t, ok := m.notesTab(n.project)
		if !ok {
			return false
		}
		for _, msg := range n.msgs {
			msg.Tab = t.ID
			m.send(msg)
		}
		return true
	})
}

// notesHarnessCame is the main harness, tab id, being there for the notes
// that waited on harness message ask: their tab is asked for, closed or not.
// It reports whether any did.
func (m *Model) notesHarnessCame(ask, id string) bool {
	if ask == "" {
		return false
	}
	waited := false
	if f := m.openSpaceFloat(); f != nil && f.harness == ask {
		f.harness, f.owner, waited = "", id, true
		m.askSpace(f)
	}
	for i := range m.notesTyped {
		if n := &m.notesTyped[i]; n.harness == ask {
			n.harness, waited = "", true
			m.send(protocol.Message{Type: protocol.TypeNew, FloatOf: id, Space: notesSpace})
		}
	}
	return waited
}

// notesHarnessRefused closes the notes that wait on harness message ask,
// which the server couldn't open (the bottom bar says why).
func (m *Model) notesHarnessRefused(ask string) {
	m.takeDownFloats(func(f Float) bool {
		s, is := f.(*spaceFloat)
		return is && ask != "" && s.harness == ask
	})
}
