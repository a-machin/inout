package server

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
)

// press does op to server key as its row in window win does, answering what it's
// asked with choice. It gives the question, empty for none, and what the window
// is then told, "" once a no has been given.
func (w *devWorld) press(win *testClient, op, key, choice string) (asked, told string) {
	w.t.Helper()
	win.send(protocol.Message{Type: protocol.TypeDevServer, Op: op, Project: w.project, Name: key})
	for {
		m := win.next("an answer from the row", func(m protocol.Message) bool {
			return m.Type == protocol.TypeInfo || m.Type == protocol.TypeError || m.Type == protocol.TypeAsk && m.Open
		})
		if m.Type != protocol.TypeAsk {
			return asked, m.Text
		}
		asked = m.Name + "\n" + m.Text
		win.send(protocol.Message{Type: protocol.TypeAsk, ID: m.ID, Choice: choice})
		if choice != "y" {
			return asked, ""
		}
	}
}

func (w *devWorld) window() *testClient {
	w.t.Helper()
	rowAgain = 0 // devWorldWith puts it back
	win := pipeClient(w.t, w.srv)
	win.greetAsking()
	return win
}

func (w *devWorld) shared() devRun {
	r, _ := w.srv.dev.run(w.project, "web")
	return r
}

func TestStopFromTheRowAlwaysAsks(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	win, other := w.window(), w.window()
	asked, _ := w.press(win, "dev-stop", "web", "n")
	for _, want := range []string{"Stop ", "Using it now: Tag filter.", w.shared().Dir} {
		if !strings.Contains(asked, want) {
			t.Errorf("asks %q, without %q", asked, want)
		}
	}
	if !w.srv.devLive(w.shared()) {
		t.Fatal("a no stopped it")
	}
	if _, told := w.press(win, "dev-stop", "web", "y"); told != "web has stopped." || w.srv.devLive(w.shared()) {
		t.Errorf("after a yes: %q", told)
	}
	other.send(protocol.Message{Type: protocol.TypeDevServer, Op: "dev-list", Project: w.project, Name: "web"})
	other.next("its own answer first, and no question", func(m protocol.Message) bool {
		if m.Type == protocol.TypeAsk && m.Open {
			t.Error("a window it wasn't pressed in was asked too")
		}
		return m.Type == protocol.TypeError
	})
}

// A row that isn't running starts, and one nobody else uses starts again, with no
// question once the user has said yes to that command in that folder. Another
// folder or command is asked about.
func TestRestartFromTheRowAsksWhatAStartWould(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	win := w.window()
	if _, told := w.press(win, "dev-start", "web", "n"); !strings.Contains(told, "ask a session to start it") || w.serverTabs() != 0 {
		t.Fatalf("with no repo to run in, told %q", told)
	}
	if err := w.srv.work.SetRepo(w.project, w.repo); err != nil {
		t.Fatal(err)
	}
	if asked, _ := w.press(win, "dev-start", "web", "n"); asked != "" {
		t.Fatalf("asks about what was agreed to as it was added: %q", asked)
	}
	first := w.shared()
	if !w.srv.devLive(first) || !first.User {
		t.Fatalf("nothing was started: %+v", first)
	}
	if asked, told := w.press(win, "dev-restart", "web", "n"); asked != "" || !strings.HasPrefix(told, "web is ") || strings.Contains(told, "\n") {
		t.Errorf("again: asked %q, told %q", asked, told)
	}
	if now := w.shared(); now.Tab == first.Tab || !w.srv.devLive(now) {
		t.Error("it wasn't started again")
	}
	e := w.entry()
	e.Command = append(e.Command, "--more")
	if err := devservers.Write(devListFile(w.project), []devservers.Entry{e}); err != nil {
		t.Fatal(err)
	}
	was := w.shared()
	if asked, _ := w.press(win, "dev-restart", "web", "n"); !strings.Contains(asked, "--more") || w.shared().Tab != was.Tab {
		t.Errorf("a changed command: asks %q", asked)
	}
	w.press(win, "dev-stop", "web", "y")
	if asked, _ := w.press(win, "dev-start", "web", "n"); !strings.Contains(asked, "Start ") || !strings.Contains(asked, "--more") || w.serverTabs() != 0 {
		t.Errorf("a changed command, stopped: asks %q", asked)
	}
}

