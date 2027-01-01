package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/claudeplugin"
	"github.com/AaronMachin/inout/internal/claudewire"
	inoutclient "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/desktop"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/work"
)

// Ways the server stops.
const (
	stopRestart  = iota // let go of every tab, leaving its program running
	stopShutdown        // close every tab
	stopUpdate          // as stopRestart, then start the newly installed build's server
)

// serverGCPercent is how much garbage the server lets build up before it
// collects, as a share of the memory in use. Go's own is 100. With 90 tabs'
// terminals at work, 50 took the peak from about 540 MB to 420 MB, for no more
// processor than could be measured.
const serverGCPercent = 50

// Run is the server: it listens on socket, brings back the saved tabs and
// serves app windows until a client asks it to restart or shut down, or ctx
// ends (a restart). A restart leaves every holder running for the next
// server; a shutdown closes every tab first.
func Run(ctx context.Context, socket string, s settings.Settings, version string) error {
	debug.SetGCPercent(serverGCPercent)
	return run(ctx, socket, s, version, withUpdater(newUpdater(version)))
}

// run is Run with options for the server, so a test can stand in for the
// updater.
func run(ctx context.Context, socket string, s settings.Settings, version string, opts ...func(*Server)) error {
	// One started from inside a session InOut reopened has that session's
	// mark, and every tab it starts would be told it was reopened too.
	os.Unsetenv("INOUT_RESTARTED")
	os.Unsetenv("INOUT_START_NOTE")
	os.Unsetenv("INOUT_START_NOTE_FOR")
	// Held until this server has let go of its tabs and saved them, so a
	// successor started by a restart reads what this one saved.
	unlock, err := lockServer(ctx, socket)
	if err != nil {
		return err
	}
	defer unlock()
	// Before restore, which may start a tab as one of them.
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		log.Printf("server: couldn't copy InOut's roles into %s: %v", paths.Roles(), err)
	}
	if err := claudeplugin.Install(claudeplugin.Dir()); err != nil {
		log.Printf("server: couldn't write InOut's Claude mod to %s: %v", claudeplugin.Dir(), err)
	}
	installSmallHolder()
	ws, records, err := loadState(time.Now())
	if err != nil {
		return err
	}
	ln, err := listen(socket)
	if err != nil {
		return err
	}
	log.Printf("server: version %s listening on %s", version, socket)
	if err := settingslog.Settle(paths.SettingChanges()); err != nil {
		log.Printf("server: the list of changes to settings: %v", err)
	}
	// The systemd scope is made before any holder starts, so holders (which
	// restore starts for saved tabs) are in it and outlive the terminal.
	notify, closeBus := desktopNotify()
	defer closeBus()
	tabs := NewTabs(s)
	// Every record is in pending before anything can restart or shut down
	// the server, so a save made then keeps them all.
	records = prepareStart(tabs, records)
	srv := newServer(tabs, version, append([]func(*Server){withNotify(notify), withSettingsFile(paths.Settings())}, opts...)...)
	srv.work = ws
	srv.away.load() // before a window can say hello
	srv.moments.load(srv.now())
	srv.moments.started = srv.now()
	srv.readDevLists()
	srv.watchersBack = time.Now().Add(watcherWait)
	// Once the projects are there: restore closes the shells of archived ones.
	restored := make(chan struct{})
	go func() {
		defer close(restored)
		tabs.restore(records)
		tabs.retryResumes(srv.reopened)
	}()
	go func() {
		<-restored // so a budget reached meanwhile finds its sessions
		if !tabs.isClosed() {
			srv.budgets.ready.Store(true)
			srv.checkBudgets()
			srv.startCarry()
			srv.untoldQuestions()
		}
	}()
	srv.spend.Log = paths.TokenUse()
	if err := spend.Trim(srv.spend.Log, time.Now()); err != nil {
		log.Printf("server: couldn't shorten the count of tokens: %v", err)
	}
	srv.loadPlugins()
	if exe := runningInout(); exe != "" {
		srv.repairClaudeWiring(claudewire.Repair, exe, os.Getenv)
	}
	srv.announceUpdate()
	srv.renameWeeklyAtStart()
	// After the upgrade and the built-in roles, and once every saved record
	// is in pending, so a harness being brought back isn't opened twice.
	// Away from the start: reading the role can mean asking claude.
	go func() {
		if harnessAtStart {
			srv.ensureHarness()
		}
		if standingAtStart {
			// Once every tab is back or found ended: a main agent whose
			// program ended meanwhile would count as there until then.
			<-restored
			if tabs.isClosed() {
				return // the server stopped first
			}
			srv.ensureStanding(tabs.cfg().StandingProjects)
		}
	}()
	// The tabs there now and those still to be brought back aren't new.
	srv.seedSeen()
	srv.restoreMissed()
	go srv.readEvents()
	// Finished projects quiet for a day archive themselves.
	if err := ws.StartClocks(srv.now()); err != nil {
		log.Printf("server: can't start the projects' activity clocks: %v", err)
	}
	srv.wg.Add(1)
	go srv.watchAway()
	srv.wg.Add(1)
	go srv.runAutoArchive()
	srv.wg.Add(1)
	go srv.runSleep()
	srv.wg.Add(1)
	go srv.runStages()
	srv.wg.Add(1)
	go srv.watchMemory()
	srv.wg.Add(1)
	go srv.watchMoments()
	go srv.watchForums()
	go srv.watchWaits()
	go srv.renewOldViews()
	go copyTabsDaily(srv.done)
	if srv.upd != nil {
		go srv.runUpdater()
	}
	srv.startReading()
	srv.startImprove() // before accept: it adds a call
	srv.wg.Add(1)
	go srv.accept(ln)
	streams := srv.listenForStreams(socket)

	how, why := stopRestart, ""
	select {
	case <-ctx.Done():
		why = context.Cause(ctx).Error() // which signal it was
	case how = <-srv.stopping:
		why = map[int]string{stopRestart: "a window or command asked it to restart",
			stopShutdown: "InOut is being quit", stopUpdate: "a new build was installed"}[how]
	}
	stopped := time.Now()
	log.Printf("server: stopping: %s", why)
	srv.stopTools()
	if how != stopShutdown {
		tabs.leaving()
	}
	ln.Close()
	if streams != nil {
		streams.Close()
	}
	// Every plugin is told to shut down, and has gone, before the tabs are
	// let go of: a new server starts them afresh.
	srv.host.Stop()
	srv.closeMains()
	srv.waits.stop()
	if how == stopShutdown {
		tabs.CloseAll()
	} else {
		srv.takeLastKeys()
		tabs.DetachAll()
	}
	<-restored
	log.Printf("server: let go of its tabs, %.1f s after it was told to stop", time.Since(stopped).Seconds())
	srv.close()
	if srv.upd != nil {
		// An update stopped part-way kills its build (go and all) before
		// this process goes, so nothing is left building in the clone.
		select {
		case <-srv.updaterDone:
		case <-time.After(10 * time.Second):
			log.Printf("server: the updater didn't stop within 10 s")
		}
	}
	if how == stopUpdate {
		// The lock goes first, so the successor needn't wait for it. A
		// window that reconnected and started one already wins: this one
		// is then refused by the lock and exits.
		unlock()
		if err := inoutclient.StartServer(srv.upd.dest); err != nil {
			log.Printf("server: starting the new build's server: %v", err)
		}
	}
	return nil
}

// harnessAtStart is whether a starting server opens the harness. Tests
// that aren't about the harness turn it off, so they see only their tabs.
var harnessAtStart = true

// standingAtStart is whether a starting server makes sure the standing
// projects exist, after the harness. Tests turn it off for the same reason.
var standingAtStart = true

// lockWait is how long a starting server waits for the lock: the time an
// old server may take to detach its tabs and save them.
var lockWait = 5 * time.Second

