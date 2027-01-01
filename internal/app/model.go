// Package app is the InOut window: two columns of blocks, the open tab's
// terminal, the bottom bar and the key popup. It talks to the server over
// Server.
package app

import (
	"context"
	"log"
	"slices"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/side/draw"
	"github.com/AaronMachin/inout/internal/theme"
)

// Server is the app's connection to the server (a *client.Conn).
type Server interface {
	Send(protocol.Message) error
	// Messages is closed when the connection ends.
	Messages() <-chan protocol.Message
}

// Options configure a Model.
type Options struct {
	Settings settings.Settings
	// Connect makes a new connection when the server goes away.
	Connect func(context.Context) (Server, error)
	// Home is the user's home folder, shown as ~ in a folder.
	Home string
	// Notice is shown in the strip until the first key (a broken settings file).
	Notice string
	// Clipboard writes copied text to the clipboard; the system clipboard when nil.
	Clipboard func(string) error
	// NeedsYou is the tab waiting longest on A when the window connected
	// (from the server's welcome): the window opens on it.
	NeedsYou string
	// Light is whether a light and dark pair of themes starts on its light side.
	Light bool
	// ReduceMotion reads macOS Reduce motion, for motion "auto"; the
	// defaults command when nil.
	ReduceMotion func() bool
	// AppState is the file the window remembers things in between runs
	// (paths.AppState()); nothing is remembered when it is "".
	AppState string
	// SettingsFile is settings.json (paths.Settings()). Its keys setting is
	// read again with each plugins message, as inout plugin install may have
	// saved a key to it; nothing is read again when it is "".
	SettingsFile string
	// SettingsLog is the list of changes made to settings
	// (paths.SettingChanges()), "" for a window that never changes one.
	SettingsLog string
	// Computer is this one, as a setup is saved from it or loaded on it. With no
	// config folder there are none to move.
	Computer setupfile.Computer
	// Now is the clock; time.Now when nil. Tests move it on instead of waiting.
	Now func() time.Time
}

// reconnectFor is how long the app tries to reach a server that went away before
// it says it can't. It goes on trying (see keepTrying).
const reconnectFor = 10 * time.Second

type mode int

const (
	modeTab           mode = iota // keys go to the focused tab
	modePrefix                    // the prefix was pressed
	modeConfirm                   // a y/n question
	modeRename                    // typing a tab's new name
	modeCopy                      // copy mode: moving through the frozen view, selecting
	modeOffer                     // an offer's pop-up shows
	modePluginPopup               // a plugin's popup shows
	modePins                      // the focused tab's pins list shows
	modeTabHistory                // the list of recently closed tabs shows
	modeOpened                    // the list of what agents have just opened shows (opened.go)
	modePluginList                // a plugin's list shows
	modePluginInput               // a plugin's text field shows
	modeProjectPicker             // the project picker shows
	modeAgentPicker               // the list of agents shows (agentpicker.go)
	modeSplitSide                 // choosing the side a tab goes on (splitpick.go)
	modeCard                      // the card about a stuck session has the keys (stuckcard.go)
	modeArrange                   // resizing, swapping and the rest in a split (arrange.go)
	modeGrab                      // letters are on what can be copied (grab.go)
	modeCopyMenu                  // the copy menu shows (copymenu.go)
)

type linkState int

const (
	linkUp linkState = iota
	linkReconnecting
	linkUnreachable
)

