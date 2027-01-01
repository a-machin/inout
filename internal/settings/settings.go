// Package settings loads the user's settings file over built-in defaults.
package settings

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/layout"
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

// Notifications is what the desktop is told of while Notify is on, and how.
type Notifications struct {
	// NeedsYou is a session that asked something, flagged its tab or is held
	// up by a plugin's call, as for a decision. Finished is one whose turn
	// ended, and Stopped one whose Claude stopped without being ended.
	NeedsYou bool `json:"needsYou"`
	Finished bool `json:"finished"`
	Stopped  bool `json:"stopped"`
	// Sound is "off" or one of macOS's own sounds. Linux has one for them all.
	Sound string `json:"sound"`
	// Quiet is when nothing is sent, as "22:00-07:00", or "off".
	Quiet string `json:"quiet"`
	// Click is that clicking one goes to its session, on a Mac that has a
	// program for it.
	Click bool `json:"click"`
}

// QuietAt reports whether t, by the clock on the wall there, is in quiet time.
func (n Notifications) QuietAt(t time.Time) bool {
	from, until, ok := quietTimes(n.Quiet)
	if !ok {
		return false
	}
	now := t.Hour()*60 + t.Minute()
	if from > until { // over midnight
		return now >= from || now < until
	}
	return now >= from && now < until
}

