package decisions

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

const (
	// panelID is the decisions panel, as the manifest names it.
	panelID = "decisions"
	// stripID is the panel docked under a session's terminal.
	stripID = "decisions.strip"
	// tabSpace is the decisions tab, as the manifest names it.
	tabSpace = "decisions.overlay"
	// paneWrite is how long a pane may take to take a line before serve
	// gives up on it, so a stuck pane never holds the plugin.
	paneWrite = time.Second
)

// Variables so a test needn't wait.
var (
	// helloWait is how long a pane has to say which window it is in.
	helloWait = 5 * time.Second
	// noticeLasts is how long a notice stays in a pane.
	noticeLasts = 15 * time.Second
	// readAgain is how long after the store couldn't be read it is tried
	// again.
	readAgain = 2 * time.Second
)

// showing is the last time the decisions tab came into view: the window it
// is in, the session's tab under it, and the mark that tells this time from
// every other.
// find is the decision the tab was asked to open at, "" for none.
type showing struct {
	window, tab, mark, find string
	// project and repo are where the ask for find came from, as InOut
	// says it.
	project, repo string
}

// notice is what a window is told, numbered so a notice's timer only takes
// away that notice, not a later one with the same words.
type notice struct {
	text string
	seq  int
}

// paneConn is one pane connected to serve, and what it was last sent.
type paneConn struct {
	c      net.Conn
	window string
	strip  bool
	// settings is InOut's settings file, from a strip.
	settings string
	last     []byte
	// inOuts is whether InOut started the pane, so its keys are the user's.
	inOuts func() bool
}

type stripView struct{ window, view string }

// panes is serve's end of the panes: it knows which tab each window is on,
// sends each pane a snapshot whenever what it shows changes, and applies
// what the user does in them.
type panes struct {
	ln    net.Listener
	build func() world
	steps *stepKeeper
	// yes is when the user said yes in a pane to each session that asked for a higher
	// step, by the decision's key, until it is sent. Under mu.
	yes  map[string]string
	host deliver.Host
	deps paneDeps

	refreshMu sync.Mutex // one round of snapshots at a time, so they go in order

	reqMu   sync.Mutex
	dirty   bool
	running bool

	mu      sync.Mutex // guards what follows
	conns   map[*paneConn]bool
	windows map[string]string // the tab each window is on
	notices map[string]notice // what each window is told, until it goes
	// since is when the user had last looked at Claude's calls before each window
	// last opened them: the calls listed there are the ones since then.
	since map[string]time.Time
	// views is the view each window's pane is to be sent to, once.
	views map[string]string
	// stripViews is the selection waiting for each session tab. Its
	// window can be on the old session until window/focus arrives.
	stripViews map[string]stripView
	// shown is where the decisions tab is, and so where its p and enter
	// open the pane. focused is the window last focused, used until InOut
	// has said where the tab is. openNext is the view to open when neither
	// is known: the next window heard of gets it.
	shown             showing
	focused, openNext string
	// began is when this serve started, which keeps its marks apart from
	// the last one's, and showings counts them.
	began    int64
	showings int
	// retrying is whether another read of the store is on its way after
	// one that failed.
	retrying bool
	// sending is the decisions on their way in a delivery, by folder/id.
	sending map[string]bool
	// did is what the user has just done away with in a pane, by folder/id, and when,
	// so the other panes know it was the user (pane.Snapshot.Did).
	did map[string]didNow
	// tabLeft is what has left the decisions tab's list (goneOf), and waitLeft
	// what no longer waits for the user (wentOf).
	tabLeft, waitLeft leavers
	// reopens is the sessions being opened again in a new tab, by the
	// session the decisions had (reopen.go). started and gone are the
	// tabs that started a session, or closed, while a tab/open was on its
	// way, as its answer may be read after.
	reopens map[string]*reopening
	started map[string]string
	starts  map[string]tabStart // by tab (clearing.go)
	gone    map[string]bool
	// hello and lasts are helloWait and noticeLasts as they were when it
	// started.
	hello, lasts, again time.Duration
	seq                 int
	closed              bool
}

