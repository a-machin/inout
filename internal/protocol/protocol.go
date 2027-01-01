// Package protocol is the JSON-lines protocol spoken over the server's Unix
// socket between the app and the server: one JSON object per line.
package protocol

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/tour"
	uv "github.com/charmbracelet/ultraviolet"
)

// Version is the protocol version sent in hello and welcome.
const Version = 1

// Rewind is a move through what a tab's screen showed, and the past screen it
// comes to. Screens are numbered as they came.
type Rewind struct {
	Step int   `json:"step,omitempty"` // the screen to move from, 0 for what shows now
	By   int   `json:"by,omitempty"`   // that many screens on, less than 0 for back
	Ms   int64 `json:"ms,omitempty"`   // and that much time on from there

	// In the answer Step is the screen come to. Oldest is 0 when there are none.
	Oldest int      `json:"oldest,omitempty"`
	Newest int      `json:"newest,omitempty"`
	At     int64    `json:"at,omitempty"` // when it was drawn, in Unix milliseconds
	Cols   int      `json:"cols,omitempty"`
	Rows   []string `json:"rows,omitempty"`
}

// MaxLine is the longest line a Decoder accepts.
const MaxLine = 16 << 20

// ErrTooLong is returned by Send for a message a Decoder would refuse.
var ErrTooLong = errors.New("protocol: message longer than MaxLine")

// Message types, client to server.
const (
	TypeHello   = "hello"
	TypeShow    = "show"
	TypeKey     = "key"
	TypePaste   = "paste"
	TypeWheel   = "wheel"
	TypeMouse   = "mouse"   // Message{Tab, Mouse}, to a program that tracks the mouse
	TypeHistory = "history" // also server to client
	// TypeRewind asks for what tab Tab's screen showed earlier: ID and Rewind,
	// answered with the same. Only a window that shows the tab is answered.
	TypeRewind = "rewind"
	// TypeNew asks for a new tab, with ID naming the ask. The server answers
	// the window that asked, and no other, with {Type: new, ID: the ask's,
	// Tab: the new tab's id}, after the list that has the tab. A tab that
	// ended at once may be in no list. It answers a new-project (with the
	// main agent's tab) and a reopen in the same way, before it moves the
	// window there. One it can't do is answered with an error with that ID.
	// A server from before this never answers. A shell's Text is typed at its
	// prompt once it's there, and never entered. If it wasn't typed, an info
	// with the ask's ID says why.
	TypeNew    = "new"
	TypeClose  = "close"
	TypeRename = "rename"
	// focus-mode, from a window: focus mode goes on Project, or off for "".
	TypeFocusMode = "focus-mode"
	// good-moment, to a window: nothing has needed the user for a while, so it's
	// a good moment to get up, or with no Moment that's over. From a window: it
	// isn't to be said again today.
	TypeGoodMoment = "good-moment"
	TypeMove       = "move"
	TypeRestart    = "restart"
	TypeShutdown   = "shutdown"
	// TypeReload swaps the holder of tab Tab for the build now installed,
	// keeping its program running; a holder too old to swap has its program
	// started again. TypeReloadAll does every tab. The window hears how it
	// went as an info or an error.
	TypeReload    = "reload"
	TypeReloadAll = "reload-all"
	// TypeCarryOn starts again every session that a failed sign-in stopped, or
	// that is still stopped after a usage limit has lifted.
	// The window hears how it went as an info.
	TypeCarryOn = "carry-on"
	// TypeStopPrograms ends the command in Tab that Text names, as the Stop of
	// the tab's Runaway does, and what it started. The window hears how it went as an info
	// or an error.
	TypeStopPrograms = "stop-programs"
	// TypeDesktop has the window ask its terminal to show Text as a desktop
	// notification, when the server may not be able to start the program that
	// does.
	TypeDesktop = "desktop"
	// TypeCarryAt has the stopped sessions of Project, "" for every session,
	// carry on at the time in Text: "18:00", "6pm" or "usage", for when the
	// user's usage comes back. "off" clears it, and the window hears how that
	// went as an info. With no Text it asks what "usage" would be. From the
	// server it's what is set, in Carry: sent to every window when that
	// changes, and to one that asked, with the Offer.
	TypeCarryAt = "carry-at"
	// TypeClosing asks the session in tab Tab its closing questions. The
	// window hears how that went as an info.
	TypeClosing = "closing-questions"
	// TypeLooseEnds is what the user picked for the loose ends of the session in
	// tab Tab, in Name: LooseEndsFinish sends it back to finish them, and the
	// window hears how that went as an info. LooseEndsFine clears them.
	TypeLooseEnds = "loose-ends"
	// TypeTour asks for the tour of tab Tab's change: Message{ID, Tab}. The
	// answer is another, with Tour. With TourAsk in Name it asks the tab's
	// session to write one, and an info says why when it can't. With TourCan
	// the answer has in Text why it can't be asked now, "" when it can.
	TypeTour = "tour"
	// TypeClosingHold, from the server, is Text for the window's strip while
	// what it closed waits for closing answers, and "" once that's over. From
	// the window it closes them at once.
	TypeClosingHold = "closing-hold"
	// TypeFinishUp asks every working session to finish the step it's on,
	// commit and stop. From the server it's how that is going, in Finish: sent
	// to every window when it changes, with no Finish once nobody is on it.
	// TypeFinishLook says the page has opened, so git is looked at again, and
	// TypeFinishUndo lets them all carry on. The window hears how that went as
	// an info.
	TypeFinishUp   = "finish-up"
	TypeFinishLook = "finish-look"
	TypeFinishUndo = "finish-undo"
	// TypeGoes is about several sessions on one job, in Goes. From a window it
	// asks for what Goes.Do says, with the Tab or Project a new set is for.
	// From the server it's every set, when that changes, or with an ID the
	// answer to what the window asked.
	TypeGoes = "goes"
	// TypeCommands is about a project's saved commands, in Commands. From a
	// window it asks for what Commands.Do says, and the server's answer with
	// that ID has the list as it then is. In a new message for a shell, Commands
	// says which saved command its Text was filled from.
	TypeCommands = "commands"
	// TypePick is A's choice in an offer's pop-up: Tab, ID (the offer),
	// Choice ("view", "edit", "copy" or "no") and Text, what the found item
	// had been picked as when the pop-up showed ("" for an offer still
	// waiting). The first pick for an item wins. The server sends a pick on
	// to every other window too, so a pop-up for it there closes.
	TypePick = "pick"
	// TypePopupAnswer is A's choice in a plugin's popup: ID (the popup) and
	// Choice (a choice's key, or "" for Esc). The first answer wins; the
	// server closes the popup in every other window.
	TypePopupAnswer = "popup-answer"
	// TypeCommand runs a plugin's command: Name (the command's id) and Tab
	// (the tab A was on). From a copy mode selection key it also has Text
	// (the selection) and Source (where it came from: the tab's running command,
	// else its name). A command that shows a panel is never sent as one:
	// the app sends a panel message for it. With an ID the window waits for
	// the tab the plugin goes to, as with a list-chosen's.
	TypeCommand = "command"
	// TypePanel, app to server, is the window's state for one plugin panel
	// each time it changes: Name (the panel's id), Open (its float is up
	// here) and Focus (it has the keys). Server to app (so it is also a server
	// message) it opens, closes or focuses the panel as it says, with Tab
	// the panel's tab once it has one. From an app that has connected again,
	// Before is the tab the panel had.
	TypePanel = "panel"
	// TypeDock, server to app, is what a plugin's strip under the terminal
	// asks of this window: Name (the panel's id) and Rows, the height it asks
	// for (0 for none), or Leave when the plugin is done with the keys.
	TypeDock = "dock"
	// TypeCall is a one-shot request from a command (inout hook, look, and
	// so on). A connection that opens with one gets exactly one reply and is
	// closed: it is never a window.
	TypeCall = "call"
	// TypeNotifications asks for the notification history (ID pairs the
	// reply). The reply has the same type, with Notifications newest first.
	TypeNotifications = "notifications"
	// TypePin pins Text to tab Tab (a floating terminal's pin goes to the
	// tab it belongs to). TypeUnpin removes pin Pin from tab Tab.
	TypePin   = "pin"
	TypeUnpin = "unpin"
	// TypeClearAgentNotes clears the notes Claude has put in tab Tab's summary.
	TypeClearAgentNotes = "clear-agent-notes"
	// TypeEndWaits ends what tab Tab's session waits for: the wait with ID, or
	// all of them without one. The session is told.
	TypeEndWaits = "end-waits"
	// TypeRecord asks for the long parts of tab Tab's record, which the
	// tabs list leaves out: Message{ID, Tab}. The server answers the window
	// that asked, and no other, with the same ID and Tab and the Detail
	// (none when the tab has no summary from InOut to read).
	TypeRecord = "record"
	// TypeToCopy asks for what the copy menu can't see of tab Tab:
	// Message{ID, Tab}. The server answers the window that asked with the same ID
	// and Tab, the agent's last answer as Text and the last web link in the tab as
	// Link, each "" when there's none it can read.
	TypeToCopy = "to-copy"
	// TypePoints asks for tab Tab's Points in full: Message{ID, Tab}. The
	// server answers the window that asked with the same ID and Tab, and the
	// Points. TypePointsDismiss takes point Index (from 1) of the list called
	// Name off tab Tab, or with no Index the whole list.
	TypePoints        = "points"
	TypePointsDismiss = "points-dismiss"
	// TypeStuckDismiss takes down the card about tab Tab being stuck, whose
	// Stuck.ID is Name, in every window. Nothing is answered by it.
	TypeStuckDismiss = "stuck-dismiss"
	// TypeWhenStuck is how the user hears that tab Tab's session is stuck: Text
	// is what the whenStuck setting can be, "" for its project's way.
	TypeWhenStuck = "when-stuck"
	// TypeDecides is how much sessions decide without the user: the server sends
	// Decides after welcome and whenever it changes, none while no plugin says.
	// A window asks for tab Tab's, or project Project's with no Tab, to be step
	// Index, 0 for the project's or the default. It shows the new one once the
	// server sends it.
	TypeDecides = "decides"
	// TypeImprove rewrites the draft in tab Tab's Claude as a brief. The
	// window sends it with an ID that stays the same throughout, and Improve
	// saying what to Do. The server answers that window alone, with the ID
	// and how it went as State: to start, ImproveDraft with what's typed, then
	// ImproveBrief; to take, ImproveTaken; and to either ImproveFailed.
	TypeImprove = "improve"
	// TypeActive says A is using the window: a key, click, wheel notch or
	// paste the window handled itself (scrolling back, copy mode, a menu),
	// which the server wouldn't otherwise see. Sent at most every few
	// seconds, and only to a server whose welcome has TakesActive: an older
	// server answers a type it doesn't know with an error the window shows.
	TypeActive = "active"
	// TypeReopen reopens a recently closed tab: the one whose old id is
	// Tab, or with no Tab, the one at Index (0 the newest). The server
	// moves the window to it, or answers with an error that there is none.
	//
	// With Session it opens that Claude conversation instead, which a found
	// row names: the tab already in it, else a tab resuming it.
	//
	// With AskFolder, a tab whose folder has gone isn't opened: the answer is
	// folder-gone. Without it, it opens where folder-gone would offer.
	TypeReopen = "reopen"
	// TypeFolderGone answers a reopen: the folder of the closed tab Tab, or
	// of the conversation Session, has gone. Name is the tab's, Text says so
	// and Path is the folder it can open in instead: its repo's main folder, or
	// the home folder. A reopen with that Path, and no AskFolder, opens it.
	//
	// For a git worktree, Choices are the answers there are, OpenInWorktree and
	// OpenInMain, and the reopen has the one picked as its Choice.
	//
	// With no ID it answers nothing. With Open true it asks where Tab, which is
	// asleep, opens, and an open-where has the answer. Without, that has been
	// answered in another window.
	TypeFolderGone = "folder-gone"
	// TypeOpenWhere is the answer about the sleeping Tab: Choice.
	TypeOpenWhere = "open-where"
	// TypeFind asks for the sessions, open or closed, whose name, project or
	// conversation has every word of Text. Kind "open" or "closed" asks for
	// those only, and "closed" with no Text for the last closed. Kind "recent"
	// is the few Claude sessions that closed last, less Asks and harnesses,
	// and takes no Text. The server
	// answers the window that asked, and no other, with the same ID and
	// Found, best first; Reading says it hasn't read every conversation yet.
	// A newer ask replaces one still waiting. With Open the palette has just
	// opened: the server reads what conversations have gained, and answers
	// the window's last ask again if that finds more. Only sent to a server
	// whose welcome has TakesFind.
	TypeFind = "find"
	// TypeFinished asks for the sessions that may be closed (ID pairs the
	// reply), which can take seconds. The reply, to the window that asked, has
	// the same type, with Finished. With Finished set the window asks to close
	// those, as it showed them: each is looked at again and only closed if
	// nothing is left to do in it that wasn't shown. The reply is then what's
	// still open, with Text saying how it went. Only sent to a server whose
	// welcome has TakesFinished.
	TypeFinished = "finished"
	// TypeClosedTabs asks for the recently closed tabs (ID pairs the
	// reply). The reply has the same type, with Closed newest first, and
	// the server sends one with no ID to every window whenever they change.
	TypeClosedTabs = "closed-tabs"
	// TypeAgents asks for the agents a session can run, and which one a new
	// session in Project (else the one the window is in) does. With Global
	// it's the one settings.json gives, whatever project the window is in. The answer has
	// the same type and ID, with Agents: that one first, and those that can't
	// start last.
	TypeAgents = "agents"
	// TypeSettingsChanged says settings.json changed. From a window, the
	// server reads it again; the server then sends it on to every other
	// window, so each reads it again too. The server also sends it when a
	// theme's file changed, and when Light did.
	TypeSettingsChanged = "settings-changed"
	// TypeThemeSide has every window show the light side of a light and dark
	// pair of themes, or with no Light the dark one, until the computer next
	// changes between them. The window is answered with its ID and the side
	// that then shows; the others are sent TypeSettingsChanged.
	TypeThemeSide = "theme-side"
	// TypeProject switches the window to project Project ("" the top
	// level): it moves to the project's first tab in tree order, unless
	// it is on one of the project's tabs already.
	TypeProject = "project"
	// TypeNext, TypePrevious and TypeGoToNumber move the window through
	// the tabs of its project in tree order: to the next or previous one
	// (going round at the ends), or to the one at Index (1 the first).
	TypeNext       = "next"
	TypePrevious   = "previous"
	TypeGoToNumber = "go-to-number"
	// TypeMoveTab moves tab Tab, and every tab under it, to project
	// Project ("" the top level), by the rules the harness's move_tab
	// follows (one main agent per project).
	TypeMoveTab = "move-tab"
	// TypeNewProject makes a project named Name, with a main agent in the
	// planner role, and moves the window to it.
	TypeNewProject = "new-project"
	// TypeArchiveProject closes every tab of project Project and archives
	// it. The window asks A first about tabs whose programs are running,
	// as it does before closing a tab.
	TypeArchiveProject = "archive-project"
	// TypeRestoreProject brings archived project Project back into the
	// project lists, as active now. The tabs it kept are there again; closed
	// ones aren't reopened. It's refused while another project that isn't
	// archived has its name.
	TypeRestoreProject = "restore-project"
	// TypeRepoHome gives the repo project Project is in a home of its own, a
	// new project called after the repo with a main agent, when A asks for
	// one. The window stays where it is. The answer, to that window only, has
	// the same type and ID; an error says why there's none.
	TypeRepoHome = "repo-home"
	// TypeRenameProject gives project Project the name Name: trimmed,
	// not empty, and refused when another project that isn't archived has
	// that name.
	TypeRenameProject = "rename-project"
	// TypeProjectSet, from a project's settings page, changes one thing of
	// project Project: Name says which, "name", "repo" or a setting a project
	// can have, and Text what to (as typed: "off", "24"). With Clear it goes
	// back to what it is without the project: the main setting, or for the
	// repo the one its tabs are in. The answer, to that window only, has the
	// same type and ID; an error says why it was refused. With Undoes it
	// takes back that change to the project instead (package settingslog),
	// refused when it isn't as it was at Text, its time. An answer with Text
	// was done, but isn't in the list of changes, so it can't be undone.
	TypeProjectSet = "project-set"
	// TypeSettingsNoted, to every window, is a change in the list of changes
	// that isn't in a settings file, such as a project's name.
	TypeSettingsNoted = "settings-noted"
	// TypeHarness, from a window, opens the harness for its float,
	// starting it fresh when it has been idle (ID pairs the reply). With
	// Project set it opens that project's main agent instead, with none of
	// the harness's fresh-start rules (a project with no main agent gets
	// the harness). The reply has the same type, with Tab the harness's
	// id, and only comes once the harness is ready to show; an error says
	// why there is none.
	TypeHarness = "harness"
	// TypeForum moves the window to project Project's forum tab, opening
	// it when it isn't open; an error (ID pairs it) says why it couldn't.
	TypeForum = "forum"
	// TypeForumAt says the user is going to the post with id Text in project
	// Project's forum, so its tab opens it. The window sends it before it goes
	// to the tab.
	TypeForumAt = "forum-at"
	// TypeForumSeen says a window opened project Project's forum, so the
	// posts up to now count as seen.
	TypeForumSeen = "forum-seen"
	// TypeForumAll, from a window, asks for every forum post for its
	// search (no fields). The reply, to that window only, has the same type
	// and ForumAll.
	TypeForumAll = "forum-all"
	// TypeAway, to a window, says the user has been away: Away has from when to
	// when, with Read false. It comes after a window's hello, and to every
	// window at the first key or click after the break. Once a window has
	// asked, the others get it with no Away: there's nothing to offer. From a window it asks what happened, and
	// the answer, to that window only, has the same type, with Read true. With no
	// fields the user is opening the page. With Away it's about Away's time, for a
	// page that opened or is read again by itself, which isn't the user being back.
	TypeAway = "away"
	// TypeBoard moves the window to project Project's board tab, opening
	// it when it isn't open. Its repo has one between its projects, and any
	// others are closed: Tab is the one to keep, when the window has it in a
	// pane.
	TypeBoard = "board"
	// TypeNotes moves the window to project Project's notes tab ("" is the
	// top level's), opening it when it isn't open; an error (ID pairs it)
	// says why it couldn't.
	//
	// With Stay, any of TypeForum, TypeBoard and TypeNotes opens the tab and
	// leaves the window where it is, for a window to show it in a float. The
	// answer, to that window only, has the same type and ID, with Project
	// and the tab's id in Tab, and comes after a list that has the tab.
	// Opening the forum this way doesn't count as having seen it: the window
	// says so when it shows it (TypeForumSeen).
	TypeNotes = "notes"
	// TypeSpaceTab asks for the tab of a plugin's space of kind "tab": ID,
	// Space (the space's id) and, for one in a project's float, Project. It's
	// opened when it isn't open. The answer, to that window only, has the same
	// type and ID, with the tab's id in Tab, and comes after a list that has
	// the tab; an error (ID pairs it) says why there's none.
	TypeSpaceTab = "space-tab"
)

