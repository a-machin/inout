package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/toolrelay"
)

// sharedBy has the shared tools program be started by a shell script, whose last line
// becomes the real one where it says $real. Each run adds its pid to a file, and
// runs gives them.
func sharedBy(t *testing.T, script string) (runs func() []int) {
	t.Helper()
	was, file := sharedCommand, filepath.Join(t.TempDir(), "runs")
	real, err := was()
	must(t, err)
	sharedCommand = func() ([]string, error) {
		return []string{"/bin/sh", "-c", "echo $$ >> '" + file + "'; real='" + real[0] + "'; " + script}, nil
	}
	t.Cleanup(func() { sharedCommand = was })
	return func() (pids []int) {
		b, _ := os.ReadFile(file)
		for _, f := range strings.Fields(string(b)) {
			pid, _ := strconv.Atoi(f)
			pids = append(pids, pid)
		}
		return pids
	}
}

// shareTools has tools shared, as they are unless the user turns that off.
func shareTools(ts *Tabs) {
	set := ts.cfg()
	set.ShareTools = true
	ts.setSettings(set)
}

const becomes = `exec "$real" shared-tools`

// logged is the log while the test runs.
type logged struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logged) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logged) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func keepLog(t *testing.T) *logged {
	l := new(logged)
	log.SetOutput(l)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return l
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// Many sessions that start at once share one program. It's started for the first of
// them and not before, and goes with InOut.
func TestOneProgramForEverySession(t *testing.T) {
	runs := sharedBy(t, becomes)
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	if n := len(runs()); n != 0 {
		t.Fatalf("%d started with no session", n)
	}
	var wg sync.WaitGroup
	for range 12 {
		nc := dial()
		wg.Go(func() {
			if no := askShared(nc, ids["agent"]); no != "" {
				t.Errorf("refused: %s", no)
			}
		})
	}
	wg.Wait()
	pids := runs()
	if len(pids) != 1 || !alive(pids[0]) {
		t.Fatalf("started %v", pids)
	}
	if at := proc.Parent(pids[0]); at != os.Getpid() {
		t.Errorf("it's under %d", at)
	}
	srv.stopTools()
	if alive(pids[0]) {
		t.Error("it's still running")
	}
	if no := askShared(dial(), ids["agent"]); no == "" || len(runs()) != 1 {
		t.Errorf("a session that came as InOut stopped was told %q, and %d were started", no, len(runs()))
	}
}

// macOS can hold a new program for seconds before any of it runs. Sessions wait for
// it, and there's never a second.
func TestASharedProgramThatIsHeld(t *testing.T) {
	runs := sharedBy(t, "sleep 4; "+becomes)
	_, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	var wg sync.WaitGroup
	for range 5 {
		nc := dial()
		wg.Go(func() {
			if no := askShared(nc, ids["agent"]); no != "" {
				t.Errorf("refused: %s", no)
			}
		})
		time.Sleep(200 * time.Millisecond)
	}
	wg.Wait()
	if n := len(runs()); n != 1 {
		t.Errorf("%d were started", n)
	}
}

// It ends by itself: a call under way isn't answered, and the next session starts
// another. After it has ended a few times InOut stops trying, and each session runs
// its own.
func TestASharedProgramThatKeepsEnding(t *testing.T) {
	said := keepLog(t)
	runs := sharedBy(t, becomes)
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	for i := range sharedEnds {
		cs, nc := toolsOver(t, dial, ids["agent"], "/")
		if says, bad := useTool(t, cs, "whoami", nil); bad {
			t.Fatalf("time %d: %s", i, says)
		}
		pids := runs()
		if len(pids) != i+1 {
			t.Fatalf("time %d: %d started", i, len(pids))
		}
		must(t, syscall.Kill(pids[i], syscall.SIGKILL))
		eventually(t, busy, "the session to be let go of", func() bool {
			_, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "whoami"})
			return err != nil
		})
		nc.Close()
	}
	for range 3 {
		if no := askShared(dial(), ids["agent"]); no != toolrelay.NoShare {
			t.Errorf("after the last it was told %q", no)
		}
	}
	if n := len(runs()); n != sharedEnds {
		t.Errorf("%d were started", n)
	}
	for _, want := range []string{"ended by itself", "started again", "each session runs its own"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("the log doesn't say %q:\n%s", want, said)
		}
	}
	srv.stopTools()
}

