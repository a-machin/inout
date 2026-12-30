package server

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/AaronMachin/inout/internal/work"
)

// This file joins the real window to the real server, so what one sends
// reaches the other at the pace it really does. Each of the two has its own
// tests against a script of the other; these are for what goes wrong when
// their messages cross.

// joined is a window and a server, with harness at the top level, a2 in
// project pa, b1 in pb, and pc empty.
type joined struct {
	t        *testing.T
	swap     sync.Mutex // held while srv is replaced (see replace)
	srv      *Server
	ts       *Tabs
	ids      map[string]string // a2 and b1
	m        *app.Model        // only touched on the window's goroutine (see do)
	msgs     chan any          // a tea.Msg, or a func() to run there
	done     chan struct{}
	ln       net.Listener
	programs net.Listener // where the tabs' programs find the server, nil for none (joinPrograms)
	conn     atomic.Pointer[joinedConn]
	pids     []int                                  // every program a tab ran
	harness  atomic.Int32                           // how many times the server has answered for a harness
	listed   atomic.Bool                            // whether the last tab list the window was sent has a harness
	heard    atomic.Pointer[func(protocol.Message)] // told each message the window is sent
	last     atomic.Int64                           // when a message last went either way
	ahead    atomic.Int64                           // how far on the window's clock is (skip)
}

// joinedConn is one connection of the window's to the server.
type joinedConn struct {
	j    *joined
	nc   net.Conn
	send sync.Mutex
	enc  *protocol.Encoder
	in   chan protocol.Message
}

func (c *joinedConn) Send(m protocol.Message) error {
	c.send.Lock()
	defer c.send.Unlock()
	c.j.last.Store(time.Now().UnixNano())
	return c.enc.Send(m)
}

// AnswersNew is the two being of one build.
func (c *joinedConn) AnswersNew() bool { return true }

func (c *joinedConn) Messages() <-chan protocol.Message { return c.in }

// connect makes a new connection, once the server has let go of any before.
func (j *joined) connect(ctx context.Context) (app.Server, error) {
	j.swap.Lock()
	srv := j.srv
	j.swap.Unlock()
	for len(srv.clientsNow()) > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
	ours, err := net.Dial("unix", j.ln.Addr().String())
	if err != nil {
		return nil, err
	}
	theirs, err := j.ln.Accept()
	if err != nil || !srv.addClient(theirs) {
		ours.Close()
		return nil, fmt.Errorf("the server didn't take the window: %v", err)
	}
	c := &joinedConn{j: j, nc: ours, enc: protocol.NewEncoder(ours), in: make(chan protocol.Message, 1000)}
	dec := protocol.NewDecoder(ours)
	c.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if m, err := dec.Next(); err != nil || m.Type != protocol.TypeWelcome {
		ours.Close()
		return nil, fmt.Errorf("welcomed with %+v, %v", m, err)
	}
	go func() {
		defer close(c.in)
		defer ours.Close() // as the real connection does
		for {
			m, err := dec.Next()
			if err != nil {
				return
			}
			j.last.Store(time.Now().UnixNano())
			if f := j.heard.Load(); f != nil {
				(*f)(m)
			}
			switch m.Type {
			case protocol.TypeHarness:
				j.harness.Add(1)
			case protocol.TypeTabs:
				j.listed.Store(slices.ContainsFunc(m.Tabs, func(t protocol.TabInfo) bool { return t.Role == "harness" }))
			}
			c.in <- m
		}
	}()
	j.conn.Store(c)
	return c, nil
}

// restart is the server restarting as the window has it: the connection
// goes, and the next one starts at the top level, knowing nothing of where
// the window was.
func (j *joined) restart() {
	j.t.Helper()
	was := j.conn.Load()
	was.nc.Close()
	eventually(j.t, 10*time.Second, "the window to connect again", func() bool { return j.conn.Load() != was })
	eventually(j.t, 10*time.Second, "the server to hear where the window is", func() bool { return j.server().project != "" })
}

// join starts the two. With fresh the harness's Claude is started again each
// time it's opened, so its answer takes a while.
func join(t *testing.T, fresh bool) *joined {
	t.Helper()
	return joinOn(t, fresh, "b1", func(*joined) {})
}

