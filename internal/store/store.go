// Package store saves and loads the record of each tab across server restarts.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/stage"
	"github.com/AaronMachin/inout/internal/tour"
)

// Modes are the terminal modes the server restores before a replay.
type Modes struct {
	Kitty     []int `json:"kitty"`
	AltScreen bool  `json:"altScreen"`
	Mouse     []int `json:"mouse"`
	// BracketedPaste is DECSET 2004, which Claude Code sets once at start.
	BracketedPaste bool `json:"bracketedPaste,omitempty"`
	// FocusEvents is DECSET 1004, which a popover sets once at start to be
	// told when it is shown and hidden.
	FocusEvents bool `json:"focusEvents,omitempty"`
	// ThemeNews is DECSET 2031, which a program sets to be told when its
	// terminal turns light or dark.
	ThemeNews bool `json:"themeNews,omitempty"`
}

// Worktree is a git worktree that isn't its repo's main folder: its top folder
// and the branch checked out in it, "" for a commit with no branch.
type Worktree struct {
	Dir    string `json:"dir"`
	Branch string `json:"branch,omitempty"`
}

// TabRecord is one saved tab. Repo is the git root of Cwd (the main
// checkout for a worktree), or Cwd itself outside git. Kind is "shell",
// "claude", "agent" (any agent but Claude) or "command", or for InOut's own tabs "forum", "board" or
// "notes". FloatOf is set on a floating terminal's record to the id of the
// tab it belongs to; a tab can have several. Claude is the tab's Claude while
// one runs in it. Resume is set on a shell tab whose Claude
// stopped without being ended (killed, crashed, the Mac shut down): restore
// brings it back as that session resumed. OpenedBy is the tab and Claude
// session that opened this tab, if one did, or the plugin. PanelOf is set on
// a plugin panel's record to "<plugin id>/<panel id>" (with "@<window>"
// added for a panel run once per window). Env is what the
// tab's program gets beyond a tab's environment (a panel's plugin
// variables and theme colours), as KEY=value. Pins are the text A pinned
// from the tab, oldest first; Pin is set on a floating terminal showing one
// of its owner's pins, to that pin's id. ClaudeArgs are a Claude tab's
// options from the plugin that opened it (its system prompt, folders and
// model), given again whenever its Claude is started again. ProjectID is the
// project the tab belongs to ("" at the top level), Role the role it was
// started as, and Key and Title (1B1, "Expired sign-in") name a workstream's
// session; Group is a label inside a project.
type TabRecord struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Renamed       bool     `json:"renamed"`
	Kind          string   `json:"kind"`
	Cwd           string   `json:"cwd"`
	Repo          string   `json:"project"`
	Argv          []string `json:"argv"`
	ClaudeSession string   `json:"claudeSession"`
	Order         int      `json:"order"`
	// StuckDone is the ids of what a plugin said the tab was blocked on whose
	// card the user dismissed, the last few.
	StuckDone []string `json:"stuckDone,omitempty"`
	// WhenStuck is how the user hears that this session is stuck, "" for its
	// project's way.
	WhenStuck string `json:"whenStuck,omitempty"`
	// Placed is who put the tab where it is, nil only in one saved before that was
	// kept for everybody. Reopened is the closed tab it was brought back from.
	Placed    *Placed         `json:"placed,omitempty"`
	Reopened  string          `json:"reopened,omitempty"`
	Modes     Modes           `json:"modes"`
	FloatOf   string          `json:"floatOf,omitempty"`
	PanelOf   string          `json:"panelOf,omitempty"`
	Claude    *claude.Session `json:"claude,omitempty"`
	Resume    string          `json:"resume,omitempty"`
	Emoji     string          `json:"emoji,omitempty"`
	Group     string          `json:"group,omitempty"`
	ProjectID string          `json:"projectId,omitempty"`
	Role      string          `json:"role,omitempty"`
	Key       string          `json:"key,omitempty"`
	Title     string          `json:"title,omitempty"`
	Parent    string          `json:"parent,omitempty"`
	OpenedBy  *Opener         `json:"openedBy,omitempty"`
	// OpenedFor is the tab of the agent whose doing the opening was, itself or
	// from a shell of its own, "" for the user's.
	OpenedFor  string      `json:"openedFor,omitempty"`
	Found      []Found     `json:"found,omitempty"`
	NoteID     string      `json:"noteId,omitempty"`
	Env        []string    `json:"env,omitempty"`
	Pins       []Pin       `json:"pins,omitempty"`
	Pin        string      `json:"pin,omitempty"`
	AgentNotes *AgentNotes `json:"agentNotes,omitempty"`
	LooseEnds  *LooseEnds  `json:"looseEnds,omitempty"`
	Tour       *Tour       `json:"tour,omitempty"`
	// ClosingAnswers isn't about Closing, the tab closing.
	ClosingAnswers *ClosingAnswers `json:"closingAnswers,omitempty"`
	// Agent is the agent and model the tab's session was started with, as they
	// were then. It is never changed. nil is a tab no agent was started in, or
	// a Claude from before it was kept. One that came back as a shell keeps
	// it, so check the Kind first.
	Agent *agent.Choice `json:"agent,omitempty"`
	// Run is an id for this start of the tab's agent, which goes with the tabs
	// it opens so that only it may type into them. It's set for the Kind
	// "agent" alone, so check that first: a shell the tab came back as keeps it.
	Run string `json:"run,omitempty"`
	// AgentSession is the conversation id the tab's agent gave with inout
	// report. A Claude's is ClaudeSession.
	AgentSession string `json:"agentSession,omitempty"`
	// Said is what an agent other than Claude says it's doing, nil when that
	// isn't known. It is replaced, never changed. It isn't saved: a restart
	// has it again from the terminal's saved output.
	Said *Said `json:"-"`
	// Space is a space tab's, "<plugin id>/<space id>". A notes tab has one
	// too, for an older build to find it by, so check the Kind first.
	Space string `json:"space,omitempty"`
	// Server is the project's dev server a command tab runs, by its name on
	// the project's list. Its program is never started again as the tab comes
	// back, and no call from it counts as the user's.
	Server     string   `json:"server,omitempty"`
	ClaudeArgs []string `json:"claudeArgs,omitempty"`
	// First puts the tab first among its project's tabs, at the root,
	// after the project's forum (a plugin's tab/open with first: an Ask).
	First bool `json:"first,omitempty"`
	// FloatShell marks a shell in a float that belongs to no tab, so no tab
	// closing ends it: it is ProjectID's, or with none the global float's.
	// FloatOf is then empty.
	FloatShell bool `json:"floatShell,omitempty"`
	// Created is when the tab was made (unix seconds); 0 for a tab made
	// before it was kept.
	Created int64 `json:"created,omitempty"`
	// ByAgent is set when an agent's session opened the tab, also where
	// OpenedBy is left empty. A closed tab doesn't keep it, as it's the user
	// who reopens one.
	ByAgent bool `json:"byAgent,omitempty"`
	// Hints are the keys the tab's program has sent for the bottom bar. They
	// are saved because it only sends them when they change, and it runs on
	// through a server restart.
	Hints []protocol.TabHint `json:"hints,omitempty"`
	// Draft is A having typed into the tab's program something not sent yet.
	// It is saved so a server swap doesn't forget it, and a card or a wake
	// isn't pasted after it.
	Draft bool `json:"draft,omitempty"`
	// DraftLeft is a Draft that is only text a session left there without
	// Enter, with nothing of A's in it.
	DraftLeft bool `json:"draftLeft,omitempty"`
	// UserIn is that the user has pressed a key, pasted or clicked there since the
	// session that opened it last ran something at its prompt, or that somebody else
	// typed there. So that session presses no keys in what runs there now and answers
	// nothing it asks. It is saved, as that can run on through a restart.
	UserIn bool `json:"userIn,omitempty"`
	// ToRead is that a command InOut typed there for the user hasn't been
	// entered or cleared. It is saved without the command, as what was filled in
	// may be a password.
	ToRead bool `json:"toRead,omitempty"`
	// Sent is that the last line entered in the tab was typed by a session or a
	// plugin, not by A. It is saved, as the line can run on through a restart.
	Sent bool `json:"sent,omitempty"`
	// SentBy is the tab of the agent whose doing that line was, while Sent, "" when
	// it isn't known.
	SentBy string `json:"sentBy,omitempty"`
	// Ended is the last Claude that ended here, until another starts.
	Ended *EndedClaude `json:"ended,omitempty"`
	// Asleep is a Claude tab whose Claude was ended as it sat idle: its
	// program only waits, and the conversation is resumed when it is needed.
	Asleep bool `json:"asleep,omitempty"`
	// Waking is a Claude that was asleep and has been started again, until it
	// is up and at its prompt. It is saved so a server swap doesn't forget it.
	Waking bool `json:"waking,omitempty"`
	// Replacing is InOut having ended the tab's program to start one in its
	// place, which a server that stops meanwhile leaves for the next to do:
	// ReplacingDone when its Claude had finished its turn and was going to
	// sleep or waking, else ReplacingAny.
	Replacing string `json:"replacing,omitempty"`
	// SwitchedPID is the process of a Claude that has moved to another
	// conversation (/clear, /resume). What it had running or set to wake it
	// may go on, which the transcript it is in now doesn't say.
	SwitchedPID int `json:"switchedPid,omitempty"`
	// SwitchedHere is SwitchedPID when the server running now heard it move, and
	// so hears of any turn it has had since. It isn't saved.
	SwitchedHere int `json:"-"`
	// OutputAt is when the program last wrote anything, or was last typed
	// in (unix seconds), less what it draws again when InOut restarts, or reloads
	// or resizes the tab, so an idle tab doesn't look used. 0 is not known.
	OutputAt int64 `json:"outputAt,omitempty"`
	// Acted is the last thing a main agent did to the tab without having
	// opened it, nil for nothing. It is replaced, never changed.
	Acted *protocol.Acted `json:"acted,omitempty"`
	// Points is what the user said to the tab's Claude in messages that had
	// several things in them, oldest first, less anything that looks like a
	// secret. It is replaced, never changed.
	Points []protocol.PointList `json:"points,omitempty"`
	// PointsMade is how many there have been, which the next one's Tag goes by.
	PointsMade int `json:"pointsMade,omitempty"`
	// Closing is a close asked for while the tab was still to be brought
	// back after a restart: it is closed as soon as it is.
	Closing bool `json:"closing,omitempty"`
	// ClosingWhy is why, for the tab history.
	ClosingWhy string `json:"closingWhy,omitempty"`
	// LastRan is what last ran in a shell, cut down so it holds no secret
	// (ranCommand in the server), and RanBefore what had when its program was
	// lost, until something runs in the shell it came back as.
	LastRan   string `json:"lastRan,omitempty"`
	RanBefore string `json:"ranBefore,omitempty"`
	// Tests is what's known of the failures in the last run of scripts/test in
	// the tab, "" with none, and TestsAt when that ended (unix seconds).
	Tests   string `json:"tests,omitempty"`
	TestsAt int64  `json:"testsAt,omitempty"`
	// TestRun is the last run of scripts/test in the tab that says how its
	// files did, nil for none. It is replaced, never changed.
	TestRun *stage.Run `json:"testRun,omitempty"`
	// Ran is the shell's last command and how it went, nil for a shell that
	// doesn't mark them. It is replaced, never changed.
	Ran *protocol.ShellRun `json:"ran,omitempty"`
	// Crumb and Aside are the title it sends with them.
	Crumb string `json:"crumb,omitempty"`
	Aside string `json:"aside,omitempty"`
	// About is what it says it's showing, nil for nothing. It is replaced,
	// never changed.
	About *protocol.TabAbout `json:"about,omitempty"`
	// Worktree is the git worktree Cwd is in, nil in a repo's main folder or no
	// repo. It's kept once that has gone, when git may no longer say. It is
	// replaced, never changed.
	Worktree *Worktree `json:"worktree,omitempty"`
	// StartNote is what the tab's agent is told as it next starts in its
	// conversation: that InOut had to change the folder it was in.
	StartNote string `json:"startNote,omitempty"`
	// MovesItself is a forum, board or notes tab whose program moves to a new build
	// of InOut by itself. One started before they could doesn't have it.
	MovesItself bool `json:"movesItself,omitempty"`
}

