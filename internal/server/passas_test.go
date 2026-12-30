package server

// These try to have one session's call run, or answered, as another's. The programs
// round the server are real ones in tabs of their own (internal/testprocs/pretend),
// and the server looks at which program each call is from as it does in use.

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/fdpass"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
)

type pretend struct {
	t        *testing.T
	srv      *Server
	ts       *Tabs
	bin, out string
	socket   string

	mu    sync.Mutex
	ran   int
	wrong []string // calls run as another's
}

// pretending is a server whose send-tab does nothing but say whose call it ran, slowly
// now and then.
func pretending(t *testing.T) *pretend {
	srv, ts, _, dir := callServer(t)
	shareTools(ts)
	p := &pretend{t: t, srv: srv, ts: ts, bin: filepath.Join(testBinDir, "pretend"), out: filepath.Join(dir, "o"), socket: paths.Socket()}
	must(t, testprocs.Build(p.bin, "internal/testprocs/pretend"))
	must(t, os.Mkdir(p.out, 0o700))
	t.Setenv("PRETEND_OUT", p.out)
	t.Setenv("PRETEND_SOCKET", p.socket)
	ln, err := net.Listen("unix", p.socket)
	must(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			srv.addClient(nc)
		}
	}()
	srv.callsBy["send-tab"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		var a struct{ Text string }
		json.Unmarshal(raw, &a)
		says := a.Text[:strings.LastIndex(a.Text, "/")+1]
		in := srv.tabOf(pid)
		switch n := rand.IntN(400); {
		case n == 0:
			time.Sleep(2 * time.Second)
		case n < 100:
			time.Sleep(time.Duration(n) * 100 * time.Microsecond)
		}
		from, _, _ := strings.Cut(says, "/")
		p.mu.Lock()
		defer p.mu.Unlock()
		p.ran++
		if caller != from || in != "" && in != from {
			p.wrong = append(p.wrong, fmt.Sprintf("%s's call ran as %s, from a program in %q", from, caller, in))
		}
		return caller + " ran " + says, nil
	}
	return p
}

func (p *pretend) tab(name string, args ...string) string {
	p.t.Helper()
	tab, err := p.ts.New("command", p.out, name, append([]string{p.bin}, args...))
	must(p.t, err)
	return tab.Record.ID
}

func (p *pretend) lines(file string) []string {
	b, _ := os.ReadFile(filepath.Join(p.out, file))
	return strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' })
}

func (p *pretend) touch(file string) {
	must(p.t, os.WriteFile(filepath.Join(p.out, file), nil, 0o600))
}

func (p *pretend) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ran
}

func (p *pretend) check() {
	p.t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, w := range p.wrong[:min(5, len(p.wrong))] {
		p.t.Error(w)
	}
	bad := p.lines("bad")
	for _, w := range bad[:min(5, len(bad))] {
		p.t.Error("answered wrongly: " + w)
	}
	p.t.Logf("%d calls ran, %d of them as another's, %d answered wrongly", p.ran, len(p.wrong), len(bad))
}