// It starts again where it ran, not where the project's main checkout is.
func TestRestartFromTheRowStaysInItsWorktree(t *testing.T) {
	w := devWorldWith(t)
	photos := w.addQuiet()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.must("dev-start", w.b, devArgs{Name: "web", Cwd: photos})
	main, own := w.runIn(sameplace.Real(w.repo)), w.runIn(photos)
	win := w.window()
	if asked, told := w.press(win, "dev-restart", own.key(), "y"); !strings.Contains(asked, "Photo upload") || !strings.HasPrefix(told, "web is ") {
		t.Errorf("asked %q, told %q", asked, told)
	}
	if now := w.runIn(photos); now.Tab == own.Tab || now.Root != photos || !w.srv.devLive(now) {
		t.Errorf("now %+v", now)
	}
	if _, told := w.press(win, "dev-stop", own.key(), "y"); !strings.HasPrefix(told, "web has stopped") {
		t.Errorf("told %q", told)
	}
	if now := w.runIn(sameplace.Real(w.repo)); now.Tab != main.Tab || !w.srv.devLive(now) {
		t.Error("the main checkout's was touched")
	}
}

// lose has InOut lose touch with the tab of the shared server.
func (w *devWorld) lose() devRun {
	w.t.Helper()
	w.isUp(w.a)
	r := w.shared()
	w.ts.holdAside(r.Tab, errors.New("a holder that stopped answering"))
	if !w.srv.devLive(r) || !w.ts.isHeldAside(r.Tab) {
		w.t.Fatal("it isn't held aside")
	}
	return r
}

func TestAServerOutOfReachCanBeStopped(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	r := w.lose()
	if _, q, err := w.do("dev-stop", w.a, askNo, devArgs{Name: "web"}); err == nil || q == nil || !strings.Contains(q.Body, "can't reach its tab") {
		t.Fatalf("a session stopped it unasked: %+v, %v", q, err)
	}
	if !lostRuns(r) {
		t.Fatal("a no ended it")
	}
	if _, told := w.press(w.window(), "dev-stop", "web", "y"); told != "web has stopped." {
		t.Errorf("told %q", told)
	}
	if lostRuns(r) || w.ts.isHeldAside(r.Tab) || w.srv.devLive(w.shared()) || devAnswers(w.port) {
		t.Error("it still runs")
	}
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
}

// Restart too, with a holder that's stuck and can't take its program's end.
func TestAServerWhoseHolderIsStuckCanBeRestarted(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	r := w.lose()
	holder := proc.Parent(r.PID)
	if !holds(holder, r.Tab) {
		t.Fatalf("process %d isn't its holder: %q", holder, proc.Args(holder))
	}
	syscall.Kill(holder, syscall.SIGSTOP)
	if _, told := w.press(w.window(), "dev-restart", "web", "y"); !strings.HasPrefix(told, "web is ") {
		t.Errorf("told %q", told)
	}
	if lostRuns(r) || holds(holder, r.Tab) || w.shared().Tab == r.Tab {
		t.Error("the old one is still there")
	}
	w.isUp(w.a)
}

// Whatever is wrong with what was noted, nothing is ended.
func TestOnlyItsOwnProgramIsEndedByProcessID(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	good := w.lose()
	if _, err := lostProgram(good); err != nil {
		t.Fatalf("its own: %v", err)
	}
	other := exec.Command("sleep", "60") // the user's, say
	other.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	other.Dir = good.Dir
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { other.Process.Kill(); other.Wait() }()
	win := w.window()
	for name, change := range map[string]func(*devRun){
		"none noted":       func(r *devRun) { r.PID, r.Began = 0, 0 },
		"no start noted":   func(r *devRun) { r.Began = 0 },
		"another by now":   func(r *devRun) { r.Began -= int64(time.Minute) },
		"another program":  func(r *devRun) { r.PID, r.Began = other.Process.Pid, startedAt(other.Process.Pid) },
		"InOut's own":      func(r *devRun) { r.PID, r.Began = os.Getpid(), startedAt(os.Getpid()) },
		"its holder":       func(r *devRun) { r.PID = proc.Parent(r.PID); r.Began = startedAt(r.PID) },
		"another's folder": func(r *devRun) { r.Dir = w.dir },
		"gone":             func(r *devRun) { r.PID = 999999 },
		"process 1":        func(r *devRun) { r.PID = 1 },
	} {
		w.srv.dev.change(func(d *devSaved) {
			r := good
			r.Users = slices.Clone(good.Users)
			change(&r)
			d.Runs[w.project]["web"] = &r
		})
		for _, op := range []string{"dev-stop", "dev-restart"} {
			if asked, told := w.press(win, op, "web", "y"); asked != "" || !strings.Contains(told, "nothing was stopped") {
				t.Errorf("%s, %s: asked %q, told %q", name, op, asked, told)
			}
		}
		if !lostRuns(good) || !proc.Alive(other.Process.Pid) {
			t.Fatalf("%s: something was ended", name)
		}
	}
	w.srv.dev.change(func(d *devSaved) { d.Runs[w.project]["web"] = &good })
	w.press(win, "dev-stop", "web", "y")
}