// lockServer takes the exclusive lock on a file next to socket, which a
// server holds for its whole life, so only one server runs. It waits up to
// lockWait for a server that is stopping or still starting, and gives up at
// once when the socket answers. The lock goes when
// the process does, however it ends.
func lockServer(ctx context.Context, socket string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(socket+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			noteState(f)
			return func() {
				// Closing it isn't enough: a program that froze as it was
				// starting has a copy, which would keep the lock.
				syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		// A server that is stopping has already closed its socket, so one
		// that answers is running for good: no point waiting for it.
		if answers(socket) || time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("another server is already running (%s is locked)", f.Name())
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// noteState writes the state folder in the lock file, so that a command in a tab
// can tell when it's set up for another InOut (client.StateNote). Without it
// only the socket's folder is checked.
func noteState(f *os.File) {
	dir, err := filepath.Abs(paths.StateDir())
	if err == nil {
		err = f.Truncate(0)
	}
	if err == nil {
		_, err = f.WriteAt([]byte(dir+"\n"), 0)
	}
	if err != nil {
		log.Printf("server: couldn't note the state folder in %s: %v", f.Name(), err)
	}
}

// listen listens on socket, first removing one that nothing answers on (left
// by a server that didn't stop cleanly).
func listen(socket string) (net.Listener, error) {
	if answers(socket) {
		return nil, fmt.Errorf("another server is already running on %s", socket)
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, err
	}
	return net.Listen("unix", socket)
}

// loadState is what the server starts from: the projects, and the saved
// tabs, upgraded the first time from groups to projects and with any shells
// that belonged to a tab made their float's (asFloatShells). The shells wait
// for the upgrade, as until then their owners' projects aren't known. Only a
// store that can't be read or moved aside, or a copy of the old build's files
// that can't be kept, stops the start: moving the old
// colours file or the upgrade failing is logged, and both are tried again
// next start.
func loadState(now time.Time) (*work.Store, []store.TabRecord, error) {
	copyTabsAtStart(now)
	// Before anything opens repos.json.
	if err := paths.MoveOldReposFile(); err != nil {
		log.Printf("server: couldn't move the old repo colours file to %s, so it's tried again next start: %v", paths.ReposFile(), err)
	}
	// Before anything saves over or moves the old build's files.
	first, err := keepOldState()
	if err != nil {
		return nil, nil, err
	}
	ws, err := loadProjects()
	if err != nil {
		return nil, nil, err
	}
	records, err := loadRecords()
	if err != nil {
		return nil, nil, err
	}
	if first {
		readOldPosts(ws)
		if err := os.MkdirAll(paths.StateDir(), 0o700); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(redesignMarker(), nil, 0o600); err != nil {
			return nil, nil, err
		}
	}
	upgraded, err := upgradeOnce(records, ws, now)
	if err != nil {
		log.Printf("server: couldn't make the tabs' groups into projects, so it's tried again next start: %v", err)
		return ws, records, nil
	}
	return ws, asFloatShells(upgraded), nil
}

// moveAside renames the file at path, which can't be read, to
// "<path>.unreadable", or to ".unreadable.2" and so on so that no earlier one
// is replaced.
func moveAside(path string) (string, error) {
	aside := path + ".unreadable"
	for n := 2; ; n++ {
		// Only a file is a copy to keep; renaming onto anything else fails
		// or replaces nothing of the user's.
		if fi, err := os.Lstat(aside); err != nil || !fi.Mode().IsRegular() {
			return aside, os.Rename(path, aside)
		}
		aside = fmt.Sprintf("%s.unreadable.%d", path, n)
	}
}

// loadProjects reads the projects store. One that can't be read is moved
// aside, as tabs.json is, and the server starts with no projects.
func loadProjects() (*work.Store, error) {
	path := paths.ProjectsFile()
	ws, err := work.Open(path)
	if err == nil {
		return ws, nil
	}
	aside, rerr := moveAside(path)
	if rerr != nil {
		return nil, fmt.Errorf("%v (and couldn't move it aside: %v)", err, rerr)
	}
	log.Printf("server: %s can't be read, so it was moved to %s and there are no projects: %v", path, aside, err)
	return work.Open(path)
}

// loadRecords reads tabs.json. One that can't be read is moved aside rather
// than saved over, so the tabs in it aren't lost for good.
func loadRecords() ([]store.TabRecord, error) {
	records, err := store.LoadTabs(paths.Tabs())
	if err == nil {
		// An older InOut let a flag of nothing but quotes through.
		for i := range records {
			if records[i].Placed == nil {
				records[i].Placed = placedBefore(records[i])
			}
			if c := records[i].Claude; c != nil && c.Look != "" && claude.FlagLine(c.Look) == "" {
				c.Look, c.LookFlagged = "", false
			}
			// One from before a visit left a flag up still counts as needing the user.
			if c := records[i].Claude; c != nil {
				c.FlagStuck("", "", time.Time{})
			}
			// InOut stopped before it knew whether a plugin had this one.
			if c := records[i].Claude; c != nil && c.Pending != "" {
				c.Ask(c.PendingAt)
			}
		}
		return records, nil
	}
	aside, rerr := moveAside(paths.Tabs())
	if rerr != nil {
		return nil, fmt.Errorf("reading %s: %v (and couldn't move it aside: %v)", paths.Tabs(), err, rerr)
	}
	log.Printf("server: %s can't be read, so it was moved to %s and no tabs were brought back: %v", paths.Tabs(), aside, err)
	return nil, nil
}

// Server is what Run serves clients with.
type Server struct {
	thisRun      string // which run of the server this is, for toolsAnswer
	shared       *sharedTools
	sessions     map[*client]bool // the ones that are a session's tools, not in clients; under mu
	toolsStopped atomic.Bool      // see stopTools
	toolKeys     sync.Map         // each session's connection by its key, for those whose tools are shared
	slowCall     time.Duration    // what a slow call is; tests shorten it
	acts         actsAsked
	restarts     agreedRestarts // who may restart it from a tab (windowfrom.go)
	tabs         *Tabs
	work         *work.Store // the projects
	build        string      // the build, told to clients in welcome
	settingsFile string      // read again on settings-changed
	// settingsRead is settings.json's time and size when it was last read, and
	// settingsDoubt what they were if it was then found broken or gone, both
	// under settingsMu (see checkSettings).
	settingsMu    sync.Mutex
	settingsRead  fileStamp
	settingsDoubt *fileStamp
	notTold       *client // the last window to save, which isn't told of its own save
	notToldAt     time.Time
	themed        themeState
	themeFilesMu  sync.Mutex // held through a themes call
	// computerLight asks the computer whether it's light, and computerFiles
	// are where it keeps that; tests have their own.
	computerLight func() (light, ok bool)
	computerFiles []string
	themeMu       sync.Mutex    // held while a program starts to follow the theme, and while those that do are told
	stopping      chan int      // a client asked to restart or shut down
	done          chan struct{} // closed when the server stops serving
	wg            sync.WaitGroup
	focus         focusState // which tab each window has focused

	mu      perflog.Mutex // guards the fields below; never held across a Term call
	clients map[*client]bool
	nextID  int
	order   []string             // tab ids by order, including removed tabs whose event is still to come
	floatOf map[string]string    // each float's owner, as the last event left them
	inputs  map[string]*tabInput // each tab's input goroutine
	byUse   []*client            // the windows, the one that last sent input (or said hello) last
	// lastInput is when a window last had a key, paste, wheel notch or
	// click; zero when none has since the server started.
	lastInput time.Time

	// moments is when it's a good moment to get up (goodmoment.go).
	moments goodMoments
	away    awayState // when a window was last used, kept over restarts (away.go); it has its own lock

	// clock is time.Now unless a test says otherwise; upd is the updater,
	// nil when this build doesn't update itself.
	clock func() time.Time
	upd   *updater
	// beforeArchive, when a test sets it, runs between autoArchive reading
	// a project and archiving it.
	beforeArchive func(id string)
	// beforeClean, when a test sets it, runs before the secrets are taken out
	// of each text kept with a list of points.
	beforeClean func()
	// updaterDone is closed when the updater goroutine returns; windowLeft is signalled when a window goes, so a swap
	// waiting for no windows needn't wait for its next look.
	updaterDone chan struct{}
	windowLeft  chan struct{}

	sides    sides    // the side view of each tab that has one
	stages   stages   // how far along each session is (stages.go)
	splits   splits   // the tabs that share the session panel
	lastTabs lastTabs // each project's last tab, still to be saved

	// history is what would have shown as a toast or note, for the
	// notification centre.
	history *history

	// clickable shows a notification that goes to its session when it's
	// clicked, and reports false when nothing here can (see clicked.go).
	clickable func(note) bool
	programs  *programWatch // how many each tab has (runaway.go)
	runs      tabRuns       // the terminal sessions their commands have (runs.go)
	// notify shows A a notification, with a sound unless it's ""; macNotify
	// unless a test says otherwise. tellDesktop is what calls it.
	notify   func(title, text, sound string)
	told     toldTabs
	quietBut focusMode // focusmode.go

	// calls are the ops a call may ask for, by name. Filled in by
	// newServer and never changed after, so read without a lock.
	calls map[string]callHandler
	// callsBy are the calls that go by which program made them too, by its pid,
	// 0 when it isn't known.
	callsBy map[string]func(caller string, pid int, args json.RawMessage) (any, error)

	// host runs the plugins; pluginMethods are what they may call, filled
	// in by newServer and never changed after.
	host *plugin.Host
	// spend is asked before anything of the server's own spends tokens.
	spend         *spend.Gate
	same          *samePlaces // which sessions have changed the same place
	pluginMethods map[string]plugin.Method
	// deliveries are the text plugins have left for each tab's Claude.
	deliveries   deliveries
	rulesMu      sync.Mutex
	rules        map[string]rulesTold                  // by tab id (see rulesFor)
	watchers     watchers                              // the Claude sessions waiting to be sent visible deliveries (watch.go)
	watchersBack time.Time                             // until then hooks leave visible deliveries to the watchers (see handOver)
	mayStream    func(conn net.Conn, tab string) error // stands in for streamsTo's check in tests
	focusSent    map[*client]string                    // the bar tab each window was last said to be on; under mu
	ranPlugins   map[string]bool                       // the plugins last seen running (startedShown); under mu
	floatClaudes map[string]string                     // each float's Claude as its owner's record shows it (claudeKey); under mu

	// plugMu guards what plugins have pushed: decorations by tab, plugin
	// and slot, the popups waiting by id and by tab, the lists' rows by
	// list, and plugins' inputs waiting by id. Never held across a call to a
	// plugin or a Term.
	plugMu      sync.Mutex
	decorations map[string]map[string]map[string]protocol.Decoration
	attention   map[string]map[string]pluginCall // by tab, then plugin id
	decides     *protocol.Decides                // what the Decisions plugin last said, nil while it hasn't
	decidesWas  *protocol.Decides                // the same, kept while the plugin is off
	stepsGone   map[string]int                   // the step each closed tab had of its own
	stepsFile   sync.Mutex                       // held while they're saved
	stuckAgain  stuckAgain
	callTimes   callTimes
	popups      map[string]*popup
	popupOn     map[string]string
	typingSeq   uint64 // the last typing popup's place in the order they were asked
	lists       map[string]*listRows
	typedInto   map[string][]string // by plugin id, what the user typed in its boxes (see lastTyped)
	plugInputs  map[string]*pluginInput

	// notices is each plugin's allowance of notifications, under noticeMu.
	noticeMu sync.Mutex
	notices  map[string]*noticeBucket

	// tabsMu is held while a tabs message is made and queued, so a list
	// made earlier never replaces a newer one still waiting, and while a side
	// view is read and queued (see sendSideTo); pluginsMu the same for a
	// plugins message.
	tabsMu    perflog.Mutex
	pluginsMu sync.Mutex

	// docked is each window's open plugin panels, as it last said (by panel id),
	// and closingPanels the panel tabs the server is closing itself; both
	// under mu. panelMu is held while a panel's tab is found or started, so
	// there is never a second.
	docked        map[*client]map[string]panelState
	closingPanels map[string]bool
	panelMu       sync.Mutex
	// pluginsLoaded is set once plugins.json has been read: before that
	// the catalogue is empty, which says nothing about a panel's plugin.
	pluginsLoaded atomic.Bool
	// catalogueLoaded is set once the host has built its first catalogue
	// (its first Changed), so a space tab is only taken for stray against
	// a catalogue that has been read.
	catalogueLoaded atomic.Bool

	// laterToast is closed once the last toast given to toastWhenSeen has
	// gone (or nil when there was none), so the next waits for it; under
	// laterMu.
	laterMu    sync.Mutex
	laterToast chan struct{}

	// forums is each project's forum, opened when first used, under forumMu.
	forumMu sync.Mutex
	forums  map[string]*projectForum
	// factsMu guards forumState, each project's latest forum post and post
	// count as last read, so a tabs message needs no I/O to say them.
	factsMu    sync.Mutex
	forumState map[string]forumState
	// projectSet is each project's own settings as last read, under
	// projectSetMu, which is held while the windows are told.
	projectSetMu sync.Mutex
	decidesMu    sync.Mutex // held as windows are sent decides
	// projectRecordMu is held from reading a project's name or repo to its
	// change being in the list of changes. It's taken before projectSetMu.
	projectRecordMu sync.Mutex
	projectSet      map[string]projectSet
	// boardMu guards boards, each project's board, opened when first used.
	// boardState (under factsMu) is each project's card counts as last read.
	commands savedCommands // each project's saved commands (commands.go)
	boardMu  sync.Mutex
	boards   map[string]*board.Board
	// boardRepo (under factsMu too) is the repo each project was last seen in.
	boardState map[string]boardState
	boardRepo  map[string]string
	// held is the cards waiting for each project's main agent to stop,
	// under heldMu. They're kept in a file over a restart (saveHeld).
	heldMu sync.Mutex
	held   map[string]*heldCards
	// forumTabMu is held while a project's forum tab is found and opened,
	// so there is never a second (see ensureForumTab). forumTabFailed is
	// the projects whose forum tab the server couldn't open for its own
	// reasons, to try again on their next post; under forumTabMu.
	forumTabMu     sync.Mutex
	forumTabFailed map[string]bool
	// forumGoTo is the post each project's forum tab is to open, under
	// forumTabMu too.
	forumGoTo map[string]forumGoTo
	// boardTabMu is the same for a repo's board tab (see ensureBoardTab).
	boardTabMu sync.Mutex
	// boardNotesMu guards boardNotes, nil until first read (changeBoardNotes).
	boardNotesMu sync.Mutex
	boardNotes   *boardNotes
	// wakeState is what is known of each tab for waking it (see
	// wakeFactsOf), under wakeMu.
	wakeMu    sync.Mutex
	wakeState map[string]wakeFacts

	stopSaid stopSaid // how the plugins' Stop hooks took a reply that asks something
	// waits is what sessions wait for (waits.go).
	waits waitList
	dev   devList
	// saidStopped is when each tab was last given a prompt as sayStopped
	// posted about it, under wakeMu.
	saidStopped map[string]time.Time
	// signOut and limit are Claude's sign-in having failed and a usage limit
	// (see stopsall.go).
	signOut, limit stopsAll
	// finish is the sessions asked to finish up and stop (see finishup.go).
	finish finishing
	goes   goesList
	// finishLeft is the files being written of where those got to.
	finishLeft sync.WaitGroup
	// usage is how much of the week is gone (see usage.go).
	usage usageKept
	// budgets is what each project may use of the week (see budget.go).
	budgets budgets
	// carry is when stopped sessions carry on (see carryat.go).
	carry carrying
	// timerChecks is what setsTimers found, by transcript, under wakeMu.
	timerChecks map[string]timerCheck
	// looking is held by whoever is finding out what is left to do in
	// sessions (finished.go). It guards lookedAt, what was found by tab,
	// didFiles, how far each tab's conversations have been read, and
	// decisionFiles, what the decisions plugin's files say.
	looking       chan struct{}
	lookedAt      map[string]looked
	didFiles      map[string]map[string]*didFile
	decisionFiles map[string]decisionFile
	// lastSeen is each tab's project and Claude state as noteActivity
	// last saw them, under seenMu.
	seenMu   sync.Mutex
	lastSeen map[string]tabSeen
	// closing is the tabs being closed with their archived project,
	// until their removal is noted; under closingMu.
	closingMu sync.Mutex
	// holds is the tabs that close once their session has answered its closing
	// questions, and holdMost how long that may take, 0 for closingHoldMost;
	// under holdMu.
	holdMu   sync.Mutex
	holds    map[string]*closingHold
	holdMost time.Duration
	closing  map[string]closingTab
	// mainMu is held by project-grow, project-create carrying on in a
	// project, project-close, move-tab and ensureMain (which also opens a
	// session while holding it) from checking who is a project's main
	// agent until they have changed it, so two calls at once can't both
	// act on what the first changes. Never held with another server lock,
	// but for closingMu and heldMu, which project-close takes inside it,
	// s.mu, which sending the windows the tabs takes, and
	// forumTabMu, which project-grow, project-create and startMain take
	// inside it to open the forum tab (never the other way round).
	mainMu   sync.Mutex
	createMu sync.Mutex // held by project-create, before mainMu
	// askMu guards asks, the questions of InOut's own waiting for A (ask.go).
	askMu sync.Mutex
	asks  map[string]*asked
	// yesTo is each op a session is making with the user's yes to it, and
	// yesTurns what keeps a session to one call at a time (see runFor).
	yesTo, yesTurns sync.Map
	// rowsBusy is the dev servers something is being done to from their rows.
	rowsBusy sync.Map
	// homeMu is held while a project is found or made and becomes a repo's
	// home, so a repo never gets two. mainMu may be taken after it.
	homeMu sync.Mutex
	// harnessOpen is held while the harness tab is found and opened or
	// started fresh, so there is never a second and never two fresh
	// starts at once. harnessMu guards harnessStarted and harnessShown
	// (see harnessIdleSince) and is never held across anything slow.
	harnessOpen    sync.Mutex
	harnessMu      sync.Mutex
	harnessStarted time.Time
	harnessShown   time.Time
	// trees is each project's bar tabs in tree order as the last event
	// left them (keeping tabs whose removal is still to be handled, as
	// order does), under mu: a window whose tab goes moves to the next one
	// in its project.
	trees map[string][]string
	// labels is each role's label, read again when its file changes,
	// under labelMu.
	labelMu sync.Mutex
	labels  map[string]roleLabel

	// drafts is the server's presses of ctrl+g, by tab (see draft.go).
	draftMu sync.Mutex
	drafts  map[string]*draftSwap

	toRead sync.Mutex // held while windows are told of a command to read (toread.go)

	finds finds // what was said in every session (see find.go)
}

// callHandler does one op for the tab caller (the calling tab's
// INOUT_TAB_ID, empty from outside a tab). What it returns is sent back
// as JSON.
type callHandler func(caller string, args json.RawMessage) (any, error)

// inputQueue is how many things may wait for one tab's input goroutine.
// More than that and the tab isn't taking them: the newest is dropped.
const inputQueue = 256

// tabInput runs what is sent to one tab (keys, pastes, wheel notches,
// resizes, history reads) in order, in its own goroutine, so a tab that
// stops taking input holds up only itself: never a window's reader, and
// never another tab.
type tabInput struct {
	id   string
	ops  chan func(*tabInput)
	stop chan struct{} // closed when the tab goes
	came int64         // userCame, under Server.mu

	// Only the goroutine touches these.
	term       *term.Term // the Term the size is for
	cols, rows int        // 0×0 for a Term not yet sized: Attach sizes only the emulator, not the pty
	quiet      time.Time  // keys and pastes from before this are dropped (typeAtPrompt)
	saidQuiet  bool       // the user has been told so
}

// waitFrom drops keys and pastes from before readWait after at. It never ends a
// wait sooner: a key that was held up may be older than the wait it's in.
func (in *tabInput) waitFrom(at time.Time) {
	if until := at.Add(readWait); until.After(in.quiet) {
		in.quiet = until
	}
}

// newServer makes the server for tabs. build is the server's build, told to
// clients in welcome and to plugins in initialize.
// A withNotify option replaces macNotify.
func newServer(tabs *Tabs, build string, opts ...func(*Server)) *Server {
	tabs.programs.noteServer()
	s := &Server{
		thisRun:        strconv.FormatInt(time.Now().UnixNano(), 36),
		shared:         newSharedTools(func() bool { return tabs.cfg().ShareTools }),
		sessions:       map[*client]bool{},
		tabs:           tabs,
		build:          build,
		stopping:       make(chan int, 1),
		clock:          time.Now,
		windowLeft:     make(chan struct{}, 1),
		looking:        make(chan struct{}, 1),
		lookedAt:       map[string]looked{},
		didFiles:       map[string]map[string]*didFile{},
		updaterDone:    make(chan struct{}),
		done:           make(chan struct{}),
		clients:        map[*client]bool{},
		inputs:         map[string]*tabInput{},
		rules:          map[string]rulesTold{},
		calls:          map[string]callHandler{},
		callsBy:        map[string]func(string, int, json.RawMessage) (any, error){},
		slowCall:       slowCall,
		notify:         macNotify,
		clickable:      macClickable,
		programs:       newProgramWatch(),
		signOut:        stopsAll{kind: protocol.NotifySignedOut, stopped: signedOut, began: time.Now()},
		limit:          stopsAll{kind: protocol.NotifyLimit, stopped: atLimit, began: time.Now()},
		history:        newHistory(paths.Notifications()),
		pluginMethods:  map[string]plugin.Method{},
		focusSent:      map[*client]string{},
		floatClaudes:   map[string]string{},
		decorations:    map[string]map[string]map[string]protocol.Decoration{},
		attention:      map[string]map[string]pluginCall{},
		callTimes:      loadCallTimes(),
		popups:         map[string]*popup{},
		popupOn:        map[string]string{},
		lists:          map[string]*listRows{},
		plugInputs:     map[string]*pluginInput{},
		notices:        map[string]*noticeBucket{},
		docked:         map[*client]map[string]panelState{},
		closingPanels:  map[string]bool{},
		spend:          spend.New(spend.Level(tabs.cfg().TokenUse)),
		forums:         map[string]*projectForum{},
		forumState:     map[string]forumState{},
		projectSet:     map[string]projectSet{},
		boards:         map[string]*board.Board{},
		held:           map[string]*heldCards{},
		boardState:     map[string]boardState{},
		forumTabFailed: map[string]bool{},
		forumGoTo:      map[string]forumGoTo{},
		closing:        map[string]closingTab{},
		wakeState:      map[string]wakeFacts{},
		trees:          map[string][]string{},
		labels:         map[string]roleLabel{},
		drafts:         map[string]*draftSwap{},
		computerLight:  desktop.Light,
		computerFiles:  desktop.LightFiles(),
	}
	for _, opt := range opts {
		opt(s)
	}
	// What's still to be brought back is listed from the start.
	s.trees = barTrees(tabs.Listed())
	for _, tab := range tabs.Listed() {
		if tab.Record.InBar() {
			s.order = append(s.order, tab.Record.ID)
		}
	}
	// The host is made first, so nothing a tab tells the server finds it nil.
	// The host is given the settings again on settings-changed; plugin-reload
	// works out what InOut holds again when it needs to.
	set := tabs.cfg()
	s.startTheme(set.Theme)
	s.host = plugin.NewHost(plugin.Options{
		Version:  build,
		Settings: set,
		Reserved: plugin.ReservedFor(set),
		Methods:  s.pluginMethods,
		Theme:    theme.Names(theme.Current()),
		Env:      os.Environ(),
		Logf:     func(format string, args ...any) { log.Printf("server: "+format, args...) },
		Changed:  s.pluginsChanged,
		Say:      s.say,
		Gone:     s.pluginGone,
	})
	s.same = newSamePlaces(s)
	// The windows show whether sessions are told, so they hear of a change.
	s.spend.Changed(func(spend.Level) {
		if s.begin() {
			go func() {
				defer s.wg.Done()
				s.resendTabs()
			}()
		}
	})
	tabs.listen(func(id string, news claudeNews, rec store.TabRecord) { s.claudeNews(id, news, rec) })
	tabs.hooked(s.claudeEvents)
	tabs.onSaid(s.saidMoved)
	tabs.onClosedTabs(s.closedTabsChanged)
	tabs.onHarness(s.ensureHarness)
	tabs.onBranches(func(id string) string { return s.away.branches()[id].Name }, s.spend)
	tabs.onProjects(s.projectOpen)
	tabs.onReopening(s.carryMarks)
	tabs.onArchived(s.projectArchived)
	tabs.holdInput = s.holdInput
	tabs.shellRan = s.commandRan
	tabs.onProjectClosed(s.projectClosed)
	tabs.onRestoreNews(s.toastWhenSeen)
	tabs.onEnded(func(id string) {
		s.sideTabEnded(id)
		s.splitTabEnded(id)
	})
	s.loadSides() // once it hears of tabs ending, so one ending meanwhile leaves nothing
	s.loadSplits()
	s.loadFinish()
	s.loadGoes()
	s.loadUsage()
	s.loadCarry()
	s.registerClaudeCalls()
	s.registerReport()
	s.registerTests()
	s.registerGoes()
	s.registerCommands()
	s.registerWaits()
	s.registerInChat()
	s.waits.load()
	s.registerDev()
	s.loadDev()
	s.loadHeld()
	s.registerSideCalls()
	s.registerDraft()
	s.registerTabCalls()
	s.registerClosedCalls()
	s.registerFindCalls()
	s.callsBy["act"] = s.act
	s.registerAlwaysAsked()
	s.calls["themes"] = s.themesCall
	s.calls["usage"] = s.usageGiven
	s.registerNotesCalls()
	s.registerMCPCalls()
	s.registerBoardCalls()
	s.registerPinCalls()
	s.registerSessionNotesCalls()
	s.registerLooseEndsCalls()
	s.registerTourCalls()
	s.registerHintCalls()
	s.registerHarnessCalls()
	s.registerRepoCalls()
	s.registerPluginMethods()
	s.registerPluginCalls()
	s.dropOldCallsLater()
	s.tellNoted()
	s.spend.Changed(func(spend.Level) { s.lookAtHeldAgain() })
	return s
}

// newTabArgs is what inout tab new sends with the new-tab op.
type newTabArgs struct {
	Kind   string   `json:"kind"`
	Cwd    string   `json:"cwd"`
	Prompt string   `json:"prompt"`
	Argv   []string `json:"argv"`
	Name   string   `json:"name"`
	Group  string   `json:"group"`
	Under  bool     `json:"under"`
	Agent  string   `json:"agent"` // with kind "agent" or "claude"; "" is the default for that kind
	Model  string   `json:"model"`
}

// newTabChoice is the agent for the tab a asks for from tab caller. It's nil
// for a shell, a command, and a plain Claude, which it fails for when that
// can't start.
func (s *Server) newTabChoice(caller string, a newTabArgs) (*agent.Choice, error) {
	pick := agent.Pick{Agent: a.Agent, Model: a.Model}
	asked := a.Agent != "" || a.Model != ""
	switch {
	case a.Kind == "claude" && !asked:
		return nil, s.tabs.plainClaude()
	case a.Kind != agentKind && !asked:
		return nil, nil
	case a.Kind == "claude" && a.Agent == "":
		pick.Agent = agent.Default
	case a.Kind != "" && a.Kind != agentKind && a.Kind != "claude":
		return nil, fmt.Errorf("a %s tab doesn't run an agent, so it can't be given an agent or a model", a.Kind)
	}
	if a.Agent == "" && a.Kind == "" {
		return nil, errors.New("give an agent with the model, or kind agent for the default one")
	}
	project := ""
	if t := s.tabs.Get(s.lookTab(caller)); t != nil {
		project = t.Record.ProjectID
	}
	c, err := s.chooseForAgent(pick, roles.Role{}, project)
	if err != nil {
		return nil, err
	}
	if a.Kind == "claude" && !isClaude(c.Agent) {
		return nil, fmt.Errorf("a claude tab can't run %s: leave out the kind", setupfile.Said(c.Agent.Name()))
	}
	return &c, nil
}

// registerTabCalls adds the ops that open tabs and move windows to them.
func (s *Server) registerTabCalls() {
	s.callsBy["new-tab"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		var a newTabArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if caller == "" {
			return nil, errors.New("a new tab has to come from an InOut tab")
		}
		if err := s.noDevCopyOpened(caller, pid, a.Argv, a.Cwd); err != nil {
			return nil, err
		}
		choice, err := s.newTabChoice(caller, a)
		if err != nil {
			return nil, err
		}
		own := false // typed in the user's own shell
		if hidden := argvHides(a.Argv); hidden != nil || hides(a.Prompt) {
			if own = s.usersOwn(pid, caller, nil); !own && hidden != nil {
				return nil, hidden
			}
		}
		tab, err := s.tabs.Open(caller, Opening{Kind: a.Kind, Cwd: a.Cwd, Name: a.Name, Prompt: a.Prompt,
			Own:  own,
			Argv: a.Argv, Group: a.Group, Under: a.Under, Choice: choice, PlacedBy: s.whoseDoing(caller, pid)})
		if err != nil {
			return nil, err
		}
		return answerOpened(tab, a.Prompt, "", a.Model), nil
	}
	s.calls["notification-clicked"] = s.notificationClicked
	s.callsBy["goto"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		var a struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if s.tabs.Get(a.ID) == nil {
			return nil, fmt.Errorf("no tab has the id %s", a.ID)
		}
		// In a page of a plugin's it's the user's own key that asks.
		from, _ := s.tabs.listedRecord(caller)
		if page := from.PluginsOwn() && !holdsAgent(from); !page && s.whoseDoing(caller, pid) != "" {
			offered, err := s.mayGo(caller, a.ID)
			if err != nil {
				return nil, err
			}
			if offered {
				return actOffered, nil
			}
			if s.tabs.Get(a.ID) == nil { // it may have closed in that time
				return nil, fmt.Errorf("no tab has the id %s", a.ID)
			}
		}
		w := s.lastUsed()
		if err := s.goTo(a.ID); err != nil {
			return nil, err
		}
		// A asked for it in a tab of a float, which would stay over where it went.
		if r, ok := s.tabs.listedRecord(caller); ok && r.SpaceTab() && w != nil {
			w.send(protocol.Message{Type: protocol.TypeSpaceHide, Tab: caller, Focused: s.lookTab(a.ID)})
		}
		return "ok", nil
	}
}

// goTo takes the window A last used to tab id (inout goto, a plugin's
// tab/goto), or has it show id in its float when that's a float's own shell.
func (s *Server) goTo(id string) error { return s.goToFor(id, "") }

// goToFor is goTo for something A did in a window that waits for its tab, ask
// being what the plugin was given with it (see askFor): that window goes there,
// whichever was used last, and hears which tab came of it. id "" is none, which
// the window puts in its own words.
func (s *Server) goToFor(id, ask string) error {
	w, picked := s.pickedIn(ask)
	if w == nil {
		w = s.lastUsed()
	}
	if w == nil {
		return errors.New("no InOut window is open")
	}
	if id == "" {
		if picked != "" {
			w.fail(picked, "")
		}
		return nil
	}
	if r, ok := s.tabs.listedRecord(id); ok && r.FloatShell {
		w.showShell(r)
		return nil
	} else if ok && r.SpaceTab() {
		return fmt.Errorf("%s is a tab of a float: the user opens it with its own key", r.Name)
	}
	// A window shows a float over its tab, so it goes to the tab.
	id = s.lookTab(id)
	// The window learns of a tab opened a moment ago before it goes there.
	s.sendTabsTo([]*client{w})
	w.answerNew(picked, id)
	if w.under(id) {
		// The window has no move to follow, and which float is up is its to say.
		w.send(protocol.Message{Type: protocol.TypeUncover, Tab: id})
		return nil
	}
	w.goTo(id)
	return nil
}

// pickedIn is the window a plugin's ask came from, and its own id for it:
// nil and "" when that window has gone.
func (s *Server) pickedIn(ask string) (*client, string) {
	s.mu.Lock()
	byUse := slices.Clone(s.byUse)
	s.mu.Unlock()
	for _, c := range byUse {
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if id, ok := strings.CutPrefix(ask, c.name+"/"); ok && !closed {
			return c, id
		}
	}
	return nil, ""
}

// used marks window c as the one that last sent input, and notes the time
// for the updater, which swaps the server only once A has stopped typing.
func (s *Server) used(c *client) {
	if c.may() != mayAll {
		return // it only shows things
	}
	s.mu.Lock()
	s.byUse = append(slices.DeleteFunc(s.byUse, func(w *client) bool { return w == c }), c)
	s.lastInput = s.clock()
	s.mu.Unlock()
}

// usedByHand is a key, a click or a paste in window c. Only that ends a time
// away: a window also asks for things by itself, such as the main harness it
// opens on.
func (s *Server) usedByHand(c *client) {
	if c.may() != mayAll {
		return
	}
	s.used(c)
	if s.away.used(s.now().Unix()) {
		s.cameBack()
	}
}

// greeted puts window c, which has just said hello, last in the order of
// use. Saying hello isn't input: a window reconnecting after a swap doesn't
// hold up the next one.
func (s *Server) greeted(c *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byUse = append(slices.DeleteFunc(s.byUse, func(w *client) bool { return w == c }), c)
}

// lastUsed is the open window that last sent input (or, if none has, last
// said hello), or nil when no window is open. One that only shows things isn't
// somewhere to put what the user has to answer.
func (s *Server) lastUsed() *client {
	s.mu.Lock()
	byUse := slices.Clone(s.byUse)
	s.mu.Unlock()
	for i := len(byUse) - 1; i >= 0; i-- {
		c := byUse[i]
		c.mu.Lock()
		live := c.greeted && !c.closed && c.mayDo == mayAll
		c.mu.Unlock()
		if live {
			return c
		}
	}
	return nil
}

// slowCall is how long a call may take before it is logged. One still running
// after five times that is logged too, as it may never return.
const slowCall = 2 * time.Second

// call does what a call message asks and makes its reply.
func (s *Server) call(m protocol.Message) protocol.Message {
	reply := protocol.Message{Type: protocol.TypeReply, ID: m.ID}
	out, err := s.run(m)
	if err != nil {
		reply.Error = err.Error()
		return reply
	}
	if out != nil {
		b, err := json.Marshal(out)
		if err != nil {
			reply.Error = fmt.Sprintf("the answer to %s couldn't be sent: %v", m.Op, err)
			return reply
		}
		reply.Data = b
	}
	return reply
}

// run does what call m asks, and gives its answer.
func (s *Server) run(m protocol.Message) (any, error) {
	h, ok := s.calls[m.Op]
	if by := s.callsBy[m.Op]; by != nil {
		h, ok = func(caller string, args json.RawMessage) (any, error) { return by(caller, m.PID, args) }, true
	}
	if !ok {
		return nil, fmt.Errorf("the server doesn't know the call %q", m.Op)
	}
	began := time.Now()
	// A plugin's tool may take its time, and has a limit of its own.
	timed := m.Op != "plugin-tool"
	running := time.AfterFunc(5*s.slowCall, func() {
		if timed {
			log.Printf("server: the call %s is still running after %v", m.Op, time.Since(began).Round(time.Millisecond))
		}
	})
	from := perflog.Begin()
	out, err := h(m.Caller, m.Args)
	if timed {
		perflog.End(perflog.Call, m.Op, from) // one of ours: it was found
	}
	running.Stop()
	if took := time.Since(began); timed && took >= s.slowCall {
		log.Printf("server: the call %s took %v", m.Op, took.Round(time.Millisecond))
	}
	return out, err
}

func (s *Server) accept(ln net.Listener) {
	defer s.wg.Done()
	for {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		s.addClient(nc)
	}
}

// addClient serves a new connection. It reports false, having closed it,
// once the server has stopped serving.
func (s *Server) addClient(nc net.Conn) bool {
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		nc.Close()
		return false
	default:
	}
	s.nextID++
	c := newClient(s, nc, fmt.Sprintf("client-%d", s.nextID))
	c.order = s.nextID
	s.clients[c] = true
	s.wg.Add(1)
	s.mu.Unlock()
	go func() { defer s.wg.Done(); c.serve() }()
	return true
}

// begin counts the calling goroutine among those close waits for, which it
// leaves with s.wg.Done. It reports false once the server has stopped
// serving.
func (s *Server) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
		return false
	default:
	}
	s.wg.Add(1)
	return true
}

