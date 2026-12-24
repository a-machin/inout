package app

// This file is what the window says while InOut's token use is low: where a
// summary would be, that it's off, with a way to the setting and to one asked
// for. What InOut used of itself is beside the setting.

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
)

const (
	tokenUseSetting = "tokenUse"
	refreshCommand  = "notes.refresh"
)

// summariesOff is whether token use is what stops the summaries under s: not
// when the user has turned them off themselves. Worked out when the settings
// change, as drawing goes by it.
func summariesOff(s settings.Settings) bool {
	if s.TokenUse != string(spend.Low) {
		return false
	}
	notes := struct {
		Record bool `json:"record"`
	}{true}
	if raw := s.Plugins["notes"]; json.Unmarshal(raw, &notes) != nil {
		return true
	}
	return notes.Record
}

// summaryOff is the quiet line where f's summary is, or would be, while token
// use is low, "" for one the session's own agent keeps up.
func summaryOff(f sessionFacts) string {
	t := f.Tab
	switch {
	case !f.SummariesOff, t.Record != nil && cleanWhole(t.Record.Summary) != "":
		return ""
	case t.Auto != nil && cleanWhole(t.Auto.Summary) != "" && t.Auto.UpdatedAt > 0:
		return "From " + clockTime(t.Auto.UpdatedAt, f.Now) + ". Not updated: token use is low"
	case f.Main && t.LastPrompt == "" && t.PromptAt == 0:
		return spend.Off + ", so it waits for your first message"
	}
	return spend.Off
}

// openTokenUse opens Settings on the setting.
func (m *Model) openTokenUse() tea.Cmd {
	var cmd tea.Cmd
	if !m.placeShowing() {
		cmd = m.OpenScope(GlobalFloat, settingsTab)
	}
	if !m.placeShowing() {
		return cmd // no room for it, which has been said
	}
	set, ok := settings.Named(tokenUseSetting)
	if !ok {
		return cmd
	}
	m.placeGroup(set.Group)
	m.placeSelect(settingRow{key: tokenUseSetting}.id())
	return cmd
}

// ownUse is what InOut's own calls come to in a day, in words, "" while there
// isn't a full day to go by.
func ownUse(use spend.Mean) string {
	if use.Days == 0 {
		return ""
	}
	over := fmt.Sprintf("the last %d days", use.Days)
	if use.Days == 1 {
		over = "one day"
	}
	return fmt.Sprintf("On this computer, over %s, that was about %s calls and %s tokens a day, not counting text it had read before.",
		over, roughly(use.Calls), roughly(use.Tokens))
}

// roughly is n to two figures: 37, 910, 4,200, 1.3 million.
func roughly(n int) string {
	if n >= 100 {
		to := int(math.Pow10(int(math.Log10(float64(n))) - 1))
		n = (n + to/2) / to * to
	}
	if n >= 1_000_000 {
		return fmt.Sprintf("%.3g million", float64(n)/1_000_000)
	}
	return settings.Thousands(n)
}

// readOwnUse reads the count for the setting's row, away from the keys and the
// drawing.
func (m *Model) readOwnUse() {
	var use spend.Mean
	m.later(fileWork{do: func() error {
		var err error
		use, err = spend.PerDay(paths.TokenUse(), time.Now())
		return err
	}, then: func(m *Model, err error) tea.Cmd {
		if err == nil { // without it there's only no number
			m.ownUse = ownUse(use)
		}
		return nil
	}})
}

// summarise asks for the session's summary once, as the user's own asking
// spends tokens whatever the setting is.
func (f *recordFloat) summarise(m *Model) tea.Cmd {
	if _, ok := m.pluginCommand(refreshCommand); !ok {
		m.notice = "The Notes plugin writes the summaries, and it isn't running."
		return nil
	}
	m.send(protocol.Message{Type: protocol.TypeCommand, Name: refreshCommand, Tab: f.tab})
	m.notice = "Summarising it once. It shows here when it's written."
	return nil
}
