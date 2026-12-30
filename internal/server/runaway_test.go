package server

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// someTabs is two tabs: tab a is a holder (10) with a Claude (11), which has a tool
// server (12) and a command (20, a group of its own); tab b is a shell (30).
func someTabs() []machine.Process {
	return []machine.Process{
		{PID: 1}, {PID: 10, Parent: 1, Group: 10}, {PID: 11, Parent: 10, Group: 11}, {PID: 12, Parent: 11, Group: 11},
		{PID: 20, Parent: 11, Group: 20}, {PID: 21, Parent: 20, Group: 20},
		{PID: 30, Parent: 1, Group: 30}, {PID: 31, Parent: 30, Group: 31},
		{PID: 90, Parent: 1, Group: 90},
	}
}

func pids(list []machine.Process) (out []int) {
	for _, p := range list {
		out = append(out, p.PID)
	}
	slices.Sort(out)
	return out
}

func noSession(int) int { return 0 }

// A command whose first program ends at once leaves programs with nothing to
// say whose they are, so they're put down to no tab, now or at the next look.
func TestACrowdNobodyOwnsIsInNoTab(t *testing.T) {
	list := append(someTabs(), many(1000, 300, 1, 999)...)
	in, groups, crowds := programsIn(list, map[int]string{10: "a"}, nil, nil, noSession)
	if len(in["a"]) != 5 || groups[999] != "" || !slices.Equal(crowds, []crowd{{1000, 300, 999}}) {
		t.Errorf("a has %d, crowds %v", len(in["a"]), crowds)
	}
	// A build in another app's window comes under that app.
	if _, _, crowds = programsIn(append(someTabs(), many(1000, 300, 90, 999)...), map[int]string{10: "a"}, nil, nil, noSession); crowds != nil {
		t.Errorf("another app's build is a crowd: %v", crowds)
	}
}

func TestTheAgentNearestAFolder(t *testing.T) {
	root, err := holder.RealPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(root, "till")
	os.Mkdir(in, 0o700)
	tab := func(id, dir string, state claude.State) *Tab {
		return &Tab{Record: store.TabRecord{ID: id, Kind: "claude", Cwd: dir, Claude: &claude.Session{PID: 1, State: state}}}
	}
	top, a, b := tab("top", root, claude.Working), tab("a", in, claude.Done), tab("b", in, claude.Working)
	shell := &Tab{Record: store.TabRecord{ID: "sh", Kind: "shell", Cwd: in}}
	for _, c := range []struct {
		list []*Tab
		dir  string
		want []string
	}{
		{[]*Tab{top, a, shell}, in, []string{"a"}},
		{[]*Tab{top, a, b}, in, []string{"b", "a"}}, // working first, but a's may be in the background
		{[]*Tab{top, a}, root + "/tills", []string{"top"}},
		{[]*Tab{a, b}, "/", nil},
	} {
		if got := agentsNear(c.dir, c.list); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.dir, got, c.want)
		}
	}
}