// One that ends as a session is being given to it isn't a reason for that session
// to run its own: it gets the next.
func TestOneThatEndsAsASessionComes(t *testing.T) {
	first := filepath.Join(t.TempDir(), "first")
	// The first says it's ready, and ends when it's given a session.
	runs := sharedBy(t, `if [ ! -e '`+first+`' ]; then touch '`+first+`'; "$real" version >&0; dd bs=1 count=1 of=/dev/null 2>/dev/null; exit; fi; `+becomes)
	_, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	if no := askShared(dial(), ids["agent"]); no != "" {
		t.Errorf("refused: %s", no)
	}
	if n := len(runs()); n != 2 {
		t.Errorf("%d were started", n)
	}
}

// One that can't start, never says it's ready or is another build is given up on,
// and is gone before another is tried.
func TestASharedProgramThatCantStart(t *testing.T) {
	was := sharedReady
	sharedReady = 300 * time.Millisecond
	defer func() { sharedReady = was }()
	for name, script := range map[string]string{
		"ends at once":     "exit 3",
		"says nothing":     "exec sleep 60",
		"is another build": "echo another >&0; exec sleep 60",
	} {
		t.Run(name, func(t *testing.T) {
			runs := sharedBy(t, script)
			_, ts, ids, dial, _ := askServer(t)
			callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
			for i := range sharedEnds + 2 {
				if no := askShared(dial(), ids["agent"]); no != toolrelay.NoShare {
					t.Errorf("told %q", no)
				}
				eventually(t, busy, "it to have gone", func() bool {
					for _, pid := range runs() {
						if alive(pid) {
							return false
						}
					}
					return true
				})
				if n := len(runs()); n != min(i+1, sharedEnds) {
					t.Errorf("%d tries after %d sessions", n, i+1)
				}
			}
		})
	}
}

// A Mac with no room for another program says nothing about this one, so however often
// that happens it's tried again for the next session.
func TestASharedProgramTheMacHasNoRoomFor(t *testing.T) {
	runs := sharedBy(t, becomes)
	real := sharedCommand
	var full atomic.Bool
	full.Store(true)
	sharedCommand = func() ([]string, error) {
		if full.Load() {
			return nil, &os.PathError{Op: "fork/exec", Path: "/x", Err: syscall.EAGAIN}
		}
		return real()
	}
	_, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	for range sharedEnds + 2 {
		if no := askShared(dial(), ids["agent"]); no != toolrelay.NoShare {
			t.Errorf("told %q", no)
		}
	}
	full.Store(false)
	eventually(t, busy, "it to be started", func() bool { return askShared(dial(), ids["agent"]) == "" })
	if n := len(runs()); n != 1 {
		t.Errorf("%d were started", n)
	}
}

// What it says as it crashes goes in the log without what the panic says, which can
// have some of a call in it.
func TestWhatACrashLogs(t *testing.T) {
	said := keepLog(t)
	logShared(strings.NewReader(`tools: tab t1: it couldn't
panic: the surprise party
is on Friday

goroutine 7 [running]:
main.host(0x1)
	/src/main.go:12 +0x34
` + strings.Repeat("\tmore\n", 1000)))
	got := said.String()
	for _, want := range []string{"tab t1: it couldn't", "panic", "goroutine 7", "main.go:12"} {
		if !strings.Contains(got, want) {
			t.Errorf("it doesn't have %q", want)
		}
	}
	if strings.Contains(got, "surprise") || strings.Contains(got, "Friday") || strings.Count(got, "\n") > 200 {
		t.Errorf("logged %d lines: %.400s", strings.Count(got, "\n"), got)
	}
	logShared(strings.NewReader("panic: runtime error: index out of range [5] with length 3\n\tpanic: the surprise party\n"))
	if !strings.Contains(said.String(), "index out of range") {
		t.Error("what Go itself says of a crash is left out")
	}
	if strings.Contains(said.String(), "surprise") {
		t.Error("a panic during another is logged")
	}
}

func askShared(nc net.Conn, tab string) string {
	defer nc.Close()
	no, err := askOver(nc, tab, "/")
	if err != nil {
		return "failed: " + err.Error()
	}
	return no
}

