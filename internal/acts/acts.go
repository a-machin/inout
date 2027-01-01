// Package acts is InOut's actions as an agent runs them by name (the act call
// and inout act), and why it can't run the others.
package acts

import (
	"regexp"
	"slices"
	"strings"
)

// On is what an action is about, which the agent names.
type On int

const (
	Nothing   On = iota
	Tab          // an open tab, the agent's own when none is named
	Project      // a project, the agent's own when none is named
	Heading      // a heading in either list, by the words on it
	ClosedTab    // a tab that has closed, by its old id, the last when none is named
)

// The actions the window or the server has code of its own for.
const (
	SplitPane   = "split-pane"
	TakeOutPane = "take-out-pane"
	SwapPanes   = "swap-panes"
	ResizePane  = "resize-pane"
	EvenPanes   = "even-panes"
	FillPanel   = "fill-panel"
	ShowPanes   = "show-panes"
	Float       = "float"
	GlobalFloat = "global-float"
	CloseFloat  = "close-float"
	FloatShell  = "float-shell"
	Fold        = "fold"
	Unfold      = "unfold"
	Zoom        = "zoom"
	GoToProject = "go-to-project"
	RenameTab   = "rename-tab"
	MoveTab     = "move-tab"
	CloseTab    = "close-tab"
	ReopenTab   = "reopen-tab"
	TabHistory  = "tab-history"
	ReloadTab   = "reload-tab"
	ReloadAll   = "reload-all-tabs"
	CarryOn     = "carry-on"
	FinishUp    = "finish-up"
	FinishUndo  = "finish-up-undo"
	ToggleTheme = "toggle-theme"

	FocusProject = "focus-project"
	LeaveFocus   = "leave-focus"

	ClosingQuestions = "closing-questions"
)

// Act is an action an agent can run. One with the name of an action in
// internal/keys does what that key does, except that asking for what is open
// already leaves it open.
type Act struct {
	Name string
	What string
	On   On
	Must bool // On has to be named
	// Goes is that it takes the user somewhere or changes what shows, so it's
	// only for when they asked.
	Goes bool
	// Server is that it needs no window.
	Server bool
}