// The words a Claude ran are the ones its hook has, so the two can be matched.
func TestACommandIsMatchedAsItWasGiven(t *testing.T) {
	wrap := "source /made/up/.claude/shell-snapshots/snapshot-zsh-abc.sh 2>/dev/null || true && { \\builtin unalias -- 'which'; } && eval "
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"/bin/zsh", "-c", wrap + "'sh /made/up/loop.sh 560' && pwd -P >| /tmp/claude-1-cwd"}, "sh /made/up/loop.sh 560"},
		{[]string{"/bin/zsh", "-c", wrap + `'echo '"'"'a b'"'"' && ./loop' \< /dev/null && pwd -P >| /tmp/claude-1-cwd`}, "echo 'a b' && ./loop"},
		{[]string{"/bin/sh", "/made/up/loop.sh"}, ""},
		{nil, ""},
	} {
		if got, _ := claudesCommand(c.args); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

// An agent's launcher, as npm makes, isn't the agent.
func TestTheAgentBehindItsLauncher(t *testing.T) {
	has := []machine.Process{{PID: 10, Parent: 1, Group: 10}, {PID: 11, Parent: 10, Group: 11}, {PID: 12, Parent: 11, Group: 11}, {PID: 20, Parent: 12, Group: 20}}
	if got := behindLauncher(has, 11); got != 12 {
		t.Errorf("the agent is %d, want 12", got)
	}
	if got := behindLauncher(has[:2], 11); got != 11 {
		t.Errorf("the agent is %d, want 11", got)
	}
}

func TestProgramsAreCountedForTheTabTheyRunIn(t *testing.T) {
	tops := map[int]string{10: "a", 30: "b"}
	in, groups, _ := programsIn(someTabs(), tops, tops, nil, noSession)
	if got := pids(in["a"]); !slices.Equal(got, []int{10, 11, 12, 20, 21}) {
		t.Errorf("a has %v", got)
	}
	if got := pids(in["b"]); !slices.Equal(got, []int{30, 31}) {
		t.Errorf("b has %v", got)
	}
	// 20 ends and leaves 21, which starts 22: known by the group they had.
	left := append(slices.DeleteFunc(someTabs(), func(p machine.Process) bool { return p.PID == 20 || p.PID == 21 }),
		machine.Process{PID: 21, Parent: 1, Group: 20}, machine.Process{PID: 22, Parent: 21, Group: 22})
	in, groups, _ = programsIn(left, tops, tops, groups, noSession)
	if got := pids(in["a"]); !slices.Equal(got, []int{10, 11, 12, 21, 22}) {
		t.Errorf("a has %v once its command has gone", got)
	}
	if groups[90] != "" || groups[20] != "a" {
		t.Errorf("groups %v", groups)
	}
	// Never seen before, but in the terminal session of the tab's program.
	in, _, _ = programsIn(append(someTabs(), machine.Process{PID: 40, Parent: 1, Group: 40}), tops, tops, nil,
		func(pid int) int { return map[int]int{40: 30}[pid] })
	if got := pids(in["b"]); !slices.Equal(got, []int{30, 31, 40}) {
		t.Errorf("b has %v", got)
	}
}

// many is n programs under parent, in group, from pid first.
func many(first, n, parent, group int) (out []machine.Process) {
	for i := range n {
		out = append(out, machine.Process{PID: first + i, Parent: parent, Group: group})
	}
	return out
}

func TestOnlyWhatTheCommandStartedIsToStop(t *testing.T) {
	a := someTabs()[1:6]
	a = append(a, many(1000, 300, 21, 20)...)
	a = append(a, many(2000, 200, 1, 20)...)                       // whose parents have gone
	a = append(a, machine.Process{PID: 13, Parent: 11, Group: 13}) // another command
	a = append(a, machine.Process{PID: 14, Parent: 1, Group: 11})  // a tool server's
	got, root := commandPrograms(a, 11, command{})
	ids := pids(got)
	if root != (command{pid: 20, group: 20}) || len(ids) != 502 || slices.ContainsFunc(ids, func(p int) bool { return p < 20 }) {
		t.Errorf("%d to stop from %v, first %v", len(ids), root, ids[:min(8, len(ids))])
	}
	// The same command again, though another has more by now.
	if _, root := commandPrograms(append(a, many(5000, 900, 13, 13)...), 11, root); root != (command{pid: 20, group: 20}) {
		t.Errorf("went on to another command, %v", root)
	}
	// One whose first program has gone is known by its group.
	gone := slices.DeleteFunc(slices.Clone(a), func(p machine.Process) bool { return p.PID == 20 || p.PID == 21 || p.Parent == 21 })
	if got, root := commandPrograms(gone, 11, command{}); root != (command{group: 20}) || len(got) != 200 {
		t.Errorf("%d to stop from %v", len(got), root)
	}
	// It went between two looks: what it left is still that command's.
	if got, _ := commandPrograms(gone, 11, command{pid: 20, group: 20}); len(got) != 200 {
		t.Errorf("%d to stop once its first program has gone", len(got))
	}
	// Most of them are from no one command, so a build beside them isn't it.
	apart := slices.Clone(a)
	for i := range 700 {
		apart = append(apart, machine.Process{PID: 7000 + i, Parent: 1, Group: 7000 + i})
	}
	if got, _ := commandPrograms(apart, 11, command{}); got != nil {
		t.Errorf("would stop %d of a command that isn't most of it", len(got))
	}
	// The agent isn't one of them, as when it runs in tmux.
	if got, _ := commandPrograms(a, 99, command{}); got != nil {
		t.Errorf("would stop %d without the agent there", len(got))
	}
	// Nothing much from any one command: stopping one would only be a guess.
	if got, _ := commandPrograms(someTabs()[1:6], 11, command{}); got != nil {
		t.Errorf("would stop %v", pids(got))
	}
}

func TestTheNumberThatIsTooMany(t *testing.T) {
	for limit, want := range map[int]int{6000: 500, 2666: 500, 1333: 333, 709: 200, 0: 500} {
		if got := tooMany(limit); got != want {
			t.Errorf("with %d allowed it's %d, want %d", limit, got, want)
		}
	}
}

// programsTest is a server whose list of programs is the test's own, with a session
// in a project that has a main agent.
type programsTest struct {
	srv   *Server
	id    string
	pid   int
	list  []machine.Process
	lists int
	n     *notified
	said  []string
}

func watchPrograms(t *testing.T) *programsTest {
	t.Helper()
	srv, ts, dir := forumServer(t)
	sessionTab(t, ts, dir, "main", claude.Done)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	w := &programsTest{srv: srv, id: id, pid: ts.Get(id).Term.ProgramPID(), n: &notified{}}
	srv.notify = w.n.notify
	srv.programs.limit = 6000
	srv.programs.count = func() (int, error) { return len(w.list), nil }
	srv.programs.all = func() ([]machine.Process, error) { w.lists++; return w.list, nil }
	return w
}

// has gives the session n programs besides its own, and takes the looks.
func (w *programsTest) has(n, looks int) {
	top := proc.Parent(w.pid)
	w.list = append([]machine.Process{{PID: 1}, {PID: top, Parent: 1, Group: top}, {PID: w.pid, Parent: top, Group: w.pid}}, many(3000000, n, w.pid, 3000000)...)
	for range looks {
		w.srv.lookAtPrograms()
	}
}

// shown is the count the window has for the session, 0 for none.
func (w *programsTest) shown() int {
	for _, tab := range w.srv.tabsMessage(w.srv.tabs.List()).Tabs {
		if tab.ID == w.id {
			if tab.Runaway != nil {
				return tab.Runaway.Programs
			}
		}
	}
	return 0
}

// told is how many times the desktop has been told.
func (w *programsTest) told() (n int) {
	w.said = append(w.said, w.n.take()...)
	for _, x := range w.said {
		if strings.Contains(x, "1B1") && strings.Contains(x, "programs running") {
			n++
		}
	}
	return n
}

func TestATabStartingTooManyProgramsIsSaidOnce(t *testing.T) {
	w := watchPrograms(t)
	w.has(177, 3) // make -j64, the most of what was measured
	w.has(600, 1) // one look can be a moment
	if w.shown() != 0 || w.told() != 0 {
		t.Fatalf("warned too soon: %d, %q", w.shown(), w.said)
	}
	w.has(700, 5)
	if w.shown() < 700 || w.told() != 1 {
		t.Fatalf("shows %d, told %d times: %q", w.shown(), w.told(), w.said)
	}
	w.has(400, 1) // coming down, but not over
	if w.shown() == 0 {
		t.Error("the line went at 400")
	}
	w.has(3, 1)
	if w.shown() != 0 {
		t.Errorf("still shows %d once they've gone", w.shown())
	}
	w.has(1500, 1) // this fast there's no time for a second look
	if w.shown() < 1500 || w.told() != 1 {
		t.Errorf("shows %d, told %d times: again so soon is only the line", w.shown(), w.told())
	}
	w.has(3, 1)
	w.srv.programs.told[w.id] = time.Now().Add(-sayAgain)
	if w.has(1500, 1); w.told() != 2 {
		t.Errorf("told %d times, the second much later", w.told())
	}
}

// The whole list is only asked for when the count has moved, or now and then.
func TestAQuietMacIsOnlyCounted(t *testing.T) {
	w := watchPrograms(t)
	w.has(20, 30)
	if w.lists > 2 {
		t.Errorf("listed every program %d times in a quiet minute", w.lists)
	}
	was := w.lists
	w.has(20+moreToLook, 1)
	if w.lists != was+1 {
		t.Error("didn't look though there are many more")
	}
}

// One that was near the number at the last look, and has only a few more since.
func TestOneThatCreepsOverTheNumberIsSeenAtOnce(t *testing.T) {
	w := watchPrograms(t)
	w.has(mostUsual-40, 2)
	w.has(mostUsual+40, 2)
	if w.shown() < mostUsual {
		t.Errorf("the window has %d", w.shown())
	}
}

func TestTheMainAgentIsToldOfARunawayOnce(t *testing.T) {
	for _, low := range []bool{false, true} {
		w := watchPrograms(t)
		if low {
			w.srv.spend.Set(spend.Low)
		}
		w.has(700, 6)
		pf, err := w.srv.forumFor(forumProject)
		if err != nil {
			t.Fatal(err)
		}
		posts, err := pf.forum.Read("", "")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range posts {
			if strings.Contains(x.Text, "programs running") && slices.Contains(x.Affects, "main") {
				n++
			}
		}
		if want := map[bool]int{false: 1, true: 0}[low]; n != want {
			t.Errorf("low %v: told %d times, want %d: %+v", low, n, want, posts)
		}
		if w.shown() == 0 || w.told() != 1 {
			t.Error("the user isn't told")
		}
	}
}

// With hardly any room left the program that shows a notification may not
// start, so a window's terminal is asked to.
func TestNearTheLimitATerminalShowsTheNotification(t *testing.T) {
	w := watchPrograms(t)
	c := pipeClient(t, w.srv)
	c.hello()
	w.srv.programs.limit = 760
	w.has(720, 1)
	m := c.next("the notification", isType(protocol.TypeDesktop))
	if !strings.Contains(m.Text, "1B1 has 722 programs running") || w.told() != 0 {
		t.Errorf("%q, and %q", m.Text, w.said)
	}
}

// Real programs: a command that goes on starting them, under a program that
// stays. The loop ends by itself at 120.
func TestStoppingWhatACommandStarted(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "command.sh")
	os.WriteFile(script, []byte("i=0\nwhile [ $i -lt 120 ]; do sleep 60 & i=$((i+1)); done\nwait\n"), 0o700)
	keeper := exec.Command("/bin/sh", "-c", fmt.Sprintf("sleep 61 & /bin/sh %s & echo $! > %s/pid; wait; sleep 60", script, dir))
	if err := keeper.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { keeper.Wait(); close(done) }()
	t.Cleanup(func() { keeper.Process.Kill(); <-done })
	under := func() []machine.Process {
		list, err := machine.Processes()
		if err != nil {
			t.Fatal(err)
		}
		in, _, _ := programsIn(list, map[int]string{keeper.Process.Pid: "x"}, nil, nil, noSession)
		return in["x"]
	}
	eventually(t, 20*time.Second, "sixty programs", func() bool { return len(under()) > 60 })
	first := 0
	eventually(t, 5*time.Second, "the command's pid", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "pid"))
		first, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return first > 0
	})
	// They all share the test's group here, so only what's under it counts.
	var root command
	n := stopPrograms(func() []machine.Process {
		var set []machine.Process
		set, root = commandPrograms(under(), keeper.Process.Pid, root)
		return set
	})
	if root.pid != first || n < 60 {
		t.Errorf("stopped %d from %d, want those of %d", n, root.pid, first)
	}
	eventually(t, 5*time.Second, "them to end", func() bool { return !proc.Alive(first) && len(under()) <= 3 })
	if !proc.Alive(keeper.Process.Pid) {
		t.Error("the program above it was stopped too")
	}
}

