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
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/goes"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/wheelstep"
	"github.com/AaronMachin/inout/internal/work"
	uv "github.com/charmbracelet/ultraviolet"
)

// screenEvery is the least time between two screens of one tab to one client.
const screenEvery = 16 * time.Millisecond

// maxQueued is how many messages other than screens may wait for a client
// before it is taken to have stopped reading and is dropped.
const maxQueued = 1000

// client is one app window connected to the server.
// spaceAsk is what a program asked a space to be opened at (space-open's
// arg), held until the window shows it.
type spaceAsk struct{ space, arg, project, repo string }

type client struct {
	asked spaceAsk // under mu
	srv   *Server
	name  string // what Tabs records as a tab's LastUser
	order int    // of its coming, among all connections (see watcher)
	conn  net.Conn
	out   *countedConn // conn, as enc writes to it
	enc   *protocol.Encoder
	done  chan struct{} // closed when the client is dropped
	wake  chan struct{} // something is queued

	// showing is held for the whole of a show, so one that counts late (see
	// showLate) and one just sent don't mix. It's taken before any other lock.
	showing sync.Mutex

	// recMu guards recNext, the newest ask for a tab's record that no read
	// has taken yet, and recBusy, whether a read is running (see record).
	recMu   sync.Mutex
	recNext *protocol.Message
	recBusy bool

	// improving stops the prompt this window is having improved, nil for none,
	// and improveID is its ID. Only the reader uses them.
	improving  context.CancelFunc
	starting   chan struct{} // closed once a tab macOS held up is there or can't be (see handleInTime); the reader's too
	projectSet chan struct{} // closed once the last repo it chose for a project is stored; the reader's too
	improveID  string

	// findMu guards the same for find: the newest ask not taken yet, whether
	// a search is running, and the last ask answered, which is answered again
	// when more has been read.
	findMu   sync.Mutex
	findNext *protocol.Message
	findBusy bool
	findLast *protocol.Message
	// findLooks is that the ask waiting is the window's own, and not its last
	// one answered again, so that conversations may be read for a link.
	// findStop stops that, nil when none are being read, and findLooked is what
	// it last found, nil since the palette last opened.
	findLooks  bool
	findStop   context.CancelFunc
	findLooked *lookedPull

	mu      perflog.Mutex // guards the fields below; never held across a Term call
	greeted bool
	build   string // the window's own build, from its hello ("" from an older window)
	// takesChanges is that its hello said it takes tabs messages with only
	// what changed.
	takesChanges bool
	takesAsks    bool      // its hello said it shows InOut's own questions
	takesActs    bool      // and that it does what an agent asks of it (act.go)
	marksRead    bool      // it marks the keys it lets through with Read (toread.go)
	mayDo        windowMay // what it may do as a window, from its hello (windowfrom.go)
	closed       bool
	front        protocol.Front   // how a click on a notification brings it up (clicked.go)
	views        map[string]*view // the tabs it shows
	focused      string
	// searchFrom is the tab A goes back to on leaving search, while it
	// previews another ("" when it doesn't).
	searchFrom string
	// took is A's last move it has taken, and listed the Asked of the last list
	// it was sent (see protocol.Message.Asked). placed is the last move project
	// is right for: it's behind took while the window is being taken there, as
	// a list sent then still names the project before.
	took, placed, listed int
	// picking is the move by which A is switching project, counted as taken
	// once the window is in that one.
	picking int
	newFrom map[string]string // the new tabs A asked for and hasn't pressed enter in, and the tab they asked from
	shown   bool              // it has said what it shows
	// base is the tab the window shows full size, under any
	// float: the first its last show named, or the one it was moved to.
	base string
	// leftCols and leftRows are the size it showed the tab it last left for
	// a project with no tabs (see leaveTab).
	leftCols, leftRows int
	// moving is the tab the window has been moved to without hearing of it
	// yet, "" for none, and movingSince when it was: see goTo and stale.
	moving      string
	movingSince time.Time
	// ignored is the last show ignored during that move (see ignoredOn).
	ignored *protocol.Message
	// ignoredTimer has it count once the move is given up (see showLate).
	ignoredTimer *time.Timer
	// early is the float shown for a show ignored during the move, ahead of
	// that show counting (see showEarly).
	early   *view
	project string // the project the window is in ("" the top level)
	// followed is the project of the tab the window last followed, so a
	// change to that tab moves the window only when the tab itself has
	// moved to another project.
	followed string
	// dropping is the harness the window was told it may drop down, which
	// counts as shown (so nothing wakes into it) until the window's next
	// show says what it shows.
	dropping string
	queue    []protocol.Message // waiting to be written, ahead of screens
	screens  []*queuedScreen
	// covered is the window's last show saying a page of its own covers
	// what it shows: no tab counts as shown in it (see shownInWindow).
	covered bool
	// behind is the window's last show saying A is in another app: what
	// happens on the tab it's on is news to A (see lookedAt).
	behind bool
	// hidden is the tabs under a page with a float's tab over it, which
	// don't count as shown though the float's does.
	hidden map[string]bool
	// panes is the other panes of the split base is in, on screen without the
	// keys, as the last show had them: in the order they'd take the keys if
	// base closed.
	panes []string
	// panesHid is the panes hidden by tab hiddenBy, as the last show that had that
	// for its own tab said (see protocol.Message.HiddenPanes).
	panesHid []protocol.ShownTab
	hiddenBy string
	// viewing is the project the window's last show said A is viewing from
	// its repo's main agent, "" for none.
	viewing string
	// watching is a deliveries-watch connection (see watch.go): nothing
	// more is read from it but its end.
	watching bool
	themed   bool // and one that follows the theme (see watchTheme)
	// moves is closed once the last move the window asked for, and what
	// waited for it, is done. Only the reader uses it (see afterMoves).
	moves chan struct{}
	// notMoved is when each tab the window asked to move was refused. Only
	// what afterMoves runs uses it, one at a time.
	notMoved map[string]time.Time
	// sentSide is the revision of the last side view it was sent for each tab.
	sentSide    map[string]int64
	splitsAsked int // the last change to the splits taken from it
	// closing is set by closeWith: the client is dropped once its queue
	// is written.
	closing bool
	// leaving is set by stopSending as the server restarts: nothing more is
	// written, and the end of what the window sends closes ended rather than
	// dropping it.
	leaving bool
	ended   chan struct{} // closed once nothing more is read from it
}

// view is one tab a client shows. Its goroutine sends the client the tab's
// screen when it changes, at most once per screenEvery, with only the rows
// that changed since the last one it sent. One screen at a time waits to be
// written: the next is taken from the tab once that one is out, so it is
// always the newest.
type view struct {
	tab   string
	dirty chan struct{} // the screen may have changed
	stop  chan struct{} // closed when the client stops showing the tab

	// Guarded by the client's mu.
	cols, rows int
	full       bool // the next screen sends every row
	focus      bool // the next screen says the client's focus moved to it
	asked      int  // with focus, the Asked it says so with: as it was when the focus moved
	claim      bool // before the next screen, use the tab: it was moved to without a show
	fresh      bool // no show has had it yet: the window was moved to it, or it's from this one
}

type queuedScreen struct {
	msg     protocol.Message
	written chan struct{}
}

func newClient(s *Server, nc net.Conn, name string) *client {
	out := &countedConn{Conn: nc}
	return &client{
		srv: s, name: name, conn: nc, out: out, enc: protocol.NewEncoder(out),
		done: make(chan struct{}), wake: make(chan struct{}, 1), ended: make(chan struct{}),
		views: map[string]*view{}, sentSide: map[string]int64{},
	}
}

// serve reads the client's messages until it goes.
func (c *client) serve() {
	defer func() {
		close(c.ended)
		if c.improving != nil {
			c.improving()
		}
		if !c.isLeaving() { // else its tabs are still to be saved as they are, and close drops it
			c.drop()
		}
	}()
	go c.write()
	dec := protocol.NewDecoder(c.conn)
	for {
		m, err := dec.Next()
		var syntax *json.SyntaxError
		var typ *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syntax) || errors.As(err, &typ):
			c.send(protocol.Message{Type: protocol.TypeError, Text: "a message that isn't valid: " + err.Error()})
			continue
		case err != nil:
			return
		}
		from := perflog.Begin()
		stays := c.handleInTime(m)
		if m.Type != protocol.TypeCall { // call times those
			perflog.End(perflog.Message, typeName(m.Type), from)
		}
		if !stays {
			return
		}
	}
}

// handleInTime is handle, but a new tab that's slow to start doesn't
// keep the reader, which every key in the window comes through: it carries on
// without it. The window keeps what's typed for that tab until it's there.
// Until then it can't have another, or pressing the key again would leave two.
func (c *client) handleInTime(m protocol.Message) bool {
	if m.Type != protocol.TypeNew && m.Type != protocol.TypeSpaceTab && m.Type != protocol.TypePick {
		return c.handle(m)
	}
	select {
	case <-c.starting:
	default:
		if c.starting != nil {
			c.fail(m.ID, "The last tab you asked for is still starting")
			return true
		}
	}
	done, going := make(chan struct{}), true
	go func() { defer close(done); going = c.handle(m) }()
	late := time.NewTimer(starting.HeldAfter())
	defer late.Stop()
	select {
	case <-done:
		return going
	case <-late.C:
		c.starting = done
		c.send(protocol.Message{Type: protocol.TypeInfo, Text: "The new tab is slow to start. InOut is still trying"})
		return true
	}
}

// answer replies to a call. Written here rather than queued: the
// connection is closed next, and a call is never a window, so nothing else
// is ever sent on it.
func (c *client) answer(m protocol.Message) {
	reply := protocol.Message{Type: protocol.TypeReply, ID: m.ID}
	if err := c.srv.notItsTab(m, c.conn); err != nil {
		var why unplaced
		if errors.As(err, &why) && m.Op == "hook" {
			reply.Data, _ = json.Marshal(hookRefused(m.Args, why))
		} else {
			reply.Error = err.Error()
		}
	} else if m.Op == improveRunOwn {
		reply.Error = "only InOut says whose a call is"
	} else {
		m.PID = callerPID(c.conn)
		if m.Op == improveRunOp && c.srv.usersOwn(m.PID, m.Caller, nil) {
			m.Op = improveRunOwn
		}
		reply = c.srv.call(m)
	}
	c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	if err := c.enc.Send(reply); errors.Is(err, protocol.ErrTooLong) {
		c.enc.Send(protocol.Message{Type: protocol.TypeReply, ID: m.ID, Error: "the answer to " + m.Op + " was too long to send"})
	}
}