// Message types, server to client.
const (
	TypeWelcome = "welcome"
	TypeTabs    = "tabs"
	TypeScreen  = "screen"
	TypeError   = "error"
	// TypeInfo is something the window should say in its strip that isn't
	// an error: Tab and Text.
	TypeInfo = "info"
	// TypeTyping says that a shell's Text is about to be typed in tab Tab, with
	// ID the ask's, and TypeTyped that Text is being typed now. They go to the
	// window that asked, which keeps the user's keys from that shell until the
	// command has been on screen. An info with the same ID says it wasn't typed.
	// While nobody has entered it, a window that goes to the tab, or whose key
	// there was dropped (Read), gets a TypeTyped too, with no ID, and no Text when
	// the server has restarted since. TypeTypedOver says that Tab's has been
	// entered, to every window whose hello has MarksRead, or that it has none, to
	// one that goes to it.
	TypeTyping    = "typing"
	TypeTyped     = "typed"
	TypeTypedOver = "typed-over"
	TypeReply     = "reply" // the answer to a call
	// TypeNote is a line Claude flagged its tab with (inout look), for a
	// window on the tab to show for a moment: Tab and Text.
	TypeNote = "note"
	// TypeOffer is a file Claude offers from a tab (inout offer), for a
	// window on the tab to show in a pop-up: Tab, ID (the offer), Path and
	// Line (0 for none).
	TypeOffer = "offer"
	// TypeToast is a plugin's toast: Tab (what it is about, or "" for
	// none), Name (the plugin's name) and Text. A window on Tab is never
	// sent it.
	TypeToast = "toast"
	// TypeAsk is a question of InOut's own that only A may answer, such as
	// whether to install a plugin an agent asked for: ID, Name (its title),
	// Text (its body), Whole (its body with what Text leaves out, for the key v,
	// "" when it leaves nothing out) and Choices (y's and n's labels, and v's when it has one), with Open true to show
	// it, in any tab, and false to take it away. A window answers with ID and
	// Choice, "y" or "n". The first answer wins. Tab is the session that asked,
	// "" when none did. With that a window can also send the Choice AskAside,
	// for the user who has gone to that session before answering: the question
	// waits, and every window is sent it with the same Choice.
	TypeAsk = "ask"
	// TypePopup is a plugin's popup for a window on Tab: ID (the popup),
	// Name (its title), Text (its body) and Choices, with Open true to show
	// it and false to close it (answered elsewhere, replaced, or its plugin
	// stopped).
	TypePopup = "popup"
	// TypePlugins is what the plugins add (Plugins), sent after welcome and
	// again whenever the plugins change.
	TypePlugins = "plugins"
	// TypeProjectSettings is every project's own settings (ProjectSettings),
	// sent after welcome and again whenever one really changed.
	TypeProjectSettings = "project-settings"
	// TypeTheme is InOut's colours (Data, a Theme), for a program that made the
	// theme-watch call: once at first, and again whenever one changes.
	TypeTheme = "theme"
	// TypeNotified is one new entry of the notification history, in
	// Notifications, sent to every window as it is recorded.
	TypeNotified = "notified"
	// TypeSpace asks a window on the tab float Tab belongs to to show its
	// floating space on Tab: a plugin opened that space tab with
	// space/open.
	TypeSpace = "space"
	// TypeSpaceHide asks every window to hide the popover on space tab Tab,
	// if it shows: a plugin asked with space/hide. Its program keeps
	// running. It also closes the float over a tab A went to from plugin
	// tab Tab in it, in the window that went: Focused is where to.
	TypeSpaceHide = "space-hide"
	// TypeUncover asks a window that is on tab Tab already to close the float
	// over it, as going to it from another tab does. One A is typing in stays,
	// but with Input, when A asked for it from the float.
	TypeUncover = "uncover"
	// TypeOpenSpace asks a window showing tab Tab to open plugin space
	// Space (its id) over it, as if A had asked there: a program running in
	// Tab asked with the space-open call.
	TypeOpenSpace = "open-space"
	// TypeShell asks a window to show shell Tab, of project Project ("" for
	// a global one), in its float (inout goto on a shell). The server doesn't
	// move the window: from another project the window goes to Project itself.
	TypeShell = "shell"
	// TypeEscUnused tells a window showing tab Tab that the program in it had
	// no use for the esc A pressed there (the esc-unused call), so the window
	// may use it, as to close the float the tab is in.
	TypeEscUnused = "esc-unused"
	// TypeEscUsed tells a window that the program in tab Tab used the esc A
	// pressed there, as to leave a text box, so the window leaves its float up.
	TypeEscUsed = "esc-used"
	// TypeListRows is the rows of a plugin's list (List, ListRows), sent
	// to every window when the plugin sets them and to a window that says
	// hello. No rows means the list is empty (or its plugin has gone).
	TypeListRows = "list-rows"
	// TypeListClose asks a window showing list List to close it.
	TypeListClose = "list-close"
	// TypeListChosen, from a window, is a row picked in a plugin's list:
	// List, Row (the row's id), ListKey ("enter" for Enter or a click, or
	// one of the list's keys) and Tab (the tab the window was on). With an
	// ID the window waits for the tab the plugin goes to, and is answered as
	// a new is.
	TypeListChosen = "list-chosen"
	// TypeListOpened, from a window, is a plugin's list dropped: List, and
	// Tab (the tab the window was on). The server tells the list's plugin.
	TypeListOpened = "list-opened"
	// TypeInput is a plugin asking for a line of text on Tab: ID (the
	// input), Title and Text (what the field starts with). It goes to the
	// window A last typed in when that window is on Tab, and to any window
	// that goes to Tab while it waits.
	TypeInput = "input"
	// TypeInputAnswer, from a window, is A's answer to input ID: Text, or
	// Cancelled for Esc or a blank line. The first answer wins; the server
	// closes the input in every other window. With an Ask the window waits
	// for the tab the plugin goes to, as with a list-chosen's ID.
	TypeInputAnswer = "input-answer"
	// TypeInputClose asks a window to drop input ID: answered elsewhere,
	// replaced, or its plugin stopped.
	TypeInputClose = "input-close"
)

