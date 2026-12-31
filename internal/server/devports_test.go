package server

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
)

// slowPorts has no port answer in time, as on a busy computer. It's called
// before devWorldWith, whose server is closed by the time the wait is put back.
func slowPorts(t *testing.T) {
	t.Helper()
	was := devDialWait
	devDialWait = time.Nanosecond
	t.Cleanup(func() { devDialWait = was })
}

// noted puts the shared server web on the list as one that runs, and answered
// when last tried if up.
func (w *devWorld) noted(up bool) devRun {
	w.t.Helper()
	e := devservers.Entry{Name: "web", Port: w.port, Command: []string{"sleep", "120"}}
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	tab, err := w.ts.Open("", Opening{Kind: "command", Project: w.project, Server: devKey(w.project, "web"), Cwd: w.repo, Name: "web", Argv: e.Command})
	if err != nil {
		w.t.Fatal(err)
	}
	r := devRun{Tab: tab.Record.ID, Entry: e, Root: w.repo, Dir: w.repo, By: "Tag filter", At: time.Now().Unix(), Users: []string{w.a}, Up: up}
	w.srv.dev.change(func(d *devSaved) { d.Runs[w.project] = map[string]*devRun{"web": &r} })
	return r
}

// A port that's too slow to say isn't a free one, whoever has it.
func TestAPortTooSlowToSayStartsNothing(t *testing.T) {
	for _, kind := range []string{"one for all", "one for each worktree"} {
		for _, taken := range []bool{true, false} {
			t.Run(kind+map[bool]string{true: ", taken", false: ", free"}[taken], func(t *testing.T) {
				slowPorts(t)
				w := devWorldWith(t)
				e := w.entry()
				if kind != "one for all" {
					e = w.perTree()
				}
				w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
				if taken {
					ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port))
					if err != nil {
						t.Fatal(err)
					}
					defer ln.Close()
				}
				_, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "web"})
				if err == nil || !strings.Contains(err.Error(), "web wasn't started") {
					t.Errorf("said %v", err)
				}
				if !taken && (err == nil || !strings.Contains(err.Error(), "didn't finish") || !strings.Contains(err.Error(), "try again")) {
					t.Errorf("it doesn't say that it couldn't tell: %v", err)
				}
				if w.started() != 0 || w.serverTabs() != 0 {
					t.Error("it was started all the same")
				}
			})
		}
	}
}

// One slow look doesn't have a server that answered shown as one that doesn't.
func TestASlowLookLeavesAServerAsItWas(t *testing.T) {
	slowPorts(t)
	w := devWorldWith(t)
	w.noted(true)
	r := w.must("dev-get", w.a, devArgs{Name: "web"})
	first, _, _ := strings.Cut(r.Text, "\n") // all that a window is told
	if r.State != devUp || !strings.Contains(first, "web was up at") || !strings.Contains(first, "couldn't tell") {
		t.Errorf("one that was up: %+v", r)
	}
	if infos := w.srv.serverInfos(w.project); len(infos) != 1 || infos[0].State != devUp {
		t.Errorf("the window has %+v", infos)
	}
	w.srv.dev.change(func(d *devSaved) { d.Runs[w.project]["web"].Up = false })
	if r := w.must("dev-get", w.a, devArgs{Name: "web"}); r.State != devSilent || strings.Contains(r.Text, "nothing answers") || !strings.Contains(r.Text, "couldn't tell") {
		t.Errorf("one that wasn't: %+v", r)
	}
}

// A port that goes on not saying, as a hung program's does, isn't up for good,
// and one that answers when it's tried again stays up.
func TestAPortThatDidntSayIsTriedAgain(t *testing.T) {
	for _, answers := range []bool{true, false} {
		t.Run("answers: "+strconv.FormatBool(answers), func(t *testing.T) {
			every, long := devLookEvery, devSlowFor
			t.Cleanup(func() { devLookEvery, devSlowFor = every, long })
			devLookEvery, devSlowFor = 10*time.Millisecond, 200*time.Millisecond
			if !answers {
				slowPorts(t)
			}
			w := devWorldWith(t)
			ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port))
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			run := w.noted(true)
			w.srv.lookAgain(w.project, run) // as after a look that didn't say
			eventually(t, busy, "it to be tried again", func() bool {
				w.srv.dev.mu.Lock()
				defer w.srv.dev.mu.Unlock()
				return !w.srv.dev.slow[run.Tab]
			})
			if now, _ := w.srv.dev.run(w.project, "web"); now.Up != answers {
				t.Errorf("up is %v", now.Up)
			}
		})
	}
}