// joinOn is join with before run once the server has its tabs and no window has
// connected, for a window that then starts on start, a2 or b1.
func joinOn(t *testing.T, fresh bool, start string, before func(*joined)) *joined {
	t.Helper()
	j := &joined{t: t, ids: map[string]string{}, msgs: make(chan any), done: make(chan struct{})}
	var dir string
	t.Cleanup(func() { j.nothingLeft(dir) }) // first, so it looks last
	dir = setup(t)
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	set := settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ArchiveAfterHours: 24, Harness: settings.Harness{FreshAfterMinutes: 30}}
	if fresh {
		set.Harness.FreshAfterMinutes = 0
	}
	ts := NewTabs(set)
	ts.claudeHome = t.TempDir() // never A's own ~/.claude
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "")
	t.Cleanup(func() { j.srv.close() })
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = ws
	for _, p := range []string{"pa", "pb", "pc"} {
		if _, err := ws.Create(p, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	go srv.readEvents()
	j.srv, j.ts = srv, ts
	for name, project := range map[string]string{"a2": "pa", "b1": "pb"} {
		tab, err := ts.New("command", dir, name, []string{"sleep", "3000"})
		if err != nil {
			t.Fatal(err)
		}
		j.ids[name] = tab.Record.ID
		inProject(ts, tab.Record.ID, project, "", "", "")
	}
	before(j)

	j.ln, err = net.Listen("unix", filepath.Join(dir, "joined.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(j.done); j.conn.Load().nc.Close(); j.ln.Close() })
	first, err := j.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	win, err := settings.Load(filepath.Join(dir, "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	win.Motion = "off"
	j.m = app.New(first, app.Options{Connect: j.connect, Settings: win, Home: dir, NeedsYou: j.ids["b1"], Now: j.now})
	go func() {
		for {
			select {
			case <-j.done:
				return
			case msg := <-j.msgs:
				if f, is := msg.(func()); is {
					f()
					continue
				}
				_, cmd := j.m.Update(msg)
				j.run(cmd)
			}
		}
	}()
	j.do(func() tea.Cmd { return j.m.Init() })
	j.size(200, 50)
	// The first list puts the window on its start tab: before it has
	// come, a tab picked by the test would be undone by it.
	on := standing{tab: j.ids[start], project: map[string]string{"a2": "pa", "b1": "pb"}[start]}
	eventually(t, 10*time.Second, "both sides to start on "+start, func() bool { return j.window() == on && j.server() == on })
	return j
}

// nothingLeft checks, once everything else in the test has been cleaned up,
// that no holder or program of its tabs is still running: each has one of
// the Mac's few hundred terminals.
func (j *joined) nothingLeft(dir string) {
	eventually(j.t, 10*time.Second, "its holders to go", func() bool {
		return len(testprocs.Matching(func(c string) bool { return strings.Contains(c, dir+"/") })) == 0
	})
	for _, pid := range j.pids {
		eventually(j.t, 10*time.Second, fmt.Sprintf("program %d to go", pid), func() bool { return syscall.Kill(pid, 0) != nil })
	}
}

// notePrograms keeps the pids of the programs running now, for nothingLeft.
func (j *joined) notePrograms() {
	for _, tab := range j.ts.List() {
		if pid := tab.Term.ProgramPID(); pid > 0 && !slices.Contains(j.pids, pid) {
			j.pids = append(j.pids, pid)
		}
	}
}

// run runs cmd as Bubble Tea does, each in a goroutine of its own.
func (j *joined) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if batch, is := msg.(tea.BatchMsg); is {
			for _, c := range batch {
				j.run(c)
			}
			return
		}
		if msg != nil {
			j.give(msg)
		}
	}()
}

func (j *joined) give(msg any) {
	select {
	case j.msgs <- msg:
	case <-j.done:
	}
}

// do runs f on the window's goroutine, and waits for it.
func (j *joined) do(f func() tea.Cmd) {
	ran := make(chan struct{})
	j.give(func() { j.run(f()); close(ran) })
	<-ran
}

// now is the window's clock.
func (j *joined) now() time.Time { return time.Now().Add(time.Duration(j.ahead.Load())) }

// skip moves the window's clock on by d, for what it judges by how long ago
// something was, such as whether A is typing. Its timers don't go off sooner.
func (j *joined) skip(d time.Duration) { j.ahead.Add(int64(d)) }

func (j *joined) size(w, h int) { j.give(tea.WindowSizeMsg{Width: w, Height: h}) }

func (j *joined) ctrl(code rune) { j.give(tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl}) }

// shells opens the global float and a new shell in it.
func (j *joined) shells() {
	j.ctrl('|')
	j.ctrl('t')
}

func (j *joined) typed(s string) {
	for _, r := range s {
		if r == '\r' {
			j.give(tea.KeyPressMsg{Code: tea.KeyEnter})
			continue
		}
		j.give(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// goTo is inout goto to tab id.
func (j *joined) goTo(id string) {
	if err := j.srv.goTo(id); err != nil {
		j.t.Error(err)
	}
}

// standing is where one side has the window: the tab open in the terminal,
// its project, and the float's tab.
type standing struct{ tab, project, float string }

func (j *joined) window() (w standing) {
	j.do(func() tea.Cmd { w.tab, w.project, w.float = j.m.Standing(); return nil })
	return w
}

func (j *joined) server() standing {
	now := j.srv.clientsNow()
	if len(now) == 0 {
		return standing{} // restarting
	}
	c := now[0]
	c.mu.Lock()
	s, focused := standing{tab: c.base, project: c.project}, c.focused
	c.mu.Unlock()
	if focused != s.tab {
		s.float = focused
	}
	return s
}

// settle waits until nothing has gone either way for still, counted from
// now, and no float is still starting, and gives both sides. It has to have
// looked often enough too: a busy Mac can stop the whole test for longer than
// still, with everything yet to happen.
func (j *joined) settle(still time.Duration) (window, server standing) {
	j.last.Store(time.Now().UnixNano()) // what was just asked for may not have been sent yet
	deadline := time.Now().Add(5 * time.Second)
	const every = 5 * time.Millisecond
	looks, last := 0, int64(0)
	for {
		window = j.window()
		if now := j.last.Load(); now != last {
			looks, last = 0, now
		}
		looks++
		quiet := time.Since(time.Unix(0, last)) >= still && looks > int(still/every)/2
		if quiet && window.float != "starting" || time.Now().After(deadline) {
			return window, j.server()
		}
		time.Sleep(every)
	}
}

// agreeFor is how long the two have to agree: less than the 5 and 10 seconds
// after which the server and the window each put a lost move right, so one
// that only those mend still fails.
const agreeFor = 4 * time.Second

// agree waits until the two agree on where the window is with nothing on its
// way, and gives both sides, which differ when they never did. It can be
// quiet before that: the server waits for a tab to be sized before it says
// the window is there. Given where they may end up, it waits for them to
// agree on one of those, as both can still be where they started.
func (j *joined) agree(want ...standing) (window, server standing) {
	deadline := time.Now().Add(agreeFor)
	for {
		window, server = j.settle(250 * time.Millisecond)
		there := window == server && (len(want) == 0 || slices.Contains(want, window))
		if there || time.Now().After(deadline) {
			return window, server
		}
	}
}

// put has the window on tab and project pc with nothing else open, or on
// tab a2, before each run.
func (j *joined) put(empty bool) {
	j.t.Helper()
	want := standing{tab: j.ids["a2"], project: "pa"}
	j.do(func() tea.Cmd { return j.m.SelectTab(want.tab) })
	if empty {
		want = standing{project: "pc"}
		j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
		j.still(standing{tab: j.ids["b1"], project: "pb"})
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
	}
	j.still(want)
}

// still waits for both sides to be at want with nothing on its way, however
// long a busy Mac takes over it.
func (j *joined) still(want standing) {
	j.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		w, s := j.settle(40 * time.Millisecond)
		if w == want && s == want {
			return
		}
		if time.Now().After(deadline) {
			j.t.Fatalf("before the run the window is at %+v, the server at %+v, want %+v", w, s, want)
		}
	}
}

// opened waits for the open float to show a tab, and gives it.
func (j *joined) opened() string {
	var id string
	eventually(j.t, 5*time.Second, "the float to show its tab", func() bool {
		id = j.window().float
		return id != "" && id != "starting" && j.server().float == id
	})
	return id
}

// joinedCase is one thing A does with the server doing something d before or
// after, from project pc, which is empty, or from a2. run gives where the
// window may end up.
type joinedCase struct {
	name  string
	empty bool
	fresh bool // see join
	once  bool // one run for each delay
	run   func(j *joined, d time.Duration) []standing
}

var joinedCases = []joinedCase{
	{name: "exit in a scratch shell", run: func(j *joined, d time.Duration) []standing {
		j.shells()
		j.opened()
		time.Sleep(d)
		j.typed("exit\r")
		h := j.ts.harnessID()
		eventually(j.t, 5*time.Second, "the shell to end and the harness to show", func() bool { return j.window().float == h })
		return []standing{{tab: j.ids["a2"], project: "pa", float: h}}
	}},
	{name: "a float closed, then goto", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		j.ctrl(tea.KeySpace)
		time.Sleep(d)
		j.goTo(j.ids["a2"])
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "a float closed, then open forum", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		j.ctrl(tea.KeySpace)
		time.Sleep(d)
		return j.forum()
	}},
	{name: "goto, then the float closed", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		j.goTo(j.ids["a2"])
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.CloseFloat() }) // if the goto hasn't
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "open forum, then the float closed", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		go j.srv.clientsNow()[0].goToForum(protocol.Message{Type: protocol.TypeForum, Project: "pc"})
		want := j.forumIn() // the tab is there, and the window about to be moved
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.CloseFloat() })
		return want
	}},
	{name: "harness closed before it answers", empty: true, fresh: true, run: func(j *joined, d time.Duration) []standing {
		answers := j.harness.Load()
		j.ctrl(tea.KeySpace)
		time.Sleep(d)
		j.ctrl(tea.KeySpace)
		eventually(j.t, 5*time.Second, "the answer", func() bool { return j.harness.Load() > answers })
		return []standing{{project: "pc"}}
	}},
	{name: "harness closed after it answers", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		time.Sleep(d)
		j.ctrl(tea.KeySpace)
		return []standing{{project: "pc"}}
	}},
	{name: "a first shell with no harness yet", empty: true, run: func(j *joined, d time.Duration) []standing {
		eventually(j.t, busy, "the harness to go", func() bool {
			id := j.ts.harnessID()
			if id != "" {
				j.ts.Close(id) // again, as it does nothing to one still starting from the last run
			}
			return id == "" && !j.listed.Load()
		})
		j.settle(40 * time.Millisecond)
		j.shells()
		time.Sleep(d)
		return []standing{{project: "pc", float: j.opened()}}
	}},
	{name: "resized twice", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.size(190, 50)
		time.Sleep(d)
		j.size(200, 50)
		return []standing{{project: "pc"}}
	}},
	{name: "resized, then goto", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.size(190, 50)
		time.Sleep(d)
		j.goTo(j.ids["a2"])
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "goto, then resized", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.goTo(j.ids["a2"])
		time.Sleep(d)
		j.size(190, 50)
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "an empty project picked, then goto", run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		time.Sleep(d)
		// Nothing apart, the server may still be taking the pick, and what A
		// did last there is the pick (as in the case below). Once it has the
		// pick, only the goto is right.
		taken := j.server().project == "pc"
		j.goTo(j.ids["b1"])
		if !taken {
			return []standing{{tab: j.ids["b1"], project: "pb"}, {project: "pc"}}
		}
		return []standing{{tab: j.ids["b1"], project: "pb"}}
	}},
	{name: "goto, then an empty project picked", run: func(j *joined, d time.Duration) []standing {
		j.goTo(j.ids["b1"])
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		// Which of the two the server took last is down to chance.
		return []standing{{tab: j.ids["b1"], project: "pb"}, {project: "pc"}}
	}},
	{name: "an empty project picked, then a new tab", once: true, run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		time.Sleep(d)
		return j.newTab()
	}},
	{name: "a float come and gone in an empty project, then a new tab", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		j.shells()
		j.opened()
		j.do(func() tea.Cmd { return j.m.CloseFloat() })
		time.Sleep(d)
		return j.newTab()
	}},
	{name: "the tab left for an empty project ends", once: true, run: func(j *joined, d time.Duration) []standing {
		a3 := j.extra("pa")
		j.still(standing{tab: a3, project: "pa"})
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		time.Sleep(d)
		j.ts.Close(a3) // perhaps before the server has taken the pick
		return []standing{{project: "pc"}}
	}},
	{name: "an empty project left for the tab before it", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		j.goTo(j.ids["b1"])
		time.Sleep(d)
		j.size(190, 50)
		return []standing{{tab: j.ids["b1"], project: "pb"}}
	}},
	{name: "an empty project picked, then b1's", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.SelectProject("pb") })
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.SelectProject("pb") })
		return []standing{{tab: j.ids["b1"], project: "pb"}}
	}},
	{name: "an empty project picked, then Everything", once: true, run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.SelectEverything() })
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "in an empty project, then Everything", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.SelectEverything() })
		time.Sleep(d)
		return []standing{{tab: j.ids["b1"], project: "pb"}}
	}},
	{name: "the main harness's row", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.GoToFixed("", "harness") })
		eventually(j.t, 5*time.Second, "the harness in the main area", func() bool { w := j.window(); return w.tab != "" && w.tab == j.ts.harnessID() })
		return []standing{{tab: j.ts.harnessID()}}
	}},
	{name: "the main harness's row, then b1", run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.GoToFixed("", "harness") })
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
		return []standing{{tab: j.ids["b1"], project: "pb"}}
	}},
	{name: "next past notes and a forum not open to the board", run: func(j *joined, d time.Duration) []standing {
		return j.nexts(d, 3, "board")
	}},
	{name: "next past notes, a forum and a board not open", run: func(j *joined, d time.Duration) []standing {
		j.nexts(d, 4, "notes", "forum", "board")
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "notes not open, then b1", run: func(j *joined, d time.Duration) []standing {
		j.nexts(d, 1)
		j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
		j.paTabs("notes")
		return []standing{{tab: j.ids["b1"], project: "pb"}}
	}},
	{name: "the server restarts", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		j.restart()
		return []standing{{project: "pc"}}
	}},
	{name: "the server restarts under the harness", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		j.restart()
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.CloseFloat() })
		return []standing{{project: "pc"}}
	}},
	{name: "the server restarts under a scratch shell", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		j.shells()
		j.opened()
		j.restart()
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.CloseFloat() })
		return []standing{{project: "pc"}}
	}},
	{name: "a tab opened in an empty project, then the harness", empty: true, once: true, run: func(j *joined, d time.Duration) []standing {
		tab, err := j.ts.New("command", j.t.TempDir(), "c1", []string{"sleep", "3000"})
		if err != nil {
			j.t.Fatal(err)
		}
		inProject(j.ts, tab.Record.ID, "pc", "", "", "")
		time.Sleep(d)
		j.ctrl(tea.KeySpace)
		j.opened()
		j.ctrl(tea.KeySpace)
		return []standing{{project: "pc"}}
	}},
}