// An agent's side view, shown beside its session.
const (
	// TypeSide is the side view of tab Tab (Side), for a window on it. The
	// tab list that names the view (TabInfo.Side, with the same Rev) can come
	// before it or after it. Once the view has come, a list with no Side for
	// the tab means it has closed, and the closed view never comes after that
	// list. A view set later has a higher Rev.
	TypeSide = "side"
	// TypeSideClose, from a window, closes tab Tab's side view if it is
	// still the one titled Title.
	TypeSideClose = "side-close"
	// TypeDevServer, from a window, does Op, "dev-start", "dev-stop" or "dev-restart", to
	// dev server Name, a ServerInfo.Key, of project Project.
	TypeDevServer = "dev-server"
)

// What inout restart and inout update ask first. A yes to one lets the program
// that asked restart the server, so InOut keeps knowing what older ones ask.
const (
	AskRestart = "Restart InOut?"
	AskUpdate  = "Update InOut?"
	AskPutBack = "Put the previous InOut back?"
)

// RestartQuestions is those.
var RestartQuestions = []string{AskRestart, AskUpdate, AskPutBack}

// Theme is InOut's colours as a program is told them: #rrggbb by the names a
// plugin knows them by (accent, needs_you), and whether they're dark words on
// a light background.
type Theme struct {
	Light   bool              `json:"light"`
	Colours map[string]string `json:"colours"`
}

// TypeSplits is every split there is (Splits), which the windows share. A
// window sends it each time the user changes one, only to a server whose welcome has
// TakesSplits, with Asked counting its changes on this connection. The server
// keeps them and sends them to every window, before its first tab list too,
// with Asked the last of that window's changes it had taken: one from before
// the window's latest change is out of date.
const TypeSplits = "splits"

// TypeAct asks a window whose hello has TakesActs to do one of InOut's actions
// for an agent (Act, with ID). The window answers with the same type and ID,
// and an Act saying how it went.
const TypeAct = "act"

// An Act's Undo when the user was taken somewhere: going back to the tab they
// were on does it, or only their Esc does.
const (
	ActUndoBack = "back"
	ActUndoEsc  = "esc"
)

// ActMayGo is the Act that does nothing: it asks whether the window may be taken
// to another tab now, or its user is in the middle of something.
const ActMayGo = "may-go"

// Act is an action a window is asked for, or the window's answer.
type Act struct {
	// Name is the action's (internal/acts) and By the session that asked, as
	// the bottom bar names it. Tab, Beside, Side, Project and Heading are what
	// it's about, as far as it's about any.
	Name    string `json:"name,omitempty"`
	By      string `json:"by,omitempty"`
	Tab     string `json:"tab,omitempty"`
	Beside  string `json:"beside,omitempty"`
	Side    string `json:"side,omitempty"`
	Project string `json:"project,omitempty"`
	Heading string `json:"heading,omitempty"`

	// Said is what was done, and Undo the action that puts it back, "" when
	// none does. Why is why nothing was done, and Busy that the user is in the
	// middle of something there, so it may be asked again in a moment.
	Said string `json:"said,omitempty"`
	Undo string `json:"undo,omitempty"`
	Why  string `json:"why,omitempty"`
	Busy bool   `json:"busy,omitempty"`

	// Unsent, to the window, is that the tab with its keys has something half
	// typed or a question up, which only matters while a program has the keys.
	// In an answer that's Busy it's why.
	Unsent bool `json:"unsent,omitempty"`

	// From is the tab that asks to go somewhere: a float it's in itself is no
	// reason to wait.
	From string `json:"from,omitempty"`

	// Offer, to the window, is that this is the last try: when it would be Busy
	// it keeps the action for the user to take up on a key, and Offered is its
	// answer that it has. A window from before this answers Busy.
	Offer   bool `json:"offer,omitempty"`
	Offered bool `json:"offered,omitempty"`
}

// SideInfo names a tab's side view. Rev goes up each time the view is set.
type SideInfo struct {
	Title string `json:"title"`
	Rev   int64  `json:"rev"`
}

// What a notification says happened.
const (
	NotifyNeedsYou = "needs_you"
	NotifyDone     = "done"
	NotifyLook     = "look"
	NotifyOffer    = "offer"
	NotifyPlugin   = "plugin"
	// NotifyForum is a new post in a project's forum.
	NotifyForum = "forum"
	// NotifyStarted is a Claude session starting in a tab.
	NotifyStarted = "started"
	// NotifyInOut is InOut itself telling A something, as when it moves
	// Claude Code's hooks to the inout that is running.
	NotifyInOut   = "inout"
	NotifyStopped = "stopped"
	// NotifySignedOut is every session stopping as Claude's sign-in failed, and
	// NotifyLimit at a usage limit. They have no tab.
	NotifySignedOut = "signed-out"
	NotifyLimit     = "usage-limit"
)