// handle acts on one message. It reports false when the client should be dropped.
func (c *client) handle(m protocol.Message) bool {
	c.mu.Lock()
	greeted, watching := c.greeted, c.watching
	c.mu.Unlock()
	if watching {
		return false // a watcher only listens
	}
	if m.Type == protocol.TypeCall {
		if greeted {
			c.fail(m.ID, "a call has to be the first message on its own connection")
			return true
		}
		// A watcher holds its connection open to be sent deliveries; every
		// other call is answered once.
		if m.Op == "deliveries-watch" {
			return c.watch(m)
		}
		if m.Op == "tools" {
			c.tools(m)
			return false
		}
		if m.Op == "theme-watch" { // it's only told colours, so any program may
			c.watchTheme()
			return true
		}
		if m.Op == "settings" { // it may have to ask the user, who can take minutes
			c.callSettings(m)
			return true
		}
		if m.Op == "act" { // and so may a plugin's command
			if _, _, _, ok := c.srv.pluginAction(m.Args); ok {
				c.actPlugin(m)
				return true
			}
		}
		if takesYes(m.Op) {
			c.callAsking(m)
			return true
		}
		if m.Op == "ask" {
			c.askUser(m)
			return true
		}
		c.answer(m)
		return false
	}
	if c.refusedAsWindow(m) {
		return true
	}
	if !greeted && m.Type != protocol.TypeHello && c.may() != mayRestart {
		c.fail(m.ID, "say hello first")
		return true
	}
	switch m.Type {
	case protocol.TypeHello:
		if m.Version != protocol.Version {
			// Written here rather than queued: the client is dropped next,
			// and this is the only way it learns why.
			c.conn.SetWriteDeadline(time.Now().Add(time.Second))
			c.enc.Send(protocol.Message{Type: protocol.TypeError, ID: m.ID,
				Text: fmt.Sprintf("this server speaks protocol version %d, not %d", protocol.Version, m.Version)})
			return false
		}
		may, err := c.srv.windowFrom(peerPID(c.conn))
		if err != nil {
			c.refuseHello(m.ID, err)
			return false
		}
		if may == mayRestart {
			c.mu.Lock()
			c.mayDo = may
			c.mu.Unlock()
			c.send(protocol.Message{Type: protocol.TypeWelcome, Version: protocol.Version, Build: c.srv.build})
			return true // it's no window, so it's sent nothing else
		}
		welcome := protocol.Message{Type: protocol.TypeWelcome, Version: protocol.Version, Build: c.srv.build,
			TakesActive: true, TakesFind: true, TakesFinished: true, TakesSplits: true, NeedsYou: c.srv.tabs.needsYou(c.srv.outOfFocus), Light: c.srv.lightSide()}
		if may == mayShow {
			welcome.TakesSplits, welcome.ShowsOnly = false, onlyShows
			m.TakesAsks, m.TakesActs = false, false // they go to a window that can answer
		}
		c.send(welcome)
		c.mu.Lock()
		c.mayDo = may
		c.takesChanges = m.TakesTabChanges // before any list can go
		c.takesAsks = m.TakesAsks
		c.takesActs = m.TakesActs
		c.front = frontOf(m.Front)
		c.marksRead = m.MarksRead
		c.mu.Unlock()
		c.srv.sendFirstSplits(c, m.Build)
		c.srv.greeted(c)
		c.srv.sendTabsTo([]*client{c})
		c.srv.sendPluginsTo([]*client{c})
		c.srv.sendListsTo(c)
		c.srv.sendProjectSettingsTo(c)
		c.srv.sendDecides([]*client{c})
		c.srv.sendAsksTo(c)
		c.srv.sendAwayTo(c)
		c.srv.sendFinishTo(c)
		c.srv.sendGoesTo(c)
		c.srv.sendCarryTo(c)
	case protocol.TypeAct:
		c.srv.actAnswered(c, m)
	case protocol.TypeShow:
		c.mu.Lock()
		c.searchFrom, c.viewing, c.behind = m.SearchFrom, m.Viewing, m.Behind
		if c.panesHid = m.HiddenPanes; len(m.Shown) > 0 {
			c.hiddenBy = m.Shown[0].Tab
		}
		c.mu.Unlock()
		c.show(m.Shown, m.Focused, m.Covered, m.Input, m.Asked)
		if c.may() == mayAll {
			c.srv.moveStrip(c, m.Strip)
		}
		if m.Input {
			c.listTaken()
			c.srv.used(c) // A clicked a tab here
		}
	case protocol.TypeKey:
		if m.Key == nil {
			c.fail(m.ID, "a key message needs a key")
			return true
		}
		k := m.Key.UV()
		if t := c.srv.tabs.Get(m.Tab); t != nil && t.Record.Asleep && k.Mod&uv.ModCtrl != 0 {
			// Kept for its Claude, a ctrl+c would end it as it starts.
			if c.srv.asksWhere(m.Tab) {
				go c.srv.askWhere(m.Tab, c)
			} else {
				c.srv.wakeAsleep(m.Tab)
			}
			return true
		}
		if endsProgram(k) {
			c.settledIn(m.Tab) // before it can end
		}
		// What it leaves half typed is noted in its turn, so a session's text
		// that comes next in the queue sees it.
		if id := c.inputIn(m, "a key", func(id string, tm *term.Term) {
			if c.unread(id, m, tm) {
				return
			}
			c.srv.tabs.keyed(id)
			c.srv.tabs.userIn(id, true)
			c.srv.keyTyped(id, k)
			c.srv.draftTaken(id)
			// Answering an ask always takes a key; pastes and the wheel don't count.
			c.srv.tabs.Answered(id)
			tm.SendKey(k)
		}); id != "" {
			if isCtrlZ(k) {
				c.srv.carryOn(id, func(text string) { c.send(protocol.Message{Type: protocol.TypeInfo, Tab: id, Text: text}) })
			}
		}
	case protocol.TypePaste:
		c.inputIn(m, "a paste", func(id string, tm *term.Term) {
			if c.unread(id, m, tm) {
				return
			}
			if m.Text != "" {
				c.srv.drafting(id, true)
				c.srv.tabs.userIn(id, true)
				c.srv.draftTaken(id)
			}
			tm.Paste(m.Text)
		})
	case protocol.TypeWheel:
		c.input(m, "a wheel notch", func(tm *term.Term) {
			tm.Wheel(m.Up, m.X, m.Y, uv.KeyMod(m.Mod), cmp.Or(c.srv.tabs.cfg().WheelLines, wheelstep.Usual))
		})
	case protocol.TypeMouse:
		if m.Mouse == nil {
			c.fail(m.ID, "a mouse message needs its event")
			return true
		}
		if m.Mouse.Kind != protocol.MousePress && c.srv.tabs.Get(m.Tab) == nil {
			return true // the press ended its tab (a click on quit, say)
		}
		if m.Mouse.Kind == protocol.MouseMotion && m.Mouse.Button == 0 && !c.srv.tabs.isReturning(m.Tab) {
			// The pointer passing over isn't A using the tab or the window.
			if c.srv.inputBehind(m.Tab) {
				return true // the rest of the queue is for keys
			}
			c.srv.input(m.Tab, "the pointer", func(in *tabInput) {
				in.withTerm(c.srv, func(tm *term.Term) { tm.Mouse(*m.Mouse) })
			})
			return true
		}
		c.inputIn(m, "a mouse event", func(id string, tm *term.Term) {
			if m.Mouse.Kind == protocol.MousePress && len(tm.Modes().Mouse) > 0 {
				c.srv.tabs.userIn(id, true)
			}
			tm.Mouse(*m.Mouse)
		})
	case protocol.TypeHistory:
		// A window left scrolled back on a busy tab asks for history on
		// every screen, so asking isn't a sign A is there. What A does to
		// scroll (a key, click or wheel notch) already counts.
		c.history(m)
	case protocol.TypeRewind:
		c.rewind(m)
	case protocol.TypeActive:
		// The window A is scrolling or searching in is the one in use.
		c.srv.usedByHand(c)
	case protocol.TypeNotifications:
		c.send(protocol.Message{Type: protocol.TypeNotifications, ID: m.ID, Notifications: c.srv.history.list()})
	case protocol.TypeClosedTabs:
		c.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: m.ID, Closed: c.srv.tabs.closedInfo()})
	case protocol.TypeFinished:
		if len(m.Finished) > 0 {
			c.srv.used(c)
		}
		go c.finished(m) // it runs git and ps
	case protocol.TypeReopen:
		c.srv.used(c) // A asked here
		// Starting the tab's program takes a moment: never on the reader.
		go c.reopen(m)
	case protocol.TypeOpenWhere:
		go c.openWhere(m)
	case protocol.TypeNew:
		if m.FloatShell {
			// In the project's folder, or the one open's for a global shell.
			cwd := paths.ProjectDir(m.Project)
			if m.Project == "" {
				cwd = c.tabCwd(m.Tab)
			}
			c.opened(m.ID)(c.srv.tabs.NewFloatShell(m.Project, cwd))
			return true
		}
		if m.FloatOf != "" && m.Space != "" {
			if _, err := c.srv.openSpace(m.FloatOf, m.Space); err != nil {
				c.fail(m.ID, err.Error())
			}
			return true
		}
		if m.FloatOf != "" && m.Pin != "" {
			c.opened(m.ID)(c.srv.tabs.OpenPin(m.FloatOf, m.Pin))
			return true
		}
		if m.FloatOf != "" {
			// An older window's ask for a shell of that tab's, which no tab
			// has now. Never a new tab, which is what it would be below.
			c.fail(m.ID, "InOut was updated. Close this window ("+cmp.Or(keys.Resolve(c.srv.tabs.cfg()).KeyFor(keys.Detach), `"`+keys.Detach.Label()+`" in the palette`)+") and run inout again.")
			return true
		}
		if m.Kind == "shell" && m.Cwd != "" && !there(m.Cwd) {
			c.fail(m.ID, "That folder has been taken away") // and not one in the home folder
			return true
		}
		if m.Kind == "shell" && c.srv.isGoFolder(m.Cwd) && sameplace.Real(m.Cwd) != m.Cwd {
			c.fail(m.ID, "That folder is now a link to another, so no shell was opened in it")
			return true
		}
		if m.Kind == "claude" && m.Agent == "" {
			if err := c.srv.tabs.plainClaude(); err != nil {
				c.fail(m.ID, err.Error()+`. "`+keys.NewAgentTab.Label()+`" in the palette starts another.`)
				return true
			}
		}
		// From the tab the window named (the one under the harness's
		// float), else the tab A is on (under any float), in the
		// folder of the one named or focused.
		from, on := c.focusedNow(), c.onNow()
		if m.Tab != "" && c.srv.tabs.Get(m.Tab) != nil {
			from, on = m.Tab, c.srv.lookTab(m.Tab)
		} else if p, err := c.srv.project(m.Project); m.Project != "" && err == nil && !p.Archived {
			c.newTabIn(p, m) // one with no tabs, whose repo's main agent the window is on
			return true
		} else if p, ok := c.nothingOpenIn(on); ok {
			c.newTabIn(p, m)
			return true
		}
		cwd := m.Cwd
		if cwd == "" {
			cwd = c.tabCwd(from) // New falls back to $HOME
		}
		project := ""
		if t := c.srv.tabs.Get(on); t != nil {
			project = t.Record.ProjectID
		}
		if m.Agent != "" {
			choice, err := c.srv.startListed(m.Agent, project)
			if err != nil {
				c.fail(m.ID, err.Error())
				return true
			}
			c.openedFrom(on, m.ID)(c.srv.tabs.newOnFromWindow(on, choice, cwd, m.Name))
			return true
		}
		if m.Kind == "claude" {
			c.openedFrom(on, m.ID)(c.srv.tabs.newOnFromWindow(on, c.srv.newClaude(project), cwd, m.Name))
			return true
		}
		tab, err := c.srv.tabs.NewFromWindow(on, m.Kind, cwd, m.Name, m.Argv)
		c.openedFrom(on, m.ID)(tab, err)
		c.typeFirst(tab, m)
	case protocol.TypeAgents:
		project := m.Project
		if project == "" && !m.Global {
			project = c.projectNow()
		}
		c.send(protocol.Message{Type: m.Type, ID: m.ID, Agents: c.srv.agentChoices(project)})
	case protocol.TypeSpaceTab:
		tab, err := c.srv.openSpaceTab(m.Project, m.Space)
		if err != nil {
			c.fail(m.ID, err.Error())
			return true
		}
		c.srv.sendTabsTo([]*client{c})
		c.send(protocol.Message{Type: m.Type, ID: m.ID, Project: m.Project, Tab: tab.Record.ID})
	case protocol.TypePin:
		if err := c.srv.tabs.AddPin(m.Tab, m.Text); err != nil {
			c.fail(m.ID, err.Error())
		}
	case protocol.TypeUnpin:
		c.srv.tabs.RemovePin(m.Tab, m.Pin)
	case protocol.TypeClearAgentNotes:
		c.srv.tabs.ClearAgentNotes(m.Tab)
	case protocol.TypePoints:
		c.points(m)
	case protocol.TypePointsDismiss:
		c.srv.used(c)
		c.srv.tabs.dismissPoint(m.Tab, m.Name, m.Index)
	case protocol.TypeStuckDismiss:
		c.srv.used(c)
		c.srv.dismissStuck(m.Tab, m.Name)
	case protocol.TypeWhenStuck:
		c.srv.used(c)
		if err := c.srv.setWhenStuck(m.Tab, m.Text); err != nil {
			c.fail(m.ID, err.Error())
		}
	case protocol.TypeDecides:
		c.srv.used(c)
		if err := c.srv.askSteps(m.Tab, m.Project, m.Index); err != nil {
			c.fail(m.ID, err.Error())
		}
	case protocol.TypeEndWaits:
		go c.srv.endedByUser(m.Tab, m.ID) // it writes a file
	case protocol.TypeImprove:
		c.improve(m)
	case protocol.TypeRecord:
		c.record(m)
	case protocol.TypeToCopy:
		go c.toCopy(m) // it reads a file
	case protocol.TypeFind:
		c.find(m)
	case protocol.TypeClose:
		// Close writes to the holder, which a stuck tab may not read: in
		// its own goroutine, so the reader carries on whatever happens.
		c.settledIn(m.Tab)
		go c.srv.closeSoon(m.Tab, whyWindow, c, false, nil)
	case protocol.TypeClosingHold:
		c.srv.closeHolds(c)
	case protocol.TypeFocusMode:
		c.srv.setFocus(m.Project)
	case protocol.TypeGoodMoment:
		// It writes a file: never on the reader.
		if c.srv.begin() {
			go func() {
				defer c.srv.wg.Done()
				c.srv.stopMoments()
			}()
		}
	case protocol.TypeRename:
		c.srv.tabs.Rename(m.Tab, m.Name)
	case protocol.TypeMove:
		c.srv.used(c) // A moved a tab here
		c.srv.tabs.Move(m.Tab, m.To)
	case protocol.TypePick:
		c.pick(m)
	case protocol.TypeSplits:
		c.srv.takeSplits(c, m)
	case protocol.TypeSideClose:
		c.srv.used(c)
		c.closeSide(m)
	case protocol.TypeDevServer:
		c.srv.used(c)
		if !c.srv.begin() {
			return true
		}
		go func() {
			defer c.srv.wg.Done()
			c.sayHow("", func() (string, error) { return c.devServer(m) })
		}()
	case protocol.TypeAsk:
		c.srv.used(c)
		c.askAnswer(m)
	case protocol.TypePopupAnswer:
		c.popupAnswer(m)
	case protocol.TypeListChosen:
		c.listChosen(m)
	case protocol.TypeListOpened:
		c.listOpened(m)
	case protocol.TypeInputAnswer:
		c.inputAnswer(m)
	case protocol.TypeCommand:
		c.command(m)
	case protocol.TypePanel:
		c.panel(m)
	case protocol.TypeSettingsChanged:
		c.srv.settingsChanged(c)
	case protocol.TypeThemeSide:
		c.srv.showSide(m.Light, m.ID, c)
	case protocol.TypeProject:
		c.srv.used(c)
		c.mu.Lock()
		c.picking = m.Asked
		c.mu.Unlock()
		c.switchProject(m)
		c.mu.Lock()
		c.takePickLocked() // it may have been refused
		c.mu.Unlock()
		c.listTaken()
	case protocol.TypeNext, protocol.TypePrevious:
		c.srv.used(c)
		delta := 1
		if m.Type == protocol.TypePrevious {
			delta = -1
		}
		c.step(delta)
	case protocol.TypeGoToNumber:
		c.srv.used(c)
		c.goToNumber(m.Index)
	case protocol.TypeMoveTab:
		c.srv.used(c)
		// Writes the projects store: never on the reader.
		was := c.srv.tabs.Get(m.Tab)
		c.afterMoves(true, func() { c.moveTab(m, was != nil) })
	case protocol.TypeNewProject:
		c.srv.used(c)
		// Starting the main agent takes a moment: never on the reader.
		go c.newProject(m)
	case protocol.TypeRepoHome:
		c.srv.used(c)
		go func() {
			if _, err := c.srv.repoHomeFor(m.Project); err != nil {
				c.failFor(m.ID, "", err)
				return
			}
			c.srv.resendTabs()
			c.send(protocol.Message{Type: protocol.TypeRepoHome, ID: m.ID, Project: m.Project})
		}()
	case protocol.TypeArchiveProject:
		c.srv.used(c)
		// After a move that's still going: the tab may be leaving the project.
		c.afterMoves(false, func() {
			if c.keptIn(m.Project) {
				p, _ := c.srv.project(m.Project)
				c.fail(m.ID, p.Name+" wasn't archived, as a session couldn't be moved out of it.")
			} else if err := c.srv.archiveProject(m.Project, c); err != nil {
				c.fail(m.ID, err.Error())
			}
		})
	case protocol.TypeRestoreProject:
		c.srv.used(c)
		c.afterMoves(false, func() { // as archiving it may be waiting for one
			if err := c.srv.restoreProject(m.Project); err != nil {
				c.fail(m.ID, err.Error())
			}
		})
	case protocol.TypeRenameProject, protocol.TypeProjectSet:
		c.srv.used(c)
		// Never on the reader: a repo asks git, and a save may wait for another
		// program's. One at a time, in the order they were asked for.
		before, done := c.projectSet, make(chan struct{})
		c.projectSet = done
		go func() {
			defer close(done)
			if before != nil {
				<-before
			}
			var err error
			switch {
			case m.Type == protocol.TypeRenameProject:
				err = c.srv.setForProject(m.Project, "name", m.Name, false)
			case m.Undoes != "":
				seen, _ := time.Parse(time.RFC3339Nano, m.Text)
				err = c.srv.undoForProject(m.Project, settingslog.Change{ID: m.Undoes, At: seen})
			default:
				err = c.srv.setForProject(m.Project, m.Name, m.Text, m.Clear)
			}
			kept := ""
			if errors.Is(err, settingslog.ErrNotNoted) {
				log.Printf("server: a change to project %s: %v", m.Project, err)
				kept, err = settingslog.ErrNotNoted.Error(), nil
			}
			switch {
			case err != nil:
				c.fail(m.ID, err.Error())
			case m.Type == protocol.TypeRenameProject:
				if kept != "" {
					c.fail("", "The project's new name is saved, but it can't be undone.")
				}
			default:
				c.send(protocol.Message{Type: protocol.TypeProjectSet, ID: m.ID, Project: m.Project, Name: m.Name, Text: kept})
			}
		}()
	case protocol.TypeForum:
		c.srv.used(c)
		// Opening the forum tab starts a program: never on the reader.
		go c.goToForum(m)
	case protocol.TypeBoard:
		c.srv.used(c)
		// Opening the board tab starts a program: never on the reader.
		go c.goToBoard(m)
	case protocol.TypeNotes:
		c.srv.used(c)
		// Waits for an editor that's closing, and starts one: never on the
		// reader.
		go c.goToNotes(m)
	case protocol.TypeForumAt:
		// Opening a forum tab holds the lock: never on the reader.
		go c.srv.forumAt(m.Project, m.Text)
	case protocol.TypeForumSeen:
		// Reads the forum file and writes the projects store: never on
		// the reader.
		go func() {
			if err := c.srv.markForumSeen(m.Project); err != nil {
				log.Printf("server: can't mark the forum of %q seen: %v", m.Project, err)
			}
		}()
	case protocol.TypeForumAll:
		// Reads every project's forum file: never on the reader.
		go func() {
			c.send(protocol.Message{Type: protocol.TypeForumAll, ForumAll: c.srv.allForumPosts()})
		}()
	case protocol.TypeAway:
		// Reads every project's files and asks git: never on the reader.
		if !c.srv.begin() {
			return true
		}
		go func() {
			defer c.srv.wg.Done()
			if a := m.Away; a != nil {
				c.send(protocol.Message{Type: protocol.TypeAway, Away: c.srv.awayIn(a.From, a.To, a.None)})
				return
			}
			c.send(protocol.Message{Type: protocol.TypeAway, Away: c.srv.awayPage()})
			// No longer to be offered. This window hears it too: the key that
			// opened the page may have had it offered again.
			for _, w := range c.srv.windows() {
				w.send(protocol.Message{Type: protocol.TypeAway})
			}
		}()
	case protocol.TypeHarness:
		c.srv.used(c)
		// Opening the harness can mean starting it fresh, which takes a
		// few seconds: never on the reader.
		go c.harness(m)
	case protocol.TypeReload:
		// A swap or restart takes a while: never on the reader.
		go c.reload(m.Tab)
	case protocol.TypeReloadAll:
		go c.reloadAll()
	case protocol.TypeCarryOn:
		go c.carryOnStopped()
	case protocol.TypeStopPrograms:
		c.srv.used(c)
		go c.stopPrograms(m.Tab, m.Text)
	case protocol.TypeCarryAt:
		go c.carryAt(m.Project, m.Text)
	case protocol.TypeClosing:
		go c.askClosing(m.Tab)
	case protocol.TypeTour:
		if m.Name == protocol.TourAsk {
			c.srv.used(c)
		}
		go c.tour(m)
	case protocol.TypeLooseEnds:
		c.srv.used(c)
		go c.looseEnds(m)
	case protocol.TypeFinishUp:
		go c.finishUp()
	case protocol.TypeFinishLook:
		go c.srv.finishAgain()
	case protocol.TypeFinishUndo:
		go c.finishUndo()
	case protocol.TypeCommands:
		c.srv.used(c)
		go c.commands(m)
	case protocol.TypeGoes:
		if m.Goes == nil || m.Goes.Do != protocol.GoesLook { // a page looks by itself
			c.srv.used(c)
		}
		if !c.srv.begin() {
			return true
		}
		go func() { // git and the worktrees take a while: never on the reader
			defer c.srv.wg.Done()
			c.goes(m)
		}()
	case protocol.TypeRestart:
		c.srv.stop(stopRestart)
	case protocol.TypeShutdown:
		c.srv.stop(stopShutdown)
	default:
		c.fail(m.ID, fmt.Sprintf("unknown message type %q", m.Type))
	}
	return true
}

