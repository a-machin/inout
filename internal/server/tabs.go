// Package server keeps InOut's tabs: one Term per tab, connected to the
// holder that runs the tab's program, saved to tabs.json and brought back
// when the server restarts or the Mac does.
package server

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	mrand "math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/emoji"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/progstatus"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/repos"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/shellmarks"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/unseen"
)

// defaultCols and defaultRows size a tab until a client shows it.
const defaultCols, defaultRows = 80, 24

// saveDelay is how long a change waits for others before tabs.json is saved,
// so a burst of changes is one save, well inside the 1 s promise.
const saveDelay = 250 * time.Millisecond

// infoEvery is how often a tab's program name and folder are refreshed.
const infoEvery = 2 * time.Second

// A tab whose screen hasn't changed for quietAfter has its holder asked at one
// tick in quietTicks. Its branch and record, which can change with nothing on
// its screen, are still read from their files at every one.
const (
	quietAfter = 10 * time.Second
	quietTicks = 5
)

// infoDue is whether a tab's holder is asked at its tick'th tick.
func infoDue(tick int, quiet bool) bool { return !quiet || tick%quietTicks == 0 }

// closeAllWait is how long CloseAll waits for the programs to exit.
const closeAllWait = 3 * time.Second

// quickExit is how soon after a resumed agent's tab starts an exit counts as a
// resume that failed: it usually means the session was never used. It decides
// whether the tab is tried again, and whether the tab history keeps it.
// macOS can hold it for 3 of those before any of it runs.
const quickExit = 8 * time.Second

// Event kinds.
const (
	EventAdded   = "added"
	EventRemoved = "removed"
	// EventPanelGone follows a panel tab's EventRemoved. That one is never
	// sent when its EventAdded wasn't handled yet, but a window may have been
	// given the panel by then.
	EventPanelGone = "panel gone"
	EventChanged   = "changed"    // name, folder, order, busy or program (after a restore)
	EventOutput    = "output"     // the screen changed
	EventInputLost = "input lost" // something typed in it was dropped
	EventClosing   = "closing"    // a project's notes, told to close, left the windows' tab list, or never closed and are back in it
)

// Event says something happened to a tab.
type Event struct {
	Kind string
	Tab  string
}

// Tab is one tab. Get and List return copies, so reading one is safe while
// the tabs change.
type Tab struct {
	Record   store.TabRecord
	Term     *term.Term
	LastUser string
	// Returning is true for one Listed gives that's still to be brought back,
	// which has only its Record.
	Returning bool
	// Moving is true for a listed tab whose holder runs and hasn't answered yet
	// since its connection dropped, as when it moves to a new build on a busy
	// Mac. InOut waits for it (waitForHolder). Not saved.
	Moving bool
	// Entered is when Enter was last pressed in it, by anyone. Not saved.
	Entered time.Time
	// Started is when an agent other than Claude last said something that
	// shows it at work, or a turn of it ending. Not saved.
	Started time.Time
	// Ended is how its last turn ended by its signal, "" when that isn't known,
	// as after a restart. Not saved.
	Ended progstatus.End
	// Reported is whether what is in the tab's shell has said what it's doing,
	// as only an agent does. False again once the shell has its terminal back.
	Reported bool
	// Typed is when something was last typed in it and left unsent, zero
	// when that was before the server started.
	Typed time.Time
	// DraftTaken is that the last of what the user typed went to a program that takes
	// each key as it comes, so it isn't left unsent once that ends. Not saved.
	DraftTaken bool
	// toRead is the command Record.ToRead is about, "" after a restart.
	toRead string
	// toReadEnters is how many enters there have been since (unsaidEnters).
	toReadEnters int
	// Keyed is when A last pressed any key in it, zero when that was before
	// the server started.
	Keyed time.Time
	// Busy is true when the pty's foreground process is not the tab's own
	// program (a shell running a command). From the periodic info refresh.
	Busy bool
	// Command is the foreground process's whole command line, its
	// arguments joined with spaces, or the tab's own program's when that
	// can't be read. From the periodic info refresh; not saved.
	Command string
	// Colour is the repo's colour, "#rrggbb", once the repo is known.
	Colour string
	// RepoGit is whether Record.Repo is a git repo's root, and not just the
	// folder the tab is in. Not saved.
	RepoGit bool
	// NotGit is that the folder was looked up and isn't in a git repo;
	// false while that isn't known. Not saved.
	NotGit bool
	// Gen counts the times reconnect attached the tab to a new Term while
	// the server runs: 0 at first. Not saved; a new server starts again at 0.
	Gen int
	// LastOutput is when its screen last changed, or when this server
	// listed it if it hasn't since. Not saved.
	LastOutput time.Time
	// NewSession is whether A or a session opened the tab, while this server
	// ran, as a new Claude session (see isNewSession). Settled when the tab
	// is listed: its record turns into a Claude's when one is begun in a
	// shell. Not saved, so false for a tab a restart brought back.
	NewSession bool
	// Branch is the git branch checked out in the tab's folder ("" when it
	// isn't in a repo), and Session the decisions plugin's record of the
	// tab's Claude session (nil when it has none). Both from the periodic
	// refresh of facts; not saved. Session is replaced, never changed in
	// place, so a copy of the Tab can keep reading it.
	Branch  string
	Session *protocol.SessionRecord
	// Auto is the account InOut writes after each turn of the tab's Claude
	// session (see readAuto), nil when there is none for the session it is in
	// now. Replaced, never changed in place, like Session. Not saved.
	Auto *protocol.SessionRecord
}

type entry struct {
	tab            Tab
	nextServers    bool                  // its program is still to be started again as this server goes: the next one does it
	redrawn        time.Time             // when InOut last did something its program may draw itself again for (see redrawing)
	leftHalf       bool                  // an earlier server ended its program and hadn't started the next (see finishReplacing)
	resumedAt      time.Time             // when a restored Claude tab was started with --resume
	agentResumedAt time.Time             // when another agent was started on the conversation it had, zero when it wasn't
	atStart        bool                  // a start started its program again
	relaunchedAt   time.Time             // when InOut last started its program again
	cuts           int                   // how many times in a row that was ended as it started (see startAfterCut)
	typedIn        bool                  // something has been typed in it since its program started or the server did
	hungUp         bool                  // the server asked its program to stop
	why            string                // why the tab is closing, once something asked for it
	claudeEnd      *claudeEnd            // how its last Claude ended, until another starts
	leaving        bool                  // a notes tab, told to close: windows aren't sent it (see leaveLocked)
	closes         int                   // how often a notes tab was told to close
	reloading      bool                  // a reload of the tab is going
	restart        *pendingRestart       // a reload ended the program: start it again when it exits
	contextAt      time.Time             // when the transcript was last read for the context figure
	readingContext bool                  // a read of it is going
	answering      bool                  // its Claude is on a turn, as the points go by it (see turn)
	pointsMu       sync.Mutex            // held while the points take one of its Claude's events (see onePointsEvent)
	answersUser    bool                  // it has yet to reply to a message of the user's (see usersTurn)
	owesUser       bool                  // it has replied, with something left running for that message
	notHis         []string              // what InOut or an agent typed in it lately (see typedFor)
	byInOut        []string              // what of that InOut typed by itself (see typedByInOut)
	promptedAt     time.Time             // when its Claude last started on a prompt, one of its own included
	restLook       restLook              // what findClaudes last saw of it
	startLook      startLook             // what findStartAsks last saw it ask
	turnLook       time.Time             // the transcript's mod time when it was last looked at for its turn being over
	repoCwd        string                // the folder Record.Repo and the colour were worked out for
	repoFor        string                // the folder Record.Repo is for, git's answer or not
	repoBusy       bool                  // a repo lookup for this tab is running
	recordPath     string                // the session record file found for the tab's Claude, "" when none
	recordMod      time.Time             // the record file's mod time when it was last read
	recordLook     time.Time             // when the folder was last searched for the record file
	auto           autoState             // the account InOut writes after each turn, as last read
	factsBusy      bool                  // a read of the tab's branch and record is going
	factsForce     bool                  // a forced read was asked for while one was going
	signal         term.Signal           // what its program last printed that it's doing (said.go)
	ranSeq         uint64                // how many of its shell's marks Record.Ran is from (shellrun.go)
	ranIdle        int                   // how many looks in a row found the shell free while Record.Ran runs
	report         *report               // what inout report last said in it, nil for nothing
	saidNews       map[newsKey]time.Time // when each was last told of it, for an agent that isn't Claude
	stop           chan struct{}         // closed to stop watch
	done           chan struct{}         // closed when watch returns
}

// Tabs is every tab the server has.
type Tabs struct {
	// set is the settings, swapped whole when A changes them; read with cfg.
	set atomic.Pointer[settings.Settings]

	// holdInput has what's typed in a tab wait until the func it returns is
	// called. The server sets it; nil in tests without one.
	holdInput func(id string) (release func())
	// shellRan is told each command a tab's shell starts, and again as it ends.
	shellRan func(id string, run shellmarks.Run)

	mu        perflog.Mutex
	tabs      map[string]*entry
	pending   map[string]store.TabRecord // Start's records it hasn't reached yet, and new tabs still starting
	apart     *apart                     // the programs that say they're in a tab and run apart from it
	programs  *tabPrograms               // those the tabs ran, for what outlives its tab
	heldAside map[string]store.TabRecord // running, but their holders can't be spoken to
	returning map[string]bool            // the tabs in pending that Start hasn't reached yet, but for panels
	// extraNotes is the tabs with notes open that restore ends, as their
	// project has another editor, by id, with whose notes they are (see
	// oldNotes).
	extraNotes map[string]extraNotes
	closed     bool // after DetachAll or CloseAll began: nothing new, no timed saves
	detaching  bool // DetachAll began: a tab still starting is kept for the next server
	handedOver bool // DetachAll has saved the tabs and let go of them
	saveTimer  *time.Timer
	emojiRand  *mrand.Rand // under mu

	startMu    sync.RWMutex             // held to read while Start brings back a record, of which one macOS holds up may go beside others
	whenHeld   map[string]chan struct{} // closed when macOS holds up that tab's start, for startNext; under mu
	floatLocks map[string]*floatLock    // per owner, held while OpenPin or OpenSpace finds or makes its float
	notesLocks map[string]*sync.Mutex   // per project, held while its notes tab is found or opened; see lockNotes
	unpinned   []unpinned               // pins agents removed, oldest first (see takePin)

	saveMu sync.Mutex   // one write of tabs.json at a time
	saves  atomic.Int64 // how many saves, for tests
	looks  atomic.Int64 // how many times watch asked a holder, for tests

	events *eventQueue

	// claudeGap and notesEnd are the variables of those names (notesEndWait)
	// as this Tabs was made, so a test can change one for the next.
	claudeGap, notesEnd time.Duration
	quietAfter          time.Duration // the constant, but for tests
	// rootOf finds a folder's repo root; repos.Root, which runs git,
	// unless a test says otherwise. roots asks it, and keeps its answers.
	rootOf      func(dir string) (root string, answered bool)
	roots       *repoRoots
	coloursOnce sync.Once
	colours     *repos.Colours
	// saveColours writes repos.json; colours.Save unless a test says
	// otherwise. It is only ever called with ts.mu released.
	saveColours func() error

	// reconnecting, when set (by tests, under mu), runs as reconnect begins.
	reconnecting func(id string)

	claudeMu   sync.Mutex
	lastClaude time.Time
	// lastClaudeTab is whose Claude that was, lastUp whether it has said its
	// session started, and lastShown when one on screen last started (see
	// turnIn); under claudeMu.
	lastClaudeTab string
	lastUp        bool
	lastShown     time.Time

	// wanted is the tabs still to be brought back that windows have shown, the
	// first shownNow of them on screen now; under mu. wake tells the restore.
	wanted   []string
	shownNow int
	wake     chan struct{}

	checkingClaudes bool // the check that each tab's Claude still runs is going; under mu
	// news is told what each tab's Claude did that A hears about; under mu.
	news func(id string, news claudeNews, rec store.TabRecord)
	// onHook is told of every hook a tab takes (e.Name empty: its Claude's
	// state changed with no hook, as when A answers it), with the record
	// after it and its Claude's state before it ("" with no Claude); under
	// mu, and only ever called with mu released.
	onHook func(tab string, e claude.Event, rec store.TabRecord, was claude.State)
	// onSay is told what an agent other than Claude says it's doing (see
	// onSaid); under mu, and only ever called with mu released.
	onSay func(tab string, rec store.TabRecord, was *store.Said)
	// onEnd is told of each tab that has ended (see ended), with mu
	// released; under mu.
	onEnd func(id string)
	// onServerEnd is told of each dev server's tab that ends.
	onServerEnd func(tab, how, last string, closed bool)
	finished    chan struct{} // closed once DetachAll or CloseAll begins

	// closedTabs are the tabs that closed recently, for reopening.
	// closedChanged says they changed since onClosed was last told; both
	// under mu.
	closedTabs    *keptList[closedTab]
	closedChanged bool
	onClosed      func()
	// harness is the server's ensureHarness, under mu: the live harness
	// tab's id, opening one when there is none ("" when it can't).
	harness func() string
	// branchSeen is the branch a tab was last seen on (Server.away), and gate
	// the tokenUse setting's. Both are nil with no server.
	branchSeen func(id string) string
	gate       *spend.Gate
	treeMu     sync.Mutex // held while the user's answer about a worktree that has gone is carried out
	// projectLive is the server's answer to whether a project is still
	// open, under mu; nil (no server) takes every project as open.
	projectLive func(id string) bool
	// carryOver has the server move what it keeps under a closed tab's id to
	// its new one, before the program starts, under mu; nil with no server.
	// back undoes that.
	carryOver func(project, was, now string) (back func())
	// projectArchived is the server's answer to whether a project is there
	// and archived, under mu; nil (no server) takes none as archived.
	projectArchived func(id string) bool
	// projectClosed is whether it was archived by hand, its tabs closed.
	projectClosed func(id string) bool
	// lostKept is how many tabs Start has put in the tab history, and
	// startedAt when Start began (unix milliseconds); under mu.
	lostKept  int
	startedAt int64
	// record is the permanent record of the tabs in the bar.
	record *store.TabLog
	// orphans is the tabs reopened while the tab they were under was still
	// closed, by id: they go under it again if it's reopened too. Under mu.
	orphans map[string]orphan
	// fromHistory is the tabs Reopen opened, by id; under mu.
	fromHistory map[string]bool
	// retried is those of them that were a second try of a failed resume;
	// under mu. retries is the closed tabs this start is to try again, by old
	// id, set as it begins.
	retried map[string]bool
	retries []string
	// reopening is the tabs being reopened from the permanent record, by
	// old id; under mu.
	reopening map[string]bool

	// claudeHome is the folder whose .claude/projects holds Claude Code's
	// transcripts; "" means $HOME. Tests set it before Start.
	claudeHome string

	// restoreSay is told what a restore did, for a toast. What a restore
	// says before it is set waits in unsaid, in order. Both under sayMu.
	sayMu      sync.Mutex
	restoreSay func(text string)
	unsaid     []string
}