// nexts is A pressing next n times d apart from a2, whose project has no other
// session, harness or open tab, and gives where the last of kinds is once they
// all have their tabs.
func (j *joined) nexts(d time.Duration, n int, kinds ...string) []standing {
	for range n {
		j.ctrl('b')
		j.typed("n")
		time.Sleep(d)
	}
	return []standing{{tab: j.paTabs(kinds...), project: "pa"}}
}

// paTabs waits for pa to have a tab of each of kinds, and gives the last's.
func (j *joined) paTabs(kinds ...string) (id string) {
	j.t.Helper()
	for _, kind := range kinds {
		eventually(j.t, 5*time.Second, "pa's "+kind, func() bool {
			id = ""
			for _, tab := range j.ts.List() {
				if tab.Record.Kind == kind && tab.Record.ProjectID == "pa" {
					id = tab.Record.ID
				}
			}
			return id != ""
		})
	}
	return id
}

// forum is A opening pc's forum, and forumIn where that takes them.
func (j *joined) forum() []standing {
	j.ctrl('b')
	j.typed("f")
	return j.forumIn()
}

func (j *joined) forumIn() []standing {
	var id string
	eventually(j.t, 5*time.Second, "the forum tab", func() bool { id = j.ts.forumOf("pc"); return id != "" && j.ts.Get(id) != nil })
	return []standing{{tab: id, project: "pc"}}
}