func (c *client) fail(id, text string) {
	c.send(protocol.Message{Type: protocol.TypeError, ID: id, Text: text})
}

// show sets what the client shows. A tab it starts showing, or shows at a
// new size, gets a full screen. The client becomes the last user of every
// tab it shows, each sized as it shows it. covered says a page of the
// window's own is over them, so none counts as shown (see shownInWindow).
// One that isn't A's own input is ignored while the window is being moved
// to another tab (see stale). asked is the number of A's move that it is, 0
// for none.
func (c *client) show(shown []protocol.ShownTab, focused string, covered, input bool, asked int) {
	c.showIf(nil, shown, focused, covered, input, asked)
}

// showIf is show. With late, the show ignored that this is, it does nothing
// unless that's still the last one.
func (c *client) showIf(late *protocol.Message, shown []protocol.ShownTab, focused string, covered, input bool, asked int) {
	c.showing.Lock()
	defer c.showing.Unlock()
	want := map[string]protocol.ShownTab{}
	for _, st := range shown {
		if st.Cols >= 1 && st.Rows >= 1 {
			want[st.Tab] = st
		}
	}
	c.mu.Lock()
	if c.closed || late != nil && c.ignored != late {
		c.mu.Unlock()
		return
	}
	c.took = max(c.took, asked)
	base := ""
	if len(shown) > 0 {
		base = shown[0].Tab
	}
	if !input && c.stale(base) {
		if late == nil { // else another move has begun, with a wait of its own
			c.ignoreLocked(&protocol.Message{Shown: shown, Focused: focused, Covered: covered})
			then := c.showEarly(want, focused, base, covered)
			c.mu.Unlock()
			then()
			return
		}
		c.mu.Unlock()
		return
	}
	c.ignoreLocked(nil)
	c.early = nil // from here it's shown or not as this show says
	if input || base != c.moving {
		c.stayLocked()
	}
	held := c.heldLocked()
	var left []string
	for id, v := range c.views {
		if _, ok := want[id]; !ok {
			close(v.stop)
			delete(c.views, id)
			left = append(left, id)
		}
	}
	changed := map[string]*view{}
	came := map[string]bool{} // those no show has had since the window came to them
	for id, st := range want {
		v := c.views[id]
		if v == nil {
			v = c.startView(id)
		}
		came[id], v.fresh = v.fresh, false
		if v.cols == st.Cols && v.rows == st.Rows {
			continue
		}
		v.cols, v.rows, v.full = st.Cols, st.Rows, true
		changed[id] = v
	}
	if covered && !c.covered {
		// A page came over the tabs it still shows: A has stopped looking
		// at them, as if the window had left them.
		for id := range c.views {
			left = append(left, id)
		}
	}
	hidden := map[string]bool{}
	c.panes = nil
	for _, st := range shown {
		if st.Pane && want[st.Tab].Pane {
			c.panes = append(c.panes, st.Tab)
		}
		if !st.Hidden || !want[st.Tab].Hidden {
			continue
		}
		hidden[st.Tab] = true
		if !c.hidden[st.Tab] && !covered && !c.covered {
			left = append(left, st.Tab) // as with covered, for these alone
		}
	}
	uncovered := c.covered && !covered
	first := !c.shown
	c.shown = true
	focusedWas := c.focused
	c.focused = focused
	baseWas := c.base
	c.base = base
	c.dropping = ""
	c.covered, c.hidden = covered, hidden
	let := without(held, append(c.heldLocked(), left...))
	c.mu.Unlock()
	if c.may() != mayAll {
		// It's sent the screens as they are, and nothing else comes of it: the
		// tab keeps its size and its flag, and doesn't count as seen.
		c.follow(focused)
		c.nowPlaced()
		for _, v := range changed {
			v.redraw()
		}
		return
	}
	c.srv.tabs.onScreen(shownOrder(shown, focused)...)
	if covered {
		c.srv.moveFocus(c, "")
	} else {
		c.srv.moveFocus(c, focused)
	}
	c.arrived(focused)
	c.srv.focusMoved(c, focused)
	if focused != focusedWas {
		c.srv.spaceShown(c, focused)
	}
	c.follow(focused)
	if first && focused != base {
		// Connected again with a float up: the window is where the tab
		// under it is, which no later show says until the float closes.
		if r, ok := c.srv.tabs.listedRecord(base); ok && r.InBar() {
			c.followTo(r, func() bool { return c.base == base })
		}
	}
	c.nowPlaced()
	c.stoppedShowing(left, baseWas)
	c.srv.letGo(let)
	for id, st := range want {
		if c.srv.tabs.Get(id) != nil {
			c.srv.tabs.SetLastUser(id, c.name)
		}
		v := changed[id]
		// The redraw comes after the resize, so the full screen is at the new size.
		c.srv.resize(id, st.Cols, st.Rows, func() {
			if v != nil {
				v.redraw()
			}
		})
		if came[id] || !c.srv.asksWhere(id) { // one they left asleep isn't asked about for a resize
			c.srv.wakeIfIn(id, c)
		}
	}
	if uncovered { // it couldn't be asked about, nor woken, under the page
		for id := range want {
			c.srv.wakeIfIn(id, c)
		}
	}
}

