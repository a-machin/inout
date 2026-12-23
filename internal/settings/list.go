package settings

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/layout"
)

// This file is the one list of settings. The settings page, the checks on
// settings.json, its schema and the test of the README's table come from it.
// A new setting is a field in Settings, its default, an entry here and a row
// in the README: the tests fail until all four agree.

// Kind is what a setting holds, which says how it's shown and changed.
type Kind string

const (
	Pick   Kind = "pick"   // one of Choices
	Switch Kind = "switch" // true or false; Choices has the word for each
	Number Kind = "number" // a whole number from Min to Max
	Text   Kind = "text"
	Words  Kind = "words" // a program and its arguments
	Key    Kind = "key"   // a key's name
	Table  Kind = "table" // a map or a list, changed in the file
)

// Applies is when a change to a setting counts.
type Applies string

const (
	Now       Applies = "now"
	NewTabs   Applies = "new tabs"   // tabs opened from then on
	NextStart Applies = "next start" // when InOut's server next starts
)

// Choice is one value a setting can have, and how it's said.
type Choice struct {
	Value any
	Label string
}

// Setting is one setting: what the page, the checks and the README say of it.
type Setting struct {
	Name  string   // as in settings.json, dotted inside an object
	Old   []string // names it had before, still read
	Group string   // the heading it goes under; a group's are together
	Label string
	About string // what it does, in a sentence or two, without when it applies
	Kind  Kind
	// Choices is a function as some depend on what is installed. nil for a
	// kind without any.
	Choices        func() []Choice
	Min, Max, Step int
	Unit           string // what a Number counts, such as "minutes"
	Zero           string // what 0 means when it isn't just the least, such as "never"
	Applies        Applies
	Project        bool   // a project may have its own; never one that is a command
	DefaultIs      string // the default in the README's words, when it depends on the computer
	Runs           bool   // it's a program InOut starts, which someone taking another's settings is told

	field func(*Settings) any // a pointer to it in a Settings, nil for one only a project has
	def   any                 // the default of one with no field
	main  bool                // for a project's: whether the main settings.json can have it for every project
	check func(any) error     // what else it has to be, beyond its kind
	read  func(*reader, Setting, placed)
}

func onOff(on, off string) func() []Choice {
	return func() []Choice { return []Choice{{true, on}, {false, off}} }
}

func words(ws ...string) func() []Choice {
	return func() []Choice {
		out := make([]Choice, len(ws))
		for i, w := range ws {
			out[i] = Choice{w, w}
		}
		return out
	}
}