// listenPanes listens on the panes' socket in dir.
func listenPanes(dir string, build func() world, steps *stepKeeper, host deliver.Host, deps paneDeps) (*panes, error) {
	// Only the user may talk to the socket: it takes the user's answers.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, pane.Socket)
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	h := &panes{
		ln: ln, build: build, steps: steps, host: host, deps: deps,
		conns: map[*paneConn]bool{}, windows: map[string]string{}, notices: map[string]notice{},
		since: map[string]time.Time{}, views: map[string]string{}, sending: map[string]bool{}, hello: helloWait, lasts: noticeLasts, again: readAgain, began: time.Now().UnixNano(),
		stripViews: map[string]stripView{}, yes: map[string]string{},
		reopens: map[string]*reopening{}, started: map[string]string{}, gone: map[string]bool{},
	}
	if deps.holds != nil {
		deps.holds.Settle(h.afterClear)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go h.serve(c)
		}
	}()
	return h, nil
}

// serve reads a pane's hello, then its actions, until it goes.
func (h *panes) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(h.hello))
	line, err := r.ReadBytes('\n')
	var hello pane.Hello
	if err != nil || json.Unmarshal(line, &hello) != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	// The decisions tab's two lists are in no window: each is kept under a
	// key of its own, apart from every docked pane.
	key := hello.Window
	switch hello.Mode {
	case "":
	case "tab":
		key = tabKey
	case "tab-board":
		key = tabBoardKey
	case "strip":
		// In a window beside its pane, and on the same tab.
	default:
		return
	}
	if h.deps.socket != nil {
		h.deps.socket(hello.Socket)
	}
	if h.deps.settings != nil {
		h.deps.settings(hello.Settings)
	}
	pc := &paneConn{c: c, window: key, strip: hello.Mode == "strip", settings: hello.Settings, inOuts: func() bool { return fromInOut(c, h.host) }}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.conns[pc] = true
	if isTab(key) {
		h.windows[key] = h.shown.tab
	} else {
		// A pane coming back starts on the list, so it lists Claude's
		// calls since the newest look, as every other window does.
		delete(h.since, hello.Window)
		if hello.Tab != "" && h.windows[hello.Window] == "" {
			h.windows[hello.Window] = hello.Tab
		}
	}
	h.mu.Unlock()
	defer h.drop(pc)
	h.Request()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var a pane.Action
		if json.Unmarshal(sc.Bytes(), &a) != nil {
			continue
		}
		h.applyFrom(pc, a)
	}
}

func (h *panes) drop(pc *paneConn) {
	h.mu.Lock()
	delete(h.conns, pc)
	delete(h.since, pc.window)
	h.mu.Unlock()
	pc.c.Close()
}

// Close stops listening and lets every pane go.
func (h *panes) Close() {
	h.mu.Lock()
	h.closed = true
	for pc := range h.conns {
		pc.c.Close()
	}
	h.mu.Unlock()
	h.ln.Close()
}

// Focus is panel/opened and window/focus: the window is now on tab. The
// decisions tab goes by Shown instead.
func (h *panes) Focus(window, tab string) {
	if window == "" || tab == "" || isTab(window) {
		return
	}
	h.mu.Lock()
	changed := h.windows[window] != tab
	h.windows[window] = tab
	h.focused = window
	changed = h.openIn(window) || changed
	h.mu.Unlock()
	if changed {
		h.Request()
	}
}

// Shown is space/shown: window has come to show a space's tab over the
// session's tab tab. InOut sends it every time, though the window and the tab
// are the ones before, so each gets a mark of its own.
func (h *panes) Shown(space, window, tab, find, project, repo string) {
	if space != tabSpace || window == "" || tab == "" || isTab(window) {
		return
	}
	h.mu.Lock()
	h.showings++
	h.shown = showing{window: window, tab: tab, mark: fmt.Sprintf("%d-%d", h.began, h.showings), find: find, project: project, repo: repo}
	h.windows[tabKey], h.windows[tabBoardKey] = tab, tab
	h.openIn(window)
	h.mu.Unlock()
	h.Request()
}

// openIn gives window the view that was waiting for one, and says whether
// there was one. Called with mu held.
func (h *panes) openIn(window string) bool {
	if h.openNext == "" {
		return false
	}
	h.views[window] = h.openNext
	h.openNext = ""
	return true
}

// ShowEvery sends window's pane to the every-session view, in its next
// snapshot, or its first if it hasn't connected yet.
func (h *panes) ShowEvery(window string) {
	if window == "" {
		return
	}
	h.mu.Lock()
	h.views[window] = "every"
	h.mu.Unlock()
	h.Request()
}

// Notice tells one window's pane something, or every pane with window "".
// It goes after noticeLasts.
func (h *panes) Notice(window, text string) {
	h.mu.Lock()
	var windows []string
	if window != "" {
		windows = []string{window}
	} else {
		for pc := range h.conns {
			windows = append(windows, pc.window)
		}
	}
	h.tell(windows, text)
	h.mu.Unlock()
	h.Request()
}