// showEarly starts sending the float an ignored show has open: the user is typing
// in it, whichever tab the window ends up on, and a tab that's stuck can hold
// the move up for moveWait. Where the window is doesn't change. A float shown
// early for a show before, and not in this one, is stopped. c.mu must be
// held; call what it returns once it is released.
func (c *client) showEarly(want map[string]protocol.ShownTab, focused, base string, covered bool) (then func()) {
	st, up := want[focused]
	up = up && focused != base && !covered
	var left []string
	if v := c.early; v != nil && !(up && v.tab == focused) {
		c.early = nil
		if c.views[v.tab] == v && v.tab != c.base {
			close(v.stop)
			delete(c.views, v.tab)
			left = append(left, v.tab)
		}
	}
	on := c.base
	v := c.views[focused]
	if up && v == nil {
		v = c.startView(focused)
		c.early = v
	} else if !up || focused == on || v.cols == st.Cols && v.rows == st.Rows {
		return func() { c.stoppedShowing(left, on) }
	}
	v.cols, v.rows, v.full = st.Cols, st.Rows, true
	if c.mayDo != mayAll {
		return v.redraw
	}
	return func() {
		c.stoppedShowing(left, on)
		if c.srv.tabs.Get(focused) != nil {
			c.srv.tabs.SetLastUser(focused, c.name)
		}
		c.srv.resize(focused, st.Cols, st.Rows, v.redraw)
	}
}

// moveWait is how long a move to a tab may go unheard before the window's
// shows count again: a tab whose program is stuck may never be sized, and
// the window is told of the move only after that.
const moveWait = 5 * time.Second

// stale reports whether a show with tab base under it is one the window sent
// before it heard that the server was moving it to another tab: it would
// undo the move. The window shows the tab it's moved to once it has heard, so
// nothing the show said is lost. c.mu must be held.
func (c *client) stale(base string) bool {
	return c.moving != "" && base != c.moving && time.Since(c.movingSince) < moveWait
}

// heard ends the move to tab id, if that's the one going on: the window has
// been told of it, or can't be.
func (c *client) heard(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.moving == id {
		c.moving = ""
		c.ignoreLocked(nil)
	}
}