// tidy closes the tabs a run opened, other than the harness.
// extra opens a tab in project and has A go to it.
func (j *joined) extra(project string) string {
	j.t.Helper()
	tab, err := j.ts.New("command", j.t.TempDir(), "extra", []string{"sleep", "3000"})
	if err != nil {
		j.t.Fatal(err)
	}
	id := tab.Record.ID
	inProject(j.ts, id, project, "", "", "")
	eventually(j.t, 20*time.Second, "the window to list it", func() bool {
		j.do(func() tea.Cmd { return j.m.SelectTab(id) })
		return j.window().tab == id
	})
	return id
}

// newTab has A open a tab from a window in pc, and is where they then are.
func (j *joined) newTab() []standing {
	j.t.Helper()
	before := map[string]bool{}
	for _, tab := range j.ts.List() {
		before[tab.Record.ID] = true
	}
	j.ctrl('t')
	var id string
	eventually(j.t, 5*time.Second, "the new tab", func() bool {
		for _, tab := range j.ts.List() {
			// The main harness may still have been starting, from a float
			// opened and closed just before.
			if !before[tab.Record.ID] && tab.Record.InBar() && tab.Record.ID != j.ts.harnessID() {
				id = tab.Record.ID
			}
		}
		return id != ""
	})
	return []standing{{tab: id, project: "pc"}}
}