// stop asks Run to stop. The first request wins.
func (s *Server) stop(how int) {
	select {
	case s.stopping <- how:
	default:
	}
}

// close stops the plugins, drops every client and waits for their
// goroutines.
func (s *Server) close() {
	s.stopTools()
	s.host.Stop()
	s.waits.stop()
	s.mu.Lock()
	close(s.done)
	clients := s.clientList()
	s.mu.Unlock()
	for _, c := range clients {
		c.drop()
	}
	s.wg.Wait()
	s.finishLeft.Wait()
	s.history.close()
	s.tabs.closedTabs.close()
}

func (s *Server) remove(c *client) {
	s.mu.Lock()
	delete(s.clients, c)
	session := s.sessions[c]
	delete(s.sessions, c)
	s.byUse = slices.DeleteFunc(s.byUse, func(w *client) bool { return w == c })
	delete(s.focusSent, c)
	panels := s.docked[c]
	delete(s.docked, c)
	s.mu.Unlock()
	if session {
		return
	}
	select {
	case s.windowLeft <- struct{}{}:
	default:
	}
	s.windowGone(c, panels)
}

// clientList is the clients. s.mu must be held.
func (s *Server) clientList() []*client {
	out := make([]*client, 0, len(s.clients))
	for c := range s.clients {
		out = append(out, c)
	}
	return out
}