// Model is the app window.
type Model struct {
	srv          Server
	gen          int // counts connections, so messages from an old one are ignored
	moves        int // A's moves on this connection (protocol.Message.Asked)
	connect      func(context.Context) (Server, error)
	reconnectFor time.Duration
	// keepTryingEvery is how often it tries after that.
	keepTryingEvery time.Duration
	link            linkState

	set settings.Settings
	// settingsFile is where the settings are read again from (Options.SettingsFile).
	settingsFile string
	// showsOnly is why this window changes nothing, "" when it can (see
	// protocol.Message.ShowsOnly).
	showsOnly   string
	computer    setupfile.Computer // for moving a setup (setupsplace.go)
	settingsLog string             // Options.SettingsLog
	endings     []*endingSave      // saves that wait on something being looked for
	savesDue    int                // changes to settings made here that aren't in the copy of that yet
	light       bool               // a light and dark pair of themes shows its light side, as the server says
	// turning is the last "Toggle light and dark" of a pair, until the server has
	// answered it, "" for none. turns counts them.
	turning string
	turns   int
	// settingsWrong is what is wrong in settings.json, settingsKnown the same
	// with the theme's own file, settingsSaid the notice that last said so and
	// settingsTold what was in it.
	settingsWrong               []settings.Problem
	settingsKnown, settingsTold []mistake
	settingsSaid                string
	keymap                      keys.Keymap
	// plugins is what the last plugins message said; pluginKeys its keys in
	// install order, nil until the first message.
	plugins protocol.PluginsInfo
	// projectSettings is every project's own settings, as the server last sent them.
	projectSettings []protocol.ProjectSettings
	// decides is how much sessions decide, nil while the Decisions plugin hasn't said.
	decides *protocol.Decides
	// boxed is the stuck sessions whose box the user has gone from to the session,
	// by tab, with what each was stuck on: they've a card from then on.
	boxed      map[string]string
	inks       projectInks // their colours as drawn
	pluginKeys []keys.PluginKey
	nav        *keys.Nav
	theme      theme.Theme
	look       look
	files      files             // settings.json and the themes, in memory
	filesTaken bool              // the settings are what files has, not only what the window started with
	setOnDisk  settings.Settings // as they are without a change not in the file yet
	worker     fileWorker
	home       string

	w, h int
	// allTabs is every project's tabs, in tree order (floats and panels left
	// out); tabs is those of the project the window is in (project, "" the
	// top level), its forum, board and main agent first.
	// projects is every project, as the server last listed them.
	allTabs  []protocol.TabInfo
	tabs     []protocol.TabInfo
	project  string
	projects []protocol.ProjectInfo
	// col1Folded is the repo headings folded in column 1, by row id, and
	// archivedOpen whether its Archived heading is open.
	col1Folded   map[string]bool
	archivedOpen bool
	focused      string         // the tab: the float, when it shows, sits over it
	splits       []layout.Panes // the tabs that share the session panel, each in one at most (panes.go)
	// splitsAsked is how many changes to them this window has made on this
	// connection, splitsTaken how many of those the server has answered, and
	// splitsSeen whether any server has ever sent its own.
	splitsAsked, splitsTaken int
	splitsSeen               bool

	screens    map[string]*screen
	sides      map[string]*sideState                                            // each tab's side view (sideview.go)
	sideFormat *sideFormat                                                      // the side view's text being formatted, nil for none
	goShells   map[string]goShell                                               // the shells opened from goes' cards, by the go's folder
	formatView func(context.Context, side.View, draw.Styles) (*draw.Doc, error) // formats it, swapped by tests

	floats     []protocol.TabInfo // the floating terminals, by order
	floatSeq   int
	floatHeld  []protocol.Message // keys and pastes typed while the float is being made
	keptNotes  []keptNotes        // what A typed for notes that weren't there yet (keepNote)
	backHeld   []protocol.Message // keys and pastes for tabs still being brought back (toTab)
	backOver   map[string]bool    // the tabs too much was typed for, which get none of it
	unlisted   bool               // a new connection hasn't sent its list of tabs
	shellAfter *shellAfter        // the shell of another project the window is on its way to, nil for none (floatshells.go)
	spaceOver  Float              // the float the next plugin space to open goes over (RunCommandOver)
	overSeq    int                // the last command that set it
	nothing    bool               // focus mode left the window with nothing open (see neighbour)
	leftTab    string             // the tab focus was left on with nothing open (see leftBehind)
	fellAway   string             // the tab in another project that the window fell to under a float (see nothingOpen)
	awaiting   bool               // the server is about to name the tab it moves the window to; no show until then (floatmove.go)
	awaitSeq   int                // the last such wait
	awaitTimed int                // the last one with a timer
	showMoved  bool               // the last show takes the window to project showTo, and no list has said so yet
	showTo     string             // see showMoved
	picked     bool               // the window asked for project pickedTo, and the server hasn't said it's there yet
	pickedTo   string             // see picked
	pickedAt   time.Time          // when it was last asked for
	pickedTwo  bool               // it has been asked for twice (pickLate)
	toldTab    string             // the tab the last show named, "" once the window has asked for a project since
	pickedID   string             // the id of the message asking for it
	rejoinID   string             // the pickedID sent on connecting again
	askSeq     int                // numbers the messages asking for a project or a forum
	forumAsked string             // the id of the message asking for a forum, board, notes or the main harness, while the window waits to be there
	forumAt    time.Time          // when it was sent
	forumKind  string             // which of those it is
	forumOf    string             // whose
	forumTaken bool               // the server has named another tab since: what A types is still for the forum
	rejoining  bool               // a new connection hasn't said which project the window is in
	heldBytes  int

	notesFloat   string               // what notesOnFloat last saw in the open float
	notesUnder   string               // the session reached under a page, not seen yet
	spaceClosing map[string]time.Time // the floats' shells and pins being closed, since when

	harnessSeq int // numbers the harness messages, and the two floats' own for their tabs

	lastFloatTab map[string]string // the tab each project's float was last on, and the global one's under "|"

	mode       mode
	prefixSeq  int  // which prefix press a popup timer belongs to
	popupShown bool // the key popup is up
	confirm    *confirmation
	clickedAt  time.Time // when a click last answered a y/n question

	edgeClicked edgeClick // the last click on an edge between two panes (edgedrag.go)

	deadPress bool      // the mouse's button went down too soon after (afterAnswer)
	pressed   lastPress // the mouse's last press (changedUnder)
	entered   lastEnter // the last enter (answersUnread)
	undrawn   bool      // something has come since the canvas was drawn
	input     *Input    // the rename field
	renaming  string    // the tab being renamed

	// The tabs A has asked for and isn't on yet (tabcoming.go). newAsks are
	// the new ones. reopenAsked is the message asking for a closed tab
	// again, "" once it's there, reopenAt when it went, reopenKnown the tabs
	// there were, and reopenTab the tab the server says it is. asked is
	// every such message still waited on, in order, cameAsk the one whose
	// tab has just come, and tabTyped what A has typed for them.
	newAsks     []tabAsk
	reopenAsked string
	reopenAt    time.Time
	reopenKnown map[string]bool
	reopenTab   string
	asked       []askedTab
	cameAsk     string
	cameTab     string // that tab, "" for whatever has the keys
	tabTyped    []typedForTab
	tabLeft     bool // A has gone elsewhere since asking
	answered    bool // the server has said which tab an ask got
	lateTicking bool
	slowTicking bool // harnessSlowMsg is on its way
	newSeq      int
	notice      string
	holding     string              // what closing something waits for (closingHeld), said until it's over
	tourWaits   map[string]tourWait // tours asked for from here, by tab
	tourCan     *tourCan            // the ask whether a session can be asked for one, nil once it's answered
	holdEsc     bool                // esc still closes it at once: nothing has been typed since

	scroll scrollback // how far the focused tab is scrolled back
	// parked is where the other panes of the split are scrolled back to, by
	// tab, those on their live screens left out.
	parked     map[string]*scrollback
	copy       *copyMode  // copy mode, while it's on
	grab       *grabbing  // the letters on what can be copied, while they're up
	copyMenu   *copyMenu  // the copy menu, while it's up
	progPress  *progPress // a press a program got, until its release (progmouse.go)
	gutter     int        // the line number gutter's width
	sentShrink int        // the columns the last show took off the tab for the gutter
	clipboard  func(string) error
	// readClipboard is what's on it, swapped by tests.
	readClipboard func() (string, error)
	copier        copier
	copyCmd       tea.Cmd  // makes the copy just asked for, taken by this Update
	reqSeq        int      // numbers history requests
	pendingCopy   *copyJob // a copy waiting for history rows
	lastCopy      *copied  // the last mouse copy, to pin, until something else is copied
	find          *findJob // a search waiting for history rows

	palette      *palette               // the command palette, while its float is open
	cardAt       string                 // the tab whose stuck card the user stepped to
	splitting    *splitPick             // the tab picked for a split, in modeSplitSide
	visited      []string               // the tabs the user was last in, newest first (splitkeys.go)
	namesKeys    bool                   // the terminal names each key it sends (splitkeys.go)
	filled       map[string]bool        // the panes that fill the session panel, one of a split at most (arrange.go)
	help         *helpPage              // help, while its float is open
	panels       []protocol.PluginPanel // the panels the plugins add
	panelTabs    []protocol.TabInfo     // the tabs that are panels, left out of tabs
	openHeld     bool                   // what the float holds was typed while InOut started
	backLeft     int                    // how many listed tabs are still to be brought back
	backMoving   int                    // how many of those only wait for their holder (TabInfo.Moving)
	backSince    time.Time              // since when some have been, zero for none
	redock       bool                   // after a reconnect: tell the server the panel float is open
	appStatePath string
	saver        *stateSaver // writes to it

	zoomed      bool                // only the tab and the strip show
	zoomSaid    bool                // how to get the columns back has been said
	dock        dockState           // the plugin strip under the open session's terminal
	jumpAsked   time.Time           // when the person last asked for something (asksForJump)
	dockExits   []time.Time         // when the strip's program was last started again
	sentShown   []protocol.ShownTab // what the last show said, so it is only sent again when it changes
	sentHidden  []protocol.ShownTab // and the panes it said are hidden
	sentFocused string
	sentStrip   string // the strip's tab, when the last show said A is in it
	sentFrom    string // searchFrom as the last show had it
	// searchStayed is set as search goes with the screen staying where it is
	// (searchLeft), until a show says so. After esc the show that goes back does.
	searchStayed bool
	sentCovered  bool   // what the last show said of a page covering the tab
	behind       bool   // A is in another app, as far as the terminal says
	sentBehind   bool   // and what the last show said of that
	sentViewing  string // and of the project A is viewing (see viewing)

	now     func() time.Time // the clock, swapped by tests
	ticking bool             // the working tick is running

	activeSent time.Time // when an active message was last sent

	asks []protocol.Message // InOut's own questions waiting to show, oldest first
	// askAside is those the user has gone to the session of before answering.
	askAside []asideAsk
	// whereAsked asks where a sleeping session whose worktree has gone opens,
	// waiting to show (see askedWhere).
	whereAsked *protocol.Message
	offers     []protocol.Message // offers for the focused tab waiting to show, oldest first
	offer      *offerPopup        // the offer pop-up, while it shows
	offerDone  map[string]bool    // offers picked here or in another window

	notesAsked bool                  // the history was asked for on this connection, so the bell counts what came before
	topbar     []protocol.Decoration // plugins' topbar items, as the last tabs message gave them
	stray      *protocol.Runaway     // too many programs that are in no tab, nil for none

	notes          notesState                    // the notifications in the global float
	pins           *pinList                      // the pins list, while it shows
	tabHist        *dropList                     // the tab history, while it shows
	focusOn        *protocol.Focus               // the project focus mode is on, nil for off (focusmode.go)
	focusLeft      *protocol.Focus               // the one this window has just left, until the server says so
	opened         justOpened                    // what agents have just opened
	toShow         wantShow                      // what an agent couldn't show the user yet (wantshow.go)
	plist          *pluginList                   // a plugin's list, while it shows
	listRows       map[string][]protocol.ListRow // each plugin list's rows, as the server last sent them
	listNotes      map[string]string             // each plugin list's note after its title
	picker         *projectPicker                // the project picker, while it shows
	agents         *agentPicker                  // the list of agents, while it shows
	agentsSeq      int                           // counts the asks for them
	summariesOff   bool                          // token use is low, and that's what stops the summaries
	ownUse         string                        // what InOut's own calls come to in a day, beside the setting
	weekly         *run.Last                     // when the weekly suggestions last ran, beside theirs, nil until it's read
	themes         *themesPop                    // the list of themes, while its row has been gone into (themesplace.go)
	paletteKept    paletteRowsKept               // the settings as the open palette lists them
	themesKept     themesList                    // every theme, worked out
	themesShown    int                           // how many lines of the list are in view
	settingsPage   *settingsPage                 // the settings place, from when it first opens
	settingsShut   time.Time                     // when esc closed it, until another key
	closed         []protocol.ClosedTab          // the recently closed tabs, newest first, as the server last said
	overProg       *overProgram                  // the program the pointer is over (progmouse.go)
	hover          hoverState                    // where the pointer is (hover.go)
	canvas         *canvas                       // what the window is drawn on, kept from one drawing to the next
	under          *canvas                       // what compose draws on, for what is dimmed
	notesAll       []protocol.Notification       // every entry this window knows, newest first
	reads          noteReads                     // what counts as read, saved per window
	everythingSeen int64                         // when Everything's list last stopped showing (unix ms), 0 for never

	pluginPops []protocol.Message // plugins' popups waiting for the window to be on their tab
	pluginPop  *pluginPopup       // a plugin's popup, while it shows
	plugInputs []*pluginInput     // plugins' inputs waiting for the window to be on their tab
	plugInput  *pluginInput       // a plugin's input, while it shows

	pluginFloats []protocol.Message // spaces and panels their plugins opened while A types, waiting (floatwait.go)
	pausedFor    Float              // the float they wait for A to stop typing in, nil for none

	goSets      []protocol.GoSet                   // the sets of goes at a job, the newest last (goespage.go)
	saved       map[string][]protocol.SavedCommand // each project's saved commands, as last heard
	commandsSeq int                                // of asks about them
	savedForm   *commandForm                       // the form that asked for it, kept for if it isn't
	toRead      map[string]*typedForThem           // the commands typed for the user, by tab, until they enter them
	enters      int                                // how many enters have come
	enterAt     time.Time                          // when the last did
	readAsked   int                                // how many questions the terminal has been asked
	readAsks    []readAsk                          // the questions the terminal hasn't answered (typedforthem.go)
	termAnswers bool                               // it has answered one
	termSilent  bool                               // it's taken not to
	lates       int                                // how many it was late with since
	heldEnter   bool                               // the key being taken may be the last enter, held
	savedAsk    string                             // the ask for a shell one is about to be typed in

	goesDraft *goesForm // the form for a new one, kept while it is closed

	// moment is that it's a good moment to get up, nil for no line (goodmoment.go).
	moment        *protocol.Moment
	awayOffer     *protocol.Away // a time away to say so of, nil for none (away.go)
	touched       bool           // A has pressed, clicked or pasted something in this window
	lastTyped     lastTyped      // A's last key when it was typing (typing.go)
	past          pastInput      // what the message in hand is to rewinding (pastinput.go)
	pastEnded     time.Time      // when rewinding ended by itself or didn't start, or what came since was dropped
	pastMouse     pastMouse      // what the mouse message in hand came to with a past screen up
	leftWith      leftWith
	pastSent      pastSent
	pastPrefix    bool                // the prefix was pressed at a past screen, or just after one
	termThen      string              // the terminal there was before the message in hand
	leftPast      leftPast            // the key that left rewinding (pastinput.go)
	typingTicking bool                // typingTick's message is on its way
	barChanged    time.Time           // when a click on a bottom bar hint last changed what the bar shows (barPress)
	hintPressed   time.Time           // when a click last pressed a program's hint (pressInTab)
	stoppedAt     time.Time           // when A's typing was stopped, or their last key since, zero when it isn't
	stopTicking   bool                // stopOverMsg is on its way
	pauseTicking  bool                // pauseOverMsg is on its way (ask.go)
	answering     heldAnswer          // the answer a box has been given, until it's sure it's no word (answerheld.go)
	clicking      bool                // what's pressed is a click's, so it starts no word
	stopped       stoppedKeys         // what's typed while it is (typingheld.go)
	halfTyped     map[draftIn]draft   // the line half typed in each float's tab (drafts)
	typingDue     time.Time           // when the next typingOverMsg comes
	newFrom       map[string]cameFrom // the new tabs A asked for and hasn't pressed enter in, and where from
	closing       map[string]bool     // the tabs A has asked to have closed

	openOn   string // the tab to open on when the first tabs come, if it's there
	toast    *toast // what happened on another tab, shown for a moment
	toastSeq int    // the number of the last toast, so older timers do nothing
	toastNew bool   // a toast came with the last message, and needs its timer

	starting     bool   // no tabs have come yet (start.go)
	startHarness bool   // the window opens on the main harness, once it has a size
	startedOn    Float  // the float it opened on by itself, nil for none
	startShell   string // or on this shell or pin, in its float

	readReduce    func() bool // reads macOS Reduce motion
	reduceRead    bool        // Reduce motion has been read
	reduceMotion  bool        // and it is on
	motionTicking bool        // a motion frame is on its way
	slide         *barSlide   // a column sliding out, while it does
	easeStart     time.Time   // when the pop-up that opened last started easing in
	moved         string      // the project that last moved repo (noteMoved)
	movedAt       time.Time   // when it did
	movedDue      bool        // its redraw isn't scheduled yet

	inputShow bool // the next show follows A's own input here (a click)

	snaps snapshots // the last lines of sessions not shown (snapshot.go)

	overviewFilter int // the overview's filter, kept while the window lives

	budgeting string // the project whose budget modeRename asks for, "" for a tab's name

	refused refusal // why what's typed for either of them can't be taken

	// carrying is that modeRename asks when stopped sessions carry on, and
	// carrySet when they do by project, unix seconds (see carryat.go).
	carrying *carryAsk
	carrySet map[string]int64

	// finish is how the sessions asked to finish up are getting on, nil when
	// none has been (see finishup.go).
	finish *protocol.Finish

	changes map[string]*changesState // each project's Changes page as A left it
	gits    atomic.Int32             // the gits Changes has running
	// editsKept is the edits Changes has read, of any project, those of the
	// page last open first (keepEdits).
	editsKept []*sessionEdits

	// wentInto is the tab a project picked by name opened, until the user types,
	// for the bottom bar (listHint).
	wentInto   string
	lost       int       // characters held that are going nowhere, until the bar says so (sayLost)
	lostSaid   int       // how many it last said
	reviewFrom string    // where going to what needs A started, "" for nowhere
	goesBack   *goesPage // the page A went to a go from, nil for none
	// reviewOn is the tab that took the user to, or one they've gone on to since,
	// reviewMoves how often they have, and reviewAt when it took them: the bottom
	// bar doesn't say the way back for ever (saysWayBack).
	reviewOn    string
	reviewMoves int
	reviewAt    time.Time

	spun int // frames the working mark has turned

	// briefTab is the session a brief was last put in, and briefAt when (see
	// secondEnter).
	briefTab string
	briefAt  time.Time
	// takingID is the ask of the brief on its way to a box, "" for none, and
	// takingTab whose: its float may go before it has landed.
	takingID, takingTab string
	spinTicking         bool // its next one is on the way

	recent []string // the sessions last visited, newest first (recent.go)

	answers *oneLook          // what this drawing has worked out so far (answers.go)
	kept    keptLook          // the last look, while it still holds (kept.go)
	onWork  func(what string) // told as one is worked out, for the tests

	inputTab string // the tab a key, a paste or the mouse last went to (pace.go)
	inputs   int    // how many have gone to one

	// shell is the columns' blocks and where focus is (block.go).
	shell shellState
}