// NewTabs makes an empty set of tabs. Start fills it from the saved records.
func NewTabs(s settings.Settings) *Tabs {
	ts := &Tabs{
		tabs:        map[string]*entry{},
		pending:     map[string]store.TabRecord{},
		heldAside:   map[string]store.TabRecord{},
		returning:   map[string]bool{},
		floatLocks:  map[string]*floatLock{},
		whenHeld:    map[string]chan struct{}{},
		events:      newEventQueue(),
		rootOf:      repos.Root,
		finished:    make(chan struct{}),
		wake:        make(chan struct{}, 1),
		closedTabs:  loadKept[closedTab](paths.Closed(), "list of closed tabs", closedKept),
		record:      store.OpenTabLog(paths.TabRecord()),
		apart:       loadApart(),
		programs:    loadPrograms(),
		orphans:     map[string]orphan{},
		reopening:   map[string]bool{},
		fromHistory: map[string]bool{},
		retried:     map[string]bool{},
		claudeGap:   claudeGap,
		notesEnd:    notesEndWait,
		quietAfter:  quietAfter,
	}
	ts.saveColours = func() error { return ts.colours.Save() }
	ts.roots = newRepoRoots(func(dir string) (string, bool) { return ts.rootOf(dir) })
	ts.setSettings(s)
	return ts
}

// Events delivers what happens to the tabs. An output or changed event for
// a tab that is still waiting to be read is not repeated, and a tab added
// and removed before the reader saw it is dropped altogether.
func (ts *Tabs) Events() <-chan Event { return ts.events.out }

// New starts a tab. kind is "shell" (the settings' shell, as a login
// shell), "claude" (a new Claude session) or "command" (argv; one running
// `claude --resume <session>` is saved as a Claude tab). An empty
// name means the tab is named after its program; cwd falls back to $HOME.
func (ts *Tabs) New(kind, cwd, name string, argv []string) (*Tab, error) {
	return ts.NewAfter("", kind, cwd, name, argv)
}

// NewAfter is New with the tab placed right after tab after (at the end
// when after is "" or not listed).
func (ts *Tabs) NewAfter(after, kind, cwd, name string, argv []string) (*Tab, error) {
	return ts.newAfter(after, false, kind, cwd, name, argv)
}

// NewAfterFamily is NewAfter with the tab placed past the run of tabs
// straight after tab after that descend from it, so it never lands between
// a tab and its children.
func (ts *Tabs) NewAfterFamily(after, kind, cwd, name string, argv []string) (*Tab, error) {
	return ts.newAfter(after, true, kind, cwd, name, argv)
}

// NewFromWindow is a tab A opened from a window on tab on: after on and
// the tabs under it, in on's project. Inside a project it sits under on,
// unless on is the project's main agent, or its forum, board or notes tab,
// when it sits at the project's root. At the top level it sits beside on,
// so opening a few tabs in a row doesn't nest each under the last.
func (ts *Tabs) NewFromWindow(on, kind, cwd, name string, argv []string) (*Tab, error) {
	rec, err := ts.newRecord(kind, cwd, name, "", argv)
	if err != nil {
		return nil, err
	}
	return ts.addFromWindow(on, rec, nil)
}

// newOnFromWindow is NewFromWindow for a session on the agent c is.
func (ts *Tabs) newOnFromWindow(on string, c agent.Choice, cwd, name string) (*Tab, error) {
	rec, first, err := ts.openingRecord(Opening{Kind: agentKind, Cwd: cwd, Name: name, Choice: &c}, cwd)
	if err != nil {
		return nil, err
	}
	return ts.addFromWindow(on, rec, first)
}

// addFromWindow adds rec where NewFromWindow says, started with first as
// addFirst has it.
func (ts *Tabs) addFromWindow(on string, rec store.TabRecord, first []string) (*Tab, error) {
	if t := ts.Get(on); t != nil {
		if r := t.Record; r.InBar() && r.ProjectID != "" && r.Key != "main" && r.Kind != "forum" && r.Kind != "board" && r.Kind != "notes" {
			rec.Parent = r.ID
		}
	}
	rec.Placed = placedBy("")
	return ts.addFirst(rec, first, on, true)
}

func (ts *Tabs) newAfter(after string, family bool, kind, cwd, name string, argv []string) (*Tab, error) {
	rec, err := ts.newRecord(kind, cwd, name, "", argv)
	if err != nil {
		return nil, err
	}
	rec.Placed = placedBy("") // only a window asks for one
	return ts.add(rec, after, family)
}

// newRecord is the record of a new tab of kind (see New). A Claude tab with
// a prompt starts with it: after "--", so a prompt starting with a dash is
// still a prompt.
func (ts *Tabs) newRecord(kind, cwd, name, prompt string, argv []string) (store.TabRecord, error) {
	rec := store.TabRecord{ID: newID(), Kind: kind, Cwd: usableDir(cwd), Name: name, Renamed: name != ""}
	switch kind {
	case "shell":
		rec.Argv = ts.shellArgv()
	case "claude":
		if err := startOnClaude(&rec, ts.claudeChoice(roles.Role{}), roles.Role{}, nil, prompt); err != nil {
			return rec, err
		}
	case "command":
		if len(argv) == 0 {
			return rec, errors.New("a command tab needs a program to run")
		}
		rec.Argv = slices.Clone(argv)
		rec = asClaude(rec)
	default:
		return rec, fmt.Errorf("unknown kind of tab %q: it's claude, shell, command or agent", kind)
	}
	return rec, nil
}

// Opening is a tab a program in another tab (the opener) asks for: inout
// tab new, or Claude's MCP server.
type Opening struct {
	Kind, Cwd, Name string
	Prompt          string   // a Claude tab's first prompt
	Own             bool     // Prompt is the user's own words, which go as they are (Open only)
	Typed           []string // what the user typed for the plugin, which goes as it is in Prompt (OpenFor only)
	Resume          string   // a Claude tab resumes this session rather than starting one
	Argv            []string // a command tab's program
	Group           string
	Under           bool // the new tab is the opener's child, rather than its sibling
	// Role, when it has a Name, starts a Claude tab as that role (Open only).
	// Key and Title name a workstream's session (1B1, "Expired sign-in").
	Role       roles.Role
	Key, Title string
	// Project, when set, is the tab's project rather than the opener's, and
	// Root puts the tab at its project's root with no parent (Open only).
	Project string
	Root    bool
	// Unowned leaves OpenedBy empty, so no session may type into or close
	// the tab as the one that opened it (Open only).
	Unowned bool
	// ClaudeArgs go on a Claude tab's command line after its session and
	// before its prompt (a plugin's appendSystemPrompt, addDirs and model).
	ClaudeArgs []string
	// Server is the dev server a command tab runs, its devKey (Open only).
	Server string
	// First puts the tab first among its project's tabs (OpenFor only).
	First bool
	// Choice, when set, is the agent and model to start, whatever Kind says:
	// chooseAgent's (Open only). A Claude tab without it runs claudeChoice's.
	Choice *agent.Choice
	// PlacedBy is the tab of the agent whose doing it is, where the tab it's
	// opened from doesn't say (see whoseDoing).
	PlacedBy string
	// ByUser is that with no opener and no PlacedBy it's the user's doing, or
	// follows a setting of theirs.
	ByUser bool
}

// Open starts the tab o asks for from tab opener (a float stands for its
// tab when placing). It goes right after the opener and the run of tabs
// after it that are its children (and theirs): under the opener with Under,
// otherwise beside it, as a child of the opener's own parent. OpenedBy is
// the opener and its Claude session, which is left empty when it has none.
// The tab is in the opener's project (its float's tab's, for a float)
// unless o.Project names one. From a float's own shell, which is under no
// tab, it goes at the root there, at the end, with Under too. A Claude tab
// with o.Role starts as that role.
// With no opener (A, from a window) the tab goes at the end, in o.Project
// at its root, and no tab opened it. No window's focus moves.
func (ts *Tabs) Open(opener string, o Opening) (*Tab, error) {
	var from, place *Tab
	if opener != "" {
		if from = ts.Get(opener); from == nil {
			return nil, fmt.Errorf("no tab has the id %s", opener)
		}
		place = from
		if owner := from.Record.FloatOf; owner != "" {
			if place = ts.Get(owner); place == nil {
				return nil, fmt.Errorf("no tab has the id %s", owner)
			}
		}
	}
	cwd := o.Cwd
	if cwd == "" && from != nil {
		cwd = from.Record.Cwd
	}
	if !o.Own {
		var err error
		if o.Prompt, err = saidPrompt(o.Prompt); err != nil {
			return nil, err
		}
	}
	rec, first, err := ts.openingRecord(o, cwd)
	if err != nil {
		return nil, err
	}
	if o.Server != "" && rec.Cwd != cwd {
		return nil, errServerFolder(cwd) // and not in the home folder, as others are
	}
	rec.Key, rec.Title = o.Key, o.Title
	rec.Group, rec.Server = o.Group, o.Server
	if place == nil {
		rec.ProjectID = o.Project
		if o.PlacedBy != "" {
			if rec.OpenedFor = o.PlacedBy; o.Server == "" {
				rec.Placed = placedBy(o.PlacedBy)
			}
		} else if o.ByUser {
			rec.Placed = placedBy("")
		}
		return ts.addFirst(rec, first, "", false)
	}
	rec.ProjectID = place.Record.ProjectID
	if o.Project != "" {
		rec.ProjectID = o.Project
	}
	rec.Parent = place.Record.Parent
	switch {
	case o.Root:
		rec.Parent = ""
	case o.Under && !place.Record.FloatShell && !place.Record.SpaceTab():
		rec.Parent = place.Record.ID
	}
	// A Claude tab counts before its first hook too, and without any set up.
	rec.ByAgent = holdsAgent(from.Record)
	by := cmp.Or(o.PlacedBy, ts.record.Now(agentBehind(from)))
	if by == from.Record.ID {
		by = place.Record.ID
	}
	rec.Placed = placedBy(by)
	if !o.Unowned {
		rec.OpenedBy = openerFor(from.Record)
		rec.OpenedFor = by
	}
	return ts.addFirst(rec, first, place.Record.ID, true)
}

