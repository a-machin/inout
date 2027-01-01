// Package keys names the app's actions and the keys that reach them: direct
// keys, the prefix and what follows it, and the moves every list uses.
package keys

import (
	"cmp"
	"fmt"
	"log"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/settings"
)

// Action is something a key can do. Its string is the name used in the
// settings file's "keys".
type Action string

const (
	NewTab       Action = "new-tab"
	NewClaudeTab Action = "new-claude-tab"
	NewAgentTab  Action = "new-agent-tab" // picks which agent first
	// ReopenTab reopens the tab that closed most recently.
	ReopenTab Action = "reopen-tab"
	// TabHistory drops the list of recently closed tabs, to reopen one.
	TabHistory Action = "tab-history"
	NextTab    Action = "next-tab"
	PrevTab    Action = "prev-tab"
	// NextPlace and PrevPlace step through column 1: Everything, the main
	// harness, the top level and each project.
	NextPlace      Action = "next-place"
	PrevPlace      Action = "prev-place"
	MoveTabEarlier Action = "move-tab-earlier"
	MoveTabLater   Action = "move-tab-later"
	CloseTab       Action = "close-tab"
	RenameTab      Action = "rename-tab"
	// ReloadTab moves the tab onto the build now installed, and
	// ReloadAllTabs every tab; both ask first.
	ReloadTab     Action = "reload-tab"
	ReloadAllTabs Action = "reload-all-tabs"
	// CarryOn starts again the sessions that a failed sign-in stopped, or that
	// are still stopped after a usage limit has lifted.
	CarryOn Action = "carry-on"
	// FocusProject keeps what other projects say out of the window until
	// LeaveFocus. Both are in the palette and for agents, with no key.
	FocusProject Action = "focus-project"
	LeaveFocus   Action = "leave-focus"
	// StopMoments has the window say no more today that it's a good moment to
	// get up. It's in the palette and on that line, with no key.
	StopMoments Action = "stop-good-moments"
	// GroupByStage lists a project's sessions under how far their work has
	// got, or by parent again. It's in the palette, with no key.
	GroupByStage Action = "group-by-stage"
	// CarryOnAt starts the project's stopped sessions at a time A picks. It has
	// no key.
	CarryOnAt Action = "carry-on-at"
	// FinishUp asks every working session to finish its step, commit and stop,
	// or shows how that is going. It's in the palette only.
	FinishUp Action = "finish-up"
	// StartGoes starts two to four sessions on one job, each going about it
	// differently, and CompareGoes shows what they came to side by side.
	StartGoes Action = "start-goes"
	// SaveCommand opens the form a command is saved with. It has no key: from a
	// session it's Grab, then +.
	SaveCommand Action = "save-command"
	CompareGoes Action = "compare-goes"
	// UsageBudget asks at what share of the week's usage the project stops. It
	// has no key.
	UsageBudget Action = "usage-budget"
	// ClosingQuestions asks a session its closing questions. It's in the
	// palette only.
	ClosingQuestions Action = "closing-questions"
	// LooseEnds opens what a session says it left undone, to send it back to
	// finish it.
	LooseEnds Action = "loose-ends"
	// Tour opens the tour of the change a session made, or asks it for one.
	Tour     Action = "tour"
	CopyMode Action = "copy-mode"
	// Rewind steps back through what the tab's screen showed.
	Rewind Action = "rewind"
	// CopyMenu lists what can be copied of a session by one letter each: its last
	// answer, branch, folder and last link.
	CopyMenu Action = "copy-menu"
	// Grab puts a letter on each link, file, branch, commit and command on
	// screen, to copy it or type it in.
	Grab    Action = "grab"
	Palette Action = "palette"
	Zoom    Action = "zoom"
	// Float is the project's float, and GlobalFloat the one for what
	// belongs to no project.
	Float       Action = "float"
	GlobalFloat Action = "global-float"
	Detach      Action = "detach"
	QuitAll     Action = "quit-all"
	Help        Action = "help"
	// StopPrograms stops what a session's command started, when it has started
	// far too many programs. It asks first.
	StopPrograms Action = "stop-programs"
	// StuckCard gives the keys to the card about a session that can't go on
	// without the user.
	StuckCard Action = "stuck-card"
	// GoToNeedsYou goes to the tab a toast is about while one shows, else
	// to the tab waiting longest on A.
	GoToNeedsYou Action = "go-to-needs-you"
	// Return goes back to where going to what needs A started.
	Return Action = "go-back"
	// SessionDecisions steps into the open session's decisions strip.
	SessionDecisions Action = "session-decisions"
	// Decides opens how much a session decides by itself, and how it says it's
	// stuck.
	Decides Action = "what-it-decides"
	// The window's looks, which the palette changes.
	ToggleMotion Action = "toggle-motion"
	ToggleTheme  Action = "toggle-theme"
	Themes       Action = "themes"
	ChangeLayout Action = "change-layout"
	// Notifications opens the list of past toasts and notes from every tab.
	Notifications Action = "notifications"
	// Pins drops the list of the focused tab's pins; PinCopied pins what
	// the mouse last copied.
	Pins      Action = "pins"
	PinCopied Action = "pin-copied"
	// ReloadSettings reads settings.json again and applies it, for a hand
	// edit of the file. It has no key of its own: the palette runs it.
	ReloadSettings Action = "reload-settings"
	// SaveSetup, LoadSetup and UndoSetup move the settings, themes, agents and roles
	// between computers, each in a tab of its own (inout config). They have no
	// keys of their own either.
	SaveSetup Action = "save-setup"
	LoadSetup Action = "load-setup"
	UndoSetup Action = "undo-setup"
	// Settings drops the settings page, to change settings.json from inside
	// InOut.
	Settings Action = "settings"
	// ProjectSettings drops the settings page of the window's project.
	ProjectSettings Action = "project-settings"
	// Harness goes to the project's harness, its main agent, in the main
	// area, or from there back to where A was.
	Harness Action = "harness"
	// TopHarness drops down the top-level harness, inside a project too.
	TopHarness Action = "top-harness"
	// ProjectPicker drops the list of projects, to switch the window to one
	// (or the top level).
	ProjectPicker Action = "project-picker"
	// LastProject switches the window back to the project it was in before
	// this one, as cd - does: pressed again, it comes back.
	LastProject Action = "last-project"
	// MoveTab drops the list of projects, to move the tab (and every tab
	// under it) to one, or to the top level.
	MoveTab Action = "move-tab"
	// Forum goes to the window's project's forum tab, opening it when it
	// isn't open. The top level has no forum.
	Forum Action = "forum"
	// Board goes to the window's project's board tab, as Forum does to its
	// forum.
	Board Action = "board"

	// Timeline and Changes read recent events from local Claude transcripts.
	Timeline Action = "session-timeline"
	Changes  Action = "project-changes"
	// ImprovePrompt rewrites what's typed in the session's Claude as a brief.
	ImprovePrompt Action = "improve-prompt"

	// SendToTab sends the key to the tab: the prefix pressed twice, or a
	// direct key pressed after the prefix.
	SendToTab Action = "send-to-tab"

	// FocusLeft, FocusDown, FocusUp and FocusRight move focus to the block
	// that way, from any block, the terminal included; FocusList moves it
	// to column 2's list.
	FocusLeft  Action = "focus-left"
	FocusDown  Action = "focus-down"
	FocusUp    Action = "focus-up"
	FocusRight Action = "focus-right"
	FocusList  Action = "focus-list"

	// RecordFloat shows Claude's record for the open session, and Notes
	// the notes of its project.
	RecordFloat Action = "record-float"
	Notes       Action = "notes"

	// PrevSession goes to the session A was in before this one.
	PrevSession Action = "previous-session"

	// Overview is the page of every session as a card.
	Overview Action = "overview"

	// CatchUp is the page of what waits, finished and is in progress.
	CatchUp Action = "catch-up"
	// Away is Catch me up as it is after a long break, at any time. It has no
	// key of its own: Catch me up's opens it the first time.
	Away Action = "while-away"

	// SideView goes to the open session's side view, and from it back to the
	// session.
	SideView Action = "side-view"
	// SplitPane puts another open tab beside the open session, or takes one out
	// of its split.
	SplitPane Action = "split-pane"
	// ArrangePanes starts arranging the open session's split: resizing,
	// swapping, filling the panel with a pane and taking one out.
	ArrangePanes Action = "arrange-panes"

	// SplitLast puts the session the user was last in beside this one, and SplitMain
	// the project's main agent, or takes that out again.
	SplitLast Action = "split-with-last"
	SplitMain Action = "split-with-main"
	// ShellRight, ShellBelow and ClaudeBeside open a new tab in a pane beside
	// this session.
	ShellRight   Action = "new-shell-right"
	ShellBelow   Action = "new-shell-below"
	ClaudeBeside Action = "new-claude-beside"

	// The rest need a split (InSplitOnly). ResizeLeft, ResizeDown, ResizeUp and
	// ResizeRight move an edge of the pane that way, as arranging does.
	ResizeLeft  Action = "resize-left"
	ResizeDown  Action = "resize-down"
	ResizeUp    Action = "resize-up"
	ResizeRight Action = "resize-right"
	// FillPanel fills the session panel with the pane, or shows them all again.
	FillPanel   Action = "fill-panel"
	TakeOutPane Action = "take-out-pane"
	EvenPanes   Action = "even-panes"
	// LastPane goes to the pane the user was in before this one.
	LastPane Action = "last-pane"
	// SwapPrevious and SwapNext swap the pane with the one before or after it.
	SwapPrevious Action = "swap-pane-previous"
	SwapNext     Action = "swap-pane-next"
)