// A server out of reach is copied only when it's known not to answer.
func TestASlowLookLetsNoCopyThrough(t *testing.T) {
	for _, up := range []bool{true, false} {
		t.Run("up before: "+strconv.FormatBool(up), func(t *testing.T) {
			slowPorts(t)
			w := devWorldWith(t)
			w.ts.holdAside(w.noted(up).Tab, errors.New("a holder that stopped answering"))
			got, err := w.callAs("dev-copy", w.b, devArgs{Name: "web", Cwd: w.repo})
			if err != nil {
				t.Fatal(err)
			}
			text := got.(devReply).Text
			if !strings.Contains(text, "is running already") || !strings.Contains(text, "but may not answer") || strings.Contains(text, "doesn't answer") {
				t.Errorf("told %q", text)
			}
			w.srv.spend.Set(spend.Low)
			if got, err = w.callAs("dev-copy", w.b, devArgs{Name: "web", Cwd: w.repo}); err != nil || !strings.Contains(got.(devReply).Text, "maybe silent") {
				t.Errorf("on low told %+v, %v", got, err)
			}
		})
	}
}

// A command that may be a running server's isn't let through because InOut
// couldn't tell whose checkout it's for: here git is too slow, and the server
// has been given one for each worktree since it started.
func TestACopyThatCantBeToldIsNotLetThrough(t *testing.T) {
	w := devWorldWith(t)
	run := w.noted(true)
	if err := w.srv.work.SetRepo(w.project, w.repo); err != nil {
		t.Fatal(err)
	}
	e := run.Entry
	e.PerWorktree = true
	if err := devservers.Write(devListFile(w.project), []devservers.Entry{e}); err != nil {
		t.Fatal(err)
	}
	w.ts.roots = newRepoRoots(func(string) (string, bool) { return "", false })
	opened := func() error {
		return w.srv.noDevCopyOpened(w.b, w.ts.Get(w.b).Term.ProgramPID(), run.Entry.Command, w.repo)
	}
	if err := opened(); err == nil || !strings.Contains(err.Error(), "couldn't tell") || !strings.Contains(err.Error(), ownCopy) {
		t.Errorf("opened in a tab: %v", err)
	}
	// The hook asks this for a command Claude runs itself.
	if got, err := w.callAs("dev-copy", w.b, devArgs{Name: "web", Cwd: w.repo}); err != nil || !strings.Contains(got.(devReply).Text, "couldn't tell") {
		t.Errorf("run by Claude: %+v, %v", got, err)
	}
	w.srv.spend.Set(spend.Low)
	if err := opened(); err == nil || !strings.Contains(err.Error(), "may be a copy") || len(err.Error()) > 200 {
		t.Errorf("on low: %v", err)
	}
	w.ts.Close(run.Tab)
	eventually(t, busy, "it to stop", func() bool { return w.ts.ended(run.Tab) })
	if err := opened(); err != nil {
		t.Errorf("with none running: %v", err)
	}
}

// With its program gone, a port that's too slow to say isn't said to be free.
func TestAStopSaysWhenItCouldntTell(t *testing.T) {
	slowPorts(t)
	w := devWorldWith(t)
	w.noted(true)
	r := w.must("dev-stop", w.a, devArgs{Name: "web"})
	if r.State != devOff || !strings.Contains(r.Text, "web has stopped") || !strings.Contains(r.Text, "couldn't tell") {
		t.Errorf("told %+v", r)
	}
}

// Free is what both addresses have to say, and one that answers is enough.
func TestAPortIsFreeOnlyWhenBothAddressesSaySo(t *testing.T) {
	for _, c := range []struct{ a, b, want portSaid }{
		{portFree, portFree, portFree},
		{portFree, portUnsure, portUnsure},
		{portUnsure, portUnsure, portUnsure},
		{portAnswers, portFree, portAnswers},
		{portAnswers, portUnsure, portAnswers},
	} {
		if x, y := bothSaid(c.a, c.b), bothSaid(c.b, c.a); x != c.want || y != c.want {
			t.Errorf("%d and %d give %d and %d, not %d", c.a, c.b, x, y, c.want)
		}
	}
}

