package app

// This file is a plugin's input: a line of text the plugin asks for, typed
// in InOut's own text field (the rename's, vim modes and all) in a box
// dropped from the top centre of the tab area as the lists are. It shows
// while the window is on the input's tab; the prefix gets past it, and it
// waits, text kept, until the window comes back.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/unseen"
)

// pluginInput is a plugin's input, showing or waiting: the field keeps
// what A typed while it waits. command is the plugin command that asked
// for it, whose key after the prefix closes it ("" for none).
type pluginInput struct {
	id, tab, title, command string
	plugin                  string // whose it is
	input                   *Input
}

// inputArrived takes a plugin's input from the server, to show when the
// window is on its tab. One already here (showing or waiting) is kept as
// it is, so the server sending it again on each arrival loses nothing.
func (m *Model) inputArrived(msg protocol.Message) {
	if m.plugInput != nil && m.plugInput.id == msg.ID {
		return
	}
	if slices.ContainsFunc(m.plugInputs, func(p *pluginInput) bool { return p.id == msg.ID }) {
		return
	}
	text, hidden := noneHidden(msg.Text) // said over the box, as what's in it is sent
	m.plugInputs = append(m.plugInputs, &pluginInput{id: msg.ID, tab: msg.Tab, plugin: msg.Plugin, title: cleanLine(msg.Title) + unseen.Note(hidden),
		command: msg.Name, input: NewInput(claude.OneLine(text), m.set.Vim)})
}

// inputCloseArrived drops input id, showing or waiting: it was answered in
// another window, replaced, or its plugin stopped.
func (m *Model) inputCloseArrived(id string) {
	m.plugInputs = slices.DeleteFunc(m.plugInputs, func(p *pluginInput) bool { return p.id == id })
	if m.plugInput != nil && m.plugInput.id == id {
		m.closePluginInput()
	}
}

// syncPluginInput shows the next input for the focused tab when nothing
// else is up, after every update. One showing goes back to waiting when
// the window is moved off its tab.
func (m *Model) syncPluginInput() {
	if m.mode == modePluginInput && m.plugInput.tab != m.focused {
		m.putInputBack()
	}
	if m.mode != modeTab || m.link != linkUp {
		return
	}
	i := slices.IndexFunc(m.plugInputs, func(p *pluginInput) bool { return p.tab == m.focused && !m.boxWaits(p.plugin) })
	if i < 0 {
		return
	}
	m.plugInput = m.plugInputs[i]
	m.plugInputs = slices.Delete(m.plugInputs, i, i+1)
	by := m.asking()
	m.openedItself(`"`+m.plugInput.title+`"`, by.enter || by.plugin != "" && by.plugin == m.plugInput.plugin)
	m.mode, m.popupShown = modePluginInput, false
}

// putInputBack puts the input showing back to waiting, first in line.
func (m *Model) putInputBack() {
	m.plugInputs = append([]*pluginInput{m.plugInput}, m.plugInputs...)
	m.closePluginInput()
}

// closePluginInput takes the input down.
func (m *Model) closePluginInput() {
	m.plugInput = nil
	if m.mode == modePluginInput {
		m.mode = modeTab
	}
}

// pluginInputKey is a key while the input shows: the rename's keys, Enter
// sending the text (blank is cancelled) and Esc cancelling. The prefix
// always gets past it: the input goes back to waiting and the next key
// moves on as after the prefix.
func (m *Model) pluginInputKey(k, text string) tea.Cmd {
	if k == m.keymap.Prefix() {
		m.putInputBack()
		return m.startPrefix()
	}
	switch m.plugInput.input.Feed(k, text) {
	case Accepted:
		v := m.plugInput.input.Value()
		m.answerInput(v, strings.TrimSpace(v) == "")
	case Cancelled:
		m.answerInput("", true)
	}
	return nil
}

// closeInputOf answers cancelled the input waiting on the focused tab that
// command asked for, as Esc would, reporting whether there was one. The
// prefix puts a showing input back to waiting, so this is the prefix then
// the key that opened the box: it closes it, as the same key closes a
// list, rather than running the command again.
func (m *Model) closeInputOf(command string) bool {
	i := slices.IndexFunc(m.plugInputs, func(p *pluginInput) bool { return p.command == command && p.tab == m.focused })
	if command == "" || i < 0 {
		return false
	}
	p := m.plugInputs[i]
	m.plugInputs = slices.Delete(m.plugInputs, i, i+1)
	m.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: p.id, Tab: p.tab, Cancelled: true})
	return true
}

// answerInput sends the answer and takes the input down.
func (m *Model) answerInput(text string, cancelled bool) {
	p := m.plugInput
	if cancelled {
		text = ""
	}
	m.closePluginInput()
	msg := protocol.Message{Type: protocol.TypeInputAnswer, ID: p.id, Tab: p.tab, Text: text, Cancelled: cancelled}
	if p.command == askCommand && !cancelled {
		m.sendForAsk(msg)
		return
	}
	m.send(msg)
}

// pluginInputBox draws the input as the settings page draws its text box,
// in a box dropped as the lists are, and where its top left goes. It is ""
// when the area has no room.
func (m *Model) pluginInputBox() (box string, x, y int) {
	p := m.plugInput
	if p == nil {
		return "", 0, 0
	}
	inner, ok := m.dropInner()
	if !ok {
		return "", 0, 0
	}
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	text, muted := base.Foreground(t.Text), base.Foreground(t.Muted)
	shown, _ := settingsInputView(p.input, inner)
	row := text.Render(shown)
	if m.set.Vim && p.input.Normal() {
		if tag := "normal"; ansi.StringWidth(shown)+len(tag)+2 <= inner {
			row += base.Render(strings.Repeat(" ", inner-ansi.StringWidth(shown)-len(tag))) + muted.Render(tag)
		}
	}
	return m.dropBox(" "+p.title+" ", inner, []string{fitStyled(row, inner, base)})
}

// pluginInputCursor is where the terminal's cursor goes: in the field.
func (m *Model) pluginInputCursor() *tea.Cursor {
	box, bx, by := m.pluginInputBox()
	if box == "" {
		return nil
	}
	inner, _ := m.dropInner()
	_, cur := settingsInputView(m.plugInput.input, inner)
	return tea.NewCursor(min(bx+2+cur, m.w-1), by+1)
}
