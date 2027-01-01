package app

// This file is the mouse outside the tab's terminal. The blocks' own clicks
// and drags are shellmouse.go's, the terminal's copy mode's (selection.go).

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// mouse handles a press, drag and release: in a pop-up it picks a row, or
// presses one of its hints in the bottom bar; a press anywhere else is the
// shell's (shellPress: it focuses the block it's in, runs a bottom bar hint);
// motion and the release go to the block the press went to; and in the tab's
// terminal it is the program's when that tracks the mouse (progmouse.go),
// else copy mode's drag-select.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	switch e := msg.(type) {
	case tea.MouseMotionMsg:
		if e.Button != tea.MouseNone {
			m.pressMoved(e.X, e.Y)
		}
	case tea.MouseReleaseMsg:
		m.pressMoved(e.X, e.Y)
	}
	if m.afterAnswer(msg) {
		return nil
	}
	if asked := m.confirm; asked != nil {
		defer func() {
			if m.confirm != asked {
				m.clickedAt, m.deadPress = m.now(), true
			}
		}()
	}
	c, press := msg.(tea.MouseClickMsg)
	if e := m.waitingEditor(); press && e != nil {
		waits := e.waits
		defer func() {
			if e.step == keyWait && e.waits == waits {
				e.back() // a click anywhere stops it, unless it asked for another key
			}
		}()
	}
	if press {
		// The last press's release never came: this is a new press.
		m.endDrag()
		m.endProgPress()
	} else if m.progPress != nil {
		m.progPressTo(msg)
		return nil
	} else if m.shell.drag != BlockNone {
		return m.dragTo(msg)
	}
	e := msg.Mouse()
	if press && m.overPrefixMenu(e.X, e.Y) {
		m.deadPress = true // and what follows it
		return nil
	}
	if press && e.Button == tea.MouseLeft {
		if m.popupMode() && within(m.shellLayout().Bar, c.X, c.Y) {
			// The bottom bar shows the pop-up's hints: a click on one is its
			// key, and one beside them isn't a click outside the pop-up.
			return m.barPress(c.X)
		}
		if cmd, handled := m.popupClick(c.X, c.Y); handled {
			return cmd
		}
	}
	if press && m.outsideBox(c.X, c.Y) {
		return m.pressOutside(c)
	}
	if press && (m.holdUnsplit(c) || m.holdEdge(c)) {
		return nil // while arranging too, for its release
	}
	if m.popupMode() {
		return nil
	}
	if press && e.Button == tea.MouseRight {
		if cmd, on := m.rightPress(c); on {
			return cmd
		}
	}
	if press {
		if cmd, on := m.topPress(c); on {
			return cmd // what's open stays, unless the button is its own
		}
	}
	if cmd, handled := m.overlayMouse(msg); handled {
		return cmd // an overlay's own, and the float under it stays
	}
	if press && m.holdPress(c) {
		return nil // for its release, or a drag
	}
	return m.mouseUnder(msg)
}

// outsideBox reports whether a press at x, y is outside the box that's open, the
// prefix menu or else a float, so closing that is all it does and nothing there
// lights. The two bars and what floats over everything still take theirs. The
// Changes page is no box: the columns beside it are in use, so a press there
// closes it and goes on.
func (m *Model) outsideBox(x, y int) bool {
	sh, f := m.shellLayout(), m.shell.float
	menu := m.mode == modePrefix && m.popupShown
	if !menu && (f == nil || m.onChanges() || within(m.slotRect(f), x, y)) {
		return false
	}
	if m.popupMode() || m.overPrefixMenu(x, y) || within(sh.Top, x, y) || within(sh.Bar, x, y) {
		return false
	}
	return !slices.ContainsFunc(m.shell.overlays, func(o Overlay) bool { return within(m.overlayRect(o), x, y) })
}

// pressOutside is press c outside the box that's open, which closes the top one
// and does no more.
func (m *Model) pressOutside(c tea.MouseClickMsg) tea.Cmd {
	m.deadPress = true // and what follows it
	if m.mode == modePrefix && m.popupShown {
		m.prefixOver()
		return nil
	}
	m.prefixOver()
	cmd, _ := m.floatMouse(c)
	return cmd
}

// mouseUnder is mouse for what's under the pop-ups and overlays: the float,
// then the blocks and the terminal.
func (m *Model) mouseUnder(msg tea.MouseMsg) tea.Cmd {
	c, press := msg.(tea.MouseClickMsg)
	var closed tea.Cmd
	if m.shell.float != nil && press && c.Button == tea.MouseLeft && within(m.shellLayout().Bar, c.X, c.Y) {
		// The bottom bar shows the float's hints: a click on one runs it,
		// and the float stays up unless the action closes it.
		return m.bottomPress(c)
	}
	if m.shell.float != nil {
		cmd, handled := m.floatMouse(msg)
		if handled {
			return cmd
		}
		if m.shell.float != nil {
			return cmd // the float it was over is up: nothing behind that gets it
		}
		closed = cmd // a press beside Changes closed it: on as if it weren't up
	}
	if press {
		if cmd, handled := m.shellPress(c); handled {
			return tea.Batch(closed, cmd)
		}
	}
	m.termMouse(msg)
	return closed
}