// A shared server has its port from its start, before it answers there.
func TestAServerStillStartingHasItsPort(t *testing.T) {
	w := devWorldWith(t)
	web := devservers.Entry{Name: "web", Port: w.port, Command: []string{"sleep", "100"}}
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &web})
	w.must("dev-start", w.a, devArgs{Name: "web"})
	api := devservers.Entry{Name: "api", Port: w.port, Command: []string{"sleep", "100"}}
	w.must("dev-add", w.a, devArgs{Name: "api", Entry: &api})
	if _, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "api"}); err == nil || !strings.Contains(err.Error(), "dev server web has port") {
		t.Errorf("it was started on web's: %v", err)
	}
	// One that has been given up on doesn't use it, so the port itself says.
	w.srv.dev.mu.Lock()
	clear(w.srv.dev.watching)
	w.srv.dev.mu.Unlock()
	if _, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "api"}); err != nil {
		t.Errorf("a silent one's port that's free: %v", err)
	}
}

// With git too slow to say whose checkout it is, that isn't taken as the one
// the server runs from.
func TestSlowGitIsSaidOfASharedServer(t *testing.T) {
	w := devWorldWith(t)
	w.noted(true)
	photos := w.worktree()
	if err := w.srv.work.SetRepo(w.project, w.repo); err != nil {
		t.Fatal(err)
	}
	w.ts.roots = newRepoRoots(func(string) (string, bool) { return "", false })
	if r := w.must("dev-get", w.b, devArgs{Name: "web", Cwd: photos}); !strings.Contains(r.Text, "couldn't tell which checkout") {
		t.Errorf("dev-get says %q", r.Text)
	}
	got, err := w.callAs("dev-copy", w.b, devArgs{Name: "web", Cwd: photos})
	if err != nil || !strings.Contains(got.(devReply).Text, "couldn't tell whether that's your checkout") {
		t.Errorf("a copy is told %+v, %v", got, err)
	}
	// The one it runs from is known without git.
	if r := w.must("dev-get", w.b, devArgs{Name: "web", Cwd: w.repo}); strings.Contains(r.Text, "which checkout") {
		t.Errorf("in its own checkout dev-get says %q", r.Text)
	}
	if got, err := w.callAs("dev-copy", w.b, devArgs{Name: "web", Cwd: w.repo}); err != nil || strings.Contains(got.(devReply).Text, "your checkout") {
		t.Errorf("a copy in its own checkout is told %+v, %v", got, err)
	}
	// So is a worktree's own.
	w.srv.dev.change(func(d *devSaved) {
		r := d.Runs[w.project]["web"]
		r.Entry.PerWorktree, r.Root = true, sameplace.Real(photos)
		d.Runs[w.project] = map[string]*devRun{r.key(): r}
	})
	if got, err := w.callAs("dev-copy", w.b, devArgs{Name: "web", Cwd: photos, Root: sameplace.Real(photos)}); err != nil || !strings.Contains(got.(devReply).Text, "is running already") || strings.Contains(got.(devReply).Text, "your checkout") {
		t.Errorf("a copy of its worktree's own is told %+v, %v", got, err)
	}
}

// Whichever of the machine's two addresses something is on, its port is taken.
func TestAPortIsTriedOnBothAddresses(t *testing.T) {
	was := devDialWait
	devDialWait = busy
	defer func() { devDialWait = was }()
	port := freePort(t)
	if got := tryPort(port); got != portFree {
		t.Errorf("one nothing has gives %d", got)
	}
	for _, ip := range []string{"127.0.0.1", "::1"} {
		if !hasAddress(ip) {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		if got := tryPort(port); got != portAnswers {
			t.Errorf("one on %s gives %d", ip, got)
		}
		ln.Close()
	}
	if hasAddress("192.0.2.1") {
		t.Error("an address kept for examples counts as this machine's")
	}
}
