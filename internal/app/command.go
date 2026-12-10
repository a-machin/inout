package app

// This file is c in the tab bar: a box over the dimmed screen holding the
// highlighted tab's whole running command, wrapped across as many rows as it
// needs, which y copies.

import (
	"strconv"

	"charm.land/lipgloss/v2"
)

// nothingRunning is what the command box says when nothing runs in the tab.
const nothingRunning = "Nothing is running in this tab"

// unreadableCommand is what the command box and tab popup say when the tab
// runs something whose command line InOut couldn't read.
const unreadableCommand = "Running a command InOut can't read"

// showCommand opens the command box for tab at.
func (m *Model) showCommand(at int) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	m.commandTab = m.tabs[at].ID
	m.mode = modeCommand
	m.startEaseIn()
}

// closeCommand takes the command box down, back to the tab bar.
func (m *Model) closeCommand() {
	m.commandTab = ""
	m.mode = modeTabBar
}

// shownCommand is the command the box shows, "" when nothing runs in the
// tab or it has closed.
func (m *Model) shownCommand() string {
	if i := m.tabIndex(m.commandTab); i >= 0 {
		return runningCommand(m.tabs[i])
	}
	return ""
}

// commandKey is a key while the command box shows: y copies the command
// (as any copy does, so a mouse copy is no longer offered for pinning) and
// closes the box, Esc or c closes it.
func (m *Model) commandKey(k string) {
	switch k {
	case "y":
		if c := m.shownCommand(); c != "" {
			m.writeClipboard(c)
		}
		m.closeCommand()
	case "esc", "c":
		m.closeCommand()
	}
}

// commandBox draws the command box: titled with the tab's number and
// name, the command wrapped to the box, then its keys.
func (m *Model) commandBox() string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	text, muted, keyStyle := base.Foreground(t.Text), base.Foreground(t.Muted), base.Foreground(t.Accent).Bold(true)
	tabW, tabH := m.tabArea()
	wrap := min(popupBodyWidth, max(tabW-4, 1))
	title := " Command "
	if i := m.tabIndex(m.commandTab); i >= 0 {
		title = " " + strconv.Itoa(m.tabNumber(m.tabs[i].ID)) + " " + cleanLine(m.tabs[i].Name) + " "
	}
	command := m.shownCommand()
	var rows []string
	if command == "" {
		say := nothingRunning
		if i := m.tabIndex(m.commandTab); i >= 0 && m.tabs[i].Running {
			say = unreadableCommand
		}
		rows = bodyRows(say, muted, wrap, tabH-4)
		rows = append(rows, keyStyle.Render("esc")+muted.Render(" close"))
	} else {
		rows = bodyRows(command, text, wrap, tabH-4)
		rows = append(rows, keyStyle.Render("y")+muted.Render(" copy   ")+keyStyle.Render("c / esc")+muted.Render(" close"))
	}
	return m.raisedBox(title, "", rows)
}

// commandClick is a click while the command box shows: outside it closes
// the box, on it does nothing.
func (m *Model) commandClick(x, y int) {
	box := m.commandBox()
	bx, by := m.centred(box)
	if x < bx || x >= bx+lipgloss.Width(box) || y < by || y >= by+lipgloss.Height(box) {
		m.closeCommand()
	}
}