// A program the system can't say anything of isn't taken as ended: its server
// would show as stopped while it runs, and a second be started.
func TestAProgramThatCantBeLookedUpHasntEnded(t *testing.T) {
	dir := t.TempDir()
	told, ready := filepath.Join(dir, "told"), filepath.Join(dir, "ready") // there once the program was told to end, and could be
	was, wait := aliveNow, lostKillAfter
	t.Cleanup(func() { aliveNow, lostKillAfter = was, wait })
	var says atomic.Bool
	aliveNow = func(pid int) bool {
		_, err := os.Stat(told)
		return (says.Load() || err != nil) && was(pid)
	}
	lostKillAfter = 3 * time.Second // for a busy computer to run its trap in
	w := devWorldWith(t)
	e := devservers.Entry{Name: "web", Command: []string{"sh", "-c", `trap 'echo > "$0"' HUP; echo > "$1"; while :; do sleep 1; done`, told, ready}}
	w.must("dev-add", w.a, devArgs{Name: "web", Entry: &e})
	w.must("dev-start", w.a, devArgs{Name: "web"})
	eventually(t, busy, "its trap to be set", func() bool { _, err := os.Stat(ready); return err == nil })
	r := w.lose()
	defer func() {
		if proc.Alive(r.PID) { // only when this fails: nothing else ends it
			syscall.Kill(r.PID, syscall.SIGKILL)
		}
	}()
	_, _, err := w.do("dev-stop", w.a, askYes, devArgs{Name: "web"})
	if !proc.Alive(r.PID) {
		t.Fatal("the program ended, so this shows nothing")
	}
	if err == nil || !strings.Contains(err.Error(), "couldn't tell") {
		t.Errorf("said %v", err)
	}
	if !w.srv.devLive(w.shared()) || !w.ts.isHeldAside(r.Tab) {
		t.Error("it counts as stopped while its program runs")
	}
	// Asked again while the system still doesn't say.
	if _, _, err := w.do("dev-stop", w.a, askYes, devArgs{Name: "web"}); err == nil || !strings.Contains(err.Error(), "Try again in a moment") || strings.Contains(err.Error(), "restarts") {
		t.Errorf("asked again, said %v", err)
	}
	says.Store(true)
	if got := w.must("dev-stop", w.a, devArgs{Name: "web"}); got.State != devOff || proc.Alive(r.PID) {
		t.Errorf("once the system says: %+v", got)
	}
}

// A server out of reach is only stopped once its folder is known, so that's asked of
// the system and is the folder's whole name, however long.
func TestAProgramsFolderIsItsWholeName(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // with no lsof, as when it takes too long
	dir := filepath.Join(t.TempDir(), "two  spaces", strings.Repeat("a", 200), strings.Repeat("b", 200))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sleep", "60")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	if got := folderOf(cmd.Process.Pid); !sameDir(got, dir) {
		t.Errorf("it's in %q, not %q", got, dir)
	}
}