// confirmation is a y/n question as it shows.
type confirmation struct {
	title, body       string
	yesLabel, noLabel string
	yes               func() tea.Cmd
	mainLabel         string // what m does, "" for no such answer (see askWhere)
	main              func() tea.Cmd
	goes              string            // the tab g goes to, "" for no such answer
	here              bool              // which is on screen already, so g only takes the question away
	from              *protocol.Message // a command's question as it came
	other             string            // the body v puts in place of this one, "" for none
	whole             bool              // v has
	otherLabel        string            // what v is called, "" for "see all of it"
	opened            time.Time         // when a command's opened, whatever has been typed at it since
	asked             string            // the question a command waits on (see ask.go), "" for the window's own
	stuck             string            // the Stuck.ID the box is about (stuckbox.go), "" for any other question
	stuckTab          string            // the tab that is
	shown             time.Time         // when it showed, or a command's was last typed at, for the dead time on its keys
}

// Messages the model sends itself.
type (
	serverMsg struct {
		gen    int
		before []protocol.Message // screens that were waiting ahead of msg (see listen)
		msg    protocol.Message
		came   time.Time // when it came, for the log of slow moments
	}
	serverGoneMsg      struct{ gen int }
	reconnectedMsg     struct{ srv Server }
	reconnectFailedMsg struct{ err error }
	popupMsg           struct{ seq int }
)