// What TabRecord.Replacing says.
const (
	ReplacingAny  = "any"
	ReplacingDone = "done"
)

// Pin is text A pinned from a tab: its id, the text as it was selected, and
// when it was pinned (unix milliseconds). First (its first line, cleaned and
// cut) and Lines (how many lines it has) are worked out once when it is
// made; pins saved before they were kept have neither.
type Pin struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	At    int64  `json:"at"`
	First string `json:"first,omitempty"`
	Lines int    `json:"lines,omitempty"`
}

// AgentNotes are the short notes a Claude put in its session's summary: the
// session they're from, the notes, when they were set (unix seconds) and the
// ones A cleared in that session, which are not shown again. A record's
// AgentNotes is replaced, never changed, so a copy of the record stays as it was.
type AgentNotes struct {
	Session string   `json:"session,omitempty"`
	Notes   []string `json:"notes,omitempty"`
	At      int64    `json:"at,omitempty"`
	Cleared []string `json:"cleared,omitempty"`
}

// LooseEnds are what a Claude says it left undone: the session they're from,
// when it said so (unix seconds), and those the user said are fine as they are,
// which are not shown again, with when that was. It is replaced, never changed.
type LooseEnds struct {
	Session string   `json:"session,omitempty"`
	Ends    []string `json:"ends,omitempty"`
	At      int64    `json:"at,omitempty"`
	Fine    []string `json:"fine,omitempty"`
	FineAt  int64    `json:"fineAt,omitempty"`
}