func (s *Server) clientsNow() []*client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientList()
}

// readEvents passes what happens to the tabs on to the clients. Events never
// closes, so it stops with the server. Nothing it does waits on a Term.
// close waits for the event it is on, so what that adds to the history is
// saved.
func (s *Server) readEvents() {
	if !s.begin() {
		return
	}
	defer s.wg.Done()
	for {
		select {
		case <-s.done:
			return
		case e := <-s.tabs.Events():
			from := perflog.Begin()
			s.handle(e)
			perflog.End(perflog.Event, e.Kind, from)
		}
	}
}

func (s *Server) handle(e Event) {
	if e.Kind == EventOutput {
		for _, c := range s.clientsNow() {
			c.redraw(e.Tab)
		}
		return
	}
	if e.Kind == EventInputLost {
		s.typedLost(e.Tab)
		return
	}
	if e.Kind == EventClosing {
		// They leave their split as they leave the list, and are back in both.
		s.tabsMu.Lock()
		s.sendListAndSplitsLocked()
		s.tabsMu.Unlock()
		return
	}
	if e.Kind == EventPanelGone {
		s.panelGone(e.Tab)
		s.sendPluginsTo(s.clientsNow())
		return
	}
	// First, so the tab list this event sends shows a project it brought
	// back.
	s.noteActivity(e)
	if e.Kind == EventAdded {
		// A Claude session opening goes in the history only, not as a toast.
		if tab := s.tabs.Get(e.Tab); tab != nil && tab.NewSession {
			s.record(protocol.NotifyStarted, e.Tab, tab.Record.Name, "")
		}
	}
	list, projects := s.tabs.Listed(), s.projects()
	// The order is of tabs in the bar: a float or a panel is never moved to
	// when another tab goes. Focus on one that goes is handed back to the tab
	// under it (see vanished).
	var ids []string
	floatOf := map[string]string{}
	key := "" // e's tab's Claude, when it is a float
	for _, tab := range list {
		if owner := tab.Record.FloatOf; owner != "" {
			floatOf[tab.Record.ID] = owner
			if tab.Record.ID == e.Tab {
				key = claudeKey(tab.Record.Claude)
			}
		} else if tab.Record.InBar() {
			ids = append(ids, tab.Record.ID)
		}
	}
	s.mu.Lock()
	before := s.order
	owner := s.floatOf[e.Tab]
	// A float's Claude shows on its owner's record, so a change to it is
	// a change to the owner.
	ownerChanged := ""
	if fo := cmp.Or(floatOf[e.Tab], owner); fo != "" && s.floatClaudes[e.Tab] != key {
		ownerChanged = fo
		s.floatClaudes[e.Tab] = key
	}
	if key == "" {
		delete(s.floatClaudes, e.Tab)
	}
	// A float opening or closing changes its owner's record too: its
	// spaces, which plugins are told of.
	if fo := cmp.Or(floatOf[e.Tab], owner); fo != "" && (e.Kind == EventAdded || e.Kind == EventRemoved) {
		ownerChanged = fo
	}
	s.floatOf = floatOf
	gone := ""
	if e.Kind == EventRemoved {
		gone = e.Tab
		if in := s.inputs[gone]; in != nil {
			close(in.stop)
			delete(s.inputs, gone)
		}
	}
	s.order = nextOrder(before, ids, gone)
	trees := barTrees(list)
	treesBefore := s.trees
	s.trees = map[string][]string{}
	for p := range treesBefore {
		if _, ok := trees[p]; !ok {
			trees[p] = nil // a project with none left still keeps what is going
		}
	}
	for p, now := range trees {
		// A tab still listed but no longer here has moved project: no
		// removal will come for it here.
		kept := slices.DeleteFunc(slices.Clone(treesBefore[p]), func(id string) bool {
			return slices.Contains(ids, id) && !slices.Contains(now, id)
		})
		if t := nextOrder(kept, now, gone); len(t) > 0 {
			s.trees[p] = t
		}
	}
	clients := s.clientList()
	s.mu.Unlock()

	s.tabEvent(e, list, projects, slices.Contains(before, e.Tab), ownerChanged)
	s.panelEvent(e, list)
	if e.Kind == EventAdded && slices.ContainsFunc(list, func(t *Tab) bool { return t.Record.ID == e.Tab && t.Record.Space != "" && t.Record.Kind != "notes" }) {
		s.closeStraySpaces() // brought back after its plugin went
	}
	if e.Kind == EventAdded {
		s.cameBackAsleep(e.Tab)
	}
	if e.Kind == EventRemoved {
		s.tabGone(e.Tab)
		s.setWakeFact(e.Tab, func(f *wakeFacts) { f.Cleared, f.Quiet = clearedAt{}, 0 })
	}
	s.sendTabsTo(clients)
	switch e.Kind {
	case EventRemoved:
		next, lands := s.nextInFocus(neighbour(before, ids, e.Tab), trees)
		for _, c := range clients {
			// The next tab in the window's project, while it has one. From
			// one outside it, such as a float whose tab has gone too, it's
			// the project's tab the window still shows, else its first.
			to, p := next, c.projectNow()
			if v := c.viewingFrom(e.Tab); v != "" && len(trees[v]) > 0 {
				p = v // the repo's main agent has gone: back to where A went to it from
			}
			switch {
			case slices.Contains(treesBefore[p], e.Tab):
				if n := neighbour(treesBefore[p], lands(trees[p]), e.Tab); n != "" {
					to = n
				}
			case len(lands(trees[p])) > 0:
				in := lands(trees[p])
				to = in[0]
				if i := slices.IndexFunc(in, c.shows); i >= 0 {
					to = in[i]
				}
			}
			if back, ok := c.backFrom(e.Tab, lands(ids), len(trees[p]) == 0); ok {
				to = back
			}
			c.vanished(e.Tab, to, ids)
		}
		s.splitTabGone(e.Tab)
	case EventAdded, EventChanged:
		// A tab restored after its clients showed it, or reconnected to a
		// new Term, takes the size it is shown at.
		s.fit(e.Tab)
		for _, c := range clients {
			c.redraw(e.Tab)
			// A tab moved to another project takes the window on it along.
			switch focused := c.focusedNow(); {
			case e.Kind == EventChanged && c.on(focused) == e.Tab:
				c.followMoved(focused)
			case e.Kind == EventAdded && (focused == e.Tab || c.on(focused) == e.Tab):
				c.cameBack(focused)
			}
		}
	}
}