// list is every setting, in the page's order.
var list = []Setting{
	{Name: "theme", Group: "Look", Label: "Theme", Kind: Pick, Applies: Now, // which themes there are is for package theme to say
		About: "The window's colours. Enter lists themes to pick, change or paste.",
		field: func(s *Settings) any { return &s.Theme }},
	{Name: "layout", Group: "Look", Label: "Layout", Kind: Pick, Choices: words("full", "compact"), Applies: Now,
		About: "Compact keeps the projects column to its narrow strip.",
		field: func(s *Settings) any { return &s.Layout }},
	{Name: "frames", Group: "Look", Label: "Frames", Kind: Pick, Choices: words("focused", "all"), Applies: Now,
		About: "A frame round only the place your keys go to, with space between the rest, or round every block.",
		field: func(s *Settings) any { return &s.Frames }},
	{Name: "topBar", Group: "Look", Label: "Top bar", Kind: Switch, Choices: onOff("shown", "hidden"), Applies: Now,
		About: "The row of buttons along the top. A short or zoomed window never has it.",
		field: func(s *Settings) any { return &s.TopBar }},
	{Name: "keyHints", Group: "Look", Label: "Key hints", Kind: Switch, Choices: onOff("shown", "hidden"), Applies: Now,
		About: "The keys listed in the strip along the bottom. The waiting count, notices and a mode's own keys still show.",
		field: func(s *Settings) any { return &s.KeyHints }},
	{Name: "motion", Group: "Look", Label: "Motion", Kind: Pick, Choices: words("auto", "on", "off"), Applies: Now,
		About: "Whether the window moves (a column sliding out, pop-ups easing in); auto follows macOS Reduce motion.",
		field: func(s *Settings) any { return &s.Motion }},
	{Name: "tabIcons", Group: "Look", Label: "Tab icons", Kind: Pick, Choices: words("emoji", "symbols", "off"), Applies: Now,
		About: "Each tab's emoji, a coloured shape instead (for terminals that draw emoji badly), or none.",
		field: func(s *Settings) any { return &s.TabIcons }},
	{Name: "lineNumbers", Group: "Look", Label: "Line numbers", Kind: Pick, Choices: words("copy", "always", "off"), Applies: Now,
		About: "Relative line numbers beside a tab: in copy mode and scrolled back, always, or never.",
		field: func(s *Settings) any { return &s.LineNumbers }},

	{Name: "clock", Group: "Look", Label: "Clock", Kind: Pick, Applies: Now,
		Choices: words("24h", "12h"),
		About:   "How times are written, 15:04 or 3:04pm. Notes and times you type stay on the 24-hour clock.",
		field:   func(s *Settings) any { return &s.Clock }},
	{Name: "column1Width", Group: "Look", Label: "Column 1 at most", Kind: Number, Min: layout.Col1Least, Max: layout.Col1Most, Step: 1,
		Unit: "characters", Applies: Now,
		About: "The widest the projects column gets, 27 to 60. The session keeps 80, so a narrow window shows less.",
		field: func(s *Settings) any { return &s.Column1Width }},
	{Name: "column2Width", Group: "Look", Label: "Column 2 at most", Kind: Number, Min: layout.Col2Min, Max: layout.Col2Most, Step: 1,
		Unit: "characters", Applies: Now,
		About: "The widest the sessions column gets, 28 to 80. The session keeps 80, so a narrow window shows less.",
		field: func(s *Settings) any { return &s.Column2Width }},

	{Name: "vim", Group: "Keys", Label: "Vim keys", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "h/j/k/l, gg and G in lists, copy mode and text fields.",
		field: func(s *Settings) any { return &s.Vim }},
	{Name: "prefix", Group: "Keys", Label: "Prefix", Kind: Key, Applies: Now,
		About: "The key pressed before InOut's other keys. Enter, then press the new one; it needs ctrl or alt.",
		field: func(s *Settings) any { return &s.Prefix }},
	{Name: "keyPopup.corner", Group: "Keys", Label: "Key popup corner", Kind: Pick,
		Choices: words("bottom-left", "bottom-right", "top-right", "top-left"), Applies: Now,
		About: "Where the list of keys shows after the prefix.",
		field: func(s *Settings) any { return &s.KeyPopup.Corner }},
	{Name: "keyPopup.delayMs", Group: "Keys", Label: "Key popup delay", Kind: Number, Max: MaxKeyPopupDelay, Step: 100,
		Unit: "ms", Zero: "straight away", Applies: Now,
		About: "How long after the prefix the list of keys shows, 0 to 2000 ms.",
		field: func(s *Settings) any { return &s.KeyPopup.DelayMs }},
	{Name: "keys", Group: "Keys", Label: "Your own keys", Kind: Table, Applies: Now,
		About: "Your own keys for InOut's actions and plugins' commands, direct or after the prefix.",
		field: func(s *Settings) any { return &s.Keys }, read: readKeys},
	{Name: "wheelLines", Group: "Keys", Label: "Wheel", Kind: Number, Min: 1, Max: MaxWheelLines, Step: 1,
		Unit: "lines", Applies: Now,
		About: "How far one step of the mouse's wheel scrolls, 1 to 20 lines. Programs that read the wheel, such as Claude, decide for themselves.",
		field: func(s *Settings) any { return &s.WheelLines }},

	{Name: "notify", Project: true, Group: "Notifications", Label: "Desktop notifications", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "Tells you on your desktop about a session that no window is on. Off, nothing is sent at all.",
		field: func(s *Settings) any { return &s.Notify }},
	{Name: "notifications.needsYou", Group: "Notifications", Label: "Notify: needs you", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "A session has asked you something, flagged its tab, or is held up on a decision.",
		field: func(s *Settings) any { return &s.Notifications.NeedsYou }},
	{Name: "notifications.finished", Group: "Notifications", Label: "Notify: finished", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "A session has finished what you gave it.",
		field: func(s *Settings) any { return &s.Notifications.Finished }},
	{Name: "notifications.stopped", Group: "Notifications", Label: "Notify: stopped", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "A session's Claude stopped unexpectedly, not because you ended it.",
		field: func(s *Settings) any { return &s.Notifications.Stopped }},
	{Name: "notifications.sound", Group: "Notifications", Label: "Notification sound", Kind: Pick, Applies: Now,
		Choices: words("off", "Basso", "Blow", "Bottle", "Frog", "Funk", "Glass", "Hero", "Morse", "Ping", "Pop", "Purr", "Sosumi", "Submarine", "Tink"),
		About:   "One of the Mac's own sounds with each notification. On Linux any of them is the desktop's message sound.",
		field:   func(s *Settings) any { return &s.Notifications.Sound }},
	{Name: "notifications.quiet", Group: "Notifications", Label: "Quiet time", Kind: Text, Applies: Now,
		About: "A time of day, such as 22:00-07:00, or off. Nothing is sent then, even when a session needs you.",
		field: func(s *Settings) any { return &s.Notifications.Quiet }, check: isQuiet},
	{Name: "memoryNotice", Group: "Notifications", Label: "Memory notice", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "Says in the window when the computer is very short of memory, and what would free the most. At most every four hours.",
		field: func(s *Settings) any { return &s.MemoryNotice }},
	{Name: "agent", Project: true, Group: "Sessions", Label: "Agent", Kind: Text, Applies: NewTabs, DefaultIs: "`\"claude\"`",
		About: "The agent a new session runs, such as codex, unless its role or project says. Main agents always run Claude.",
		field: func(s *Settings) any { return &s.Agent }, check: isArgument},
	{Name: "model", Project: true, Group: "Sessions", Label: "Model", Kind: Text, Applies: NewTabs,
		About: "The model a new session starts on, empty for the agent's own.",
		field: func(s *Settings) any { return &s.Model }, check: isArgument},
	{Name: "reopenTabs", Group: "Sessions", Label: "Reopen tabs on start", Kind: Switch, Choices: onOff("yes", "no"), Applies: NextStart,
		About: "Whether tabs whose program was lost (after a restart or a crash) start again.",
		field: func(s *Settings) any { return &s.ReopenTabs }},
	{Name: "scrollback", Group: "Sessions", Label: "Scrollback", Kind: Number, Min: MinScrollback, Max: MaxScrollback, Step: 1000,
		Unit: "lines", Applies: NewTabs,
		About: "How many lines each tab keeps to scroll back through, 1000 to 100000. Open tabs take it when InOut's server restarts.",
		field: func(s *Settings) any { return &s.Scrollback }},
	{Name: "sleepAfterHours", Project: true, Group: "Sessions", Label: "Sleep after", Kind: Number, Max: MaxSleepAfter, Step: 6,
		Unit: "hours", Zero: "never", Applies: Now,
		About: "Ends the Claude of a session idle this long, to free its memory. Opening it resumes it.",
		field: func(s *Settings) any { return &s.SleepAfterHours }},
	{Name: "archiveAfterHours", Project: true, Group: "Sessions", Label: "Archive after", Kind: Number, Max: MaxArchiveAfter, Step: 24,
		Unit: "hours", Zero: "never", Applies: Now,
		About: "How long a project has to be finished and quiet before it archives itself. A repo's own project and standing ones never do.",
		field: func(s *Settings) any { return &s.ArchiveAfterHours }},
	{Name: "harness.freshAfterMinutes", Group: "Sessions", Label: "Harness fresh after", Kind: Number, Max: MaxHarnessFreshAfter, Step: 5,
		Unit: "minutes", Zero: "every time", Applies: Now,
		About: "How long the harness can sit idle before opening it starts a fresh Claude in its tab, 0 to 1440 minutes.",
		field: func(s *Settings) any { return &s.Harness.FreshAfterMinutes }},
	{Name: "contextWindows", Group: "Sessions", Label: "Context windows", Kind: Table, Applies: Now,
		About: "Each model's context window in tokens, for a Claude tab's context figure, from its next turn.",
		field: func(s *Settings) any { return &s.ContextWindows }, read: readContextWindows},

	{Name: "shell", Group: "Programs", Label: "Shell", Kind: Text, Applies: NewTabs, Runs: true, DefaultIs: "`$SHELL`, else `/bin/zsh`",
		About: "The program a new shell tab runs.",
		field: func(s *Settings) any { return &s.Shell }, check: notEmpty},
	{Name: "view", Group: "Programs", Label: "View program", Kind: Words, Applies: Now, Runs: true, DefaultIs: "`[\"nvim\", \"-R\"]`, else `[\"vi\", \"-R\"]`",
		About: "The program to read in: a file Claude offers, or a pin opened in a tab. Split on spaces.",
		field: func(s *Settings) any { return &s.View }, check: hasProgram},
	{Name: "edit", Group: "Programs", Label: "Edit program", Kind: Words, Applies: Now, Runs: true, DefaultIs: "`[\"nvim\"]`, else `$EDITOR`, else `[\"vi\"]`",
		About: "The program to edit in: a file Claude offers, a file found in a tab, or settings.json. Split on spaces.",
		field: func(s *Settings) any { return &s.Edit }, check: hasProgram},

	{Name: "improvements.enabled", Group: "InOut", Label: "Weekly improvements", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "Each week a session suggests changes to your instruction files. Nothing changes until you accept it.",
		field: func(s *Settings) any { return &s.Improvements.Enabled }},
	{Name: "improvements.day", Group: "InOut", Label: "Improvements day", Kind: Pick,
		Choices: words("monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"), Applies: Now,
		About: "The day the weekly run is due.",
		field: func(s *Settings) any { return &s.Improvements.Day }},
	{Name: "improvements.time", Group: "InOut", Label: "Improvements time", Kind: Text, Applies: Now,
		About: "When on that day, on the 24-hour clock, such as 09:00.",
		field: func(s *Settings) any { return &s.Improvements.Time }, check: isTime},
	{Name: "improvements.excerpts", Group: "InOut", Label: "Quote what you typed", Kind: Switch, Choices: onOff("yes", "no"), Applies: Now,
		About: "Whether the weekly run reads short redacted lines of what you typed to Claude, or only counts.",
		field: func(s *Settings) any { return &s.Improvements.Excerpts }},
	{Name: "autoUpdate", Group: "InOut", Label: "Update by itself", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "Whether InOut looks for a new release every 6 hours and installs it. `inout update` works either way.",
		field: func(s *Settings) any { return &s.AutoUpdate }},
	{Name: "standingProjects", Group: "InOut", Label: "Standing projects", Kind: Table, Applies: NextStart,
		About: "Projects that are always there, each with a main agent.",
		field: func(s *Settings) any { return &s.StandingProjects }, read: readStanding},
	{Name: "plugins", Group: "InOut", Label: "Plugins' settings", Kind: Table, Applies: Now,
		About: "Each plugin's own settings, for plugins that don't list them here.",
		field: func(s *Settings) any { return &s.Plugins }, read: readPlugins},
}