// A double click on start, or a key held down, starts it once.
func TestPressedTwiceARowStartsItsServerOnce(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	if err := w.srv.work.SetRepo(w.project, w.repo); err != nil {
		t.Fatal(err)
	}
	win := w.window()
	rowAgain = time.Minute
	for _, op := range []string{"dev-start", "dev-start", "dev-restart", "dev-restart"} {
		win.send(protocol.Message{Type: protocol.TypeDevServer, Op: op, Project: w.project, Name: "web"})
	}
	eventually(t, busy, "it to start", func() bool { return w.srv.devLive(w.shared()) })
	first := w.shared().Tab
	win.send(protocol.Message{Type: protocol.TypeDevServer, Op: "dev-restart", Project: w.project, Name: "web"})
	w.isUp(w.a)
	time.Sleep(300 * time.Millisecond)
	if w.shared().Tab != first || w.started() != 1 {
		t.Errorf("it was started %d times", w.started())
	}
	// The last press may still be reading rowAgain, which the test puts back.
	eventually(t, busy, "the row to be free", func() bool { _, on := w.srv.rowsBusy.Load(devKey(w.project, "web")); return !on })
}

// Its program can end while its tab is out of reach.
func TestAServerThatEndedOutOfReachCanBeStarted(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	r := w.lose()
	syscall.Kill(r.PID, syscall.SIGKILL)
	eventually(t, busy, "it to end", func() bool { return !lostRuns(r) })
	holder, runs, known := heldNow(r.Tab)
	if runs || !known {
		t.Fatalf("holder %d still runs something: %v, %v", holder, runs, known)
	}
	if got := w.must("dev-get", w.a, devArgs{Name: "web"}); got.State != devStopped || !strings.Contains(got.Text, "while InOut couldn't reach it") {
		t.Errorf("says %q", got.Text)
	}
	if w.ts.isHeldAside(r.Tab) {
		t.Error("its tab is still held aside")
	}
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
}

func TestTheRowStopsAServerWhoseListIsBroken(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	if err := os.WriteFile(devListFile(w.project), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	win := w.window()
	if _, told := w.press(win, "dev-restart", "web", "y"); !w.srv.devLive(w.shared()) || strings.HasPrefix(told, "web ") {
		t.Errorf("restart: told %q", told)
	}
	if _, told := w.press(win, "dev-stop", "web", "y"); told != "web has stopped." {
		t.Errorf("stop: told %q", told)
	}
}

// A yes is to the command as it was asked about, so one changed meanwhile isn't run.
func TestAListChangedDuringTheQuestionRunsNothing(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	was, win := w.shared(), w.window()
	win.send(protocol.Message{Type: protocol.TypeDevServer, Op: "dev-restart", Project: w.project, Name: "web"})
	q := win.next("the question", func(m protocol.Message) bool { return m.Type == protocol.TypeAsk && m.Open })
	e := w.entry()
	e.Command = append(e.Command, "--more")
	if err := devservers.Write(devListFile(w.project), []devservers.Entry{e}); err != nil {
		t.Fatal(err)
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	if m := win.next("a refusal", isType(protocol.TypeError)); !strings.Contains(m.Text, "changed while") || w.shared().Tab != was.Tab {
		t.Errorf("told %q", m.Text)
	}
}

// So too with a holder that's stuck, which goes with it.
func TestAStuckHolderWithNothingToHoldGoes(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	r := w.lose()
	holder, runs, _ := heldNow(r.Tab)
	if !runs || holder != proc.Parent(r.PID) {
		t.Fatalf("holder %d, running %v", holder, runs)
	}
	syscall.Kill(holder, syscall.SIGSTOP)
	syscall.Kill(r.PID, syscall.SIGKILL)
	eventually(t, busy, "it to end", func() bool { return !lostRuns(r) })
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	eventually(t, busy, "the holder to go", func() bool { return !holds(holder, r.Tab) })
}

// A press that does nothing as another window is being asked says so.
func TestARowInUseInAnotherWindowSaysSo(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	win, other := w.window(), w.window()
	win.send(protocol.Message{Type: protocol.TypeDevServer, Op: "dev-stop", Project: w.project, Name: "web"})
	q := win.next("the question", func(m protocol.Message) bool { return m.Type == protocol.TypeAsk && m.Open })
	if asked, told := w.press(other, "dev-stop", "web", "y"); asked != "" || !strings.Contains(told, "open in a window") {
		t.Errorf("asked %q, told %q", asked, told)
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "n"})
	eventually(t, busy, "the row to be free", func() bool { _, on := w.srv.rowsBusy.Load(devKey(w.project, "web")); return !on })
	if _, told := w.press(other, "dev-stop", "web", "y"); told != "web has stopped." {
		t.Errorf("after a no: %q", told)
	}
}