func (j *joined) tidy() {
	j.notePrograms()
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["b1"]) })
	keep := []string{j.ids["a2"], j.ids["b1"], j.ts.harnessID()}
	for _, tab := range j.ts.List() {
		if !slices.Contains(keep, tab.Record.ID) {
			j.ts.Close(tab.Record.ID)
		}
	}
	eventually(j.t, 5*time.Second, "the run's tabs to close", func() bool {
		return !slices.ContainsFunc(j.ts.List(), func(tab *Tab) bool { return !slices.Contains(keep, tab.Record.ID) })
	})
}

// The window and the server agree on where the window is once both are
// still, and it's where A or the server took it, whatever crossed on the
// way.
func TestJoinedWindowAndServerAgree(t *testing.T) {
	if testing.Short() {
		t.Skip("about a minute")
	}
	for _, c := range joinedCases {
		t.Run(c.name, func(t *testing.T) {
			runs := 3 // so the whole takes about a minute
			if c.fresh {
				runs = 2 // a second or more each
			}
			if c.once {
				runs = 1
			}
			j := join(t, c.fresh)
			var counts []string
			for _, d := range []time.Duration{0, 3 * time.Millisecond, 20 * time.Millisecond} {
				bad, how := 0, ""
				for range runs {
					j.put(c.empty)
					want := c.run(j, d)
					if w, s := j.agree(want...); w != s || !slices.Contains(want, w) {
						bad++
						how = fmt.Sprintf("the window is at %+v, the server at %+v, want %+v", w, s, want)
					}
					j.tidy()
				}
				counts = append(counts, fmt.Sprintf("%v: %d of %d wrong", d, bad, runs))
				if bad > 0 {
					t.Errorf("%v apart, %d of %d runs: %s", d, bad, runs, how)
				}
			}
			t.Log(strings.Join(counts, ", "))
		})
	}
}

