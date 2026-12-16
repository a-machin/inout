// Package app is the InOut window: two columns of blocks, the open tab's
// terminal, the bottom bar and the key popup. It talks to the server over
// Server.
package app

import (
	"context"
	"log"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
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
	// Home is the user's home folder, shown as ~ in the tab bar.
	Home string
	// Notice is shown in the strip until the first key (a broken settings file).
	Notice string
	// Clipboard writes copied text to the clipboard; the system clipboard when nil.
	Clipboard func(string) error
	// NeedsYou is the tab waiting longest on A when the window connected
	// (from the server's welcome): the window opens on it.
	NeedsYou string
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
}

// reconnectFor is how long the app keeps trying to reach a server that went away.
const reconnectFor = 10 * time.Second

type mode int

const (
	modeTab           mode = iota // keys go to the focused tab
	modePrefix                    // the prefix was pressed
	modeTabBar                    // moving through the tab bar
	modeConfirm                   // a y/n question
	modeRename                    // typing a tab's new name
	modeCopy                      // copy mode: moving through the frozen view, selecting
	modeOffer                     // an offer's pop-up shows
	modeFound                     // the list of a tab's found files shows
	modePluginPopup               // a plugin's popup shows
	modeCommand                   // the box with a tab's whole command shows
	modePins                      // the focused tab's pins list shows
	modeTabHistory                // the list of recently closed tabs shows
	modePluginList                // a plugin's list shows
	modePluginInput               // a plugin's text field shows
	modeSettings                  // the settings page shows
	modeHome                      // the home page shows
	modeProjectPicker             // the project picker shows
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
	connect      func(context.Context) (Server, error)
	reconnectFor time.Duration
	link         linkState

	set settings.Settings
	// settingsFile is where the settings are read again from (Options.SettingsFile).
	settingsFile string
	keymap       keys.Keymap
	// plugins is what the last plugins message said; pluginKeys its keys in
	// install order, nil until the first message.
	plugins    protocol.PluginsInfo
	pluginKeys []keys.PluginKey
	nav        *keys.Nav
	theme      theme.Theme
	home       string

	w, h int
	// allTabs is every tab in a bar, every project's, in tree order (floats
	// and panels left out); tabs is the bar's: the tabs of the project the
	// window is in (project, "" the top level), the forum pinned first.
	// projects is every project, as the server last listed them.
	allTabs  []protocol.TabInfo
	tabs     []protocol.TabInfo
	barOwn   int // how many of tabs lead it as the Project section; 0 means none
	project  string
	projects []protocol.ProjectInfo
	// folded is the tabs folded in the bar, their tabs under them hidden;
	// foldKey is a z waiting for the a of za (vim).
	folded map[string]bool
	// col1Folded is the repo headings folded in column 1, by row id, and
	// archivedOpen whether its Archived heading is open.
	col1Folded   map[string]bool
	archivedOpen bool
	foldKey      bool
	focused      string // the tab: the float, when it shows, sits over it
	screens      map[string]*screen

	floats     []protocol.TabInfo // the floating terminals, by order
	floatSeq   int
	floatHeld  []protocol.Message // keys and pastes typed while the float is being made
	notesTyped []typedNotes       // what A typed in notes closed before their tab came
	spaceLast  string             // the floating space's tab that showed last
	spaceOver  Float              // the float the next plugin space to open goes over (RunCommandOver)
	overSeq    int                // the last command that set it
	leftTab    string             // the tab focus was left on with nothing open (see leftBehind)
	fellAway   string             // the tab in another project that the window fell to under a float (see nothingOpen)
	awaiting   bool               // the server is about to name the tab it moves the window to; no show until then (floatmove.go)
	awaitSeq   int                // the last such wait
	awaitTimed int                // the last one with a timer
	showMoved  bool               // the last show takes the window to project showTo, and no list has said so yet
	showTo     string             // see showMoved
	picked     bool               // the window asked for project pickedTo, and no list has said so yet
	pickedTo   string             // see picked
	toldTab    string             // the tab the last show named, "" once the window has asked for a project since
	pickedID   string             // the id of the message asking for it
	rejoinID   string             // the pickedID sent on connecting again
	askSeq     int                // numbers the messages asking for a project or a forum
	forumAsked string             // the id of the message asking for a forum or board, while the window waits to be there
	forumAt    time.Time          // when it was sent
	forumKind  string             // which of the two it is
	forumOf    string             // whose
	forumTaken bool               // the server has named another tab since: what A types is still for the forum
	rejoining  bool               // a new connection hasn't said which project the window is in
	heldBytes  int

	notesFloat   string               // what notesOnFloat last saw in the open float
	spaceClosing map[string]time.Time // the floating space's tabs being closed, since when

	harnessSeq int // numbers the harness messages

	mode       mode
	prefixSeq  int     // which prefix press a popup timer belongs to
	popupShown bool    // the key popup is up
	barSel     int     // the selected tab in tab bar mode
	barTop     int     // the first row the bar shows, an index into barEntries()
	barPick    barPick // a row selected in tab bar mode that isn't a tab
	confirm    *confirmation
	input      *Input // the rename field
	renaming   string // the tab being renamed
	back       mode   // where confirm and rename return to

	// browsing is set once A moves in or out of a project in the tab bar:
	// it shows browse's tabs ("" the top level) whatever the window's
	// project, so A can look round without leaving the tab. Only picking
	// a tab moves the window.
	browsing bool
	browse   string

	// walkInto is the project next or previous sent the window into from
	// the top level, until the server says it's there: presses before
	// then go round its tabs.
	walkInto string
	// walkTo is the project Back with the tab bar open has sent the
	// window to (walkGoing set) and the server hasn't yet said it's in:
	// the bar keeps showing it, with its highlight, until then.
	walkTo    string
	walkGoing bool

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
	newSeq      int
	notice      string

	scroll      scrollback // how far the focused tab is scrolled back
	copy        *copyMode  // copy mode, while it's on
	progPress   *progPress // a press a program got, until its release (progmouse.go)
	gutter      int        // the line number gutter's width
	sentShrink  int        // the columns the last show took off the tab for the gutter
	clipboard   func(string) error
	osc52       tea.Cmd  // a copy for the terminal to do, taken by the next Update
	reqSeq      int      // numbers history requests
	pendingCopy *copyJob // a copy waiting for history rows
	lastCopy    *copied  // the last mouse copy, to pin, until something else is copied
	find        *findJob // a search waiting for history rows

	palette      *palette               // the command palette, while its float is open
	help         *helpPage              // help, while its float is open
	panels       []protocol.PluginPanel // the panels the plugins add
	panelTabs    []protocol.TabInfo     // the tabs that are panels, left out of tabs
	redock       bool                   // after a reconnect: tell the server the panel float is open
	appStatePath string

	railChosen  bool                // the user chose the rail (for this window's life)
	zoomed      bool                // only the tab and the strip show
	sentShown   []protocol.ShownTab // what the last show said, so it is only sent again when it changes
	sentFocused string
	sentCovered bool // what the last show said of a page covering the tab

	now     func() time.Time // the clock, swapped by tests
	ticking bool             // the working tick is running

	activeSent time.Time // when an active message was last sent

	offers     []protocol.Message // offers for the focused tab waiting to show, oldest first
	offer      *offerPopup        // the offer pop-up, while it shows
	offerDone  map[string]bool    // offers picked here or in another window
	found      *foundList         // the found list, while it shows
	commandTab string             // the tab whose command the command box shows

	notesAsked bool                  // the history was asked for on this connection, so the bell counts what came before
	winH       int                   // the window's rows; h is the same now there's no top bar
	topbar     []protocol.Decoration // plugins' items in the top bar, as the last tabs message gave them

	notes          *notesOverlay                 // the notification list, while it shows
	pins           *pinList                      // the pins list, while it shows
	tabHist        *dropList                     // the tab history, while it shows
	plist          *pluginList                   // a plugin's list, while it shows
	listRows       map[string][]protocol.ListRow // each plugin list's rows, as the server last sent them
	listNotes      map[string]string             // each plugin list's note after its title
	picker         *projectPicker                // the project picker, while it shows
	settingsPage   *settingsPage                 // the settings page, while it shows
	homePage       *homePage                     // the home page, once it has shown
	closed         []protocol.ClosedTab          // the recently closed tabs, newest first, as the server last said
	notesAll       []protocol.Notification       // every entry this window knows, newest first
	reads          noteReads                     // what counts as read, saved per window
	everythingSeen int64                         // when Everything's list last stopped showing (unix ms), 0 for never

	pluginPops []protocol.Message // plugins' popups waiting for the window to be on their tab
	pluginPop  *pluginPopup       // a plugin's popup, while it shows
	plugInputs []*pluginInput     // plugins' inputs waiting for the window to be on their tab
	plugInput  *pluginInput       // a plugin's input, while it shows

	pluginFloats []protocol.Message // spaces and panels their plugins opened while A types, waiting (floatwait.go)
	pausedFor    Float              // the float they wait for A to stop typing in, nil for none

	lastTyped     lastTyped           // A's last key when it was typing (typing.go)
	typingTicking bool                // typingTick's message is on its way
	stoppedAt     time.Time           // when A's typing was stopped, or their last key since, zero when it isn't
	newFrom       map[string]cameFrom // the new tabs A asked for and hasn't pressed enter in, and where from
	closing       map[string]bool     // the tabs A has asked to have closed

	openOn   string // the tab to open on when the first tabs come, if it's there
	toast    *toast // what happened on another tab, shown for a moment
	toastSeq int    // the number of the last toast, so older timers do nothing
	toastNew bool   // a toast came with the last message, and needs its timer

	starting     bool   // no tabs have come yet (start.go)
	startHarness bool   // the window opens on the main harness, once it has a size
	startShell   string // or on this tab of the floating space

	readReduce    func() bool          // reads macOS Reduce motion
	reduceRead    bool                 // Reduce motion has been read
	reduceMotion  bool                 // and it is on
	motionTicking bool                 // a motion frame is on its way
	slide         *barSlide            // the tab bar sliding, while it does
	easeStart     time.Time            // when the pop-up that opened last started easing in
	flashes       map[string]time.Time // when each flashing tab became done

	drag      *barDrag // a tab being dragged in the bar, from its press until it is let go
	inputShow bool     // the next show follows A's own input here (a click)

	// shell is the columns' blocks and where focus is (block.go).
	shell shellState
}