var all = []Act{
	{Name: SplitPane, On: Tab, Must: true, What: "puts a tab in a pane beside another (--beside, your own tab without it), on its right unless --side is left, up or down"},
	{Name: TakeOutPane, On: Tab, What: "takes a tab out of its split"},
	{Name: SwapPanes, On: Tab, Must: true, What: "swaps two panes of a split: the tab and the one in --beside"},
	{Name: ResizePane, On: Tab, What: "makes a pane --side wider, narrower, taller or shorter, a tenth of the panel at a time"},
	{Name: EvenPanes, On: Tab, What: "makes the panes of a tab's split the same size; the sizes they had aren't kept"},
	{Name: FillPanel, On: Tab, What: "gives a pane the whole panel, hiding the others of its split"},
	{Name: ShowPanes, On: Tab, What: "shows every pane of a tab's split again"},
	{Name: Fold, On: Heading, Must: true, What: "folds a heading in the user's lists, such as a repo's or SESSIONS"},
	{Name: Unfold, On: Heading, Must: true, What: "unfolds one"},
	{Name: Zoom, What: "hides the lists so the session has the whole window, or shows them again"},

	{Name: RenameTab, On: Tab, Server: true, What: "gives a tab the name in --name"},
	{Name: MoveTab, On: Tab, Must: true, Server: true, What: "moves a tab, and those under it, to --project (\"\" is the top level)"},
	{Name: CloseTab, On: Tab, Must: true, Server: true, What: "closes a tab, which ends its program; --confirmed is what the user said, when it's asked for"},
	{Name: ReopenTab, On: ClosedTab, Server: true, What: "opens the tab that closed last again, or the one named, without going to it"},
	{Name: ClosingQuestions, On: Tab, Must: true, Server: true, What: "asks a finished session what it didn't test, what the next one should know and what got in its way; only when the user asks you to"},
	{Name: FloatShell, On: Project, Server: true, What: "starts a shell in a project's float, or the global float for the top level, without opening the float"},
	{Name: TabHistory, Server: true, What: "lists the tabs that closed lately, newest first, with their old ids"},
	{Name: ReloadTab, On: Tab, Server: true, What: "moves a tab onto the InOut now installed, once the user has said yes to InOut's question"},
	{Name: ReloadAll, Server: true, What: "does that for every tab, asking the same way"},
	{Name: ToggleTheme, Server: true, What: "shows the other one of a light and dark pair of themes, until the computer next changes"},
	{Name: CarryOn, Server: true, What: "types \"carry on\" into the sessions a failed sign-in or a usage limit stopped, asking the same way"},
	{Name: FinishUp, Server: true, What: "has every working session finish its step, commit, say where it got to and stop, asking the same way"},
	{Name: FinishUndo, Server: true, What: "lets the sessions finish-up asked carry on, asking the same way"},

	{Name: "board", On: Project, Goes: true, What: "opens a project's board"},
	{Name: "forum", On: Project, Goes: true, What: "opens a project's forum"},
	{Name: "notes", On: Project, Goes: true, What: "opens a project's notes"},
	{Name: Float, On: Project, Goes: true, What: "opens a project's float"},
	{Name: GlobalFloat, Goes: true, What: "opens the global float"},
	{Name: CloseFloat, Goes: true, What: "closes the project float or the global one, whichever is open"},
	{Name: "harness", On: Project, Goes: true, What: "goes to a project's main agent, asking the user first when that starts it"},
	{Name: "project-changes", On: Project, Goes: true, What: "opens a project's changes"},
	{Name: "project-settings", On: Project, Goes: true, What: "opens a project's own settings"},
	{Name: GoToProject, On: Project, Must: true, Goes: true, What: "goes to a project"},
	{Name: "session-timeline", On: Tab, Goes: true, What: "opens a session's timeline"},
	{Name: "record-float", On: Tab, Goes: true, What: "opens Claude's record of a session"},
	{Name: "previous-session", Goes: true, What: "goes back to the session the user was in before this one"},
	{Name: "last-project", Goes: true, What: "goes back to the project the user was in before this one"},
	{Name: "go-to-needs-you", Goes: true, What: "goes to what has waited longest for the user"},
	{Name: "go-back", Goes: true, What: "goes back to where go-to-needs-you started"},
	{Name: "top-harness", Goes: true, What: "opens the main harness"},
	{Name: "notifications", Goes: true, What: "opens the notifications"},
	{Name: "overview", Goes: true, What: "opens the page of every session"},
	{Name: "catch-up", Goes: true, What: "opens the page of what waits, finished and is in progress"},
	{Name: "who-waits", Goes: true, What: "opens the page of which session is waiting for which"},
	{Name: "settings", Goes: true, What: "opens the settings"},
	{Name: "help", Goes: true, What: "opens the help"},
	{Name: FocusProject, On: Project, Must: true, Goes: true, What: "turns focus mode on: other projects' rows, toasts and notifications are hidden, with a count of those that need the user"},
	{Name: LeaveFocus, Goes: true, What: "turns focus mode off, and lists what waited in other projects"},
}

// Why an agent can't run the rest.
const (
	aSetting   = "it changes a setting, which this doesn't do"
	itsKeys    = "it moves the user's keys about, and an agent has no use for that"
	byName     = "go to the tab or project by name instead (goto_tab or inout goto, and go-to-project)"
	needsHands = "it's worked by hand, with the keys or the mouse"
	inList     = "it's a key inside a list"
	asksFirst  = "InOut asks the user first, and an agent can't answer for them"
	aNew       = "new_tab or start_session opens one, or inout tab new"
	aSize      = "resize-pane does that for the pane you name"
	thePins    = "the pins tool lists, adds, opens and removes them"
	aSplit     = "split-pane, swap-panes and take-out-pane do that for the tabs you name"
)