// Tour is a session's tour of the change it made: the conversation it's from,
// when it was written and when one was last asked for and isn't written yet (unix
// seconds), and the checkout its files are in. It is replaced, never changed.
type Tour struct {
	Session string      `json:"session,omitempty"`
	At      int64       `json:"at,omitempty"`
	Asked   int64       `json:"asked,omitempty"`
	Root    string      `json:"root,omitempty"`
	Stops   []tour.Stop `json:"stops,omitempty"`
}

// ClosingAnswers is a session's answers to its closing questions, the conversation
// they're from and when it gave them, and how often InOut has asked by itself.
// It is replaced, never changed.
type ClosingAnswers struct {
	Session string   `json:"session,omitempty"`
	Answers []string `json:"answers,omitempty"`
	At      int64    `json:"at,omitempty"`
	Asked   int      `json:"asked,omitempty"`
	// Cost is what that turn used, nil when it couldn't be read.
	Cost *ClosingCost `json:"cost,omitempty"`
}

// ClosingCost is what the turn asked at At used.
type ClosingCost struct {
	claude.ClosingCost
	At int64 `json:"at,omitempty"`
}

// Said is what an agent other than Claude says it's doing: with the signal it
// prints (internal/progstatus) or with inout report.
type Said struct {
	State claude.State // "" is idle, and known to be
	Since time.Time    // when it went into State, zero when that isn't known
	At    time.Time    // when it was last heard from; with Report, when that was sent
	Ask   string       // what it wants, with NeedsYou
	Why   string       // why it stopped, with Error
	// Background is how many parts of it are working, its own turn being
	// over. State is then Working, unless it failed.
	Background int
	Name       string // what it calls itself, "" when it didn't say
	Report     bool   // it was inout report that said so
	// Replayed is that it was in output saved before this server attached:
	// it's shown, but it isn't news and nothing is done on the strength of it.
	Replayed bool
}