// confirmation is a y/n question as it shows.
type confirmation struct {
	title, body       string
	yesLabel, noLabel string
	yes               func() tea.Cmd
	shown             time.Time // when it showed, for the dead time on its keys
}

// Messages the model sends itself.
type (
	serverMsg struct {
		gen int
		msg protocol.Message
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
	m := &Model{
		srv: srv, connect: o.Connect, reconnectFor: reconnectFor,
		theme: theme.Default(), home: o.Home, notice: o.Notice,
		screens: map[string]*screen{}, scroll: newScrollback(""), clipboard: clipboard,
		now: time.Now, offerDone: map[string]bool{}, openOn: o.NeedsYou,
		readReduce: o.ReduceMotion, appStatePath: o.AppState, reads: noteReads{Seen: time.Now().UnixMilli()},
		settingsFile: o.SettingsFile, starting: true, shell: newShellState(),
	}
	m.applySettings(o.Settings)
	m.OnSelect(m.notesOnSelect)
	m.OnSelect(m.toastOnSelect)
	saved := loadAppState(o.AppState)
	m.folded = map[string]bool{}
	for _, id := range saved.Folded {
		m.folded[id] = true
	}
	m.col1Folded, m.archivedOpen = map[string]bool{}, saved.ArchivedOpen
	for _, id := range saved.Col1Folded {
		m.col1Folded[id] = true
	}
	if saved.NotesSeen > 0 {
		m.reads.Seen = saved.NotesSeen
	}
	m.reads = noteReads{Seen: m.reads.Seen, Visited: saved.NotesVisited, Shown: saved.NotesShown}
	m.everythingSeen = saved.EverythingSeen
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
		m.selectionMoved()
		m.notesOnFloat()
		m.notesBack()
	}()
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.PasteMsg:
		m.active()
	}
	if click, ok := msg.(tea.MouseClickMsg); ok {
		m.clickEndsTyping(click)
	}
	was := m.keysNow()
	cmd := m.update(msg)
	if m.osc52 != nil {
		cmd, m.osc52 = tea.Batch(cmd, m.osc52), nil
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
	late := m.lateTick()
	m.syncOffer()
	m.syncPluginPopup()
	m.syncPluginInput()
	m.syncPluginFloat()
	typed := m.typingTick()
	if m.drag != nil && !m.dragKept() {
		m.drag = nil // a pop-up or question came up mid-press
	}
	m.columnMoved()
	m.syncCovered()
	m.syncBrowse()
	m.scrollBar()
	m.scrollPalette()
	m.syncGutter()
	return m, tea.Batch(cmd, late, typed, m.motionTick(), m.searchPause())
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		had := m.shellLayout().Columns()
		m.w, m.winH = msg.Width, msg.Height
		m.h = m.winH
		m.stopSlide() // the show below resizes the tab
		m.hideFloatIfTooSmall()
		m.hideHarnessIfTooSmall()
		// The program redraws at the new size, so a frozen or scrolled view is out of date.
		m.leaveCopy()
		m.sendShow()
		if had && !m.shellLayout().Columns() {
			m.Focus(BlockTerminal) // the columns went, and the one with focus doesn't slide out unasked
			if m.shell.back != BlockNone {
				m.shell.back = BlockTerminal // nor when the float open now closes
			}
		}
		m.refocus() // the Session block may have gone
		m.startOnHarness()
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.BlurMsg:
		// The release may never come.
		m.drag = nil
		m.shell.drag, m.shell.dragged = BlockNone, nil
		m.endProgPress()
	case tea.MouseWheelMsg:
		if m.mode == modeOffer || m.mode == modeFound || m.mode == modePluginPopup || m.mode == modeTabHistory || m.mode == modeProjectPicker || m.mode == modePluginList || m.mode == modePluginInput || m.mode == modeSettings || m.mode == modeCommand || m.mode == modePins || m.drag != nil {
			return nil
		}
		if m.notesWheel(msg) {
			return nil // the notification list scrolls, and nothing under it does
		}
		if m.overToast(msg.X, msg.Y) {
			return nil // the toast takes no wheel, and nothing under it does
		}
		if m.tabFloatWheel(msg) {
			return nil // a float's, or nowhere under it
		}
		if m.blockWheel(msg) {
			return nil // a column block scrolls; focus stays
		}
		m.wheel(msg)
	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
		if m.link != linkUp {
			m.progPressWhileDown(msg.(tea.MouseMsg))
			return nil
		}
		return m.mouse(msg.(tea.MouseMsg))
	case tea.PasteMsg:
		switch {
		case m.link != linkUp:
		case m.typingStopped():
		case m.mode == modeRename:
			m.input.Insert(msg.Content)
		case m.mode == modePluginInput:
			m.plugInput.input.Insert(msg.Content)
		case m.paletteUp():
			m.palette.input.Insert(msg.Content)
			m.palette.sel = m.paletteBest(m.paletteResults())
		case m.mode == modeCopy:
			if m.copy.search != nil {
				m.copy.search.Insert(msg.Content)
			}
		case m.helpUp():
			if m.help.search != nil {
				m.help.search.Insert(msg.Content)
			}
		case m.mode == modeSettings:
			m.settingsPaste(msg.Content) // into the text box, if one is up
		case m.mode == modeHome:
			m.homePaste(msg.Content) // into the name or search, if one is up
		case m.mode == modeOffer || m.mode == modeFound || m.mode == modePluginPopup || m.mode == modeTabHistory || m.mode == modeProjectPicker || m.mode == modePluginList || m.mode == modeCommand || m.mode == modePins:
			// A pop-up waits for a key: the paste goes nowhere.
		case m.mode == modeTabBar || m.mode == modeConfirm:
			// Nowhere to put it: drop it and go back to the tab.
			m.mode, m.confirm = modeTab, nil
		default: // the tab, or the prefix pending, which the paste cancels
			m.mode, m.popupShown = modeTab, false
			if m.floatPaste(msg.Content) {
				m.nowTyping("")
				break // the float's tab's, or nowhere under a float
			}
			if p, ok := m.blockAt(m.shell.focus).(Paster); ok && p.Paste(m, msg.Content) {
				break // the block's own text box's
			}
			if m.shell.float == nil && m.keepForTab(msg) {
				break
			}
			m.toLive()
			m.nowTyping("")
			if !m.nothingOpenTerm() { // nothing open: never another project's session
				m.toTerm(protocol.Message{Type: protocol.TypePaste, Text: msg.Content})
			}
		}
	case serverMsg:
		if msg.gen != m.gen {
			return nil
		}
		m.fromServer(msg.msg)
		m.serverMoved()
		cmds := []tea.Cmd{m.listen(), m.projectMade(), m.searchCame(msg.msg)}
		switch msg.msg.Type {
		case protocol.TypeNote:
			cmds = append(cmds, m.noteArrived(msg.msg))
		case protocol.TypeSettingsChanged:
			cmds = append(cmds, m.motionRead())
		case protocol.TypeTabs:
			m.shell.list.forumTabs(m)
			m.shell.list.pickersTabs(m)
			if m.homeShown() {
				cmds = append(cmds, m.homeFolders())
			}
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
		return m.reconnect()
	case reconnectedMsg:
		empty, in := m.nothingOpen(), m.project // in an empty project, "" the top level
		m.srv, m.link = msg.srv, linkUp
		m.activeSent = time.Time{}
		m.gen++
		m.newAsks, m.answered, m.notesAsked = nil, false, false
		m.newFrom, m.closing = nil, nil                // the new server knows nothing of them
		m.reopenAsked, m.shell.projects.made = "", nil // the old server's to answer
		m.shell.list.reconnected()
		if f := m.floatSpaceUp(); f != nil && f.shown == "" {
			f.set(m, f.back) // what it asked for isn't coming
		}
		m.takeDownFloats(func(f Float) bool { // what it waits for went with the old server
			tf, is := f.(TabFloat)
			return is && tf.Tab() == ""
		})
		if f := m.floatSpaceUp(); f != nil {
			f.asks, f.harness, f.wanted = nil, "", 0
		}
		if f := m.openPanelFloat(); f != nil {
			// A per-window panel's tab belonged to the old connection. The
			// float waits for the tab the new server names.
			f.tab = ""
		}
		m.dropHeld()
		m.leaveCopy()
		m.pendingCopy = nil
		m.offers = nil // the server offers them again
		m.pluginPops = nil
		m.pluginFloats, m.pausedFor = nil, nil // their plugins start afresh, and ask again
		m.forumAsked = ""
		m.plugInputs = nil // the server sends them again on the tab
		m.screens = map[string]*screen{}
		m.redock = m.openPanelFloat() != nil
		m.settled() // the new server was going nowhere
		m.showMoved, m.picked = false, false
		m.rejoining = true
		if empty {
			m.leftTab = m.focused // so the show names no tab: A isn't on it
		}
		m.sendShow()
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
	case linkOpenedMsg:
		m.linkOpened(msg)
	case homeFoldersMsg:
		m.homeFoldersCame(msg)
	case toastGoneMsg:
		return m.toastGone(msg.seq)
	case toastFadeMsg:
		return m.toastFade(msg.seq)
	case motionTickMsg:
		m.motionFrameCame()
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
	case typingOverMsg:
		m.typingTicking = false // syncPluginFloat does the rest, after every message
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
	if err := m.srv.Send(msg); err != nil {
		// The connection is going; Messages closing brings the reconnect.
		log.Printf("app: sending %s: %v", msg.Type, err)
	}
}

// tabArea is the focused tab's size in the window: the terminal block's
// inside, within its border when it has one.
func (m *Model) tabArea() (w, h int) {
	t := m.shellLayout().Term
	if m.framed() {
		return max(t.W-2, 1), max(t.H-2, 1)
	}
	return max(t.W, 1), max(t.H, 1)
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

// bodyRows is the terminal block's height inside its border: what the
// tab's program gets.
func (m *Model) bodyRows() int {
	_, h := m.tabArea()
	return h
}

// barWidth is the old tab bar's width: always 0, as the redesign has no
// tab bar (bartree.go and tabbar.go stay until 3J deletes them).
func (m *Model) barWidth() int { return 0 }

// fullBarWidth is the full tab bar's width: the tabBarWidth setting, kept
// between its least and most (so a model without it set gets the default).
func (m *Model) fullBarWidth() int {
	if m.set.TabBarWidth == 0 {
		return settings.DefaultTabBarWidth
	}
	return min(max(m.set.TabBarWidth, settings.MinTabBarWidth), settings.MaxTabBarWidth)
}

// railShown reports whether the bar is a rail.
func (m *Model) railShown() bool { return m.barWidth() == layout.RailCols }

// syncShow tells the server what the window shows when it is not what the
// last show said: after rail or zoom changed the tab area, or the float
// came or went.
func (m *Model) syncShow() {
	if m.w == 0 || m.h == 0 {
		return
	}
	shown, focused := m.shown()
	if slices.Equal(shown, m.sentShown) && focused == m.sentFocused {
		return
	}
	if len(shown) == 0 && len(m.sentShown) == 1 && m.sentShown[0].Tab == m.focused {
		// The window has just gone to an empty project, or is about to. The
		// server knows, and a show now would undo a move of its own already
		// on the way. Nothing stays open when someone else opens a tab there.
		if !m.picked {
			m.leftTab = m.focused
			// The server has stopped showing the tab, so going back to it
			// is news, though nothing was sent meanwhile.
			m.sentShown, m.sentFocused = nil, ""
		}
		return
	}
	// The program redraws at the new size, so a frozen or scrolled view is out of date.
	m.leaveCopy()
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
	m.leftTab, m.toldTab = "", ""
	if len(m.sentShown) == 0 || m.sentShown[0].Tab == "" {
		m.leftTab = m.focused
	} else {
		m.toldTab = m.sentShown[0].Tab
	}
	if m.inputShow {
		m.forumAsked, m.tabLeft = "", true // A goes elsewhere
	}
	m.sentCovered = m.covered()
	m.showMoves()
	m.send(protocol.Message{Type: protocol.TypeShow, Shown: m.sentShown, Focused: m.sentFocused, Input: m.inputShow, Covered: m.sentCovered})
	m.inputShow = false
}

// covered reports whether a page of the window's own covers the tab: the
// home page, or the settings page. The server then doesn't count the tab as
// one A is looking at.
func (m *Model) covered() bool { return m.homeShown() || m.mode == modeSettings }

// syncCovered tells the server when a page has come over the tab or gone,
// with the same show otherwise.
func (m *Model) syncCovered() {
	if m.w > 0 && m.h > 0 && m.focused != "" && m.covered() != m.sentCovered {
		m.sendShow()
	}
}

// shown is what the window shows and which has focus: the focused tab at
// the tab area's size, and after it the open float's tab at the size inside
// its box, with focus. Each is less the gutter with lineNumbers "always".
// The server takes the first as the window's own tab, so a float with no
// session open under it has an empty one before it. In an empty project the
// tab focus was left on is left out, with a float or without, until A or the
// server goes to a tab (leftTab): showing it would take the window to that
// tab's project. One the server hasn't been told of yet is where the window
// is going, such as the first tab of a new window, so that is named.
func (m *Model) shown() ([]protocol.ShownTab, string) {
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
		w, h := m.tabArea()
		shown = append(shown, protocol.ShownTab{Tab: base, Cols: w - m.shrinkFor(w, h), Rows: h})
	}
	if over == "" {
		return shown, base
	}
	if base == "" {
		shown = append(shown, protocol.ShownTab{})
	}
	w, h := m.termArea()
	return append(shown, protocol.ShownTab{Tab: over, Cols: w - m.shrinkFor(w, h), Rows: h}), over
}

func (m *Model) setFocus(id string) {
	if id == m.focused {
		return
	}
	m.focused = id
	m.settled()
	m.movedUnder(id)     // without going back to the tab under them
	m.pluginListFollow() // its project may show other rows
	if m.openTabFloat() == nil {
		m.leaveCopy() // one that stays up keeps its own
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

// focusedIndex is the focused tab's place in the bar, or -1 when it isn't
// in it (none, another project's harness open over it, or the bar
// browsing another project). The chrome round the screen uses focusedTab.
func (m *Model) focusedIndex() int {
	return slices.IndexFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == m.focused })
}

// focusedTab is the focused tab and its place among the window's
// project's tabs, whatever project the bar is browsing: what the screen
// and the chrome round it are about. It is the zero tab and -1 when there
// is none (none focused, or another project's harness open over it).
func (m *Model) focusedTab() (protocol.TabInfo, int) {
	own := m.tabs // the window's project's, unless the bar is browsing
	if m.browsing {
		own = barTabs(m.allTabs, m.project)
	}
	i := slices.IndexFunc(own, func(t protocol.TabInfo) bool { return t.ID == m.focused })
	if i < 0 {
		return protocol.TabInfo{}, -1
	}
	return own[i], i
}