// Message is every message in both directions. Only the fields a type uses
// are set; the rest are omitted from the JSON.
type Message struct {
	Type string `json:"type"`
	// ID pairs a history request with its reply, and an error with the request it answers.
	ID string `json:"id,omitempty"`

	// hello, welcome
	Version int `json:"version,omitempty"`
	// Build, in welcome, is the server's build (its version string), so an
	// app can tell when it is talking to a server from an older build. In
	// hello it is the window's own build, so the server can tell A a window
	// is older than it (an older window sends none).
	Build string `json:"build,omitempty"`
	// TakesActive, in welcome, says the server understands active messages.
	TakesActive bool `json:"takesActive,omitempty"`
	// TakesFind, in welcome, says the server understands find messages.
	TakesFind bool `json:"takesFind,omitempty"`
	// TakesFinished, in welcome, says the server understands finished messages.
	TakesFinished bool `json:"takesFinished,omitempty"`
	// finished: the sessions that may be closed, or to close.
	Finished []FinishedSession `json:"finished,omitempty"`
	// TakesSplits, in welcome, says the server keeps splits.
	TakesSplits bool `json:"takesSplits,omitempty"`
	// ShowsOnly, in welcome, is why the window can only show things, for one
	// opened in a shell in one of InOut's own tabs, "" when it can do them all.
	ShowsOnly string `json:"showsOnly,omitempty"`
	// NoWindow, in the error that answers hello, says the program won't be given
	// a window however often it asks.
	NoWindow bool `json:"noWindow,omitempty"`
	// TakesTabChanges, in hello, says the window understands tabs messages
	// with Changes. An older window doesn't say, and gets whole lists.
	TakesTabChanges bool `json:"takesTabChanges,omitempty"`
	// TakesAsks, in hello, says the window shows ask messages. An older one
	// doesn't, so it isn't counted as somewhere to ask.
	TakesAsks bool `json:"takesAsks,omitempty"`
	// TakesActs, in hello, says the window understands act messages.
	TakesActs bool `json:"takesActs,omitempty"`
	// Front, in hello, is how to bring the window's terminal to the front.
	Front *Front `json:"front,omitempty"`
	// MarksRead, in hello, says the window marks keys and pastes with Read. One
	// that doesn't has only the server's short wait after a command is typed.
	MarksRead bool `json:"marksRead,omitempty"`
	// Read, on a key or a paste, says the window let it through after a command
	// typed for the user in Tab was read there. Without it, it does nothing
	// while the command waits. On a typed message, that a TypeTypedOver will say
	// when it has been entered: an older server doesn't.
	Read bool `json:"read,omitempty"`
	// NeedsYou, in welcome, is the tab waiting longest on A (its Claude
	// needs A, or flagged it), for a window to open on; "" when none is.
	NeedsYou string `json:"needsYou,omitempty"`
	// welcome, settings-changed, theme-side: a pair of themes shows its light
	// side.
	Light bool `json:"light,omitempty"`

	// finish-up, from the server.
	Finish *Finish `json:"finish,omitempty"`
	// Commands goes with a commands message, and with a new one that types a
	// saved command.
	Commands *Commands `json:"commands,omitempty"`
	// Goes goes with a goes message.
	Goes *Goes `json:"goes,omitempty"`
	// carry-at, from the server.
	Carry *Carry `json:"carry,omitempty"`

	// show: what the client displays, at what size, and which one has focus.
	Shown   []ShownTab `json:"shown,omitempty"`
	Focused string     `json:"focused,omitempty"`
	// Strip, in show, is the tab of the plugin strip under the session while
	// A is in it, a float over it included. Focused stays the session.
	Strip string `json:"strip,omitempty"`
	// Input, in show, says the show follows A's own input in this window
	// (a click that went to a tab), so the server counts the window as the
	// one last used, as it does for a key.
	Input bool `json:"input,omitempty"`
	// Covered, in show, says a page of the window's own (the settings
	// page) covers the focused tab: the server keeps it at
	// its size and focus, but A isn't looking at it, so it can be woken.
	Covered bool `json:"covered,omitempty"`
	// Behind, in show, says A is in another app, or another window of the
	// terminal: what the window shows isn't being looked at, so A is told of
	// its news as of any other tab's. False from a terminal that doesn't say.
	Behind bool `json:"behind,omitempty"`
	// SearchFrom, in show, is the tab search was opened from while it
	// previews another: A goes back to it on leaving search.
	SearchFrom string `json:"searchFrom,omitempty"`
	// Asked numbers the moves A makes in a window, from 1 on each connection:
	// in a show with Input and in project it's that move's own. In tabs, and in
	// a screen with Focused, it's one more than the last the server had taken
	// when it said so, so the window can tell one from before its last move. 0
	// is from a side that doesn't say.
	Asked int `json:"asked,omitempty"`
	// Viewing, in show, is the project column 2 lists while the window is on
	// its repo's main agent, which is in another project: A is in it too.
	Viewing string `json:"viewing,omitempty"`
	// HiddenPanes, in show, is the panes of the split of the window's own tab that
	// aren't on screen, as that tab fills the panel or there's no room for them:
	// in the order they'd take the keys if it closed, each at the size it would
	// then have.
	HiddenPanes []ShownTab `json:"hiddenPanes,omitempty"`

	// Tab names the tab the message is about (key, paste, wheel, history,
	// close, rename, move, screen). In new, it is the tab to open the new
	// one after, when that isn't the window's focused tab (the tab under
	// the harness's float).
	Tab string `json:"tab,omitempty"`

	// key
	Key *Key `json:"key,omitempty"`

	// paste text, error text, a command's selection.
	Text string `json:"text,omitempty"`
	// Link, in to-copy, is the last link in the tab.
	Link string `json:"link,omitempty"`
	// Source, in command, is where a selection came from.
	Source string `json:"source,omitempty"`

	// wheel
	Up  bool `json:"up,omitempty"`
	X   int  `json:"x,omitempty"`
	Y   int  `json:"y,omitempty"`
	Mod int  `json:"mod,omitempty"`

	// mouse
	Mouse *MouseEvent `json:"mouse,omitempty"`

	// history request. Plain asks for text without styling. From is a line
	// number: Dropped plus the index from the oldest line held, so it names
	// the same line however many have dropped off since.
	From  int  `json:"from,omitempty"`
	Count int  `json:"count,omitempty"`
	Plain bool `json:"plain,omitempty"`

	// rewind, and its answer
	Rewind *Rewind `json:"rewind,omitempty"`

	// new
	Kind string   `json:"kind,omitempty"`
	Argv []string `json:"argv,omitempty"`
	Cwd  string   `json:"cwd,omitempty"`
	Name string   `json:"name,omitempty"`
	// Plugin, in input and popup, is the id of the plugin that asked, so the
	// window knows whether the keys it's getting asked for it.
	Plugin string `json:"plugin,omitempty"`
	// FloatOf, in new, is the tab whose Pin or Space is asked for.
	FloatOf string `json:"floatOf,omitempty"`
	// FloatShell, in new, asks for a shell that belongs to a float and to no
	// tab: project Project's, in the project's folder, or with no Project a
	// global one, in the folder of tab Tab (the one open). It's always a new
	// one. The answer is new's.
	FloatShell bool `json:"floatShell,omitempty"`
	// Pin, in new with FloatOf, asks for a space tab showing that pin of
	// the tab: the one already open, if there is one. In unpin it is the pin
	// to remove.
	Pin string `json:"pin,omitempty"`
	// Space, in new with FloatOf, asks for a plugin's space tab of that
	// tab: the space's id, as a command's Space names it. Asking again
	// makes no second one.
	Space string `json:"space,omitempty"`

	// move: the new position.
	To int `json:"to,omitempty"`

	// offer, pick: the file offered and the line to open it at; what A picked.
	Path   string `json:"path,omitempty"`
	Line   int    `json:"line,omitempty"`
	Choice string `json:"choice,omitempty"`

	// popup: its choices; whether it opens or closes (also panel).
	Choices []Choice `json:"choices,omitempty"`
	Open    bool     `json:"open,omitempty"`
	// Leave, with TypeDock, is a strip handing the keys back. Text is why, when
	// it did so by itself. With Rows it's why the strip has just put something
	// else under the user's keys.
	Leave bool `json:"leave,omitempty"`
	// Keep, with TypeDock, is a strip that always has a line for a session
	// Claude runs in, so its box needn't go while its plugin is asked.
	Keep bool `json:"keep,omitempty"`
	// Exited, with TypePanel not open, is a panel whose program ended by
	// itself rather than one closed.
	Exited bool `json:"exited,omitempty"`
	// Started, with TypePanel open, is the answer to a window that opened the
	// panel, with its tab, rather than a plugin showing it. A server from
	// before it never says so.
	Started bool `json:"started,omitempty"`
	// Before, with TypePanel open, is the tab the window's panel had before the
	// window connected again.
	Before string `json:"before,omitempty"`
	// Card, with TypeDock, says Text is the strip's details card, one line
	// to a row, "" for none.
	Card bool `json:"card,omitempty"`
	// Typing marks a popup asking whether a plugin may type its body into
	// the tab: the window shows the body whole or not at all, never cut.
	Typing bool `json:"typing,omitempty"`
	// panel: whether the panel has the keys.
	Focus bool `json:"focus,omitempty"`

	// plugins: what the plugins add.
	Plugins *PluginsInfo `json:"plugins,omitempty"`

	// project-set: it goes back to what it is without the project.
	Clear bool `json:"clear,omitempty"`
	// project-set: the id of the change to take back.
	Undoes string `json:"undoes,omitempty"`

	// ask: the body with everything in it.
	Whole string `json:"whole,omitempty"`

	// project-settings: every project's settings.
	ProjectSettings []ProjectSettings `json:"projectSettings,omitempty"`
	// Decides is for the decides message.
	Decides *Decides `json:"decides,omitempty"`

	// list-rows, list-close, list-chosen: a plugin's list, its rows, and
	// the row picked with which key.
	List     string    `json:"list,omitempty"`
	ListRows []ListRow `json:"listRows,omitempty"`
	// ListNote goes after a list's title, as the notifications list's
	// "· 3 new" does ("" for nothing).
	ListNote string `json:"listNote,omitempty"`
	Row      string `json:"row,omitempty"`
	ListKey  string `json:"listKey,omitempty"`

	// input, input-answer: the input's title, and whether A cancelled it.
	// An input's Name is the plugin command that asked for it, if any.
	Title     string `json:"title,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
	// Ask, in input-answer, is what ID is in list-chosen: ID is the input's.
	Ask string `json:"ask,omitempty"`

	// tabs: the server's list of tabs, every project's included, in tree
	// order: the top level's tabs in the bar, then each project's in the
	// order of Projects (and any in a project not listed), then floats and
	// panels. Projects is every project, archived ones last, and Project
	// the project the window is in ("" the top level). Project also names
	// the project in project, move-tab and archive-project.
	Tabs     []TabInfo     `json:"tabs,omitempty"`
	Projects []ProjectInfo `json:"projects,omitempty"`
	Project  string        `json:"project,omitempty"`
	// Changes, in tabs, says Tabs is only the tabs that differ from the last
	// list this window was sent, in place of the ones with their ids: none
	// opened, closed or moved. Projects and Topbar are then as they were
	// unless they're here. See TabChanges and TabLists.
	Changes bool `json:"changes,omitempty"`

	// Stay, in forum, board and notes, opens the tab without moving the
	// window to it.
	Stay bool `json:"stay,omitempty"`
	// Topbar is the plugins' topbar items, with a tabs message, in
	// the order the plugins were installed.
	Topbar []Decoration `json:"topbar,omitempty"`
	// FocusMode is the project focus mode is on, with a tabs message, nil for off.
	FocusMode *Focus `json:"focusMode,omitempty"`
	// Moment comes with good-moment.
	Moment *Moment `json:"moment,omitempty"`
	// Stray is far too many programs that are in no tab, with a tabs message,
	// nil for none.
	Stray *Runaway `json:"stray,omitempty"`

	// forum-all: every post of every project that isn't archived, newest
	// first, at most 2000.
	ForumAll []ProjectPost `json:"forumAll,omitempty"`

	// away: what happened while the user was away.
	Away *Away `json:"away,omitempty"`

	// notifications, notified: history entries, newest first.
	Notifications []Notification `json:"notifications,omitempty"`

	// reopen: which closed tab, when Tab doesn't say; go-to-number: which
	// tab of the project, 1 the first. closed-tabs: the
	// recently closed tabs, newest first.
	Index  int         `json:"index,omitempty"`
	Closed []ClosedTab `json:"closed,omitempty"`
	// Agent, in new, is the id of the agent to start in the tab, whose Kind is
	// then "agent". Agents answers agents.
	Agent  string        `json:"agent,omitempty"`
	Agents []AgentChoice `json:"agents,omitempty"`
	// Global, in agents, asks for the default outside any project.
	Global bool `json:"global,omitempty"`
	// Session, in reopen, is the Claude conversation to open.
	Session string `json:"session,omitempty"`
	// AskFolder, in reopen, says the window can ask about a folder that has
	// gone.
	AskFolder bool `json:"askFolder,omitempty"`
	// find: the sessions found.
	Found   []FoundSession `json:"found,omitempty"`
	Reading bool           `json:"reading,omitempty"`
	// Looking is that conversations are being read for the pull request whose
	// link was asked for, and that another answer comes after this one.
	Looking bool `json:"looking,omitempty"`
	// Looked is that they have all been read for it, and none has it.
	Looked bool `json:"looked,omitempty"`

	// record: what InOut's summary of the tab says in full.
	Detail *RecordDetail `json:"detail,omitempty"`
	// points: the tab's lists.
	Points []PointList `json:"points,omitempty"`
	// tour: its stops, with the code as it is now.
	Tour []tour.View `json:"tour,omitempty"`

	// improve: what to do, or how it went.
	Improve *Improve `json:"improve,omitempty"`

	// screen
	Rows       int            `json:"rows,omitempty"`
	Lines      map[int]string `json:"lines,omitempty"` // row -> styled string (also history reply)
	Full       bool           `json:"full,omitempty"`
	Cursor     *Cursor        `json:"cursor,omitempty"`
	WantsWheel bool           `json:"wantsWheel,omitempty"`
	// WantsMouse says the program tracks the mouse (DECSET 1000, 1002 or
	// 1003), so the window sends it presses.
	WantsMouse bool `json:"wantsMouse,omitempty"`
	// WantsMotion says it asked for all of the pointer's moves (1003), so
	// the window sends it those with no button held too.
	WantsMotion bool `json:"wantsMotion,omitempty"`
	// History is the lines of history held above the screen and Dropped
	// the lines that have left the top of it, read with the screen, so the
	// screen's first row is line Dropped+History. Dropped is also in a
	// history reply.
	History int `json:"history,omitempty"`
	Dropped int `json:"dropped,omitempty"`

	// history reply: total lines held (history, plus the screen's rows for
	// plain ones), and the unstyled rows when asked for. From (above) is the
	// line number the reply actually starts at, which differs from the
	// request when it was clamped; Lines are keyed by line number too.
	Total      int         `json:"total,omitempty"`
	PlainLines []PlainLine `json:"plainLines,omitempty"`

	// side: a tab's side view.
	Side *side.View `json:"side,omitempty"`

	// act: an action an agent asked for, or how it went.
	Act *Act `json:"act,omitempty"`

	// splits: every split, none when left out.
	Splits []layout.Panes `json:"splits,omitempty"`

	// call: what to do (Op), for which tab (Caller, the calling tab's
	// INOUT_TAB_ID), with what (Args, as the op defines them).
	Op     string          `json:"op,omitempty"`
	Caller string          `json:"caller,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
	// PID is the program that made the call, which the server finds for itself.
	PID int `json:"-"`
	// reply: the op's answer, or why there is none.
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

// PlainLine is one unstyled history row. Wrapped means the row continues on
// the next one (a soft wrap), so copying joins them.
type PlainLine struct {
	Text    string `json:"text"`
	Wrapped bool   `json:"wrapped,omitempty"`
}

// ShownTab is one tab a client displays and the size it displays it at.
type ShownTab struct {
	Tab  string `json:"tab"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	// Hidden is the window's own tab, or another pane, under a page (see
	// Covered) that has a float's tab over it: A sees the float's and not
	// this one.
	Hidden bool `json:"hidden,omitempty"`
	// Pane is another pane of the split the window's own tab is in: on screen,
	// without the keys. They come after the rest, in the order they'd take the
	// keys if the one that has them closed.
	Pane bool `json:"pane,omitempty"`
}

// SamePlace is another session that has changed the same place as a tab's:
// the same function, or lines near each other.
type SamePlace struct {
	Tab  string `json:"tab"`            // the other session's tab
	File string `json:"file"`           // the first file they share, from the repo's root
	Func string `json:"func,omitempty"` // the function both change, "" when it's only lines near each other
	More int    `json:"more,omitempty"` // how many more files
}

// Closing is a session's closing questions: Answers, one for each question ("" for
// nothing) or one alone when it didn't answer by number, and when it gave them.
// Asking is that it's answering now, Worked that it has done work it hasn't
// been asked about.
type Closing struct {
	Answers []string `json:"answers,omitempty"`
	At      int64    `json:"at,omitempty"`
	Asking  bool     `json:"asking,omitempty"`
	Worked  bool     `json:"worked,omitempty"`
	Ends    bool     `json:"ends,omitempty"` // it closes once it has answered
	// Cost is what answering used, nil when that isn't known.
	Cost *ClosingCost `json:"cost,omitempty"`
}

// TourAsk is a TypeTour that asks for a new one.
const TourAsk = "ask"

// TourCan is a TypeTour that finds out whether one can be asked for.
const TourCan = "can"

// Tour is that a session has a tour of its change: when it was written (unix
// seconds) and its stops, and whether one is being written now.
type Tour struct {
	At      int64 `json:"at,omitempty"`
	Stops   int   `json:"stops,omitempty"`
	Writing bool  `json:"writing,omitempty"`
}

// What a TypeLooseEnds asks for.
const (
	LooseEndsFinish = "finish"
	LooseEndsFine   = "fine"
)

// LooseEnds is what a session says it left undone: Ends as it recorded them at
// At (unix seconds), and NotTested its answer to the closing question on that.
type LooseEnds struct {
	Ends      []string `json:"ends,omitempty"`
	At        int64    `json:"at,omitempty"`
	NotTested string   `json:"notTested,omitempty"`
}

// Count is how many there are.
func (l *LooseEnds) Count() int {
	if l == nil {
		return 0
	}
	if l.NotTested != "" {
		return len(l.Ends) + 1
	}
	return len(l.Ends)
}

// ClosingCost is the tokens answering used: read from the cache, written to it
// and in the reply, and what they come to in tokens of new input, 0 for a model
// whose prices InOut doesn't know. At is when it was asked.
type ClosingCost struct {
	Read   int   `json:"read,omitempty"`
	Write  int   `json:"write,omitempty"`
	Output int   `json:"output,omitempty"`
	About  int   `json:"about,omitempty"`
	At     int64 `json:"at,omitempty"`
}

// Front is how the terminal a window is in is brought to the front, each "" when
// it doesn't say: URL is the address of the pane the window is in, which Warp
// gives, and App the terminal's bundle id, on a Mac.
type Front struct {
	URL string `json:"url,omitempty"`
	App string `json:"app,omitempty"`
}

// TabInfo is one tab record in a tabs message.
type TabInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Cwd     string `json:"cwd"`
	Running bool   `json:"running"`
	Order   int    `json:"order"`
	// Repo is the git root of Cwd (or Cwd outside git) and Colour its
	// colour as "#rrggbb"; both are empty until the server has worked them out.
	Repo   string `json:"project"`
	Colour string `json:"colour"`
	// NotGit is set when Repo is only the folder, which isn't a git repo's
	// root.
	NotGit bool `json:"notGit,omitempty"`
	// FloatOf is set on a floating terminal: the id of the tab it belongs to.
	FloatOf string `json:"floatOf,omitempty"`
	// FloatShell is set on a shell that belongs to a float and to no tab:
	// ProjectID's, or with none the global one. FloatOf is then empty.
	FloatShell bool `json:"floatShell,omitempty"`
	// Pin is set on a floating terminal that shows one of its tab's pins:
	// the pin's id.
	Pin string `json:"pin,omitempty"`
	// Space is set on a floating terminal that is a plugin's space tab:
	// "<plugin id>/<space id>". A notes tab has none.
	Space string `json:"space,omitempty"`
	// Pins are the text pinned from the tab, oldest first, without the
	// text itself.
	Pins []PinInfo `json:"pins,omitempty"`
	// AgentNotes are the notes Claude put in its session's summary, and
	// AgentNotesAt when it set them (unix seconds).
	AgentNotes   []string `json:"agentNotes,omitempty"`
	AgentNotesAt int64    `json:"agentNotesAt,omitempty"`
	// Closing is what there is to say of the closing questions, nil for nothing.
	Closing *Closing `json:"closing,omitempty"`
	// LooseEnds is what its session says it left undone, nil for nothing.
	LooseEnds *LooseEnds `json:"looseEnds,omitempty"`
	// Tour is the tour of its change, nil for none.
	Tour *Tour `json:"tour,omitempty"`
	// PanelOf is set on a plugin's panel: "<plugin id>/<panel id>", with
	// "@<window>" added for a panel run once per window.
	PanelOf string `json:"panelOf,omitempty"`
	// Gen goes up by one each time the server attaches the tab to a new
	// terminal while it runs (its holder connection dropped and came back),
	// so line numbers a window holds for the tab's history no longer match.
	Gen int `json:"gen"`
	// What the tab's agent is doing, while one runs in it: State is
	// "working", "needs_you", "done", "error" (its turn stopped without
	// finishing) or "paused" (A stopped it), since Since (unix seconds);
	// NeedsYou is what it asked, while it needs you; Stopped is why, for an
	// error; Background is how many commands and agents it left running, while
	// it is working with no turn under way; LastAction the last
	// tool it used; ContextUsed and ContextWindow how full its context is,
	// in tokens; Look the line it flagged the tab with.
	State    string `json:"state,omitempty"`
	Since    int64  `json:"since,omitempty"`
	NeedsYou string `json:"needsYou,omitempty"`
	// InChat is that NeedsYou was asked in a reply, not in a dialog: what's
	// typed there is a message, whether it's at its prompt or in a turn Claude
	// started itself.
	InChat bool `json:"inChat,omitempty"`
	// AskedAt is when it asked in chat (unix milliseconds), whatever State is
	// now, 0 with nothing asked. InTurn is that Claude is working though State
	// says it needs the user for that.
	AskedAt int64  `json:"askedAt,omitempty"`
	InTurn  bool   `json:"inTurn,omitempty"`
	Stopped string `json:"stopped,omitempty"`
	// Lifts is when the usage limit it stopped at does (unix seconds), 0 when
	// it isn't that or Claude didn't say.
	Lifts         int64  `json:"lifts,omitempty"`
	Background    int    `json:"background,omitempty"`
	LastAction    string `json:"lastAction,omitempty"`
	ContextUsed   int    `json:"contextUsed,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	Look          string `json:"look,omitempty"`
	// OtherAgent is the name of the agent State is from when that isn't
	// Claude: what it says it's doing, "" State included, which is then idle.
	// Replayed is set when it said so before the server started: it still
	// holds, but it isn't news.
	OtherAgent string `json:"otherAgent,omitempty"`
	Replayed   bool   `json:"replayed,omitempty"`
	// Attention is every source that wants A on the tab: the agent's look
	// flag as "agent", and each plugin by its id. The tab needs attention
	// while any is set (NeedsAttention).
	Attention []Attention `json:"attention,omitempty"`
	// SamePlace is the other sessions with unmerged changes in the same place
	// as this one's, by their order.
	SamePlace []SamePlace `json:"samePlace,omitempty"`
	// SameUntold is set with SamePlace while token use is low, when no session
	// is told of it as it edits.
	SameUntold bool `json:"sameUntold,omitempty"`
	// LookAt is when Claude lit the tab up with Look (unix seconds).
	LookAt int64 `json:"lookAt,omitempty"`
	// LookSeen is set once the user has gone to the tab since: its session is
	// still stuck, so it goes on counting, and nothing calls out about it.
	LookSeen bool `json:"lookSeen,omitempty"`
	// LookCleared is when a session last put the tab's flag out, as it was
	// settled (unix seconds): not when A went to the tab.
	LookCleared int64 `json:"lookCleared,omitempty"`
	// Emoji, Group and Parent are how the tab is shown and grouped.
	// Offering is set while the tab offers a file to open; Found is how
	// many found files A hasn't acted on (none picked, or "not opened");
	// FoundItems are the files themselves, oldest first; Prompts are the
	// lines of the history where A's prompts start.
	Emoji      string      `json:"emoji,omitempty"`
	Group      string      `json:"group,omitempty"`
	Parent     string      `json:"parent,omitempty"`
	Offering   bool        `json:"offering,omitempty"`
	Found      int         `json:"found,omitempty"`
	FoundItems []FoundItem `json:"foundItems,omitempty"`
	Prompts    []int       `json:"prompts,omitempty"`
	// Stale is true when the tab's holder runs another build than the
	// server's, so a reload would move it onto this one. OldHolder is true
	// when the holder is from before reloading existed: it can't swap
	// itself, so reloading the tab starts its program again.
	Stale     bool `json:"stale,omitempty"`
	OldHolder bool `json:"oldHolder,omitempty"`
	// Command is what has the tab's terminal: the command a shell is running,
	// or the tab's own program. Only its name and a plain word or two are
	// kept ("npm run dev", or "mysql …"), as the rest can hold a password.
	// It's empty for a shell at its prompt.
	Command string `json:"command,omitempty"`
	// RanBefore is what last ran in a shell before its program was lost and
	// InOut brought it back ("npm run dev", or "mysql …" with the rest left
	// out), until something else runs in it.
	RanBefore string `json:"ranBefore,omitempty"`
	// Tests is what's known of the failures in the tab's last run of
	// scripts/test ("TestX failed, and passes without its change"), and TestsAt
	// when that ended (unix seconds). "" when it had none.
	Tests   string `json:"tests,omitempty"`
	TestsAt int64  `json:"testsAt,omitempty"`
	// Stage is how far along the session's work is (internal/stage has the
	// words), "" for one that has none, StageWhy why, and StageAt when the
	// tests it goes by ended (unix seconds), 0 when it goes by none.
	Stage    string `json:"stage,omitempty"`
	StageWhy string `json:"stageWhy,omitempty"`
	StageAt  int64  `json:"stageAt,omitempty"`
	// Waits is what the tab's session waits for with inout wait, oldest first.
	Waits []Wait `json:"waits,omitempty"`
	// Stuck is set while the tab's session, working by itself, can't go on without
	// the user and they haven't dismissed the card that says so.
	Stuck *Stuck `json:"stuck,omitempty"`
	// HeldUp is the decisions the tab's session can't go on without, with no flag. Unlike
	// Stuck it stays with the card dismissed, and while the user talks to the session.
	HeldUp *Stuck `json:"heldUp,omitempty"`
	// WhenStuck is the session's own way of saying it's stuck, "" for its
	// project's.
	WhenStuck string `json:"whenStuck,omitempty"`
	// Runaway is set while the tab has, or may have, far too many programs,
	// which the window warns of.
	Runaway *Runaway `json:"runaway,omitempty"`
	// Ran is the last command of a shell that marks where each starts and
	// ends, nil when it has run none or doesn't.
	Ran *ShellRun `json:"ran,omitempty"`
	// Decorations are the plugins' text on a tab in the bar, in the order
	// the plugins were installed.
	Decorations []Decoration `json:"decorations,omitempty"`
	// ProjectID is the tab's project ("" the top level). Role is the role
	// its Claude started as and RoleLabel the role's label (its name when
	// it has none). Key and Title name a workstream's session ("1B1",
	// "Expired sign-in"). Depth is how far under its project's root the tab
	// sits in the tree (0 at the root). RoleLine is the role in a line for
	// the tab popup ("Writer: Opus, tools Read Grep"), "" when its file
	// doesn't read.
	ProjectID string `json:"projectId,omitempty"`
	Role      string `json:"role,omitempty"`
	RoleLabel string `json:"roleLabel,omitempty"`
	RoleLine  string `json:"roleLine,omitempty"`
	Key       string `json:"key,omitempty"`
	Title     string `json:"title,omitempty"`
	Depth     int    `json:"depth,omitempty"`
	// OpenedBy is the id of the plugin that opened the tab, "" when no
	// plugin did.
	OpenedBy string `json:"openedBy,omitempty"`
	// ByAgent is true for a tab an agent's session opened, whether or not that
	// session may close it; false for one the user or a plugin opened, and for
	// a closed tab that was reopened.
	ByAgent bool `json:"byAgent,omitempty"`
	// Branch is the git branch checked out in Cwd (a detached HEAD's
	// short hash), "" outside git. Tool is the tool the tab's Claude is
	// running now ("Edit pane/text.go"), "" between tools; LastAction is
	// the last one that finished. Created is when the tab was made (unix
	// seconds).
	Branch string `json:"branch,omitempty"`
	Tool   string `json:"tool,omitempty"`
	// PromptAt is when A last prompted the tab's Claude (unix seconds), 0
	// when it hasn't. LastPrompt is that prompt's first line, at most 80
	// characters, for a session with no record.
	PromptAt   int64  `json:"promptAt,omitempty"`
	LastPrompt string `json:"lastPrompt,omitempty"`
	Created    int64  `json:"created,omitempty"`
	// ClaudeSession locates a local transcript when available.
	ClaudeSession string `json:"claudeSession,omitempty"`
	// Record is what the session has said about its own work, nil until
	// it says anything.
	Record *SessionRecord `json:"record,omitempty"`
	// Side is the tab's side view, nil when it has none.
	Side *SideInfo `json:"side,omitempty"`
	// Auto is the account InOut writes after each turn of the tab's Claude
	// session, nil until there is one for the session it is in now. Only
	// Title, Summary, Now, PlanDone, PlanTotal and UpdatedAt are set.
	Auto *SessionRecord `json:"auto,omitempty"`
	// Returning is set for a tab the server hasn't brought back yet after a
	// restart. It has no program to take a key, so the window holds what's
	// typed for it until a list without this, or without the tab.
	Returning bool `json:"returning,omitempty"`
	// Moving is set beside Returning for one whose program runs on, and is out
	// of reach until its holder answers, as when it moves to a new build on a
	// busy computer.
	Moving bool `json:"moving,omitempty"`
	// Hints are the keys the tab's own program says work in it now (the
	// tab-hints call), for the bottom bar, most useful first. None for a
	// program that sends none.
	Hints []TabHint `json:"hints,omitempty"`
	// Crumb is where that program says it is, drawn as its float's title,
	// and Aside what goes at the title's far end. A program that sends a
	// Crumb has the float's title and bottom bar to itself.
	Crumb string `json:"crumb,omitempty"`
	Aside string `json:"aside,omitempty"`
	// About is the session or project that program is showing, nil for none.
	About *TabAbout `json:"about,omitempty"`
	// Acted is the last thing a main agent did to the tab without having
	// opened it, nil for nothing.
	Acted *Acted `json:"acted,omitempty"`
	// Points is what the user said to the tab's Claude in messages that had
	// several things in them, oldest first. Here each text has only its start,
	// and there is no Message or Intro (see TypePoints).
	Points []PointList `json:"points,omitempty"`
	// Agent is the name of the agent the tab runs ("Codex"), only when that
	// isn't the default one.
	Agent string `json:"agent,omitempty"`
}

// PointList is one message as the separate things it said.
type PointList struct {
	ID      string  `json:"id"`
	At      int64   `json:"at"`                // when it was sent (unix seconds)
	Message string  `json:"message,omitempty"` // all of it
	Intro   string  `json:"intro,omitempty"`   // what came before the first point
	Points  []Point `json:"points"`
	// Asked is that the session was asked to answer each point. It isn't while
	// token use is low.
	Asked bool `json:"asked,omitempty"`
	// Current is that the user has sent nothing since the session answered it.
	Current bool `json:"current,omitempty"`
	// Tag is the letter its session names its points with ("Point B2: done").
	Tag string `json:"tag,omitempty"`
	// Named is that only an answer that names its point counts from now on: a
	// numbered list in a later reply may be about anything.
	Named bool `json:"named,omitempty"`
	// Answered is that the first reply after it has come, or its turn stopped
	// without one.
	Answered bool `json:"answered,omitempty"`
	// Ended is that the turn it started has ended.
	Ended bool `json:"ended,omitempty"`
}

// Point is one of the things a message said. Its number is its place, from 1.
type Point struct {
	Text  string `json:"text"`
	State string `json:"state,omitempty"` // a points.State
	Said  string `json:"said,omitempty"`  // what the session said of it
	Gone  bool   `json:"gone,omitempty"`  // the user dismissed it
}

// ShellRun is a command in a shell: one still running, or how it ended.
type ShellRun struct {
	// Command is the command cut down as TabInfo.RanBefore is, "" when it
	// can't be said safely.
	Command string `json:"command,omitempty"`
	// Named is whether the tab has a name A gave it, which its row keeps.
	Named   bool  `json:"named,omitempty"`
	Started int64 `json:"started"` // unix milliseconds
	Ended   bool  `json:"ended,omitempty"`
	Exit    int   `json:"exit,omitempty"`
	Took    int64 `json:"took,omitempty"` // milliseconds, once ended
}

// Acted is something a main agent did to a tab: whose it is ("InOut", or
// "Harness" for the main one), what ("typed") and when (unix seconds).
type Acted struct {
	By  string `json:"by"`
	Did string `json:"did"`
	At  int64  `json:"at"`
}

// TabHint is a key that works in a tab's program now, and what it does.
type TabHint struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Press is the key a click sends, as the keymap names keys ("a",
	// "enter", "shift+tab"), "" for none.
	Press string `json:"press,omitempty"`
}

// SessionRecord is what a session has said about its own work: Title and
// Summary in a line each, Now what it is doing at the moment, PlanDone of
// PlanTotal plan steps finished, Links to what it made (PRs, tickets,
// files) and UpdatedAt when it last changed (unix seconds).
type SessionRecord struct {
	Title     string        `json:"title,omitempty"`
	Summary   string        `json:"summary,omitempty"`
	Now       string        `json:"now,omitempty"`
	PlanDone  int           `json:"planDone,omitempty"`
	PlanTotal int           `json:"planTotal,omitempty"`
	Plan      []PlanStep    `json:"plan,omitempty"` // top-level items, in order
	Links     []SessionLink `json:"links,omitempty"`
	UpdatedAt int64         `json:"updatedAt,omitempty"`
}

// PlanStep is one top-level item of a session's plan: Status is done,
// active, todo or blocked ("" when the record gives none).
type PlanStep struct {
	Text   string `json:"text"`
	Status string `json:"status,omitempty"`
	// Note is what the step is doing, or what blocks it, which Status
	// "blocked" says.
	Note string `json:"note,omitempty"`
}

// What an improve message asks for and how it went.
const (
	ImproveStart = "start" // read the draft and rewrite it
	ImproveTake  = "take"  // put Brief in the box in place of Draft
	ImproveStop  = "stop"  // stop starting: nothing is answered

	ImproveDraft  = "draft"  // Draft was read, and is being rewritten
	ImproveBrief  = "brief"  // Brief is ready
	ImproveTaken  = "taken"  // Brief is in the box
	ImproveFailed = "failed" // Error says why, and whether the box may have changed
)

// Improve is one step of improving a prompt.
type Improve struct {
	Do    string `json:"do,omitempty"`
	State string `json:"state,omitempty"`
	Draft string `json:"draft,omitempty"`
	Brief string `json:"brief,omitempty"`
	// Strange is what the brief names that's in neither the draft nor what
	// the session shows.
	Strange []string `json:"strange,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// AgentChoice is an agent a session can run. Default is what a new session in
// the project asked about runs, when nothing else is chosen for it. Why is why
// it can't start here, "" when it can: it isn't installed, or its file has a
// mistake. Models is what it offers, though any other name works too.
type AgentChoice struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Default bool         `json:"default,omitempty"`
	Why     string       `json:"why,omitempty"`
	Models  []AgentModel `json:"models,omitempty"`
}

// AgentModel is a model an agent offers.
type AgentModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FoundSession is a session that find found: Tab is its tab while it's open,
// Closed the id its tab had if it's closed (neither for a conversation its tab
// has left), and Session its Claude conversation ("" for a shell). Name, Key,
// Title, RoleLabel and ProjectID are as in TabInfo. Line is the message that
// matched, cut round the match ("" when only the name or project did), said by
// Claude or else by A. At is when it was said, else when the session last had
// anything said, else when its tab closed (unix milliseconds).
type FoundSession struct {
	Tab       string `json:"tab,omitempty"`
	Closed    string `json:"closed,omitempty"`
	Session   string `json:"session,omitempty"`
	Name      string `json:"name"`
	Key       string `json:"key,omitempty"`
	Title     string `json:"title,omitempty"`
	RoleLabel string `json:"roleLabel,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	Line      string `json:"line,omitempty"`
	Claude    bool   `json:"claude,omitempty"`
	At        int64  `json:"at,omitempty"`
	// Pull is what it has to do with the pull request that was asked for, by its
	// link or as #51: "opened example/shelf #51". At is then when it did, if
	// that's known.
	Pull string `json:"pull,omitempty"`
}

// RecordDetail is what InOut's own summary of a session says that the tabs
// list doesn't carry: every plan step with its note, the links, what was
// decided and the details, and an Ask's question.
type RecordDetail struct {
	Plan     []PlanStep    `json:"plan,omitempty"`
	Links    []SessionLink `json:"links,omitempty"`
	Decided  []string      `json:"decided,omitempty"`
	Details  []string      `json:"details,omitempty"`
	Question string        `json:"question,omitempty"`
	// FollowUps are what A may ask an Ask next.
	FollowUps []string `json:"followUps,omitempty"`
}

// SessionLink is one link in a session's record: URL, how to label it, its
// Kind ("pr", "ticket", "file") and its State ("open", "merged", "closed").
type SessionLink struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
	Kind  string `json:"kind,omitempty"`
	State string `json:"state,omitempty"`
}

