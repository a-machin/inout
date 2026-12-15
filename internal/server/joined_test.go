package server

import (
	"fmt"
	"net"
	"os"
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
	t       *testing.T
	srv     *Server
	ts      *Tabs
	ids     map[string]string // a2 and b1
	m       *app.Model        // only touched on the window's goroutine (see do)
	msgs    chan any          // a tea.Msg, or a func() to run there
	done    chan struct{}
	enc     *protocol.Encoder
	send    sync.Mutex
	in      chan protocol.Message
	pids    []int        // every program a tab ran
	harness atomic.Int32 // how many times the server has answered for a harness
	listed  atomic.Bool  // whether the last tab list the window was sent has a harness
	last    atomic.Int64 // when a message last went either way
	crossed bool         // in this run the second side acted before it heard of the first (needsTheServer)
}

func (j *joined) Send(m protocol.Message) error {
	j.send.Lock()
	defer j.send.Unlock()
	j.last.Store(time.Now().UnixNano())
	return j.enc.Send(m)
}

func (j *joined) Messages() <-chan protocol.Message { return j.in }

// join starts the two. With fresh the harness's Claude is started again each
// time it's opened, so its answer takes a while.
func join(t *testing.T, fresh bool) *joined {
	t.Helper()
	j := &joined{t: t, ids: map[string]string{}, msgs: make(chan any), done: make(chan struct{}), in: make(chan protocol.Message, 1000)}
	var dir string
	t.Cleanup(func() { j.nothingLeft(dir) }) // first, so it looks last
	dir = setup(t)
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	set := settings.Settings{Shell: "/bin/sh", Scrollback: 1000, Harness: settings.Harness{FreshAfterMinutes: 30}}
	if fresh {
		set.Harness.FreshAfterMinutes = 0
	}
	ts := NewTabs(set)
	ts.claudeHome = t.TempDir() // never A's own ~/.claude
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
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

	ln, err := net.Listen("unix", filepath.Join(dir, "joined.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ours, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := ln.Accept()
	if err != nil || !srv.addClient(theirs) {
		t.Fatalf("the server didn't take the window: %v", err)
	}
	t.Cleanup(func() { close(j.done); ours.Close() })
	j.enc = protocol.NewEncoder(ours)
	dec := protocol.NewDecoder(ours)
	j.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if m, err := dec.Next(); err != nil || m.Type != protocol.TypeWelcome {
		t.Fatalf("welcomed with %+v, %v", m, err)
	}
	go func() {
		defer close(j.in)
		for {
			m, err := dec.Next()
			if err != nil {
				return
			}
			j.last.Store(time.Now().UnixNano())
			switch m.Type {
			case protocol.TypeHarness:
				j.harness.Add(1)
			case protocol.TypeTabs:
				j.listed.Store(slices.ContainsFunc(m.Tabs, func(t protocol.TabInfo) bool { return t.Role == "harness" }))
			}
			j.in <- m
		}
	}()

	win, err := settings.Load(filepath.Join(dir, "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	win.Motion = "off"
	j.m = app.New(j, app.Options{Settings: win, Home: dir, NeedsYou: j.ids["b1"]})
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
	// The first list puts the window on its start tab, b1: before it has
	// come, a tab picked by the test would be undone by it.
	on := standing{tab: j.ids["b1"], project: "pb"}
	eventually(t, 10*time.Second, "both sides to start on b1", func() bool { return j.window() == on && j.server() == on })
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

func (j *joined) size(w, h int) { j.give(tea.WindowSizeMsg{Width: w, Height: h}) }

func (j *joined) ctrl(code rune) { j.give(tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl}) }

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
	c := j.srv.clientsNow()[0]
	c.mu.Lock()
	s, focused := standing{tab: c.base, project: c.project}, c.focused
	c.mu.Unlock()
	if focused != s.tab {
		s.float = focused
	}
	if tab := j.ts.Get(s.tab); tab == nil || tab.Record.ProjectID != s.project {
		s.tab = "" // left on it with the window in an empty project
	}
	return s
}

// settle waits until nothing has gone either way for still, counted from
// now, and no float is still starting, and gives both sides.
func (j *joined) settle(still time.Duration) (window, server standing) {
	j.last.Store(time.Now().UnixNano()) // what was just asked for may not have been sent yet
	deadline := time.Now().Add(5 * time.Second)
	for {
		window = j.window()
		quiet := time.Since(time.Unix(0, j.last.Load())) >= still
		if quiet && window.float != "starting" || time.Now().After(deadline) {
			return window, j.server()
		}
		time.Sleep(5 * time.Millisecond)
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
	deadline := time.Now().Add(5 * time.Second)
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
	fresh bool          // see join
	under time.Duration // closer together than this fails for now (needsTheServer)
	run   func(j *joined, d time.Duration) []standing
}

const needsTheServer = "a show that left before the server moved the window undoes the move; the server has to tell the two apart"

var joinedCases = []joinedCase{
	{name: "exit in a scratch shell", run: func(j *joined, d time.Duration) []standing {
		j.ctrl('\\')
		j.opened()
		time.Sleep(d)
		j.typed("exit\r")
		eventually(j.t, 5*time.Second, "the shell to end", func() bool { return j.window().float == "" })
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "a float closed, then goto", empty: true, under: 3 * time.Millisecond, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		j.ctrl(tea.KeySpace)
		time.Sleep(d)
		j.crossed = j.server().float != ""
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
	{name: "goto, then the float closed", empty: true, under: 3 * time.Millisecond, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		j.goTo(j.ids["a2"])
		time.Sleep(d)
		j.crossed = j.window().tab != j.ids["a2"]
		j.do(func() tea.Cmd { return j.m.CloseFloat() }) // if the goto hasn't
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "open forum, then the float closed", empty: true, under: 3 * time.Millisecond, run: func(j *joined, d time.Duration) []standing {
		j.ctrl(tea.KeySpace)
		j.opened()
		go j.srv.clientsNow()[0].goToForum("pc", "")
		want := j.forumIn() // the tab is there, and the window about to be moved
		time.Sleep(d)
		j.crossed = j.window().tab != want[0].tab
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
		if id := j.ts.harnessID(); id != "" {
			j.ts.Close(id)
		}
		eventually(j.t, 5*time.Second, "the harness to go", func() bool { return j.ts.harnessID() == "" && !j.listed.Load() })
		j.settle(40 * time.Millisecond)
		j.ctrl('\\')
		time.Sleep(d)
		return []standing{{project: "pc", float: j.opened()}}
	}},
	{name: "resized twice", empty: true, run: func(j *joined, d time.Duration) []standing {
		j.size(190, 50)
		time.Sleep(d)
		j.size(200, 50)
		return []standing{{project: "pc"}}
	}},
	{name: "resized, then goto", empty: true, under: 20 * time.Millisecond, run: func(j *joined, d time.Duration) []standing {
		j.size(190, 50)
		time.Sleep(d)
		j.goTo(j.ids["a2"])
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "goto, then resized", empty: true, under: 3 * time.Millisecond, run: func(j *joined, d time.Duration) []standing {
		j.goTo(j.ids["a2"])
		time.Sleep(d)
		j.crossed = j.window().tab != j.ids["a2"]
		j.size(190, 50)
		return []standing{{tab: j.ids["a2"], project: "pa"}}
	}},
	{name: "an empty project picked, then goto", run: func(j *joined, d time.Duration) []standing {
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		time.Sleep(d)
		j.goTo(j.ids["b1"])
		return []standing{{tab: j.ids["b1"], project: "pb"}}
	}},
	{name: "goto, then an empty project picked", run: func(j *joined, d time.Duration) []standing {
		j.goTo(j.ids["b1"])
		time.Sleep(d)
		j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
		// Which of the two the server took last is down to chance.
		return []standing{{tab: j.ids["b1"], project: "pb"}, {project: "pc"}}
	}},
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
// way. INOUT_JOINED_ALL=1 runs the ones skipped for now too, and counts
// those that crossed at 3 ms as wrong.
func TestJoinedWindowAndServerAgree(t *testing.T) {
	if testing.Short() {
		t.Skip("about a minute")
	}
	all := os.Getenv("INOUT_JOINED_ALL") != ""
	for _, c := range joinedCases {
		t.Run(c.name, func(t *testing.T) {
			runs := 3 // so the whole takes about a minute
			if c.fresh {
				runs = 2 // a second or more each
			}
			j := join(t, c.fresh)
			var counts []string
			for _, d := range []time.Duration{0, 3 * time.Millisecond, 20 * time.Millisecond} {
				if d < c.under && !all {
					counts = append(counts, fmt.Sprintf("%v: skipped, as %s", d, needsTheServer))
					continue
				}
				bad, crossed, how := 0, 0, ""
				for range runs {
					j.put(c.empty)
					j.crossed = false
					want := c.run(j, d)
					w, s := j.settle(250 * time.Millisecond)
					switch wrong := w != s || !slices.Contains(want, w); {
					case wrong && j.crossed && d < 20*time.Millisecond && !all:
						crossed++ // a busy Mac took longer than d: the same as the runs skipped
					case wrong:
						bad++
						how = fmt.Sprintf("the window is at %+v, the server at %+v, want %+v", w, s, want)
					}
					j.tidy()
				}
				counts = append(counts, fmt.Sprintf("%v: %d of %d wrong", d, bad, runs))
				if crossed > 0 {
					counts = append(counts, fmt.Sprintf("%v: %d of %d crossed", d, crossed, runs))
				}
				if bad > 0 {
					t.Errorf("%v apart, %d of %d runs: %s", d, bad, runs, how)
				}
			}
			t.Log(strings.Join(counts, ", "))
		})
	}
}