// holdsAgent reports whether r's tab has an agent in it, or had.
func holdsAgent(r store.TabRecord) bool {
	return r.Kind == agentKind || r.Kind == "claude" || r.Claude != nil
}

// agentBehind is the tab of the agent whose doing a call from tab is, "" for the
// user's own. A shell an agent opened, or last typed a line in, is the agent's: it
// could otherwise do there as the user what it can't as itself. usersShell, which
// says who may answer for the user, is stricter: a shell opened from another of
// the user's is still theirs here.
func agentBehind(tab *Tab) string {
	r := tab.Record
	switch {
	case holdsAgent(r) && !r.FloatShell: // no plugin knows of one in a float's own shell
		return r.ID
	case r.Sent && r.SentBy != "":
		return r.SentBy
	case r.OpenedFor != "":
		return r.OpenedFor
	case r.OpenedBy != nil && r.OpenedBy.Plugin != "", holdsAgent(r):
		return r.ID
	case r.OpenedBy != nil && (r.ByAgent || r.OpenedBy.Session != "" || r.OpenedBy.Run != ""): // from before OpenedFor was kept
		return r.OpenedBy.Tab
	case r.ByAgent || r.Sent || r.Server != "" || r.PluginsOwn() || otherAgent(tab):
		return r.ID
	}
	return ""
}

// openerFor is r's session as a tab it opens notes it.
func openerFor(r store.TabRecord) *store.Opener {
	by := &store.Opener{Tab: r.ID}
	if r.Kind == agentKind {
		by.Run = r.Run
	} else if r.Claude != nil {
		by.Session = r.Claude.ID
	}
	return by
}

// openingRecord is the record of the tab o asks for, in cwd, and the command
// to start it with this once when that isn't the record's own (see startOnAgent).
func (ts *Tabs) openingRecord(o Opening, cwd string) (rec store.TabRecord, first []string, err error) {
	if o.Choice == nil && o.Kind != "claude" {
		rec, err = ts.newRecord(o.Kind, cwd, o.Name, o.Prompt, o.Argv)
		return rec, nil, err
	}
	rec = store.TabRecord{ID: newID(), Cwd: usableDir(cwd), Name: o.Name, Renamed: o.Name != ""}
	c := o.Choice
	if c == nil {
		pinned := ts.claudeChoice(o.Role)
		c = &pinned
	}
	if isClaude(c.Agent) {
		err = startOnClaude(&rec, *c, o.Role, nil, o.Prompt)
		return rec, nil, err
	}
	first, err = startOnAgent(&rec, *c, o.Role, o.Prompt)
	return rec, first, err
}

// saidPrompt is a prompt of others' words with what doesn't show taken out and said
// to be, but for the user's own in it. A command isn't changed: it's refused.
func saidPrompt(prompt string, own ...string) (string, error) {
	said := unseen.SaidBut(prompt, own...)
	if start := strings.TrimSpace(said); said != prompt && (strings.HasPrefix(start, "/") || strings.HasPrefix(start, "!")) {
		return "", fmt.Errorf("a prompt that's a command can't have characters in it that don't show, as the user couldn't see them. The first is %s: take them out", unseen.Where(prompt, said))
	}
	return said, nil
}

// OpenFor starts the tab o asks for from plugin (tab/open): right after tab
// after when that is in the bar, else at the end. A Claude tab with Resume
// runs `claude --resume <session>`, as the role a tab InOut knows of ran
// that session in (sessionRole), and has o.ClaudeArgs after its session.
// OpenedBy records the plugin, so it may close the tab. No window's focus
// moves.
func (ts *Tabs) OpenFor(plugin, after string, o Opening) (*Tab, error) {
	var err error
	if o.Prompt, err = saidPrompt(o.Prompt, o.Typed...); err != nil {
		return nil, err
	}
	rec, err := ts.newRecord(o.Kind, o.Cwd, o.Name, "", o.Argv)
	if err != nil {
		return nil, err
	}
	switch {
	case o.Kind == "claude" && o.Resume != "":
		// It carries on with what it had: no default model is given to it.
		rec.ClaudeSession, rec.Agent = o.Resume, ts.sessionsOwnClaude(o.Resume)
		rec.Role = ts.sessionRole(o.Resume)
		rec.ClaudeArgs = slices.Clone(o.ClaudeArgs)
		if shippedClaude().ModelIn(o.ClaudeArgs) == nil {
			rec.ClaudeArgs = append(ts.sessionModel(o.Resume), o.ClaudeArgs...)
		}
		role, _ := loadRole(rec.Role)
		rec.Argv, _ = resumeCommand(rec, role) // a Claude's doesn't fail
		if o.Prompt != "" {
			rec.Argv = append(rec.Argv, "--", o.Prompt)
		}
	case o.Kind == "claude":
		c := ts.claudeChoice(roles.Role{})
		if shippedClaude().ModelIn(o.ClaudeArgs) != nil { // the plugin's, in its arguments
			c.Model, c.ModelFrom = "", ""
		}
		if err := startOnClaude(&rec, c, roles.Role{}, o.ClaudeArgs, o.Prompt); err != nil {
			return nil, err
		}
	}
	rec.Group = o.Group
	rec.First = o.First
	rec.OpenedBy = &store.Opener{Plugin: plugin}
	rec.Placed = &store.Placed{How: store.PlacedPlugin, By: plugin, At: time.Now().UnixMilli()}
	if o.Resume != "" {
		rec.Reopened = ts.lastWith(o.Resume)
	}
	return ts.add(rec, after, false)
}

// lastWith is the tab that last had Claude session, "" for none InOut knows of. The
// one that resumes it carries on what was kept for that one.
func (ts *Tabs) lastWith(session string) string {
	for _, e := range ts.record.Conversations() {
		if e.Record.Conversation() == session {
			return e.Record.ID
		}
	}
	return ""
}

// sessionRole is the role of a tab InOut knows of that runs or ran Claude
// session (see tabOfSession), or "" for none. It is never the harness's role:
// that role may read every tab, so a plugin naming the harness's session must
// not get a tab with it.
func (ts *Tabs) sessionRole(session string) string {
	r, _ := ts.tabOfSession(session, func(r store.TabRecord) bool { return r.Role != "" && r.Role != roles.Harness })
	return r.Role
}

// tabOfSession is a tab InOut knows of (open, waiting to be brought back, or
// held aside) that runs or ran Claude session and is as ok says.
func (ts *Tabs) tabOfSession(session string, ok func(store.TabRecord) bool) (store.TabRecord, bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	runs := func(r store.TabRecord) bool {
		return (r.ClaudeSession == session || r.Resume == session || r.Claude != nil && r.Claude.ID == session) && ok(r)
	}
	for _, e := range ts.tabs {
		if runs(e.tab.Record) {
			return cloneRecord(e.tab.Record), true
		}
	}
	for _, m := range []map[string]store.TabRecord{ts.pending, ts.heldAside} {
		for _, r := range m {
			if runs(r) {
				return cloneRecord(r), true
			}
		}
	}
	return store.TabRecord{}, false
}

// sessionModel is the arguments that give Claude session the model chosen for
// it, from an open tab InOut knows runs or ran it. None is nil.
func (ts *Tabs) sessionModel(session string) []string {
	for _, t := range ts.List() {
		r := t.Record
		if r.ClaudeSession != session && r.Resume != session {
			continue
		}
		if args := shippedClaude().ModelIn(r.ClaudeArgs); args != nil {
			return args
		}
	}
	return nil
}

// sessionsOwnClaude is the person's own Claude that a tab InOut knows of runs
// or ran session with (see tabOfSession), nil for InOut's. Its model is left to
// the arguments (see sessionModel).
func (ts *Tabs) sessionsOwnClaude(session string) *agent.Choice {
	r, found := ts.tabOfSession(session, func(r store.TabRecord) bool { return ownClaude(r) && resumable(r) })
	if !found {
		return nil
	}
	return &agent.Choice{Agent: r.Agent.Agent, AgentFrom: r.Agent.AgentFrom}
}

// NewFloatShell starts a shell in cwd that belongs to project's float, or
// with project "" to the global one, and to no tab: it runs until A closes
// it, its program exits or its project is archived. A project that isn't
// there or is archived has none.
func (ts *Tabs) NewFloatShell(project, cwd string) (*Tab, error) {
	return ts.newFloatShell(project, cwd, nil, "")
}

// newFloatShell is NewFloatShell for one a session opens: by, nil when it's
// the user, may type in it and close it, and it's agent's doing.
func (ts *Tabs) newFloatShell(project, cwd string, by *store.Opener, agent string) (*Tab, error) {
	ts.mu.Lock()
	live := ts.projectLive
	ts.mu.Unlock()
	if project != "" && live != nil && !live(project) || ts.inArchived(project) {
		return nil, errShellProject
	}
	tab, err := ts.add(store.TabRecord{ID: newID(), Kind: "shell", Cwd: usableDir(cwd), Argv: ts.shellArgv(),
		ProjectID: project, FloatShell: true, OpenedBy: by, OpenedFor: agent, Placed: placedBy(agent)}, "", false)
	if err != nil {
		return nil, err
	}
	if ts.inArchived(project) {
		ts.Close(tab.Record.ID) // archived while it started, so nothing else closes it
		return nil, errShellProject
	}
	return tab, nil
}

// inArchived reports whether project is one that's archived, so a float's
// shell in it is to be closed.
func (ts *Tabs) inArchived(project string) bool {
	ts.mu.Lock()
	archived := ts.projectArchived
	ts.mu.Unlock()
	return project != "" && archived != nil && archived(project)
}

// errShellProject is why a shell doesn't open for a project.
var errShellProject = errors.New("that project is archived or has gone, so no shell opened")

// OpenPanel starts a plugin's panel: a tab of kind panel, out of the bar,
// with PanelOf of (panelOf: "<plugin id>/<panel id>", with "@<window>"
// for a per-window panel), running argv in dir with env
// added to its environment, and named title. The caller makes sure there
// isn't one already (findPanel).
func (ts *Tabs) OpenPanel(of, dir string, argv, env []string, title string) (*Tab, error) {
	if len(argv) == 0 {
		return nil, errors.New("a panel needs a program to run")
	}
	return ts.add(store.TabRecord{ID: newID(), Kind: "panel", Cwd: usableDir(dir), Argv: slices.Clone(argv),
		PanelOf: of, Env: slices.Clone(env), Name: title, Renamed: true}, "", false)
}

// Where findPanel found a panel's tab.
const (
	panelNone      = iota // nowhere: it isn't running
	panelListed           // listed, and returned
	panelPending          // Start hasn't reached its record yet
	panelHeldAside        // running, but its holder can't be spoken to
)

