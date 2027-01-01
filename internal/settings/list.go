package settings

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/layout"
)

// This file is the one list of settings. The settings page, the checks on
// settings.json, its schema and the test of the guide's table come from it.
// A new setting is a field in Settings, its default, an entry here and a row
// in the guide: the tests fail until all four agree.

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

// Setting is one setting: what the page, the checks and the guide say of it.
type Setting struct {
	Name  string   // as in settings.json, dotted inside an object
	Old   []string // names it had before, still read
	Group string   // the heading it goes under; a group's are together
	Label string   // what it's called on the page, under 36 characters
	About string   // what you'd see or get, in two or three short sentences, without when it applies
	How   string   // how to change it on the page, when it isn't like the rest; said after About
	Own   string   // what About says on a project's page, when it isn't the same there
	Find  string   // other words someone may look for it by, its old name's among them; never shown
	Kind  Kind
	// Choices is a function as some depend on what is installed. nil for a
	// kind without any.
	Choices        func() []Choice
	Min, Max, Step int
	Before         string // goes before a Number, such as "after"
	Unit           string // what a Number, or a Table's entries, count, such as "minutes"
	Zero           string // what 0 is shown as when it isn't just the least, such as "never"
	Unset          string // what an empty one is shown as: what is used then
	Applies        Applies
	Project        bool   // a project may have its own; never one that is a command
	DefaultIs      string // the default in the guide's words, when it depends on the computer
	Costs          bool   // it has InOut spend the user's plan by itself, so it's only changed where About shows whole
	Runs           bool   // it's a program InOut starts, which someone taking another's settings is told

	field func(*Settings) any // a pointer to it in a Settings, nil for one only a project has
	def   any                 // the default of one with no field
	main  bool                // for a project's: whether the main settings.json can have it for every project
	check func(any) error     // what else it has to be, beyond its kind
	read  func(*reader, Setting, placed)
}

// What WhenStuck can be.
const (
	StuckNotification = "notification"
	StuckCard         = "card"
	StuckBox          = "box"
)

func onOff(on, off string) func() []Choice {
	return func() []Choice { return []Choice{{true, on}, {false, off}} }
}

// said is choices that are shown as other words than the file has: each
// value, then what it's shown as.
func said(pairs ...string) func() []Choice {
	return func() []Choice {
		out := make([]Choice, 0, len(pairs)/2)
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, Choice{pairs[i], pairs[i+1]})
		}
		return out
	}
}

// Count is n, a Number's value or how many entries a Table has, as it's
// shown: "after 24 idle hours", "never", "1 line".
func (s Setting) Count(n int) string {
	switch {
	case n == 0 && s.Zero != "":
		return s.Zero
	case n == 0 && s.Kind == Table:
		return s.Unset
	}
	unit := strings.Fields(s.Unit)
	if n == 1 {
		for i, w := range unit {
			unit[i] = strings.TrimSuffix(w, "s")
		}
	}
	said := strings.TrimSpace(s.Before + " " + Thousands(n) + " " + strings.Join(unit, " "))
	return strings.Replace(said, " %", "%", 1)
}

// Thousands is n with a comma where one helps: 10,000.
func Thousands(n int) string {
	t := strconv.Itoa(n)
	for i := len(t) - 3; i > 0; i -= 3 {
		t = t[:i] + "," + t[i:]
	}
	return t
}