// New makes the app window around a connected server.
func New(srv Server, o Options) *Model {
	clipboard := o.Clipboard
	if clipboard == nil {
		clipboard = systemCopy
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	m := &Model{
		srv: srv, connect: o.Connect, reconnectFor: reconnectFor, keepTryingEvery: keepTryingEvery,
		theme: theme.Default(), home: o.Home, notice: o.Notice,
		screens: map[string]*screen{}, sides: map[string]*sideState{}, formatView: draw.Parse, scroll: newScrollback(""), clipboard: clipboard, readClipboard: systemPaste,
		now: now, offerDone: map[string]bool{}, openOn: o.NeedsYou,
		readReduce: o.ReduceMotion, appStatePath: o.AppState, reads: noteReads{Seen: time.Now().UnixMilli()},
		settingsFile: o.SettingsFile, settingsLog: o.SettingsLog, computer: o.Computer, starting: true, shell: newShellState(), light: o.Light,
	}
	m.saver = &stateSaver{path: o.AppState, read: readAppState, write: saveAppState, held: true}
	saved := loadAppState(o.AppState)
	m.look.last.dark, m.look.last.light = saved.LastDark, saved.LastLight
	m.col1Folded, m.archivedOpen = map[string]bool{}, saved.ArchivedOpen
	for _, id := range saved.Col1Folded {
		m.col1Folded[id] = true
	}
	for _, k := range saved.Col2Folded {
		m.shell.list.folded[k] = true
	}
	m.shell.list.bays.on = saved.ByStage
	if saved.NotesSeen > 0 {
		m.reads.Seen = saved.NotesSeen
	}
	m.reads = noteReads{Seen: m.reads.Seen, Visited: saved.NotesVisited, Shown: saved.NotesShown}
	m.everythingSeen = saved.EverythingSeen
	m.recent = saved.Recent
	m.files, m.setOnDisk = readFiles(m.settingsFile, m.themeDir(), m.settingsLog), o.Settings
	m.applySettings(o.Settings)
	m.saver.held = false
	m.settingsAtStart()
	m.OnSelect(m.notesOnSelect)
	m.OnSelect(m.toastOnSelect)
	// Leaving Everything for a project starts "finished since you looked"
	// from now.
	m.OnSelect(func(prev, now Selection) {
		if prev.Scope == ScopeEverything && now.Scope != ScopeEverything {
			m.shell.list.leftEverything(m)
		}
		m.shell.list.forumSelected(m, prev, now)
	})
	return m
}

func (m *Model) Init() tea.Cmd {
	if m.set.Motion == "auto" || m.set.Motion == "" {
		return tea.Batch(m.listen(), m.readReduceMotion())
	}
	return m.listen()
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Whatever the message was (a key, a click, the server), tell the
	// OnSelect listeners if the open session or project is now another.
	defer func() {
		m.undrawn = true
		m.selectionMoved()
		if m.reviewFrom != "" && m.here() == m.reviewFrom {
			m.reviewFrom = "" // back by some other way
		}
		if on := m.Selection().Tab; m.reviewFrom != "" && on != m.reviewOn { // a float over it is no move
			m.reviewOn = on
			m.reviewMoves++
		}
		m.noteVisit()
		m.noteProject()
		m.notesOnFloat()
		m.momentTouched(msg) // once a click on it has been handled
		m.settleBays(msg)    // last: the list may now be another project's
	}()
	m.bayUsed(msg)
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.PasteMsg:
		m.touched = true
		m.awayTouched()
		m.active()
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.PasteMsg:
		m.back()   // a terminal may not say the window is
		m.noJump() // before it is handled, which may ask again
		m.settingsPage.pressed(msg)
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && isEnter(k.Code, k.Mod) {
		m.enters, m.enterAt = m.enters+1, m.now()
	}
	if m.past = m.forPast(msg); m.past == pastOver {
		return m, m.stopTick() // what it says goes once the user pauses
	}
	if click, ok := msg.(tea.MouseClickMsg); ok {
		m.clickEndsTyping(click)
	}
	defer m.changedBy(msg)()
	was, place := m.keysNow(), m.scroll
	if was.past {
		place.on = false // the lines of a past screen aren't a place in the history
	}
	held := m.paletteHeld(msg)
	grabbed := m.grab != nil
	cmd := m.update(msg)
	m.past = pastNo // what's sent from here on was held from before
	m.prefixDone(msg)
	m.syncGrab() // before anything asks what has the keys
	m.syncCopyMenu(msg)
	m.placeFormsBack() // whether or not there's work to start
	follow := func() {
		if c := m.themesFollow(); c != nil {
			cmd = tea.Batch(cmd, c)
		}
		m.setupsFollow()
	}
	follow()
	if m.worker.busy() {
		if work := m.startWork(); work != nil {
			cmd = tea.Batch(cmd, work)
		}
		follow() // the work may have been done, and have an answer
	}
	m.paletteListAgain(msg)
	m.commandsDue()
	if m.copyCmd != nil {
		cmd, m.copyCmd = tea.Batch(cmd, m.copyCmd), nil
	}
	if m.agents != nil && m.agents.came && len(m.agents.typed) > 0 {
		cmd = tea.Batch(cmd, m.agentsTyped())
		was = m.keysNow() // the user's own keys moved them, not the server
	}
	m.syncTabTyped()
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		m.boxTyped(msg.String())
	case tea.PasteMsg:
		m.boxTyped("")
	case serverMsg, reconnectedMsg:
		m.keysGone(was)
	}
	if grabbed {
		m.grabGone(msg)
	}
	pastGone := func() bool { return was.past && (m.copy == nil || m.copy.past == nil) }
	ended := pastGone()
	if ended {
		m.rewindGone(was.notice, msg)
	}
	late, slow := m.lateTick(), m.slowTick()
	m.syncAsk()
	m.syncStuckBox()
	m.syncOffer()
	m.syncPluginPopup()
	m.syncPluginInput()
	m.syncPluginFloat()
	m.stripHandedBack()
	typed := tea.Batch(m.typingTick(), m.stopTick(), m.pauseTick())
	m.settleSide() // before what follows focus and the show
	if !ended && pastGone() {
		m.rewindGone(was.notice, msg) // a side view that closed did it
		typed = tea.Batch(typed, m.stopTick())
	}
	format := m.formatSide()
	m.sideGone(was)
	m.columnMoved()
	m.syncCovered()
	m.paletteKeep(held)
	m.followPins()
	m.scrollPalette()
	m.followFilled()
	m.keepPlaces(was.focused, place)
	m.syncGutter()
	if m.focused != m.wentInto {
		m.wentInto = ""
	}
	m.sayLost()
	return m, tea.Batch(cmd, late, slow, typed, format, m.motionTick(), m.searchPause(), m.snapTick(), m.spinTick())
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		had := m.shellLayout().Columns()
		m.w, m.h = msg.Width, msg.Height
		m.stopSlide() // the show below resizes the tab
		m.hideFloatIfTooSmall()
		// The program redraws at the new size, so a frozen or scrolled view is out of date.
		m.leaveCopy()
		// A view that waited for that shows now, so the session is sized once.
		// One that waits for a copy's rows or the program's mouse still does.
		m.takeSides()
		m.sendShow()
		if had && !m.shellLayout().Columns() {
			if m.shell.focus != BlockSide {
				m.Focus(BlockTerminal) // the columns went, and the one with focus doesn't slide out unasked
			}
			if m.shell.back != BlockNone && m.shell.back != BlockSide {
				m.shell.back = BlockTerminal // nor when the float open now closes
			}
		}
		m.refocus() // the Session block may have gone
		m.startOnHarness()
	case tea.KeyPressMsg:
		m.hover.on = false // the keys move the cursor now
		return m.key(msg)
	case spinTickMsg:
		m.spinTicking = false
		m.spun++
		return nil
	case snapTickMsg:
		m.snapAgain()
		return nil
	case activityLoaded:
		msg.apply()
		return nil
	case changesRead:
		return msg.apply(m)
	case changesGit:
		return msg.apply()
	case fileWorkMsg:
		return m.workDone(msg)
	case themeSettledMsg:
		m.themeSettled(msg)
	case copiedMsg:
		m.copied(msg)
	case themePastedMsg:
		m.themeClipboard(msg)
		return nil
	case sideFormatted:
		m.sideDone(msg)
	case sideTimeUp:
		m.sideLate(msg)
	case readTick:
		return m.askTerminal(msg)
	case readLate:
		m.terminalLate(msg)
	case uv.PrimaryDeviceAttributesEvent:
		m.terminalAnswered()
	case tea.KeyboardEnhancementsMsg:
		m.namesKeys = msg.SupportsKeyDisambiguation()
	case tea.FocusMsg:
		m.back()
	case tea.BlurMsg:
		m.behind = true
		m.hover.on = false
		m.leaveProgram() // the pointer may be gone too
		// The release may never come.
		m.endDrag()
		m.endProgPress()
	case tea.MouseWheelMsg:
		if m.mode == modeOffer || m.mode == modePluginPopup || m.mode == modeTabHistory || m.mode == modeOpened || m.mode == modeProjectPicker || m.mode == modeAgentPicker || m.mode == modePluginList || m.mode == modePluginInput || m.mode == modePins || m.mode == modeCard || m.mode == modeArrange || m.mode == modeGrab || m.mode == modeCopyMenu {
			return nil
		}
		if m.overToast(msg.X, msg.Y) || m.overOverlay("card", msg.X, msg.Y) {
			return nil // the toast takes no wheel, and nothing under it does
		}
		if m.overPrefixMenu(msg.X, msg.Y) {
			return nil
		}
		if m.tabFloatWheel(msg) {
			return nil // a float's, or nowhere under it
		}
		if m.blockWheel(msg) {
			return nil // a column block scrolls; focus stays
		}
		m.wheel(msg)
	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
		if _, click := msg.(tea.MouseClickMsg); click {
			m.movedOn()
		}
		at := msg.(tea.MouseMsg).Mouse()
		m.pointerMoved(at.X, at.Y)
		if m.link != linkUp {
			m.progPressWhileDown(msg.(tea.MouseMsg))
			if _, up := msg.(tea.MouseReleaseMsg); up {
				m.endDrag()
			}
			return nil
		}
		return m.mouse(msg.(tea.MouseMsg))
	case tea.PasteMsg:
		m.movedOn()
		switch {
		case m.link == linkReconnecting && m.keepForAgents(msg):
		case m.link != linkUp:
			m.typedOffline(msg)
		case m.typingStopped(msg):
		case m.keepForAgents(msg):
		case m.mode == modeRename:
			m.input.Insert(msg.Content)
		case m.mode == modePluginInput:
			m.plugInput.input.Insert(msg.Content)
		case m.paletteUp():
			m.palette.input.Insert(msg.Content)
			m.paletteTyped()
		case m.mode == modeCopy:
			if m.copy.search != nil {
				m.copy.search.Insert(msg.Content)
			}
		case m.helpUp():
			if m.help.search != nil {
				m.help.search.Insert(msg.Content)
			}
		case m.mode == modePluginList && m.plist.query != nil:
			m.pluginListPaste(msg.Content)
		case m.mode == modeOffer || m.mode == modePluginPopup || m.mode == modeTabHistory || m.mode == modeOpened || m.mode == modeProjectPicker || m.mode == modeAgentPicker || m.mode == modePluginList || m.mode == modePins || m.mode == modeSplitSide || m.mode == modeCard || m.mode == modeArrange || m.mode == modeGrab || m.mode == modeCopyMenu:
			m.notForBox() // a pop-up waits for a key: the paste goes nowhere
		case m.mode == modeConfirm && m.confirm.asked != "":
			m.notForBox() // only an answer takes it away, and a paste isn't one
		case m.mode == modeConfirm:
			// Nowhere to put it: drop it and go back to the tab.
			m.mode, m.confirm = modeTab, nil
		default: // the tab, or the prefix pending, which the paste cancels
			m.mode, m.popupShown = modeTab, false
			if took, cmd := m.floatPaste(msg.Content); took {
				m.nowTyping("")
				return cmd // the float's tab's or page's, or nowhere under a float
			}
			if m.dockKeys() {
				m.toProgram(m.dock.tab, protocol.Message{Type: protocol.TypePaste, Text: msg.Content})
				m.nowTyping("")
				break
			}
			if p, ok := m.blockAt(m.shell.focus).(Paster); ok && p.Paste(m, msg.Content) {
				break // the block's own text box's
			}
			if f := m.shell.focus; m.shell.float == nil && f != BlockTerminal && f != BlockNone && !m.forTab() {
				break // a list has the keys, so nothing is for the session
			}
			if m.sideKeeps() {
				break // the session is under its side view
			}
			if m.shell.float == nil && m.keepForTab(msg) {
				break
			}
			m.toLive()
			m.nowTyping("")
			if !m.keysNowhere() { // nothing open: never another project's session
				m.toProgram("", protocol.Message{Type: protocol.TypePaste, Text: msg.Content})
			}
		}
	case serverMsg:
		if msg.gen != m.gen {
			return nil
		}
		for _, screen := range msg.before {
			m.fromServer(screen)
		}
		m.fromServer(msg.msg)
		m.serverMoved()
		m.finishDockJump()
		cmds := []tea.Cmd{m.listen(), m.projectMade(), m.searchCame(msg.msg), m.movedTick()}
		switch msg.msg.Type {
		case protocol.TypeNote:
			cmds = append(cmds, m.noteArrived(msg.msg))
		case protocol.TypeAct:
			cmds = append(cmds, m.actAsked(msg.msg))
		case protocol.TypeTabs:
			m.shell.list.forumTabs(m)
			m.shell.list.pickersTabs(m)
		}
		if m.opened.tick {
			cmds = append(cmds, m.openedTick())
		}
		if m.toastNew {
			m.toastNew = false
			if m.toast != nil {
				cmds = append(cmds, toastTick(m.toast.seq, toastFor))
			}
		}
		cmds = append(cmds, m.awaitTick(), m.startTick())
		return tea.Batch(cmds...)
	case serverGoneMsg:
		if msg.gen != m.gen {
			return nil
		}
		log.Printf("app: lost the server; reconnecting")
		m.link = linkReconnecting
		m.keepFloatHeld()
		return m.reconnect()
	case reconnectedMsg:
		empty, in := m.nothingOpen(), m.project // in an empty project, "" the top level
		m.srv, m.link = msg.srv, linkUp
		m.closingHeld("")                        // a new server waits for nothing
		turned, want := m.turning != "", m.light // a toggle the old server may not have taken
		m.turning = ""
		light := m.light
		if c, ok := msg.srv.(interface{ Light() bool }); ok {
			light = c.Light()
		}
		m.takeShowsOnly(msg.srv)
		if turned && light != want && m.set.Theme.Pair() {
			m.light = light
			m.toggleTheme()
		} else {
			m.sideIs(light)
		}
		m.later(fileWork{}) // they may have changed with nobody to say so
		m.asksLost()
		m.activeSent = time.Time{}
		m.gen++
		m.newAsks, m.answered, m.notesAsked = nil, false, false
		m.focusLeft = nil // the server may not have heard
		m.moment = nil    // a server that has just started says when again
		m.awayAgain()
		m.goesAgain()
		m.newFrom, m.closing = nil, nil                // the new server knows nothing of them
		m.reopenAsked, m.shell.projects.made = "", nil // the old server's to answer
		m.shell.repoAsk = repoAsk{}
		m.shell.list.reconnected()
		if m.agentsComing() {
			m.askAgents() // the old server won't say
		}
		m.recordReconnected()
		m.pointsReconnected()
		m.tourReconnected()
		m.splitsReconnected()
		m.improveReconnected()
		m.commandsReconnected()
		m.historyReconnected()
		m.finishedAgain()
		m.takeDownFloats(func(f Float) bool { // what it waits for went with the old server
			if s, is := f.(*scopeFloat); is {
				return s.ask != "" && s.coming == "" // it may have no tab to wait for
			}
			if p, is := f.(*spaceFloat); is && p.was && p == m.shell.float {
				return false // it's asked for again below, as only one with nothing over it is
			}
			tf, is := f.(TabFloat)
			return is && tf.Tab() == ""
		})
		if f := m.openPanelFloat(); f != nil {
			// A per-window panel's tab belonged to the old connection. The
			// float waits for the tab the new server names.
			if f.tab != "" { // else it lost the server again before it had one
				f.before = f.tab
			}
			f.tab, f.was = "", true
		}
		m.loseHeld()
		m.leaveCopy()
		m.parked = nil
		m.pendingCopy = nil
		m.offers = nil // the server offers them again
		m.dropAsks()
		m.pluginPops = nil
		m.pluginFloats, m.pausedFor = nil, nil // their plugins start afresh, and ask again
		m.forumAsked = ""
		_, strip := m.dockPanel()
		m.dock = m.dock.kept() // the new server has no strip: ask for it again
		m.dock.coming = strip
		m.plugInputs = nil // the server sends them again on the tab
		m.screens = map[string]*screen{}
		m.redock = m.openPanelFloat() != nil
		m.settled() // the new server was going nowhere
		m.showMoved, m.picked = false, false
		m.moves = 0
		m.rejoining, m.unlisted = true, true
		m.shell.list.bays.again = m.now()
		if empty {
			m.leftTab = m.focused // so the show names no tab: A isn't on it
		}
		m.shellAfter = nil
		for _, f := range m.scopesUp() {
			f.loseBefore(m)
			if f.coming != "" {
				f.goBack(m, newTabLate) // what it asked for isn't coming
			}
		}
		m.sendShow()
		m.askKeptNotes(func(keptNotes) bool { return true }) // the server that was asked has gone
		if empty {
			m.askProject(in)
			m.picked = true // though the window has it as the project already
			m.rejoinID = m.pickedID
		}
		if m.progPress != nil && m.progPress.letGo {
			m.endProgPress()
		}
		m.askForum() // search's posts may not have come
		return m.listen()
	case reconnectFailedMsg:
		log.Printf("app: couldn't reach the server: %v", msg.err)
		m.link = linkUnreachable
		if len(m.backHeld) > 0 { // sent whenever it's back, it could be long after, and without the rest
			m.notice = "InOut was away too long, so what you typed for it was dropped"
		}
		m.backHeld, m.backOver = nil, nil
		return m.keepTrying()
	case linkOpenedMsg:
		m.linkOpened(msg)
	case toastGoneMsg:
		return m.toastGone(msg.seq)
	case openedGoneMsg:
		m.openedGone(msg.seq)
	case toastFadeMsg:
		return m.toastFade(msg.seq)
	case motionTickMsg:
		m.motionFrameCame()
	case edgeDueMsg:
		m.showEdge()
	case reduceMotionMsg:
		m.reduceRead, m.reduceMotion = true, msg.on
	case workingTickMsg:
		m.ticking = false
		return m.startTick()
	case spaceEscMsg:
		return m.spaceEsc(msg)
	case spaceOverMsg:
		m.spaceOverDone(msg)
	case awaitOverMsg:
		m.awaitOver(msg)
	case tabLateMsg:
		m.lateTicking = false // giveUpLate does the rest, after every message
	case harnessSlowMsg:
		m.slowTicking = false // drawing again is all it's for
	case typingOverMsg:
		m.typingTicking = false // syncPluginFloat does the rest, after every message
	case pauseOverMsg:
		m.pauseTicking = false // drawing again is all it's for
	case answerOverMsg:
		return m.answerOver(msg.seq)
	case stopOverMsg:
		m.stopOver()
	case searchFollowMsg:
		return m.searchFollow(msg)
	case popupMsg:
		if m.mode == modePrefix && msg.seq == m.prefixSeq {
			m.popupShown = true
			m.startEaseIn()
		}
	}
	return nil
}