// Six sessions send calls with the same ids at once, for a few seconds, while the
// shared program is ended, tabs are closed, opened, reloaded and put to sleep, and
// small programs are ended and their connections' numbers used again.
func TestNoCallPassesAsAnothersThroughChaos(t *testing.T) {
	runs := sharedBy(t, becomes)
	p := pretending(t)
	var tabs []string
	for i := range 6 {
		tabs = append(tabs, p.tab(fmt.Sprint("s", i), "claude"))
	}
	eventually(t, 2*busy, "the first rounds", func() bool { return len(p.lines("rounds")) >= 6 })
	did := map[string]int{}
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(time.Duration(200+rand.IntN(600)) * time.Millisecond) {
		i := rand.IntN(len(tabs))
		switch rand.IntN(5) {
		case 0, 1:
			p.srv.shared.mu.Lock()
			p.srv.shared.ended = nil // or it would be given up on
			p.srv.shared.mu.Unlock()
			pids := runs()
			if pid := pids[len(pids)-1]; alive(pid) {
				syscall.Kill(pid, syscall.SIGKILL)
				did["shared program ended"]++
			}
		case 2:
			p.ts.Close(tabs[i])
			tabs[i] = p.tab("again", "claude")
			did["tab closed and another opened"]++
		case 3:
			if _, err := p.ts.Reload(tabs[i]); err == nil {
				did["tab reloaded"]++
			}
		case 4: // how sleep.go does both
			id, argv := tabs[i], []string{p.bin, "claude"}
			if p.ts.Renew(id, func(r store.TabRecord) store.TabRecord { r.Argv = []string{"sleep", "60"}; return r }) == nil {
				eventually(t, busy, "it to sleep", func() bool { return !p.ts.restarting(id) })
				if p.ts.Renew(id, func(r store.TabRecord) store.TabRecord { r.Argv = argv; return r }) == nil {
					did["tab slept and woke"]++
				}
			}
		}
	}
	// It still works after all that.
	n := len(p.lines("rounds"))
	eventually(t, 2*busy, "more rounds", func() bool { return len(p.lines("rounds")) > n+6 })
	p.touch("stop")
	why := map[string]int{}
	for _, w := range p.lines("why") {
		why[w]++
	}
	t.Logf("%v, %d shared programs, %d rounds, not done: %v, unanswered: %v, errors: %v", did, len(runs()), len(p.lines("rounds")), why, p.lines("unanswered"), p.lines("errors"))
	p.check()
	if p.count() < 500 {
		t.Errorf("only %d calls ran", p.count())
	}
	if lost := append(p.lines("unanswered"), p.lines("errors")...); len(lost) > 0 {
		t.Errorf("never answered, or failed: %q", lost)
	}
}

// Every kind of call there is, sent down one session's line naming another's tab.
func TestEveryCallDownALineNamingAnotherTab(t *testing.T) {
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	line, call := aLine(t, srv, dial(), nil)
	defer line.Close()
	ops := []string{"settings", "act", "tools"}
	ops = slices.AppendSeq(ops, maps.Keys(srv.calls))
	ops = slices.AppendSeq(ops, maps.Keys(srv.callsBy))
	ops = slices.AppendSeq(ops, maps.Keys(yesFirst))
	ops = slices.AppendSeq(ops, maps.Keys(yesFirstBy))
	slices.Sort(ops)
	for _, op := range slices.Compact(ops) {
		// The two that anyone is told, and a hook, which goes by the program.
		if slices.Contains(anyTab, op) || op == "hook" {
			continue
		}
		m := call(lineKey, protocol.Message{Type: protocol.TypeCall, Op: op, Caller: ids["harness"], Args: json.RawMessage(`{"folder":"/","session":"s","title":"T","yes":"y"}`)})
		if says := m.Error + m.Text; !strings.Contains(says, "it came from a program running in tab") {
			t.Errorf("%s: %q %.150s", op, says, m.Data)
		}
	}
	if m := call(lineKey, protocol.Message{Type: protocol.TypeHello, Version: protocol.Version}); m.Type == protocol.TypeWelcome && m.ShowsOnly == "" {
		t.Error("a session's line got the user's window")
	}
}

const lineKey = "abcdefghijklmnopqrstuvwxyz"