// What the test above looks for is there to be seen: two that differ for a
// while and then agree pass, and two that go on differing don't.
func TestJoinedTestSeesADisagreement(t *testing.T) {
	j := join(t, false)
	j.put(false)
	a2 := standing{tab: j.ids["a2"], project: "pa"}
	move := func(base, project string) {
		c := j.srv.clientsNow()[0]
		c.mu.Lock()
		defer c.mu.Unlock()
		c.base, c.focused, c.project = base, base, project
	}
	move(j.ids["b1"], "pb")
	back := time.AfterFunc(time.Second, func() { move(a2.tab, a2.project) })
	if w, s := j.agree(); w != a2 || s != a2 {
		t.Errorf("a second late the window is at %+v, the server at %+v, want both at %+v", w, s, a2)
	}
	back.Stop()
	move(j.ids["b1"], "pb")
	if w, s := j.agree(); w == s {
		t.Errorf("both are said to be at %+v, and the server isn't", w)
	}
	move(a2.tab, a2.project)
}

// Connecting again in an empty project, the window isn't on the tab it left
// for it: that tab's flag stays lit, and A is still told what it needs.
func TestConnectingAgainInAnEmptyProjectLeavesTheFlagLit(t *testing.T) {
	j := join(t, false)
	j.put(true)
	b1 := j.ids["b1"]
	if got, fail := lookCall(t, j.srv, b1, "Which region?"); got != "flagged" || fail != "" {
		t.Fatalf("look answered %q, %q", got, fail)
	}
	j.restart()
	if w, s := j.agree(); w != s || w != (standing{project: "pc"}) {
		t.Errorf("the window is at %+v, the server at %+v, want pc with nothing open", w, s)
	}
	if line, _ := look(j.ts, b1); line != "Which region?" {
		t.Errorf("b1's line is %q after connecting again", line)
	}
	if got, _ := lookCall(t, j.srv, b1, "And which zone?"); got != "flagged" {
		t.Errorf("look answered %q after connecting again", got)
	}
}