// activeEvery is the most often the window tells the server A is active.
const activeEvery = 10 * time.Second

// active tells the server A is using this window, at most every
// activeEvery, so it never swaps itself while A is scrolling back or in
// copy mode, which the window handles without the server. A server that
// doesn't say it takes active messages (an older build) isn't sent them.
func (m *Model) active() {
	t, ok := m.srv.(interface{ TakesActive() bool })
	if !ok || !t.TakesActive() || m.link != linkUp {
		return
	}
	now := m.now()
	if !m.activeSent.IsZero() && now.Sub(m.activeSent) < activeEvery {
		return
	}
	m.activeSent = now
	m.send(protocol.Message{Type: protocol.TypeActive})
}

func (m *Model) send(msg protocol.Message) {
	if m.link != linkUp {
		return
	}
	m.sentTo(msg)
	m.tookInput(msg)
	if err := m.srv.Send(msg); err != nil {
		// The connection is going; Messages closing brings the reconnect.
		log.Printf("app: sending %s: %v", msg.Type, err)
		if (msg.Type == protocol.TypeKey || msg.Type == protocol.TypePaste) && m.listed(msg.Tab) && tabIndex(m.panelTabs, msg.Tab) < 0 {
			m.holdBack(msg) // for the next server
		}
	}
}