// InSplitOnly reports whether a does something only in a split. Its direct key
// goes to the program anywhere else.
func (a Action) InSplitOnly() bool {
	switch a {
	case ResizeLeft, ResizeDown, ResizeUp, ResizeRight, FillPanel, TakeOutPane, EvenPanes, LastPane, SwapPrevious, SwapNext:
		return true
	}
	return false
}

// The actions of the keys inside a list block (Keymap.List and the moves
// keys.Nav reads), given to the focused block's Do. A block that doesn't
// take one leaves it to the shell: list-down and list-up at the end of a
// list move focus to the block below or above, list-back goes back to the
// terminal, and another block's key does nothing.
const (
	ListDown   Action = "list-down"   // j, down (with a count)
	ListUp     Action = "list-up"     // k, up
	ListTop    Action = "list-top"    // gg
	ListBottom Action = "list-bottom" // G
	ListOpen   Action = "list-open"   // enter: the block decides whether that folds a heading
	ListFold   Action = "list-fold"   // space, za
	ListBack   Action = "list-back"   // esc, q
	Search     Action = "search"      // /
	NewProject Action = "new-project" // n, in column 1
	Archive    Action = "archive"     // a
	Restore    Action = "restore"     // u, in Archived
	Record     Action = "record"      // o: Claude's record for the highlighted session
	NextLink   Action = "next-link"   // tab, in the Session block
	PrevLink   Action = "prev-link"   // shift+tab
)

// SessionSummary keeps the whole of a session's summary open under the sessions
// list, or goes back to its one or two lines.
const SessionSummary Action = "session-summary"

// ClearAgentNotes clears the notes Claude has put in a session's summary.
const ClearAgentNotes Action = "clear-agent-notes"

// EndWait ends what a session waits for with inout wait, and WhoWaits is the
// page of what sessions are waiting for.
const (
	EndWait  Action = "end-wait"
	WhoWaits Action = "who-waits"
)

// MoveItem is m in a list: the same move as MoveTab, from the highlighted row.
const MoveItem = MoveTab // m

// listKeys is the keys inside a list block that aren't moves. m, x and r
// are the move, close and rename of after the prefix; J and K move the tab, as
// ctrl+alt+arrows do. 1-9 are added by List.
var listKeys = map[string]Action{
	"enter": ListOpen, "space": ListFold, "esc": ListBack, "q": ListBack,
	"/": Search, "n": NewProject, "m": MoveTab, "a": Archive, "u": Restore,
	"x": CloseTab, "r": RenameTab, "o": Record, "tab": NextLink, "shift+tab": PrevLink,
	".": ProjectSettings,
	"J": MoveTabLater, "K": MoveTabEarlier,
}

// ListActions is every action with a key of its own inside a list, in order
// of name.
func ListActions() []Action {
	return slices.Compact(slices.Sorted(maps.Values(listKeys)))
}

// GoToTab is the action for tab n, 1 to 9.
func GoToTab(n int) Action { return Action("go-to-tab-" + strconv.Itoa(n)) }

// TabNumber is n for GoToTab(n), or 0 for any other action.
func (a Action) TabNumber() int {
	rest, ok := strings.CutPrefix(string(a), "go-to-tab-")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 || n > 9 {
		return 0
	}
	return n
}

