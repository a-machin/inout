package server

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/proc"
)

// leftByACommand is what a command run by a session leaves running, as a Claude
// runs one: in a terminal session of its own, whose first program then ends.
// noted runs while that one is still there.
func leftByACommand(t *testing.T, srv *Server, ts *Tabs, dir string, noted func()) (pid int, tab string) {
	t.Helper()
	script := `import os, time
if os.fork() == 0:
    os.setsid()
    if os.fork() == 0:
        open("left.tmp", "w").write(str(os.getpid())); os.rename("left.tmp", "left.pid")
        os.execvp("sleep", ["sleep", "60"])
    while not os.path.exists("go"): time.sleep(0.02)
    os._exit(0)
os.wait()
time.sleep(60)`
	made, err := ts.New("command", dir, "agent run", []string{"python3", "-c", script})
	must(t, err)
	pid = scriptPID(t, dir, "left")
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	noted()
	must(t, exec.Command("touch", dir+"/go").Run())
	eventually(t, 10*time.Second, "its shell to go", func() bool { return proc.Parent(pid) == 1 })
	return pid, made.Record.ID
}

// InOut saw the command's terminal session start under the tab, so what it left
// is the tab's once its shell has gone, and nobody has to say so.
func TestARunWhoseShellHasGoneIsStillItsSessions(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "agent")
	pid, tab := leftByACommand(t, srv, ts, dir, srv.noteRuns)
	must(t, srv.placeCaller(pid, tab, "forum-read"))
	if err := srv.placeCaller(pid, ids["agent"], "forum-read"); err == nil {
		t.Error("it's taken as another tab's")
	}
	srv.noteRuns() // the session is kept for as long as anything is in it
	must(t, srv.placeCaller(pid, tab, "forum-read"))
	must(t, syscall.Kill(pid, syscall.SIGKILL))
	eventually(t, 10*time.Second, "it to go", func() bool { return !proc.Alive(pid) })
	srv.noteRuns()
	srv.runs.mu.Lock()
	defer srv.runs.mu.Unlock()
	for first, was := range srv.runs.by {
		if was.tab == tab && startedAt(first) == 0 {
			t.Errorf("session %d is kept with nothing in it, and its number can be another's", first)
		}
	}
}

// One that InOut never saw start isn't placed by what it says of itself.
func TestARunNobodySawIsntPlaced(t *testing.T) {
	srv, ts, _, dir, _ := harnessServer(t, "agent")
	pid, tab := leftByACommand(t, srv, ts, dir, func() {})
	if srv.runsIn(pid, tab) {
		t.Error("it was placed with nothing to go by")
	}
	outside := aProgramApart(t)
	srv.noteRuns()
	if got := srv.tabOf(outside); got != "" {
		t.Errorf("a program outside every tab is in %q", got)
	}
}

// A later program with the number of a session that has gone isn't in its tab.
func TestARunIsKnownByWhenItStarted(t *testing.T) {
	srv, ts, _, dir, _ := harnessServer(t, "agent")
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	must(t, cmd.Start())
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	tab, err := ts.New("command", dir, "one", []string{"sleep", "60"})
	must(t, err)
	pid := cmd.Process.Pid
	srv.runs.note(pid, startedAt(pid)-int64(time.Minute), tab.Record.ID)
	if got := srv.tabOf(pid); got != "" {
		t.Errorf("it's in %q", got)
	}
}

// The question says what's wanted, what each answer does and which to pick, and
// leaves the programs' names to v.
func TestTheQuestionAboutAProgramCanBeAnswered(t *testing.T) {
	srv, _, ids, _, win := askServer(t)
	win.greetAsking()
	pid := aProgramApart(t)
	if srv.placeCaller(pid, ids["agent"], "forum-read") == nil {
		t.Fatal("taken")
	}
	q := answerApart(t, win, "n")
	if q.Name != "Let a program act as agent?" || q.Tab != ids["agent"] {
		t.Errorf("asked %q from %q", q.Name, q.Tab)
	}
	for _, want := range []string{"read this project's forum", "Yes:", "No:", "nothing is lost", "If you don't know"} {
		if !strings.Contains(q.Text, want) {
			t.Errorf("it doesn't say %q:\n%s", want, q.Text)
		}
	}
	if strings.Contains(q.Text, "sleep") || !strings.Contains(q.Whole, "sleep") || !strings.Contains(q.Whole, strconv.Itoa(pid)) {
		t.Errorf("the program is in the wrong place:\n%s\n---\n%s", q.Text, q.Whole)
	}
}

// A daemon that one session started runs programs for the others. One that says
// it's in another's tab isn't refused outright, the user is asked.
func TestADaemonsWorkForAnotherSessionIsAskedAbout(t *testing.T) {
	srv, ts, ids, _, win := askServer(t)
	win.greetAsking()
	dir := t.TempDir()
	pid, tab := leftByACommand(t, srv, ts, dir, srv.noteRuns)
	must(t, srv.placeCaller(pid, tab, "forum-read"))
	if err := srv.placeCaller(pid, ids["agent"], "forum-read"); err == nil || !strings.Contains(err.Error(), "has asked the user") {
		t.Fatalf("refused with %v", err)
	}
	time.Sleep(2 * apartEvery) // it isn't withdrawn as if the program had been placed
	if len(srv.asksByTab()[ids["agent"]]) == 0 {
		t.Fatal("the question went by itself")
	}
	answerApart(t, win, "y")
	// It keeps trying meanwhile, which once had the user asked again.
	eventually(t, busy, "the yes", func() bool { return srv.placeCaller(pid, ids["agent"], "forum-read") == nil })
	if n := questionsUp(srv); n != 0 {
		t.Errorf("%d questions are up after a yes", n)
	}
	must(t, srv.placeCaller(pid, tab, "forum-read")) // nor is its own session shut out
}

// Once its tab has closed, what a command left isn't taken for the user's.
func TestWhatAClosedTabsCommandLeftIsntTheUsers(t *testing.T) {
	srv, ts, _, dir, _ := harnessServer(t, "agent")
	pid, tab := leftByACommand(t, srv, ts, dir, srv.noteRuns)
	if srv.leftBy(pid) {
		t.Error("its tab is still open")
	}
	ts.CloseFor(tab, "")
	eventually(t, busy, "the tab to close", func() bool { return ts.Get(tab) == nil })
	if !srv.leftBy(pid) || srv.usersOwn(pid, "", nil) {
		t.Error("it's taken for the user's own")
	}
	if got := srv.whoAsks(pid); got != "a program left running by a tab that has closed" {
		t.Errorf("a question says it's from %q", got)
	}
}