// ServerInfo is one of a project's dev servers. State is off, starting, up,
// silent (it runs and its port doesn't answer) or stopped (it ended by itself,
// and Why says how). Where is the branch or folder it runs from and Commit what
// that was at as By started it. Tab is the one it runs in, while it runs.
type ServerInfo struct {
	Tab  string `json:"tab,omitempty"`
	Name string `json:"name"`
	// Key is what TypeDevServer calls it: its name, or a worktree's own one's
	// name@checkout.
	Key    string `json:"key,omitempty"`
	State  string `json:"state"`
	Port   int    `json:"port,omitempty"`
	Where  string `json:"where,omitempty"`
	Commit string `json:"commit,omitempty"`
	By     string `json:"by,omitempty"`
	Why    string `json:"why,omitempty"`
	// PerWorktree is that each worktree has one of its own, this being one.
	PerWorktree bool `json:"perWorktree,omitempty"`
}

// ProjectInfo is one project in a tabs message: Main is its main agent's
// tab ("" when it has none), and Waiting how many of its tabs have a
// Claude that needs A or has flagged A (purple).
type ProjectInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Ticket string `json:"ticket,omitempty"`
	Main   string `json:"main,omitempty"`
	// MainFinished is that an agent closed the project's main agent, so a
	// window asks before starting it again.
	MainFinished bool `json:"mainFinished,omitempty"`

	Archived bool `json:"archived,omitempty"`
	Waiting  int  `json:"waiting,omitempty"`
	// Servers are its dev servers, in its list's order.
	Servers []ServerInfo `json:"servers,omitempty"`
	// ServersUsedBy names the sessions in other projects that use the dev
	// servers archiving it would stop.
	ServersUsedBy []string `json:"serversUsedBy,omitempty"`
	// Repo is the project's git root, "" for No repo. RepoStored is true when A chose it
	// (it is saved with the project) rather than it being worked out from
	// the tabs (or, with none open, kept from when the project was last
	// archived); RepoUnsure when they point at several and the main agent at none, and
	// RepoSeen then lists them.
	Repo       string   `json:"repo,omitempty"`
	RepoStored bool     `json:"repoStored,omitempty"`
	RepoUnsure bool     `json:"repoUnsure,omitempty"`
	RepoSeen   []string `json:"repoSeen,omitempty"`
	// Home is the git root of the repo the project is the home of, "" for
	// none: its main agent is the repo's.
	Home string `json:"home,omitempty"`
	// Working, NeedsYou and Done count the project's tabs by what their
	// Claude is doing; Flagged counts the tabs that flagged A and aren't in
	// NeedsYou.
	Working  int `json:"working,omitempty"`
	NeedsYou int `json:"needsYou,omitempty"`
	Done     int `json:"done,omitempty"`
	Flagged  int `json:"flagged,omitempty"`
	// ForumLatest is the newest post in the project's forum and ForumNew
	// how many posts A hasn't seen.
	ForumLatest *ForumPost `json:"forumLatest,omitempty"`
	ForumNew    int        `json:"forumNew,omitempty"`
	// BoardTodo and BoardDoing are how many cards are in the todo and doing
	// columns of the board of the project's repo: those of all its projects
	// that aren't archived.
	BoardTodo  int `json:"boardTodo,omitempty"`
	BoardDoing int `json:"boardDoing,omitempty"`
	// CardsDone, CardsDoing and CardsTodo are how many cards are in each column
	// of the project's own part of the board, no other project's, and NextCard is
	// the one to do that was added first.
	CardsDone  int    `json:"cardsDone,omitempty"`
	CardsDoing int    `json:"cardsDoing,omitempty"`
	CardsTodo  int    `json:"cardsTodo,omitempty"`
	NextCard   string `json:"nextCard,omitempty"`
	// Finished is what finished last, newest first, maxFinished at most: cards
	// moved to done and status posts in the forum.
	Finished []Finished `json:"finished,omitempty"`
	// LastTab is the id of the project's tab A was last on.
	LastTab string `json:"lastTab,omitempty"`
	// Budget is what the project's usage budget has done, in words, "" for
	// nothing.
	Budget string `json:"budget,omitempty"`
	// BudgetStops says the budget has the project stopped now.
	BudgetStops bool `json:"budgetStops,omitempty"`
}