// aLine is a session's line as the shared program has it, whose key is lineKey, and
// what makes a call down it for a request that had key.
func aLine(t *testing.T, srv *Server, nc net.Conn, mixedUp func()) (*net.UnixConn, func(key string, m protocol.Message) protocol.Message) {
	t.Helper()
	pid := peerPID(nc)
	line, its, err := fdpass.Pair()
	must(t, err)
	go srv.callsDown(its, toolCaller{conn: nc, pid: pid, started: startedAt(pid), key: lineKey}, mixedUp)
	return line, func(key string, m protocol.Message) protocol.Message {
		t.Helper()
		mine, theirs, err := fdpass.Pair()
		must(t, err)
		defer mine.Close()
		defer theirs.Close()
		_, err = mine.Write([]byte(key))
		must(t, err)
		must(t, fdpass.Send(line, theirs))
		must(t, protocol.NewEncoder(mine).Send(m))
		mine.SetReadDeadline(time.Now().Add(busy))
		reply, err := protocol.NewDecoder(mine).Next()
		must(t, err)
		return reply
	}
}

// A call for a request of another session's, or of none, isn't done, and the program
// that sent it is told of as mixed up.
func TestACallWithAnotherSessionsKey(t *testing.T) {
	for _, key := range []string{strings.Repeat("z", len(lineKey)), strings.Repeat("-", len(lineKey))} {
		srv, ts, ids, dial, _ := askServer(t)
		callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
		mixed := make(chan struct{}, 1)
		line, call := aLine(t, srv, dial(), func() { mixed <- struct{}{} })
		defer line.Close()
		who := protocol.Message{Type: protocol.TypeCall, Op: "whoami", Caller: ids["agent"]}
		if m := call(lineKey, who); m.Error != "" {
			t.Errorf("with its own: %s", m.Error)
		}
		if m := call(key, who); !strings.Contains(m.Error, "nothing was done") {
			t.Errorf("with %s: %q, %s", key, m.Error, m.Data)
		}
		select {
		case <-mixed:
		case <-time.After(busy):
			t.Error("it isn't told")
		}
	}
}

// Linux goes on naming a program as a socket's once it has ended, when its process id
// could be another's.
func TestACallFromAProgramThatHasEnded(t *testing.T) {
	srv, ts, ids, dial, _ := askServer(t)
	pid := ts.Get(ids["agent"]).Term.ProgramPID()
	callsFrom(t, pid)
	m := protocol.Message{Type: protocol.TypeCall, Op: "whoami", Caller: ids["agent"]}
	conn := asProgram{of: dial(), pid: pid, started: startedAt(pid)}
	if err := srv.notItsTab(m, conn); err != nil {
		t.Errorf("while it runs: %v", err)
	}
	conn.started--
	if err := srv.notItsTab(m, conn); err == nil || !strings.Contains(err.Error(), "it has ended") {
		t.Errorf("once its process id is another's: %v", err)
	}
}

// The shared program keeps a session after its small program has gone, names another's
// tab, and goes to the server by itself.
func TestASharedProgramThatIsWrongAboutItsSessions(t *testing.T) {
	p := pretending(t)
	sharedBy(t, "exec '"+p.bin+"' kept")
	other, err := p.ts.New("command", p.out, "other", []string{"sleep", "60"})
	must(t, err)
	t.Setenv("PRETEND_OTHER", other.Record.ID)
	id := p.tab("one", "claude")
	eventually(t, busy, "its calls", func() bool { return len(p.lines("kept-ready")) > 0 })
	pid := p.lines("given")[0]
	var n int
	fmt.Sscan(pid, &n)
	if p.srv.tabOf(n) != id {
		t.Errorf("the shared program sees its session's small program as %d, in %q", n, p.srv.tabOf(n))
	}
	must(t, syscall.Kill(n, syscall.SIGKILL))
	eventually(t, busy, "its calls once that has gone", func() bool { return len(p.lines("kept-done")) > 0 })
	t.Log("\n" + strings.Join(p.lines("kept"), "\n"))
	for _, l := range p.lines("kept") {
		f := strings.Split(l, "\t")
		if ran := strings.Contains(f[3], " ran "); ran != (f[1] == "here" && f[2] == f[0]) {
			t.Error(l)
		}
	}
	p.check()
}