// One that has stopped answering, but hasn't ended, is ended, and the next session has a
// new one. One whose sessions are only waiting for a call isn't.
func TestASharedProgramThatHangs(t *testing.T) {
	was := sharedAsk
	sharedAsk = 100 * time.Millisecond
	defer func() { sharedAsk = was }()
	said := keepLog(t)
	runs := sharedBy(t, becomes)
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	finish := make(chan struct{})
	srv.callsBy["notes-path"] = func(string, int, json.RawMessage) (any, error) { <-finish; return "there", nil }
	cs := toolsOf(t, dial, ids["agent"], "/")
	time.AfterFunc(20*sharedAsk, func() { close(finish) })
	if says, _ := useTool(t, cs, "notes_path", nil); says != "there" {
		t.Errorf("a slow call was told %q", says)
	}
	hung := runs()[0]
	must(t, syscall.Kill(hung, syscall.SIGSTOP))
	eventually(t, busy, "it to go", func() bool { return !alive(hung) })
	eventually(t, busy, "a new one", func() bool { return askShared(dial(), ids["agent"]) == "" })
	if n := len(runs()); n != 2 {
		t.Errorf("%d were started", n)
	}
	if !strings.Contains(said.String(), "stopped answering") {
		t.Errorf("the log doesn't say so:\n%s", said)
	}
	srv.stopTools()
}

// With sessions connected and no window, nothing takes a session for one: what's done
// for windows, at every change to a tab and every minute, has none to do it for.
func TestSessionsArentWindows(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.conn.Close()
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	cs := toolsOf(t, dial, ids["agent"], "/")
	toolsOf(t, dial, ids["agent"], "/")
	eventually(t, busy, "the connections that can be windows to go", func() bool { return len(srv.clientsNow()) == 0 })
	if n := len(srv.windows()); n != 0 {
		t.Errorf("%d windows", n)
	}
	if srv.shownInWindow(ids["agent"]) || srv.canAsk() {
		t.Error("a session is taken for a window")
	}
	select {
	case <-srv.windowLeft: // the window's own
	default:
	}
	srv.mu.Lock()
	sessions := len(srv.sessions)
	srv.mu.Unlock()
	if sessions != 2 {
		t.Errorf("%d sessions", sessions)
	}
	if says, bad := useTool(t, cs, "whoami", nil); bad {
		t.Error(says)
	}
}

// Turning shareTools off ends the shared program, even one that has hung, and hangs up
// each session, whose small program then has its own. None is shared until it's on again.
func TestTurningSharedToolsOff(t *testing.T) {
	for name, hangs := range map[string]bool{"working": false, "hung": true} {
		t.Run(name, func(t *testing.T) {
			said := keepLog(t)
			runs := sharedBy(t, becomes)
			srv, ts, ids, dial, _ := askServer(t)
			callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
			share := func(on bool) {
				set := srv.tabs.cfg()
				set.ShareTools = on
				srv.settingsMu.Lock()
				defer srv.settingsMu.Unlock()
				srv.useSettings(set, nil, false)
			}
			var open []net.Conn
			for range 2 {
				nc, no := askTools(t, dial, ids["agent"], "/")
				if no != "" {
					t.Fatal(no)
				}
				open = append(open, nc)
			}
			was := runs()[0]
			if hangs {
				must(t, syscall.Kill(was, syscall.SIGSTOP))
			}
			share(false)
			for _, nc := range open {
				nc.SetReadDeadline(time.Now().Add(busy))
				if _, err := io.Copy(io.Discard, nc); err != nil {
					t.Errorf("a session wasn't hung up: %v", err)
				}
			}
			eventually(t, busy, "it to go", func() bool { return !alive(was) })
			for range sharedEnds + 1 {
				if no := askShared(dial(), ids["agent"]); no != toolrelay.NoShare {
					t.Errorf("told %q", no)
				}
			}
			if n := len(runs()); n != 1 {
				t.Errorf("%d were started", n)
			}
			if strings.Contains(said.String(), "ended by itself") {
				t.Errorf("it's logged as a fault:\n%s", said)
			}
			share(true)
			if no := askShared(dial(), ids["agent"]); no != "" {
				t.Errorf("on again: %q", no)
			}
		})
	}
}

