// Package settings loads the user's settings file over built-in defaults.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type KeyPopup struct {
	Corner  string `json:"corner"`
	DelayMs int    `json:"delayMs"`
}

// Harness is how the harness tab behaves.
type Harness struct {
	// FreshAfterMinutes is how long the harness can sit idle before A
	// coming back to it starts a fresh Claude in its tab.
	FreshAfterMinutes int `json:"freshAfterMinutes"`
}

// StandingProject is a project InOut makes sure exists, with a main agent,
// every time it launches.
type StandingProject struct {
	// Name is the project's name. A project with this name, ignoring case, is
	// reused if it exists, and created if not.
	Name string `json:"name"`
	// Role is the role the main agent starts with. Empty means the "standing"
	// role.
	Role string `json:"role,omitempty"`
	// Cwd is the folder the main agent starts in, with a leading ~ expanded to
	// the home folder. Empty means the project's own folder.
	Cwd string `json:"cwd,omitempty"`
	// Prompt is the first message the main agent is given. Empty means no
	// first prompt.
	Prompt string `json:"prompt,omitempty"`
	// Home false keeps the project from becoming the home of the git repo
	// Cwd is in. Left out, it becomes that repo's home if it has none.
	Home *bool `json:"home,omitempty"`
}

// Improvements is how the weekly improvement suggestions behave.
type Improvements struct {
	// Excerpts is whether the weekly digest may quote short redacted lines of
	// what the user typed. Off, it has only counts and labels. It's off until
	// the user switches it on, as a Claude session reads the digest.
	Excerpts bool `json:"excerpts"`
	// Enabled is whether InOut starts a run each week by itself.
	Enabled bool `json:"enabled"`
	// Day and Time are when a week's run is due, local time: a day's English
	// name and a 24-hour time. One that can't be read is the default's.
	Day  string `json:"day"`
	Time string `json:"time"`
}

// When is the day and time a week's run is due.
func (i Improvements) When() (day time.Weekday, hour, minute int) {
	day, hour = time.Monday, 9
	for d := time.Sunday; d <= time.Saturday; d++ {
		if strings.EqualFold(d.String(), strings.TrimSpace(i.Day)) {
			day = d
		}
	}
	if t, err := time.Parse("15:04", strings.TrimSpace(i.Time)); err == nil {
		hour, minute = t.Hour(), t.Minute()
	}
	return day, hour, minute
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
	// Motion is whether the window moves (a column sliding out, pop-ups
	// easing in): "auto" (on unless macOS Reduce motion is on), "on" or
	// "off".
	Motion string `json:"motion"`
	// Theme is the window's colours: "dark" or "light".
	Theme string `json:"theme"`
	// Layout is how column 1 shows: "full", or "compact" for its narrow strip.
	Layout string `json:"layout"`
	// Frames is what has a frame round it: "focused" for only the place the
	// keys go to, the rest being panels, or "all" for every block.
	Frames string `json:"frames"`
	// Harness is the harness tab's settings.
	Harness Harness `json:"harness"`
	// TopBar is whether the row of buttons along the top shows, in a window
	// tall enough for it.
	TopBar bool `json:"topBar"`
	// KeyHints is whether the strip along the bottom shows the keys you can
	// press in the tab. Off, it keeps the waiting count, notices, plugins'
	// text and the line of a mode you have entered.
	KeyHints bool `json:"keyHints"`
	// ReopenTabs is whether a tab whose program was lost while no server ran
	// (after a Mac restart, say) is started again when the server starts.
	// Off, it waits in the tab history instead. A tab whose program still
	// runs always comes back.
	ReopenTabs bool `json:"reopenTabs"`
	// Plugins is each plugin's own settings, by plugin id, kept as written.
	Plugins map[string]json.RawMessage `json:"plugins"`
	// StandingProjects are the projects InOut makes sure exist, each with a
	// main agent, every launch. Never nil after Load.
	StandingProjects []StandingProject `json:"standingProjects"`
	// Improvements is the weekly improvement suggestions' settings.
	Improvements Improvements `json:"improvements"`
	// SleepAfterHours is how long a Claude session can sit idle before its
	// Claude is ended, to be resumed when the session is needed. 0 is never.
	SleepAfterHours int `json:"sleepAfterHours"`
	// Agent is the agent a new session runs when nothing nearer chose one, by
	// its id ("codex"). Empty is Claude. Model is the model it starts on,
	// empty for the agent's own default.
	Agent string `json:"agent"`
	Model string `json:"model"`
}