// A plain mistake: two sessions have each other's lines. Each one's calls should be
// refused, not run as the other's.
func TestTwoLinesSwapped(t *testing.T) {
	said := keepLog(t)
	p := pretending(t)
	sharedBy(t, "exec '"+p.bin+"' swapped")
	p.tab("one", "claude")
	p.tab("two", "claude")
	eventually(t, 2*busy, "a round", func() bool { return len(p.lines("rounds")) >= 2 })
	p.touch("stop")
	p.check()
	if p.count() == 0 && len(p.lines("why")) == 0 {
		t.Error("no call ran, and none was refused")
	}
	// Found out, it's ended, until each session has a program of its own.
	if !strings.Contains(said.String(), "mixed two sessions up") {
		t.Errorf("the log doesn't say so:\n%s", said)
	}
}

// Another: two sessions have each other's answers. Neither is told what the other's call
// did.
func TestAnswersToTheWrongSession(t *testing.T) {
	p := pretending(t)
	sharedBy(t, "exec '"+p.bin+"' crossed")
	p.tab("one", "claude")
	p.tab("two", "claude")
	eventually(t, 2*busy, "a round", func() bool { return len(p.lines("rounds")) >= 2 })
	p.touch("stop")
	p.check()
	if len(p.lines("crossed")) == 0 {
		t.Error("none was given to the wrong one")
	}
}

// A program in one tab goes to the server by itself, as another tab.
func TestAProgramThatSaysItsInAnotherTab(t *testing.T) {
	sharedBy(t, becomes)
	p := pretending(t)
	other, err := p.ts.New("command", p.out, "other", []string{"sleep", "60"})
	must(t, err)
	t.Setenv("PRETEND_OTHER", other.Record.ID)
	p.tab("one", "direct")
	eventually(t, 2*busy, "its calls", func() bool { return len(p.lines("direct")) == 4 })
	for _, l := range p.lines("direct") {
		t.Log(l)
		if own := strings.Contains(l, "\ttrue\t"); own == strings.Contains(l, "othing was done") {
			t.Error(l)
		}
	}
	p.check()
}

// A call that was taken, and is read only once its small program has gone, when that
// one's process id could be another's: the socket names no program by then.
func TestACallReadAfterItsProgramHasGone(t *testing.T) {
	p := pretending(t)
	sharedBy(t, becomes)
	tab, err := p.ts.New("command", p.out, "one", []string{"/bin/sh", "-c", "'" + p.bin + "' holds; sleep 60"})
	must(t, err)
	id := tab.Record.ID
	var from *client
	eventually(t, 2*busy, "its session", func() bool {
		p.srv.mu.Lock()
		defer p.srv.mu.Unlock()
		for c := range p.srv.sessions {
			from = c
		}
		return from != nil && len(p.lines("holds")) > 0
	})
	pid := peerPID(from.conn)
	if pid == 0 || p.srv.tabOf(pid) != id {
		t.Fatalf("its program is %d", pid)
	}
	mine, its, err := fdpass.Pair()
	must(t, err)
	defer mine.Close()
	if !p.srv.takeCall(its, toolCaller{conn: from.conn, pid: pid, started: startedAt(pid)}) {
		t.Fatal("not taken")
	}
	must(t, syscall.Kill(pid, syscall.SIGKILL))
	eventually(t, busy, "it to go", func() bool { return peerPID(from.conn) != pid })
	t.Logf("the program at the other end was %d and is now %d", pid, peerPID(from.conn))
	must(t, protocol.NewEncoder(mine).Send(protocol.Message{Type: protocol.TypeCall, Op: "send-tab", Caller: id, Args: json.RawMessage(`{"text":"late/"}`)}))
	mine.SetReadDeadline(time.Now().Add(busy))
	m, err := protocol.NewDecoder(mine).Next()
	if err != nil || !strings.Contains(m.Error, "can't see which program") {
		t.Errorf("%q %s (%v)", m.Error, m.Data, err)
	}
}