// nextOrder is the order after an event: the listed tabs (now, by order),
// keeping in place the tabs that have gone from the list but whose removal
// is still to be handled, so their neighbours can still be found. gone is
// the tab whose removal is being handled, if any.
func nextOrder(before, now []string, gone string) []string {
	out := slices.Clone(now)
	for i, id := range before {
		if id == gone || slices.Contains(out, id) {
			continue
		}
		// Put it after the nearest tab before it that is still in out.
		at := 0
		for j := i - 1; j >= 0; j-- {
			if k := slices.Index(out, before[j]); k >= 0 {
				at = k + 1
				break
			}
		}
		out = slices.Insert(out, at, id)
	}
	return out
}

// neighbour is the tab to move to when gone goes: the next one by order that
// is still listed, else the previous one, else (when gone was never in the
// order) the first listed; "" when none is left.
func neighbour(before, now []string, gone string) string {
	at := slices.Index(before, gone)
	if at < 0 {
		if len(now) > 0 {
			return now[0]
		}
		return ""
	}
	for _, id := range before[at+1:] {
		if slices.Contains(now, id) {
			return id
		}
	}
	for i := at - 1; i >= 0; i-- {
		if slices.Contains(now, before[i]) {
			return before[i]
		}
	}
	return ""
}

// barTrees is the ids of each project's tabs in the bar, by project ("" the
// top level), in tree order.
func barTrees(list []*Tab) map[string][]string {
	records := tabRecords(list)
	trees := map[string][]string{}
	for _, r := range records {
		if _, done := trees[r.ProjectID]; done || !r.InBar() {
			continue
		}
		trees[r.ProjectID] = nil
		for _, t := range treeOrder(records, r.ProjectID) {
			trees[r.ProjectID] = append(trees[r.ProjectID], t.ID)
		}
	}
	return trees
}