// ignoredOn is the show ignored since the window was moved off tab id, nil
// for none. Moved back there before it heard it had left, the window has
// nothing more to say, so that show counts after all (see backTo). c.mu
// must be held.
func (c *client) ignoredOn(id string) *protocol.Message {
	if m := c.ignored; m != nil && len(m.Shown) > 0 && m.Shown[0].Tab == id {
		return m
	}
	return nil
}

// backTo has show m (see ignoredOn) count, now the window has been moved
// back to tab id, unless A has gone on from there since.
func (c *client) backTo(id string, m *protocol.Message) {
	if m == nil {
		return
	}
	c.mu.Lock()
	on := c.focused == id && c.base == id
	c.mu.Unlock()
	if on {
		c.show(m.Shown, m.Focused, m.Covered, false, 0)
	}
}

// stayLocked ends any move the window hasn't heard of, as A or the server
// has taken it somewhere else since: it's no longer told. c.mu must be held.
func (c *client) stayLocked() {
	if c.moving == "" {
		return
	}
	if v := c.views[c.moving]; v != nil {
		v.focus = false
	}
	for _, q := range c.screens {
		q.msg.Focused = ""
	}
	c.moving = ""
}

// ignoreLocked keeps m as the last show ignored, nil for none. Once the move
// going on is given up it counts (see showLate), unless something has taken
// its place by then. c.mu must be held.
func (c *client) ignoreLocked(m *protocol.Message) {
	if c.ignoredTimer != nil {
		c.ignoredTimer.Stop()
		c.ignoredTimer = nil
	}
	c.ignored = m
	if m != nil {
		c.ignoredTimer = time.AfterFunc(time.Until(c.movingSince.Add(moveWait)), func() { c.showLate(m) })
	}
}

// showLate has show m, ignored during a move, count now that the move has
// gone unheard for moveWait: it's still where the window is, which won't say
// so again. It does nothing once m isn't the last thing said.
func (c *client) showLate(m *protocol.Message) {
	c.showIf(m, m.Shown, m.Focused, m.Covered, false, 0)
}

// startView starts showing tab id. c.mu must be held.
func (c *client) startView(id string) *view {
	v := &view{tab: id, dirty: make(chan struct{}, 1), stop: make(chan struct{}), fresh: true}
	c.views[id] = v
	go c.runView(v)
	return v
}

// input makes the client the last user of the tab m names (the focused tab
// when m names none) and has the tab's input goroutine size it as the client
// shows it and then run f on its Term. It returns the tab's id, or "" when
// there is no such tab or the tab isn't taking input.
func (c *client) input(m protocol.Message, what string, f func(*term.Term)) string {
	return c.inputIn(m, what, func(_ string, tm *term.Term) { f(tm) })
}

// inputIn is input for an f that also takes the tab's id.
func (c *client) inputIn(m protocol.Message, what string, f func(id string, tm *term.Term)) string {
	c.mu.Lock()
	id := m.Tab
	if id == "" {
		id = c.focused
	}
	var cols, rows int
	if v := c.views[id]; v != nil {
		cols, rows = v.cols, v.rows
	}
	c.mu.Unlock()
	if c.srv.tabs.isReturning(id) {
		return "" // typed just after a restart: dropped, as while there's no server
	}
	if c.srv.tabs.Get(id) == nil {
		c.fail(m.ID, "no such tab")
		return ""
	}
	c.srv.tabs.SetLastUser(id, c.name)
	c.srv.used(c)
	if c.srv.asksWhere(id) {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			go c.srv.askWhere(id, c) // again, for one they left asleep
		}
		return ""
	}
	if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste || m.Mouse != nil && m.Mouse.Kind == protocol.MousePress {
		c.srv.userCame(id, 1)
	}
	typed := time.Now()
	queued := c.srv.input(id, what, func(in *tabInput) {
		if !in.untilStarted(c.srv, typed) {
			return
		}
		clears := m.Key != nil && m.Key.Interrupts() // it runs nothing, so it never waits
		if typed.Before(in.quiet) && (m.Type == protocol.TypeKey || m.Type == protocol.TypePaste) && !clears {
			// Pressed before they can have read what was typed for them. The wait
			// starts again, or a held enter, or a line still being typed, would
			// outlast it.
			in.waitFrom(typed)
			if !in.saidQuiet {
				in.saidQuiet = true
				c.send(protocol.Message{Type: protocol.TypeInfo, Tab: id, Text: "Read the command first, then press enter: it has only just been typed for you"})
			}
			return
		}
		if cols > 0 {
			in.resize(c.srv, cols, rows)
		}
		in.withTerm(c.srv, func(tm *term.Term) { f(id, tm) })
	})
	if !queued {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			c.srv.typedLost(id)
		}
		return ""
	}
	return id
}

// shownSize is the size the client shows tab id at, if it shows it.
func (c *client) shownSize(id string) (cols, rows int, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.views[id]; v != nil {
		return v.cols, v.rows, true
	}
	return 0, 0, false
}

// nothingOpenIn is the project the window is in while the tab it's on, on,
// isn't one of the project's: A picked one with no tabs. ok is false at the
// top level, and with a tab of the project open.
func (c *client) nothingOpenIn(on string) (p work.Project, ok bool) {
	id := c.projectNow()
	if id == "" {
		return p, false
	}
	if tab := c.srv.tabs.Get(on); tab != nil && tab.Record.InBar() && tab.Record.ProjectID == id {
		return p, false
	}
	p, err := c.srv.project(id)
	return p, err == nil && !p.Archived
}

// newTabIn opens the tab m asks for at the top of project p, in the folder
// m names, else the project's, else the home folder: the folder of the tab
// A left is another project's.
func (c *client) newTabIn(p work.Project, m protocol.Message) {
	cwd := m.Cwd
	if cwd == "" {
		cwd, _, _ = projectRepo(p, c.srv.tabs.List())
	}
	o := Opening{Kind: m.Kind, Cwd: cwd, Name: m.Name, Argv: m.Argv, Project: p.ID, ByUser: true}
	if m.Agent != "" {
		choice, err := c.srv.startListed(m.Agent, p.ID)
		if err != nil {
			c.fail(m.ID, err.Error())
			return
		}
		o.Choice = &choice
	} else if m.Kind == "claude" {
		choice := c.srv.newClaude(p.ID)
		o.Choice = &choice
	}
	tab, err := c.srv.tabs.Open("", o)
	c.openedFrom("", m.ID)(tab, err)
	c.typeFirst(tab, m)
}

// typeFirst has the text that came with m, an ask for a shell, typed in tab,
// which is nil when it didn't open.
func (c *client) typeFirst(tab *Tab, m protocol.Message) {
	if tab != nil && m.Kind == "shell" && m.Cwd != "" && m.Text != "" {
		c.send(protocol.Message{Type: protocol.TypeTyping, ID: m.ID, Tab: tab.Record.ID})
		if m.Commands != nil {
			go c.typeSaved(tab.Record.ID, m)
			return
		}
		go c.typeAtPrompt(m, tab.Record.ID, m.Cwd, goes.Typable, func() {})
	}
}

// openedFrom is opened for a tab of the window's own, asked for from tab
// from, "" for none open in its project.
func (c *client) openedFrom(from, ask string) func(*Tab, error) {
	answer := c.opened(ask)
	return func(tab *Tab, err error) {
		if err == nil {
			c.mu.Lock()
			if c.newFrom == nil {
				c.newFrom = map[string]string{}
			}
			c.newFrom[tab.Record.ID] = from
			c.mu.Unlock()
		}
		answer(tab, err)
	}
}

// settledIn is A having pressed enter or ctrl+d in tab id, or asked to have
// it closed: from then on it's a tab like any other as it goes.
func (c *client) settledIn(id string) {
	c.mu.Lock()
	delete(c.newFrom, id)
	c.mu.Unlock()
}

// endsProgram reports whether k is how A ends a program. The window has the
// same rule (endsProgram in internal/app).
func endsProgram(k uv.Key) bool { return k.String() == "enter" || k.String() == "ctrl+d" }

// backFrom is where the window goes as tab gone ends, when it's a new one A
// asked for here and hasn't pressed enter in: back to the tab they asked
// from, of those left, or nowhere when their project had none open then and
// has none now (empty). ok is false for any other, whose neighbour is next.
// The window works out the same (backFrom in internal/app).
func (c *client) backFrom(gone string, left []string, empty bool) (to string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		from, isNew := c.newFrom[gone]
		switch {
		case !isNew:
			return "", false
		case from == "":
			return "", empty
		case slices.Contains(left, from):
			return from, true
		}
		gone = from // it was new itself, and has gone as well
	}
}

// opened answers the window's ask for a new tab with the one made for it, or
// why there's none.
func (c *client) opened(ask string) func(*Tab, error) {
	return func(tab *Tab, err error) {
		if err != nil {
			c.fail(ask, err.Error())
			return
		}
		c.srv.sendTabsTo([]*client{c})
		c.answerNew(ask, tab.Record.ID)
	}
}

// answerNew tells the window which tab its ask named ask is (see
// protocol.TypeNew), once it has been sent a list with the tab.
func (c *client) answerNew(ask, tab string) {
	if ask != "" {
		c.send(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: tab})
	}
}

// tabCwd is the folder of tab id's program now, the folder last recorded for
// it when it doesn't answer, or "" for no such tab.
func (c *client) tabCwd(id string) string {
	tab := c.srv.tabs.Get(id)
	if tab == nil {
		return ""
	}
	return liveCwd(tab)
}

// liveCwd is the folder of tab's program now, or the folder last recorded
// for it when it doesn't answer.
func liveCwd(tab *Tab) string {
	got := make(chan string, 1)
	go func() { _, _, cwd := tab.Term.Info(); got <- cwd }()
	select {
	case cwd := <-got:
		if cwd != "" {
			return cwd
		}
	case <-time.After(infoWait): // a stuck tab: Info waits to write to its holder
	}
	return tab.Record.Cwd
}

// infoWait is how long new waits for the focused tab's folder: a little
// longer than Info itself waits for an answer.
const infoWait = 1500 * time.Millisecond

// stoppedShowing is the server's, for a window that counts as showing anything.
func (c *client) stoppedShowing(ids []string, base string) {
	if c.may() == mayAll {
		c.srv.stoppedShowing(ids, base)
	}
}