// quietTimes is quiet's two times in minutes past midnight, or false when it
// isn't two different ones.
func quietTimes(quiet string) (from, until int, ok bool) {
	a, b, _ := strings.Cut(strings.ReplaceAll(quiet, "–", "-"), "-")
	start, err1 := time.Parse("15:04", strings.TrimSpace(a))
	end, err2 := time.Parse("15:04", strings.TrimSpace(b))
	from, until = start.Hour()*60+start.Minute(), end.Hour()*60+end.Minute()
	return from, until, err1 == nil && err2 == nil && from != until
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
	// Notify is whether the desktop is told of anything at all: a session that
	// needs A, finishes or stops, when no window is on its tab, and the weekly
	// improvements. Notifications has which of them.
	Notify        bool          `json:"notify"`
	Notifications Notifications `json:"notifications"`
	// MemoryNotice is whether the window says when the computer is very short
	// of memory, and what would free the most.
	MemoryNotice bool `json:"memoryNotice"`
	// GoodMoments is whether the window says when it's a good moment to get up:
	// sessions are working and nothing has needed the user for a while.
	GoodMoments bool `json:"goodMoments"`
	// Motion is whether the window moves (a column sliding out, pop-ups
	// easing in): "auto" (on unless macOS Reduce motion is on), "on" or
	// "off".
	Motion string `json:"motion"`
	// Theme is the window's colours: a theme's name, or one for light and one
	// for dark.
	Theme ThemeChoice `json:"theme"`
	// Layout is how column 1 shows: "full", or "compact" for its narrow strip.
	Layout string `json:"layout"`
	// Frames is what has a frame round it: "focused" for only the place the
	// keys go to, the rest being panels, or "all" for every block.
	Frames string `json:"frames"`
	// WhenStuck is how the user hears that a session working by itself can't go
	// on without them: StuckNotification, for only what else InOut tells them, or
	// StuckCard, which stays.
	WhenStuck string `json:"whenStuck"`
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
	// ArchiveAfterHours is how long a project has to be finished and quiet
	// before it archives itself. 0 is never.
	ArchiveAfterHours int `json:"archiveAfterHours"`
	// TokenUse is whether InOut spends the user's plan by itself: "high", or
	// "low" for only when they ask. internal/spend goes by it.
	TokenUse string `json:"tokenUse"`
	// AskClosingQuestions is whether InOut asks quiet sessions their closing
	// questions by itself. Off as it comes: each asking spends the user's plan.
	AskClosingQuestions bool `json:"askClosingQuestions"`
	// Clock is how a time is written: "24h" (15:04) or "12h" (3:04pm).
	Clock string `json:"clock"`
	// Column1Width and Column2Width are the widest the columns get, in
	// characters. They're narrower when the window hasn't the room.
	Column1Width int `json:"column1Width"`
	Column2Width int `json:"column2Width"`
	// WheelLines is how many lines one step of the mouse's wheel scrolls.
	WheelLines int `json:"wheelLines"`
	// LookForUpdates is whether InOut looks for a new release by itself, and
	// AutoUpdate whether it installs one without asking. `inout update` works
	// either way.
	LookForUpdates bool `json:"lookForUpdates"`
	AutoUpdate     bool `json:"autoUpdate"`
	// StopPkill is whether inout hook refuses an agent's command that uses
	// pkill or killall.
	StopPkill bool `json:"stopPkill"`
	// ShareTools is whether one program runs InOut's tools for every session's
	// Claude. Without it each session has a whole one of its own.
	ShareTools bool `json:"shareTools"`
	// StopServerCopies is whether a session is kept from starting a second copy
	// of one of its project's dev servers while that runs.
	StopServerCopies bool `json:"stopServerCopies"`
	// Agent is the agent a new session runs when nothing nearer chose one, by
	// its id ("codex"). Empty is Claude. Model is the model it starts on,
	// empty for the agent's own default. One that can't be used is in
	// Problems, so starting a session says what's wrong.
	Agent string `json:"agent"`
	Model string `json:"model"`

	// Problems is what is wrong in the file these were read from. Not a
	// setting.
	Problems []Problem `json:"-"`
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

// The most hours a finished, quiet project can wait to be archived (30 days).
const MaxArchiveAfter = 720

// The most lines a step of the wheel can scroll.
const MaxWheelLines = 20

func defaults() Settings {
	s := plainDefaults()
	if there := nvim.Load(); there == nvimGone || there == nvimUnknown && !lookForNvim() {
		s.View, s.Edit = withoutNvim(true), withoutNvim(false)
	}
	return s
}

// nvim is whether there was an nvim when a settings file was last read from the
// disk. The defaults go by it, as they're asked for while a key is handled,
// when nothing may be read.
var nvim atomic.Int32

const (
	nvimUnknown = iota
	nvimHere
	nvimGone
)

// lookForNvim looks for it again.
func lookForNvim() bool {
	if hasNvim() {
		nvim.Store(nvimHere)
		return true
	}
	nvim.Store(nvimGone)
	return false
}

// hasNvim looks through PATH, so only what reads the disk may ask it.
var hasNvim = func() bool {
	_, err := exec.LookPath("nvim")
	return err == nil
}

// plainDefaults is the defaults of a computer with nvim, without looking.
func plainDefaults() Settings {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	return Settings{
		Prefix:       "ctrl+b",
		Shell:        shell,
		Scrollback:   10000,
		View:         []string{"nvim", "-R"},
		Edit:         []string{"nvim"},
		Keys:         map[string]string{},
		Vim:          true,
		KeyPopup:     KeyPopup{Corner: "bottom-left", DelayMs: 300},
		LineNumbers:  "copy",
		TabIcons:     "emoji",
		Notify:       true,
		MemoryNotice: true,
		GoodMoments:  true,
		WhenStuck:    StuckCard,
		Motion:       "auto",
		Theme:        NamedTheme("dark"),
		Layout:       "full",
		Frames:       "focused",
		Harness:      Harness{FreshAfterMinutes: 30},
		TopBar:       true,
		KeyHints:     true,
		ReopenTabs:   true,

		ArchiveAfterHours: 24,
		TokenUse:          "high",
		Clock:             "24h",
		Column1Width:      layout.Col1Max,
		Column2Width:      layout.Col2Max,
		WheelLines:        3,
		LookForUpdates:    true,
		StopPkill:         true,
		ShareTools:        true,
		StopServerCopies:  true,

		ContextWindows:   map[string]int{},
		Plugins:          map[string]json.RawMessage{},
		StandingProjects: []StandingProject{},
		Notifications:    Notifications{NeedsYou: true, Finished: true, Stopped: true, Sound: "off", Quiet: "off"},
		Improvements:     Improvements{Excerpts: false, Enabled: true, Day: "monday", Time: "09:00"},
	}
}

// withoutNvim is the program to read a file with (view), or to edit one, for
// someone who hasn't nvim or left the setting empty.
func withoutNvim(view bool) []string {
	if view {
		return []string{"vi", "-R"}
	}
	if editor := strings.Fields(os.Getenv("EDITOR")); len(editor) > 0 {
		return editor
	}
	return []string{"vi"}
}