// tabArea is the main area's inside, within its border when it has one: what
// pop-ups and floats go over. The session's own share of it is sessionArea.
func (m *Model) tabArea() (w, h int) {
	return m.inFrame(m.shellLayout().Term)
}

// framed reports whether the terminal block has its border: not when it is
// too small to have anything inside one.
func (m *Model) framed() bool {
	t := m.shellLayout().Term
	return t.W >= 3 && t.H >= 3
}

// tabOrigin is where the tab's top left cell is in the window: the terminal
// block's top left, inside its border when it has one.
func (m *Model) tabOrigin() (x, y int) {
	t := m.shellLayout().Term
	if m.framed() {
		return t.X + 1, t.Y + 1
	}
	return t.X, t.Y
}

// syncShow tells the server what the window shows when it is not what the
// last show said: after a resize or zoom changed the tab area, or the float
// came or went.
func (m *Model) syncShow() {
	// A strip may ask for its rows before the destination screen arrives.
	// Showing the old tab here would send the server back to it.
	if f := m.openScope(); f != nil && f.leaving != "" && f.leaving != m.focused {
		return
	}
	if m.w == 0 || m.h == 0 {
		return
	}
	shown, focused := m.shown()
	if slices.Equal(shown, m.sentShown) && focused == m.sentFocused && m.stripIn() == m.sentStrip && slices.Equal(m.panesHidden(), m.sentHidden) {
		return
	}
	if len(shown) == 0 && len(m.sentShown) > 0 && m.sentShown[0].Tab == m.focused && m.sentNothingOver() {
		// The window has just gone to an empty project, or is about to. The
		// server knows, and a show now would undo a move of its own already
		// on the way. Nothing stays open when someone else opens a tab there.
		if !m.picked {
			m.leftTab = m.focused
			// The server has stopped showing the tab, so going back to it
			// is news, though nothing was sent meanwhile.
			m.sentShown, m.sentHidden, m.sentFocused, m.sentStrip = nil, nil, "", ""
		}
		return
	}
	// The program redraws at the new size, so a frozen or scrolled view is out
	// of date. One that only has other panes beside it now isn't.
	if focused != m.sentFocused || m.stripIn() != m.sentStrip || !slices.Equal(notPanes(shown), notPanes(m.sentShown)) {
		m.leaveCopy()
	}
	m.sendShow()
}

