package server

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/store"
)

// perTree is w's site with one for each worktree.
func (w *devWorld) perTree() devservers.Entry {
	exe, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	return devservers.Entry{Name: "web", Port: w.port, PerWorktree: true,
		Command: []string{"env", "INOUT_TEST_SITE=" + devservers.PortMark, "INOUT_TEST_STARTS=" + w.starts, exe}}
}

func (w *devWorld) runIn(cwd string) devRun {
	w.t.Helper()
	r, ok := w.srv.dev.run(w.project, worktreeKey("web", cwd))
	if !ok {
		w.t.Fatalf("no server is kept for %s", cwd)
	}
	return r
}

func (w *devWorld) upIn(from, cwd string) string {
	w.t.Helper()
	var last devReply
	eventually(w.t, busy, "the server in "+cwd+" to be up", func() bool {
		last = w.must("dev-get", from, devArgs{Name: "web", Cwd: cwd})
		return last.State == devUp
	})
	return last.Text
}

// The brief's: two worktrees ask, two servers run on two ports, and each session
// is given its own address.
func TestEachWorktreeHasItsOwnServer(t *testing.T) {
	w := devWorldWith(t)
	e := w.perTree()
	if r := w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e}); !strings.Contains(r.Text, "Each worktree has its own") {
		t.Errorf("added, it says %q", r.Text)
	}
	photos := sameplace.Real(w.worktree())
	var wg sync.WaitGroup
	for from, cwd := range map[string]string{w.a: w.repo, w.b: photos} {
		wg.Go(func() {
			if _, _, err := w.do("dev-start", from, askYes, devArgs{Name: "web", Cwd: cwd}); err != nil {
				t.Errorf("in %s: %v", cwd, err)
			}
		})
	}
	wg.Wait()
	first, second := w.upIn(w.a, w.repo), w.upIn(w.b, photos)
	a, b := w.runIn(w.repo), w.runIn(photos)
	if a.Port == b.Port || !e.InRange(a.Port) || !e.InRange(b.Port) || w.started() != 2 || w.serverTabs() != 2 {
		t.Fatalf("ports %d and %d, %d starts, %d tabs", a.Port, b.Port, w.started(), w.serverTabs())
	}
	for text, port := range map[string]int{first: a.Port, second: b.Port} {
		if !strings.Contains(text, fmt.Sprintf("http://localhost:%d", port)) || strings.Contains(text, "another worktree") {
			t.Errorf("a session of the one on %d is told %q", port, text)
		}
	}
	infos := w.srv.serverInfos(w.project)
	if len(infos) != 2 || infos[0].Port == infos[1].Port || infos[0].Where == infos[1].Where || !infos[0].PerWorktree || infos[0].State != devUp {
		t.Errorf("the window has %+v", infos)
	}
	// Asking again starts nothing, and one's restart leaves the other.
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: photos})
	w.must("dev-restart", w.b, devArgs{Name: "web", Cwd: photos})
	w.upIn(w.b, photos)
	if now := w.runIn(photos); now.Port != b.Port || w.started() != 3 || w.runIn(w.repo).Tab != a.Tab || !devAnswers(a.Port) {
		t.Errorf("restarted on %d, %d starts", now.Port, w.started())
	}
	// A copy is one of the same worktree's.
	line := strings.Join(w.runIn(w.repo).command(), " ")
	for _, cwd := range []string{photos, w.repo} {
		if k, _ := devservers.Typed(strings.Join(w.runIn(cwd).command(), " "), cwd, w.known(w.b)); k.Name != "web" || k.Root != cwd {
			t.Errorf("typed in %s it's a copy of %+v", cwd, k)
		}
	}
	w.must("dev-stop", w.a, devArgs{Name: "web", Cwd: w.repo})
	if devAnswers(a.Port) || !devAnswers(b.Port) {
		t.Error("stopping one's stopped the other, or not its own")
	}
	if k, _ := devservers.Typed(line, w.repo, w.known(w.b)); k.Name != "" {
		t.Errorf("with its own stopped, a worktree's command is a copy of %+v", k)
	}
	if infos := w.srv.serverInfos(w.project); len(infos) != 1 {
		t.Errorf("with one stopped the window has %+v", infos)
	}
	if r := w.must("dev-list", w.a, devArgs{Cwd: w.repo}); !strings.Contains(r.Text, "isn't running for your checkout") || !strings.Contains(r.Text, strconv.Itoa(b.Port)) {
		t.Errorf("the list says %q", r.Text)
	}
	if _, _, err := w.do("dev-remove", w.a, askYes, devArgs{Name: "web", Cwd: w.repo}); err == nil || !strings.Contains(err.Error(), "is running for") {
		t.Errorf("removed while another worktree's runs: %v", err)
	}
	w.must("dev-stop", w.b, devArgs{Name: "web", Cwd: photos})
	w.must("dev-remove", w.a, devArgs{Name: "web", Cwd: w.repo})
}