// list is every setting, in the page's order.
var list = []Setting{
	{Name: "theme", Group: "Look", Label: "Theme", Kind: Pick, Applies: Now, // which themes there are is for package theme to say
		About: "The colours of everything InOut draws. The font and its size are set in your terminal, not here.",
		How:   "Enter lists them: each one shows as you move to it, enter keeps it and esc puts yours back.",
		Find:  "colours dark light mode appearance font text size",
		field: func(s *Settings) any { return &s.Theme }},
	{Name: "layout", Group: "Look", Label: "Projects list", Kind: Pick, Choices: said("full", "wide", "compact", "narrow strip"), Applies: Now,
		About: "How wide the list of projects on the left is. The narrow strip cuts their names to about four letters. It also hides the details of the selected session and the percentage that says how full each session's conversation is. A window under 140 characters wide has the strip whatever you choose, and under 120 the names are hidden until you bring out the full list (ctrl+shift+b, unless you've changed it).",
		Find:  "layout projects column full compact sidebar width space room",
		field: func(s *Settings) any { return &s.Layout }},
	{Name: "frames", Group: "Look", Label: "Draw a box round", Kind: Pick, Choices: said("focused", "the panel in use", "all", "every panel"), Applies: Now,
		About: "\"Every panel\" gives each one a box. Otherwise only the one you're typing in has a box, and the lists on the left sit on a shaded background.",
		Find:  "frames borders boxes lines edges focused all",
		field: func(s *Settings) any { return &s.Frames }},
	{Name: "topBar", Group: "Look", Label: "Buttons along the top", Kind: Switch, Choices: onOff("shown", "hidden"), Applies: Now,
		About: "Overview, Catch me up (what's waiting and what's finished), search, notifications, Settings and help. When they're hidden, each still has its shortcut and your session gets one more line. A window under 28 lines never has them.",
		Find:  "top bar toolbar menu header",
		field: func(s *Settings) any { return &s.TopBar }},
	{Name: "keyHints", Group: "Look", Label: "Shortcuts along the bottom", Kind: Switch, Choices: onOff("shown", "hidden"), Applies: Now,
		About: "The bottom line lists the keys you can press now. Hidden, the line stays, for messages and for the keys you need while something like a pop-up is open.",
		Find:  "key hints shortcuts footer status bar help",
		field: func(s *Settings) any { return &s.KeyHints }},
	{Name: "motion", Group: "Look", Label: "Animation", Kind: Pick, Choices: said("auto", "same as computer", "on", "on", "off", "off"), Applies: Now,
		About: "Whether the lists slide, pop-ups grow and the mark on a working session spins. \"Same as computer\" is on, unless your computer is set to reduce motion.",
		Find:  "motion move moving spinner reduce accessibility",
		field: func(s *Settings) any { return &s.Motion }},
	{Name: "tabIcons", Group: "Look", Label: "Icons in notifications and history", Kind: Pick, Choices: said("emoji", "emoji", "symbols", "shapes", "off", "no icons"), Applies: Now,
		About: "InOut gives each tab a small picture, to tell them apart in notifications and in \"Closed tabs\", the list of tabs you can open again. The list of sessions doesn't show them. Pick shapes if your terminal draws emoji badly. Desktop notifications don't have shapes, so they use emoji for those. \"No icons\" takes them out of both.",
		Find:  "tab icons emoji symbols pictures",
		field: func(s *Settings) any { return &s.TabIcons }},
	{Name: "lineNumbers", Group: "Look", Label: "Line numbers beside a session", Kind: Pick, Choices: said("copy", "scrolled back", "always", "always", "off", "never"), Applies: Now,
		About: "Each number says how many lines that line is from the cursor, so you can jump straight to it (with Vim keys, 12k goes up 12). \"Scrolled back\" shows them while you look back through a session or select text with the keyboard.",
		Find:  "relative gutter copy mode",
		field: func(s *Settings) any { return &s.LineNumbers }},

	{Name: "clock", Group: "Look", Label: "Time format", Kind: Pick, Applies: Now,
		Choices: said("24h", "24-hour (15:04)", "12h", "12-hour (3:04pm)"),
		About:   "How InOut writes times. Your notes, and times you type in settings, always use the 24-hour clock.",
		Find:    "time format 24h 12h 24-hour 12-hour am pm hours",
		field:   func(s *Settings) any { return &s.Clock }},
	{Name: "column1Width", Group: "Look", Label: "Width of the projects list", Kind: Number, Min: layout.Col1Least, Max: layout.Col1Most, Step: 1,
		Unit: "characters", Applies: Now,
		About: "Raise it if project names are cut off. The open session keeps at least 80 characters, so in a smaller window you may get less than this. It doesn't change the narrow strip, which a window under 140 wide has whatever you choose.",
		Find:  "projects column 1 at most width sidebar size",
		field: func(s *Settings) any { return &s.Column1Width }},
	{Name: "column2Width", Group: "Look", Label: "Width of the sessions list", Kind: Number, Min: layout.Col2Min, Max: layout.Col2Most, Step: 1,
		Unit: "characters", Applies: Now,
		About: "The list of a project's sessions and other tabs. Raise it if names are cut off. The open session keeps at least 80 characters, so in a smaller window you may get less than this.",
		Find:  "sessions column 2 at most width sidebar size",
		field: func(s *Settings) any { return &s.Column2Width }},

	{Name: "vim", Group: "Keys", Label: "Vim keys", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "For people who know the Vim editor: h j k l, gg and G move in InOut's lists, and after esc in a text box, letters are commands until you press i. Off, use the arrows, and esc closes the box at once. Programs in your tabs aren't affected.",
		Find:  "hjkl vi modal navigation",
		field: func(s *Settings) any { return &s.Vim }},
	{Name: "prefix", Group: "Keys", Label: "First key of a shortcut", Kind: Key, Applies: Now,
		About: "Most of InOut's shortcuts are two presses: this one, called the prefix, then another, such as ? for help unless you've changed it. Press it twice to send it to the program in the tab.",
		How:   "To change it, press enter, then the new key, with ctrl or alt.",
		Find:  "prefix leader hotkey ctrl+b tmux",
		field: func(s *Settings) any { return &s.Prefix }},
	{Name: "keyPopup.corner", Group: "Keys", Label: "Where the shortcut list appears", Kind: Pick,
		Choices: said("bottom-left", "bottom left", "bottom-right", "bottom right", "top-right", "top right", "top-left", "top left"), Applies: Now,
		About: "When you've pressed the first key of a shortcut, a list shows what you can press next. This is the corner it appears in.",
		Find:  "key popup corner position hotkey menu",
		field: func(s *Settings) any { return &s.KeyPopup.Corner }},
	{Name: "keyPopup.delayMs", Group: "Keys", Label: "Wait before the shortcut list", Kind: Number, Max: MaxKeyPopupDelay, Step: 100,
		Unit: "ms", Zero: "no wait", Applies: Now,
		About: "How long after the first key of a shortcut the list of what to press next appears. Press the second key sooner and you never see it. 1000 ms is one second.",
		Find:  "key popup delay milliseconds hotkey timeout menu faster",
		field: func(s *Settings) any { return &s.KeyPopup.DelayMs }},
	{Name: "keys", Group: "Keys", Label: "Your own shortcuts", Kind: Table, Unit: "changed", Unset: "nothing changed", Applies: Now,
		About: "Change the key for anything InOut does. For example, \"keys\": {\"forum\": \"prefix F\"} opens the forum with the first key of a shortcut, then F. InOut's docs list the names.",
		Find:  "your own keys keyboard hotkey rebind remap bindings",
		field: func(s *Settings) any { return &s.Keys }, read: readKeys},
	{Name: "wheelLines", Group: "Keys", Label: "Mouse wheel speed", Kind: Number, Min: 1, Max: MaxWheelLines, Step: 1,
		Unit: "lines a step", Applies: Now,
		About: "How far InOut's lists, a shell's earlier output, and programs such as less move at each step of the wheel. Claude, and other programs that handle the mouse themselves, decide their own scrolling.",
		Find:  "wheel scroll trackpad faster slower",
		field: func(s *Settings) any { return &s.WheelLines }},

	{Name: "notify", Project: true, Group: "Notifications", Label: "Desktop notifications", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "A message from your computer when a session needs you, finishes or fails. There's none for the session you're looking at, unless its Claude quits. With InOut behind another app you get that one's too. Off, a project with its own set to on still sends them, and InOut's own notifications list has them all.",
		Find:  "notify ping alert beep pop-up banner message",
		Own:   "A message from your computer when one of this project's sessions needs you, finishes or fails. Set here, it's used instead of the main on or off. Which of the three you get, and quiet hours, still come from your main settings. InOut's own notifications list has them even when this is off.",
		field: func(s *Settings) any { return &s.Notify }},
	{Name: "notifications.needsYou", Group: "Notifications", Label: "Notify when a session needs you", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "It asked you a question or for permission, turned purple in the list to call you, or needs a decision. A question in the reply that ends its turn counts too. Counts only where desktop notifications are on.",
		Find:  "notify needs you ping alert waiting question",
		field: func(s *Settings) any { return &s.Notifications.NeedsYou }},
	{Name: "notifications.finished", Group: "Notifications", Label: "Notify when a session finishes", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "It has ended its reply. The whole job may be done, or only a step. If the reply asks you something, it comes as \"needs you\" and not as this. Counts only where desktop notifications are on. Off, InOut still shows a short message in the corner of its window.",
		Find:  "notify finished ping alert done complete told less too many messages",
		field: func(s *Settings) any { return &s.Notifications.Finished }},
	{Name: "notifications.stopped", Group: "Notifications", Label: "Notify when a session fails", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "The agent itself stopped on an error, or Claude quit without you closing it. A failing test or command doesn't count. Counts only where desktop notifications are on.",
		Find:  "notify stopped ping alert crash error broken",
		field: func(s *Settings) any { return &s.Notifications.Stopped }},
	{Name: "notifications.sound", Group: "Notifications", Label: "Notification sound", Kind: Pick, Applies: Now,
		Choices: said("off", "no sound", "Basso", "Basso", "Blow", "Blow", "Bottle", "Bottle", "Frog", "Frog", "Funk", "Funk", "Glass", "Glass", "Hero", "Hero", "Morse", "Morse", "Ping", "Ping", "Pop", "Pop", "Purr", "Purr", "Sosumi", "Sosumi", "Submarine", "Submarine", "Tink", "Tink"),
		About:   "Played with each desktop notification. These are the Mac's own sounds. On Linux they all play the same one, your desktop's sound for messages.",
		Find:    "ping alert beep noise mute silent volume",
		field:   func(s *Settings) any { return &s.Notifications.Sound }},
	{Name: "notifications.quiet", Group: "Notifications", Label: "Quiet hours", Kind: Text, Applies: Now,
		About: "No desktop notifications between these times, such as 22:00-07:00, even when a session needs you. They aren't sent later, but InOut's own notifications list has them. Type off for no quiet hours.",
		Find:  "quiet time do not disturb night mute sleep ping alert",
		field: func(s *Settings) any { return &s.Notifications.Quiet }, check: isQuiet},
	{Name: "notifications.click", Group: "Notifications", Label: "Click a notification to go there", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "On a Mac with the program terminal-notifier (brew install terminal-notifier). Your terminal comes to the front and InOut goes to the session. Turning this on sends one to try. If you don't see it, allow terminal-notifier in System Settings, under Notifications: until then you'd get none at all. Off, a click goes nowhere useful.",
		Find:  "click notification open jump go to session banner terminal-notifier ping alert",
		field: func(s *Settings) any { return &s.Notifications.Click }},
	{Name: "whenStuck", Project: true, Group: "Notifications", Label: "When a session is stuck on you", Kind: Pick, Choices: said(StuckNotification, "notification", StuckCard, "card", StuckBox, "popup box"), Applies: Now,
		About: "A session working by itself has a question only you can settle, or a decision that blocks it. The card shows at the top left, over anything, until you answer or dismiss it. It never takes the keyboard. The box comes once you stop typing, and is a card until then. A session you prompted in the last 5 minutes has none yet. A finished reply or a permission question never brings one.",
		Find:  "card stuck blocked decision question interrupt popup box top left autonomous alert",
		Own:   "How you hear that one of this project's sessions can't go on without you. A session can have its own, which is used instead.",
		field: func(s *Settings) any { return &s.WhenStuck }},
	{Name: "memoryNotice", Group: "Notifications", Label: "Warn when memory is short", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "When your computer has been very short of memory for a minute or so, InOut says so in its window. It names what takes the most: sessions you've left idle for two hours, or another program. It closes nothing, and warns you at most every four hours. Quiet hours don't stop it.",
		Find:  "memory ram slow swap ping alert notice warning low",
		field: func(s *Settings) any { return &s.MemoryNotice }},
	{Name: "goodMoments", Group: "Notifications", Label: "Say when it's a good time to get up", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "When sessions are working and nothing has needed you for 25 minutes, one quiet line at the bottom of the window says so. It comes at most once an hour, never while you're typing, and goes at your next key. It makes no sound, and a click on it stops it for the day.",
		Find:  "break rest stretch pause tea coffee health rsi reminder moment idle stand",
		field: func(s *Settings) any { return &s.GoodMoments }},
	{Name: "tokenUse", Group: "Sessions", Label: "InOut's token use", Kind: Pick, Choices: said("low", "low", "high", "high"), Applies: Now,
		About: "What InOut may use of your Claude plan by itself. On low InOut doesn't write session summaries or quick questions' answer cards, start the weekly suggestions, or send a first message to the projects that are always there. For one summary, press r in Claude's record. What your own sessions use doesn't change, and that's usually far more.",
		Find:  "tokens usage plan limit allowance cost money spend cheap save credits summary summaries quota",
		field: func(s *Settings) any { return &s.TokenUse }},
	{Name: "askClosingQuestions", Group: "Sessions", Label: "Ask closing questions automatically", Kind: Switch, Choices: onOff("on", "off"), Applies: Now, Costs: true,
		About: "When a Claude session has done real work and gone quiet, InOut asks it what it didn't test, what the next session should know and what got in its way, and shows the answers beside it. This uses your Claude plan. An estimate from one Mac is up to about 1% on top of what all your sessions use. The one time it was measured, a session took about 60,000 tokens, more than that allows for. Never automatic while InOut's token use is low.",
		Find:  "closing questions by itself tokens usage cost spend quiet finished untested hand over handover",
		field: func(s *Settings) any { return &s.AskClosingQuestions }},
	{Name: "agent", Project: true, Group: "Sessions", Label: "Agent for new sessions", Kind: Text, Unset: "claude", Applies: NewTabs, DefaultIs: "`\"claude\"`",
		About: "The AI program a new session runs, such as claude or codex, unless its project or its role (its saved instructions) says otherwise. \"New Claude\" always starts Claude, and so does a project's harness, the Claude that looks after it.",
		Find:  "ai program claude codex default",
		Own:   "The AI program this project's new sessions run, such as claude or codex, unless their role (its saved instructions) says otherwise. \"New Claude\" always starts Claude, and so does the project's harness, the Claude that looks after it.",
		field: func(s *Settings) any { return &s.Agent }, check: isArgument},
	{Name: "model", Project: true, Group: "Sessions", Label: "Model for new sessions", Kind: Text, Unset: "the agent's own choice", Applies: NewTabs,
		About: "The AI model a new session uses, such as opus or sonnet for Claude. Type nothing for the agent's own choice. \"New Claude\" uses it only while the agent for new sessions is Claude. A project or role with an agent of its own doesn't.",
		Find:  "ai version opus sonnet haiku default",
		Own:   "The AI model this project's new sessions use, such as opus or sonnet for Claude. Until you set it here, it follows your main settings, unless this project has its own agent. Clear it for the agent's own choice. Changing the agent clears this. \"New Claude\" uses it too, while this project's sessions run Claude.",
		field: func(s *Settings) any { return &s.Model }, check: isArgument},
	{Name: "reopenTabs", Group: "Sessions", Label: "Bring tabs back after a restart", Kind: Switch, Choices: onOff("yes", "no"), Applies: NextStart,
		About: "When your computer restarts or crashes, the programs in your tabs end. With yes, agents carry on their conversations and shells start again empty. With no, the tabs are in \"Closed tabs\", to open again one by one.",
		Find:  "reopen tabs on start restore resume crash reboot",
		field: func(s *Settings) any { return &s.ReopenTabs }},
	{Name: "scrollback", Group: "Sessions", Label: "How far back you can scroll", Kind: Number, Min: MinScrollback, Max: MaxScrollback, Step: 1000,
		Unit: "lines", Applies: NewTabs,
		About: "The lines of output InOut keeps for each tab. Once there are more, the oldest are gone for good. Tabs that are open already get this when InOut next starts.",
		Find:  "scrollback history buffer lines",
		field: func(s *Settings) any { return &s.Scrollback }},
	{Name: "sleepAfterHours", Project: true, Group: "Sessions", Label: "Put sessions to sleep", Kind: Number, Max: MaxSleepAfter, Step: 6,
		Before: "after", Unit: "hours idle", Zero: "never", Applies: Now,
		About: "Stops a Claude session you've left alone, to free the computer's memory. Its tab stays, and the conversation carries on when you go back to it. Type a number of hours, or 0 for never. It never stops one that's working, waiting for you or still running something, nor harnesses (the Claudes that look after your projects), shells and agents other than Claude.",
		Find:  "sleep after idle memory ram pause suspend slow",
		field: func(s *Settings) any { return &s.SleepAfterHours }},
	{Name: "archiveAfterHours", Project: true, Group: "Sessions", Label: "Archive projects", Kind: Number, Max: MaxArchiveAfter, Step: 24,
		Before: "after", Unit: "hours idle", Zero: "never", Applies: Now,
		About: "A project with nothing working or waiting for you moves to Archived, at the bottom of the list, after this long. Its tabs stay open, and pressing u on it brings it back. Type a number of hours, or 0 for never. A repo's own project, and those that are always there, never move.",
		Find:  "archive after finished tidy hide clean old",
		field: func(s *Settings) any { return &s.ArchiveAfterHours }},
	{Name: "harness.freshAfterMinutes", Group: "Sessions", Label: "Start the harness afresh", Kind: Number, Max: MaxHarnessFreshAfter, Step: 5,
		Before: "after", Unit: "min idle", Zero: "every time", Applies: Now,
		About: "The main harness is the Claude that looks after all your projects. Leave it alone this long and it starts a new conversation when you go back: it has the notes it made for itself, but not what was said. At 0 it does that every time you open it.",
		Find:  "new harness conversation start a new main harness fresh after minutes reset clear context idle",
		field: func(s *Settings) any { return &s.Harness.FreshAfterMinutes }},
	{Name: "contextWindows", Group: "Sessions", Label: "How much a model can hold", Kind: Table, Unit: "models set", Unset: "InOut works them out", Applies: Now,
		About: "The percentage beside a session is how full its conversation is, out of what its model can hold. InOut assumes 200,000 tokens (short pieces of words), or 1 million where it can tell. If that's wrong for a model, pick its size or type one, such as 200k or 1M. Only the percentage changes.",
		Find:  "model sizes for the % full context windows tokens limit percentage full size",
		field: func(s *Settings) any { return &s.ContextWindows }, read: readContextWindows},

	{Name: "shell", Group: "Programs", Label: "Program for a shell tab", Kind: Text, Applies: NewTabs, Runs: true, DefaultIs: "`$SHELL`, else `/bin/zsh`",
		About: "What a new shell tab starts, for you to type commands in. Give only the program, such as /bin/zsh, with no options after it.",
		Find:  "shell new tab bash zsh fish command line terminal",
		field: func(s *Settings) any { return &s.Shell }, check: notEmpty},
	{Name: "view", Group: "Programs", Label: "Program for reading files", Kind: Words, Applies: Now, Runs: true, DefaultIs: "`[\"nvim\", \"-R\"]`, else `[\"vi\", \"-R\"]`",
		About: "What opens when you choose View on a file Claude offers you, or open a piece of text you pinned to a tab. Type a program and its options, such as less. After vi or nvim, -R guards against changing the file by accident.",
		Find:  "open files to read with view program viewer reader pager pin less nvim",
		field: func(s *Settings) any { return &s.View }, check: hasProgram},
	{Name: "edit", Group: "Programs", Label: "Program for editing files", Kind: Words, Applies: Now, Runs: true, DefaultIs: "`[\"nvim\"]`, else `$EDITOR`, else `[\"vi\"]`",
		About: "What opens when you choose Edit on a file Claude offers you, open a file named in a tab's output, or open InOut's settings file. Type a program and its options, such as code --wait for VS Code.",
		Find:  "open files to edit with edit program editor vscode nvim vim nano",
		field: func(s *Settings) any { return &s.Edit }, check: hasProgram},

	{Name: "improvements.enabled", Group: "InOut", Label: "Weekly suggestions for instructions", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "Once a week, a Claude session looks back at your other sessions and suggests changes to the files that tell Claude how to work, such as CLAUDE.md. Nothing changes until you accept it.",
		Find:  "weekly improvements suggestions learn review claude.md",
		field: func(s *Settings) any { return &s.Improvements.Enabled }},
	{Name: "improvements.day", Group: "InOut", Label: "Day for weekly suggestions", Kind: Pick,
		Choices: said("monday", "Monday", "tuesday", "Tuesday", "wednesday", "Wednesday", "thursday", "Thursday", "friday", "Friday", "saturday", "Saturday", "sunday", "Sunday"), Applies: Now,
		About: "The day Claude looks back at your week and suggests changes to its instructions. If the computer is off then, it happens when InOut next starts. Counts only while weekly suggestions are on.",
		Find:  "improvements day weekday schedule",
		field: func(s *Settings) any { return &s.Improvements.Day }},
	{Name: "improvements.time", Group: "InOut", Label: "Time for weekly suggestions", Kind: Text, Applies: Now,
		About: "When Claude starts to look back at your week that day, such as 09:00 or 17:30. Counts only while weekly suggestions are on.",
		Find:  "improvements time hour schedule",
		field: func(s *Settings) any { return &s.Improvements.Time }, check: isTime},
	{Name: "improvements.excerpts", Group: "InOut", Label: "Weekly suggestions read your typing", Kind: Switch, Choices: onOff("yes", "no"), Applies: Now,
		About: "With yes, the Claude that looks back at your week also reads short lines you typed, with names, numbers and unusual words taken out. With no, it sees counts, what kind of thing went wrong, and the names of folders, tools, commands and scripts, but none of your words.",
		Find:  "weekly improvements use your words quote what you typed excerpts privacy private",
		field: func(s *Settings) any { return &s.Improvements.Excerpts }},
	{Name: "lookForUpdates", Group: "InOut", Label: "Look for new releases", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "InOut asks GitHub every 6 hours whether there's a new release, and asks you before it installs one. \"Not now\" is for a week, or until the next release. Off, it doesn't look: inout update in a terminal does it. A copy you built yourself never looks.",
		Find:  "update upgrade version check network github privacy",
		field: func(s *Settings) any { return &s.LookForUpdates }},
	{Name: "autoUpdate", Group: "InOut", Label: "Install updates automatically", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "On, a new release InOut finds is installed without asking, and InOut changes to it when you haven't touched it for a minute. Your tabs keep running. Close and reopen InOut when it says so, to see what's new. Off, it asks you first. It finds none with \"Look for new releases\" off.",
		Find:  "update by itself upgrade version release",
		field: func(s *Settings) any { return &s.AutoUpdate }},
	{Name: "stopPkill", Group: "InOut", Label: "Stop agents using pkill", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "pkill and killall end every program whose name matches, which can be all your sessions at once. With this on, a Claude in InOut that tries either, or kill on whatever pgrep finds, is told to stop programs one by one instead, and nothing is ended. What you type in a terminal yourself is never stopped. It doesn't see inside a script Claude runs, what Claude types into another tab, or what other agents run.",
		Find:  "kill killall processes end programs sessions safety guard",
		field: func(s *Settings) any { return &s.StopPkill }},
	{Name: "shareTools", Group: "InOut", Label: "Share InOut's tools across sessions", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "Claude in each session has tools for InOut itself, such as opening a tab. On, one program runs them for every session, which takes about 9 MB less memory for each. Off, each session runs its own, so try that if those tools keep failing. Open sessions change over without restarting, and one using a tool just then may be told it might not have been done. Back on, each joins when its Claude next starts.",
		Find:  "memory ram mcp server program shared broken failing own each",
		field: func(s *Settings) any { return &s.ShareTools }},
	{Name: "stopServerCopies", Group: "InOut", Label: "Stop second copies of dev servers", Kind: Switch, Choices: onOff("on", "off"), Applies: Now,
		About: "A project's dev servers, such as its site, each run once and are shared by its sessions (inout dev). With this on, a session that types the command of one that's running is told where it is instead, and no second copy starts. What you type yourself is never stopped. It doesn't see inside a script or a Makefile, or what agents other than Claude run outside InOut's tabs.",
		Find:  "duplicate copies site port npm run dev localhost sessions",
		field: func(s *Settings) any { return &s.StopServerCopies }},
	{Name: "standingProjects", Group: "InOut", Label: "Projects that are always there", Kind: Table, Unit: "projects", Unset: "no projects listed", Applies: NextStart,
		About: "Each time InOut starts, it makes any of these that don't exist, each with its own Claude to run it, and never archives them for being quiet. Each session it starts uses some of your plan, even on days you don't open it.",
		Find:  "standing projects permanent always",
		field: func(s *Settings) any { return &s.StandingProjects }, read: readStanding},
	{Name: "plugins", Group: "InOut", Label: "Extra plugin settings", Kind: Table, Unit: "plugins set", Unset: "nothing extra set", Applies: Now,
		About: "A plugin is an add-on to InOut, and lists its own settings here. A few take more than they list, which you can set by the names in their instructions, and what those change depends on the plugin.",
		Find:  "plugins' settings add-ons extensions",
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
		if k, _ := value.(string); !keyname.Nearly(k) { // a password pasted here, maybe
			return fmt.Errorf("%s has something that isn't a key InOut knows", s.Name)
		} else if !validKey(k) {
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