// findPanel is the tab of panel of (all of it, so a per-window panel's tab
// is only that window's), and where it was found. One that has been closed
// and is going doesn't count.
func (ts *Tabs) findPanel(of string) (*Tab, int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, e := range ts.tabs {
		if e.tab.Record.PanelOf == of && !e.hungUp {
			tab := e.tab
			return &tab, panelListed
		}
	}
	for _, r := range ts.pending {
		if r.PanelOf == of {
			return nil, panelPending
		}
	}
	for _, r := range ts.heldAside {
		if r.PanelOf == of {
			return nil, panelHeldAside
		}
	}
	return nil, panelNone
}

// floatLock is one owner's lock and how many OpenPin and OpenSpace calls
// hold it or are waiting for it. Both are kept under ts.mu.
type floatLock struct {
	mu    sync.Mutex
	users int
}

// lockFloat takes owner's lock, waiting for it if another call has it. unlock
// lets it go; the last to let go removes it, so asks for owners that never
// existed, or have gone, leave nothing behind.
func (ts *Tabs) lockFloat(owner string) (unlock func()) {
	ts.mu.Lock()
	l := ts.floatLocks[owner]
	if l == nil {
		l = &floatLock{}
		ts.floatLocks[owner] = l
	}
	l.users++
	ts.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		ts.mu.Lock()
		l.users--
		if l.users == 0 {
			delete(ts.floatLocks, owner)
		}
		ts.mu.Unlock()
	}
}

// add starts rec's program and lists it, named after its program unless
// renamed, right after tab after when that is listed (else at the end), and
// with family, after the run of tabs following it that descend from it.
//
// While its program starts, its record waits in pending, so a save (DetachAll's
// included) has it. A restart in that time keeps the tab for the next server;
// a CloseAll ends its program.
func (ts *Tabs) add(rec store.TabRecord, after string, family bool) (*Tab, error) {
	return ts.addFirst(rec, nil, after, family)
}

// addFirst is add for a tab whose program is started with the command first
// this once, when it isn't nil: rec keeps its own for any later start.
func (ts *Tabs) addFirst(rec store.TabRecord, first []string, after string, family bool) (*Tab, error) {
	ts.mu.Lock()
	if a := ts.tabs[after]; a != nil && rec.ProjectID == "" && rec.InBar() && a.tab.Record.InBar() {
		rec.ProjectID = a.tab.Record.ProjectID
	}
	ts.mu.Unlock()
	return ts.addInFirst(rec, first, after, family)
}

// addIn is add for a tab whose project is settled: one at the top level stays
// there, whatever project tab after is in.
func (ts *Tabs) addIn(rec store.TabRecord, after string, family bool) (*Tab, error) {
	return ts.addInFirst(rec, nil, after, family)
}

// addInFirst is addIn, with first as addFirst has it.
func (ts *Tabs) addInFirst(rec store.TabRecord, first []string, after string, family bool) (*Tab, error) {
	if !rec.Renamed && rec.Kind != agentKind { // which is named after its agent
		rec.Name = filepath.Base(rec.Argv[0])
	}
	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		return nil, errStopping
	}
	rec.Order = ts.nextOrderLocked()
	rec.Hints, rec.Crumb, rec.Aside, rec.About = nil, "", "", nil // a reopened tab's were the old program's
	if rec.Placed == nil {
		rec.Placed = &store.Placed{How: store.PlacedUnknown, At: time.Now().UnixMilli()}
	}
	if rec.Created == 0 {
		rec.Created = time.Now().Unix()
	}
	ts.giveEmojiLocked(&rec)
	ts.pending[rec.ID] = rec
	ts.mu.Unlock()
	launching := rec
	if first != nil {
		launching.Argv = first
	}
	var tm *term.Term
	var err error
	if first != nil {
		tm, err = ts.launch(launching, "")
	} else {
		tm, rec, err = ts.launchAgain(rec, "")
		if rec.Kind != launching.Kind { // a shell instead, which a server taking over has to know
			ts.mu.Lock()
			if p, ok := ts.pending[rec.ID]; ok {
				rec.Emoji = p.Emoji
				ts.pending[rec.ID] = rec
			}
			ts.mu.Unlock()
		}
	}
	if f := addLaunched.Load(); err == nil && f != nil {
		(*f)(rec.ID)
	}
	ts.mu.Lock()
	switch {
	case errors.Is(err, starting.ErrStuck) && ts.detaching:
		// macOS held it up until this server had to go: it's still in
		// pending, so the next one starts it.
		ts.mu.Unlock()
		return nil, errLeftRunning
	case err != nil:
		delete(ts.pending, rec.ID)
		ts.mu.Unlock()
		ts.markDirty() // a save while it started may have it
		return nil, err
	case ts.closed && ts.detaching:
		// DetachAll came while it started: leave its program running and
		// its record in pending, which DetachAll saves for the next server.
		ts.mu.Unlock()
		tm.Detach()
		return nil, errLeftRunning
	case ts.closed:
		delete(ts.pending, rec.ID)
		ts.mu.Unlock()
		tm.Close() // nobody will save or show it
		return nil, errStopping
	}
	rec.Emoji = ts.pending[rec.ID].Emoji // icons may have been turned on meanwhile
	delete(ts.pending, rec.ID)
	e := ts.insertLocked(rec, tm, true) // its program was just started
	e.tab.NewSession = isNewSession(rec) && e.resumedAt.IsZero() && e.agentResumedAt.IsZero()
	if a := ts.tabs[after]; a != nil && a.tab.Record.InBar() && rec.InBar() {
		order := ts.barLocked()
		at := slices.IndexFunc(order, func(e *entry) bool { return e == a }) + 1
		if family {
			at = familyEnd(order, at-1, rec.ID)
		}
		ts.moveLocked(rec.ID, at)
	}
	tab := e.tab
	ts.mu.Unlock()
	ts.started(e)
	ts.markDirty()
	return &tab, nil
}

var errStopping = errors.New("the server is stopping")

// errLeftRunning is the errStopping of a tab the next server lists: its
// program did start, or that server starts it.
var errLeftRunning = fmt.Errorf("%w", errStopping)

// addLaunched lets tests hold add once its tab's program has started and
// before it looks at whether the tabs closed meanwhile. Nil outside tests.
var addLaunched atomic.Pointer[func(id string)]

// familyEnd is the position in order just past the tab at i and the run of
// tabs straight after it that descend from it, leaving out tab skip (the one
// being placed, which is at the end).
func familyEnd(order []*entry, i int, skip string) int {
	family := map[string]bool{order[i].tab.Record.ID: true}
	at := i + 1
	for ; at < len(order); at++ {
		r := order[at].tab.Record
		if r.ID == skip || !family[r.Parent] {
			break
		}
		family[r.ID] = true
	}
	return at
}

// nextOrderLocked is an Order after every tab's, including those Start
// hasn't reached and those held aside. ts.mu must be held.
func (ts *Tabs) nextOrderLocked() int {
	next := 0
	for _, e := range ts.tabs {
		next = max(next, e.tab.Record.Order+1)
	}
	for _, r := range ts.pending {
		next = max(next, r.Order+1)
	}
	for _, r := range ts.heldAside {
		next = max(next, r.Order+1)
	}
	return next
}

// giveEmojiLocked gives r, a tab in the bar with no emoji, one of its own, and
// reports whether it did: not with tab icons off. ts.mu must be held.
func (ts *Tabs) giveEmojiLocked(r *store.TabRecord) bool {
	icons := ts.cfg().TabIcons
	if !r.InBar() || r.Emoji != "" || icons == "off" {
		return false
	}
	if icons == "symbols" {
		r.Emoji = emoji.PickForSymbol(ts.emojiUsedLocked(), ts.rand())
	} else {
		r.Emoji = emoji.Pick(ts.emojiUsedLocked(), ts.rand())
	}
	return true
}

// giveEmoji gives every tab in the bar that has no emoji one, for tab icons
// having been turned on since it opened.
func (ts *Tabs) giveEmoji() {
	var changed []string
	ts.mu.Lock()
	for _, e := range ts.barLocked() {
		if ts.giveEmojiLocked(&e.tab.Record) {
			changed = append(changed, e.tab.Record.ID)
		}
	}
	for _, waiting := range []map[string]store.TabRecord{ts.pending, ts.heldAside} {
		for id, r := range waiting {
			if ts.giveEmojiLocked(&r) {
				waiting[id] = r
				changed = append(changed, id)
			}
		}
	}
	ts.mu.Unlock()
	for _, id := range changed {
		ts.events.push(Event{EventChanged, id})
	}
	if len(changed) > 0 {
		ts.markDirty()
	}
}

// emojiUsedLocked is the emoji every listed tab has, those Start hasn't
// reached and those held aside included. ts.mu must be held.
func (ts *Tabs) emojiUsedLocked() map[string]bool {
	used := map[string]bool{}
	for _, e := range ts.tabs {
		used[e.tab.Record.Emoji] = true
	}
	for _, r := range ts.pending {
		used[r.Emoji] = true
	}
	for _, r := range ts.heldAside {
		used[r.Emoji] = true
	}
	return used
}

// emojiSeed seeds the source for picking emoji. Tests fix it.
var emojiSeed = func() int64 { return time.Now().UnixNano() }

// rand is the source for picking emoji, made on first use. ts.mu must be held.
func (ts *Tabs) rand() *mrand.Rand {
	if ts.emojiRand == nil {
		ts.emojiRand = mrand.New(mrand.NewSource(emojiSeed()))
	}
	return ts.emojiRand
}

// insertLocked lists a tab. ts.mu must be held; call started after unlocking.
func (ts *Tabs) insertLocked(rec store.TabRecord, tm *term.Term, launched bool) *entry {
	if launched {
		newRun(&rec)
	}
	e := &entry{tab: Tab{Record: rec, Term: tm, LastOutput: time.Now()}, redrawn: time.Now(), leftHalf: rec.Replacing != "", stop: make(chan struct{}), done: make(chan struct{})}
	if launched {
		e.resumedLocked(rec)
	}
	ts.savedRepoLocked(&e.tab)
	ts.tabs[rec.ID] = e
	return e
}

// resumedLocked notes when rec's program, just started, was if it carries on a
// conversation. ts.mu must be held.
func (e *entry) resumedLocked(rec store.TabRecord) {
	if resumesClaude(rec) {
		e.resumedAt = time.Now()
	}
	e.agentResumedAt = time.Time{}
	if c := agentConversation(rec); c != "" && agentIn(rec).Resumes(rec.Argv, c) {
		e.agentResumedAt = time.Now()
	}
}

// savedRepoLocked gives a tab the colour of the repo it was saved with, if it
// was in one, so it and its project aren't in no repo until git answers. ts.mu
// must be held.
func (ts *Tabs) savedRepoLocked(tab *Tab) {
	if tab.Record.Repo != "" && ts.hasColourLocked(tab.Record.Repo) {
		tab.Colour, _ = ts.colours.For(tab.Record.Repo)
		tab.RepoGit = true
	}
}

// hasColourLocked reports whether dir has a colour, as only a repo's root
// does. ts.mu must be held.
func (ts *Tabs) hasColourLocked(dir string) bool {
	ts.readColoursLocked()
	return slices.Contains(ts.colours.Roots(), dir)
}

// readColoursLocked reads repos.json the first time. ts.mu must be held.
func (ts *Tabs) readColoursLocked() {
	ts.coloursOnce.Do(func() { ts.colours = repos.Load(paths.ReposFile()) })
}

// started watches a newly listed tab and announces it.
func (ts *Tabs) started(e *entry) {
	go ts.watch(e)
	ts.events.push(Event{EventAdded, e.tab.Record.ID})
	ts.mu.Lock()
	c := e.tab.Record.Claude // a hook may already be writing it
	running := c != nil && c.PID != 0 || e.tab.Record.Kind == "claude"
	tm := e.tab.Term
	ts.mu.Unlock()
	ts.programs.note(tm)
	if tm != nil {
		tm.AnswerSignal(true)
	}
	if running {
		ts.checkClaudes() // reattached after a restart with its Claude running, or one whose hooks may be lost
	}
}

// Close hangs up the tab's program, and its float's. The tab goes once the
// program exits. A notes editor that has only just started is first given
// time to take what was typed at it (see hangUpNotes).
func (ts *Tabs) Close(id string) { ts.CloseFor(id, "") }