var labels = map[Action]string{
	SessionSummary:  "Show all of the session's summary",
	ClearAgentNotes: "Clear Claude's notes on this session",
	EndWait:         "Tell this session to stop waiting",
	WhoWaits:        "What sessions are waiting for",

	NewTab:           "New shell",
	NewClaudeTab:     "New Claude",
	NewAgentTab:      "New session, pick the agent",
	ReopenTab:        "Reopen closed tab",
	TabHistory:       "Closed tabs",
	NextTab:          "Go to the session below",
	PrevTab:          "Go to the session above",
	NextPlace:        "Go to the project below",
	PrevPlace:        "Go to the project above",
	MoveTabEarlier:   "Move tab up",
	MoveTabLater:     "Move tab down",
	CloseTab:         "Close tab",
	RenameTab:        "Rename tab",
	ReloadTab:        "Update tab to the newest InOut",
	ReloadAllTabs:    "Update all tabs to the newest InOut",
	CarryOn:          "Carry on stopped sessions",
	FocusProject:     "Focus on this project, hide others",
	LeaveFocus:       "Leave focus mode, show every project",
	StopMoments:      "Stop saying when to get up today",
	GroupByStage:     "Group sessions by stage",
	CarryOnAt:        "Carry on stopped sessions later",
	FinishUp:         "Have all sessions finish up and stop",
	UsageBudget:      "Stop project at % of account usage",
	ClosingQuestions: "Ask this session closing questions",
	LooseEnds:        "What this session left undone",
	Tour:             "Tour of what this session changed",
	StartGoes:        "Try a job several ways",
	SaveCommand:      "Save a command to use again",
	CompareGoes:      "Compare the ways a job was tried",
	CopyMode:         "Copy mode",
	Grab:             "Copy a link, file or command by letter",
	CopyMenu:         "Copy the last answer, branch or folder",
	Rewind:           "See what this tab showed earlier",
	Palette:          "Command palette",
	Zoom:             "Hide or show both lists",
	Float:            "Project float",
	GlobalFloat:      "Global float",
	Detach:           "Leave InOut running, close the window",
	QuitAll:          "Stop InOut and every tab",
	Help:             "Help",
	StopPrograms:     "Stop what a session started",
	StuckCard:        "Answer or dismiss a stuck session's card",
	GoToNeedsYou:     "Go to what needs you",
	Return:           "Back from what needs you",
	SessionDecisions: "Decisions this session waits on",
	Decides:          "How much sessions decide",
	ToggleMotion:     "Animation on or off",
	ToggleTheme:      "Toggle light and dark",
	Themes:           "Themes",
	ChangeLayout:     "Wide or narrow projects list",
	Notifications:    "Notifications",
	Pins:             "Pins",
	PinCopied:        "Pin copied text",
	SendToTab:        "Send the key to the program",
	ReloadSettings:   "Reload settings",
	SaveSetup:        "Save this setup to a file",
	LoadSetup:        "Load a setup from a file",
	UndoSetup:        "Undo the last setup loaded",
	Settings:         "Settings",
	ProjectSettings:  "Project settings",
	Harness:          "Project harness",
	TopHarness:       "Main harness",
	ProjectPicker:    "Switch project",
	LastProject:      "Back to the last project you were in",
	MoveTab:          "Move tab to project",
	Forum:            "Forum",
	Board:            "Board",
	Changes:          "Project changes",
	Timeline:         "Timeline",
	ImprovePrompt:    "Improve prompt",
	FocusLeft:        "Go to the area on the left",
	FocusDown:        "Go to the area below",
	FocusUp:          "Go to the area above",
	FocusRight:       "Go to the area on the right",
	FocusList:        "Go to the sessions list",
	ListDown:         "Down",
	ListUp:           "Up",
	ListTop:          "Top",
	ListBottom:       "Bottom",
	ListOpen:         "Open",
	ListFold:         "Fold",
	ListBack:         "Back to the session",
	Search:           "Search",
	NewProject:       "New project",
	Archive:          "Archive",
	Restore:          "Restore",
	Record:           "Claude's record",
	NextLink:         "Next link",
	PrevLink:         "Previous link",
	RecordFloat:      "Claude's record",
	Notes:            "Notes for this project",
	SideView:         "Side view",
	SplitPane:        "Split with another tab",
	ArrangePanes:     "Arrange panes",
	SplitLast:        "Split with the tab you were in",
	SplitMain:        "Split with the project harness",
	ShellRight:       "New shell on the right",
	ShellBelow:       "New shell below",
	ClaudeBeside:     "New Claude beside this",
	ResizeLeft:       "Resize pane: left",
	ResizeDown:       "Resize pane: down",
	ResizeUp:         "Resize pane: up",
	ResizeRight:      "Resize pane: right",
	FillPanel:        "Show only this pane, or all",
	TakeOutPane:      "Take this pane out of the split",
	EvenPanes:        "Make the panes the same size",
	LastPane:         "Back to the last pane you were in",
	SwapPrevious:     "Swap with the pane before",
	SwapNext:         "Swap with the pane after",
	PrevSession:      "Back to the last session you were in",
	Overview:         "Overview",
	CatchUp:          "Catch me up",
	Away:             "While you were away",
}

// oldLabels are the names actions had before, which still find them in the
// palette and in Settings.
var oldLabels = map[Action][]string{
	NextTab:          {"Next tab"},
	PrevTab:          {"Previous tab"},
	NextPlace:        {"Next in column 1"},
	PrevPlace:        {"Previous in column 1"},
	Grab:             {"Grab from the screen"},
	ReloadTab:        {"Reload tab"},
	ReloadAllTabs:    {"Reload all tabs"},
	Zoom:             {"Hide or show the columns", "Zoom"},
	Decides:          {"How much this session decides"},
	Return:           {"Back to where you were"},
	ToggleMotion:     {"Toggle motion"},
	ChangeLayout:     {"Change layout"},
	LastProject:      {"Last project"},
	FocusLeft:        {"Focus the block left"},
	FocusDown:        {"Focus the block below"},
	FocusUp:          {"Focus the block above"},
	FocusRight:       {"Focus the block right"},
	FocusList:        {"Go to column 2", "Focus column 2"},
	SplitLast:        {"Split with the last tab"},
	SplitMain:        {"Split with the main agent"},
	ResizeLeft:       {"Move edge left"},
	ResizeDown:       {"Move edge down"},
	ResizeUp:         {"Move edge up"},
	ResizeRight:      {"Move edge right"},
	FillPanel:        {"Fill the panel with this pane"},
	TakeOutPane:      {"Take this pane out"},
	EvenPanes:        {"Make the panes even"},
	LastPane:         {"Last pane"},
	SwapPrevious:     {"Swap pane before"},
	SwapNext:         {"Swap pane after"},
	PrevSession:      {"Previous session"},
	NewTab:           {"New tab"},
	NewAgentTab:      {"New session on an agent"},
	TabHistory:       {"Tab history"},
	Timeline:         {"Session timeline"},
	Overview:         {"Session overview"},
	SessionDecisions: {"Session decisions"},
	Detach:           {"Detach"},
	QuitAll:          {"Quit InOut"},
	EndWait:          {"End this session's wait"},
	WhoWaits:         {"Who is waiting for whom"},
	FocusProject:     {"Focus on this project"},
	LeaveFocus:       {"Leave focus mode"},
	CarryOnAt:        {"Carry on at..."},
	FinishUp:         {"Finish up and stop"},
	UsageBudget:      {"Set a usage budget"},
	ClosingQuestions: {"Ask its closing questions"},
	LooseEnds:        {"Its loose ends"},
	Tour:             {"Tour of its change"},
	// The plugins InOut comes with.
	"improvements.show": {"Improvements"},
	"notes.picker":      {"Notes picker"},
	"notes.ask":         {"Ask a question"},
	"notes.asks":        {"Asks"},
	"notes.keep":        {"Keep this Ask"},
}

// OldLabels is the names a had before.
func (a Action) OldLabels() []string {
	if n := a.TabNumber(); n > 0 {
		return []string{"Go to tab " + strconv.Itoa(n)}
	}
	return oldLabels[a]
}

// Label is the action's name as the popup and the palette show it.
func (a Action) Label() string {
	if n := a.TabNumber(); n > 0 {
		return "Go to session " + strconv.Itoa(n)
	}
	if l, ok := labels[a]; ok {
		return l
	}
	return string(a)
}