// sendShow tells the server what the window shows, unless the server is
// about to say which tab that is.
func (m *Model) sendShow() {
	if m.w == 0 || m.h == 0 || m.awaiting {
		return
	}
	m.sentShrink = m.shrink()
	m.sentShown, m.sentFocused = m.shown()
	m.sentHidden = m.panesHidden()
	m.sentStrip = m.stripIn()
	m.leftTab, m.toldTab = "", ""
	if len(m.sentShown) == 0 || m.sentShown[0].Tab == "" {
		m.leftTab = m.focused
	} else {
		m.toldTab = m.sentShown[0].Tab
	}
	if m.inputShow {
		m.forumAsked, m.tabLeft = "", true // A goes elsewhere
	}
	m.sentCovered, m.sentFrom, m.searchStayed = m.covered(), m.searchFrom(), false
	m.sentViewing, m.sentBehind = m.viewing(), m.behind
	m.showMoves()
	asked := 0
	if m.inputShow {
		m.moves++
		asked = m.moves
	}
	m.send(protocol.Message{Type: protocol.TypeShow, Shown: m.sentShown, Focused: m.sentFocused, Strip: m.sentStrip, Input: m.inputShow, Covered: m.sentCovered, Behind: m.sentBehind, SearchFrom: m.sentFrom, Viewing: m.sentViewing, HiddenPanes: m.sentHidden, Asked: asked})
	m.inputShow = false
}

// covered reports whether a page of the window's own, the settings or a
// side view, covers the tab. The server then doesn't count the tab as one A
// is looking at. A float's tab over a side view still is one.
func (m *Model) covered() bool {
	// A page hides the tab from under a float over it too, unless that float
	// shows a terminal, which is what A is looking at then.
	page := isPage(m.bottomFloat()) && (m.openTabFloat() == nil || m.termID() == "")
	return m.placeShowing() && !m.settingsPage.aside || page || m.openTabFloat() == nil && m.sideCovers()
}