// tabRecords is the records of list.
func tabRecords(list []*Tab) []store.TabRecord {
	out := make([]store.TabRecord, len(list))
	for i, tab := range list {
		out[i] = tab.Record
	}
	return out
}

// sendTabsTo sends each of clients the tab list as it is now, with the
// project the window is in.
func (s *Server) sendTabsTo(clients []*client) {
	s.tabsMu.Lock()
	defer s.tabsMu.Unlock()
	s.sendTabsLocked(clients)
}

// sendTabsLocked is sendTabsTo with s.tabsMu held.
func (s *Server) sendTabsLocked(clients []*client) {
	msg := s.tabsMessage(s.tabs.forWindows())
	for _, c := range clients {
		m := msg
		c.mu.Lock()
		m.Project, m.Asked = c.project, c.placed+1
		c.listed = m.Asked
		c.mu.Unlock()
		c.dropClosedSides(m.Tabs)
		c.sendTabs(m)
	}
}

// resendTabs sends every window the tab list again, with no event behind
// it: what plugins pushed changed, so plugins aren't told of it (decorating
// never makes a tab/changed). A window that hasn't read the last list has
// it replaced.
func (s *Server) resendTabs() {
	s.sendTabsTo(s.clientsNow())
}

// isNewSession says whether r, the record a tab is being opened with, is a
// new agent's session in the bar: not a float or panel, and not a closed tab
// reopened with --resume.
func isNewSession(r store.TabRecord) bool {
	return r.InBar() && (r.Kind == agentKind || r.Kind == "claude" && !slices.Contains(r.Argv, "--resume"))
}