// One given up on, as it kept ending, is tried again once the setting is turned off and
// on.
func TestTurningSharedToolsOnTriesAgain(t *testing.T) {
	runs := sharedBy(t, "exit 3")
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	for range sharedEnds + 1 {
		askShared(dial(), ids["agent"])
	}
	for _, on := range []bool{false, true} {
		set := srv.tabs.cfg()
		set.ShareTools = on
		srv.settingsMu.Lock()
		srv.useSettings(set, nil, false)
		srv.settingsMu.Unlock()
	}
	askShared(dial(), ids["agent"])
	if n := len(runs()); n != sharedEnds+1 {
		t.Errorf("%d were started", n)
	}
}

// The plugins' instructions are given to a session once. Its tools connect again when
// InOut, or the program that runs them, has restarted, and that isn't a session
// starting, so the next prompt gives none.
func TestToolsConnectingAgainGiveNoInstructions(t *testing.T) {
	sharedBy(t, becomes)
	srv, ts, ids, dial, _ := askServer(t)
	id := ids["agent"]
	callsFrom(t, ts.Get(id).Term.ProgramPID())
	owed := func(again bool) bool {
		t.Helper()
		nc := dial()
		defer nc.Close()
		args, _ := json.Marshal(toolsArgs{Folder: "/", OfferWait: "0", Again: again})
		no, err := askWith(nc, id, args)
		if must(t, err); no != "" {
			t.Fatal(no)
		}
		_, err = sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), &sdk.IOTransport{Reader: nc, Writer: asSmall{nc}}, nil)
		must(t, err)
		srv.rulesMu.Lock()
		defer srv.rulesMu.Unlock()
		_, is := srv.rules[id]
		return is
	}
	settings := filepath.Join(t.TempDir(), "settings.json")
	t.Setenv("CLAUDE_SETTINGS_FILE", settings)
	_, err := claudewire.UpdateSettings(settings, `"/opt/x/inout" hook`, false, false)
	must(t, err)
	ts.update(id, func(r *store.TabRecord) bool { r.Kind = "claude"; return true })
	if !srv.toldAtStart(id) {
		t.Fatal("this tab's hook doesn't give them, so it shows nothing")
	}
	if owed(true) {
		t.Error("a session that was open is to be given them at its next prompt")
	}
	if !owed(false) {
		t.Error("a session that has just started isn't")
	}
}

// One with no room for more files refuses the sessions it can't take, which have their
// own. It goes on running, and so do the sessions it has.
func TestASharedProgramWithNoRoomForMore(t *testing.T) {
	was := sharedWait
	sharedWait = 2 * time.Second
	defer func() { sharedWait = was }()
	runs := sharedBy(t, "ulimit -n 24; "+becomes)
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	srv.callsBy["notes-path"] = func(string, int, json.RawMessage) (any, error) { return "there", nil }
	first := toolsOf(t, dial, ids["agent"], "/")
	refused := ""
	var held []net.Conn
	for refused == "" && len(held) < sharedByTab-2 {
		nc := dial()
		defer nc.Close()
		refused, _ = askOver(nc, ids["agent"], "/")
		held = append(held, nc)
	}
	if refused != toolrelay.NoShare {
		t.Errorf("the last is told %q", refused)
	}
	if n := len(runs()); n != 1 {
		t.Errorf("%d were started", n)
	}
	srv.shared.mu.Lock()
	ended := len(srv.shared.ended)
	srv.shared.mu.Unlock()
	if ended != 0 {
		t.Errorf("it ended %d times", ended)
	}
	for _, nc := range held {
		nc.Close()
	}
	eventually(t, busy, "the first to have room for a call", func() bool {
		says, _ := useTool(t, first, "notes_path", nil)
		return says == "there"
	})
	srv.stopTools()
}

// A tab has only so many sessions in the program at once, as every tab's share its room
// for open files. One over that has its own, and there's room again once one has gone.
func TestTheMostOneTabCanShare(t *testing.T) {
	sharedBy(t, becomes)
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	var held []net.Conn
	for n := range sharedByTab {
		nc := dial()
		defer nc.Close()
		if no, err := askOver(nc, ids["agent"], "/"); no != "" || err != nil {
			t.Fatalf("number %d is refused: %s, %v", n+1, no, err)
		}
		held = append(held, nc)
	}
	if no := askShared(dial(), ids["agent"]); no != toolrelay.NoShare {
		t.Errorf("one more is told %q", no)
	}
	held[0].Close()
	eventually(t, busy, "room again", func() bool { return askShared(dial(), ids["agent"]) == "" })
	srv.stopTools()
}