// The yes is for the command the question named, and nothing else is stopped
// for it: not another one there by now, nor with no warning up.
func TestOnlyTheCommandAskedAboutIsStopped(t *testing.T) {
	w := watchPrograms(t)
	w.has(100, 2)
	if _, err := w.srv.stopRunaway(w.id, "1.2.3.4"); err == nil {
		t.Error("stopped programs of a session with no warning")
	}
	started := func(root, n int) {
		w.has(0, 0)
		w.list = append(w.list, machine.Process{PID: root, Parent: w.pid, Group: root, Began: int64(root)})
		w.list = append(w.list, many(root+1, n, root, root)...)
	}
	started(3000000, 700)
	w.srv.lookAtPrograms()
	w.srv.lookAtPrograms()
	first := w.srv.programs.of(w.id)
	if first == nil || first.Stop == "" {
		t.Fatalf("no command to stop: %+v", first)
	}
	started(4000000, 900) // it ended, and another took its place before the yes
	if n, err := w.srv.stopRunaway(w.id, first.Stop); err == nil {
		t.Errorf("stopped %d of another command", n)
	}
	w.srv.lookAtPrograms()
	if now := w.srv.programs.of(w.id); now == nil || now.Stop == first.Stop {
		t.Errorf("the warning is still of the first: %+v", now)
	}
	if n, err := w.srv.stopRunaway(w.id, first.Stop); err == nil {
		t.Errorf("stopped %d for an answer about the first", n)
	}
}