// cameBack is the tab A is on, with the window's focus on focused, having
// been brought back since the window said so: it does what that show
// couldn't.
func (c *client) cameBack(focused string) {
	if c.may() != mayAll {
		return
	}
	c.srv.tabs.SetLastUser(focused, c.name)
	f := &c.srv.focus
	f.mu.Lock()
	on := f.of[focusSeat{c: c}] == focused
	f.mu.Unlock()
	if on {
		c.srv.focusReport(focused, true)
	}
	c.arrived(focused)
	c.srv.focusMoved(c, focused)
}

// vanished deals with tab gone having gone: the client stops showing it, and
// if it had focus, moves on with a full screen that says so. From something
// over another tab (a float, a panel, the harness dropped down) that's the
// tab under it, at its own size, or nothing when nothing was open under it.
// From a tab of the window's own, or with the one under it not among the
// tabs left either, it's the first of its split's other panes, at that one's
// size, or the first of those it hid, at the size that has now, and with none
// next, at the same size. With no next, the client is left without a focused
// tab.
func (c *client) vanished(gone, next string, left []string) {
	c.mu.Lock()
	delete(c.sentSide, gone)
	v := c.views[gone]
	if v != nil {
		close(v.stop)
		delete(c.views, gone)
	}
	// A screen of it still waiting would arrive after the tabs that drop it.
	c.screens = slices.DeleteFunc(c.screens, func(q *queuedScreen) bool {
		if q.msg.Tab == gone {
			close(q.written)
			return true
		}
		return false
	})
	if c.focused != gone || c.closed {
		if c.moving == gone {
			c.moving = ""
			c.ignoreLocked(nil)
		}
		c.mu.Unlock()
		return
	}
	c.focused = ""
	pane := slices.IndexFunc(c.panes, func(id string) bool { return slices.Contains(left, id) && c.views[id] != nil })
	if c.base == "" {
		next = ""
	} else if c.base != gone && slices.Contains(left, c.base) {
		next = c.base
		if under := c.views[next]; under != nil {
			v = under
		}
	} else if pane >= 0 {
		next = c.panes[pane]
		v = c.views[next]
	} else if c.hiddenBy == gone {
		if i := slices.IndexFunc(c.panesHid, func(s protocol.ShownTab) bool { return slices.Contains(left, s.Tab) }); i >= 0 {
			next = c.panesHid[i].Tab
			v = &view{cols: c.panesHid[i].Cols, rows: c.panesHid[i].Rows}
		}
	}
	if next == "" {
		c.moving = ""
		c.ignoreLocked(nil)
		c.mu.Unlock()
		return
	}
	cols, rows := defaultCols, defaultRows
	if v != nil {
		cols, rows = v.cols, v.rows
	}
	n := c.focusLocked(next, cols, rows)
	m := c.ignoredOn(next)
	c.mu.Unlock()
	n.redraw()
	c.srv.focusMoved(c, next)
	c.follow(next)
	c.backTo(next, m)
}

// focusLocked moves the client's focus to tab id at cols by rows, without
// a show: the next screen of it is full and says the focus moved. c.mu must
// be held; redraw the view it returns once it is released.
func (c *client) focusLocked(id string, cols, rows int) *view {
	if id != c.base {
		if c.moving == "" {
			c.ignoreLocked(nil)
		}
		c.stayLocked() // this takes the place of any move before it
		c.moving, c.movingSince = id, time.Now()
		c.ignoreLocked(c.ignored) // waiting for this move now
	}
	n := c.views[id]
	if n == nil {
		n = c.startView(id)
	}
	n.cols, n.rows, n.full, n.focus, n.claim = cols, rows, true, true, true
	n.asked = c.took + 1
	// Until the window says what it shows, the one it was on is a pane in place
	// of the one it goes to, and out of the split there are none. Going to the
	// tab under a float changes none of them.
	if id != c.base {
		if i := slices.Index(c.panes, id); i < 0 || c.base == "" {
			c.panes = nil
		} else {
			c.panes = slices.Clone(c.panes)
			c.panes[i] = c.base
		}
	}
	c.focused, c.base = id, id
	return n
}

// goTo moves the client's focus to tab id, at the size it shows the tab it
// is on (the one under any float), or showed the one it left for a project
// with none. Another pane of that tab's split keeps its own size.
func (c *client) goTo(id string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	cols, rows := defaultCols, defaultRows
	if v := c.views[c.base]; v != nil {
		cols, rows = v.cols, v.rows
	} else if c.base == "" && c.leftCols > 0 {
		cols, rows = c.leftCols, c.leftRows
	}
	if v := c.views[id]; v != nil && slices.Contains(c.panes, id) {
		cols, rows = v.cols, v.rows // it's on screen already, beside that one
	}
	held := c.heldLocked()
	n := c.focusLocked(id, cols, rows)
	let := without(held, c.heldLocked()) // the window's next show finds no change
	m := c.ignoredOn(id)
	c.mu.Unlock()
	n.redraw()
	users := c.may() == mayAll
	if users {
		c.srv.tabs.onScreen(id)
		c.srv.focusMoved(c, id)
	}
	c.follow(id)
	c.backTo(id, m)
	if users {
		c.srv.letGo(let)
	}
	if _, ok := c.srv.tabs.listedRecord(id); !ok {
		c.heard(id) // it has ended already; one ending from here on is for vanished
	}
}

// goToOrStay moves the window to tab, which its ask m was for. With m's Stay
// it answers with the tab instead, and the window stays where it is. Either
// way the window learns of the tab from a list first.
func (c *client) goToOrStay(m protocol.Message, tab string) {
	c.srv.sendTabsTo([]*client{c})
	if m.Stay {
		if !slices.ContainsFunc(c.srv.tabs.forWindows(), func(t *Tab) bool { return t.Record.ID == tab }) {
			c.fail(m.ID, "The "+m.Type+" closed before it could be shown") // it has ended already, or is about to
			return
		}
		c.send(protocol.Message{Type: m.Type, ID: m.ID, Project: m.Project, Tab: tab})
		return
	}
	c.goTo(tab)
}

// showShell asks the window to show float's own shell r in its float, once it
// has been sent a list with it. It's the window that moves, when r is another
// project's.
func (c *client) showShell(r store.TabRecord) {
	c.srv.sendTabsTo([]*client{c})
	c.send(protocol.Message{Type: protocol.TypeShell, Tab: r.ID, Project: r.ProjectID})
}

// leaveTab puts the client in project, which A has gone to and has no tabs,
// on no tab: it stops showing the one it was on, and any panes beside it,
// which then count as any other tab A isn't on. The window knows, having asked, and shows nothing
// there. A float over the tab stays until the window says it's gone. The
// project and the tab change under one lock, as a change to the tab in
// between would have the window follow it back (see followMoved).
func (c *client) leaveTab(project string) {
	c.mu.Lock()
	c.takePickLocked()
	if c.project != project {
		c.project = project
		defer c.srv.sendTabsTo([]*client{c})
	}
	c.stayLocked()
	c.ignoreLocked(nil)
	base := c.base
	if c.closed || base == "" {
		c.mu.Unlock()
		return
	}
	over := c.focused != "" && c.focused != base
	c.base = ""
	if !over {
		c.focused = ""
	}
	if v := c.views[base]; v != nil {
		c.leftCols, c.leftRows = v.cols, v.rows
	}
	var left []string
	for _, id := range append([]string{base}, c.panes...) {
		if v := c.views[id]; v != nil && (id == base || id != c.focused) {
			close(v.stop)
			delete(c.views, id)
			left = append(left, id)
		}
	}
	c.panes = nil
	// One still waiting could say the window is on the tab after all.
	c.screens = slices.DeleteFunc(c.screens, func(q *queuedScreen) bool {
		if q.msg.Tab != base && !slices.Contains(left, q.msg.Tab) {
			return false
		}
		close(q.written)
		return true
	})
	c.mu.Unlock()
	if !over {
		c.srv.moveFocus(c, "")
	}
	c.srv.moveStrip(c, "")
	if len(left) > 0 {
		c.stoppedShowing(left, base)
	}
}

// shows reports whether the window shows tab id.
func (c *client) shows(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.views[id] != nil
}

// inViewLocked is the tabs A can see in the window: those it shows less one
// hidden under a page (its panes too), or none while a page of its own covers them all. c.mu
// must be held.
func (c *client) inViewLocked() []string {
	if c.covered {
		return nil
	}
	return slices.DeleteFunc(slices.Collect(maps.Keys(c.views)), func(id string) bool { return c.hidden[id] })
}

// heldLocked is inViewLocked less the panes without the keys: what A is
// using rather than only seeing. c.mu must be held.
func (c *client) heldLocked() []string {
	return slices.DeleteFunc(c.inViewLocked(), func(id string) bool {
		return id != c.focused && id != c.base && slices.Contains(c.panes, id)
	})
}

// hasPane is whether A can see tab id in a pane without the keys.
func (c *client) hasPane(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Contains(c.panes, id) && slices.Contains(c.inViewLocked(), id)
}

// without is ids less those in less, in a slice of its own.
func without(ids, less []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(less, id) })
}

// projectNow is the project the window is in ("" the top level).
func (c *client) projectNow() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.project
}

// viewingNow is the project A is viewing from its repo's main agent, "" for
// none.
func (c *client) viewingNow() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.viewing
}

// viewingFrom is viewingNow with the window on tab id, else "".
func (c *client) viewingFrom(id string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.base != id {
		return ""
	}
	return c.viewing
}

// on is the tab A is on with the window's focus on focused: the tab under
// it for a float or a panel, whoever it belongs to, as it only shows over
// that. With nothing open under it, it's the float's owner. The harness
// dropped down is a tab like any other: A is on it.
func (c *client) on(focused string) string {
	c.mu.Lock()
	base := c.base
	c.mu.Unlock()
	return c.srv.onTab(focused, base)
}

// onNow is the tab A is on in the window now.
func (c *client) onNow() string {
	c.mu.Lock()
	focused, base := c.focused, c.base
	c.mu.Unlock()
	return c.srv.onTab(focused, base)
}

// onTab is on for a window with tab base under what it shows. It takes the
// tabs' lock, so no client's mu may be held.
func (s *Server) onTab(focused, base string) string {
	if r, ok := s.tabs.listedRecord(focused); !ok || r.InBar() {
		return focused
	}
	if under, ok := s.tabs.listedRecord(base); ok && under.InBar() {
		return base
	}
	return s.lookTab(focused)
}