// CloseFor is Close, with why for the tab history and the permanent record.
// The first reason given stands.
func (ts *Tabs) CloseFor(id, why string) {
	ts.mu.Lock()
	var unlisted []string
	for rid := range ts.returning { // one still coming back is closed by restore
		if r := ts.pending[rid]; !r.Closing && (rid == id || r.FloatOf == id) {
			r.Closing, r.ClosingWhy = true, why
			ts.pending[rid] = r
			unlisted = append(unlisted, rid)
		}
	}
	replacing := false
	var terms []*term.Term
	notes := map[*entry]*term.Term{}
	for _, e := range ts.tabs {
		if e.tab.Record.ID == id || e.tab.Record.FloatOf == id {
			if e.nextServers { // which closes it, as this one has no program of it
				e.tab.Record.Closing, e.tab.Record.ClosingWhy = true, why
			}
			e.hungUp = true
			replacing = replacing || e.tab.Record.Replacing != ""
			e.tab.Record.Replacing = "" // closed, so not to be started again
			if e.why == "" {
				e.why = why
			}
			ts.leaveLocked(e)
			if e.restart != nil {
				e.restart.closed = true // A closed it: no restart when it exits
			}
			if runsNotes(e.tab.Record) {
				notes[e] = e.tab.Term
			} else {
				terms = append(terms, e.tab.Term)
			}
		}
	}
	ts.mu.Unlock()
	for _, rid := range unlisted {
		ts.events.push(Event{EventRemoved, rid})
	}
	if replacing {
		ts.save() // now, or a server killed before the next save has it back
	} else if len(unlisted) > 0 {
		ts.markDirty()
	}
	for e, tm := range notes {
		go ts.hangUpNotes(e, tm)
	}
	for _, tm := range terms {
		tm.Close()
	}
}

// closeOrphanFloats closes the floats whose owner is neither listed nor held
// aside: the owner's program exited while no server ran, or couldn't be
// brought back.
func (ts *Tabs) closeOrphanFloats() {
	ts.mu.Lock()
	var orphans []string
	for id, e := range ts.tabs {
		owner := e.tab.Record.FloatOf
		if owner == "" || ts.tabs[owner] != nil {
			continue
		}
		if _, held := ts.heldAside[owner]; !held {
			orphans = append(orphans, id)
		}
	}
	ts.mu.Unlock()
	for _, id := range orphans {
		ts.Close(id)
	}
}

// Rename names the tab. An empty name goes back to naming it after its program.
func (ts *Tabs) Rename(id, name string) {
	rename := func(r *store.TabRecord) bool {
		r.Name, r.Renamed = name, name != ""
		return true
	}
	if ts.updateReturning(id, rename) {
		return
	}
	ts.update(id, rename)
}

// updateReturning is update for a tab still to be brought back, whose
// pending record restore takes the change from. It reports false when id
// isn't one.
func (ts *Tabs) updateReturning(id string, change func(*store.TabRecord) bool) bool {
	ts.mu.Lock()
	if !ts.returning[id] {
		ts.mu.Unlock()
		return false
	}
	r := ts.pending[id]
	change(&r)
	ts.pending[id] = r
	ts.mu.Unlock()
	ts.events.push(Event{EventChanged, id})
	ts.markDirty()
	return true
}

// Move puts the tab at position to in List's order, counting tabs in the bar
// (floats and panels are never shown in a row of tabs, so never moved). The
// listed tabs swap Order values among themselves, so records Start hasn't
// reached, those held aside, floats and panels keep their places. One still
// to be brought back is placed among those too, as Listed gives them.
func (ts *Tabs) Move(id string, to int) {
	ts.mu.Lock()
	switch e := ts.tabs[id]; {
	case ts.comingLocked(id) && ts.pending[id].InBar():
		ts.moveReturningLocked(id, to)
	case e != nil && e.tab.Record.InBar():
		ts.moveLocked(id, to)
	default:
		ts.mu.Unlock()
		return
	}
	ts.mu.Unlock()
	ts.events.push(Event{EventChanged, id})
	ts.markDirty()
}

// MoveToProject puts tab id, and every tab under it in the same project
// (see family), in project ("" is the top level), and returns the ids moved
// (none if there is no such tab). The tab keeps its parent, so one moved
// out of its parent's project sits at the root of its new one (see
// treeOrder) and goes back under its parent if it returns. by is the tab of
// the agent that moves them, "" for the user.
func (ts *Tabs) MoveToProject(id, project, by string) []string {
	ts.mu.Lock()
	if ts.tabs[id] == nil && !ts.comingLocked(id) {
		ts.mu.Unlock()
		return nil
	}
	records := make([]store.TabRecord, 0, len(ts.tabs))
	for _, e := range ts.tabs {
		records = append(records, e.tab.Record)
	}
	for rid := range ts.returning {
		if ts.comingLocked(rid) {
			records = append(records, ts.pending[rid])
		}
	}
	slices.SortFunc(records, byOrder)
	moving := family(records, id)
	var moved []string
	for _, r := range records {
		if !moving[r.ID] || r.ProjectID == project {
			continue
		}
		// With the project, so whoever is told of one is told of both.
		placed := placedBy(by)
		if placed.How == store.PlacedStarted {
			placed.How, placed.Was = store.PlacedMoved, r.ProjectID
		}
		placed = placedAfter(r.Placed, placed)
		if e := ts.tabs[r.ID]; e != nil {
			e.tab.Record.ProjectID, e.tab.Record.Placed = project, placed
		} else {
			r.ProjectID, r.Placed = project, placed
			ts.pending[r.ID] = r
		}
		moved = append(moved, r.ID)
	}
	ts.mu.Unlock()
	for _, m := range moved {
		ts.events.push(Event{EventChanged, m})
	}
	if len(moved) > 0 {
		ts.markDirty()
	}
	return moved
}

// family is tab id and the tabs under it, among records, that are in the
// same project as their parent: what moves with it. A tab whose parent is
// in another project (one moved on its own, or put in a project by the
// upgrade) stays where it is, and so do the tabs under it.
func family(records []store.TabRecord, id string) map[string]bool {
	projectOf := map[string]string{}
	for _, r := range records {
		projectOf[r.ID] = r.ProjectID
	}
	in := map[string]bool{id: true}
	for grew := true; grew; {
		grew = false
		for _, r := range records {
			if !in[r.ID] && in[r.Parent] && r.ProjectID == projectOf[r.Parent] {
				in[r.ID], grew = true, true
			}
		}
	}
	return in
}

// treeOrder is the bar tabs of project ("" for the top level) in tree
// order: a project's forum (at the top level the harness) pinned first at
// the root, then its board, then the tabs opened to be first (First, an
// Ask) at the root in Order, then the roots (the main agent, whose Key is
// "main", or at the top level the harness, first, then tabs with no parent
// in Order, then orphans whose parent is closed or in another project),
// each followed by its children, depth first, in Order.
func treeOrder(list []store.TabRecord, project string) []store.TabRecord {
	var in []store.TabRecord
	have := map[string]bool{}
	for _, r := range list {
		if r.InBar() && r.ProjectID == project {
			in = append(in, r)
			have[r.ID] = true
		}
	}
	slices.SortFunc(in, byOrder)
	children := map[string][]store.TabRecord{}
	var roots, orphans, forum, boards, notes, first []store.TabRecord
	for _, r := range in {
		switch {
		case project != "" && r.Kind == "forum" && len(forum) == 0:
			forum = append(forum, r) // pinned first, before the main agent
		case project != "" && r.Kind == "board" && len(boards) == 0:
			boards = append(boards, r) // right after the forum
		case r.Kind == "notes" && len(notes) == 0:
			notes = append(notes, r) // after both, and at the top level after the harness
		case project == "" && r.Role == roles.Harness:
			forum = append([]store.TabRecord{r}, forum...) // pinned first at the top level
		case r.First:
			first = append(first, r)
		case r.Key == "main":
			roots = append([]store.TabRecord{r}, roots...)
		case r.Parent == "":
			roots = append(roots, r)
		case !have[r.Parent]:
			orphans = append(orphans, r)
		default:
			children[r.Parent] = append(children[r.Parent], r)
		}
	}
	out := make([]store.TabRecord, 0, len(in))
	seen := map[string]bool{}
	var walk func(r store.TabRecord)
	walk = func(r store.TabRecord) {
		if seen[r.ID] {
			return
		}
		seen[r.ID] = true
		out = append(out, r)
		for _, c := range children[r.ID] {
			walk(c)
		}
	}
	for _, r := range slices.Concat(forum, boards, notes, first, roots, orphans) {
		walk(r)
	}
	// Tabs that are each other's parents are reached from no root.
	for _, r := range in {
		walk(r)
	}
	return out
}

// treeDepths is how far under its project's root each tab of order (a
// project's tabs in treeOrder) sits: 0 at the root, which the main agent
// and orphans always are.
func treeDepths(order []store.TabRecord) map[string]int {
	depth := map[string]int{}
	for _, r := range order {
		d := 0
		if pd, ok := depth[r.Parent]; ok && r.Key != "main" && r.Kind != "forum" && r.Kind != "board" && r.Kind != "notes" && !r.First {
			d = pd + 1
		}
		depth[r.ID] = d
	}
	return depth
}

// barLocked is the listed tabs in the bar (not floats or panels), by
// Order. ts.mu must be held.
func (ts *Tabs) barLocked() []*entry {
	return slices.DeleteFunc(ts.ordered(), func(e *entry) bool { return !e.tab.Record.InBar() })
}

// moveLocked is Move for a listed tab in the bar. ts.mu must be held.
func (ts *Tabs) moveLocked(id string, to int) {
	order := ts.barLocked()
	values := make([]int, len(order))
	for i, e := range order {
		values[i] = e.tab.Record.Order
	}
	from := slices.IndexFunc(order, func(e *entry) bool { return e.tab.Record.ID == id })
	moving := order[from]
	order = slices.Delete(order, from, from+1)
	to = min(max(to, 0), len(order))
	order = slices.Insert(order, to, moving)
	for i, e := range order {
		e.tab.Record.Order = values[i]
	}
}

// moveReturningLocked is Move for a tab in the bar still to be brought back.
// ts.mu must be held.
func (ts *Tabs) moveReturningLocked(id string, to int) {
	var order []store.TabRecord
	for _, e := range ts.barLocked() {
		order = append(order, e.tab.Record)
	}
	for rid := range ts.returning {
		if r := ts.pending[rid]; r.InBar() && !r.Closing {
			order = append(order, r)
		}
	}
	slices.SortFunc(order, byOrder)
	values := make([]int, len(order))
	for i, r := range order {
		values[i] = r.Order
	}
	from := slices.IndexFunc(order, func(r store.TabRecord) bool { return r.ID == id })
	moving := order[from]
	order = slices.Delete(order, from, from+1)
	order = slices.Insert(order, min(max(to, 0), len(order)), moving)
	for i, r := range order {
		if e := ts.tabs[r.ID]; e != nil {
			e.tab.Record.Order = values[i]
		} else {
			p := ts.pending[r.ID]
			p.Order = values[i]
			ts.pending[r.ID] = p
		}
	}
}

// SetLastUser records who last used the tab.
func (ts *Tabs) SetLastUser(id, user string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		e.tab.LastUser = user
	}
}

// Get returns a copy of the tab, or nil if there is no such tab.
func (ts *Tabs) Get(id string) *Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	if e == nil {
		return nil
	}
	tab := e.tab
	return &tab
}

// Listed is what a window is sent: every tab, and those still to be brought
// back after a restart, which have only their Record. Without them a window
// would take the tab it's on as gone. Panels come back with their plugin, and
// one closed before it was back is left out.
func (ts *Tabs) Listed() []*Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []*Tab
	for _, e := range ts.tabs {
		tab := e.tab
		out = append(out, &tab)
	}
	for id := range ts.returning {
		if ts.comingLocked(id) {
			tab := &Tab{Record: ts.pending[id], Returning: true}
			ts.savedRepoLocked(tab)
			out = append(out, tab)
		}
	}
	slices.SortFunc(out, func(a, b *Tab) int { return byOrder(a.Record, b.Record) })
	return out
}