// Programs that could be from either of two sessions are said to be, to the
// user and the main agent, and can't be stopped.
func TestACrowdThatCouldBeEitherIsWarnedOf(t *testing.T) {
	w := watchPrograms(t)
	c := exec.Command("/bin/sleep", "60") // stands for the first of the crowd: a real folder, and no terminal
	c.Dir = w.srv.tabs.Get(w.id).Record.Cwd
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	w.has(3, 1)
	w.list = append(w.list, machine.Process{PID: c.Process.Pid, Parent: 1, Group: 5000000})
	w.list = append(w.list, many(5000000, 700, 1, 5000000)...)
	for range 4 {
		w.srv.lookAtPrograms()
	}
	up := w.srv.programs.of(w.id)
	if up == nil || up.Folder == "" || up.Programs != 701 || up.Stop != "" {
		t.Fatalf("the warning is %+v", up)
	}
	said := strings.Join(w.n.take(), "\n")
	if strings.Count(said, "701 programs running") != 1 || !strings.Contains(said, " 1B1 or ") || !strings.Contains(said, " main:") || !strings.Contains(said, up.Folder) {
		t.Errorf("it says %q", said)
	}
	if n, err := w.srv.stopRunaway(w.id, ""); err == nil {
		t.Errorf("stopped %d of them", n)
	}
}