// NoticeTab tells the panes of the windows on tab something about it, or
// every pane when no window is on it (a tab that has closed, say).
func (h *panes) NoticeTab(tab, text string) {
	h.mu.Lock()
	var windows []string
	for pc := range h.conns {
		if tab != "" && h.windows[pc.window] == tab {
			windows = append(windows, pc.window)
		}
	}
	if len(windows) == 0 {
		for pc := range h.conns {
			windows = append(windows, pc.window)
		}
	}
	h.tell(windows, text)
	h.mu.Unlock()
	h.Request()
}

// tell sets the windows' notice and takes it away after noticeLasts. Called
// with mu held.
func (h *panes) tell(windows []string, text string) {
	h.seq++
	seq := h.seq
	for _, w := range windows {
		h.notices[w] = notice{text: text, seq: seq}
	}
	time.AfterFunc(h.lasts, func() {
		h.mu.Lock()
		for _, w := range windows {
			if h.notices[w].seq == seq {
				delete(h.notices, w)
			}
		}
		h.mu.Unlock()
		h.Request()
	})
}

// apply does what the user did in a window's pane. It runs on that pane's own
// goroutine, never serve's read loop, so it may call InOut.
func (h *panes) apply(window string, a pane.Action) {
	h.applyFrom(&paneConn{window: window, inOuts: func() bool { return true }}, a)
}

// applyFrom is apply for the pane it came from.
func (h *panes) applyFrom(pc *paneConn, a pane.Action) {
	window := pc.window
	h.mu.Lock()
	_, had := h.notices[window]
	if had = had && a.Do != "dock-size"; had { // the strip's own, not a key of the user's
		delete(h.notices, window)
	}
	h.mu.Unlock()
	if had {
		h.Request()
	}
	if key := h.takesAway(a); key != "" {
		h.didIt(key) // before it's stored, so no pane sees it go without this
		defer h.didOrNot(key, a.Do)
	}
	switch a.Do {
	case "step":
		h.nextStep(window, a, pc.inOuts)
	case "hide":
		if err := h.host.Call("panel/hide", map[string]any{"panel": panelID}, nil); err != nil {
			h.Notice(window, "The pane didn't hide: "+err.Error())
		}
	case "unfocus":
		h.unfocus(window)
	case "dock-size":
		params := map[string]any{"panel": stripID, "window": window, "rows": a.Rows, "tab": a.Tab}
		if a.Focus {
			params["focus"] = true
		}
		if a.Keep {
			params["keep"] = true
		}
		if a.Reason != "" {
			params["why"] = a.Reason // for a float over the strip, which the user's pause doesn't start under
		}
		if err := h.host.Call("dock/size", params, nil); err != nil {
			h.Notice(window, "The strip didn't change size: "+err.Error())
		}
	case "dock-leave":
		params := map[string]any{"panel": stripID, "window": window}
		if a.Reason != "" {
			params["why"] = a.Reason // InOut holds what's typed for a moment, and says it
		}
		if err := h.host.Call("dock/leave", params, nil); err != nil {
			h.Notice(window, "The strip didn't give the keys back: "+err.Error())
		}
	case "choose", "condition", "text":
		h.answer(window, a, pc.inOuts)
	case "send", "strip-send":
		h.sendAnswers(window, a)
	case "strip-undo":
		h.undoStrip(window, a)
	case "answer-send", "strip-answer":
		h.answerSend(window, a, pc.inOuts)
	case "withdraw":
		h.withdraw(window, a)
	case "check":
		h.check(window, a)
	case "undo":
		h.undo(window)
	case "open":
		h.openInPane(window, a)
	case "open-strip":
		if _, ok := h.openStore(window, a.Folder); !ok || a.ID == "" || a.Tab == "" {
			return
		}
		h.mu.Lock()
		target := h.shown.window
		if target == "" {
			target = h.focused
		}
		h.mu.Unlock()
		h.selectStrip(target, a.Tab, a.Folder, a.ID)
	case "every":
		h.showPane(window, "every")
	case "ask":
		h.ask(window, a)
	case "looked":
		// Naming sessions, it's a look at their groups; else at Claude's calls.
		if len(a.Sessions) > 0 {
			h.lookedAt(window, a.Sessions)
			return
		}
		h.looked(window)
	case "leftCalls":
		h.leftCalls(window)
	case "agree":
		h.agree(window, a)
	case "overrule":
		h.overrule(window, a)
	case "park":
		h.park(window, a)
	default:
		h.Notice(window, fmt.Sprintf("No action called %q.", a.Do))
	}
}