// listedRecord is the record of tab id, if it's one of Listed.
func (ts *Tabs) listedRecord(id string) (store.TabRecord, bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		return e.tab.Record, true
	}
	return ts.pending[id], ts.comingLocked(id)
}

// comingLocked is whether tab id is still to be brought back, and hasn't been
// closed meanwhile. ts.mu must be held.
func (ts *Tabs) comingLocked(id string) bool {
	return ts.returning[id] && !ts.pending[id].Closing
}

// isReturning reports whether tab id is still to be brought back.
func (ts *Tabs) isReturning(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.comingLocked(id)
}

// isMoving reports whether tab id is listed and its program is out of reach
// until its holder answers.
func (ts *Tabs) isMoving(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	return e != nil && e.tab.Moving
}

// someReturning reports whether any tab is still to be brought back.
func (ts *Tabs) someReturning() bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for id := range ts.returning {
		if ts.comingLocked(id) {
			return true
		}
	}
	return false
}

// List returns copies of every tab, by Order.
func (ts *Tabs) List() []*Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []*Tab
	for _, e := range ts.ordered() {
		tab := e.tab
		out = append(out, &tab)
	}
	return out
}

// ordered is the entries by Order. ts.mu must be held.
func (ts *Tabs) ordered() []*entry {
	out := make([]*entry, 0, len(ts.tabs))
	for _, e := range ts.tabs {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b *entry) int { return byOrder(a.tab.Record, b.tab.Record) })
	return out
}

func byOrder(a, b store.TabRecord) int {
	if a.Order != b.Order {
		return a.Order - b.Order
	}
	if a.ID < b.ID {
		return -1
	}
	if a.ID > b.ID {
		return 1
	}
	return 0
}

// leaving says this server is to let go of its tabs, as DetachAll does: from
// here one whose program is lost is left to the next server.
func (ts *Tabs) leaving() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if !ts.closed {
		ts.detaching = true
	}
}

func (ts *Tabs) isLeaving() bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.detaching
}

// DetachAll lets go of every tab without stopping its program, for a server
// restart: the next server reattaches to the holders. It waits for Start to
// finish the record it is on, saves tabs.json (with any records Start
// hadn't reached, and any new tab whose program is still starting), and the
// Tabs is finished with afterwards.
func (ts *Tabs) DetachAll() {
	ts.leaving()
	if !ts.beginClosing() {
		return
	}
	ts.mu.Lock()
	entries := ts.ordered()
	ts.mu.Unlock()
	for _, e := range entries {
		close(e.stop)
		ts.mu.Lock()
		tm := e.tab.Term
		ts.mu.Unlock()
		// Let go of the holder before waiting for watch: a holder that has
		// stopped reading leaves watch (asking it for Info) waiting on the
		// connection, and closing the connection ends that wait.
		tm.Detach()
		<-e.done
		ts.mu.Lock()
		if e.tab.Term != tm { // watch reconnected meanwhile
			tm = e.tab.Term
			ts.mu.Unlock()
			tm.Detach()
		} else {
			ts.mu.Unlock()
		}
		m := tm.Modes() // a change watch hadn't seen yet
		ts.mu.Lock()
		e.tab.Record.Modes = m
		ts.mu.Unlock()
	}
	ts.save()
	ts.mu.Lock()
	ts.tabs, ts.handedOver = map[string]*entry{}, true
	ts.mu.Unlock()
	ts.events.stop()
}

// CloseAll hangs up every tab's program and waits up to 3 s for them to
// exit. Each tab is removed as its program exits, so nothing is restored
// next time: this is for quitting InOut, not for the Mac shutting down.
// Those Start hadn't reached go too, as their programs run already. Only a
// record with no program running, and one whose holder can't be spoken to,
// is still saved.
func (ts *Tabs) CloseAll() {
	if !ts.beginClosing() {
		return
	}
	ts.attachWaiting()
	ts.mu.Lock()
	entries := ts.ordered()
	ts.mu.Unlock()
	for _, e := range entries {
		ts.CloseFor(e.tab.Record.ID, whyQuit)
	}
	deadline := time.Now().Add(closeAllWait)
	for len(ts.List()) > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	// A tab is unlisted before why it closed is written down.
	written := time.After(closeAllWait)
	for _, e := range entries {
		if ts.Get(e.tab.Record.ID) != nil {
			continue // its program didn't exit, so the next server has it
		}
		select {
		case <-e.done:
		case <-written:
		}
	}
	ts.save()
	ts.events.stop()
}

// beginClosing marks the Tabs closed (no new tabs, no timed saves), then
// waits for Start to finish the record it is on, and any macOS held up. It reports false if the
// Tabs was already closed.
func (ts *Tabs) beginClosing() bool {
	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		return false
	}
	ts.closed = true
	close(ts.finished)
	if ts.saveTimer != nil {
		ts.saveTimer.Stop()
		ts.saveTimer = nil
	}
	ts.mu.Unlock()
	ts.startMu.Lock()
	ts.startMu.Unlock()
	return true
}

func (ts *Tabs) isClosed() bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.closed
}

// update changes a tab's record; when change reports a change, it sends
// "changed" and saves.
func (ts *Tabs) update(id string, change func(*store.TabRecord) bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && change(&e.tab.Record)
	ts.mu.Unlock()
	if changed {
		ts.events.push(Event{EventChanged, id})
		ts.markDirty()
	}
}

// setDraft keeps in tab id's record whether it holds something A typed and
// didn't send, or an agent left there. Either way something has been typed in
// it. Windows aren't sent it, so no event goes with it.
func (ts *Tabs) setDraft(id string, on bool) { ts.markDraft(id, on, false) }

// leaveDraft is setDraft for text a session leaves in tab id without Enter.
// Added to something A typed, it's still A's.
func (ts *Tabs) leaveDraft(id string) { ts.markDraft(id, true, true) }

func (ts *Tabs) markDraft(id string, on, left bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e != nil && left && e.tab.Record.Draft {
		left = e.tab.Record.DraftLeft
	}
	changed := e != nil && (e.tab.Record.Draft != on || e.tab.Record.DraftLeft != left)
	if e != nil {
		e.typedIn = true
		if on {
			e.tab.Typed = time.Now()
		}
	}
	if changed {
		e.tab.Record.Draft, e.tab.Record.DraftLeft = on, left
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
}

// keyed notes that A has just pressed a key in tab id.
func (ts *Tabs) keyed(id string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		e.tab.Keyed = time.Now()
		e.tab.Record.OutputAt = time.Now().Unix()
	}
}

// userIn keeps whether the user has pressed a key in tab id since a session last ran
// something there (pressHeld).
func (ts *Tabs) userIn(id string, on bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && e.tab.Record.UserIn != on
	if changed {
		e.tab.Record.UserIn = on
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
}

func (ts *Tabs) setDraftTaken(id string, taken bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		e.tab.DraftTaken = taken
	}
}

// watch follows one tab's Term until stop is closed or the tab goes.
func (ts *Tabs) watch(e *entry) {
	defer close(e.done)
	id, tm := e.tab.Record.ID, e.tab.Term
	ts.mu.Lock()
	if e.repoFor == "" && e.tab.Record.Repo != "" {
		e.repoFor = e.tab.Record.Cwd // as they were saved
	}
	ts.mu.Unlock()
	go ts.refreshRepo(id) // git can be slow; never on this goroutine
	tick := time.NewTicker(infoEvery)
	defer tick.Stop()
	ticks, changed := 0, time.Now()
	for {
		select {
		case <-e.stop:
			return
		case <-tm.Changed():
			changed = time.Now()
			ts.outputAt(e, changed)
			ts.readSignal(id)
			ts.readShell(id, tm)
			ts.events.push(Event{EventOutput, id})
			ts.saveModes(id, tm)
		case <-tm.InputLost():
			ts.events.push(Event{EventInputLost, id})
		case code := <-tm.Exited():
			if next, ok := ts.restartAfterExit(id); ok {
				tm = next // a reload ended the program to start it again
				continue
			}
			if next, ok := ts.shellInstead(id, code); ok {
				tm = next // it couldn't carry on its conversation
				continue
			}
			if next, ok := ts.startAfterCut(id, tm, code); ok {
				tm = next // something ended it as it started
				continue
			}
			ts.exited(id, exitedWith(code))
			return
		case <-tm.Detached():
			next, ok := ts.reconnect(id, tm)
			if !ok {
				return
			}
			tm = next
		case <-tick.C:
			tm.ForgetPast()
			if ticks++; infoDue(ticks, time.Since(changed) >= ts.quietAfter) {
				ts.looks.Add(1)
				ts.refreshInfo(id, tm)
			} else {
				go ts.refreshFacts(id, false)
				go ts.refreshRepo(id) // git may be due to be asked again
			}
		}
	}
}

// wasLeftHalf is whether an earlier server ended tab id's program and this
// one hasn't seen to it yet.
func (ts *Tabs) wasLeftHalf(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	return e != nil && e.leftHalf
}

// redrawFor is how long after InOut lists, reloads, resizes or recolours a
// tab, or tells it that it is shown, its output may be what was there already
// or the program drawing itself again.
const redrawFor = 15 * time.Second

// redrawing notes that tab id's program may be about to draw itself again.
func (ts *Tabs) redrawing(id string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		e.redrawn = time.Now()
	}
}

// lastUse is when tab id's program last wrote anything of its own, or
// something was last typed in it.
func (ts *Tabs) lastUse(id string) time.Time {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	if e == nil {
		return time.Now()
	}
	if at := e.tab.Record.OutputAt; at != 0 {
		return time.Unix(at, 0)
	}
	return e.tab.LastOutput
}

// outputAt records that e's screen changed at t, for list's idle time. The
// first thing a program writes counts as use, as nothing else is known yet.
func (ts *Tabs) outputAt(e *entry, t time.Time) {
	ts.mu.Lock()
	e.tab.LastOutput = t
	if e.tab.Record.OutputAt == 0 || t.Sub(e.redrawn) > redrawFor {
		e.tab.Record.OutputAt = t.Unix() // saved with the next change
	}
	ts.mu.Unlock()
}