// Closing waits for a stop that has begun, or what it holds would stay so.
func TestClosingWaitsForAStop(t *testing.T) {
	stopped := make(chan bool)
	t.Cleanup(func() { // after the server's own, which closes it
		select {
		case <-stopped:
		default:
			t.Error("the server closed before the stop was over")
		}
	})
	w := watchPrograms(t)
	w.has(0, 0)
	w.list = append(w.list, machine.Process{PID: 3000000, Parent: w.pid, Group: 3000000, Began: 5})
	w.list = append(w.list, many(3000001, 700, 3000000, 3000000)...)
	w.srv.lookAtPrograms()
	w.srv.lookAtPrograms()
	up := w.srv.programs.of(w.id)
	if up == nil || up.Stop == "" {
		t.Fatalf("no command to stop: %+v", up)
	}
	list, asked, once := w.list, make(chan bool), sync.Once{}
	w.srv.programs.all = func() ([]machine.Process, error) {
		once.Do(func() { close(asked); time.Sleep(500 * time.Millisecond) })
		return list, nil
	}
	go func() {
		w.srv.stopRunaway(w.id, up.Stop)
		close(stopped)
	}()
	<-asked
}

// A Claude's tab with no Claude to be found but a shell: what the shell runs
// may be the Claude, so nothing there can be stopped from here.
func TestAClaudeThatCantBeFoundIsNotTheCommand(t *testing.T) {
	w := watchPrograms(t)
	w.srv.tabs.update(w.id, func(r *store.TabRecord) bool {
		r.Claude.PID = 0
		return true
	})
	w.has(0, 0)
	w.list[2].Name = "zsh"
	w.list = append(w.list, machine.Process{PID: 3000000, Parent: w.pid, Group: 3000000, Began: 5, Name: "claude"})
	w.list = append(w.list, many(3000001, 700, 3000000, 3000000)...)
	w.srv.lookAtPrograms()
	w.srv.lookAtPrograms()
	if up := w.srv.programs.of(w.id); up == nil || up.Programs < 700 || up.Stop != "" {
		t.Errorf("the warning is %+v", up)
	}
}

