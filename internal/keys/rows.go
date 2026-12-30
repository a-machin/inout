package keys

import (
	"slices"
	"strings"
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
		words := []string{string(a), find}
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
			add(GroupUnknown, Action(name), name, "", "")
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
	"improvements.show": {"Shows the changes the weekly look back suggests to your instruction files, to accept or reject.", "weekly review"},
	"links.show":        {"Lists the links in this session, to open or pin one.", "urls web"},
	"notes.picker":      {"Lists your notes, to open one.", "find search"},
	"notes.line":        {"Adds a line you type to this tab's notes.", "write jot"},
	"notes.selection":   {"Adds the text you've selected to this tab's notes.", "copy"},
	"notes.ask":         {"Asks a Claude a quick question, in a tab of its own that closes by itself.", "quick chat"},
	"notes.asks":        {"Lists the quick questions you've asked, with their answers.", "answers"},
	"notes.keep":        {"Stops the tab of this quick question closing by itself.", "stay open"},
	"notes.refresh":     {"Writes this session's summary again now.", "summary update"},
}

var actionWords = map[Action]words{
	TopHarness:    {"Drops down the main harness, the session that looks after all your projects.", "main agent top"},
	GlobalFloat:   {"Opens or closes the float for what belongs to no project.", "popup overlay"},
	Notifications: {"Lists past notifications from every tab.", "alerts history bell messages"},
	Overview:      {"Shows every session as a card, full screen.", "all sessions cards dashboard"},
	CatchUp:       {"Shows what waits for you, what has finished and what is in progress, full screen.", "recap summary away"},
	GoToNeedsYou:  {"Goes to a session that needs you.", "waiting blocked purple question"},
	CarryOn:       {"Starts the sessions again that stopped when Claude's sign-in failed.", "login resume restart"},
	Return:        {"Goes back to where you were before you went to what needed you.", "back previous"},
	Palette:       {"Opens the palette, which finds every command, session and project.", "search find run command menu"},
	NextPlace:     {"Goes to the next row in column 1, such as the next project.", "step project down"},
	PrevPlace:     {"Goes to the row before in column 1, such as the project before.", "step project up"},
	ProjectPicker: {"Lists your projects, to switch to one.", "change open"},
	LastProject:   {"Goes back to the project you were in before this one.", "previous toggle"},
	Help:          {"Shows the keys and what they do.", "shortcuts cheat sheet manual"},
	Settings:      {"Opens settings.", "preferences options configuration"},
	Detach:        {"Closes this window and leaves everything in it running.", "leave exit detach"},
	QuitAll:       {"Ends InOut and every tab in it.", "exit quit close everything"},

	Harness:         {"Goes to this project's main agent, or back from it.", "main agent"},
	Notes:           {"Opens this project's notes.", "write"},
	Forum:           {"Opens this project's forum, where its sessions post.", "posts messages"},
	Board:           {"Opens this project's board of cards.", "kanban todo tasks cards"},
	Changes:         {"Shows what sessions have changed in this project's files.", "diff edits"},
	ProjectSettings: {"Opens this project's own settings.", "preferences options colour"},
	Float:           {"Opens or closes this project's float, with its shells.", "popup overlay shell terminal"},

	NextTab:          {"Goes to the next session in the list.", "tab down switch"},
	PrevTab:          {"Goes to the session before in the list.", "tab up switch"},
	PrevSession:      {"Goes back to the session you were in before this one.", "last toggle"},
	NewTab:           {"Opens a new shell.", "tab terminal open create"},
	NewClaudeTab:     {"Opens a new Claude session.", "tab agent open create"},
	NewAgentTab:      {"Opens a new session on an agent you pick from a list.", "tab agent codex open create"},
	CloseTab:         {"Closes the tab you're in.", "end kill stop"},
	RenameTab:        {"Gives the tab you're in another name.", "title"},
	ClearAgentNotes:  {"Clears the notes Claude has put in this session's summary.", "remove"},
	MoveTab:          {"Moves the tab you're in to another project.", ""},
	MoveTabEarlier:   {"Moves the tab you're in up the list.", "order"},
	MoveTabLater:     {"Moves the tab you're in down the list.", "order"},
	ReloadTab:        {"Moves the tab you're in onto the newest InOut you have installed. It asks first.", "restart update"},
	ReloadAllTabs:    {"Moves every tab onto the newest InOut you have installed. It asks first.", "restart update"},
	TabHistory:       {"Lists tabs you closed, to reopen one.", "history recent"},
	ReopenTab:        {"Reopens the tab you closed last.", "undo restore"},
	RecordFloat:      {"Shows what Claude has done in this session. While token use is low, r there gets one summary.", "summary summarise recap plan"},
	Timeline:         {"Shows what happened in this session, in order.", "history log events"},
	SessionDecisions: {"Goes to this session's decisions.", "questions answer"},
	ImprovePrompt:    {"Rewrites what you've typed to Claude as a clearer request.", "brief better"},
	Pins:             {"Lists what you've pinned in this tab.", "saved text"},
	PinCopied:        {"Pins the text you last copied with the mouse.", "save clipboard"},
	SideView:         {"Goes to the view beside this session, or back from it.", "panel diagram plan"},
	SplitPane:        {"Puts another tab beside this session, or takes one out.", "pane side by side"},

	SplitLast:    {"Puts the tab you were in last beside this one.", "pane side by side"},
	SplitMain:    {"Puts this project's main agent beside this session, or takes it out again.", "pane side by side harness"},
	ShellRight:   {"Opens a new shell in a pane on the right.", "split terminal vertical"},
	ShellBelow:   {"Opens a new shell in a pane below.", "split terminal horizontal"},
	ClaudeBeside: {"Opens a new Claude in a pane beside this session.", "split agent"},
	ResizeLeft:   {"Moves the edge of the pane you're in to the left.", "split resize size wider narrower"},
	ResizeDown:   {"Moves the edge of the pane you're in down.", "split resize size taller shorter"},
	ResizeUp:     {"Moves the edge of the pane you're in up.", "split resize size taller shorter"},
	ResizeRight:  {"Moves the edge of the pane you're in to the right.", "split resize size wider narrower"},
	FillPanel:    {"Shows only the pane you're in, or all of them again. The columns stay.", "split maximise full"},
	TakeOutPane:  {"Takes the pane you're in out of the split. Its tab stays open.", "remove close"},
	EvenPanes:    {"Makes the panes of a split the same size.", "equal balance resize"},
	LastPane:     {"Goes to the pane you were in before this one.", "split previous toggle"},
	SwapPrevious: {"Swaps the pane you're in with the one before it.", "split move"},
	SwapNext:     {"Swaps the pane you're in with the one after it.", "split move"},

	FocusList:    {"Moves the keys to column 2, the list of sessions.", "tabs sidebar"},
	FocusLeft:    {"Moves the keys to what is on the left.", "pane column move"},
	FocusDown:    {"Moves the keys to what is below.", "pane column move"},
	FocusUp:      {"Moves the keys to what is above.", "pane column move"},
	FocusRight:   {"Moves the keys to what is on the right.", "pane column move"},
	CopyMode:     {"Freezes the tab, to move through what it printed and copy from it.", "scroll select text"},
	Grab:         {"Puts a letter on each link, file, branch, commit and command on screen. The letter copies it, its capital types it in.", "copy hints pick url path hash labels"},
	Zoom:         {"Hides the columns so the session fills the window, or brings them back.", "zoom full screen maximise"},
	ArrangePanes: {"Resizes, swaps or takes out the panes of a split.", "size move"},
	ToggleMotion: {"Turns animation on or off.", "moving"},
	ToggleTheme:  {"Changes between light and dark.", "colours mode"},
	ChangeLayout: {"Makes the projects column a narrow strip, or wide again.", "columns"},
	Themes:       {"Lists the themes, to pick or change one.", "colours look"},

	ReloadSettings: {"Reads settings.json again, after you've changed it by hand.", "file refresh"},
	SaveSetup:      {"Saves your settings, themes, agents and roles as one file.", "export backup computer"},
	LoadSetup:      {"Loads settings, themes, agents and roles from a file.", "import restore computer"},
	UndoSetup:      {"Puts back what you had before the last setup you loaded.", "revert import"},
}