// retired are names that did something once. They're passed over without a
// word. $schema is an editor's.
var retired = []string{"tabBarWidth", "$schema"}

var (
	elsewhereMu sync.Mutex
	elsewhere   = map[string]func() []Choice{}
)

// SetChoices gives the setting called name its choices from f, for a package
// this one can't import, or its own again with nil. f is called each time
// they are asked for, at a check included, so it has to be quick.
func SetChoices(name string, f func() []Choice) {
	elsewhereMu.Lock()
	defer elsewhereMu.Unlock()
	if f == nil {
		delete(elsewhere, name)
		return
	}
	elsewhere[name] = f
}

// List is every setting, in the page's order.
func List() []Setting {
	out := slices.Clone(list)
	elsewhereMu.Lock()
	defer elsewhereMu.Unlock()
	for i := range out {
		if f := elsewhere[out[i].Name]; f != nil {
			out[i].Choices = f
		}
	}
	return out
}

// Named is the setting with that name, or an old one, whatever its case.
func Named(name string) (Setting, bool) {
	all := List()
	if i := slices.IndexFunc(all, func(s Setting) bool { return strings.EqualFold(s.Name, name) }); i >= 0 {
		return all[i], true
	}
	if i := slices.IndexFunc(all, func(s Setting) bool { return s.isOld(name) }); i >= 0 {
		return all[i], true
	}
	return Setting{}, false
}

