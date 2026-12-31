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

// quietTree is an entry with one for each worktree that never answers.
func quietTree(w *devWorld) devservers.Entry {
	return devservers.Entry{Name: "web", Port: w.port, PerWorktree: true, Command: []string{"sleep", "100"}}
}

// addQuiet puts it on the list, and gives another worktree.
func (w *devWorld) addQuiet() (photos string) {
	w.t.Helper()
	e := quietTree(w)
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	return sameplace.Real(w.worktree())
}

// A start that waits for its last port to be let go of doesn't take one that
// another start was given and noted meanwhile.
func TestAPortGivenMeanwhileIsPassedOver(t *testing.T) {
	w := devWorldWith(t)
	photos := w.addQuiet()
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: photos})
	w.must("dev-stop", w.b, devArgs{Name: "web", Cwd: photos})
	ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a := devAsk{project: w.project, devArgs: devArgs{Name: "web"}, entry: quietTree(w)}
	got := make(chan int)
	go func() { // past the turn, as two projects' servers aren't in each other's
		port, done, err := w.srv.devGivePort(a, photos)
		if err != nil {
			t.Error(err)
		}
		done()
		got <- port
	}()
	time.Sleep(300 * time.Millisecond)
	w.must("dev-start", w.a, devArgs{Name: "web"})
	if port, first := <-got, w.runIn(w.repo).Port; port == first {
		t.Errorf("both were given %d", port)
	}
}

func TestAnAskFromInsideAWorktreeIsAboutIt(t *testing.T) {
	w := devWorldWith(t)
	photos := w.addQuiet()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: photos})
	in := filepath.Join(photos, "vendor", "theme")
	if err := os.MkdirAll(in, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, in, "init", "-q")
	if r := w.must("dev-start", w.b, devArgs{Name: "web", Cwd: in}); !strings.Contains(r.Text, "(branch photos)") {
		t.Errorf("in a repo inside it, it's given %q", r.Text)
	}
	// From elsewhere it's never a guess what's stopped.
	for _, op := range []string{"dev-stop", "dev-restart"} {
		if _, _, err := w.do(op, w.b, askYes, devArgs{Name: "web", Cwd: w.t.TempDir()}); err == nil || !strings.Contains(err.Error(), "from the worktree it's for") {
			t.Errorf("%s from no worktree: %v", op, err)
		}
	}
	if r := w.must("dev-start", w.a, devArgs{Name: "web", Cwd: t.TempDir()}); !strings.Contains(r.Text, "main checkout's") {
		t.Errorf("asked for from no worktree: %q", r.Text)
	}
	_, q, err := w.do("dev-stop", w.a, askNo, devArgs{Name: "web", Cwd: in})
	if err == nil || q == nil || !strings.Contains(q.Body, fmt.Sprintf("port %d", w.runIn(photos).Port)) || !strings.Contains(q.Body, photos) {
		t.Errorf("the question is %+v, %v", q, err)
	}
	w.must("dev-stop", w.a, devArgs{Name: "web", Cwd: in})
	if !w.srv.devLive(w.runIn(w.repo)) || w.srv.devLive(w.runIn(photos)) {
		t.Error("the wrong one was stopped")
	}
}

// slowGit has git too slow to say which repo these checkouts are of. The one
// that's asked stays, as the tabs' own lookups read it meanwhile.
func (w *devWorld) slowGit(checkouts ...string) {
	r := w.ts.roots
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, dir := range checkouts {
		r.by[checkoutOf(dir)] = &repoRoot{next: time.Now().Add(time.Hour)}
	}
}

func TestSlowGitStopsNoOthersServer(t *testing.T) {
	w := devWorldWith(t)
	photos := w.addQuiet()
	w.must("dev-start", w.b, devArgs{Name: "web"})
	w.slowGit(w.repo, photos)
	if err := w.srv.work.SetRepo(w.project, w.repo); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.do("dev-stop", w.b, askYes, devArgs{Name: "web", Cwd: photos}); err == nil || !strings.Contains(err.Error(), "git was too slow") || !w.srv.devLive(w.runIn(w.repo)) {
		t.Errorf("stopped from photos while git was slow: %v", err)
	}
}

func TestOneWorktreeHasOneServerHoweverItsPathIsTyped(t *testing.T) {
	w := devWorldWith(t)
	photos := w.addQuiet()
	other := filepath.Join(filepath.Dir(photos), "Recipe-Photos")
	if _, err := os.Stat(other); err != nil {
		t.Skip("capitals matter in this file system")
	}
	w.must("dev-start", w.a, devArgs{Name: "web", Cwd: photos})
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: other})
	if n := w.serverTabs(); n != 1 {
		t.Errorf("it has %d", n)
	}
	if k, _ := devservers.Typed("sleep 100", other, w.known(w.b)); k.Name != "web" {
		t.Error("its command is let through")
	}
}

func TestASharedServerIsKeptOffAGivenPort(t *testing.T) {
	w := devWorldWith(t)
	w.addQuiet()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	api := devservers.Entry{Name: "api", Port: w.runIn(w.repo).Port, Command: []string{"sleep", "100"}}
	w.must("dev-add", w.a, devArgs{Name: "api", Entry: &api})
	if _, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "api"}); err == nil || !strings.Contains(err.Error(), "dev server web has port") {
		t.Errorf("it was started on web's: %v", err)
	}
}