// follow puts the window in the project of the tab A is on now that its
// focus has just moved to id. A float or panel with nothing open under it
// leaves the window where it is, and so does a tab shown in a float, such as
// a project's forum or the harness, whatever is under it. One gone to as a
// tab, the window's base, puts the window in its project: the harness's is
// the top level.
func (c *client) follow(id string) {
	r, ok := c.srv.tabs.listedRecord(c.on(id))
	if !ok || !r.InBar() {
		return
	}
	c.mu.Lock()
	over := c.base != r.ID
	c.mu.Unlock()
	if over {
		return
	}
	c.followTo(r, func() bool { return c.focused == id })
}

// followTo puts the window in tab r's project, unless still, asked with c.mu
// held, says it has been taken on from there meanwhile, such as by A picking
// a project.
func (c *client) followTo(r store.TabRecord, still func() bool) {
	project := r.ProjectID
	users := c.may() == mayAll
	if users {
		c.srv.bringBackKept(project) // A went to a tab of one that archived itself
	}
	c.mu.Lock()
	if !still() {
		c.mu.Unlock()
		return
	}
	c.followed = project
	changed := c.project != project
	c.project, c.placed = project, c.took
	c.mu.Unlock()
	if users {
		c.remember(r)
	}
	if changed {
		c.srv.sendTabsTo([]*client{c})
	}
}

// followMoved follows the tab A is on, the window's focus being on id, when
// it has moved to another project since the window last followed it. Any
// other change to it (its name, busy or program) leaves the window where it
// is: A may have switched project since, and the window must not be pulled
// back.
func (c *client) followMoved(id string) {
	tab := c.srv.tabs.Get(c.on(id))
	if tab == nil {
		return
	}
	c.mu.Lock()
	moved := tab.Record.ProjectID != c.followed
	c.mu.Unlock()
	if moved {
		c.follow(id)
	}
}

// remember saves r as the tab its project was last on, when it is not the
// project's main agent (which A reaches by other means) and it is a change.
// The save happens on another goroutine (see lastTabs).
func (c *client) remember(r store.TabRecord) {
	s := c.srv
	if s.work == nil || r.ProjectID == "" {
		return
	}
	if r.ID == mainIn(s.tabs.Listed(), r.ProjectID) {
		return
	}
	s.rememberLastTab(r.ProjectID, r.ID)
}

// setProject puts the window in project, sending it the tab list that says
// so when that is a change.
func (c *client) setProject(project string) {
	c.mu.Lock()
	changed := c.project != project
	c.project = project
	c.takePickLocked()
	c.mu.Unlock()
	if changed {
		c.srv.sendTabsTo([]*client{c})
	}
}

// takePickLocked counts the switch of project going on, if any, as taken and
// done. c.mu must be held.
func (c *client) takePickLocked() {
	c.took, c.picking = max(c.took, c.picking), 0
	c.placed = c.took
}

// nowPlaced notes that every move taken has put the window in its project, or
// left it where it was.
func (c *client) nowPlaced() {
	c.mu.Lock()
	c.placed = c.took
	c.mu.Unlock()
}

// bar is the window's project's tabs in the bar, in tree order.
func (c *client) bar() []string {
	var ids []string
	for _, r := range treeOrder(tabRecords(c.srv.tabs.forWindows()), c.projectNow()) {
		ids = append(ids, r.ID)
	}
	return ids
}

// switchProject is A switching the window to project m.Project ("" the top
// level): unless it is on one of the project's tabs already, which is the
// one under any float whatever the float shows, it moves to
// the first in tree order that wasn't opened to be first (an Ask), or to
// the first when there's nothing else. A project's last tab (see remember)
// comes before either.
func (c *client) switchProject(m protocol.Message) {
	if m.Project != "" {
		if _, err := c.srv.project(m.Project); err != nil {
			c.fail(m.ID, err.Error())
			return
		}
	}
	order := treeOrder(tabRecords(c.srv.tabs.forWindows()), m.Project)
	if len(order) == 0 {
		c.leaveTab(m.Project)
		return
	}
	c.setProject(m.Project)
	c.mu.Lock()
	base := c.base
	c.mu.Unlock()
	if slices.ContainsFunc(order, func(r store.TabRecord) bool { return r.ID == base }) {
		c.nameAgain(base, m.Asked)
		return
	}
	land := order[0]
	// The queue is read before the project, so a save that lands in between
	// is seen in one or the other.
	queued, isQueued := c.srv.lastTabs.queued(m.Project)
	if p, err := c.srv.project(m.Project); err == nil && m.Project != "" {
		// A last tab still being saved is the one A was last on.
		if isQueued {
			p.LastTab = queued
		}
		if last := lastTabIn(p, c.srv.tabs.forWindows()); last != "" {
			c.goTo(last)
			return
		}
	}
	if i := slices.IndexFunc(order, func(r store.TabRecord) bool { return !r.First }); i >= 0 {
		land = order[i]
	}
	c.goTo(land.ID)
}

// nameAgain has the next screen of tab id, which the window is on with nothing
// over it, say so again: the window passes over one from before A's move asked,
// and a list names no tab.
func (c *client) nameAgain(id string, asked int) {
	c.mu.Lock()
	v := c.views[id]
	if asked == 0 && c.moving != id || v == nil || c.focused != id {
		c.mu.Unlock()
		return
	}
	v.full, v.focus, v.asked = true, true, c.took+1
	c.mu.Unlock()
	v.redraw()
}

// step moves the window delta (1 or -1) tabs along its project's tabs in
// tree order, going round at the ends. From a tab outside the project (the
// harness dropped down over it), next goes to the first and previous to
// the last.
func (c *client) step(delta int) {
	bar := c.bar()
	if len(bar) == 0 {
		return
	}
	on := c.onNow()
	at := slices.Index(bar, on)
	switch {
	case at >= 0:
		at = (at + delta + len(bar)) % len(bar)
	case delta > 0:
		at = 0
	default:
		at = len(bar) - 1
	}
	if bar[at] != on {
		c.goTo(bar[at])
	}
}

// goToNumber moves the window to tab n (1 the first) of its project in
// tree order, if it has that many.
func (c *client) goToNumber(n int) {
	if bar := c.bar(); n >= 1 && n <= len(bar) {
		c.goTo(bar[n-1])
	}
}

// listTaken sends the window a list now a move of A's is taken, unless one has
// gone since: it passes over the project of any from before.
func (c *client) listTaken() {
	c.mu.Lock()
	due := c.listed <= c.took
	c.mu.Unlock()
	if due {
		c.srv.sendTabsTo([]*client{c})
	}
}

// newProject makes the project A named in m, with a planner as its main
// agent, and moves the window to that.
func (c *client) newProject(m protocol.Message) {
	made, err := c.srv.makeProject("", projectCreateArgs{Name: m.Name, Shape: "planned"})
	if err != nil {
		c.fail(m.ID, err.Error())
		return
	}
	// The window learns of the tab before it goes there.
	c.srv.sendTabsTo([]*client{c})
	c.answerNew(m.ID, made.Tab)
	c.goTo(made.Tab)
}

// afterMoves runs f once the moves the window asked for before have been
// made, in its own goroutine if it's slow or has one to wait for. Only the
// reader calls it.
func (c *client) afterMoves(slow bool, f func()) {
	before := c.moves
	if before != nil {
		select {
		case <-before:
			before = nil
		default:
		}
	}
	if before == nil && !slow {
		f()
		return
	}
	done := make(chan struct{})
	c.moves = done
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		f()
	}()
}

// moveTab moves the tab m names. was is whether it was there when the window
// asked: one that A has closed since isn't an error.
func (c *client) moveTab(m protocol.Message, was bool) {
	delete(c.notMoved, m.Tab)
	if _, err := c.srv.moveTab(m.Tab, m.Project, ""); err != nil && !(was && c.srv.tabs.Get(m.Tab) == nil) {
		if c.notMoved == nil {
			c.notMoved = map[string]time.Time{}
		}
		c.notMoved[m.Tab] = time.Now()
		c.fail(m.ID, err.Error())
	}
}

// refusedFor is how long after a move was refused A may not know of it yet,
// and archive the project thinking the tab has left.
const refusedFor = 10 * time.Second

// keptIn reports whether a tab that the window asked to have moved out of
// project a moment ago is still there. It says so once: asked to archive it
// again, A knows.
func (c *client) keptIn(project string) bool {
	kept := false
	for id, at := range c.notMoved {
		if tab := c.srv.tabs.Get(id); tab != nil && tab.Record.ProjectID == project {
			kept = kept || time.Since(at) < refusedFor
			delete(c.notMoved, id)
		}
	}
	return kept
}

// failFor is fail with err after what it stopped, or with only the reason when
// that's a noClaude, however far down.
func (c *client) failFor(id, what string, err error) {
	var none noClaude
	if errors.As(err, &none) {
		what, err = "", none
	}
	c.fail(id, what+err.Error())
}

// harness opens the harness for the window's float (see openHarness)
// and only then tells the window which tab it is, so the window never
// shows it before it is ready. With m.Project set it is that project's
// main agent instead, started again if it has exited (see startMain).
func (c *client) harness(m protocol.Message) {
	id := ""
	if m.Project != "" {
		var err error
		if id, err = c.srv.startMain(m.Project, c.onNow()); err != nil {
			c.failFor(m.ID, "The harness couldn't be started: ", err)
			return
		}
	} else {
		id = c.srv.openHarness(c.name, c.srv.clock())
	}
	switch {
	case id == "":
		c.failFor(m.ID, "", c.srv.tabs.noHarness())
		return
	case c.srv.tabs.Get(id) == nil:
		c.fail(m.ID, "the harness is still starting")
		return
	}
	c.srv.sendTabsTo([]*client{c})
	// The window shows it from the answer on, before its show says so.
	c.mu.Lock()
	c.dropping = id
	c.mu.Unlock()
	c.send(protocol.Message{Type: protocol.TypeHarness, ID: m.ID, Tab: id})
}

// focusedNow is the client's focused tab (or float).
func (c *client) focusedNow() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.focused
}