// Finished is something a project finished: a card's title or a status post in
// a line, and when (unix seconds).
type Finished struct {
	Text string `json:"text"`
	At   int64  `json:"at"`
}

// ProjectSettings is a project's settings: each one a project can have, with
// what counts and where it came from, and what is wrong in the project's file,
// a line each ("settings.json line 3: ...").
type ProjectSettings struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Settings []settings.Value `json:"settings"`
	Problems []string         `json:"problems,omitempty"`
}

// Moment is a good moment to get up: something is working, and nothing has
// needed the user since Since (unix seconds).
type Moment struct {
	Since int64 `json:"since"`
}

// Away is a time the user was away, From to To in unix seconds, and, once Read,
// what happened in it. None is that no such time is on record, or it's long
// past, so From to To is the last few days.
type Away struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
	Read bool  `json:"read,omitempty"`
	None bool  `json:"none,omitempty"`

	Projects []AwayProject `json:"projects,omitempty"`
	// Repos has the commits that couldn't be tied to one project, by repo.
	Repos []AwayProject `json:"repos,omitempty"`
	// Loose is how many open questions are from sessions there's no record of.
	Loose int `json:"loose,omitempty"`
	// Shelved is how many are in projects archived before this time or since.
	Shelved int `json:"shelved,omitempty"`
	// Missing says, a sentence each, what couldn't be read.
	Missing []string `json:"missing,omitempty"`
}

// AwayProject is what happened in a project (Facts), what is left in it and
// the questions it has open, those that no longer matter with Why.
type AwayProject struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	About    string `json:"about,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	// Finished is that nothing is left in it that InOut can see.
	Finished  bool       `json:"finished,omitempty"`
	Facts     []AwayItem `json:"facts,omitempty"`
	Left      []AwayItem `json:"left,omitempty"`
	Questions []AwayItem `json:"questions,omitempty"`
}

// AwayItem is one thing on record. Source says where, in lines. Tab, Post and
// Card are what to go to for it: an open tab, a forum post or a card.
type AwayItem struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	At     int64  `json:"at,omitempty"`
	Source string `json:"source,omitempty"`
	Why    string `json:"why,omitempty"`
	Tab    string `json:"tab,omitempty"`
	Post   string `json:"post,omitempty"`
	Card   string `json:"card,omitempty"`
}

// ProjectPost is a forum post and the id of the project whose forum it is in.
type ProjectPost struct {
	Project string    `json:"project"`
	Post    ForumPost `json:"post"`
}

// ForumPost is one post in a project's forum as a window shows it: From
// is who wrote it, their key and title ("1C1 Picnic weekend"), and At when
// (unix seconds).
type ForumPost struct {
	ID   string `json:"id"`
	At   int64  `json:"at"`
	From string `json:"from"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// PinInfo is one pin of a tab: its id, its first line that isn't blank,