func TestACopyOnTheEntrysOwnPort(t *testing.T) {
	w := devWorldWith(t)
	w.addQuiet()
	ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	for _, line := range []string{"sleep 100", "PORT=" + strconv.Itoa(w.port) + " sleep 100"} {
		if k, _ := devservers.Typed(line, w.repo, w.known(w.b)); k.Name != "web" || !k.Running {
			t.Errorf("%q is let through", line)
		}
	}
}

// Two calls that were both read before either had its turn, once the entry has
// become one for all.
func TestTwoCallsAfterItBecomesOneForAll(t *testing.T) {
	w := devWorldWith(t)
	photos := w.addQuiet()
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: photos})
	one := devservers.Entry{Name: "web", Port: w.port, Command: []string{"sleep", "100"}}
	w.must("dev-add", w.b, devArgs{Name: "web", Entry: &one, Cwd: photos})
	if r := w.must("dev-get", w.a, devArgs{Name: "web"}); strings.Contains(r.Text, "gives you your own") {
		t.Errorf("one for all says %q", r.Text)
	}
	ask := func(op string) devAsk {
		raw, _ := json.Marshal(devArgs{Name: "web", Cwd: photos})
		a, err := w.srv.devAsk(op, w.b, w.ts.Get(w.b).Term.ProgramPID(), raw)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	restart, start := ask("dev-restart"), ask("dev-start")
	if _, err := w.srv.restartDev(restart); err != nil {
		t.Fatal(err)
	}
	if _, err := w.srv.startDev(start); err != nil {
		t.Fatal(err)
	}
	if n := w.serverTabs(); n != 1 {
		t.Errorf("one for all has %d", n)
	}
}

func TestAServerOfADeletedWorktree(t *testing.T) {
	w := devWorldWith(t)
	photos := w.addQuiet()
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: photos})
	git(t, w.repo, "worktree", "remove", "--force", photos)
	if _, _, err := w.do("dev-remove", w.a, askYes, devArgs{Name: "web"}); err == nil || !strings.Contains(err.Error(), "close tab") {
		t.Errorf("removed: %v", err)
	}
	w.ts.Close(w.runIn(photos).Tab)
	eventually(t, busy, "its notes to go", func() bool {
		w.must("dev-list", w.a, devArgs{})
		return len(w.srv.dev.runsOf(w.project, "web")) == 0
	})
}

// A project whose repo has gone doesn't run its server in one around it.
func TestARepoThatHasGoneIsNotTheOneAroundIt(t *testing.T) {
	outer := gitRepo(t, "outer")
	in := filepath.Join(outer, "recipe")
	if err := os.MkdirAll(in, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := itsCheckout(in); got != "" {
		t.Errorf("a folder with no repo of its own is taken as %s", got)
	}
	if got := itsCheckout(outer); got != sameplace.Real(outer) {
		t.Errorf("a repo's own checkout is %q", got)
	}
}

func TestNoServerRunsInARepoAroundTheProjects(t *testing.T) {
	w := devWorldWith(t)
	outer := gitRepo(t, "outer")
	in := filepath.Join(outer, "recipe")
	if err := os.MkdirAll(in, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.srv.work.SetRepo(w.project, in); err != nil {
		t.Fatal(err)
	}
	e := quietTree(w)
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	_, _, err := w.do("dev-start", w.a, askYes, devArgs{Name: "web", Cwd: t.TempDir()})
	if err == nil || strings.Contains(err.Error(), "--folder") || w.serverTabs() != 0 {
		t.Errorf("started with no repo of its own: %v", err)
	}
	for _, op := range []string{"dev-get", "dev-list"} {
		if r := w.must(op, w.a, devArgs{Name: "web", Cwd: t.TempDir()}); !strings.Contains(r.Text, "nowhere to run") {
			t.Errorf("%s says %q", op, r.Text)
		}
	}
}

// A worktree inside the repo that has been removed, with its folder left.
func TestStopInAFolderLeftOfAWorktree(t *testing.T) {
	w := devWorldWith(t)
	w.addQuiet()
	in := filepath.Join(sameplace.Real(w.repo), "trees", "tags")
	git(t, w.repo, "worktree", "add", "-q", "-b", "tags", in)
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: in})
	git(t, w.repo, "worktree", "remove", "--force", in)
	if err := os.MkdirAll(filepath.Join(in, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.do("dev-restart", w.b, askYes, devArgs{Name: "web", Cwd: in}); err == nil || !w.srv.devLive(w.runIn(in)) {
		t.Errorf("restarted where there's no checkout: %v", err)
	}
	w.must("dev-stop", w.b, devArgs{Name: "web", Cwd: filepath.Join(in, "cache")})
	if w.srv.devLive(w.runIn(in)) || !w.srv.devLive(w.runIn(w.repo)) {
		t.Error("the main checkout's was stopped, or not the folder's own")
	}
}

// The list the window's rows are drawn from is InOut's own: dev add changes the
// one it read, which may be as they're being drawn.
func TestAListReadIsntTheOneKept(t *testing.T) {
	w := devWorldWith(t)
	w.addQuiet()
	list, err := w.srv.devServers(w.project)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	list[0].Name = "another"
	if got := w.srv.serverInfos(w.project); len(got) != 1 || got[0].Name != "web" {
		t.Errorf("shows %+v", got)
	}
}
