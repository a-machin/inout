package server

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// TestMain's binary stands in for a site when INOUT_TEST_SITE names a port: see
// init. Each start of it adds a line to the file INOUT_TEST_STARTS names.
func init() {
	port := os.Getenv("INOUT_TEST_SITE")
	if port == "" {
		return
	}
	f, _ := os.OpenFile(os.Getenv("INOUT_TEST_STARTS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintln(f, os.Getpid())
	f.Close()
	ln, err := net.Listen("tcp", "localhost:"+port)
	if err != nil {
		fmt.Println("the port is taken")
		os.Exit(3)
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			os.Exit(4)
		}
		c.Close()
	}
}

type devWorld struct {
	t       *testing.T
	srv     *Server
	ts      *Tabs
	dir     string
	project string
	repo    string
	starts  string
	port    int
	a, b    string // two sessions
}

// devWorldWith is a project in a repo with two sessions and a site called web,
// not on its list yet.
func devWorldWith(t *testing.T) *devWorld {
	t.Helper()
	srv, ts, _, dir := callServer(t)
	p, err := srv.work.Create("Recipe app", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	w := &devWorld{t: t, srv: srv, ts: ts, dir: dir, project: p.ID, repo: gitRepo(t, "recipe"), starts: filepath.Join(dir, "starts"), port: freePort(t)}
	w.a, w.b = w.session("Tag filter"), w.session("Photo upload")
	return w
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func (w *devWorld) session(name string) string {
	w.t.Helper()
	tab, err := w.ts.New("command", w.dir, name, []string{"sleep", "120"})
	if err != nil {
		w.t.Fatal(err)
	}
	w.ts.update(tab.Record.ID, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Renamed = "claude", w.project, true
		r.Claude = &claude.Session{ID: "s-" + name, State: claude.Working}
		return true
	})
	return tab.Record.ID
}

func (w *devWorld) entry() devservers.Entry {
	exe, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	return devservers.Entry{Name: "web", Port: w.port,
		Command: []string{"env", "INOUT_TEST_SITE=" + strconv.Itoa(w.port), "INOUT_TEST_STARTS=" + w.starts, exe}}
}

// do makes call op as tab from, the user answering with answer when asked. It
// gives what they were asked too.
func (w *devWorld) do(op, from, answer string, a devArgs) (devReply, *questionArgs, error) {
	w.t.Helper()
	if a.Cwd == "" {
		a.Cwd = w.repo
	}
	raw, err := json.Marshal(a)
	if err != nil {
		w.t.Fatal(err)
	}
	var asked *questionArgs
	out, err := w.srv.callOrAsk(protocol.Message{Op: op, Caller: from, Args: raw}, func(q questionArgs) (string, error) {
		asked = &q
		return answer, nil
	})
	r, _ := out.(devReply)
	return r, asked, err
}

func (w *devWorld) must(op, from string, a devArgs) devReply {
	w.t.Helper()
	r, _, err := w.do(op, from, askYes, a)
	if err != nil {
		w.t.Fatalf("%s: %v", op, err)
	}
	return r
}

func (w *devWorld) add() {
	w.t.Helper()
	e := w.entry()
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
}

func (w *devWorld) isUp(from string) string {
	w.t.Helper()
	var r devReply
	eventually(w.t, busy, "web to be up", func() bool {
		r = w.must("dev-get", from, devArgs{Name: "web"})
		return r.State == devUp
	})
	return r.Text
}

func (w *devWorld) started() int {
	data, _ := os.ReadFile(w.starts)
	return strings.Count(string(data), "\n")
}

func (w *devWorld) serverTabs() int {
	n := 0
	for _, t := range w.ts.List() {
		if t.Record.Server != "" {
			n++
		}
	}
	return n
}

// The point of it all: with the first up, a second is never started.
func TestASecondCopyIsNeverStarted(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	var wg sync.WaitGroup
	for _, from := range []string{w.a, w.b, w.a, w.b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := w.do("dev-start", from, askNo, devArgs{Name: "web"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	w.isUp(w.a)
	r := w.must("dev-start", w.b, devArgs{Name: "web"})
	for _, want := range []string{fmt.Sprintf("web is up at http://localhost:%d.", w.port), w.repo, "(branch recipe)", "started at commit ", "nothing was started", "Also using it: Tag filter"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("the second is told %q, without %q", r.Text, want)
		}
	}
	if n, tabs := w.started(), w.serverTabs(); n != 1 || tabs != 1 {
		t.Errorf("it was started %d times, in %d tabs", n, tabs)
	}
}

func TestNothingRunsWithoutAYes(t *testing.T) {
	w := devWorldWith(t)
	e := w.entry()
	_, q, err := w.do("dev-add", w.a, askNo, devArgs{Name: "web", Entry: &e})
	if err == nil || q == nil || !strings.Contains(q.Body, devservers.Quote(e.Command)) {
		t.Fatalf("asked %+v, %v", q, err)
	}
	if list, _ := devservers.Read(devListFile(w.project)); len(list) != 0 {
		t.Errorf("it's on the list after a no: %+v", list)
	}
	w.add()
	// Changed in the file, as an agent might.
	e.Command = append(e.Command, "--more")
	if err := devservers.Write(devListFile(w.project), []devservers.Entry{e}); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"dev-start", "dev-restart"} {
		_, q, err = w.do(op, w.a, askNo, devArgs{Name: "web"})
		if err == nil || q == nil || !strings.Contains(q.Body, "--more") {
			t.Errorf("%s: asked %+v, %v", op, q, err)
		}
	}
	if w.started() != 0 || w.serverTabs() != 0 {
		t.Error("it was started")
	}
	if note := w.srv.devNote(w.ts.Get(w.a).Record); note != "" {
		t.Errorf("sessions are told of one that isn't agreed to: %q", note)
	}
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
}

func TestOneInUseIsNotTakenAway(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	w.must("dev-start", w.b, devArgs{Name: "web"})
	for _, op := range []string{"dev-stop", "dev-restart"} {
		_, q, err := w.do(op, w.b, askNo, devArgs{Name: "web"})
		if err == nil || q == nil || !strings.Contains(q.Body, "Tag filter") || strings.Contains(q.Body, "Photo upload") {
			t.Errorf("%s: asked %+v, %v", op, q, err)
		}
	}
	if w.isUp(w.a); w.started() != 1 {
		t.Errorf("started %d times", w.started())
	}
	// After a yes the session it was taken from still counts as using it.
	w.must("dev-restart", w.b, devArgs{Name: "web"})
	if text := w.isUp(w.b); !strings.Contains(text, "Also using it: Tag filter") {
		t.Errorf("after a restart: %q", text)
	}
	// With the other closed there's nobody to ask about.
	w.ts.Close(w.a)
	eventually(t, busy, "the session to go", func() bool { return w.ts.ended(w.a) })
	if r, q, err := w.do("dev-stop", w.b, askNo, devArgs{Name: "web"}); err != nil || q != nil || r.State != devOff {
		t.Errorf("alone: %+v, asked %+v, %v", r, q, err)
	}
	if devAnswers(w.port) {
		t.Error("it still answers")
	}
}

func TestRestartRunsTheCallersCheckout(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	tree := filepath.Join(w.dir, "recipe-tags")
	git(t, w.repo, "worktree", "add", "-q", "-b", "tag-filter", tree)
	tree, _ = filepath.EvalSymlinks(tree)
	r := w.must("dev-start", w.a, devArgs{Name: "web", Cwd: tree})
	if !strings.Contains(r.Text, "isn't your checkout") || !strings.Contains(r.Text, "(tag-filter)") {
		t.Errorf("another checkout's session is told %q", r.Text)
	}
	w.must("dev-restart", w.a, devArgs{Name: "web", Cwd: tree})
	if text := w.isUp(w.a); !strings.Contains(text, "(branch tag-filter)") {
		t.Errorf("after the restart: %q", text)
	}
	if w.started() != 2 || w.serverTabs() != 1 {
		t.Errorf("started %d times, %d tabs", w.started(), w.serverTabs())
	}
	infos := w.srv.serverInfos(w.project)
	if len(infos) != 1 || infos[0].State != devUp || infos[0].Where != "tag-filter" || infos[0].By != "Tag filter" || len(infos[0].Commit) != 7 {
		t.Errorf("the window has %+v", infos)
	}
	// One that can't be put in the new place is left running.
	e := w.entry()
	e.Folder = "nowhere"
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	if _, _, err := w.do("dev-restart", w.a, askYes, devArgs{Name: "web"}); err == nil || !devAnswers(w.port) {
		t.Errorf("restarted into no folder: %v", err)
	}
}

func TestAPortSomethingElseHas(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, _, err = w.do("dev-start", w.a, askYes, devArgs{Name: "web"})
	if err == nil || !strings.Contains(err.Error(), "didn't start") || !strings.Contains(err.Error(), "process "+strconv.Itoa(os.Getpid())) {
		t.Errorf("said %v", err)
	}
	if w.started() != 0 {
		t.Error("it was started all the same")
	}
}

func TestOneThatFailsSaysWhy(t *testing.T) {
	w := devWorldWith(t)
	e := devservers.Entry{Name: "web", Command: []string{"sh", "-c", "echo no such recipe; exit 7"}}
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	if _, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	var r devReply
	eventually(t, busy, "it to be seen to have ended", func() bool {
		r = w.must("dev-get", w.a, devArgs{Name: "web"})
		return r.State == devStopped
	})
	if !strings.Contains(r.Text, "status 7") || !strings.Contains(r.Text, "no such recipe") {
		t.Errorf("it says %q", r.Text)
	}
}

func TestAServersTabIsNotTheUsersShell(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	run, _ := w.srv.dev.run(w.project, "web")
	if w.srv.usersShell(run.Tab, 0) {
		t.Error("what a dev server runs counts as the user's own typing")
	}
}

func TestSessionsAreToldOfTheServers(t *testing.T) {
	w := devWorldWith(t)
	start := func() string { return w.srv.handOver(w.a, claude.Event{Name: "SessionStart", SessionID: "s"}).Context }
	if strings.Contains(start(), "dev servers") {
		t.Error("told with none on the list")
	}
	w.add()
	got := w.srv.devNote(w.ts.Get(w.a).Record)
	if !strings.Contains(start(), got) || !strings.Contains(got, "web") || len(got)/4 > 60 {
		t.Errorf("told %q (%d tokens or so)", got, len(got)/4)
	}
	w.srv.spend.Set(spend.Low)
	if strings.Contains(start(), "dev servers") {
		t.Error("told on low")
	}
}

// A server carries on through a restart of InOut, and its session gets the same
// one after. One whose program went meanwhile stays stopped.
func TestAServerThroughARestart(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	next := func() {
		t.Helper()
		w.ts.DetachAll()
		w.srv, w.ts = startAgain(t)
		w.srv.readDevLists()
		go w.srv.readEvents()
	}
	next()
	if r := w.must("dev-start", w.b, devArgs{Name: "web"}); r.State != devUp || w.started() != 1 {
		t.Errorf("after a restart: %+v, started %d times", r, w.started())
	}
	run, _ := w.srv.dev.run(w.project, "web")
	pid := w.ts.Get(run.Tab).Term.ProgramPID()
	w.ts.DetachAll()
	p, _ := os.FindProcess(pid)
	p.Kill()
	eventually(t, busy, "its holder to go", func() bool { _, err := os.Stat(paths.HolderExit(run.Tab)); return err == nil })
	next()
	if r := w.must("dev-get", w.b, devArgs{Name: "web"}); r.State != devStopped || w.serverTabs() != 0 {
		t.Errorf("after it went: %+v, %d tabs", r, w.serverTabs())
	}
}

func TestTakingOneOffTheList(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	if _, _, err := w.do("dev-remove", w.a, askYes, devArgs{Name: "web"}); err == nil {
		t.Error("a running one was taken off")
	}
	w.must("dev-stop", w.a, devArgs{Name: "web"})
	w.must("dev-remove", w.a, devArgs{Name: "web"})
	if got := w.srv.serverInfos(w.project); len(got) != 0 {
		t.Errorf("the window still has %+v", got)
	}
	if _, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "web"}); err == nil {
		t.Error("one off the list was started")
	}
}