// stopped has the session's command stopped by the user, as far as what's
// kept to tell its Claude goes.
func (w *programsTest) stopped() {
	r := w.srv.tabs.Get(w.id).Record
	w.srv.keepStopped(r, warning{n: 565, name: "sh loop.sh", key: claude.CommandKey("sh /made/up/loop.sh"), agent: r.Claude.PID})
}

const stoppedWords = `The user stopped "sh loop.sh" in InOut, as it was starting programs without end (565 were running). Don't run it again as it is.`

// The Claude whose command was stopped is told with the command's own result,
// once it's known to have got it, on low as well.
func TestTheClaudeIsToldItsCommandWasStopped(t *testing.T) {
	for _, low := range []bool{false, true} {
		w := watchPrograms(t)
		if low {
			w.srv.spend.Set(spend.Low)
		}
		fire := func(e claude.Event) hookAnswer { return lostHook(t, w.srv, w.srv.tabs, w.id, "1B1", e) }
		failed := claude.Event{Name: "PostToolUseFailure", ToolName: "Bash", Failed: claude.CommandKey("sh /made/up/loop.sh")}
		if a := fire(failed); a.Context != "" || a.Stopped {
			t.Fatalf("told of nothing: %+v", a)
		}
		w.stopped()
		// Another tool that ends just before the command's own hook.
		if a := fire(claude.Event{Name: "PostToolUse", ToolName: "Read"}); a.Stopped {
			t.Error("told with another tool's result")
		}
		if a := fire(claude.Event{Name: "PostToolUseFailure", ToolName: "Bash", Failed: claude.CommandKey("make"), AgentID: "b1"}); a.Stopped {
			t.Error("a subagent whose own command failed was told")
		}
		if a := fire(failed); a.Context != stoppedWords || !a.Stopped {
			t.Errorf("low %v: told %+v", low, a)
		}
		if a := fire(failed); !a.Stopped {
			t.Error("not told again though the hook never said it had got through")
		}
		w.srv.call(protocol.Message{Type: protocol.TypeCall, Op: "stopped-given", Caller: w.id})
		if a := fire(failed); a.Stopped {
			t.Error("told twice")
		}
	}
}

// A subagent's own command is for the subagent.
func TestASubagentIsToldItsCommandWasStopped(t *testing.T) {
	w := watchPrograms(t)
	w.stopped()
	if a := lostHook(t, w.srv, w.srv.tabs, w.id, "1B1", claude.Event{Name: "PostToolUseFailure", ToolName: "Bash", Failed: claude.CommandKey("sh /made/up/loop.sh"), AgentID: "a1"}); a.Context != stoppedWords {
		t.Errorf("told %+v", a)
	}
}