func (s Setting) isOld(name string) bool {
	return slices.ContainsFunc(s.Old, func(old string) bool { return strings.EqualFold(old, name) })
}

// Value is what s is in from.
func (s Setting) Value(from Settings) any {
	if s.field == nil {
		return s.def
	}
	return deref(s.field(&from))
}

// Default is what s is when settings.json doesn't have it.
func (s Setting) Default() any {
	if s.Name == "view" || s.Name == "edit" {
		return s.Value(defaults())
	}
	return s.Value(plainDefaults())
}

// deref is what p, a pointer from a Setting's field, points at.
func deref(p any) any { return reflect.ValueOf(p).Elem().Interface() }

// Check is why value won't do for s, or nil. A number has to be in its range.
func (s Setting) Check(value any) error {
	switch s.Kind {
	case Pick:
		if s.Choices != nil && !slices.ContainsFunc(s.Choices(), func(c Choice) bool { return c.Value == value }) {
			return s.notAChoice(value)
		}
	case Number:
		if n, ok := value.(int); ok && (n < s.Min || n > s.Max) {
			return fmt.Errorf("%s has to be %d to %d", s.Name, s.Min, s.Max)
		}
	case Key:
		if k, _ := value.(string); !validKey(k) {
			return fmt.Errorf("%s can't be %q, which isn't a key InOut knows", s.Name, shown(k))
		}
	}
	if s.check != nil {
		if err := s.check(value); err != nil {
			return fmt.Errorf("%s %w", s.Name, err)
		}
	}
	return nil
}