// Request asks for a round of snapshots without waiting for it. Asks that
// come while one is under way become a single further round.
func (h *panes) Request() {
	h.reqMu.Lock()
	h.dirty = true
	if h.running {
		h.reqMu.Unlock()
		return
	}
	h.running = true
	h.reqMu.Unlock()
	go func() {
		for {
			h.reqMu.Lock()
			if !h.dirty {
				h.running = false
				h.reqMu.Unlock()
				return
			}
			h.dirty = false
			h.reqMu.Unlock()
			h.Refresh()
		}
	}()
}

// Refresh sends each pane its snapshot, if it differs from the last one it
// was sent.
func (h *panes) Refresh() {
	h.refreshMu.Lock()
	defer h.refreshMu.Unlock()
	// What each pane is on, copied out so serve's read loop, which sets it,
	// never waits while the snapshots are made.
	type job struct {
		pc                *paneConn
		tab, notice, view string
		last              []byte
		since             time.Time
		looked            bool // the window has opened Claude's calls
		overlay           bool // the decisions tab
	}
	h.mu.Lock()
	var jobs []job
	for pc := range h.conns {
		since, looked := h.since[pc.window]
		tab, view := h.windows[pc.window], h.views[pc.window]
		if pc.strip {
			pending := h.stripViews[tab]
			view = ""
			if pending.window == "" || pending.window == pc.window {
				view = pending.view
			}
		}
		jobs = append(jobs, job{pc: pc, tab: tab, notice: h.notices[pc.window].text, view: view, last: pc.last, since: since, looked: looked, overlay: isTab(pc.window)})
	}
	shown := h.shown
	h.mu.Unlock()
	if len(jobs) == 0 {
		return
	}
	start := time.Now()
	defer func() { log.Printf("panes: refresh took %s (%d panes)", time.Since(start), len(jobs)) }()
	w := h.build()
	if w.failed {
		// Sent as it is, it would say nothing waits, and what the user has typed
		// on those decisions would go.
		h.readLater()
		return
	}
	waiting := waitingForUser(w)
	running := runningHolds(h.deps.holds)
	w.held = heldKeys(running)
	// After the store and the holds are read: what has gone there is in here.
	did := h.didAsOf(w, start)
	// The every-session lists only for docked panes: the decisions tab
	// draws only its own.
	var every []pane.Project
	for _, j := range jobs {
		if !j.overlay {
			every = everyFor(w)
			break
		}
	}
	memo, gone, went := newOverlayMemo(), h.goneOf(w), h.wentOf(w)
	for _, j := range jobs {
		var s pane.Snapshot
		if j.overlay {
			s = pane.Snapshot{Decisions: []pane.Decision{}, Every: []pane.Project{}, Unreadable: w.unreadable}
		} else {
			on := w
			if j.pc.strip {
				on = h.betweenSessions(w, j.tab, running)
			}
			s = snapshotFor(on, j.tab, every)
			if !j.pc.strip {
				s.Went = went
			}
		}
		if j.pc.strip {
			s.Total = waiting
			s.Others, s.Main = othersFor(w, j.tab)
			if j.pc.settings != "" {
				key := pane.StripKey(j.pc.settings)
				s.StripKey = &key
			}
		}
		s.Notice, s.View, s.Did = j.notice, j.view, did
		s.Open = openOf(w, j.view)
		since := w.looked
		if j.looked {
			since = j.since
		}
		s.Calls = callsFor(w, since)
		if j.pc.strip && s.Session != "" {
			others := map[string]bool{}
			for _, d := range s.Others {
				others[filepath.Join(d.Folder, d.ID)] = true
			}
			for _, hd := range running {
				if hd.Session == s.Session || slices.ContainsFunc(hd.Keys, func(k string) bool { return others[k] }) {
					s.StripHolds = append(s.StripHolds, pane.Hold{ID: hd.ID, Session: hd.Session, Keys: hd.Keys, Kind: hd.Kind, Decisions: hd.IDs, Until: hd.Until})
				}
			}
		}
		if !since.IsZero() {
			s.CallsSince = since.Format(time.RFC3339)
		}
		switch {
		case j.pc.window == tabBoardKey:
			s.Overlay = boardFor(w, running, memo, s.Calls)
		case j.overlay:
			s.Overlay = overlayForRound(w, j.tab, running, memo)
			s.Overlay.Calls = s.Calls
		}
		if j.overlay {
			s.Overlay.Waiting, s.Overlay.Off, s.Overlay.Gone = waiting, w.off, gone
			s.Overlay.Shown, s.Overlay.Find = shown.mark, shown.find
			if shown.find != "" {
				s.Overlay.FindFolder, s.Overlay.FindWhere = findIn(w, shown)
			}
			if _, ok := w.tabs[shown.tab]; ok {
				s.Overlay.Here = shown.tab
			}
		}
		b, err := json.Marshal(s)
		if err != nil || (j.view == "" && bytes.Equal(b, j.last)) {
			continue
		}
		h.mu.Lock()
		j.pc.last = b
		h.mu.Unlock()
		j.pc.c.SetWriteDeadline(time.Now().Add(paneWrite))
		if _, err := j.pc.c.Write(append(b, '\n')); err != nil {
			log.Printf("panes: a pane in window %q went: %v", j.pc.window, err)
			h.drop(j.pc)
			continue
		}
		if j.view != "" {
			// Sent: the next snapshot doesn't ask again.
			h.mu.Lock()
			if j.pc.strip {
				if pending := h.stripViews[j.tab]; pending.view == j.view && (pending.window == "" || pending.window == j.pc.window) {
					delete(h.stripViews, j.tab)
				}
			} else if h.views[j.pc.window] == j.view {
				delete(h.views, j.pc.window)
			}
			h.mu.Unlock()
		}
	}
}