// tabsMessage is the tab list for a window, in tree order (see
// protocol.Message.Tabs), each tab in the bar with the plugins'
// decorations and its depth in its project's tree, and every project. Each
// tab's holder's build is compared with the server's.
func (s *Server) tabsMessage(list []*Tab) protocol.Message {
	build := s.build
	decorations := s.tabDecorations()
	attention, asks := s.pluginAttention(), s.asksByTab()
	blocked := s.blocked()
	stuck := s.stuckTabs(list, blocked)
	sides := s.sides.infos()
	var projects []work.Project
	if s.work != nil {
		projects = s.work.List()
	}
	byOrder := list
	list, depth := inTreeOrder(list, projects)
	labels := map[string]roleLabel{}
	defaultAgent := s.tabs.defaultAgent()
	infos := make([]protocol.TabInfo, len(list))
	same := s.same.all(list)
	for i, tab := range list {
		r := tab.Record
		// A shell is running when a command has the pty; any other kind's
		// program is what runs, so the tab is running while it exists.
		running := r.Kind != "shell" || tab.Busy
		info := protocol.TabInfo{ID: r.ID, Name: r.Name, Kind: r.Kind, Cwd: r.Cwd, Running: running, Order: r.Order,
			Repo: r.Repo, Colour: tab.Colour, NotGit: tab.NotGit, FloatOf: r.FloatOf, FloatShell: r.FloatShell, PanelOf: r.PanelOf, Gen: tab.Gen,
			Emoji: r.Emoji, Group: r.Group, Parent: r.Parent, Command: cutCommand(tab.Command),
			ProjectID: r.ProjectID, Role: r.Role, Key: r.Key, Title: r.Title, Depth: depth[r.ID], Created: r.Created, ByAgent: r.ByAgent,
			Branch: tab.Branch, Record: tab.Session, Auto: tab.Auto, Side: sides[r.ID], Hints: r.Hints, Crumb: r.Crumb, Aside: r.Aside, About: r.About, Acted: r.Acted, Points: pointStarts(r.Points), Returning: tab.Returning || tab.Moving, Moving: tab.Moving, RanBefore: r.RanBefore, Stuck: stuck[r.ID], HeldUp: stuckNow(store.TabRecord{}, blocked[r.ID]), WhenStuck: r.WhenStuck, Tests: r.Tests, TestsAt: r.TestsAt, Waits: s.waitsShown(r.ID), Runaway: s.programs.of(r.ID)}
		st := s.stages.of(r.ID)
		info.Stage, info.StageWhy, info.StageAt = st.Name, st.Why, st.At
		info.Ran = shownRun(r)
		if o := r.OpenedBy; o != nil {
			info.OpenedBy = o.Plugin
		}
		if r.InBar() {
			info.Decorations = decorations[r.ID]
			info.SamePlace = same[r.ID]
			info.SameUntold = len(info.SamePlace) > 0 && s.same.low()
		}
		if r.Role != "" {
			if _, ok := labels[r.Role]; !ok {
				labels[r.Role] = s.roleLabel(r.Role)
			}
			info.RoleLabel, info.RoleLine = labels[r.Role].label, labels[r.Role].line
		}
		info.Pin, info.Pins = r.Pin, pinInfos(r.Pins)
		if r.Kind != "notes" { // a tab, whatever its record says for older builds
			info.Space = r.Space
		}
		info.AgentNotes, info.AgentNotesAt = agentNotesOf(r)
		info.Closing = s.closingOf(r)
		info.LooseEnds = looseEndsOf(r)
		info.Tour = tourOf(r)
		info.Agent = shownAgent(r, defaultAgent)
		if r.Kind == agentKind {
			info.Command = "" // it has its role's instructions in it
		}
		if tm := tab.Term; tm != nil && tm.HasHolder() {
			info.Stale = tm.Build() != build
			info.OldHolder = tm.Build() == ""
		}
		for _, f := range r.Found {
			switch f.Picked {
			case "":
				info.Offering = true
				info.Found++
			case "not opened":
				info.Found++
			}
			info.FoundItems = append(info.FoundItems, protocol.FoundItem{ID: f.ID, Path: f.Path, Line: f.Line, Picked: f.Picked})
		}
		if r.Said != nil && r.Kind != "claude" {
			info.OtherAgent, info.Replayed = agentName(r), r.Said.Replayed
		}
		if c := doing(r); c != nil {
			info.Stopped, info.Background = c.Stopped, c.Background
			if !c.Lifts.IsZero() {
				info.Lifts = c.Lifts.Unix()
			}
			state, asks := c.Shows()
			info.State, info.NeedsYou, info.LastAction, info.Tool = string(state), asks, c.LastAction, c.Tool
			info.InChat = c.InChat() != ""
			info.InTurn = info.InChat && c.State == claude.Working
			if c.Asked != "" {
				info.AskedAt = c.AskedAt.UnixMilli()
			}
			if !c.Since.IsZero() {
				info.Since = c.Since.Unix()
			}
			info.ContextUsed, info.ContextWindow = c.Context.Used, c.Context.Window
			info.ClaudeSession = c.ID
			info.LastPrompt = c.LastPrompt
			if !c.PromptAt.IsZero() {
				info.PromptAt = c.PromptAt.Unix()
			}
			info.Look, info.Prompts = c.Look, slices.Clone(c.Prompts)
			if c.Look != "" {
				info.Attention = append(info.Attention, protocol.Attention{Source: "agent", Text: c.Look, Mark: "✦"})
			}
			if c.Look != "" && !c.LookAt.IsZero() {
				info.LookAt = c.LookAt.Unix()
				info.LookSeen = c.LookSeen
			}
			if !c.LookCleared.IsZero() {
				info.LookCleared = c.LookCleared.Unix()
			}
		}
		info.Attention = append(append(info.Attention, asks[r.ID]...), attention[r.ID]...)
		infos[i] = info
	}
	facts := projectInfos(projects, byOrder, s.forumFacts, s.repoBoardFacts(projects))
	countPluginFlags(facts, infos)
	all := s.tabs.allRecords()
	for i := range facts {
		facts[i].Budget = s.budgetSays(facts[i].ID)
		facts[i].BudgetStops = s.budgetStopped(facts[i].ID)
		facts[i].Servers = s.serverInfos(facts[i].ID)
		s.sumUp(&facts[i])
		facts[i].ServersUsedBy = s.devUsedOutside(all, facts[i].ID, "", false)
	}
	return protocol.Message{Type: protocol.TypeTabs, Tabs: infos, Projects: facts, Topbar: decorations[""], FocusMode: s.focusNow(), Stray: s.programs.stray()}
}

// countPluginFlags adds to each project's counts the tabs only a plugin has
// flagged (a session blocked on a decision), so its row counts what the
// window's own count of every session does. projectInfos has counted the rest,
// those that need the user among them.
func countPluginFlags(projects []protocol.ProjectInfo, tabs []protocol.TabInfo) {
	at := map[string]int{}
	for i := range projects {
		at[projects[i].ID] = i
	}
	for i := range tabs {
		t := &tabs[i]
		p, ok := at[t.ProjectID]
		if !ok || len(t.Attention) == 0 || t.Look != "" || t.FloatOf != "" || t.FloatShell {
			continue
		}
		if t.State != "needs_you" && t.State != "error" {
			projects[p].Flagged++
		}
		if t.State != "needs_you" {
			projects[p].Waiting++
		}
	}
}

// shownCommand is the most characters of a tab's command line a window is
// sent. It only says where copied text came from.
const shownCommand = 200

// cutCommand is command as windows are sent it, with … where it was cut.
func cutCommand(command string) string {
	if len(command) <= shownCommand {
		return command
	}
	n, end := 0, 0
	for i := range command {
		if n == shownCommand-1 {
			end = i
		}
		if n == shownCommand {
			return command[:end] + "…"
		}
		n++
	}
	return command
}

