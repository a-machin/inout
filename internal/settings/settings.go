// Package settings loads the user's settings file over built-in defaults.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

type KeyPopup struct {
	Corner  string `json:"corner"`
	DelayMs int    `json:"delayMs"`
}

type Settings struct {
	Prefix     string            `json:"prefix"`
	Shell      string            `json:"shell"`
	Scrollback int               `json:"scrollback"`
	View       []string          `json:"view"`
	Edit       []string          `json:"edit"`
	Keys       map[string]string `json:"keys"`
	Vim        bool              `json:"vim"`
	KeyPopup   KeyPopup          `json:"keyPopup"`
	// LineNumbers is when the gutter of relative line numbers shows beside a
	// tab's rows: "copy" (in copy mode and while scrolled back), "always" or "off".
	LineNumbers string `json:"lineNumbers"`
	// TabIcons is whether each tab gets an emoji: "emoji", "symbols" (a coloured shape instead, for terminals
	// that draw emoji badly) or "off".
	TabIcons string `json:"tabIcons"`
	// ContextWindows is each model id's context window in tokens, for the
	// context figure of a live Claude row. A model not listed gets 200k, or 1M
	// for a 1M-context model.
	ContextWindows map[string]int `json:"contextWindows"`
	// Notify is whether a Claude that needs A, finishes or stops on its own
	// shows a macOS notification, when no window is on its tab.
	Notify bool `json:"notify"`
	// Motion is whether the window moves (the rail sliding, pop-ups easing
	// in, a finished tab's row flashing): "auto" (on unless macOS Reduce
	// motion is on), "on" or "off".
	Motion string `json:"motion"`
	// TopBar is whether the thin bar of counts shows across the top of the window.
	TopBar bool `json:"topBar"`
	// KeyHints is whether the strip along the bottom shows the keys you can
	// press in the tab. Off, it keeps the waiting count, notices, plugins'
	// text and the line of a mode you have entered.
	KeyHints bool `json:"keyHints"`
	// TabBarWidth is how many columns the full tab bar takes, from
	// MinTabBarWidth to MaxTabBarWidth.
	TabBarWidth int `json:"tabBarWidth"`
	// ReopenTabs is whether a tab whose program was lost while no server ran
	// (after a Mac restart, say) is started again when the server starts.
	// Off, it waits in the tab history instead. A tab whose program still
	// runs always comes back.
	ReopenTabs bool `json:"reopenTabs"`
	// Plugins is each plugin's own settings, by plugin id, kept as written.
	Plugins map[string]json.RawMessage `json:"plugins"`
}

// The narrowest, widest and usual width of the full tab bar, in columns.
const (
	MinTabBarWidth     = 16
	MaxTabBarWidth     = 60
	DefaultTabBarWidth = 28
)

// The fewest and most lines of scrollback, and the longest key popup delay
// in milliseconds. A negative delay gets the default.
const (
	MinScrollback    = 1000
	MaxScrollback    = 100000
	MaxKeyPopupDelay = 2000
)

var lineNumbers = map[string]bool{"copy": true, "always": true, "off": true}

var tabIcons = map[string]bool{"emoji": true, "symbols": true, "off": true}

var motions = map[string]bool{"auto": true, "on": true, "off": true}

var corners = map[string]bool{"bottom-right": true, "top-right": true, "bottom-left": true, "top-left": true}

func defaults() Settings {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	return Settings{
		Prefix:      "ctrl+b",
		Shell:       shell,
		Scrollback:  10000,
		View:        []string{"nvim", "-R"},
		Edit:        []string{"nvim"},
		Keys:        map[string]string{},
		Vim:         true,
		KeyPopup:    KeyPopup{Corner: "bottom-left", DelayMs: 300},
		LineNumbers: "copy",
		TabIcons:    "emoji",
		Notify:      true,
		Motion:      "auto",
		TopBar:      true,
		KeyHints:    true,
		TabBarWidth: DefaultTabBarWidth,
		ReopenTabs:  true,

		ContextWindows: map[string]int{},
		Plugins:        map[string]json.RawMessage{},
	}
}

// Load reads path over the defaults. A missing file gives the defaults. A
// broken file gives the defaults and an error to show once.
func Load(path string) (Settings, error) {
	def := defaults()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	s := defaults()
	if err := json.Unmarshal(data, &s); err != nil {
		return def, fmt.Errorf("settings %s: %w", path, err)
	}
	if s.Keys == nil {
		s.Keys = map[string]string{}
	}
	if s.ContextWindows == nil {
		s.ContextWindows = map[string]int{}
	}
	if s.Plugins == nil {
		s.Plugins = map[string]json.RawMessage{}
	}
	if !corners[s.KeyPopup.Corner] {
		s.KeyPopup.Corner = def.KeyPopup.Corner
	}
	if s.KeyPopup.DelayMs < 0 {
		s.KeyPopup.DelayMs = def.KeyPopup.DelayMs
	}
	// The settings page's bounds, so a step from there doesn't jump.
	s.KeyPopup.DelayMs = min(s.KeyPopup.DelayMs, MaxKeyPopupDelay)
	s.Scrollback = min(max(s.Scrollback, MinScrollback), MaxScrollback)
	if !lineNumbers[s.LineNumbers] {
		s.LineNumbers = def.LineNumbers
	}
	if !tabIcons[s.TabIcons] {
		s.TabIcons = def.TabIcons
	}
	if !motions[s.Motion] {
		s.Motion = def.Motion
	}
	s.TabBarWidth = min(max(s.TabBarWidth, MinTabBarWidth), MaxTabBarWidth)
	return s, nil
}