// SpaceTab reports whether the tab is a plugin's permanent tab of a float:
// its space, belonging to no tab. With a ProjectID it's in that project's
// float, and without in the global one.
func (r TabRecord) SpaceTab() bool { return r.Space != "" && r.FloatOf == "" && r.Kind != "notes" }

// PluginsOwn reports whether what runs in the tab is a plugin's: a page of its,
// in a float of its own or over a tab, or a panel.
func (r TabRecord) PluginsOwn() bool {
	return r.PanelOf != "" || r.Space != "" && r.Kind != "notes"
}

// InBar reports whether the tab shows in the bar: it is neither a floating
// terminal, whether a tab's or a float's own, nor a plugin's panel.
func (r TabRecord) InBar() bool {
	return r.FloatOf == "" && r.PanelOf == "" && !r.FloatShell && !r.SpaceTab()
}

// InFloat reports whether the tab is a floating terminal: a tab's (FloatOf),
// or a float's own shell or plugin's tab.
func (r TabRecord) InFloat() bool { return r.FloatOf != "" || r.FloatShell || r.SpaceTab() }

// EndedClaude is a Claude that was said to have ended: its process, and the tab's
// Sent and SentBy until then. One that goes on after all gets those back.
type EndedClaude struct {
	PID    int    `json:"pid"`
	Sent   bool   `json:"sent,omitempty"`
	SentBy string `json:"sentBy,omitempty"`
}