// cleaned of escape codes and control characters, how many lines it has
// (not counting blank ones before and after), and when it was pinned (unix
// milliseconds).
type PinInfo struct {
	ID    string `json:"id"`
	First string `json:"first"`
	Lines int    `json:"lines"`
	At    int64  `json:"at"`
}

// Decoration is one plugin's text in one slot of a tab, or for the whole
// window in the "topbar" slot: Slot is "tab.badge", "strip" or "topbar", Text one line already cut to the slot's room, and Style the
// theme colour it is drawn in (muted, accent, needs-you, working, done or
// running).
type Decoration struct {
	Plugin string `json:"plugin"`
	Slot   string `json:"slot"`
	Text   string `json:"text"`
	Style  string `json:"style"`
	// Command is the plugin command a click on a "topbar" item runs, if any.
	Command string `json:"command,omitempty"`
}

// The steps of how much a session decides without the user.
const (
	DecidesNothing = 1 + iota
	DecidesEasy
	DecidesMost // all but what's hard to undo
	DecidesAll  // all that stays on this computer
)

// Decides is the step of each project and tab that has its own, and of all the
// others. Kept is the tabs whose own step came from an agent having moved
// ("moved") or started ("started") them, or nobody knowing who did ("unknown"), and
// not from the user.
type Decides struct {
	Projects map[string]int    `json:"projects,omitempty"`
	Tabs     map[string]int    `json:"tabs,omitempty"`
	Default  int               `json:"default"`
	Kept     map[string]string `json:"kept,omitempty"`
}

// TabAbout is what a tab's program is showing something of: a session's tab, and
// its project, which is all there is for a session with no tab open.
type TabAbout struct {
	Tab     string `json:"tab,omitempty"`
	Project string `json:"project,omitempty"`
}

// Stuck is what a session can't go on past: Decision, a decision's title, with
// More others, or what it flagged its tab with, or both. Waits is what a
// Decisions plugin too old to name them says ("blocked on 2 decisions"). ID is another for
// anything new, and At when the first of it began (unix seconds).
type Stuck struct {
	ID       string `json:"id"`
	At       int64  `json:"at"`
	Flag     string `json:"flag,omitempty"`
	Decision string `json:"decision,omitempty"`
	More     int    `json:"more,omitempty"`
	Waits    string `json:"waits,omitempty"`
}

// Runaway is a command starting programs without end, or so it looks.
type Runaway struct {
	Programs int `json:"programs"`
	// Command is what it was started as, "" when that can't be told, and Stop
	// names it to TypeStopPrograms, "" when it can't be stopped from here.
	Command string `json:"command,omitempty"`
	Stop    string `json:"stop,omitempty"`
	// Folder is set when all that's known is the folder they run in. Each tab
	// they could be from has the same one.
	Folder string `json:"folder,omitempty"`
}

// AskAside is a TypeAsk's Choice that answers nothing: see there.
const AskAside = "aside"

// AskWait is how long the user has to answer a question of InOut's own, and
// AskAsideWait how long once they've gone to its session first. AskCallWait is what
// a call that may ask one gives the server.
const (
	AskWait      = 10 * time.Minute
	AskAsideWait = time.Hour
	AskCallWait  = AskWait + AskAsideWait + time.Minute
)

// AttentionAsks is the Source of an Attention that is a question of InOut's own,
// from the session in the tab (see TypeAsk).
const AttentionAsks = "asks"

// Attention is one source's call for A on a tab, with a line saying why.
type Attention struct {
	Source string `json:"source"`
	Text   string `json:"text"`
	// Mark is the source's own glyph on the tab's row: ✦ for the agent, and
	// whatever the plugin asked for.
	Mark string `json:"mark,omitempty"`
	// At is when a plugin first called for A here (unix seconds). The agent's
	// is LookAt.
	At int64 `json:"at,omitempty"`
}

// NeedsAttention reports whether the tab waits on A: its Claude needs them or
// stopped on an error, or any source has set attention on it.
func (t TabInfo) NeedsAttention() bool {
	return t.State == "needs_you" || t.State == "error" || len(t.Attention) > 0
}

// Notification is one entry of the history of what would have shown as a
// toast or note, from any tab. Name and Emoji are the tab's as they were
// then, so the entry still reads right after the tab is renamed or closed;
// Tab may be "" for a plugin's toast about nothing in particular. At is unix
// milliseconds, Kind one of the Notify constants, and Plugin the plugin's
// name for a plugin's toast.
type Notification struct {
	At     int64  `json:"at"`
	Tab    string `json:"tab,omitempty"`
	Name   string `json:"name,omitempty"`
	Emoji  string `json:"emoji,omitempty"`
	Kind   string `json:"kind"`
	Text   string `json:"text,omitempty"`
	Plugin string `json:"plugin,omitempty"`
	// Project is the id of the project the entry is about, "" when it is
	// about none or it isn't known.
	Project string `json:"project,omitempty"`
	// Why is what the sessions of a NotifySignedOut or NotifyLimit stopped
	// for, as TabInfo.Stopped has it, and Lifts when that limit does.
	Why   string `json:"why,omitempty"`
	Lifts int64  `json:"lifts,omitempty"`
}

// Focus is the project focus mode is on, and since when (unix seconds).
type Focus struct {
	Project string `json:"project"`
	Since   int64  `json:"since"`
}

// Wait is one thing a session waits for: What ("offline-mode to reach main"),
// and the tab On or the Branch that's about, when it's about one. Since and
// Until are unix seconds. Ended is that it's over and the session is still to be
// told, and Held that this waits until A lets its project carry on.
type Wait struct {
	ID     string `json:"id"`
	What   string `json:"what"`
	On     string `json:"on,omitempty"`
	Branch string `json:"branch,omitempty"`
	Since  int64  `json:"since"`
	Until  int64  `json:"until"`
	Ended  bool   `json:"ended,omitempty"`
	Held   bool   `json:"held,omitempty"`
	Time   bool   `json:"time,omitempty"` // it's for a time, which What and Until both are
}

// ClosedTab is a tab that closed recently, as it was when it closed: ID is
// the id it had (a reopen names it by this), At when it closed, in unix
// milliseconds, and Reason why, "" for one an older build closed.
type ClosedTab struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Emoji string `json:"emoji,omitempty"`
	Kind  string `json:"kind"`
	Cwd   string `json:"cwd"`
	At    int64  `json:"at"`

	Reason string `json:"reason,omitempty"`
	// LastRan is what last ran in it, for a shell, as TabInfo.RanBefore is.
	LastRan string `json:"lastRan,omitempty"`
}

// FinishedSession is an open session with nothing left to do in it, as far as
// InOut can tell: Unsure is what may be left and it can't, "" for nothing.
// Memory is what closing it frees, in bytes, and Last when its conversation
// last gained anything (unix seconds).
type FinishedSession struct {
	Tab    string `json:"tab"`
	Memory uint64 `json:"memory,omitempty"`
	Last   int64  `json:"last,omitempty"`
	Unsure string `json:"unsure,omitempty"`
}

// PluginsInfo is what the accepted plugins add, each list in the order the
// plugins were installed.
type PluginsInfo struct {
	Commands   []PluginCommand   `json:"commands,omitempty"`
	Keys       []PluginKey       `json:"keys,omitempty"`
	Panels     []PluginPanel     `json:"panels,omitempty"`
	Spaces     []PluginSpace     `json:"spaces,omitempty"`
	Lists      []PluginList      `json:"lists,omitempty"`
	Selections []PluginSelection `json:"selections,omitempty"`
	Settings   []PluginSetting   `json:"settings,omitempty"`
	// Installed is every one of them, with or without anything to set.
	Installed []PluginName `json:"installed,omitempty"`
}

// PluginName is a plugin, what it's called and what it does.
type PluginName struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about,omitempty"`
}

// PluginCommand is one plugin command for the palette: When is the contexts
// that must all hold for it to show, Panel the panel it shows or hides,
// Space the space tab it opens or hides, List the list it drops (all ""
// for one that runs in the plugin), Builtin says its plugin is built into
// InOut, and Stopped says its plugin has stopped after crashing, so
// running it only says so.
type PluginCommand struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	When       []string `json:"when,omitempty"`
	Panel      string   `json:"panel,omitempty"`
	Space      string   `json:"space,omitempty"`
	List       string   `json:"list,omitempty"`
	Typed      string   `json:"typed,omitempty"`
	Plugin     string   `json:"plugin"`
	PluginName string   `json:"pluginName"`
	Builtin    bool     `json:"builtin,omitempty"`
	Stopped    bool     `json:"stopped,omitempty"`
}

// PluginKey is a key that runs a plugin command: a key name, or "prefix "
// and one. When is the key's contexts joined with its command's, Group the group of InOut's it shows in ("" for
// Plugins) and Label its short label ("" for the command's title).
type PluginKey struct {
	Key     string   `json:"key"`
	Command string   `json:"command"`
	When    []string `json:"when,omitempty"`
	Group   string   `json:"group,omitempty"`
	Label   string   `json:"label,omitempty"`
}