// saveModes saves the term's modes when they have changed; they only change
// with output, so this runs on each Changed signal.
func (ts *Tabs) saveModes(id string, tm *term.Term) {
	m := tm.Modes()
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && e.tab.Term == tm && !reflect.DeepEqual(e.tab.Record.Modes, m)
	if changed {
		e.tab.Record.Modes = m
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
}

// refreshInfo picks up the program's name (unless the tab was renamed) and
// folder, whether something other than the tab's program has the pty, and
// the command line of whatever has it, cut down as ranCommand has it.
func (ts *Tabs) refreshInfo(id string, tm *term.Term) {
	ts.checkSaid(id)
	pid, name, cwd := tm.Info()
	busy := pid != 0 && pid != tm.ProgramPID()
	// A process that has gone since Info answered has no arguments to read,
	// so the tab shows its own program rather than nothing.
	args := proc.Args(pid)
	ran := ""
	if busy {
		ran = ranCommand(args)
	}
	free := pid != 0 && !busy && shellFree(args, tm.Modes())
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := false
	if e != nil && !e.typedIn && (e.tab.Record.LastRan == "" || e.tab.Record.RanBefore != "") {
		ran = "" // what a shell runs as it starts isn't the user's
	}
	if e != nil && e.tab.Term == tm {
		if args == nil {
			args = e.tab.Record.Argv
		}
		command := ranCommand(args) // a plugin can be sent it, and keep it
		changed = e.tab.Busy != busy || e.tab.Command != command
		e.tab.Busy, e.tab.Command = busy, command
	}
	over := e != nil && e.tab.Term == tm && e.ranIdleLocked(free)
	ts.mu.Unlock()
	if changed {
		ts.events.push(Event{EventChanged, id})
	}
	ts.update(id, func(r *store.TabRecord) bool {
		changed := over && r.Ran != nil && !r.Ran.Ended
		if changed {
			r.Ran = nil
		}
		name := name
		if r.Kind == agentKind {
			name = agentIn(*r).Name() // the program it runs may only be a node
		}
		if name != "" && !r.Renamed && !r.Asleep && r.Name != name {
			r.Name, changed = name, true
		}
		if cwd != "" && r.Cwd != cwd && !r.Asleep { // its program is only the one that waits
			r.Cwd, changed = cwd, true
		}
		// A shell that marks its commands has said what ran (readShell), but
		// not what runs in another shell inside it.
		if run := r.Ran; run != nil && (run.Ended || run.Command != "") {
			ran = run.Command
		}
		if ran != "" && r.Kind == "shell" && (r.LastRan != ran || r.RanBefore != "") {
			r.LastRan, r.RanBefore, changed = ran, "", true
		}
		return changed
	})
	go ts.refreshRepo(id)
	go ts.refreshFacts(id, false)
}

// factsPlace is how refreshFacts looks for a folder's checkout: gitPlaceOf,
// unless a test holds the refresh there.
var factsPlace = gitPlaceOf

// recordLookEvery is how often a tab with no record file found yet has the
// decisions folder searched for one.
const recordLookEvery = 10 * time.Second

// refreshFacts works out the tab's git branch and its Claude session's
// record from the decisions plugin, and tells the windows when either
// changed. It reads files, so callers run it on its own goroutine with
// ts.mu released; one read per tab runs at a time. The record file's mod
// time is checked each time and the file read only when it changed; with no
// file known the folder is searched at most every recordLookEvery, unless
// force says the plugin has just written. A record that can't be read
// leaves the last good one.
func (ts *Tabs) refreshFacts(id string, force bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return
	}
	if e.factsBusy {
		// One read at a time: a forced one is run again when this ends.
		e.factsForce = e.factsForce || force
		ts.mu.Unlock()
		return
	}
	e.factsBusy = true
	busy := e
	r := e.tab.Record
	cwd, session := r.Cwd, r.ClaudeSession
	if r.Claude != nil && r.Claude.ID != "" {
		session = r.Claude.ID
	}
	path, mod, look := e.recordPath, e.recordMod, e.recordLook
	auto := e.auto
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		busy.factsBusy = false
		again := busy.factsForce
		busy.factsForce = false
		ts.mu.Unlock()
		if again {
			ts.refreshFacts(id, true)
		}
	}()

	place := factsPlace(cwd)
	branch := place.branch
	ts.keepTree(id, cwd, place.worktree())
	auto = auto.refresh(ts.autoPath(r))
	shown := auto.shownFor(session)
	if session == "" || (path != "" && filepath.Base(path) != "session-"+session+".json") {
		path, mod = "", time.Time{} // another session's file, or none
	}
	var info os.FileInfo
	if path != "" {
		var err error
		if info, err = os.Stat(path); err != nil {
			path, mod, info = "", time.Time{}, nil
		}
	}
	now := time.Now()
	if path == "" && session != "" && (force || now.Sub(look) >= recordLookEvery) {
		path, look = findRecord(decisionsDir(), session), now
		info = nil
		if path != "" {
			info, _ = os.Stat(path)
		}
	}
	var rec *protocol.SessionRecord
	read := false
	if info != nil && !info.ModTime().Equal(mod) {
		if got, err := readRecord(path); err == nil {
			rec, read, mod = got, true, info.ModTime()
		}
	}

	ts.mu.Lock()
	e = ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return
	}
	changed := e.tab.Branch != branch
	e.tab.Branch = branch
	switch {
	case read:
		changed = changed || !reflect.DeepEqual(e.tab.Session, rec)
		e.tab.Session = rec
	case session == "" || path == "":
		changed = changed || e.tab.Session != nil
		e.tab.Session = nil
	}
	e.recordPath, e.recordMod, e.recordLook = path, mod, look
	e.auto = auto
	changed = changed || !reflect.DeepEqual(e.tab.Auto, shown)
	e.tab.Auto = shown
	ts.mu.Unlock()
	if changed {
		ts.events.push(Event{EventChanged, id})
	}
}

// refreshRepo works out the tab's repo and its colour when the tab's
// folder isn't the one they were last worked out for. Running git is slow, so
// callers run this on its own goroutine, never the tab's watch; one lookup per
// tab runs at a time, and the answer is kept per folder.
func (ts *Tabs) refreshRepo(id string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil || e.repoBusy || e.tab.Record.Cwd == "" || e.repoCwd == e.tab.Record.Cwd {
		ts.mu.Unlock()
		return
	}
	e.repoBusy = true
	cwd := e.tab.Record.Cwd
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		e.repoBusy = false
		ts.mu.Unlock()
	}()
	ts.resolveRepo(id, cwd)
}

// resolveRepo sets the tab's repo for cwd. Outside git a folder is not
// a repo: the tab is named for the folder, takes no colour (the app draws
// it muted) and nothing is saved in repos.json. While git can't say, or once
// the folder has gone, a tab keeps the repo it's known to be in.
func (ts *Tabs) resolveRepo(id, cwd string) {
	root, answered := ts.roots.of(cwd)
	gone := root == "" && !isFolder(cwd)
	ts.mu.Lock()
	e := ts.tabs[id]
	// A lookup that finishes after the tab went, or the server began
	// stopping, takes no colour and writes nothing: repos.json has one
	// writer, and a new server may already be running.
	if e == nil || ts.closed {
		ts.mu.Unlock()
		return
	}
	repo, colour, picked := cwd, "", false
	if known := e.tab.Record.Repo; !answered && e.repoFor == cwd && ts.hasColourLocked(known) {
		root = known
	}
	if known := e.tab.Record.Repo; gone && known != cwd {
		root = known // a folder that has gone isn't in git, and its tab was
	}
	if root != "" {
		repo = root
		ts.readColoursLocked()
		colour, picked = ts.colours.For(root)
	}
	notGit := answered && root == ""
	e.repoFor = cwd
	changed := e.tab.Record.Repo != repo || e.tab.Colour != colour || e.tab.RepoGit != (root != "") || e.tab.NotGit != notGit
	e.tab.Record.Repo, e.tab.Colour, e.tab.RepoGit, e.tab.NotGit = repo, colour, root != "", notGit
	e.repoCwd = "" // asked again once roots will, or back in the last folder
	if answered {
		e.repoCwd = cwd
	}
	ts.mu.Unlock()
	if picked {
		ts.saveRepoColours()
	}
	if changed {
		ts.events.push(Event{EventChanged, id})
		ts.markDirty()
	}
}

// saveRepoColours writes repos.json, never with ts.mu held: every tab
// would wait on the disk. It takes saveMu and skips the write once the Tabs
// is closed, so a write can't land after DetachAll or CloseAll has saved
// for the last time (their save waits on saveMu): a new server may already
// be the file's writer.
func (ts *Tabs) saveRepoColours() {
	ts.saveMu.Lock()
	defer ts.saveMu.Unlock()
	if ts.isClosed() {
		return
	}
	if err := ts.saveColours(); err != nil {
		log.Printf("server: %v", err)
	}
}

// exited drops a tab whose program has exited, as how says, with its exit
// file and log.
func (ts *Tabs) exited(id, how string) { ts.drop(id, false, how) }

// drop unlists a tab and deletes its exit file, and its log unless keepLog
// (a program that failed to start: the log says why, and the next Start
// prunes it). how is what became of its program, which is why it closed
// unless closeReason knows better.
func (ts *Tabs) drop(id string, keepLog bool, how string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e != nil && e.tab.Record.Server != "" && !e.nextServers {
		// Before it's unlisted, or for a moment nobody would know why it went.
		ts.mu.Unlock()
		ts.tellServerEnded(e, how)
		ts.mu.Lock()
		e = ts.tabs[id]
	}
	var closed closedTab
	failed, again := false, false // its resume did, and it was the second try
	if e != nil && e.nextServers {
		e.endRestartLocked(errStopping)
		ts.mu.Unlock()
		return // still listed, so it's saved
	}
	if e != nil {
		again = ts.retried[id] && !e.hungUp && e.quickEnd()
		failed = again || ts.failedResume(e)
		closed = closedNow(e, ts.barLocked(), closeReason(e, how))
		ts.keepClosedLocked(e, closed)
	}
	delete(ts.tabs, id)
	if e != nil {
		// A reload waits on any restart, which now won't happen.
		e.endRestartLocked(errors.New("the tab went before its program could be started again"))
	}
	ts.mu.Unlock()
	go ts.Close(id) // its float, if it has one; Close writes to the holder, so never on watch
	os.Remove(paths.HolderExit(id))
	if !keepLog {
		os.Remove(paths.HolderLog(id))
	}
	if e == nil {
		return
	}
	ts.programs.noteEnded(termPID(e.tab.Term))
	removePinFile(e.tab.Record)
	ts.recordClosed(closed)
	if e.tab.Record.Kind != agentKind { // its Claude is only a look it flagged
		ts.dropped(e)
	}
	if failed && !ts.isClosed() {
		ts.sayFailed(e.tab.Record, again)
	}
	if !e.hungUp && e.quickEnd() {
		log.Printf("server: claude --resume %s exited straight away; the session may never have been used", e.tab.Record.ClaudeSession)
	}
	ts.removed(e.tab.Record)
	ts.markDirty()
	ts.closedNews()
	ts.tellEnded(id)
}

// onEnded has f told of each tab that ends. An event won't do: a tab that
// ends before its opening was read has none.
func (ts *Tabs) onEnded(f func(id string)) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.onEnd = f
}

// onServerEnded has f told of each dev server's tab that ends: how, the last it
// wrote, and whether InOut closed it.
func (ts *Tabs) onServerEnded(f func(tab, how, last string, closed bool)) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.onServerEnd = f
}

// closingDown is whether tab id has been closed and its program hasn't ended yet.
func (ts *Tabs) closingDown(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	return e != nil && e.hungUp
}

// tellServerEnded tells onServerEnd that e, a dev server's tab, has ended. ts.mu
// must not be held.
func (ts *Tabs) tellServerEnded(e *entry, how string) {
	ts.mu.Lock()
	f, tm, closed := ts.onServerEnd, e.tab.Term, e.hungUp
	ts.mu.Unlock()
	if f == nil {
		return
	}
	last := ""
	if tm != nil && !closed {
		last = lastLines(tm, devLastLines)
	}
	f(e.tab.Record.ID, how, last, closed)
}

// tellEnded tells onEnd that tab id has ended. ts.mu must not be held.
func (ts *Tabs) tellEnded(id string) {
	ts.mu.Lock()
	f := ts.onEnd
	ts.mu.Unlock()
	if f != nil {
		f(id)
	}
}

// ended reports whether tab id has gone for good: it isn't listed, starting,
// waiting to be brought back or held aside. Once DetachAll has begun it is
// false for every tab, as the next server has them.
func (ts *Tabs) ended(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	_, pending := ts.pending[id]
	_, held := ts.heldAside[id]
	return ts.tabs[id] == nil && !pending && !held && !ts.detaching
}

// removed says a tab that was listed has gone.
func (ts *Tabs) removed(r store.TabRecord) {
	ts.events.push(Event{EventRemoved, r.ID})
	if r.PanelOf != "" {
		ts.events.push(Event{EventPanelGone, r.ID})
	}
}

// holdAside unlists a tab whose holder runs but can't be spoken to. Its
// record stays in tabs.json for the next Start to try again.
func (ts *Tabs) holdAside(id string, why error) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e != nil {
		delete(ts.tabs, id)
		ts.heldAside[id] = e.tab.Record
		// Its program runs on, out of reach: no restart, and no kill.
		e.endRestartLocked(errors.New("its holder stopped answering, so it was put aside for the next start"))
	}
	ts.mu.Unlock()
	if e != nil {
		log.Printf("server: tab %s is held aside and will be tried again next start: %v", id, why)
		ts.removed(e.tab.Record)
		ts.markDirty()
	}
}

// holderRetry is how long waitForHolder leaves between connections, when a
// holder ends one and is still there.
const holderRetry = time.Second