// All is every action a user can pick, in the order the popup and palette list them.
func All() []Action {
	out := []Action{NewTab, NewClaudeTab, NewAgentTab, ReopenTab, GoToNeedsYou, StuckCard, StopPrograms, CarryOn, CarryOnAt, FinishUp, StartGoes, CompareGoes, SaveCommand, UsageBudget, FocusProject, LeaveFocus, Return, SessionDecisions, Decides, ToggleMotion, ToggleTheme, ChangeLayout, GroupByStage, ProjectPicker, LastProject, MoveTab, Forum, Board, Changes, Harness, TopHarness, Notifications, Overview, CatchUp, Away, WhoWaits, NextTab, PrevTab, NextPlace, PrevPlace, MoveTabEarlier, MoveTabLater}
	for n := 1; n <= 9; n++ {
		out = append(out, GoToTab(n))
	}
	return append(out, CloseTab, TabHistory, RenameTab, SessionSummary, ClearAgentNotes, EndWait, ReloadTab, ReloadAllTabs, CopyMode, Grab, CopyMenu, Rewind, Pins, PinCopied, SideView, SplitPane, SplitLast, SplitMain, ShellRight, ShellBelow, ClaudeBeside, ArrangePanes, ResizeLeft, ResizeDown, ResizeUp, ResizeRight, FillPanel, TakeOutPane, EvenPanes, LastPane, SwapPrevious, SwapNext, PrevSession, FocusLeft, FocusDown, FocusUp, FocusRight, FocusList, Notes, RecordFloat, ClosingQuestions, LooseEnds, Tour, Timeline, ImprovePrompt, Palette, Float, GlobalFloat, Zoom, Help, Settings, ProjectSettings, Themes, StopMoments, ReloadSettings, SaveSetup, LoadSetup, UndoSetup, Detach, QuitAll)
}

// addedKeys are the default keys marked added in defaultDirect.
var addedKeys = map[string]bool{}

// added marks k, in defaultDirect, as a key InOut took after A could
// have given it to a plugin's command in the settings: that command keeps it.
func added(k string) string {
	addedKeys[k] = true
	return k
}