// inTreeOrder is list in tree order: the top level's tabs in the bar,
// then each project's in the order of projects, then those of any project
// not in it, then the floats and panels, by Order. It also gives each bar
// tab's depth in its project's tree.
func inTreeOrder(list []*Tab, projects []work.Project) ([]*Tab, map[string]int) {
	records := tabRecords(list)
	byID := map[string]*Tab{}
	ids := []string{""}
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	for _, tab := range list {
		byID[tab.Record.ID] = tab
		if r := tab.Record; r.InBar() && !slices.Contains(ids, r.ProjectID) {
			ids = append(ids, r.ProjectID)
		}
	}
	out := make([]*Tab, 0, len(list))
	depth := map[string]int{}
	for _, id := range ids {
		order := treeOrder(records, id)
		for _, r := range order {
			out = append(out, byID[r.ID])
		}
		maps.Copy(depth, treeDepths(order))
	}
	for _, tab := range list {
		if !tab.Record.InBar() {
			out = append(out, tab)
		}
	}
	return out, depth
}

// lastTabIn is the tab A last had open in project p, or "" when that tab is
// gone, is no longer in the bar or has moved to another project.
func lastTabIn(p work.Project, list []*Tab) string {
	if p.LastTab == "" {
		return ""
	}
	for _, tab := range list {
		if r := tab.Record; r.ID == p.LastTab && r.ProjectID == p.ID && r.InBar() {
			return r.ID
		}
	}
	return ""
}

// projectInfos is projects as a tabs message gives them, with each one's
// main agent (as mainOf finds it, list being by Order) and how many of its
// tabs in list have a Claude needing A or lit up purple (flagged A). forum
// says a project's latest forum post and how many are new to A (nil for no
// forums); boardCounts says how many cards a project's repo has to do and doing
// (nil for none). Neither may do I/O.
func projectInfos(projects []work.Project, list []*Tab, forum func(work.Project) (*protocol.ForumPost, int), boardCounts func(string) (int, int)) []protocol.ProjectInfo {
	var out []protocol.ProjectInfo
	for _, p := range projects {
		info := protocol.ProjectInfo{ID: p.ID, Name: p.Name, Ticket: p.Ticket, Archived: p.Archived,
			Main: mainIn(list, p.ID), MainFinished: p.MainFinished, LastTab: lastTabIn(p, list)}
		for _, tab := range list {
			r := tab.Record
			if r.ProjectID != p.ID || !r.InBar() {
				continue
			}
			c := doing(r)
			if c == nil {
				continue
			}
			flagged := c.Look != ""
			switch state, _ := c.Shows(); state {
			case claude.Working:
				info.Working++
			case claude.NeedsYou, claude.Error:
				info.NeedsYou++
				flagged = false // it's counted, and once is enough
			case claude.Done:
				info.Done++
			}
			if flagged {
				info.Flagged++
			}
			if waitsOnA(c) {
				info.Waiting++
			}
		}
		info.Repo, info.RepoUnsure, info.RepoSeen = projectRepo(p, list)
		info.RepoStored = p.Repo != ""
		info.Home = p.Home
		if forum != nil {
			info.ForumLatest, info.ForumNew = forum(p)
		}
		if boardCounts != nil {
			info.BoardTodo, info.BoardDoing = boardCounts(p.ID)
		}
		out = append(out, info)
	}
	return out
}

// roleLabel is one role's label, and the role in a line (roles.Describe),
// as they were when its file was last read.
type roleLabel struct {
	mod         time.Time
	size        int64
	label, line string
}

// roleLabel is role name's label, or its name when it has none or its
// file doesn't read, with the role in a line ("" when it doesn't read).
// The file is read again only when it has changed.
func (s *Server) roleLabel(name string) roleLabel {
	fi, err := os.Stat(filepath.Join(paths.Roles(), name+".md"))
	if err != nil {
		return roleLabel{label: name}
	}
	s.labelMu.Lock()
	l, ok := s.labels[name]
	s.labelMu.Unlock()
	if ok && l.mod.Equal(fi.ModTime()) && l.size == fi.Size() {
		return l
	}
	l = roleLabel{mod: fi.ModTime(), size: fi.Size(), label: name}
	if role, err := roles.Load(paths.Roles(), name); err == nil {
		if role.Label != "" {
			l.label = role.Label
		}
		l.line = role.Describe()
	}
	s.labelMu.Lock()
	s.labels[name] = l
	s.labelMu.Unlock()
	return l
}

// fit sizes tab id as its last user shows it, or failing that, as any window
// of the user's shows it.
func (s *Server) fit(id string) {
	tab := s.tabs.Get(id)
	if tab == nil {
		return
	}
	clients := s.usersWindows()
	for _, c := range clients {
		if c.name == tab.LastUser {
			if cols, rows, ok := c.shownSize(id); ok {
				s.resize(id, cols, rows, nil)
				return
			}
		}
	}
	for _, c := range clients {
		if cols, rows, ok := c.shownSize(id); ok {
			s.resize(id, cols, rows, nil)
			return
		}
	}
}

// resize sizes tab id in its input goroutine, unless it is that size
// already, and has every client showing it redraw it. then, when not nil,
// runs after, whether or not the tab was resized (or the resize was dropped).
func (s *Server) resize(id string, cols, rows int, then func()) {
	queued := s.input(id, "a resize", func(in *tabInput) {
		in.resize(s, cols, rows)
		if then != nil {
			then()
		}
	})
	if !queued && then != nil {
		then()
	}
}

// input queues op for tab id's input goroutine, starting it if need be. It
// reports false, having logged that what was dropped, when the tab's queue
// is full or there is no such tab.
func (s *Server) input(id, what string, op func(*tabInput)) bool {
	tab := s.tabs.Get(id)
	if tab == nil {
		return false
	}
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		return false
	default:
	}
	in := s.inputs[id]
	if in == nil {
		in = &tabInput{id: id, ops: make(chan func(*tabInput), inputQueue), stop: make(chan struct{})}
		s.inputs[id] = in
		go in.run(s.done)
	}
	s.mu.Unlock()
	if name := timedInput[what]; name != "" && !tab.Record.Asleep { // else it waits for its Claude to start
		from, do := perflog.Begin(), op
		op = func(in *tabInput) {
			do(in)
			perflog.End(perflog.Typed, name, from)
		}
	}
	select {
	case in.ops <- op:
		return true
	default:
		log.Printf("server: tab %s isn't taking input, so %s was dropped", id, what)
		return false
	}
}

// holdInput has tab id's input wait in its queue until the func it returns is
// called, and longer for one still moving then. It returns once what came before has been sent, or can't be yet.
func (s *Server) holdInput(id string) func() {
	held, let := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(let) })
	if !s.input(id, "a reload's wait", func(in *tabInput) {
		close(held)
		select {
		case <-let:
		case <-in.stop:
		case <-s.done:
		}
		for s.tabs.isMoving(id) { // its holder has still to answer, and would get none of it
			select {
			case <-time.After(20 * time.Millisecond):
			case <-in.stop:
				return
			case <-s.done:
				return
			}
		}
	}) {
		return release
	}
	select {
	case <-held:
	case <-s.done:
	case <-time.After(time.Second):
	}
	return release
}

// typedLost tells the user, in every window's bottom bar, that something typed in tab
// id was dropped, by them or for a session (a post, say).
func (s *Server) typedLost(id string) {
	tab := s.tabs.Get(id)
	if tab == nil {
		return
	}
	select {
	case <-s.done:
		return
	default:
	}
	msg := protocol.Message{Type: protocol.TypeInfo, Tab: id,
		Text: claude.OneLine(tab.Record.Name) + " isn't taking input, so the last thing sent to it was lost."}
	for _, w := range s.windows() {
		w.send(msg)
	}
}

// inputBehind reports whether the queue of tab id's input is half full.
func (s *Server) inputBehind(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.inputs[id]
	return in != nil && len(in.ops) >= inputQueue/2
}

func (in *tabInput) run(done <-chan struct{}) {
	for {
		select {
		case <-in.stop:
			return
		case <-done:
			return
		case op := <-in.ops:
			op(in)
		}
	}
}

// resize sizes the tab's Term, unless it is that size already.
func (in *tabInput) resize(s *Server, cols, rows int) {
	tab := s.tabs.Get(in.id)
	if tab == nil {
		return
	}
	if in.term != tab.Term {
		in.term, in.cols, in.rows = tab.Term, 0, 0
	}
	if in.cols == cols && in.rows == rows {
		return
	}
	in.cols, in.rows = cols, rows
	s.tabs.redrawing(in.id)
	tab.Term.Resize(cols, rows)
	for _, c := range s.clientsNow() {
		c.redraw(in.id)
	}
}

// withTerm runs f on the tab's current Term, if the tab is still there.
func (in *tabInput) withTerm(s *Server, f func(*term.Term)) {
	if tab := s.tabs.Get(in.id); tab != nil {
		f(tab.Term)
	}
}

// withSettingsFile is where the server reads its settings again on
// settings-changed. Run gives it paths.Settings(); with none, the server
// keeps the settings it has.
func withSettingsFile(path string) func(*Server) {
	return func(s *Server) { s.settingsFile = path }
}