// A tab that opens in a project the server has just left the window in with
// nothing open isn't named. Asked for the project again, which the window does
// when it has waited too long (pickLate in internal/app), the server names it.
func TestAProjectAskedForAgainNamesItsTab(t *testing.T) {
	j := join(t, false)
	j.put(true)
	tab, err := j.ts.New("command", t.TempDir(), "c1", []string{"sleep", "3000"})
	if err != nil {
		t.Fatal(err)
	}
	inProject(j.ts, tab.Record.ID, "pc", "", "", "")
	if w, s := j.agree(); w != s || w.tab != "" {
		t.Fatalf("the window is at %+v, the server at %+v, want nothing open", w, s)
	}
	j.conn.Load().Send(protocol.Message{Type: protocol.TypeProject, ID: "again", Project: "pc"})
	want := standing{tab: tab.Record.ID, project: "pc"}
	eventually(t, 5*time.Second, "both to be on the tab", func() bool { return j.window() == want && j.server() == want })
}

// A side view opening beside the session sizes its program to what's left.
// While the view covers it the program keeps that size, and what it prints
// meanwhile is on screen when A goes back.
func TestJoinedSideView(t *testing.T) {
	j := join(t, false)
	defer j.notePrograms()
	id := j.ids["b1"]
	tab := j.ts.Get(id)
	onScreen := func(text string) (is bool) {
		j.do(func() tea.Cmd { is = strings.Contains(j.m.View().Content, text); return nil })
		return is
	}
	size := func(cols, rows int) func() bool {
		return func() bool {
			lines, _, _ := tab.Term.Screen()
			c := j.srv.clientsNow()[0]
			c.mu.Lock()
			defer c.mu.Unlock()
			v := c.views[id]
			return v != nil && v.cols == cols && v.rows == rows && len(lines) == rows
		}
	}
	covered := func() bool {
		c := j.srv.clientsNow()[0]
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.covered
	}
	eventually(t, 5*time.Second, "the session at its full size", size(129, 46))
	openSide(t, j.srv, id, "Plan", "the plan's text")
	eventually(t, 5*time.Second, "the view on screen", func() bool { return onScreen("the plan's text") })
	eventually(t, 5*time.Second, "the session at 80", size(80, 46))

	j.size(130, 50)
	eventually(t, 5*time.Second, "the session with no room beside it", size(81, 46))
	j.do(func() tea.Cmd { j.m.Focus(app.BlockSide); _, cmd := j.m.Update(nil); return cmd })
	eventually(t, 5*time.Second, "the server to hear the session is covered", covered)
	tab.Term.Paste("printed meanwhile") // the terminal echoes it
	j.settle(250 * time.Millisecond)
	if onScreen("printed meanwhile") || !size(81, 46)() {
		t.Fatal("the session shows, or was resized, while it's covered")
	}
	j.do(func() tea.Cmd { j.m.Focus(app.BlockTerminal); _, cmd := j.m.Update(nil); return cmd })
	eventually(t, 5*time.Second, "the session as it is now", func() bool { return onScreen("printed meanwhile") && !covered() })

	j.size(200, 50)
	closeSide(t, j.srv, id)
	eventually(t, 5*time.Second, "the session at its full size again", size(129, 46))
}