// redraw tells the client's view of tab id, if any, that its screen may have changed.
func (c *client) redraw(id string) {
	c.mu.Lock()
	v := c.views[id]
	c.mu.Unlock()
	if v != nil {
		v.redraw()
	}
}

func (v *view) redraw() {
	select {
	case v.dirty <- struct{}{}:
	default:
	}
}

// runView sends v's tab's screen to the client as it changes.
func (c *client) runView(v *view) {
	var last []string
	var lastCursor protocol.Cursor
	var lastWheel, lastMouse, lastMotion bool
	var lastHistory, lastDropped int
	var sentAt time.Time
	c.tellToRead(v.tab)
	for {
		select {
		case <-v.stop:
			return
		case <-c.done:
			return
		case <-v.dirty:
		}
		if wait := screenEvery - time.Since(sentAt); wait > 0 {
			select {
			case <-v.stop:
				return
			case <-c.done:
				return
			case <-time.After(wait):
			}
		}
		from := perflog.Begin()
		c.mu.Lock()
		claim := v.claim
		v.claim = false
		c.mu.Unlock()
		if claim && !c.claim(v) {
			return
		}
		tab := c.srv.tabs.Get(v.tab)
		if tab == nil {
			continue
		}
		tv := tab.Term.View()
		lines, wheel := tv.Lines, tv.WantsWheel
		cursor := protocol.Cursor{X: tv.Cursor.X, Y: tv.Cursor.Y, Hidden: tv.CursorHidden}

		c.mu.Lock()
		full, focus := v.full || len(lines) != len(last), v.focus
		v.full, v.focus = false, false
		asked := v.asked
		c.mu.Unlock()
		m := protocol.Message{Type: protocol.TypeScreen, Tab: v.tab, Rows: len(lines), Full: full,
			Lines: map[int]string{}, Cursor: &cursor, WantsWheel: wheel, WantsMouse: tv.WantsMouse, WantsMotion: tv.WantsMotion, History: tv.History, Dropped: tv.Dropped}
		if focus {
			m.Focused, m.Asked = v.tab, asked
		}
		for y, l := range lines {
			if full || l != last[y] {
				m.Lines[y] = l
			}
		}
		// A line can scroll into history without the screen changing (a
		// stream of the same line), and the app needs to know it moved.
		if !full && !focus && len(m.Lines) == 0 && cursor == lastCursor && wheel == lastWheel && tv.WantsMouse == lastMouse && tv.WantsMotion == lastMotion &&
			tv.History == lastHistory && tv.Dropped == lastDropped {
			continue
		}
		q := &queuedScreen{msg: m, written: make(chan struct{})}
		if !c.queueScreen(v, q) {
			return
		}
		select {
		case <-q.written:
			perflog.End(perflog.Screen, "", from)
		case <-v.stop:
			return
		case <-c.done:
			return
		}
		last, lastCursor, lastWheel, lastMouse, lastMotion, sentAt = lines, cursor, wheel, tv.WantsMouse, tv.WantsMotion, time.Now()
		lastHistory, lastDropped = tv.History, tv.Dropped
	}
}

// claim makes the client the last user of v's tab, which it was moved to
// without a show, and waits for the tab to be sized as v shows it. It
// reports false when v or the client has stopped meanwhile.
func (c *client) claim(v *view) bool {
	if c.may() != mayAll {
		return true
	}
	c.mu.Lock()
	cols, rows := v.cols, v.rows
	c.mu.Unlock()
	if c.srv.tabs.Get(v.tab) != nil {
		c.srv.tabs.SetLastUser(v.tab, c.name)
	}
	sized := make(chan struct{})
	c.srv.resize(v.tab, cols, rows, func() { close(sized) })
	select {
	case <-sized:
		return true
	case <-v.stop:
		return false
	case <-c.done:
		return false
	}
}

// queueScreen queues q for the writer, unless v has stopped: a tab no longer
// shown gets no more screens.
func (c *client) queueScreen(v *view, q *queuedScreen) bool {
	c.mu.Lock()
	if c.closed || c.views[v.tab] != v {
		c.mu.Unlock()
		return false
	}
	c.screens = append(c.screens, q)
	c.mu.Unlock()
	c.poke()
	return true
}

// send queues m. A client that lets too many pile up has stopped reading and is dropped.
func (c *client) send(m protocol.Message) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.queue = append(c.queue, m)
	tooMany := len(c.queue) > maxQueued
	c.mu.Unlock()
	if tooMany {
		log.Printf("server: %s isn't reading what it is sent, so it was dropped", c.name)
		go c.drop()
		return
	}
	c.poke()
}

// closeWith queues m as the last message, then drops the client once what
// is queued has been written.
func (c *client) closeWith(m protocol.Message) {
	c.mu.Lock()
	if c.closed || c.closing {
		c.mu.Unlock()
		return
	}
	c.queue = append(c.queue, m)
	c.closing = true
	c.mu.Unlock()
	c.poke()
}

// sendTabs queues a tabs message once the client has said hello, replacing
// one still waiting: only the newest list matters.
func (c *client) sendTabs(m protocol.Message) { c.sendReplacing(m) }

// sendReplacing queues m once the client has said hello, replacing a
// message of its type still waiting (a tabs or plugins message, of which
// only the newest matters).
func (c *client) sendReplacing(m protocol.Message) {
	c.mu.Lock()
	if !c.greeted || c.closed {
		c.mu.Unlock()
		return
	}
	for i := range c.queue {
		if c.queue[i].Type == m.Type {
			c.queue[i] = m
			c.mu.Unlock()
			return
		}
	}
	c.mu.Unlock()
	c.send(m)
}

func (c *client) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// write writes what is queued: other messages first, then screens.
func (c *client) write() {
	var lists protocol.TabChanges // what the window has of the tab list
	for {
		c.mu.Lock()
		var m protocol.Message
		var q *queuedScreen
		switch {
		case len(c.queue) > 0:
			m, c.queue = c.queue[0], c.queue[1:]
		case len(c.screens) > 0:
			q, c.screens = c.screens[0], c.screens[1:]
			m = q.msg
		case c.closing:
			c.mu.Unlock()
			c.drop()
			return
		default:
			c.mu.Unlock()
			select {
			case <-c.wake:
				continue
			case <-c.done:
				return
			}
		}
		leaving, takesChanges := c.leaving, c.takesChanges
		c.mu.Unlock()
		var err error
		if !leaving {
			// Worked out now, not when it was queued, so it's against the last
			// list written and not one this replaced.
			if m.Type == protocol.TypeTabs && takesChanges {
				from := perflog.Begin()
				m = lists.Next(m)
				perflog.End(perflog.List, "", from)
			}
			from, was := perflog.Begin(), c.out.n
			err = c.enc.Send(m)
			perflog.End(perflog.Send, m.Type, from)
			perflog.Sent(m.Type, c.out.n-was)
			if err != nil && m.Type == protocol.TypeTabs {
				lists.Forget()
			}
		}
		if q != nil {
			close(q.written)
			if m.Focused != "" {
				c.heard(m.Focused) // or never will, when that failed
			}
		}
		if errors.Is(err, protocol.ErrTooLong) {
			log.Printf("server: a %s message for %s was too long to send", m.Type, c.name)
		} else if err != nil && !c.isLeaving() {
			c.drop()
			return
		}
	}
}

// history answers a history request, from the tab's input goroutine (the
// Term calls wait on the tab): styled scrollback lines, or unstyled rows
// through the scrollback and then the screen, by line number.
func (c *client) history(m protocol.Message) {
	if c.srv.tabs.Get(m.Tab) == nil {
		c.fail(m.ID, "no such tab")
		return
	}
	queued := c.srv.input(m.Tab, "a history request", func(in *tabInput) {
		in.withTerm(c.srv, func(tm *term.Term) { c.send(historyReply(tm, m)) })
	})
	if !queued {
		c.fail(m.ID, "the tab isn't answering")
	}
}

// rewind answers with what a tab's screen showed earlier. That can be more
// than its history holds, passwords included, so only a window with the tab on
// screen gets it.
func (c *client) rewind(m protocol.Message) {
	c.mu.Lock()
	shown := c.views[m.Tab] != nil
	c.mu.Unlock()
	if !shown || m.Rewind == nil {
		c.fail(m.ID, "the tab isn't on this window's screen")
		return
	}
	queued := c.srv.input(m.Tab, "a step back in time", func(in *tabInput) {
		in.withTerm(c.srv, func(tm *term.Term) { c.send(rewindReply(tm, m)) })
	})
	if !queued {
		c.fail(m.ID, "the tab isn't answering")
	}
}

func rewindReply(tm *term.Term, m protocol.Message) protocol.Message {
	reply := protocol.Message{Type: protocol.TypeRewind, ID: m.ID, Tab: m.Tab, Rewind: &protocol.Rewind{}}
	if s, ok := tm.Past(m.Rewind.Step, m.Rewind.By, time.Duration(m.Rewind.Ms)*time.Millisecond); ok {
		reply.Rewind = &protocol.Rewind{Step: s.Step, Oldest: s.Oldest, Newest: s.Newest, At: s.At.UnixMilli(), Cols: s.Cols, Rows: s.Rows}
	}
	return reply
}

func historyReply(tm *term.Term, m protocol.Message) protocol.Message {
	reply := protocol.Message{Type: protocol.TypeHistory, ID: m.ID, Tab: m.Tab}
	p := tm.HistoryPage(m.From, m.Count, m.Plain)
	reply.From, reply.Dropped, reply.Total = p.From, p.Dropped, p.Held
	if m.Plain {
		for _, r := range p.Plain {
			reply.PlainLines = append(reply.PlainLines, protocol.PlainLine{Text: r.Text, Wrapped: r.Wrapped})
		}
		return reply
	}
	reply.Lines = map[int]string{}
	for i, l := range p.Styled {
		reply.Lines[p.From+i] = l
	}
	return reply
}

// drop disconnects the client.
func (c *client) drop() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed, c.moving = true, ""
	c.ignoreLocked(nil)
	var left []string
	for id, v := range c.views {
		close(v.stop)
		delete(c.views, id)
		left = append(left, id)
	}
	c.queue, c.screens = nil, nil
	base := c.base
	c.mu.Unlock()
	close(c.done)
	c.conn.Close()
	c.srv.moveFocus(c, "")
	c.srv.moveStrip(c, "")
	c.srv.remove(c)
	c.stoppedShowing(left, base)
}