// The fewest and most lines of scrollback, and the longest key popup delay
// in milliseconds. A negative delay gets the default.
const (
	MinScrollback    = 1000
	MaxScrollback    = 100000
	MaxKeyPopupDelay = 2000
)

// The longest the harness can sit idle before it is started fresh, in
// minutes (a day). 0 starts it fresh each time it is opened while idle.
const MaxHarnessFreshAfter = 1440

// The most hours a session can be set to sit idle before it sleeps (a week).
const MaxSleepAfter = 168

var lineNumbers = map[string]bool{"copy": true, "always": true, "off": true}

var tabIcons = map[string]bool{"emoji": true, "symbols": true, "off": true}

var themes = map[string]bool{"dark": true, "light": true}

var layouts = map[string]bool{"full": true, "compact": true}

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
		Theme:       "dark",
		Layout:      "full",
		Frames:      "focused",
		Harness:     Harness{FreshAfterMinutes: 30},
		TopBar:      true,
		KeyHints:    true,
		ReopenTabs:  true,

		ContextWindows:   map[string]int{},
		Plugins:          map[string]json.RawMessage{},
		StandingProjects: []StandingProject{},
		Improvements:     Improvements{Excerpts: false, Enabled: true, Day: "monday", Time: "09:00"},
	}
}

// Load reads path over the defaults. A missing file gives the defaults. A
// broken file gives the defaults and an error to show once, but with the weekly
// improvement run off: it may be one the user switched off.
func Load(path string) (Settings, error) {
	def := defaults()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return def, nil
	}
	broken := def
	broken.Improvements.Enabled = false
	if err != nil {
		return broken, err
	}
	s := defaults()
	if err := json.Unmarshal(data, &s); err != nil {
		return broken, fmt.Errorf("settings %s: %w", path, err)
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
	if s.StandingProjects == nil {
		s.StandingProjects = []StandingProject{}
	}
	if !corners[s.KeyPopup.Corner] {
		s.KeyPopup.Corner = def.KeyPopup.Corner
	}
	if s.KeyPopup.DelayMs < 0 {
		s.KeyPopup.DelayMs = def.KeyPopup.DelayMs
	}
	if s.Harness.FreshAfterMinutes < 0 {
		s.Harness.FreshAfterMinutes = def.Harness.FreshAfterMinutes
	}
	// The settings page's bounds, so a step from there doesn't jump.
	s.KeyPopup.DelayMs = min(s.KeyPopup.DelayMs, MaxKeyPopupDelay)
	s.Scrollback = min(max(s.Scrollback, MinScrollback), MaxScrollback)
	s.Harness.FreshAfterMinutes = min(s.Harness.FreshAfterMinutes, MaxHarnessFreshAfter)
	s.SleepAfterHours = min(max(s.SleepAfterHours, 0), MaxSleepAfter)
	if !lineNumbers[s.LineNumbers] {
		s.LineNumbers = def.LineNumbers
	}
	if !tabIcons[s.TabIcons] {
		s.TabIcons = def.TabIcons
	}
	if !motions[s.Motion] {
		s.Motion = def.Motion
	}
	if !themes[s.Theme] {
		s.Theme = def.Theme
	}
	if s.Frames != "focused" && s.Frames != "all" {
		s.Frames = def.Frames
	}
	if !layouts[s.Layout] {
		s.Layout = def.Layout
	}
	// Both end up in a command, where one like this would be an option.
	if !commandWord(s.Agent) {
		s.Agent = def.Agent
	}
	if !commandWord(s.Model) {
		s.Model = def.Model
	}
	return s, nil
}

// commandWord is whether s can be an argument of a command and not an option.
func commandWord(s string) bool {
	return !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, "\r\n\x00")
}