// leftLasts is how long a panel is told what became of one that left its list.
const leftLasts = time.Minute

// leavers is the decisions a list had last, by holdKey, and when each that isn't in
// it any more went.
type leavers struct {
	listed map[string]bool
	left   map[string]time.Time
}

// of is what has just left the list of those in says are in it, as of w.
func (v *leavers) of(w world, in func(store.Located) bool) []store.Located {
	now, listed := time.Now(), map[string]bool{}
	var out []store.Located
	for _, l := range w.every {
		k := holdKey(w.root, l)
		if in(l) {
			listed[k] = true
			delete(v.left, k)
			continue
		}
		if v.listed[k] {
			if v.left == nil {
				v.left = map[string]time.Time{}
			}
			v.left[k] = now
		}
		at, ok := v.left[k]
		if !ok {
			continue
		}
		if now.Sub(at) > leftLasts {
			delete(v.left, k)
			continue
		}
		out = append(out, l)
	}
	v.listed = listed
	return out
}

// goneOf is what has just left the decisions tab's list as of w, as little of
// each as says why. One in a hold isn't in it, as the hold says.
func (h *panes) goneOf(w world) []pane.Decision {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []pane.Decision
	for _, l := range h.tabLeft.of(w, func(l store.Located) bool { return inOverlay(l.Decision, w.held[holdKey(w.root, l)]) }) {
		d, k := l.Decision, holdKey(w.root, l)
		if w.held[k] {
			continue
		}
		x := pane.Decision{Folder: filepath.Dir(k), ID: d.ID, State: d.State, Section: d.Section, DecidedBy: d.DecidedBy, Overruled: d.Overruled}
		if d.Answer != nil {
			x.Answer = &pane.Answer{}
		}
		out = append(out, x)
	}
	return out
}

// wentOf is what has just stopped waiting for the user as of w, as it is now. A pane
// can have one of them open from every session, which lists only those that wait. One
// changed in the last minute counts too, as this serve may have only just started.
func (h *panes) wentOf(w world) []pane.Decision {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []pane.Decision
	left := map[string]bool{}
	for _, l := range h.waitLeft.of(w, func(l store.Located) bool { return waitsForUser(l.Decision) }) {
		left[holdKey(w.root, l)] = true
		out = append(out, paneOf(w, l))
	}
	for _, l := range w.every {
		at, err := time.Parse(time.RFC3339, l.Decision.UpdatedAt)
		if err == nil && time.Since(at) < leftLasts && !waitsForUser(l.Decision) && !left[holdKey(w.root, l)] {
			out = append(out, paneOf(w, l))
		}
	}
	return out
}

// readLater asks for a round of snapshots in a while, once, after the store
// couldn't be read.
func (h *panes) readLater() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.retrying || h.closed {
		return
	}
	h.retrying = true
	time.AfterFunc(h.again, func() {
		h.mu.Lock()
		h.retrying = false
		closed := h.closed
		h.mu.Unlock()
		if !closed {
			h.Request()
		}
	})
}