// offerTop is the rows of an offer's box over its choices: the border, the
// path and a blank one, and the line number's when it has one.
func (m *Model) offerTop() int {
	if m.offer.line > 0 {
		return 4
	}
	return 3
}

// afterAnswer reports whether the mouse does nothing: the rest of a click that
// has just answered a y/n question or taken a pane out of its split, any press
// within doubleClick of it, and the second press of a double click on what the
// first put there (changedUnder), each with what follows it.
func (m *Model) afterAnswer(msg tea.MouseMsg) bool {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		m.deadPress = !m.clickedAt.IsZero() && m.now().Sub(m.clickedAt) < doubleClick
		last := m.pressed.at
		if m.changedUnder(msg) {
			m.deadPress = true
		}
		if m.mode == modeConfirm && m.confirm.asked != "" && !last.IsZero() && !last.After(m.confirm.opened) && m.now().Sub(last) < doubleClick {
			m.deadPress = true // the second of a double-click that a command's question opened in the middle of
		}
		return m.deadPress
	case tea.MouseReleaseMsg:
		dead := m.deadPress
		m.deadPress = false
		return dead
	}
	return m.deadPress
}

// overPrefixMenu reports whether x, y is on the prefix menu, which takes the
// mouse there so nothing it covers does.
func (m *Model) overPrefixMenu(x, y int) bool {
	if m.mode != modePrefix || !m.popupShown {
		return false
	}
	px, py, w, h := m.popupRect()
	return within(Rect{X: px, Y: py, W: w, H: h}, x, y)
}

// popupMode reports whether a pop-up that takes every key and click is up.
func (m *Model) popupMode() bool {
	switch m.mode {
	case modeOffer, modePluginPopup, modeTabHistory, modeOpened, modeProjectPicker, modeAgentPicker, modePluginList, modePluginInput, modeConfirm, modePins, modeSplitSide, modeCard, modeArrange, modeGrab, modeCopyMenu:
		return true
	}
	return false
}

// popupClick is a click while a pop-up shows: a row of an offer's pop-up
// picks it, as its key would. handled is false when the click is for a
// float, the bottom bar or a block.
func (m *Model) popupClick(x, y int) (cmd tea.Cmd, handled bool) {
	m.clicking = true
	defer func() { m.clicking = false }()
	switch m.mode {
	case modeOffer:
		box := m.offerBox()
		bx, by := m.centred(box)
		first := by + m.offerTop()
		if j := y - first; j >= 0 && j < len(offerChoices) && x > bx && x < bx+lipgloss.Width(box)-1 {
			return m.offerKey(offerChoices[j].key), true
		}
		return nil, true
	case modeTabHistory:
		m.tabHistoryClick(x, y)
		return nil, true
	case modeOpened:
		return m.openedClick(x, y), true
	case modeAgentPicker:
		m.agentPickerClick(x, y)
		return nil, true
	case modeProjectPicker:
		m.pickerClick(x, y)
		return nil, true
	case modePluginList:
		m.pluginListClick(x, y)
		return nil, true
	case modePluginInput:
		return nil, true // the field waits for its own keys, as the rename does
	case modeCard:
		return m.cardClick(x, y), true
	case modeGrab:
		m.leaveGrab() // a click anywhere puts the letters away, and does no more
		return nil, true
	case modeCopyMenu:
		m.copyMenuClick(x, y)
		return nil, true
	case modePins:
		m.pinsClick(x, y)
		return nil, true
	case modePluginPopup:
		if j := m.popupChoiceAt(x, y); j >= 0 {
			return m.pluginPopupKey(m.pluginPop.choices[j].Key), true
		}
		return nil, true
	case modeConfirm:
		// A click on an answer is its key, and one outside the box says no.
		// Anywhere else on it does nothing.
		box := m.confirmBox()
		bx, by := m.centred(box)
		w, h := lipgloss.Width(box), lipgloss.Height(box)
		if x < bx || x >= bx+w || y < by || y >= by+h {
			if m.confirm.asked != "" {
				return nil, true // a stray click is no answer
			}
			return m.confirmKey("n"), true
		}
		if k := m.confirmAnswerAt(box, bx, by, x, y); k != "" {
			if m.confirm.asked != "" {
				cmd := m.answerAsk(k) // no wait, as a click on it can't be typing
				if k == "v" {
					m.clickedAt = m.now() // the answers have moved, so a second click could be on one
				}
				return cmd, true
			}
			return m.confirmKey(k), true
		}
		return nil, true
	}
	return nil, false
}