// With no hook of the command's own, it goes with whatever the Claude is next
// sent, and never starts or prolongs a turn.
func TestAClaudeWithNoResultIsToldNext(t *testing.T) {
	w := watchPrograms(t)
	w.stopped()
	fire := func(e claude.Event) hookAnswer { return lostHook(t, w.srv, w.srv.tabs, w.id, "1B1", e) }
	if a := fire(claude.Event{Name: "Stop"}); a.Block != "" || a.Stopped {
		t.Errorf("kept going: %+v", a)
	}
	if a := fire(claude.Event{Name: "UserPromptSubmit", Prompt: "hello"}); !strings.Contains(a.Context, stoppedWords) {
		t.Errorf("told %+v", a)
	}
	w.srv.programs.mu.Lock()
	x := w.srv.programs.tell[w.id]
	x.at = x.at.Add(-time.Minute)
	w.srv.programs.tell[w.id] = x
	w.srv.programs.mu.Unlock()
	if a := fire(claude.Event{Name: "PostToolUse", ToolName: "Read", AgentID: "a1"}); a.Stopped {
		t.Error("a subagent that had nothing to do with it was told")
	}
	if a := fire(claude.Event{Name: "PostToolUse", ToolName: "Read"}); !strings.Contains(a.Context, stoppedWords) {
		t.Errorf("told %+v", a)
	}
	// Another conversation knows nothing of the command.
	if a := lostHook(t, w.srv, w.srv.tabs, w.id, "another", claude.Event{Name: "UserPromptSubmit", Prompt: "hello"}); a.Stopped {
		t.Error("another conversation was told")
	}
}

// A hook of an InOut from before this never says it has told it.
func TestItsToldOfAStopThreeTimesAtMost(t *testing.T) {
	w := watchPrograms(t)
	w.stopped()
	n := 0
	for range 6 {
		if lostHook(t, w.srv, w.srv.tabs, w.id, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "hello"}).Stopped {
			n++
		}
	}
	if n != 3 {
		t.Errorf("told %d times", n)
	}
}

// A command that ended by itself as the user said yes wasn't stopped.
func TestNobodyIsToldOfAStopThatFoundNothing(t *testing.T) {
	w := watchPrograms(t)
	w.has(0, 0)
	w.list = append(w.list, machine.Process{PID: 3000000, Parent: w.pid, Group: 3000000, Began: 5})
	w.list = append(w.list, many(3000001, 700, 3000000, 3000000)...)
	w.srv.lookAtPrograms()
	w.srv.lookAtPrograms()
	up := w.srv.programs.of(w.id)
	if up == nil || up.Stop == "" {
		t.Fatalf("no command to stop: %+v", up)
	}
	w.has(0, 0)
	kept := 0
	w.srv.programs.all = func() ([]machine.Process, error) {
		w.srv.programs.mu.Lock()
		defer w.srv.programs.mu.Unlock()
		kept += len(w.srv.programs.tell)
		return w.list, nil
	}
	if _, err := w.srv.stopRunaway(w.id, up.Stop); err == nil || kept > 0 {
		t.Errorf("%v, and its Claude could have been told at %d looks", err, kept)
	}
}