func (s Setting) notAChoice(value any) error {
	var all, quoted []string
	for _, c := range s.Choices() {
		if v, ok := c.Value.(string); ok {
			all, quoted = append(all, v), append(quoted, fmt.Sprintf("%q", v))
		}
	}
	text, _ := value.(string)
	if near := Nearest(text, all); near != "" {
		return fmt.Errorf("%s can't be %q: did you mean %q?", s.Name, shown(text), near)
	}
	n := len(quoted)
	if n < 2 || n > 7 {
		return fmt.Errorf("%s can't be %q", s.Name, shown(text))
	}
	return fmt.Errorf("%s has to be %s or %s", s.Name, strings.Join(quoted[:n-1], ", "), quoted[n-1])
}

func notEmpty(v any) error {
	if t, _ := v.(string); strings.TrimSpace(t) == "" {
		return errors.New("can't be empty")
	}
	return nil
}

func hasProgram(v any) error {
	if ws, _ := v.([]string); len(ws) == 0 || strings.TrimSpace(ws[0]) == "" {
		return errors.New("has to start with a program's name")
	}
	return nil
}

func isTime(v any) error {
	t, _ := v.(string)
	if _, err := time.Parse("15:04", strings.TrimSpace(t)); err != nil {
		return errors.New(`has to be a 24-hour time, such as "09:00"`)
	}
	return nil
}

func isQuiet(v any) error {
	t, _ := v.(string)
	if _, _, ok := quietTimes(t); !ok && !strings.EqualFold(strings.TrimSpace(t), "off") {
		return errors.New(`has to be two different 24-hour times, such as "22:00-07:00", or "off"`)
	}
	return nil
}

// Nearest is the one of names that name is most likely a slip for, or "".
func Nearest(name string, names []string) string {
	best, at := "", 0
	for _, n := range names {
		d := distance(strings.ToLower(name), strings.ToLower(n))
		if d <= min(2, len(n)/3) && (best == "" || d < at) {
			best, at = n, d
		}
	}
	return best
}

// distance is how many letters have to be added, taken out, changed or
// swapped with the next to turn a into b.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		for j := range d[i] {
			switch {
			case i == 0 || j == 0:
				d[i][j] = i + j
			default:
				d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+boolInt(x[i-1] != y[j-1]))
				if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
					d[i][j] = min(d[i][j], d[i-2][j-2]+1)
				}
			}
		}
	}
	return d[len(x)][len(y)]
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// isArgument is for text that ends up in a command: it can't be taken for an
// option.
func isArgument(v any) error {
	text, _ := v.(string)
	switch {
	case strings.HasPrefix(strings.TrimSpace(text), "-"):
		return errors.New("can't start with -")
	case strings.ContainsFunc(text, unicode.IsControl):
		return errors.New("has to be one line of text")
	}
	return nil
}