// How a tab got where it is: an agent moved or started it, the user opened,
// reopened or moved it, or a plugin opened it. Unknown is a way in that doesn't say
// whose doing it is, so that it isn't taken for the user's.
const (
	PlacedMoved   = "moved"
	PlacedStarted = "started"
	PlacedUser    = "user"
	PlacedPlugin  = "plugin"
	PlacedUnknown = "unknown"
)

// PlacedBefore is the At of one from before it was kept who placed it.
const PlacedBefore = 1

// Placed is who put a tab in its project. A plugin's tab record has it as it is
// here, and none for an unknown one.
type Placed struct {
	How string `json:"how"`
	By  string `json:"by,omitempty"`  // the tab of the agent's session (for unknown, of the shell it came from), or the plugin's id
	Was string `json:"was,omitempty"` // for an agent's move, the project before, "" for the top level
	At  int64  `json:"at"`            // unix milliseconds, never the same for two moves of a tab
}

// ByUser reports whether the user is known to have put it there.
func (p *Placed) ByUser() bool { return p != nil && p.How == PlacedUser }

// Opener is the tab, and the Claude session in it, that opened another tab,
// or the plugin that did (tab/open), whose id is Plugin. Run is in place of
// Session for another agent: the TabRecord.Run it was opened in.
type Opener struct {
	Tab     string `json:"tab"`
	Session string `json:"session"`
	Run     string `json:"run,omitempty"`
	Plugin  string `json:"plugin,omitempty"`
}

// Found is a file Claude offered from a tab (`inout offer`), at a line when
// it gave one. Picked is what A chose for it, empty until they choose.
type Found struct {
	ID     string    `json:"id"`
	Path   string    `json:"path"`
	Line   int       `json:"line,omitempty"`
	Picked string    `json:"picked,omitempty"`
	At     time.Time `json:"at"`
}

// Save writes tabs to path.tmp, flushes it to disk, then renames it over path.
func Save(path string, tabs []TabRecord) error {
	if tabs == nil {
		tabs = []TabRecord{}
	}
	data, err := json.MarshalIndent(tabs, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return WriteFile(path, data)
}

// syncFile flushes f to disk; tests stand in for it.
var syncFile = (*os.File).Sync

// WriteFile replaces path with data as one step: it writes path.tmp, flushes
// it to disk (on macOS, past the drive's own cache), then renames it over
// path. Without the flush, a power cut soon after the rename can leave path
// empty.
func WriteFile(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = syncFile(f)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// LoadTabs reads path. A missing file gives no tabs and no error.
func LoadTabs(path string) ([]TabRecord, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []TabRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	var tabs []TabRecord
	if err := json.Unmarshal(data, &tabs); err != nil {
		return nil, err
	}
	for _, r := range tabs {
		if r.Claude != nil {
			r.Claude.Tool, r.Claude.LastAction = claude.CutDown(r.Claude.Tool), claude.CutDown(r.Claude.LastAction)
		}
	}
	return tabs, nil
}