// Two askers at once never get one port.
func TestPortsAreGivenOutOnce(t *testing.T) {
	w := devWorldWith(t)
	a := devAsk{project: w.project, devArgs: devArgs{Name: "web"}, entry: w.perTree()}
	for range 20 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		got, done := map[int]int{}, []func(){}
		for i := range 5 {
			wg.Go(func() {
				port, free, err := w.srv.devGivePort(a, "/recipe-"+strconv.Itoa(i))
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				got[port]++
				done = append(done, free)
				mu.Unlock()
			})
		}
		wg.Wait()
		if len(got) != 5 {
			t.Fatalf("given %v", got)
		}
		for _, free := range done {
			free()
		}
	}
	if len(w.srv.dev.ports) != 0 {
		t.Errorf("still kept: %v", w.srv.dev.ports)
	}
}

func TestAPortInUseIsPassedOver(t *testing.T) {
	w := devWorldWith(t)
	e := w.perTree()
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	var held []net.Listener
	for i := range devservers.Ports {
		if ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port+i)); err == nil {
			held = append(held, ln)
			defer ln.Close()
		}
	}
	_, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "web"})
	if err == nil || !strings.Contains(err.Error(), "all 20 ports") || w.started() != 0 {
		t.Fatalf("with every port taken: %v", err)
	}
	free := held[len(held)-1].Addr().(*net.TCPAddr).Port
	held[len(held)-1].Close()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.upIn(w.a, w.repo)
	if r := w.runIn(w.repo); r.Port != free || !devAnswers(w.port) {
		t.Errorf("it's on %d, and the free one was %d", r.Port, free)
	}
}

// Which of its servers each is stays known when InOut lost its notes, and when
// the entry is changed to one for all.
func TestAWorktreesServerIsFoundAgain(t *testing.T) {
	w := devWorldWith(t)
	e := w.perTree()
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	photos := sameplace.Real(w.worktree())
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: photos})
	w.upIn(w.b, photos)
	was := w.runIn(photos)
	w.srv.dev.change(func(d *devSaved) { delete(d.Runs, w.project) })
	if text := w.upIn(w.b, photos); !strings.Contains(text, strconv.Itoa(was.Port)) {
		t.Errorf("found again it's %q", text)
	}
	if now := w.runIn(photos); now.Port != was.Port || now.Tab != was.Tab {
		t.Errorf("found as %+v, and it was %+v", now, was)
	}
	one := w.entry()
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &one})
	if r := w.must("dev-get", w.b, devArgs{Name: "web", Cwd: photos}); r.State != devUp || !strings.Contains(r.Text, strconv.Itoa(was.Port)) {
		t.Errorf("changed to one for all, the running one is %+v", r)
	}
	w.must("dev-restart", w.b, devArgs{Name: "web", Cwd: photos})
	w.isUp(w.a)
	if devAnswers(was.Port) && was.Port != w.port || w.serverTabs() != 1 {
		t.Errorf("after a restart there are %d", w.serverTabs())
	}
}

// Archiving counts who uses each worktree's server.
func TestArchivingCountsAWorktreesServer(t *testing.T) {
	w := devWorldWith(t)
	e := w.perTree()
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	w.must("dev-start", w.b, devArgs{Name: "web"})
	w.upIn(w.b, w.repo)
	w.ts.update(w.b, func(r *store.TabRecord) bool { r.ProjectID = "login-page"; return true })
	if got := w.srv.devUsedOutside(w.ts.allRecords(), w.project, "", true); len(got) != 1 || got[0] != "Photo upload" {
		t.Errorf("used by %v", got)
	}
}