// defaultDirect is each action's direct keys, in the order the strip lists them.
var defaultDirect = []struct {
	action Action
	keys   []string
	short  string // the strip's label
}{
	{Float, []string{`ctrl+\`}, "project float"},
	// Terminals name ctrl+shift+\ differently, as they do help's key. It was
	// next tab's, so A may have moved that and given it to a plugin's command.
	{GlobalFloat, []string{added("ctrl+|"), added(`ctrl+shift+\`), added("ctrl+shift+|")}, "global float"},
	{NewTab, []string{"ctrl+t"}, "new"},
	{ReopenTab, []string{"ctrl+shift+t"}, "reopen closed"},
	{NextTab, []string{"ctrl+shift+n"}, "next"},
	{PrevTab, []string{"ctrl+shift+p"}, "previous"},
	{NextPlace, []string{added("ctrl+shift+super+n")}, "next in projects"},
	{PrevPlace, []string{added("ctrl+shift+super+p")}, "previous in projects"},
	{MoveTabEarlier, []string{"ctrl+alt+up", "ctrl+alt+left"}, "move tab up"},
	{MoveTabLater, []string{"ctrl+alt+down", "ctrl+alt+right"}, "move tab down"},
	{CopyMode, []string{"ctrl+x"}, "copy"},
	{FocusLeft, []string{"ctrl+shift+h", "ctrl+shift+left"}, "area on the left"},
	{FocusDown, []string{"ctrl+shift+j", "ctrl+shift+down"}, "area below"},
	{FocusUp, []string{"ctrl+shift+k", "ctrl+shift+up"}, "area above"},
	{FocusRight, []string{"ctrl+shift+l", "ctrl+shift+right"}, "area on the right"},
	{FocusList, []string{"ctrl+shift+b"}, "sessions list"},
	{ResizeLeft, []string{added("ctrl+alt+h")}, "resize left"},
	{ResizeDown, []string{added("ctrl+alt+j")}, "resize down"},
	{ResizeUp, []string{added("ctrl+alt+k")}, "resize up"},
	{ResizeRight, []string{added("ctrl+alt+l")}, "resize right"},
	{FillPanel, []string{added("ctrl+alt+f")}, "only this pane"},
	{Palette, []string{"ctrl+alt+p", added("super+k")}, "palette"},
	// Terminals name ctrl+shift+/ differently: as typed, or as the ? it makes.
	{Help, []string{"ctrl+shift+?", "ctrl+?", "ctrl+shift+/"}, "help"},
	{GoToNeedsYou, []string{"ctrl+shift+g"}, "go there"},
	{Settings, []string{"ctrl+shift+,", "ctrl+<"}, "settings"},
	{Harness, []string{"ctrl+shift+s"}, "project harness"},
	// macOS can take ctrl+space for its input sources, and Warp for its agent.
	// A terminal that can't tell the two apart sends ctrl+space for both.
	{TopHarness, []string{added("ctrl+shift+space"), "ctrl+space"}, "main harness"},
	{Notes, []string{"ctrl+shift+e"}, "notes"},
	{RecordFloat, []string{"ctrl+shift+o"}, "record"},
}

// Group is a level in the prefix menu.
type Group string

const (
	GroupGlobal  Group = "Global"
	GroupProject Group = "Project"
	GroupSession Group = "Session"
	GroupView    Group = "View"
	GroupSplit   Group = "Split"
	GroupPlugins Group = "Plugins"
)

// groups are the menu's groups, in its order.
var groups = []Group{GroupGlobal, GroupProject, GroupSession, GroupView, GroupSplit, GroupPlugins}

// afterPrefix is every key after the prefix, in the order the prefix menu
// shows them. The keymap and the menu are both built from it, so a key is
// added by putting one on line in its group. The prefix itself isn't here:
// pressed again, it goes to the tab.
var afterPrefix = map[Group][]prefixItem{
	GroupGlobal: {
		on("space", "main harness", TopHarness),
		on("|", "global float", GlobalFloat),
		on("N j", "notices, card", Notifications, StuckCard),
		on("w", "overview", Overview),
		on("y", "catch me up", CatchUp),
		on("g G", "needs you, back", GoToNeedsYou, Return),
		on(": /", "palette", Palette),
		on("J K", "step projects", NextPlace, PrevPlace),
		on("o shift+tab", "projects, back", ProjectPicker, LastProject).as("o ⇧tab"),
		on("? ,", "help, settings", Help, Settings),
		on("d Q", "leave, stop all", Detach, QuitAll),
	},
	GroupProject: {
		on("S", "project harness", Harness),
		on("e", "notes", Notes),
		on("f", "forum", Forum),
		on("B V", "board, changes", Board, Changes),
		on(".", "its settings", ProjectSettings),
		on(`\`, "project float", Float),
	},
	GroupSession: {
		on("n p", "next, previous", NextTab, PrevTab),
		on("tab", "back to last one", PrevSession),
		on("1 2 3 4 5 6 7 8 9", "go to session", GoToTab(1), GoToTab(2), GoToTab(3), GoToTab(4), GoToTab(5),
			GoToTab(6), GoToTab(7), GoToTab(8), GoToTab(9)).as("1-9").each(),
		on("t", "new shell", NewTab),
		on("c", "new Claude", NewClaudeTab),
		on("C", "new, pick agent", NewAgentTab),
		on("x r", "close, rename", CloseTab, RenameTab),
		on("' X", "summary, clear notes", SessionSummary, ClearAgentNotes),
		on("m", "move to project", MoveTab),
		on("< >", "move up, down", MoveTabEarlier, MoveTabLater),
		on("L k", "update, runaway", ReloadTab, StopPrograms),
		on("H u", "closed, reopen", TabHistory, ReopenTab),
		on("R Y", "record, timeline", RecordFloat, Timeline),
		on("i U", "decisions, level", SessionDecisions, Decides),
		on("& *", "loose ends, tour", LooseEnds, Tour),
		on("P W", "pins, prompt", Pins, ImprovePrompt),
	},
	GroupView: {
		on("b", "sessions list", FocusList),
		on("left down up right", "go to an area", FocusLeft, FocusDown, FocusUp, FocusRight).as("arrows").each(),
		on("[ h q", "copy, link, menu", CopyMode, Grab, CopyMenu),
		on("z", "hide the lists", Zoom),
		on("v ]", "side view, past", SideView, Rewind),
	},
	GroupSplit: {
		on("s", "split with a tab", SplitPane),
		on("- M", "last or harness", SplitLast, SplitMain),
		on(`% "`, "new shell beside", ShellRight, ShellBelow),
		on("+", "Claude beside", ClaudeBeside),
		on("F ! =", "only, out, even", FillPanel, TakeOutPane, EvenPanes),
		on("; { }", "back, swap panes", LastPane, SwapPrevious, SwapNext),
		on("Z", "arrange panes", ArrangePanes),
	},
}

// prefixItem is one line of the prefix menu: its keys, what each does
// (actions is as long as keys), and how the menu writes it.
type prefixItem struct {
	shown   string
	keys    []string
	actions []Action
	label   string
	alike   bool // the label is true of any of its actions by itself
}

// on is the menu line for keys, separated by spaces, with an action for each,
// or one action that they all do. The label is at most menuLabel characters.
func on(keys, label string, actions ...Action) prefixItem {
	it := prefixItem{shown: keys, keys: strings.Fields(keys), actions: actions, label: label}
	for len(it.actions) < len(it.keys) {
		it.actions = append(it.actions, actions[0])
	}
	return it
}

// as is it with its keys written as shown ("1-9").
func (it prefixItem) as(shown string) prefixItem {
	it.shown = shown
	return it
}

// each is it with a label that is still right when some of its keys have gone.
func (it prefixItem) each() prefixItem {
	it.alike = true
	return it
}

// menuLabel is how many characters a label in the prefix menu may have.
const menuLabel = 16

// MenuItem is one line of the prefix menu.
type MenuItem struct {
	Shown string   // "n p", "1-9", ": /"
	Keys  []string // every key after the prefix it stands for
	Label string   // at most 16 characters
}

// MenuGroup is a group of the prefix menu with its lines.
type MenuGroup struct {
	Title Group
	Items []MenuItem
}

// Keymap is the resolved keys: the defaults with the settings' overrides.
type Keymap struct {
	prefix string
	direct map[string]Action
	// order is the actions with direct keys, each with its keys, in strip order.
	order []directKeys
	after map[string]Action
	// ownAfter is the key after the prefix the settings gave an action, and
	// refused why one they gave it won't do.
	ownAfter map[Action]string
	refused  map[Action]string
	// noneAfter is the actions the settings leave without a key after the
	// prefix.
	noneAfter map[Action]bool
	// quiet is a keymap made to see what a change would do: it logs nothing.
	quiet bool
	// PluginProblems is the keys the settings give plugins' commands that
	// WithPlugins couldn't, another plugin having one too, or that take
	// ordinary typing.
	PluginProblems []OwnProblem
	// added is the action of each default key marked added, unless the
	// settings gave that action a key.
	added map[string]Action
	// unknown is the settings' key names that aren't InOut's actions, set
	// aside for WithPlugins to match against plugin command ids.
	unknown map[string]string
	// overridden are InOut's own actions the settings gave a key.
	overridden map[Action]bool
	// plugins are the plugin commands in install order.
	plugins []pluginCommand
	// menu is the plugins' lines in the prefix menu, each with its group, in
	// the order they were bound.
	menu []pluginItem
}

// pluginCommand is a plugin command's place in the keymap. shown is
// every key it holds as the palette writes it, in manifest order.
type pluginCommand struct {
	action Action
	shown  []string
}

// pluginItem is a plugin's line in the prefix menu.
type pluginItem struct {
	group Group
	item  MenuItem
}

type directKeys struct {
	action Action
	keys   []string
	short  string
}

// oldNames are the settings' names that have since changed, with the action
// that does now what each did. The old rail, focus-panel and home have none.
var oldNames = map[string]Action{
	"tab-bar":      FocusList,
	"notes.open":   Notes,
	"notes.record": RecordFloat,
}

// ActionOf is the action the settings mean by name, which may be an old one.
func ActionOf(name string) Action { return cmp.Or(oldNames[name], Action(name)) }

// renamed is the settings' keys with each old name's key under its new one,
// unless the new one has a key of its own there.
func renamed(keys map[string]string) map[string]string {
	out := maps.Clone(keys)
	for old, a := range oldNames {
		key, ok := out[old]
		if !ok {
			continue
		}
		delete(out, old)
		if _, set := out[string(a)]; !set && !BarKey(key) {
			out[string(a)] = key
		}
	}
	return out
}

// ownKey is an entry of the keys setting as its keys. "bar x" is no key.
func ownKey(text string) keyname.Own {
	if BarKey(text) {
		return keyname.Own{HasDirect: true}
	}
	o, err := keyname.ParseOwn(text)
	if err != nil { // the settings refuse these as they're read
		return keyname.Own{Direct: CanonKey(text), HasDirect: true}
	}
	return o
}

// Resolve builds the keymap from s. An entry in s.Keys replaces that
// action's direct keys with the one given, or leaves it without one when
// the entry is "". One with "prefix x" in it replaces its keys after the
// prefix. Names that aren't actions are set aside for WithPlugins.
func Resolve(s settings.Settings) Keymap {
	s.Keys = renamed(s.Keys)
	km := Keymap{prefix: CanonKey(s.Prefix), direct: map[string]Action{}, after: map[string]Action{},
		added: map[string]Action{}, unknown: map[string]string{}, overridden: map[Action]bool{}}
	known := map[Action]bool{}
	for _, a := range All() {
		known[a] = true
	}
	for _, d := range defaultDirect {
		km.order = append(km.order, directKeys{d.action, d.keys, d.short})
		if text, ok := s.Keys[string(d.action)]; !ok || !ownKey(text).HasDirect {
			for _, k := range d.keys {
				if addedKeys[k] {
					km.added[k] = d.action
				}
			}
		}
	}
	wants := map[Action]string{}                            // the key after the prefix each is given
	for _, name := range slices.Sorted(maps.Keys(s.Keys)) { // in order, so a key two have goes to the same one each time
		a, given := Action(name), ownKey(s.Keys[name])
		if !known[a] {
			km.unknown[name] = s.Keys[name] // a plugin's command, maybe; WithPlugins logs it if not
			continue
		}
		if given.HasAfter {
			wants[a] = given.After
		}
		if !given.HasDirect {
			continue
		}
		key := given.Direct
		if key == km.prefix {
			key = "" // it starts the prefix, wherever it's asked for
		}
		km.overridden[a] = true
		i := km.indexOf(a)
		if i < 0 {
			km.order = append(km.order, directKeys{action: a, short: strings.ToLower(a.Label())})
			i = len(km.order) - 1
		}
		km.order[i].keys = nil
		if key != "" {
			km.order[i].keys = []string{key}
		}
	}
	// Defaults first, so an override that takes another action's key wins.
	for _, overridden := range []bool{false, true} {
		for _, d := range km.order {
			if km.overridden[d.action] != overridden {
				continue
			}
			for _, k := range d.keys {
				if k != km.prefix { // it starts the prefix, whatever has it by default
					km.direct[k] = d.action
				}
			}
		}
	}
	km.resolveAfter(wants)
	return km
}

// paletteKey is the key after the prefix that nothing else can have, as
// everything can be reached from the palette and a direct key can stop working
// (many terminals keep the cmd keys, and a plugin may be given one).
const paletteKey = ":"

// resolveAfter works out the keys after the prefix, wants being those the
// settings give. One that won't do is refused, and its action keeps the
// keys it had.
func (km *Keymap) resolveAfter(wants map[Action]string) {
	km.after, km.ownAfter, km.refused = map[string]Action{}, map[Action]string{}, map[Action]string{}
	km.noneAfter = map[Action]bool{}
	by := map[string]Action{}
	for _, a := range slices.Sorted(maps.Keys(wants)) {
		k := wants[a]
		holder, taken := by[k]
		why := km.neverAfter(a, k)
		switch {
		case k == "":
			km.noneAfter[a] = true
		case why != "":
			km.refused[a] = why
		case taken:
			km.refused[a] = string(holder) + " has it"
		default:
			by[k], km.ownAfter[a] = a, k
		}
	}
	for _, items := range afterPrefix {
		for _, it := range items {
			for i, k := range it.keys {
				if _, moved := km.ownAfter[it.actions[i]]; !moved && !km.noneAfter[it.actions[i]] {
					km.after[k] = it.actions[i]
				}
			}
		}
	}
	maps.Copy(km.after, by) // over the defaults: they take another action's
	km.after[paletteKey] = Palette
	km.after[km.prefix] = SendToTab
}

// PluginKey is one key a plugin's manifest gives a command. Key is as in the
// manifest ("prefix T" or "ctrl+shift+y"), Command the command's id
// ("tally.reset") and Label its title less "<plugin name>: ". Group is where
// the prefix menu shows a key after the prefix (Plugins when it isn't one of
// the menu's groups), and Short its label there, "" for Label.
type PluginKey struct {
	Key, Command, Label string
	Group               Group
	Short               string
}

// BarKey reports whether key is "bar <k>", a key of the tab bar InOut used to
// have. Manifests and the keys setting may still name one, and it does
// nothing.
func BarKey(key string) bool { return strings.HasPrefix(key, "bar ") }

// override is the keys the settings give plugin command id, and whether they
// give it any.
func (km Keymap) override(id string) (keyname.Own, bool) {
	text, ok := km.unknown[id]
	if !ok || BarKey(text) {
		return keyname.Own{}, false
	}
	return ownKey(text), true
}

// IsPlugin reports whether a is a plugin's command.
func (km Keymap) IsPlugin(a Action) bool {
	for _, p := range km.plugins {
		if p.action == a {
			return true
		}
	}
	return false
}

// PluginCommand is a plugin command the keymap should know about even when
// the manifest left it no key: Label is its title less "<plugin name>: ".
//
// Plugin is the id of the plugin it belongs to, which sets its place in
// install order: commands are given plugin by plugin in that order.
type PluginCommand struct{ ID, Label, Plugin string }

// WithPlugins is a copy of km with the plugins' keys added, pk in install
// order. A command may have several entries in pk, and each is bound. A key
// InOut or an earlier plugin already has, or that after the prefix would
// otherwise pass through to the tab, stays with its holder and the later
// entry goes without, logged once. A plugin never takes a key from an InOut
// action, even one the settings name: it is free only once the settings move
// the action off it. The exception is a default key marked added, which goes
// to the command the settings give it to. A settings name that is a plugin
// command's id replaces that command's direct keys with the one given, or none
// when "", or its keys after the prefix with "prefix x". A command id that is an InOut action's is logged
// and skipped. commands are every plugin command there is: a settings name
// that matches one binds its key even when the command has no entry in pk
// (its manifest key was taken, and the settings gave it another).
//
// A "bar <k>" key was the command's key in the tab bar, which InOut no longer
// has (see BarKey). In pk or the settings it does nothing: the command keeps
// its other keys.
//
// Names that match nothing are logged. With pk nil (no plugins message yet)
// only names that can't be command ids (no dot) are; a non-nil pk, even
// empty, means the plugins are known, so every unknown name is.
func (km Keymap) WithPlugins(pk []PluginKey, commands ...PluginCommand) Keymap {
	out := km
	out.direct = maps.Clone(km.direct)
	out.after = maps.Clone(km.after)
	out.order = slices.Clone(km.order)
	out.plugins = slices.Clone(km.plugins)
	out.menu = slices.Clone(km.menu)
	out.PluginProblems = nil
	logf := func(format string, args ...any) {
		if !km.quiet {
			log.Printf(format, args...)
		}
	}
	refuse := func(p PluginKey, bySettings bool, key, why string) {
		logf("keys: %s can't have %q: %s", p.Command, key, why)
		if bySettings {
			out.PluginProblems = append(out.PluginProblems, OwnProblem{p.Command, fmt.Sprintf("%s can't have %s: %s", p.Command, key, why)})
		}
	}
	used := map[string]bool{}
	skipped := map[string]bool{}
	bindDirect := func(p PluginKey, pc *pluginCommand, oi int, direct string, bySettings bool) {
		a := Action(p.Command)
		holder, held := out.direct[direct]
		if bySettings && held && km.added[direct] == holder {
			held = false
		}
		switch {
		case direct == out.prefix:
			refuse(p, bySettings, direct, WhyPrefix)
		case held:
			refuse(p, bySettings, direct, string(holder)+" has it")
		default:
			out.direct[direct] = a
			out.order[oi].keys = append(out.order[oi].keys, direct)
			pc.shown = append(pc.shown, direct)
			if text := costs(p.Command, direct); bySettings && text != "" {
				out.PluginProblems = append(out.PluginProblems, OwnProblem{p.Command, text})
			}
		}
	}
	keptAfter := map[Action]bool{} // the commands whose key after the prefix is the settings'
	bindAfter := func(p PluginKey, pc *pluginCommand, k string, bySettings bool) {
		if k == "" { // the settings leave it without one
			keptAfter[Action(p.Command)] = true
			return
		}
		if why := out.noAfter(k); why != "" {
			refuse(p, bySettings, "prefix "+k, why)
			return
		}
		out.after[k] = Action(p.Command)
		keptAfter[Action(p.Command)] = bySettings
		pc.shown = append(pc.shown, out.prefix+" "+k)
		out.menu = append(out.menu, pluginMenuItem(p, k))
	}
	at := map[Action]int{} // a command's place in out.plugins
	bindKeyless := func(c PluginCommand) {
		a := Action(c.ID)
		override, overridden := km.override(c.ID)
		if _, seen := at[a]; seen || !overridden || skipped[c.ID] {
			return
		}
		used[c.ID] = true
		if km.indexOf(a) >= 0 {
			logf("keys: plugin command %q has the same id as an action", c.ID)
			return
		}
		if override.Direct == "" && override.After == "" {
			return
		}
		out.order = append(out.order, directKeys{action: a, short: c.Label})
		out.plugins = append(out.plugins, pluginCommand{action: a})
		at[a] = len(out.plugins) - 1
		p, pc := PluginKey{Command: c.ID, Label: c.Label}, &out.plugins[at[a]]
		if override.Direct != "" {
			bindDirect(p, pc, out.indexOf(a), override.Direct, true)
		}
		if override.HasAfter {
			bindAfter(p, pc, override.After, true)
		}
	}
	// A settings key for a command that has no entry in pk is bound in its
	// plugin's turn, after that plugin's own keys, so install order decides
	// who gets a key throughout.
	var plugins []string
	pluginOf := map[string]int{}
	for _, c := range commands {
		if _, ok := pluginOf[c.Plugin]; !ok {
			pluginOf[c.Plugin] = len(plugins)
			plugins = append(plugins, c.Plugin)
		}
	}
	flushed := 0
	flushUpTo := func(n int) {
		for ; flushed < n; flushed++ {
			for _, c := range commands {
				if c.Plugin == plugins[flushed] {
					bindKeyless(c)
				}
			}
		}
	}
	for _, p := range pk {
		if i, ok := pluginOf[pluginOfCommand(commands, p.Command)]; ok {
			flushUpTo(i)
		}
		a := Action(p.Command)
		if skipped[p.Command] {
			continue
		}
		if km.indexOf(a) >= 0 {
			logf("keys: plugin command %q has the same id as an action", p.Command)
			used[p.Command] = true
			skipped[p.Command] = true
			continue
		}
		override, overridden := km.override(p.Command)
		pi, seen := at[a]
		if !seen {
			out.order = append(out.order, directKeys{action: a, short: p.Label})
			out.plugins = append(out.plugins, pluginCommand{action: a})
			pi = len(out.plugins) - 1
			at[a] = pi
		}
		pc := &out.plugins[pi]
		oi := out.indexOf(a)
		if overridden {
			used[p.Command] = true
			if !seen && override.Direct != "" {
				bindDirect(p, pc, oi, override.Direct, true)
			}
			if !seen && override.HasAfter {
				bindAfter(p, pc, override.After, true)
			}
		}
		if BarKey(p.Key) {
			continue
		}
		if k, after := strings.CutPrefix(p.Key, "prefix "); after {
			if !keptAfter[a] { // the settings' key replaces the manifest's, unless it was refused
				bindAfter(p, pc, CanonKey(k), false)
			}
		} else if !override.HasDirect { // the settings' key replaces the manifest's direct keys
			bindDirect(p, pc, oi, CanonKey(p.Key), false)
		}
	}
	flushUpTo(len(plugins))
	names := make([]string, 0, len(km.unknown))
	for name, key := range km.unknown {
		if !used[name] && !BarKey(key) && (pk != nil || !strings.Contains(name, ".")) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		logf("keys: settings name an action %q that doesn't exist", settings.Shown(name))
	}
	return out
}

// noAfter is why a plugin's command can't have k after the prefix, "" when it
// can.
func (km Keymap) noAfter(k string) string {
	if why := km.neverAfter("", k); why != "" {
		return why
	}
	if holder, taken := km.after[k]; taken {
		return string(holder) + " has it"
	}
	if holder, passes := km.direct[k]; passes {
		return "after the prefix it goes to the tab, as " + string(holder) + " has it"
	}
	return ""
}

// pluginMenuItem is p's line in the prefix menu, for key k after the prefix.
// A label too long for the menu is cut.
func pluginMenuItem(p PluginKey, k string) pluginItem {
	group := p.Group
	if !slices.Contains(groups, group) {
		group = GroupPlugins
	}
	return pluginItem{group, MenuItem{Shown: k, Keys: []string{k}, Label: cutLabel(cmp.Or(p.Short, p.Label, p.Command))}}
}

// Menu is the prefix menu: every key after the prefix, by group, each
// group's own keys before the plugins'. A group with nothing in it is left
// out.
func (km Keymap) Menu() []MenuGroup {
	var out []MenuGroup
	for _, g := range groups {
		var items []MenuItem
		for _, it := range afterPrefix[g] {
			items = append(items, km.menuItems(it)...)
		}
		for _, a := range slices.Sorted(maps.Keys(km.ownAfter)) {
			if noKeyGroup(a) == g {
				items = append(items, ownItem(km.ownAfter[a], a))
			}
		}
		for _, p := range km.menu {
			if p.group == g {
				items = append(items, p.item)
			}
		}
		if len(items) > 0 {
			out = append(out, MenuGroup{g, items})
		}
	}
	return out
}

// Each is it as Help shows it, where there's room: a row for each thing its keys do, by
// the action's whole name.
func (km Keymap) Each(it MenuItem) []MenuItem {
	for _, items := range afterPrefix {
		if slices.ContainsFunc(items, func(p prefixItem) bool { return p.alike && p.label == it.Label }) {
			return []MenuItem{it} // 1-9, and the arrows
		}
	}
	var out []MenuItem
	for _, k := range it.Keys {
		name := it.Label
		if a := km.after[k]; labels[a] != "" {
			name = a.Label()
		}
		if i := slices.IndexFunc(out, func(o MenuItem) bool { return o.Label == name }); i >= 0 {
			out[i].Keys = append(out[i].Keys, k)
			out[i].Shown = shownKeys(out[i].Keys)
			continue
		}
		out = append(out, MenuItem{Shown: shownKeys([]string{k}), Keys: []string{k}, Label: name})
	}
	return out
}

// noKeyGroup is the menu's group for an action that has no key after the
// prefix until the settings give it one, "" for one that has.
func noKeyGroup(a Action) Group {
	for _, items := range afterPrefix {
		for _, it := range items {
			if slices.Contains(it.actions, a) {
				return ""
			}
		}
	}
	switch a {
	case ToggleMotion, ToggleTheme, ChangeLayout, GroupByStage:
		return GroupView
	case PinCopied:
		return GroupSession
	case ResizeLeft, ResizeDown, ResizeUp, ResizeRight:
		return GroupSplit
	}
	return GroupGlobal
}

// menuItems is it as the settings leave it: the same line, one with the keys
// its actions have now, or, when its label names an action that has none, a
// line for each that has.
func (km Keymap) menuItems(it prefixItem) []MenuItem {
	var held []string // the keys that work, and lost whether an action has none
	var by []Action
	lost, same := false, true
	for i, a := range it.actions {
		k := it.keys[i]
		if own, ok := km.ownAfter[a]; ok {
			if slices.Contains(by, a) {
				same = false
				continue // it had two, and has the one now
			}
			if k != own && km.after[k] == a { // the palette's, which stays
				held, by = append(held, k), append(by, a)
			}
			k = own
		} else if km.after[k] != a {
			same = false
			lost = lost || !slices.ContainsFunc(it.keys, func(k string) bool { return km.after[k] == a })
			continue
		}
		same = same && k == it.keys[i]
		held, by = append(held, k), append(by, a)
	}
	switch {
	case same:
		return []MenuItem{{Shown: it.shown, Keys: slices.Clone(it.keys), Label: it.label}}
	case len(held) == 0:
		return nil
	case !lost || it.alike:
		return []MenuItem{{Shown: shownKeys(held), Keys: held, Label: it.label}}
	}
	var out []MenuItem
	for i, k := range held {
		out = append(out, ownItem(k, by[i]))
	}
	return out
}

// menuNames are the menu's words for actions whose own name, cut to fit, would
// read like another's or say too little.
var menuNames = map[Action]string{
	SplitPane:    "split with a tab",
	SplitLast:    "split, last tab",
	SplitMain:    "split, harness",
	ShellRight:   "new shell right",
	ClaudeBeside: "Claude beside",
	FillPanel:    "only this pane",
	TakeOutPane:  "take pane out",
	EvenPanes:    "even panes",
	LastPane:     "last pane",
	SwapPrevious: "swap with before",
	SwapNext:     "swap with after",
	PrevSession:  "last session",
	LastProject:  "last project",
	NextTab:      "next session",
	PrevTab:      "previous session",
	NextPlace:    "next in projects",
	PrevPlace:    "projects, before",
	ReloadTab:    "update tab",
	FocusLeft:    "area on the left",
	FocusRight:   "area at right",
	FocusDown:    "area below",
	FocusUp:      "area above",
	FocusList:    "sessions list",
	Zoom:         "hide the lists",
	Return:       "back from there",
	ResizeLeft:   "resize left",
	ResizeDown:   "resize down",
	ResizeUp:     "resize up",
	ResizeRight:  "resize right",
}

// ownItem is the menu's line for key k, which does a, by a's own name.
func ownItem(k string, a Action) MenuItem {
	label := cmp.Or(menuNames[a], strings.ToLower(a.Label()))
	return MenuItem{Shown: shownKeys([]string{k}), Keys: []string{k}, Label: cutLabel(label)}
}

// shownKeys is ks as the menu writes them: three or more numbers in a row as
// "2-9", and arrows and shift by their signs.
func shownKeys(ks []string) string {
	digit := func(i int) bool { return i < len(ks) && len(ks[i]) == 1 && ks[i][0] >= '1' && ks[i][0] <= '9' }
	var out []string
	for i := 0; i < len(ks); i++ {
		end := i
		for digit(end) && digit(end+1) && ks[end+1][0] == ks[end][0]+1 {
			end++
		}
		if end-i >= 2 {
			out = append(out, ks[i]+"-"+ks[end])
			i = end
			continue
		}
		k := ks[i]
		if arrow, ok := arrowSigns[k]; ok {
			k = arrow
		} else if rest, ok := strings.CutPrefix(k, "shift+"); ok {
			k = "⇧" + rest
		}
		out = append(out, k)
	}
	return strings.Join(out, " ")
}

var arrowSigns = map[string]string{"left": "←", "down": "↓", "up": "↑", "right": "→"}

// cutLabel is label cut to fit the menu.
func cutLabel(label string) string {
	if r := []rune(label); len(r) > menuLabel {
		return string(r[:menuLabel-1]) + "…"
	}
	return label
}

// PluginKeys is every key plugin command a holds, as the palette writes it
// ("ctrl+shift+y", "ctrl+b T"), in manifest order. A key the settings gave
// the command comes first.
func (km Keymap) PluginKeys(a Action) []string {
	for _, p := range km.plugins {
		if p.action == a {
			return slices.Clone(p.shown)
		}
	}
	return nil
}

func (km Keymap) indexOf(a Action) int {
	for i, d := range km.order {
		if d.action == a {
			return i
		}
	}
	return -1
}

// Prefix is the prefix key.
func (km Keymap) Prefix() string { return km.prefix }

// Direct is the action key k does on its own, if any.
func (km Keymap) Direct(k string) (Action, bool) {
	a, ok := km.direct[CanonKey(k)]
	return a, ok
}

// List is the action key k does inside a list block, if it isn't a move
// (keys.Nav reads those): 1-9 go to that numbered row, the block deciding
// whether that's a project or a session. These keys aren't settings'.
func (km Keymap) List(k string) (Action, bool) {
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		return GoToTab(int(k[0] - '0')), true
	}
	a, ok := listKeys[k]
	return a, ok
}

