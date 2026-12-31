package server

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/devservers"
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
	// One that goes on not saying, as a hung program's does, isn't up for good.
	run, _ := w.srv.dev.run(w.project, "web")
	w.srv.dev.mu.Lock()
	w.srv.dev.slow[run.Tab] = time.Now().Add(-devSlowFor)
	w.srv.dev.mu.Unlock()
	if r := w.must("dev-get", w.a, devArgs{Name: "web"}); r.State != devSilent || strings.Contains(r.Text, "nothing answers") || !strings.Contains(r.Text, "couldn't tell") {
		t.Errorf("one that wasn't: %+v", r)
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
		})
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
	w.noted(false)
	api := devservers.Entry{Name: "api", Port: w.port, Command: []string{"sleep", "100"}}
	w.must("dev-add", w.a, devArgs{Name: "api", Entry: &api})
	if _, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "api"}); err == nil || !strings.Contains(err.Error(), "dev server web has port") {
		t.Errorf("it was started on web's: %v", err)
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
