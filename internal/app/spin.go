package app

// This file turns the working mark round while something is working, and
// holds the palette's three looks: motion, light and dark, and the layout.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

const (
	// spinFrame is how long each frame of the working mark shows.
	spinFrame = 200 * time.Millisecond
	// working is the mark of a session at work, still.
	working = "◌"
)

var spinFrames = []string{"◜", "◝", "◞", "◟"}

type spinTickMsg struct{}

// spinning reports whether the working mark turns now: with motion on,
// something working and somewhere to show it.
func (m *Model) spinning() bool {
	if !m.motionOn() {
		return false
	}
	if f := m.improveUp(); f != nil && f.busy() {
		return true
	}
	page, up := m.pageShowing()
	if !m.shellLayout().Columns() && !(up && page == lrOverview) {
		return false
	}
	for _, t := range m.allTabs {
		if t.Running && t.State == "working" {
			return true
		}
	}
	return false
}

// workingMark is the mark of a session at work, as it is now.
func (m *Model) workingMark() string {
	if !m.spinning() {
		return working
	}
	return spinFrames[m.spun%len(spinFrames)]
}

// spin is a drawn column or page with its working marks as they are now.
// While the columns are drawn to be kept, each is a turning until they go on
// screen.
func (m *Model) spin(view string) string {
	if m.kept.drawing {
		return strings.ReplaceAll(view, working, turning)
	}
	return strings.ReplaceAll(view, working, m.workingMark())
}

// spinTick schedules the next frame of the mark while it turns and none is
// on its way.
func (m *Model) spinTick() tea.Cmd {
	if m.spinTicking || !m.spinning() {
		return nil
	}
	m.spinTicking = true
	return tea.Tick(spinFrame, func(time.Time) tea.Msg { return spinTickMsg{} })
}

// changeSetting writes value under key in settings.json and takes it, or,
// with no file to write, applies s, which has it already.
func (m *Model) changeSetting(key string, value any, s settings.Settings) tea.Cmd {
	if m.settingsFile == "" {
		m.applySettings(s)
		return m.motionRead()
	}
	if err := settings.Set(m.settingsFile, key, value); err != nil {
		m.notice = "Couldn't save settings.json: " + err.Error()
		return nil
	}
	if m.reloadSettings(true) != nil {
		return nil
	}
	return m.motionRead()
}

// cycle is the one of choices after now, the first after the last.
func cycle(now string, choices ...string) string {
	return choices[(slices.Index(choices, now)+1)%len(choices)]
}

func (m *Model) toggleMotion() tea.Cmd {
	s := m.set
	s.Motion = "on"
	if m.motionOn() {
		s.Motion = "off"
	}
	return m.changeSetting("motion", s.Motion, s)
}

// toggleTheme goes to the other side of a pair in every window, until the
// computer next changes, or from one theme to another.
func (m *Model) toggleTheme() tea.Cmd {
	if m.set.Theme.Pair() {
		m.light = !m.light
		m.takeTheme(m.set.Theme)
		m.saySettingsProblems()
		m.turns++
		m.turning = strconv.Itoa(m.turns)
		m.send(protocol.Message{Type: protocol.TypeThemeSide, ID: m.turning, Light: m.light})
		return nil
	}
	s := m.set
	var err error
	if s.Theme, err = m.otherTheme(); err != nil {
		m.notice = "Theme: " + err.Error()
		return nil
	}
	return m.changeSetting("theme", s.Theme, s)
}

func (m *Model) changeLayout() tea.Cmd {
	s := m.set
	s.Layout = cycle(s.Layout, "full", "compact")
	return m.changeSetting("layout", s.Layout, s)
}
