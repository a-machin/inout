package app

// This file is the mouse outside the tab's terminal: clicking a tab in the
// bar goes to it, dragging one up or down the bar moves it, and clicking a
// row in an offer's pop-up or the found list picks it as its key would.
// The terminal's own clicks are copy mode's (selection.go).

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// barDrag is a tab pressed in the bar, from the press until it is let go.
// It is a click unless it is let go on another tab.
type barDrag struct {
	id   string // the pressed tab
	over int    // the tab under the pointer: the dragged tab takes its place
}

type barLineKind int

const (
	rowName          barLineKind = iota // a tab's first row (its only row in the rail)
	rowDetail                           // a tab's second row in the full bar
	rowRule                             // the rail's rule before a new repo's first tab
	rowDrop                             // where the dragged tab will land
	rowHeading                          // the heading: the project's name, or "Top level"
	rowBack                             // "Back to top level", above a project's heading
	rowProject                          // a project's first row at the top level (its only row in the rail)
	rowProjectDetail                    // a project's second row in the full bar: its tab count
	rowSection                          // a section's heading, PROJECT or TABS, inside a project (full bar only)
	rowBreak                            // the empty row ending the Project section
)

// barLine is one row inside the bar's border: what it shows, for a tab's
// rows and a rule which tab (-1 for the heading, the Back row, a
// project's rows, a section's heading and the break), for a project's rows
// which project, and for a section's heading its words.
type barLine struct {
	tab     int
	kind    barLineKind
	project string
	section string
}

// The section headings inside a project: the forum and main agent under
// headingProject, everything else under headingTabs.
const (
	headingProject = "PROJECT"
	headingTabs    = "TABS"
)

// sectionLines is the rows drawn before entries[k] when the bar shows a
// project in sections (barOwn above 0) and top is the first entry shown:
// PROJECT before the first tab, and before the first tab under Tabs the
// break, then TABS. The break is left out when that tab is the first shown,
// and the rail, with no room for words, has the break alone.
func (m *Model) sectionLines(entries []barEntry, k, top int, rail bool) []barLine {
	if m.barOwn <= 0 || entries[k].project != "" {
		return nil
	}
	i := entries[k].tab
	var out []barLine
	switch {
	case i < m.barOwn:
		if k == 0 && !rail {
			out = append(out, barLine{tab: -1, kind: rowSection, section: headingProject})
		}
	case k == 0 || entries[k-1].project != "" || entries[k-1].tab < m.barOwn:
		if k > top {
			out = append(out, barLine{tab: -1, kind: rowBreak})
		}
		if !rail {
			out = append(out, barLine{tab: -1, kind: rowSection, section: headingTabs})
		}
	}
	return out
}

func (m *Model) tabIndex(id string) int {
	return slices.IndexFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == id })
}

// mouse handles a press, drag and release: in a pop-up it picks a row; a
// press anywhere else is the shell's (shellPress: it focuses the block
// it's in, runs a bottom bar hint); motion and the release go to the
// block the press went to; and in the tab's terminal it is the program's
// when that tracks the mouse (progmouse.go), else copy mode's drag-select.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	c, press := msg.(tea.MouseClickMsg)
	if press {
		// The last press's release never came: this is a new press.
		m.drag = nil
		m.shell.drag, m.shell.dragged = BlockNone, nil
		m.endProgPress()
	} else if m.progPress != nil {
		m.progPressTo(msg)
		return nil
	} else if m.shell.drag != BlockNone {
		return m.dragTo(msg)
	}
	e := msg.Mouse()
	if press && e.Button == tea.MouseLeft {
		if cmd, handled := m.popupClick(c.X, c.Y); handled {
			return cmd
		}
	}
	if m.mode == modeOffer || m.mode == modeFound || m.mode == modePluginPopup || m.mode == modeTabHistory || m.mode == modeProjectPicker || m.mode == modePluginList || m.mode == modePluginInput || m.mode == modeSettings || m.mode == modeConfirm || m.mode == modeCommand || m.mode == modePins {
		return nil
	}
	var closed tea.Cmd
	if cmd, handled := m.overlayMouse(msg); handled {
		return cmd // an overlay's own, and the float under it stays
	}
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
		closed = cmd // a press outside closed it: on as if it weren't up
	}
	if press {
		if cmd, handled := m.shellPress(c); handled {
			return tea.Batch(closed, cmd)
		}
	}
	m.termMouse(msg)
	return closed
}

// popupClick is a click while a pop-up shows: a row of an offer's pop-up or
// the found list picks it, as Enter (or the row's key) would. handled is
// false when the click is for a float, the bar or the tab.
func (m *Model) popupClick(x, y int) (cmd tea.Cmd, handled bool) {
	switch m.mode {
	case modeOffer:
		box := m.offerBox()
		bx, by := m.centred(box)
		first := by + 3 // the border, the path and the blank row
		if m.offer.line > 0 {
			first++ // the line number's row
		}
		if j := y - first; j >= 0 && j < len(offerChoices) && x > bx && x < bx+lipgloss.Width(box)-1 {
			return m.offerKey(offerChoices[j].key), true
		}
		return nil, true
	case modeTabHistory:
		m.tabHistoryClick(x, y)
		return nil, true
	case modeProjectPicker:
		m.pickerClick(x, y)
		return nil, true
	case modePluginList:
		m.pluginListClick(x, y)
		return nil, true
	case modePluginInput:
		return nil, true // the field waits for its own keys, as the rename does
	case modeSettings:
		return m.settingsClick(x, y), true
	case modeHome:
		return nil, true // the home page is moved through with keys
	case modeCommand:
		m.commandClick(x, y)
		return nil, true
	case modePins:
		m.pinsClick(x, y)
		return nil, true
	case modeFound:
		box := m.foundBox()
		bx, by := m.centred(box)
		if j := y - by - 1; j >= 0 && j < len(m.found.items) && x > bx && x < bx+lipgloss.Width(box)-1 {
			m.askOffer(m.found.tab, m.found.items[j])
		}
		return nil, true
	case modePluginPopup:
		if j := m.popupChoiceAt(x, y); j >= 0 {
			return m.pluginPopupKey(m.pluginPop.choices[j].Key), true
		}
		return nil, true
	case modeConfirm:
		// A click outside the box says no; one on it does nothing.
		box := m.confirmBox()
		bx, by := m.centred(box)
		w, h := lipgloss.Width(box), lipgloss.Height(box)
		if x < bx || x >= bx+w || y < by || y >= by+h {
			return m.confirmKey("n"), true
		}
		return nil, true
	}
	return nil, false
}

// dragKept reports whether a drag can go on in the mode the window is in:
// one the bar takes presses in.
func (m *Model) dragKept() bool {
	switch m.mode {
	case modeTab, modeTabBar, modePrefix, modeCopy:
		return true
	}
	return false
}
