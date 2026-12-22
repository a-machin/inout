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

// noClaude reports whether f shows the notes, the forum, the board or a
// plugin's tab: what Claude or a plugin asks A over one of them has nothing to
// do with it.
func (f *scopeFloat) noClaude(m *Model) bool {
	t, _ := f.named(m, f.on)
	return t.plugin != "" || f.onNotes() || f.scope == ProjectFloat && (f.on == protocol.TypeForum || f.on == protocol.TypeBoard)
}

// midNote reports whether A has typed in one of the tabs noClaude names in the
// float within typingFor, so that a pop-up waits: it would take the rest.
func (m *Model) midNote() bool {
	f := m.openScope()
	return f != nil && f.noClaude(m) && m.midTyping()
}

// keepNote keeps msg, a key or a paste, for project's notes, ask being the
// message that asked for them, "" when they're listed and still to be brought
// back. Once they're there it's sent, though the server's answer is still to
// come.
func (m *Model) keepNote(project, ask string, msg protocol.Message) {
	if id := m.fixedTab(project, protocol.TypeNotes); id != "" && !m.isReturning(id) {
		msg.Tab = id
		m.send(msg)
		return
	}
	i := slices.IndexFunc(m.keptNotes, func(k keptNotes) bool { return k.project == project })
	if i < 0 {
		i = len(m.keptNotes)
		m.keptNotes = append(m.keptNotes, keptNotes{project: project})
	}
	k := &m.keptNotes[i]
	k.ask, k.msgs = ask, append(k.msgs, msg)
}

// sendKeptNotes follows a new list of tabs: notes that are there now get what
// was kept for them. Any that were being brought back and weren't after all are
// asked for, so A has them, or hears why not.
func (m *Model) sendKeptNotes() {
	for i := range m.keptNotes {
		if k := &m.keptNotes[i]; m.fixedTab(k.project, protocol.TypeNotes) != "" {
			k.ask = "" // it's done: should they go now, they're asked for again
		}
	}
	m.keptNotes = slices.DeleteFunc(m.keptNotes, func(k keptNotes) bool {
		id := m.fixedTab(k.project, protocol.TypeNotes)
		if id == "" || m.isReturning(id) {
			return false
		}
		for _, msg := range k.msgs {
			msg.Tab = id
			m.send(msg)
		}
		return true
	})
	m.askKeptNotes(func(k keptNotes) bool {
		shown := slices.ContainsFunc(m.scopesUp(), func(f *scopeFloat) bool { return f.onNotes() && f.project == k.project })
		return k.ask == "" && !shown && m.fixedTab(k.project, protocol.TypeNotes) == ""
	})
}

// askKeptNotes asks again for the notes something is kept for, those that
// lost reports as not coming. A float showing them asks itself (askEnded).
func (m *Model) askKeptNotes(lost func(keptNotes) bool) {
	for i := range m.keptNotes {
		k := &m.keptNotes[i]
		if !lost(*k) {
			continue
		}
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
		for i := range m.keptNotes {
			if k := &m.keptNotes[i]; f.onNotes() && k.project == f.project {
				k.ask = f.ask // so a refusal says what was typed is kept
			}
		}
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