// waitForHolder waits for the holder of listed tab e, which runs and didn't
// answer in time (why), for as long as it takes: its program runs on, so the tab
// stays listed, marked as moving. It gives the connection once it answers, nil
// with no error once the holder has gone, and errLeftToNext when the server
// stops first, as the next one tries it then. program is the tab's.
func (ts *Tabs) waitForHolder(e *entry, program int, why error) (*holder.Conn, error) {
	ts.mu.Lock()
	id, first := e.tab.Record.ID, !e.tab.Moving
	e.tab.Moving = true
	ts.mu.Unlock()
	if first {
		log.Printf("server: tab %s's holder is slow to answer, so InOut waits for it: %v", id, why)
		ts.events.push(Event{EventChanged, id})
	}
	over := make(chan struct{})
	defer close(over)
	go ts.endUnanswered(e, program, over)
	socket := paths.HolderSocket(id)
	for {
		c, err := holder.Wait(socket, ts.finished)
		switch {
		case err == nil:
			log.Printf("server: tab %s's holder has answered", id)
			return c, nil
		case ts.isClosed():
			return nil, errLeftToNext
		case errors.Is(err, holder.ErrOtherVersion):
			return nil, fmt.Errorf("%w: %w", errUnreachable, err)
		case !answers(socket):
			return nil, nil
		}
		select {
		case <-ts.finished:
			return nil, errLeftToNext
		case <-time.After(holderRetry):
		}
	}
}

// endUnanswered ends the program of tab e, and then its holder, if the user closes
// the tab before over is closed: the holder would end it, but may never answer. The
// program gets a hangup, and both are killed restartKillAfter later.
func (ts *Tabs) endUnanswered(e *entry, program int, over <-chan struct{}) {
	holder := proc.Parent(program)
	started := proc.Started(holder)
	if !killableProgram(program, holder) {
		return
	}
	wait := func(d time.Duration) bool {
		select {
		case <-time.After(d):
			return true
		case <-over:
		case <-ts.finished:
		}
		return false
	}
	var id string
	for closing := false; !closing; {
		if !wait(50 * time.Millisecond) {
			return
		}
		ts.mu.Lock()
		id, closing = e.tab.Record.ID, e.closing()
		ts.mu.Unlock()
	}
	if killableProgram(program, holder) {
		syscall.Kill(-program, syscall.SIGHUP)
		syscall.Kill(-program, syscall.SIGCONT) // one that's stopped gets it then
	}
	if !wait(restartKillAfter) {
		return
	}
	if killableProgram(program, holder) {
		syscall.Kill(-program, syscall.SIGKILL)
	}
	if proc.Started(holder).Equal(started) { // still the same one
		log.Printf("server: tab %s was closed and its holder (pid %d) hasn't answered, so it's ended", id, holder)
		syscall.Kill(holder, syscall.SIGKILL)
	}
}

// reconnect brings a tab back after its holder connection dropped: to the
// same holder while that runs, however long it takes to answer, otherwise in a new one. It reports false
// when the tab is no longer listed.
func (ts *Tabs) reconnect(id string, old *term.Term) (*term.Term, bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return nil, false
	}
	now := func() store.TabRecord { // ts.mu must be held
		rec := cloneRecord(e.tab.Record)
		if e.restart != nil {
			rec.Replacing = "" // this server's own: the restart waiting on it starts the next (see below)
		}
		return rec
	}
	rec := now()
	reconnecting := ts.reconnecting
	ts.mu.Unlock()
	if reconnecting != nil {
		reconnecting(id)
	}
	rec.Modes = old.Modes()
	tm, rec, launched, _, err := ts.bringBack(rec, true, ts.waitClaudeTurn)
	for errors.Is(err, errUnreachable) && !errors.Is(err, holder.ErrOtherVersion) {
		var c *holder.Conn
		c, err = ts.waitForHolder(e, old.ProgramPID(), err)
		// It can have been a while, and it may have been renamed or moved.
		ts.mu.Lock()
		rec = now()
		ts.mu.Unlock()
		rec.Modes = old.Modes()
		switch {
		case c != nil:
			tm, rec = ts.attach(c, rec)
		case err == nil: // it has gone
			tm, rec, launched, _, err = ts.bringBack(rec, true, ts.waitClaudeTurn)
		}
	}
	switch {
	case errors.Is(err, errUnreachable):
		ts.holdAside(id, err)
		return nil, false
	case errors.Is(err, errLeftToNext):
		ts.mu.Lock()
		e.endRestartLocked(errStopping)
		ts.mu.Unlock()
		return nil, false
	case onlyGone(err): // its program exited while the connection was down
		if next, ok := ts.restartAfterExit(id); ok {
			return next, true // a reload had ended it, to start it again
		}
		ts.exited(id, goneHow(err))
		return nil, false
	case err != nil:
		log.Printf("server: tab %s lost its holder and can't be restored: %v", id, err)
		ts.drop(id, true, "its holder was lost and it couldn't be started again: "+err.Error())
		return nil, false
	}
	if !ts.swapTerm(id, tm, rec, launched) {
		return nil, false
	}
	if !launched {
		ts.mu.Lock()
		closed := e.closing()
		ts.mu.Unlock()
		if closed { // while it had no connection to be hung up on
			tm.Close()
		}
	}
	if launched {
		ts.mu.Lock()
		if e.restart != nil && !e.restart.closed { // the holder died with the program it was ending
			e.hungUp = false
			e.endRestartLocked(errors.New("its holder was lost, so its program was started again as it was"))
		}
		closed := e.closing()
		ts.mu.Unlock()
		if closed { // while it started, so only the old program was hung up
			tm.Close()
		}
	}
	return tm, true
}

// swapTerm gives listed tab id the Term tm, now running rec (launched when
// its program was just started), as reconnect and a reload's restart do. It
// reports false, having closed tm, when the tab is no longer listed.
func (ts *Tabs) swapTerm(id string, tm *term.Term, rec store.TabRecord, launched bool) bool {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e != nil {
		// Keep anything changed meanwhile (a rename, a move, a hook from
		// its Claude); take what now runs. A program started again is a new
		// one, so what was known of the old one goes with it.
		r := &e.tab.Record
		r.Argv, r.Modes = rec.Argv, rec.Modes
		if rec.Waking || r.Asleep && !rec.Asleep {
			r.OutputAt = time.Now().Unix() // it was wanted again
		}
		if launched {
			r.Kind, r.Cwd, r.ClaudeSession, r.Resume, r.Claude = rec.Kind, rec.Cwd, rec.ClaudeSession, rec.Resume, rec.Claude
			r.LastRan, r.RanBefore = rec.LastRan, rec.RanBefore
			r.Agent, r.ClaudeArgs, r.MovesItself = rec.Agent, rec.ClaudeArgs, rec.MovesItself
			if r.Kind != agentKind {
				r.AgentSession = "" // else it may have given another since it started
			}
			newRun(r)
			r.Said, e.report, e.tab.Reported = nil, nil, false
			r.Draft, r.DraftLeft = false, false // what was half typed went with the old program
			r.Asleep, r.Waking, r.Replacing = rec.Asleep, rec.Waking, ""
			if r.Kind == agentKind && !r.Asleep {
				r.StartNote = "" // it went with its command
			}
			e.leftHalf = false
		}
		e.tab.Term, e.tab.Moving, e.redrawn = tm, false, time.Now()
		e.signal, e.ranSeq = term.Signal{}, 0 // tm has the saved output to read them from again
		e.tab.Gen++                           // line numbers a window holds for the old Term no longer match
		forgetPrompts(r)
		if launched {
			e.claudeEnd, e.atStart, e.typedIn = nil, false, false // those were the old program's
			e.cuts, e.relaunchedAt = 0, time.Now()
		}
		if launched {
			e.resumedLocked(rec)
		}
	}
	ts.mu.Unlock()
	if e == nil {
		tm.Close()
		return false
	}
	ts.programs.note(tm)
	tm.AnswerSignal(true)
	ts.events.push(Event{EventChanged, id})
	ts.markDirty()
	return true
}

// markDirty saves tabs.json saveDelay from now, folding in any other change
// made before then.
func (ts *Tabs) markDirty() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed || ts.saveTimer != nil {
		return
	}
	ts.saveTimer = time.AfterFunc(saveDelay, func() {
		ts.mu.Lock()
		ts.saveTimer = nil
		closed := ts.closed
		ts.mu.Unlock()
		if !closed {
			ts.save()
		}
	})
}

// save writes tabs.json: the listed tabs, the records Start hasn't reached,
// and those held aside.
func (ts *Tabs) save() {
	ts.saveMu.Lock()
	defer ts.saveMu.Unlock()
	ts.mu.Lock()
	if ts.handedOver { // saved already, and nothing is listed now
		ts.mu.Unlock()
		return
	}
	var recs, seen []store.TabRecord // seen is those but new tabs still starting, which may never open
	for _, e := range ts.tabs {
		recs = append(recs, e.tab.Record)
	}
	for _, r := range ts.heldAside {
		recs = append(recs, r)
	}
	seen = slices.Clone(recs)
	for id, r := range ts.pending {
		recs = append(recs, r)
		if ts.returning[id] {
			seen = append(seen, r)
		}
	}
	ts.mu.Unlock()
	slices.SortFunc(recs, byOrder)
	slices.SortFunc(seen, byOrder)
	ts.record.Saw(forRecord(seen))
	ts.saves.Add(1)
	if err := store.Save(paths.Tabs(), recs); err != nil {
		log.Printf("server: saving tabs: %v", err)
	}
}

func (ts *Tabs) shellArgv() []string { return []string{ts.cfg().Shell, "-l"} }

// newID is a new tab id: short, so holder socket paths stay well under
// macOS's 104-byte limit.
func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// newUUID is a random (version 4) UUID, for a new Claude session.
func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// eventQueue hands events to one reader in order, holding only a bounded
// number: an output or changed event already waiting for a tab is not
// queued again, and a "removed" for a tab whose "added" is still waiting
// drops both (and anything else waiting for that tab). So what waits is at
// most an "added" per listed tab, a "removed" per tab the reader has seen,
// and one output and one changed per either.
type eventQueue struct {
	mu      sync.Mutex
	pending []Event
	waiting map[Event]bool // output and changed events in pending
	wake    chan struct{}
	out     chan Event
	done    chan struct{}
	stopped bool
}

func newEventQueue() *eventQueue {
	q := idleEventQueue()
	go q.run()
	return q
}

// idleEventQueue is an eventQueue that isn't delivering yet.
func idleEventQueue() *eventQueue {
	return &eventQueue{
		waiting: map[Event]bool{},
		wake:    make(chan struct{}, 1),
		out:     make(chan Event),
		done:    make(chan struct{}),
	}
}

func (q *eventQueue) push(e Event) {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	switch e.Kind {
	case EventOutput, EventChanged, EventInputLost:
		if q.waiting[e] {
			q.mu.Unlock()
			return
		}
		q.waiting[e] = true
	case EventRemoved:
		if slices.Contains(q.pending, Event{EventAdded, e.Tab}) {
			q.pending = slices.DeleteFunc(q.pending, func(p Event) bool {
				if p.Tab == e.Tab {
					delete(q.waiting, p)
					return true
				}
				return false
			})
			q.mu.Unlock()
			return
		}
	}
	q.pending = append(q.pending, e)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *eventQueue) run() {
	for {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.mu.Unlock()
			select {
			case <-q.wake:
				continue
			case <-q.done:
				return
			}
		}
		e := q.pending[0]
		q.pending = q.pending[1:]
		delete(q.waiting, e)
		q.mu.Unlock()
		select {
		case q.out <- e:
		case <-q.done:
			return
		}
	}
}

// stop ends delivery; later events are dropped.
func (q *eventQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.stopped {
		q.stopped = true
		q.pending = nil
		close(q.done)
	}
}

// cfg is the settings the tabs use now. Read it once into a variable where
// one piece of work needs several fields, so they all come from the same
// settings.
func (ts *Tabs) cfg() settings.Settings { return *ts.set.Load() }

// setSettings swaps the settings the tabs use. Tabs already open keep what
// they started with.
func (ts *Tabs) setSettings(s settings.Settings) {
	ts.set.Store(&s)
	timetext.Use(s.Clock) // for the notices with a time in them
}
