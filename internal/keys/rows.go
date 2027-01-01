package keys

import (
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/settings"
)

// GroupUnknown is the heading over names in the file that are no action of
// InOut's or of a plugin's that is here.
const GroupUnknown Group = "Not something InOut does"

// Row is one action as the keys editor lists it.
type Row struct {
	Action        Action
	Group         Group
	Label, About  string
	Find          string   // more words that find it, its keys among them
	Direct, After []string // the keys it has, each press once
	Changed       bool     // the file has an entry for it
}

// Rows is every action there is, with a key or without: in the prefix menu's
// groups and order, then the group's that have no key after the prefix, then
// its plugins'. Names in the file that are no action come last.
func (u Setup) Rows() []Row {
	km := u.Keymap()
	set := renamed(u.Settings.Keys)
	placed := map[Action]bool{}
	by := map[Group][]Row{}
	add := func(g Group, a Action, label, about, find string) {
		if placed[a] {
			return
		}
		placed[a] = true
		_, changed := set[string(a)]
		changed = changed || len(u.unread(a)) > 0
		r := Row{Action: a, Group: g, Label: label, About: about, Direct: km.keysOf(a, DirectKey), After: km.keysOf(a, AfterKey),
			Changed: changed}
		words := append([]string{string(a), find}, a.OldLabels()...)
		for _, k := range km.DirectKeysOf(a) {
			words = append(words, k, signs(k))
		}
		for _, k := range r.After {
			words = append(words, "prefix "+k, km.prefix+" "+k, signs(km.prefix)+" "+signs(k))
		}
		r.Find = strings.TrimSpace(strings.Join(words, " "))
		by[g] = append(by[g], r)
	}
	own := func(g Group, a Action) {
		w := actionWords[a]
		if n := a.TabNumber(); n > 0 {
			w = words{"Goes to the session with that number in the list.", "jump switch"}
		}
		add(g, a, a.Label(), w.about, w.find)
	}
	for _, g := range groups {
		for _, it := range afterPrefix[g] {
			for _, a := range it.actions {
				own(g, a)
			}
		}
	}
	for _, a := range All() {
		if !placed[a] {
			own(noKeyGroup(a), a)
		}
	}
	for _, c := range u.Commands {
		g := GroupPlugins
		for _, k := range u.Plugins {
			if k.Command == c.ID && slices.Contains(groups, k.Group) {
				g = k.Group
			}
		}
		w, ok := commandWords[c.ID]
		if !ok {
			w.about = "From the " + c.Plugin + " plugin."
		}
		add(g, Action(c.ID), c.Label, w.about, w.find)
	}
	names := slices.Clone(u.Written)
	for name := range set {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if _, old := oldNames[name]; !old {
			add(GroupUnknown, Action(name), settings.Shown(name), "", "")
		}
	}
	var out []Row
	for _, g := range append(slices.Clone(groups), GroupUnknown) {
		out = append(out, by[g]...)
	}
	return out
}

// signs is k as the window shows it: ^⇧t.
func signs(k string) string {
	return strings.NewReplacer("ctrl+", "^", "alt+", "⌥", "shift+", "⇧", "super+", "⌘").Replace(k)
}

// words is what an action does, in a sentence, and more words that find it.
type words struct{ about, find string }

// commandWords are the words for the commands of the plugins InOut comes with.
// Another plugin's can only be said to be its own.
var commandWords = map[string]words{
	"decisions.overlay": {"Lists every decision that waits for you, from all your sessions, in the global float.", "questions answer all waiting"},
	"decisions.session": {"Goes to the open session's decisions, in the strip under it, and back.", "questions answer this session strip"},
	"decisions.pane":    {"Opens the open session's decisions in a panel over the terminal.", "questions answer panel"},
	"decisions.every":   {"Opens the decisions panel with every session's decisions in it.", "questions answer panel all sessions"},
	"decisions.blocked": {"Goes to a decision that a session can't carry on without.", "questions stuck waiting blocked"},
	"improvements.show": {"Shows what the weekly suggestions would change in the files that tell Claude how to work, to accept or reject.", "suggested weekly review improvements"},
	"links.show":        {"Lists the links in this session, to open or pin one.", "urls web"},
	"notes.picker":      {"Lists every note in this project, to open one.", "notes picker find search"},
	"notes.line":        {"Adds a line you type to this tab's notes.", "write jot"},
	"notes.selection":   {"Adds the text you've selected to this tab's notes.", "copy"},
	"notes.ask":         {"Asks a Claude a quick question, in a tab of its own that closes by itself.", "ask a question quick chat"},
	"notes.asks":        {"Lists the quick questions you've asked, with their answers.", "asks answers"},
	"notes.keep":        {"Stops the tab of this quick question closing by itself.", "keep this ask stay open"},
	"notes.refresh":     {"Writes Claude's record of this session, a short summary of it, again now.", "summary update"},
}