// PluginSpace is a kind of space tab a plugin has: its name in the space's
// row and the one-character icon before it. A popover (Kind "popover") is
// drawn at the top centre, Width columns by Height rows.
type PluginSpace struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Icon   string `json:"icon"`
	Kind   string `json:"kind,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	// Scope is which float a space of kind "tab" is a tab of: "global" or
	// "project". "" for any other kind.
	Scope string `json:"scope,omitempty"`
	// Plugin is the plugin's id, so that a tab's Space is Plugin + "/" + ID.
	Plugin string `json:"plugin,omitempty"`
}

// PluginList is a list a plugin's command drops: Empty is what it says
// with no rows, and Keys are its keys besides Enter. MarkKey is the key (one
// of Keys) a click on a row's mark picks the row with, "" for Enter.
type PluginList struct {
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Empty   string          `json:"empty,omitempty"`
	Keys    []PluginListKey `json:"keys,omitempty"`
	MarkKey string          `json:"markKey,omitempty"`
	// Filter makes typing filter the rows on their text. Groups are what
	// Tab cycles through after All, each showing the rows with its ID as
	// their Group.
	Filter bool              `json:"filter,omitempty"`
	Groups []PluginListGroup `json:"groups,omitempty"`
}

// PluginListGroup is one of a list's groups.
type PluginListGroup struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// ListRow is one row of a plugin's list: Text, then Detail (muted), after
// When (unix milliseconds, 0 for none: the server turns the plugin's unix
// seconds into milliseconds, as the window's lists draw times). Style is a
// decoration's style for Text ("" for plain). A row with a Project (a git
// root's path, as a plugin's `project` always is) shows only on tabs in that
// repo.
type ListRow struct {
	ID      string `json:"id"`
	Text    string `json:"text,omitempty"`
	Detail  string `json:"detail,omitempty"`
	When    int64  `json:"when,omitempty"`
	Style   string `json:"style,omitempty"`
	Project string `json:"project,omitempty"`
	// New draws the whole row, time, text and detail, in the text colour,
	// as the notifications list draws an entry not yet seen.
	New bool `json:"new,omitempty"`
	// Tab, when set, shows the row only when the list is dropped on that
	// tab (or on a floating space of it).
	Tab string `json:"tab,omitempty"`
	// Mark is at most 2 cells drawn at the row's right edge, in MarkStyle
	// (a decoration's style, "" for the text colour).
	Mark      string `json:"mark,omitempty"`
	MarkStyle string `json:"markStyle,omitempty"`
	// Group is one of its list's group ids; a row with none shows only
	// under All.
	Group string `json:"group,omitempty"`
}

// PluginListKey is a key in a plugin's list. Stay keeps the list open.
type PluginListKey struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Stay  bool   `json:"stay,omitempty"`
}

// PluginSelection is a key in copy mode that sends Command the selection.
type PluginSelection struct {
	Key     string `json:"key"`
	Command string `json:"command"`
	Label   string `json:"label,omitempty"`
}

// PluginSetting is a row a plugin adds to the settings page, saved under
// plugins.<Plugin>.<Key>. Type is bool, choice, number or text. A text's value
// is only shown with Shown, and with Runs it's a program the plugin runs.
type PluginSetting struct {
	Plugin  string   `json:"plugin"`
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	About   string   `json:"about,omitempty"`
	Type    string   `json:"type"`
	Choices []string `json:"choices,omitempty"`
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
	Default any      `json:"default,omitempty"`
	Shown   bool     `json:"shown,omitempty"`
	Runs    bool     `json:"runs,omitempty"`
}

// PluginPanel is one plugin panel: Width is columns ("48") or a share of
// the window ("40%"), and Tab its tab's id once it has one.
type PluginPanel struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Width      string `json:"width"`
	Plugin     string `json:"plugin"`
	PluginName string `json:"pluginName"`
	Tab        string `json:"tab,omitempty"`
	// Dock is "below" for a strip under the terminal, "" for a float.
	Dock string `json:"dock,omitempty"`
}

// Where a tab whose git worktree has gone opens: in the worktree, made again on
// its branch, or in the main folder of its repo.
const (
	OpenInWorktree = "worktree"
	OpenInMain     = "main"
)

// Choice is one answer a plugin's popup offers: the key that picks it and
// its label.
type Choice struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// FoundItem is a file Claude offered from a tab: its offer id, the path and
// line, and what A picked for it ("viewed", "edited", "copied", "not opened",
// or "" while it waits).
type FoundItem struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Line   int    `json:"line,omitempty"`
	Picked string `json:"picked,omitempty"`
}

// Cursor is the cursor position in a screen message.
type Cursor struct {
	X      int  `json:"x"`
	Y      int  `json:"y"`
	Hidden bool `json:"hidden"`
}

// What a MouseEvent is.
const (
	MousePress   = "press"
	MouseMotion  = "motion"
	MouseRelease = "release"
)

// MouseEvent is a press, motion or release for a tab's program. X and Y are
// the cell in the program's screen, 0-based from its top left. Motion with no
// button outside the screen says the pointer has left it.
type MouseEvent struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Button int    `json:"button,omitempty"` // a uv.MouseButton: 1 left, 2 middle, 3 right, 0 none
	Kind   string `json:"kind"`             // MousePress, MouseMotion or MouseRelease
	Mod    int    `json:"mod,omitempty"`    // a uv.KeyMod
}

// Key is a key press in a form that survives JSON.
type Key struct {
	Text    string `json:"text,omitempty"`
	Mod     int    `json:"mod,omitempty"`
	Code    rune   `json:"code,omitempty"`
	Shifted rune   `json:"shifted,omitempty"`
	Base    rune   `json:"base,omitempty"`
}

// Enters reports whether k enters what's at a prompt.
func (k Key) Enters() bool {
	mod := uv.KeyMod(k.Mod) &^ (uv.ModCapsLock | uv.ModNumLock | uv.ModShift) // a program is sent the same with shift
	return k.Code == uv.KeyEnter || k.Code == uv.KeyKpEnter || mod == uv.ModCtrl && (k.Code == 'j' || k.Code == 'm')
}

// Interrupts reports whether k is ctrl+c. In a shell's history search it leaves
// what was at the prompt before, so it doesn't always clear that.
func (k Key) Interrupts() bool {
	return k.Code == 'c' && uv.KeyMod(k.Mod)&^(uv.ModCapsLock|uv.ModNumLock) == uv.ModCtrl
}

// KeyFrom converts an uv.Key. Key repeat is not carried.
func KeyFrom(k uv.Key) Key {
	return Key{Text: k.Text, Mod: int(k.Mod), Code: k.Code, Shifted: k.ShiftedCode, Base: k.BaseCode}
}

// UV converts back to a uv.Key.
func (k Key) UV() uv.Key {
	return uv.Key{Text: k.Text, Mod: uv.KeyMod(k.Mod), Code: k.Code, ShiftedCode: k.Shifted, BaseCode: k.Base}
}

// Encoder writes messages, one per line. Send is safe for concurrent use.
type Encoder struct {
	mu sync.Mutex
	w  io.Writer
}

func NewEncoder(w io.Writer) *Encoder { return &Encoder{w: w} }

// Send writes m as a single line in one Write call.
func (e *Encoder) Send(m Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) >= MaxLine {
		return ErrTooLong
	}
	b = append(b, '\n')
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err = e.w.Write(b)
	return err
}

// Decoder reads messages, one per line.
type Decoder struct {
	s *bufio.Scanner
}

func NewDecoder(r io.Reader) *Decoder {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 0, 64<<10), MaxLine)
	return &Decoder{s: s}
}

// Next returns the next message, skipping blank lines. It returns io.EOF at
// the end of the stream and bufio.ErrTooLong for a line over MaxLine.
func (d *Decoder) Next() (Message, error) {
	for d.s.Scan() {
		line := d.s.Bytes()
		if len(line) == 0 {
			continue
		}
		var m Message
		if err := json.Unmarshal(line, &m); err != nil {
			return Message{}, err
		}
		return m, nil
	}
	if err := d.s.Err(); err != nil {
		return Message{}, err
	}
	return Message{}, io.EOF
}

// What a session asked to finish up is doing (FinishRow.Does), and what git
// says of its folder (FinishRow.Git).
const (
	FinishWorking    = "working"
	FinishNeedsYou   = "needs-you"
	FinishBackground = "background" // its turn is over, with work of its own still running
	FinishStopped    = "stopped"
	FinishError      = "error"
	FinishPaused     = "paused"
	FinishClosed     = "closed"

	GitClean   = "clean"
	GitDirty   = "dirty"
	GitNone    = "none"    // the folder is in no checkout
	GitUnknown = "unknown" // git didn't answer
)

// Carry is when stopped sessions carry on, in unix seconds, by project, "" for
// every one. Offer is only there for a window that asked.
type Carry struct {
	Set   map[string]int64 `json:"set,omitempty"`
	Offer *CarryOffer      `json:"offer,omitempty"`
}

// CarryOffer is when usage comes back for Project, 0 when that isn't known,
// and What resets then. Start is how many sessions stopped now would start then,
// or now when At is 0.
type CarryOffer struct {
	Project string `json:"project,omitempty"`
	At      int64  `json:"at,omitempty"`
	What    string `json:"what,omitempty"`
	Start   int    `json:"start,omitempty"`
}

// What CarryWord gives.
const (
	CarryOff   = "off"
	CarryUsage = "usage" // when usage comes back
)

// CarryWord is what text asks of a CarryAt where it's a word and not a time,
// "" where it isn't one.
func CarryWord(text string) string {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "off", "none", "no", "never", "0":
		return CarryOff
	case "usage", "reset", "when my usage comes back":
		return CarryUsage
	}
	return ""
}

// What a CarryOffer's What can be.
const (
	CarryFive  = "five"
	CarryWeek  = "week"
	CarryLimit = "limit" // one that a session is stopped at
)

// Finish is the sessions asked to finish up and stop, in the order they were
// asked.
type Finish struct {
	Rows []FinishRow `json:"rows"`
	// Missed is the open sessions that couldn't be asked, though they may be
	// working.
	Missed []FinishMissed `json:"missed,omitempty"`
}

// FinishMissed is one of those, and why.
type FinishMissed struct {
	Tab  string `json:"tab"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

// FinishRow is one of them. Name and Project are for a tab that has closed.
// Times are unix seconds: Until ends the time it was given, Told is when it
// was told (0 before that), and Stopped when it last stopped, which stays if it
// starts again. Git is "" until it has been looked at. Files is how many files
// aren't committed and Mid what the checkout is in the middle of, "merge" say.
// Cant is why it stopped without being told, "" when it was.
type FinishRow struct {
	Tab     string `json:"tab"`
	Name    string `json:"name"`
	Project string `json:"project,omitempty"`
	Asked   int64  `json:"asked"`
	Until   int64  `json:"until"`
	Told    int64  `json:"told,omitempty"`
	Stopped int64  `json:"stopped,omitempty"`
	Does    string `json:"does"`
	Git     string `json:"git,omitempty"`
	Files   int    `json:"files,omitempty"`
	Mid     string `json:"mid,omitempty"`
	Cant    string `json:"cant,omitempty"`
}

// Over reports whether the session has stopped, for whatever reason.
func (r FinishRow) Over() bool {
	switch r.Does {
	case FinishStopped, FinishError, FinishPaused, FinishClosed:
		return true
	}
	return false
}

// finishOld is how long after it was asked a session counts as asked: after
// that it's from another day.
const finishOld = 12 * time.Hour

// Old reports whether the session was asked on another day, so it's asked
// again when it's working.
func (r FinishRow) Old(now time.Time) bool { return now.Sub(time.Unix(r.Asked, 0)) > finishOld }

// What Goes.Do asks.
const (
	GoesCheck = "check" // what starting Name, Job and Ways would do, answered with Title, Body and Yes
	GoesStart = "start" // starts them, once the user has said yes to that. The answer has the Set
	GoesLook  = "look"  // git and the last replies are read again for Set
	GoesPick  = "pick"  // go N of Set is the one to keep, 0 for none
	GoesClose = "close" // Tabs, sessions of Set that weren't picked, are closed
)

// Goes is what a window asks about goes at a job, or is told. Why is why the
// server didn't do it.
type Goes struct {
	Do    string   `json:"do,omitempty"`
	Name  string   `json:"name,omitempty"`
	Job   string   `json:"job,omitempty"`
	Ways  []string `json:"ways,omitempty"`
	Set   string   `json:"set,omitempty"`
	N     int      `json:"n,omitempty"`
	Tabs  []string `json:"tabs,omitempty"`
	Title string   `json:"title,omitempty"`
	Body  string   `json:"body,omitempty"`
	Yes   string   `json:"yes,omitempty"`
	Plan  string   `json:"plan,omitempty"` // what a check showed, which a start gives back
	Why   string   `json:"why,omitempty"`
	Sets  []GoSet  `json:"sets,omitempty"`
}

// GoSet is two to four sessions on one job, each going about it differently.
// Picked is the go the user is keeping, counted from 1, 0 for none yet.
type GoSet struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Job     string `json:"job"`
	Project string `json:"project,omitempty"`
	Made    int64  `json:"made"` // unix seconds
	Picked  int    `json:"picked,omitempty"`
	Goes    []Go   `json:"goes"`
}

// Go is one of them. The rest is only there once it's been Looked at: Known is
// that git answered, about what has changed since it started, New is files
// git doesn't have yet, and Gone that its folder has been taken away. Picture is
// the code block its last reply had, Run the command that reply gives to see
// what it made, which is Typable (internal/goes), and Reply the rest of that.
type Go struct {
	Tab     string   `json:"tab,omitempty"`
	Way     string   `json:"way"`
	Branch  string   `json:"branch"`
	Dir     string   `json:"dir"`
	Looked  bool     `json:"looked,omitempty"`
	Gone    bool     `json:"gone,omitempty"`
	Known   bool     `json:"known,omitempty"`
	Commits int      `json:"commits,omitempty"`
	Files   int      `json:"files,omitempty"`
	New     int      `json:"new,omitempty"`
	Add     int      `json:"add,omitempty"`
	Del     int      `json:"del,omitempty"`
	Picture []string `json:"picture,omitempty"`
	Run     string   `json:"run,omitempty"`
	Reply   string   `json:"reply,omitempty"`
}

// What a window asks about a project's saved commands.
const (
	CommandsList    = "list"
	CommandsSave    = "save"     // Name and Text, a new one or, with CommandID, a change
	CommandsRemove  = "remove"   // CommandID
	CommandsPutBack = "put-back" // CommandID, as it was before a session changed it
	CommandsUsed    = "used"     // CommandID, which the user has copied
)

// Commands is what a window asks about a project's saved commands, or is told.
// From is the text the user saw of the one with CommandID: nothing is done to
// one that has changed since. Why is why the server didn't do it.
type Commands struct {
	Do        string         `json:"do,omitempty"`
	Project   string         `json:"project,omitempty"`
	CommandID string         `json:"commandId,omitempty"`
	From      string         `json:"from,omitempty"`
	Name      string         `json:"name,omitempty"`
	Text      string         `json:"text,omitempty"`
	List      []SavedCommand `json:"list,omitempty"`
	Why       string         `json:"why,omitempty"`
}

// SavedCommand is one of them (internal/savedcommands). By is the session that wrote
// it, "" for the user, New that the user hasn't used it since, and Was what it
// was before that. Times are unix seconds, 0 for never.
type SavedCommand struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Text   string `json:"text"`
	By     string `json:"by,omitempty"`
	New    bool   `json:"new,omitempty"`
	Was    string `json:"was,omitempty"`
	Used   int64  `json:"used,omitempty"`
	Ran    int64  `json:"ran,omitempty"` // when it last ended, as far as is known
	Failed bool   `json:"failed,omitempty"`
}