// Programs in a folder no agent works in are warned of all the same, by the
// folder and the program's name. They're in no tab, and can't be stopped.
func TestACrowdWhereNoAgentWorksIsWarnedOf(t *testing.T) {
	w := watchPrograms(t)
	c := exec.Command("/bin/sleep", "60")
	c.Dir = t.TempDir()
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	w.has(3, 1)
	quiet := w.list
	w.list = append(slices.Clone(quiet), machine.Process{PID: c.Process.Pid, Parent: 1, Group: 5000000})
	w.list = append(w.list, many(5000000, 700, 1, 5000000)...)
	for range 4 {
		w.srv.lookAtPrograms()
	}
	stray := w.srv.tabsMessage(w.srv.tabs.List()).Stray
	if stray == nil || stray.Programs != 701 || stray.Command != "sleep" || stray.Folder == "" || stray.Stop != "" {
		t.Fatalf("the warning is %+v", stray)
	}
	if w.shown() != 0 {
		t.Error("it's put down to a session")
	}
	said := strings.Join(w.n.take(), "\n")
	if strings.Count(said, "701 programs running") != 1 || !strings.Contains(said, "started by sleep") || strings.Contains(said, "1B1") {
		t.Errorf("it says %q", said)
	}
	w.list = quiet
	w.srv.lookAtPrograms()
	if stray = w.srv.tabsMessage(w.srv.tabs.List()).Stray; stray != nil {
		t.Errorf("still warned of: %+v", stray)
	}
}

func TestAProgramsNameHoldsNoSecret(t *testing.T) {
	evals := func(command string) []string {
		return []string{"/bin/zsh", "-c", "source /made/up/shell-snapshots/a.sh && eval '" + strings.ReplaceAll(command, "'", `'"'"'`) + "' && pwd -P"}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"/bin/sh", "/made/up/loop.sh", "--key", "made-up"}, "sh loop.sh"},
		{[]string{"/usr/bin/curl", "https://made.up/?key=1"}, "curl"},
		{[]string{"python3", "-c", "made up"}, "python3"},
		{[]string{"/opt/Python.app/Contents/MacOS/Python", "/made/up/loop.py"}, "Python loop.py"},
		{[]string{"mysql", "-pmade-up"}, "mysql"},
		{evals("sh /made/up/loop.sh 560"), "sh loop.sh"},
		{evals("KEY=made-up OTHER=x/y ./loop.sh &"), "loop.sh"},
		{evals(`KEY="made up" ./loop.sh &`), ""},
		{evals("env KEY=made-up ./loop.sh"), "env"},
		{evals("export KEY=made-up; ./loop.sh"), ""},
		{evals("export KEY='made up; more'; ./loop.sh"), ""},
		{evals("cd /made/up && sh loop.sh"), "sh loop.sh"},
		{evals("(KEY=made-up ./a; ./b) &"), ""},
		{evals("KEY+=made-up ./a"), ""},
		{evals("a[0]=made-up ./a"), ""},
		{evals("/made/setup.sh\nKEY=made/up ./x"), ""},
		{evals("bash <<<made-up"), "bash"},
		{evals("curl -H 'Authorization: made-up' https://made.up"), "curl"},
		{evals("sh -c 'KEY=made-up ./x'"), "sh"},
		{evals("cat <<EOF\nmade-up\nEOF"), ""},
		{evals("(KEY=ma/deup ./a; ./b) &"), ""},
		{evals("KEY+=ma/deup ./a"), ""},
		{evals("a[0]=ma/deup ./a"), ""},
		{evals("bash <<<ma/deup"), "bash"},
		{evals("source /dev/stdin <<EOF\nmadeup\nEOF"), ""},
		{evals("source env.sh >/dev/null 2>&1; ./loop.sh"), ""},
		{evals("mkdir -p x && ./loop.sh"), ""},
		{evals("sh loop.sh > out.log 2>&1 &"), "sh loop.sh"},
		{evals("python loop.py --token made-up"), "python loop.py"},
		{evals("https://made.up/?key=made-up"), ""},
		{nil, ""},
	} {
		if got := programName(c.args); got != c.want {
			t.Errorf("%q: %q, want %q", c.args, got, c.want)
		}
	}
	if !ofAnApp([]string{"/Applications/Made Up.app/Contents/MacOS/Made Up"}) || ofAnApp([]string{"/bin/sh", "x.app/Contents/y"}) ||
		ofAnApp([]string{"/opt/Python.app/Contents/MacOS/Python", "loop.py"}) {
		t.Error("which are an app's own is wrong")
	}
}