var whyNot = map[string]string{
	"quit-all": "only the user quits InOut, as every tab's program stops", "detach": "only the user closes their window",
	"carry-on-at":     "it asks for a time, and starts sessions then, so it's the user's to set",
	"usage-budget":    "it asks for a figure: set weekBudget in the project's settings instead",
	"start-goes":      "it costs several sessions, so the user is asked first: inout goes --help says how, and when it's worth it",
	"compare-goes":    "it's the user's own page, where only they pick; inout goes list has the same",
	"what-it-decides": "only the user changes how much sessions decide: ask with the settings call, project this and name decides",
	"stuck-card":      "it's the user's card about a session that needs them: flag or a decision brings one, and clearing or settling that takes it away",
	"save-command":    "it's the user's own form; inout commands save does it for you",
	"stop-programs":   "it ends programs in a session, so it's the user's to do",
	"save-setup":      needsHands, "load-setup": asksFirst, "undo-setup": asksFirst, "stop-good-moments": "a click on the line does it; to have it never come, set goodMoments to false",
	"while-away":      "it's the user's own page; project_status, forum_read and list_tabs have the same records",
	"session-summary": "it only changes how much of the Session block the user sees; project_status has what a session is on",
	"improve-prompt":  "it rewrites what the user has typed", "send-to-tab": "it's a key press, and send_to_tab types into a tab",
	"tour":              "it costs a turn, so only the user asks for one",
	"loose-ends":        "it's the user's list to answer; project_status has what each session left, and send_to_tab can ask for it",
	"clear-agent-notes": "it can't be undone; session_notes changes your own",
	"group-by-stage":    "it's how the user likes the sessions list, so it's theirs to turn on from the palette",
	"end-wait":          "inout wait end does that for your own, and another session's is the user's to end",

	"toggle-motion": aSetting, "change-layout": aSetting, "themes": aSetting, "reload-settings": aSetting,

	"new-tab": aNew, "new-claude-tab": aNew, "new-agent-tab": aNew,
	"new-shell-right": aNew + ", then split-pane", "new-shell-below": aNew + ", then split-pane", "new-claude-beside": aNew + ", then split-pane",
	"next-tab": byName, "prev-tab": byName, "next-place": byName, "prev-place": byName, "project-picker": byName, "last-pane": byName,
	"move-tab-earlier": "update_tab puts a tab at a place in the list", "move-tab-later": "update_tab puts a tab at a place in the list",
	"side-view": "open_side_view shows one beside your session",

	"focus-left": itsKeys, "focus-down": itsKeys, "focus-up": itsKeys, "focus-right": itsKeys, "focus-list": itsKeys, "session-decisions": itsKeys,
	"copy-mode": needsHands, "grab": needsHands, "copy-menu": needsHands, "rewind": needsHands, "palette": needsHands, "arrange-panes": needsHands, "pins": thePins, "pin-copied": thePins,

	// The quick keys for a split.
	"split-with-last": aSplit, "split-with-main": aSplit, "swap-pane-previous": aSplit, "swap-pane-next": aSplit,
	"resize-left": aSize, "resize-down": aSize, "resize-up": aSize, "resize-right": aSize,

	"list-down": inList, "list-up": inList, "list-top": inList, "list-bottom": inList, "list-open": inList, "list-back": inList,
	"list-fold": "fold and unfold do that for the heading you name", "search": needsHands, "next-link": inList, "prev-link": inList,
	"record": "record-float opens it", "new-project": "project_create makes one", "archive": "project_close archives one", "restore": "project_restore brings one back",
}

// All is every action an agent can run, those that go nowhere first.
func All() []Act { return slices.Clone(all) }

// Find is the action called name.
func Find(name string) (Act, bool) {
	i := slices.IndexFunc(all, func(a Act) bool { return a.Name == name })
	if i < 0 {
		return Act{}, false
	}
	return all[i], true
}

// WhyNot is why an agent can't run one of InOut's other actions, "" for one it
// can and for a name that isn't an action's.
func WhyNot(name string) string {
	if strings.HasPrefix(name, "go-to-tab-") {
		return byName
	}
	return whyNot[name]
}

var plain = regexp.MustCompile(`^[\w./:@%+-]+$`)

// Quote is s as one word of a shell command, for an undo that may be run as
// it's written.
func Quote(s string) string {
	if plain.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
