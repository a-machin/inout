package improvements

// This file is the weekly run's switch: the tab says when the run is off, and
// M turns it on once the user has said yes.

import (
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/spend"
)

// Runs is the weekly run as the settings have it.
type Runs struct {
	On        bool
	Day, Time string // when one is due: Monday, 09:00
	Late      bool   // turned on, one starts before the next is due
	Excerpts  bool   // the digest may quote the user
	Broken    bool   // the settings can't be read, so the rest isn't known
	Low       bool   // token use is low, so none starts by itself
	Wrong     string // a mistake in them, so what InOut goes by isn't known here
}

// Weekly reads the weekly run's settings, and turns it on.
type Weekly interface {
	Runs() Runs
	TurnOn() error
}

// weeklySettings is Weekly on settings.json. The server reads the file again
// each minute, so it needs no telling.
type weeklySettings struct{}

func (weeklySettings) Runs() Runs {
	set, err := settings.Load(paths.Settings())
	if err != nil {
		return Runs{Broken: true}
	}
	if p := set.WeeklyWrong(); p != nil {
		return Runs{Wrong: p.Error()}
	}
	i := set.Improvements
	day, hour, minute := i.When()
	return Runs{
		On: i.Enabled, Day: day.String(), Time: fmt.Sprintf("%02d:%02d", hour, minute),
		Late: run.Late(time.Now(), i), Excerpts: i.Excerpts, Low: set.TokenUse == string(spend.Low),
	}
}

func (weeklySettings) TurnOn() error {
	to, err := settings.Raw(true)
	if err == nil {
		_, err = settingslog.Make(paths.Settings(), paths.SettingChanges(), settingslog.Change{Move: settings.Move{Name: "improvements.enabled", To: to}})
	}
	if errors.Is(err, settingslog.ErrNotNoted) {
		return nil // it's on, though it can't be undone
	}
	return err
}

// canTurnOn says the weekly run is off and M can turn it on.
func (m *Model) canTurnOn() bool {
	return m.runs != nil && !m.runs.On && !m.runs.Broken && m.runs.Wrong == ""
}

// offLine is the line about the weekly run being off, "" when it's on or that
// isn't known yet.
func (m *Model) offLine() string {
	switch {
	case m.runs != nil && m.runs.Broken:
		return "settings.json can't be read, so no weekly run starts until it's put right."
	case m.runs != nil && m.runs.Wrong != "":
		return m.runs.Wrong + ". Until that's put right the weekly run goes by what InOut had before."
	case m.runs != nil && m.runs.On && m.runs.Low:
		return spend.Off + ". InOut's token use, in Settings, turns the weekly run back on. inout improve run starts one now."
	case m.canTurnOn():
		return m.runs.Day + " runs are off. Press M to turn them on."
	}
	return ""
}

// turnOnQuestion is asked before M writes the settings.
func (m *Model) turnOnQuestion() string {
	what := "counts and labels from them, not quotes"
	if m.runs.Excerpts {
		what = "counts from them, and short redacted lines of what you typed"
	}
	s := fmt.Sprintf("Start a run by itself every %s at %s? (y/n) InOut reads your transcripts since the last run (at least a week, at most four) on this machine and starts a Claude session that gets %s.",
		m.runs.Day, m.runs.Time, what)
	if m.runs.Low {
		return s + " But token use is low, so none starts until that's high."
	}
	if m.runs.Late {
		s += " This week's hasn't happened, so one starts as soon as it can, without waiting for next " + m.runs.Day + "."
	}
	return s
}

// turnOn turns the weekly run on.
func (m *Model) turnOn() tea.Cmd {
	w, day := m.Weekly, m.runs.Day
	return func() tea.Msg { return turnedOnMsg{day, w.TurnOn()} }
}

func (m *Model) turnedOn(msg turnedOnMsg) {
	if msg.err != nil {
		m.status = "Couldn't turn " + msg.day + " runs on: " + clean(msg.err.Error())
		return
	}
	m.status = msg.day + " runs are on."
	if m.runs != nil {
		on := *m.runs
		on.On = true
		m.runs = &on
	}
}

// takeRuns shows what the settings said. A question they have answered goes.
func (m *Model) takeRuns(r *Runs) {
	m.runs = r
	m.askOn = m.askOn && m.canTurnOn()
}
