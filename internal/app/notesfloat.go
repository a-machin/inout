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
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// notesSpace is the notes plugin's space with the project's notes in it. An
// old notes tab, which has one session's note open in nvim, is of the space
// notes.notes, so it's never taken for this.
const notesSpace = "notes.project"

// typedNotes is what A typed in project's notes and closed them before their
// tab came. harness is the id of the harness message their tab waits on, ""
// once it has been asked for.
type typedNotes struct {
	project, harness string
	msgs             []protocol.Message
}

// toggleNotes is the notes key and the palette's row: it closes
// the notes when they're the open float, and otherwise opens the window's
// project's in place of any other float.
func (m *Model) toggleNotes() tea.Cmd {
	if f := m.openSpaceFloat(); f != nil && f.kind == spaceNotes {
		return m.CloseFloat()
	}
	m.openNotes()
	return nil
}

// openNotes opens the notes of the window's project. A tab has to own them,
// so a project with no tabs has none to open, and at the top level with no
// tabs the server is asked for the main harness first.
func (m *Model) openNotes() {
	m.spaceOver = nil
	owner := m.notesOwner(m.project)
	if owner == "" && m.project != "" {
		m.notice = m.projectName(m.project) + " has no sessions yet, so it has no notes to open."
		return
	}
	m.openSpaceOf(owner, notesSpace)
	if f := m.openSpaceFloat(); f != nil && f.kind == spaceNotes && owner == "" {
		m.harnessSeq++
		f.harness = "harness-" + strconv.Itoa(m.harnessSeq)
		m.send(protocol.Message{Type: protocol.TypeHarness, ID: f.harness})
	}
}

// notesOwner is the tab project's notes belong to ("" for the top level):
// the one that has them already, else the main agent or at the top level the
// harness, else the first tab there, as the editor finds the project's notes
// from any of its tabs. It's never the open one: asked for again before
// their tab has come, from another session or window, they'd be in two
// editors. It's "" in a project with no tabs.
func (m *Model) notesOwner(project string) string {
	if t, ok := m.notesTab(project); ok {
		return t.FloatOf
	}
	main := m.mainAgentOf(project)
	if project == "" {
		main = m.topHarnessID()
	}
	if main != "" {
		return main
	}
	i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return m.projectOf(t.ID) == project })
	if i < 0 {
		return ""
	}
	return m.allTabs[i].ID
}

// notesTab is the tab with project's notes open, whichever of the project's
// tabs it belongs to.
func (m *Model) notesTab(project string) (protocol.TabInfo, bool) {
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool {
		return spaceID(t) == notesSpace && m.isTab(t.FloatOf) && m.projectOf(t.FloatOf) == project
	})
	if i < 0 {
		return protocol.TabInfo{}, false
	}
	return m.floats[i], true
}

// notesAgainAfter is how long the notes have to have been open for since
// they last opened again by themselves to do so again: an editor that can't
// run would be started for ever.
const notesAgainAfter = 10 * time.Second

// notesGone follows a new list of tabs for notes s, and reports whether
// they're to close. They take their tab once it's there. When it goes, or
// its owner ends or moves to another project, they open again in the
// project's next owner: A may be typing, and the rest would go to the
// session underneath. What's typed meanwhile waits for them.
func (m *Model) notesGone(s *spaceFloat) bool {
	if s.harness != "" {
		return false // their owner is still to come
	}
	if t, ok := m.notesTab(s.project); ok && (s.tab == "" || s.tab == t.ID) {
		s.tab, s.owner = t.ID, t.FloatOf
		return false
	}
	stays := m.isTab(s.owner) && m.projectOf(s.owner) == s.project
	if s.tab == "" && stays {
		return false // asked for already
	}
	owner := m.notesOwner(s.project)
	if owner == "" {
		name := "the top level"
		if s.project != "" {
			name = m.projectName(s.project)
		}
		typed := "saved"
		if s.tab == "" && len(m.floatHeld) > 0 {
			typed = "kept for when they next open" // see keepTyped
		}
		m.notice = "The notes closed, as " + name + " has no sessions now. What you typed is " + typed + "."
		return true
	}
	if stays {
		if !s.again.IsZero() && m.now().Sub(s.again) < notesAgainAfter {
			m.notice = "The notes closed, as their editor stopped. Open them again to see what was saved."
			return true
		}
		s.again = m.now()
	} else {
		s.again = time.Time{} // they closed for their owner, not by themselves
	}
	if s.tab != "" && m.shell.float == Float(s) {
		m.leaveCopy() // it was of the old editor's screen
	}
	s.tab, s.owner = "", owner
	if t, ok := m.notesTab(s.project); ok {
		s.tab = t.ID
		return false
	}
	m.askSpace(s)
	return false
}

// notesTitle is the title of project's notes.
func (m *Model) notesTitle(project string) string {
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
	// The project is the one they opened for: their owner may have gone.
	if f.tab == "" && len(m.floatHeld) > 0 {
		m.notesTyped = append(m.notesTyped, typedNotes{project: f.project, harness: f.harness, msgs: m.floatHeld})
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
