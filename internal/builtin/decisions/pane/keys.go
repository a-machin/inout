package pane

import (
	"encoding/json"
	"os"

	tea "charm.land/bubbletea/v2"
)

// vim is InOut's vim setting, read as it stands: on unless it says not.
func (c Config) vim() bool {
	var s struct{ Vim *bool }
	b, err := os.ReadFile(c.Settings)
	return err != nil || json.Unmarshal(b, &s) != nil || s.Vim == nil || *s.Vim
}

// vi is the vim key k as a case to match: nothing anyone can press while
// vim is off, so only the arrows move.
func (c Config) vi(k string) string {
	if c.vim() {
		return k
	}
	return "\x00"
}

// prefixKey is InOut's prefix as InOut writes it, "^b" unless its settings
// say another.
func (c Config) prefixKey() string {
	var s struct{ Prefix string }
	if b, err := os.ReadFile(c.Settings); err != nil || json.Unmarshal(b, &s) != nil || s.Prefix == "" {
		s.Prefix = "ctrl+b"
	}
	return shortKey(s.Prefix)
}

// moveKeys is how a hint names the two keys that do one thing: the vim
// letters, or the arrows.
func (c Config) moveKeys(letters, arrows string) string {
	if c.vim() {
		return letters
	}
	return arrows
}

// escUsed tells InOut the panel used this esc, so it stays up: InOut takes
// its float away after an esc otherwise. The strip needs no telling.
func (m Model) escUsed() tea.Cmd {
	if m.cfg.Strip {
		return nil
	}
	cfg := m.cfg
	return func() tea.Msg {
		// One that didn't arrive (an InOut without the call) is let go.
		callInOut(cfg, "esc-used", nil)
		return nil
	}
}

// openAll opens the global decisions tab over this strip's session. esc there
// comes back to the strip.
func (m Model) openAll() tea.Cmd {
	cfg := m.cfg
	cfg.Tab = m.snap.Tab.ID
	return func() tea.Msg {
		return done{Err: callInOut(cfg, "space-open", map[string]string{"plugin": "decisions", "space": "decisions.overlay"}), InOut: true}
	}
}
