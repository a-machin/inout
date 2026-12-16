package app

// This file is the project's notes, forum and board in its float
// (floatscope.go). Each is the tab that a project's key goes to in the main
// area (places.go), so it's as A left it in either. The server opens one that
// isn't there without moving the window, and one whose program stops while it
// shows is asked for again. Esc in the notes closes the float. In the forum
// and the board it's the program's, which says when it had no use for it. What
// A types in the notes before they're there is kept for them, wherever A goes.

import (
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// askAgainAfter is how long a tab has to have been there for, since it was
// last asked for again by itself, to be asked for again: a program that can't
// run would be started for ever.
const askAgainAfter = 10 * time.Second

// keptNotes is what A has typed for project's notes before their tab was
// there. ask is the id of the last message asking for that tab.
type keptNotes struct {
	project, ask string
	msgs         []protocol.Message
}

// fixedFloatTab is the tab of a project's float that shows its tab of kind,
// which is also the type of the message asking for that.
func fixedFloatTab(kind, mark, title string, key keys.Action) FloatTab {
	return FloatTab{Name: kind, Mark: mark, Title: title, Key: key,
		Find: func(m *Model, project string) string { return m.fixedTab(project, kind) },
		Ask: func(m *Model, project, id string) {
			m.send(protocol.Message{Type: kind, ID: id, Project: project, Stay: true})
		}}
}

// onNotes reports whether f shows the notes, there or still to come.
func (f *scopeFloat) onNotes() bool { return f.scope == ProjectFloat && f.on == protocol.TypeNotes }

// noClaude reports whether f shows the notes, the forum or the board: what
// Claude or a plugin asks A over one of them has nothing to do with it.
func (f *scopeFloat) noClaude() bool {
	return f.onNotes() || f.scope == ProjectFloat && (f.on == protocol.TypeForum || f.on == protocol.TypeBoard)
}

// midNote reports whether A has typed in the notes, the forum or the board in
// the float within typingFor, so that a pop-up waits: it would take the rest.
func (m *Model) midNote() bool {
	f := m.openScope()
	return f != nil && f.noClaude() && m.midTyping()
}

// keepNote keeps msg, a key or a paste, for the notes f waits for. Once
// they're listed it's sent, though the server's answer is still to come.
func (m *Model) keepNote(f *scopeFloat, msg protocol.Message) {
	if id := f.found(m); id != "" {
		msg.Tab = id
		m.send(msg)
		return
	}
	i := slices.IndexFunc(m.keptNotes, func(k keptNotes) bool { return k.project == f.project })
	if i < 0 {
		i = len(m.keptNotes)
		m.keptNotes = append(m.keptNotes, keptNotes{project: f.project})
	}
	k := &m.keptNotes[i]
	k.ask, k.msgs = f.ask, append(k.msgs, msg)
}

// sendKeptNotes follows a new list of tabs: notes that are there now get what
// was kept for them.
func (m *Model) sendKeptNotes() {
	m.keptNotes = slices.DeleteFunc(m.keptNotes, func(k keptNotes) bool {
		id := m.fixedTab(k.project, protocol.TypeNotes)
		if id == "" {
			return false
		}
		for _, msg := range k.msgs {
			msg.Tab = id
			m.send(msg)
		}
		return true
	})
}

// askKeptNotes asks again for the notes something is kept for: the server
// that was asked has gone.
func (m *Model) askKeptNotes() {
	for i := range m.keptNotes {
		k := &m.keptNotes[i]
		k.ask = m.scopeAsk(protocol.TypeNotes)
		m.send(protocol.Message{Type: protocol.TypeNotes, ID: k.ask, Project: k.project, Stay: true})
	}
}

// saysKept adds to the notice, which is why the notes didn't come, that what
// A typed for them is kept, when ask was for notes with something kept.
func (m *Model) saysKept(ask string) {
	if slices.ContainsFunc(m.keptNotes, func(k keptNotes) bool { return k.ask == ask }) {
		m.notice = strings.TrimSuffix(m.notice, ".") + ". What you typed is kept for when they next open."
	}
}

// askEnded asks again for the tab showing in a float when it has ended by
// itself. A second time within askAgainAfter the float closes instead.
func (m *Model) askEnded() {
	for _, f := range m.scopesUp() {
		t, _ := f.named(m, f.on)
		if t.Ask == nil || f.tab != "" || f.ask != "" {
			continue
		}
		if at, again := f.again[f.on]; again && m.now().Sub(at) < askAgainAfter {
			m.notice = t.Title + " closed, as its program stopped"
			if f.onNotes() {
				m.notice = "The notes closed, as their editor stopped. Open them again to see what was saved."
			}
			m.takeDownFloats(func(x Float) bool { return x == Float(f) })
			continue
		}
		if f.again == nil {
			f.again = map[string]time.Time{}
		}
		f.again[f.on] = m.now()
		f.ask = m.scopeAsk(f.on)
		t.Ask(m, f.project, f.ask)
	}
}

// escUnused is the server saying that the program in tab had no use for the
// esc A pressed there. With the tab showing in the open float, and nothing
// pressed in it since, that closes the float.
func (m *Model) escUnused(tab string) {
	if f := m.openScope(); f != nil && tab != "" && f.tab == tab && f.esc {
		m.CloseFloat()
	}
}