// syncCovered tells the server when a page has come over the tab or gone, A
// has gone to another app or come back, or
// A has begun or stopped viewing a project from there, or when where esc in
// search goes back to has changed, with the same show otherwise.
func (m *Model) syncCovered() {
	from := (m.searching() != nil || m.searchStayed) && m.searchFrom() != m.sentFrom
	if m.w > 0 && m.h > 0 && m.focused != "" && (from || m.covered() != m.sentCovered || m.behind != m.sentBehind || m.viewing() != m.sentViewing) {
		m.sendShow()
	}
}

// shown is what the window shows and which has focus: the focused tab at
// the size its side view leaves it, and after it the open float's tab at the
// size inside its box, with focus, then the strip, and the other panes of the
// split it's in (otherPanes). Each is less the gutter with lineNumbers
// "always".
// The server takes the first as the window's own tab, so a float with no
// session open under it has an empty one before it. In an empty project the
// tab focus was left on is left out, with a float or without, until A or the
// server goes to a tab (leftTab): showing it would take the window to that
// tab's project. One the server hasn't been told of yet is where the window
// is going, such as the first tab of a new window, so that is named.
func (m *Model) shown() ([]protocol.ShownTab, string) {
	shown, focused := m.shownBase()
	if d, ok := m.dockShown(); ok && focused != "" {
		shown = append(shown, d)
	}
	if len(shown) == 0 || shown[0].Tab != m.focused {
		return shown, focused
	}
	for _, p := range m.otherPanes() {
		if p.Tab == focused {
			continue // the float shows it, at its own size
		}
		w, h := m.inFrame(p.Rect)
		shown = append(shown, protocol.ShownTab{Tab: p.Tab, Cols: w - m.shrinkFor(w, h), Rows: h, Hidden: shown[0].Hidden, Pane: true})
	}
	return shown, focused
}

func (m *Model) shownBase() ([]protocol.ShownTab, string) {
	over := ""
	if m.openTabFloat() != nil {
		over = m.termID()
	}
	base := m.focused
	told := m.leftBehind() || len(m.sentShown) > 0 && m.sentShown[0].Tab == base
	if !m.inputShow && !m.goingTo(base) && (told || over != "") && (m.nothingOpen() || m.goingEmpty()) {
		base = ""
	}
	var shown []protocol.ShownTab
	if base != "" {
		w, h := m.sessionAreaOf(base)
		shown = append(shown, protocol.ShownTab{Tab: base, Cols: w - m.shrinkFor(w, h), Rows: h})
	}
	if over == "" {
		return shown, base
	}
	if base == "" {
		shown = append(shown, protocol.ShownTab{})
	}
	shown[0].Hidden = base != "" && (isPage(m.bottomFloat()) || m.sideCovers())
	w, h := m.termArea()
	return append(shown, protocol.ShownTab{Tab: over, Cols: w - m.shrinkFor(w, h), Rows: h}), over
}

func (m *Model) setFocus(id string) {
	if id == m.focused {
		return
	}
	m.focused = id
	if p := m.overProg; p != nil && p.tab != id && slices.ContainsFunc(m.otherPanes(), func(o layout.Pane) bool { return o.Tab == p.tab }) {
		m.leaveProgram() // it stays on screen, with what the pointer lit
	}
	m.dockOut() // a strip belongs to the session it was entered from
	m.settled()
	m.movedUnder(id)     // without going back to the tab under them
	m.pluginListFollow() // its project may show other rows
	if m.openTabFloat() == nil {
		m.leaveCopy() // one that stays up keeps its own
		m.takePlace(id)
	}
	m.sendShow()
}

// fallTo puts the window on tab id because the one it was on has gone:
// nobody asked to move, so an open float stays up, with its keys, over the
// new tab. The caller tells the server, once any float that went with the
// old tab has closed.
func (m *Model) fallTo(id string) {
	if m.shell.float == nil {
		m.setFocus(id)
		return
	}
	if id == m.focused {
		return
	}
	m.focused, m.fellAway = id, ""
	m.dock.in = false // a strip belongs to the session it was entered from
	if m.projectOf(id) != m.project {
		m.fellAway = id
	}
	m.settled()
	m.pluginListFollow() // its project may show other rows
}

// showUnder tells the server what's under the open float after fallTo. The
// float's own tab is the same size as before, so copy mode and scrolling
// back in it go on, which syncShow would end.
func (m *Model) showUnder() {
	if m.openTabFloat() != nil {
		m.sendShow()
		return
	}
	m.syncShow()
}

// focusAsInput goes to tab id because A asked for it here (a key, a click,
// a palette pick): the show says so, even when the window was already on
// the tab, so the server counts this window as the one last used.
func (m *Model) focusAsInput(id string) {
	m.inputShow = true
	m.typedAway()
	m.settled()
	m.movedUnder(id) // over this very tab too, which setFocus leaves as it is
	m.setFocus(id)
	if m.inputShow {
		m.sendShow()
	}
}

// focusedIndex is the focused tab's place in m.tabs, or -1 when it isn't
// in them (none focused, or one of another project's).
func (m *Model) focusedIndex() int {
	return slices.IndexFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == m.focused })
}

// focusedTab is the focused tab and its place in m.tabs: what the screen and
// the chrome round it are about. It is the zero tab and -1 when there is
// none.
func (m *Model) focusedTab() (protocol.TabInfo, int) {
	i := m.focusedIndex()
	if i < 0 {
		return protocol.TabInfo{}, -1
	}
	return m.tabs[i], i
}

// topLevelHeading is what the top level is called where a project's name
// would be.
const topLevelHeading = "Top level"

// projectName is project's name, or "Top level" for "".
func (m *Model) projectName(project string) string {
	if project == "" {
		return topLevelHeading
	}
	for _, p := range m.projects {
		if p.ID == project {
			return projectLabel(m.projects, p)
		}
	}
	return project
}

// tabsOf is the tabs of project ("" the top level) out of all, in
// barorder.Tabs' order: the server's, with a project's forum, board and main
// agent leading.
func tabsOf(all []protocol.TabInfo, project string) []protocol.TabInfo {
	out, _ := barorder.Tabs(all, project)
	return out
}

// projectOf is tab id's project, "" for the top level or a tab the window
// doesn't know.
func (m *Model) projectOf(id string) string {
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
		return m.allTabs[i].ProjectID
	}
	return ""
}

// tabNumber is tab id's number in its own project's list, as column 2 shows
// it there (barorder.Number); 0 for a tab in no list.
func (m *Model) tabNumber(id string) int { return barorder.Number(m.allTabs, m.projects, id) }

// workingTickMsg comes each second while some tab's Claude is working, so
// the time it has been at it goes up.
type workingTickMsg struct{}

// anyWorking reports whether some tab's Claude is working, or a command in a
// shell that says for how long.
func (m *Model) anyWorking() bool {
	for _, tab := range m.allTabs {
		if tab.State == "working" || shellRunning(tab) {
			return true
		}
	}
	return false
}

// startTick starts the working tick when some tab is working, or waiting on
// A (column 1 says for how long), or a row is waiting to move (bays.go), and it
// isn't already running.
func (m *Model) startTick() tea.Cmd {
	if m.ticking || !m.anyWorking() && len(m.waitingOrder()) == 0 && !m.baysDue() {
		return nil
	}
	m.ticking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return workingTickMsg{} })
}
