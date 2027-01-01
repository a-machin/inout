package app

// This file is what the window says while InOut's token use is low: where a
// summary would be, that it's off, with a way to the setting and to one asked
// for. What InOut used of itself is beside the setting.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/improve/run"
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
	case t.Auto != nil && cleanWhole(t.Auto.Summary+t.Auto.Now) != "" && t.Auto.UpdatedAt > 0:
		return "From " + clockTime(t.Auto.UpdatedAt, f.Now) + ". Not updated: token use is low"
	case f.Main && t.LastPrompt == "" && t.PromptAt == 0:
		return spend.Off + ", so it waits for your first message"
	}
	return "Summary off: token use is low"
}

// notUpdated starts words that t's account has, where there's no line to say why:
// "13:30, not updated: " when InOut wrote them and off says it writes no more,
// else "". What the session's own agent wrote is still kept up.
func notUpdated(t protocol.TabInfo, words string, off bool, now time.Time) string {
	if !off || words == "" || t.Auto == nil || t.Auto.UpdatedAt <= 0 {
		return ""
	}
	if r := t.Record; r != nil && (words == cleanWhole(r.Summary) || words == cleanWhole(r.Now)) {
		return ""
	}
	return clockTime(t.Auto.UpdatedAt, now) + ", not updated: "
}

// planNotUpdated reports whether how far t's plan has got is InOut's own count,
// and off says it counts no more.
func planNotUpdated(t protocol.TabInfo, off bool) bool {
	return off && t.Auto != nil && t.Auto.PlanTotal > 0 && (t.Record == nil || t.Record.PlanTotal <= 0)
}

// offLabel is notUpdated for what a main agent is doing (doingNow), which can be
// its state in words instead.
func (m *Model) offLabel(t protocol.TabInfo, doing string) string {
	if a := accountOf(t); doing != a.Now && doing != a.Summary {
		return ""
	}
	return notUpdated(t, doing, m.summariesOff, m.now())
}

// accountWords is what t says about itself in a line: its now line, else its
// summary, and when they're from if they're old or no longer kept up.
func (m *Model) accountWords(t protocol.TabInfo) string {
	a, now := accountOf(t), m.now()
	words, label := a.Summary, ""
	if a.Now != "" {
		words, label = a.Now, nowLabel(a, now)
	}
	return cmp.Or(notUpdated(t, words, m.summariesOff, now), label) + words
}

// openTokenUse opens Settings on the setting.
func (m *Model) openTokenUse() tea.Cmd {
	return m.openPlaceOn(settingRow{key: tokenUseSetting}.id(), false)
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
	return fmt.Sprintf("On this computer, over %s, InOut's own use was about %s calls and %s tokens a day, not counting text it had read before or plugins you've added.",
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
	var failed error // not work's own, as a window that closes says that wasn't saved
	m.later(fileWork{apart: true, do: func() error {
		use, failed = spend.PerDay(paths.TokenUse(), time.Now())
		return nil
	}, then: func(m *Model, _ error) tea.Cmd {
		if failed == nil { // without it there's only no number
			m.ownUse = ownUse(use)
		}
		return nil
	}})
}

// readWeekly reads when the weekly suggestions last ran, for their setting's
// row, away from the keys and the drawing.
func (m *Model) readWeekly() {
	var last run.Last
	var failed error // as in readOwnUse: the server makes the file, so there may be none yet
	m.later(fileWork{apart: true, do: func() error {
		last, failed = run.ReadLast()
		return nil
	}, then: func(m *Model, _ error) tea.Cmd {
		if failed == nil {
			m.weekly = &last
		}
		return nil
	}})
}

// saysMore is what's said of setting r after what it's for, "" for nothing.
func (m *Model) saysMore(r settingRow) string {
	switch {
	case r.project != "":
	case r.key == tokenUseSetting:
		return m.ownUse
	case r.key == "improvements.enabled" && m.weekly != nil:
		return m.weekly.Says(m.now(), m.settingsPage.set)
	}
	return ""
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