// ListKeys is every key that does a inside a list block, sorted ("esc", "q"
// for ListBack). The moves keys.Nav reads and the 1-9 rows aren't here.
func (km Keymap) ListKeys(a Action) []string {
	var out []string
	for k, la := range listKeys {
		if la == a {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// AfterPrefix is the action key k does after the prefix, if any. A direct
// key after the prefix is sent to the tab, so a program can still get it.
func (km Keymap) AfterPrefix(k string) (Action, bool) {
	k = CanonKey(k)
	if a, ok := km.after[k]; ok {
		return a, true
	}
	if k == "ctrl+space" && strings.HasPrefix(km.prefix, "ctrl+") {
		// A ctrl prefix leaves ctrl held: ctrl+space after it is space.
		if a, ok := km.after["space"]; ok {
			return a, true
		}
	}
	if _, ok := km.direct[k]; ok {
		return SendToTab, true
	}
	return "", false
}

// DirectKeys is every direct key in use, defaults and overrides, sorted.
func (km Keymap) DirectKeys() []string { return sortedKeys(km.direct) }

// PrefixKeys is every key after the prefix that does something, 1-9 and the
// prefix itself included, sorted.
func (km Keymap) PrefixKeys() []string { return sortedKeys(km.after) }

func sortedKeys(m map[string]Action) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// KeyFor is how the palette shows a's key: its direct key if it has one
// (as overrides leave it), else the prefix and the key after it, else "". A
// plugin command with several keys shows the first it holds, in manifest
// order.
func (km Keymap) KeyFor(a Action) string {
	if km.IsPlugin(a) {
		if k := km.PluginKeys(a); len(k) > 0 {
			return k[0]
		}
		return ""
	}
	if k := km.DirectKey(a); k != "" {
		return k
	}
	return km.PrefixKeyFor(a)
}

// PrefixKeyFor is action a's key after the prefix, with the prefix before it
// ("ctrl+b space"), whether or not a has a direct key too, or "" when it
// has none after the prefix.
func (km Keymap) PrefixKeyFor(a Action) string {
	if k, ok := km.ownAfter[a]; ok {
		return km.prefix + " " + k
	}
	for _, g := range groups {
		for _, it := range afterPrefix[g] {
			for i, does := range it.actions {
				if does == a && km.after[it.keys[i]] == a {
					return km.prefix + " " + it.keys[i]
				}
			}
		}
	}
	return ""
}

// DirectKeysOf is every direct key a holds, in order.
func (km Keymap) DirectKeysOf(a Action) []string {
	var out []string
	if i := km.indexOf(a); i >= 0 {
		for _, k := range km.order[i].keys {
			if km.direct[k] == a {
				out = append(out, k)
			}
		}
	}
	return out
}

// DirectKey is a's direct key as the settings leave it, or "" when it has none.
func (km Keymap) DirectKey(a Action) string {
	if i := km.indexOf(a); i >= 0 {
		for _, k := range km.order[i].keys {
			if km.direct[k] == a {
				return k
			}
		}
	}
	return ""
}

// CanonKey is k as a key press is named (see keyname.Canon).
func CanonKey(k string) string { return keyname.Canon(k) }

// ValidName reports whether k is a key name the keys setting accepts (see
// keyname.Valid).
func ValidName(k string) bool { return keyname.Valid(k) }

// pluginOfCommand is the plugin of the command with id, or "" when it isn't
// in commands.
func pluginOfCommand(commands []PluginCommand, id string) string {
	for _, c := range commands {
		if c.ID == id {
			return c.Plugin
		}
	}
	return "\x00"
}