// OtherWords is what else people would call a, as Settings finds it by.
func (a Action) OtherWords() string { return actionWords[a].find + " " + commandWords[string(a)].find }

var actionWords = map[Action]words{
	TopHarness:    {"Opens the main harness, the Claude that looks after all your projects, over what you're doing. Again closes it.", "main agent top"},
	GlobalFloat:   {"Opens or closes the global float, a pop-up shell for what belongs to no project. It also has the main harness, notifications and Settings, each in its own tab.", "popup overlay terminal"},
	Notifications: {"Lists past notifications from every tab.", "alerts history bell messages unread"},
	Overview:      {"Shows every session as a card, full screen.", "all sessions cards dashboard home"},
	CatchUp:       {"Shows how your sessions are now: which wait for you, which have finished and which are working, full screen.", "recap summary status"},
	Away:          {"Shows what happened in each project during your last break of three days or more from InOut, and what is left to do. With no such break lately, it covers the last 7 days.", "holiday break recap summary since"},
	GoToNeedsYou:  {"Goes to a session that needs you.", "waiting blocked purple question approve permission"},
	StuckCard:     {"Gives the keys to the card at the top left, about a session that can't go on without you: g goes to the session, x dismisses the card, and n and p step through several.", "stuck blocked decision question popup dismiss close top left waiting"},
	StopPrograms:  {"Stops every program a session's command has started, when there are far too many and the bottom bar says so in red. It checks with you first, and the Claude or shell carries on.", "kill runaway processes fork bomb loop end"},
	FocusProject:  {"Turns focus mode on: other projects' sessions, counts and notifications are hidden until you leave it. Their sessions carry on working.", "quiet mute do not disturb concentrate hide"},
	LeaveFocus:    {"Turns focus mode off, so every project shows again, and lists the sessions in other projects that asked for you meanwhile.", "quiet unmute focus off"},
	StopMoments:   {"The line that says it's a good moment to get up doesn't come again until tomorrow. To turn it off for good, use Settings.", "break rest reminder quiet moment pause off"},
	GroupByStage:  {"Lists each project's sessions under how far their work has got: planning, building, testing, passed, in a batch, in main. Again lists them by parent.", "progress bays kanban columns sort order status"},
	CarryOn:       {"Starts the sessions again that stopped when Claude's sign-in failed or its usage limit was reached.", "login resume restart continue"},
	CarryOnAt:     {"Asks for a time, or offers when your Claude usage resets, and starts this project's stopped sessions again then. From the top level it's every project's.", "later schedule timer resume continue start usage limit"},
	UsageBudget:   {"Asks for a percentage, and stops this project's sessions once that much of your weekly Claude usage is gone. It counts your whole account's usage, not only this project's.", "limit cap percent weekly tokens cost spend money stop"},
	FinishUp:      {"Asks every working session, in every project, to finish the step it is on, commit it and stop, and shows which have, and which could not be asked. It checks with you first.", "wind down end day usage limit pause commit"},
	StartGoes:     {"Starts two to four sessions on one job, each going about it differently, to compare and pick from. It says what that costs first.", "goes attempts variants alternatives options parallel three"},
	SaveCommand:   {"Keeps a command in this project's list, with the parts that change as blanks. Find it in the palette later, fill the blanks, and have it typed in a shell or copy it.", "snippet workflow template blanks remember reuse shell saved"},
	CompareGoes:   {"Shows the sessions that went about one job differently side by side, to pick one.", "goes attempts variants alternatives side by side pick"},
	Return:        {"Goes back to where you were before you went to a session that needed you, or to the page comparing the ways a job was tried.", "previous goes card"},
	Palette:       {"Opens the palette, a box to type in that finds every command, session and project.", "search find run command menu"},
	NextPlace:     {"Goes to the next row in the list of projects.", "step project down"},
	PrevPlace:     {"Goes to the row before in the list of projects.", "step project up"},
	ProjectPicker: {"Lists your projects, to switch to one.", "change open jump"},
	LastProject:   {"Goes back to the project you were in before this one. Again returns here.", "toggle"},
	Help:          {"Shows the keys and what they do.", "shortcuts cheat sheet manual how"},
	Settings:      {"Opens settings.", "preferences options configuration customise customize"},
	Detach:        {"Closes this window and leaves everything in it running.", "leave exit quit detach"},
	QuitAll:       {"Ends InOut and every tab in it.", "exit quit close everything"},

	Harness:         {"Goes to the project's harness, the Claude that looks after this project, or back from it.", "main agent"},
	Notes:           {"Opens this project's notes.", "write"},
	Forum:           {"Opens this project's forum: messages its sessions post for each other and you, such as questions and what they decided.", "posts messages"},
	Board:           {"Opens this project's board: cards for work to do, in progress and done.", "kanban todo tasks cards"},
	Changes:         {"Shows what sessions have changed in this project's files.", "diff edits git files uncommitted review"},
	ProjectSettings: {"Opens this project's own settings.", "preferences options colour"},
	Float:           {"Opens or closes this project's float, a pop-up shell. It also has the project's harness, notes and forum, each in its own tab.", "popup overlay terminal"},

	NextTab:          {"Goes to the session below in the list, or to the project's harness, notes, forum or board when that's next.", "tab down switch"},
	PrevTab:          {"Goes to the session above in the list, or to the project's harness, notes, forum or board when that's next.", "tab up switch"},
	PrevSession:      {"Goes back to the session you were in before this one, wherever it is in the list. Again returns here.", "toggle switch jump"},
	NewTab:           {"Opens a new shell.", "tab terminal open create bash zsh"},
	NewClaudeTab:     {"Opens a new Claude session.", "tab agent open create start session chat"},
	NewAgentTab:      {"Opens a new session on an agent you pick from a list.", "tab agent codex open create"},
	CloseTab:         {"Closes the tab you're in.", "end kill stop terminate delete remove session"},
	RenameTab:        {"Gives the tab you're in another name.", "title name session"},
	SessionSummary:   {"Keeps the whole of each session's summary open under the sessions list: its plan, notes, tests and what it waits for. Again goes back to a line or two.", "expand more details session block plan steps context open close"},
	ClearAgentNotes:  {"Removes the lines Claude has added to this session's block for you to read. Its summary, Claude's record, stays. They can't be brought back.", "remove"},
	EndWait:          {"Ends what this session asked InOut to wait for, such as another session, a merge or a time, and tells it to go on without it.", "stop waiting wake"},
	WhoWaits:         {"Shows each session that is waiting for something else, such as another session, a merge or a time, with what needs you first, then what holds up the most sessions.", "blocked chain holding up waits"},
	MoveTab:          {"Moves the tab you're in to another project.", "session"},
	MoveTabEarlier:   {"Moves the tab you're in up the list.", "order"},
	MoveTabLater:     {"Moves the tab you're in down the list.", "order"},
	ReloadTab:        {"After InOut is updated, sessions and shells stay on the old version until you do this. What's running in the tab carries on, except in one from a very old InOut, which starts again. So does a forum, board or notes tab, unless something is half written there, and a plugin's tab, even if nothing is newer. It asks first, and says what will happen.", "restart version upgrade"},
	ReloadAllTabs:    {"After InOut is updated, sessions and shells stay on the old version until you do this. What's running in them carries on, except in ones from a very old InOut, which start again. So do forum, board and notes tabs, unless something is half written there, and a plugin's tab whose program has changed. It asks first, and says how many.", "restart version upgrade"},
	TabHistory:       {"Lists tabs you closed, to reopen one.", "history recent"},
	ReopenTab:        {"Reopens the tab you closed last.", "undo restore"},
	RecordFloat:      {"Shows Claude's record: a summary of this session, its plan and its links. While InOut's token use is low they aren't written by themselves, and r in it writes one.", "summary summarise recap plan"},
	Timeline:         {"Shows what happened in this session, in order.", "history log events activity"},
	Decides:          {"Opens two sliders: how much the project's sessions, or just this one, decide without you, and whether you get a notification, a card or a popup box when it's stuck.", "autonomous auto threshold step level ask approve permission blocked stuck slider decisions"},
	SessionDecisions: {"Goes to the decisions this session is waiting for you to make.", "questions answer decide choose"},
	ImprovePrompt:    {"Rewrites what you've typed to Claude as a clearer request.", "brief better rewrite"},
	Pins:             {"Lists what you've pinned in this tab.", "saved text bookmark"},
	PinCopied:        {"Pins the text you last copied with the mouse.", "save clipboard bookmark"},
	SideView:         {"Goes to the side view, a page a session can open beside itself, such as a plan or a diagram, or back from it.", "panel diagram plan"},
	SplitPane:        {"Puts another tab beside this session, or takes one out.", "pane side by side"},

	SplitLast:    {"Puts the tab you were in before this one beside it.", "pane side by side"},
	SplitMain:    {"Puts the project's harness, the Claude that looks after this project, beside this session, or takes it out again.", "pane side by side"},
	ShellRight:   {"Opens a new shell in a pane on the right.", "split terminal vertical"},
	ShellBelow:   {"Opens a new shell in a pane below.", "split terminal horizontal"},
	ClaudeBeside: {"Opens a new Claude in a pane beside this session.", "split agent"},
	ResizeLeft:   {"In a split, moves the edge after the pane you're in to the left. In the last pane, it's the edge before it.", "split resize size wider narrower"},
	ResizeDown:   {"In a split, moves the edge after the pane you're in down. In the last pane, it's the edge before it.", "split resize size taller shorter"},
	ResizeUp:     {"In a split, moves the edge after the pane you're in up. In the last pane, it's the edge before it.", "split resize size taller shorter"},
	ResizeRight:  {"In a split, moves the edge after the pane you're in to the right. In the last pane, it's the edge before it.", "split resize size wider narrower"},
	FillPanel:    {"In a split, the pane you're in takes the room of the others. Again shows them all.", "maximise maximize full zoom"},
	TakeOutPane:  {"Takes the pane you're in out of the split. Its tab stays open.", "remove close"},
	EvenPanes:    {"Makes the panes of a split the same size.", "equal balance resize"},
	LastPane:     {"Goes to the pane you were in before this one.", "split previous toggle"},
	SwapPrevious: {"Swaps the pane you're in with the one before it, counting left to right and top to bottom. The first swaps with the last.", "split move"},
	SwapNext:     {"Swaps the pane you're in with the one after it, counting left to right and top to bottom. The last swaps with the first.", "split move"},

	FocusList:    {"Moves to the list of the project's sessions, so the arrow keys work there. In a narrow window it brings out the projects list, and again puts it away.", "tabs sidebar"},
	FocusLeft:    {"Moves to the pane or list on the left, so what you type goes there.", "pane column move"},
	FocusDown:    {"Moves to the pane or list below, so what you type goes there.", "pane column move"},
	FocusUp:      {"Moves to the pane or list above, so what you type goes there.", "pane column move"},
	FocusRight:   {"Moves to the pane or list on the right, so what you type goes there.", "pane column move"},
	CopyMode:     {"Freezes the tab, to move through what it printed and copy from it.", "scroll select text clipboard selection"},
	Grab:         {"Puts a letter on each link, file, branch, commit and command on screen. Press its letter to copy one, or the capital to type it into the session.", "hints pick url links path hash branch labels"},
	CopyMenu:     {"Lists this session's last answer, branch, folder and last link, to copy one with a letter.", "clipboard reply response path url directory yank"},
	Rewind:       {"Freezes the tab and steps back through what its screen showed in the last ten minutes, also what has been drawn over since.", "rewind past history replay recording time"},
	Zoom:         {"Hides the lists of projects and sessions so the session fills the window, or brings them back.", "full screen fullscreen maximise maximize sidebar"},
	ArrangePanes: {"Resizes, swaps or takes out the panes of a split with one key each, until you press esc.", "size move"},
	ToggleMotion: {"Whether things slide and spin in the window. It's Animation in Settings.", "motion moving"},
	ToggleTheme:  {"Changes between light and dark now. To follow your computer instead, turn on \"Switch with light and dark mode\" in Settings.", "mode appearance"},
	ChangeLayout: {"Makes the list of projects a narrow strip, or wide again. It's Projects list in Settings.", "compact sidebar width"},
	Themes:       {"Lists the themes, to pick or change one.", "colours colors look appearance"},

	ReloadSettings: {"Reads settings.json again, after you've changed it by hand.", "file refresh"},
	SaveSetup:      {"Saves your settings, themes, agents and roles as one file.", "export backup computer"},
	LoadSetup:      {"Shows what a setup file would change, and loads its settings, themes, agents and roles if you say yes.", "import restore computer"},
	UndoSetup:      {"Puts back what you had before the last setup you loaded.", "revert import"},

	Tour:             {"Goes through what a finished session changed in up to six stops, each with why and what to check beside the code. The session writes it when you ask, and it says first what that costs.", "walkthrough explain review understand guide"},
	LooseEnds:        {"Lists what a finished session says it left undone, such as debug code or a missing test. You can send it back to finish them, or say they're fine.", "unfinished mostly done left behind incomplete todo"},
	ClosingQuestions: {"Asks a session that has stopped what it didn't test, what the next one should know and what got in its way, and keeps the answers with it.", "wrap up handover untested recap finished"},
}
