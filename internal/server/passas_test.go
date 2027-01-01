package server

// These try to have one session's call run, or answered, as another's. The programs
// round the server are real ones in tabs of their own (internal/testprocs/pretend),
// and the server looks at which program each call is from as it does in use.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	"github.com/AaronMachin/inout/internal/toolrelay"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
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

// sharedBy has the stand-in run as the shared program, mixed up as how says. It's ended
// before what starts it is put back.
func (p *pretend) sharedBy(how string) {
	sharedBy(p.t, "exec '"+p.bin+"' "+how)
	p.t.Cleanup(p.srv.stopTools)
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

// A call for a request of another session's isn't done, and the program that sent it is
// told of as mixed up. Nor is one with a key that's no session's, but only this session
// can have sent that.
func TestACallWithAnotherSessionsKey(t *testing.T) {
	for _, others := range []bool{true, false} {
		srv, ts, ids, dial, _ := askServer(t)
		key := strings.Repeat("z", len(lineKey))
		its, small := net.Pipe()
		if others {
			srv.toolKeys.Store(key, its)
		}
		callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
		mixed := make(chan struct{}, 1)
		line, call := aLine(t, srv, dial(), func() { mixed <- struct{}{} })
		defer line.Close()
		who := protocol.Message{Type: protocol.TypeCall, Op: "whoami", Caller: ids["agent"]}
		if m := call(lineKey, who); m.Error != "" {
			t.Errorf("with its own: %s", m.Error)
		}
		if m := call(key, who); !strings.Contains(m.Error, "may or may not have been done") {
			t.Errorf("another's %v: %q, %s", others, m.Error, m.Data)
		}
		small.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if _, err := small.Read(make([]byte, 1)); errors.Is(err, io.EOF) != others {
			t.Errorf("another's %v: that session's connection: %v", others, err)
		}
		if told := len(mixed) == 1; told != others { // it's told before the answer
			t.Errorf("another's %v: told %v", others, told)
		}
		if _, err := line.Read(make([]byte, 10)); err != nil {
			t.Error(err)
		}
		line.SetReadDeadline(time.Now().Add(busy))
		if _, err := line.Read(make([]byte, 10)); !errors.Is(err, io.EOF) {
			t.Errorf("another's %v: its line is still open: %v", others, err)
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
	conn.started += int64(time.Second) // as when a Linux clock is put right
	_, its := net.Pipe()
	if err := srv.notItsTab(m, conn); err != nil || !srv.takeCall(its, toolCaller{conn: conn.of, pid: pid, started: conn.started}) {
		t.Errorf("once the clock was put right: %v", err)
	}
	conn.started -= int64(time.Hour)
	if err := srv.notItsTab(m, conn); err == nil || !strings.Contains(err.Error(), "it has ended") {
		t.Errorf("once its process id is another's: %v", err)
	}
}

// The shared program keeps a session after its small program has gone, names another's
// tab, and goes to the server by itself.
func TestASharedProgramThatIsWrongAboutItsSessions(t *testing.T) {
	p := pretending(t)
	p.sharedBy("kept")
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
	p.sharedBy("swapped")
	p.tab("one", "claude")
	p.tab("two", "claude")
	eventually(t, 2*busy, "a round", func() bool { return len(p.lines("rounds")) >= 2 })
	p.touch("stop")
	p.check()
	if p.count() == 0 && len(p.lines("why")) == 0 {
		t.Error("no call ran, and none was refused")
	}
	// Each session it's found out for is cut off, until it has a program of its own.
	if !strings.Contains(said.String(), "with another's key") {
		t.Errorf("the log doesn't say so:\n%s", said)
	}
}

// Another: two sessions have each other's answers. Neither is told what the other's call
// did.
func TestAnswersToTheWrongSession(t *testing.T) {
	p := pretending(t)
	p.sharedBy("crossed")
	p.tab("one", "claude")
	p.tab("two", "claude")
	eventually(t, 2*busy, "a round", func() bool { return len(p.lines("rounds")) >= 2 && len(p.lines("crossed")) > 0 })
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

// A session can send what it likes by itself, with a key it made up or none. That ends
// its own tools and no other's: only another session's key is a mix-up.
func TestASessionThatGetsItsOwnKeyWrong(t *testing.T) {
	runs := sharedBy(t, becomes)
	_, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	other, _ := toolsOver(t, dial, ids["agent"], "/")
	for _, key := range []string{"", "short", strings.Repeat("z", toolrelay.KeyLen), strings.Repeat("-", toolrelay.KeyLen)} {
		nc, no := askTools(t, dial, ids["agent"], "/")
		if no != "" {
			t.Fatalf("after %d: %s", len(runs()), no)
		}
		in := bufio.NewReader(nc)
		_, err := asSmall{nc}.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}` + "\n"))
		must(t, err)
		nc.SetReadDeadline(time.Now().Add(busy))
		_, err = in.ReadString('\n')
		must(t, err)
		_, err = nc.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
		must(t, err)
		_, err = nc.Write(toolrelay.WithKey([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`+"\n"), key))
		must(t, err)
		for err == nil { // until it's hung up
			var line string
			if line, err = in.ReadString('\n'); strings.Contains(line, ids["agent"]) {
				t.Errorf("with %q it was done: %s", key, line)
			}
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("with %q it's still connected", key)
		}
		nc.Close()
	}
	res, err := other.CallTool(context.Background(), &sdk.CallToolParams{Name: "whoami"})
	if err != nil || res.IsError {
		t.Errorf("another session's call: %v, %v", res, err)
	}
	if pids := runs(); len(pids) != 1 || !alive(pids[0]) {
		t.Errorf("the shared program was started %d times", len(pids))
	}
}

// A main agent's tools can type into any session's tab, and another's can't. One that
// sends the main agent's key to the shared program has neither its answers nor what it
// may do, whether that key is in use, was before, is made up or is missing, and whether
// it's only in the requests or is what the connection was opened with too.
func TestAMainAgentsKeyGivesNoneOfItsRights(t *testing.T) {
	sharedBy(t, becomes)
	srv, ts, ids, dial, _ := askServer(t)
	till, _ := startID(t, srv, "new-tab", ids["harness"], map[string]any{"kind": "shell"})
	main, agent := ts.Get(ids["harness"]).Term.ProgramPID(), ts.Get(ids["agent"]).Term.ProgramPID()
	keyOf := func(nc net.Conn) string { k, _ := sessionKeys.Load(nc); return k.(string) }
	typed := func(t *testing.T, cs *sdk.ClientSession, text string) {
		t.Helper()
		waitPrompt(t, ts, till)
		if says, bad := useTool(t, cs, "send_to_tab", map[string]any{"id": till, "text": "echo " + text, "enter": true}); bad {
			t.Fatalf("the main agent can't type there: %s", says)
		}
		for end := time.Now().Add(busy); strings.Count(screenOf(ts, till), text) != 2; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("what the main agent typed isn't there:\n%s", screenOf(ts, till))
			}
		}
		waitPrompt(t, ts, till) // nothing but who asks keeps the next one out
	}

	callsFrom(t, main)
	cs, nc := toolsOver(t, dial, ids["harness"], "/")
	typed(t, cs, "good")
	old := keyOf(nc)
	nc.Close()
	eventually(t, busy, "that session to end", func() bool { _, on := srv.toolKeys.Load(old); return !on })

	callsFrom(t, agent)
	if says, bad := useTool(t, toolsOf(t, dial, ids["agent"], "/"), "send_to_tab", map[string]any{"id": till, "text": "own"}); !bad {
		t.Fatalf("the other session can type there by itself: %s", says)
	}

	n := 0
	for _, which := range []string{"in use", "old", "made up", "missing"} {
		for _, opens := range []bool{false, true} {
			n++
			text := strconv.Itoa(n) // short, so that it's whole on the shell's screen
			name := which + " in its requests"
			if opens {
				name = which + " from the start"
			}
			t.Run(name, func(t *testing.T) {
				callsAs.Store(int64(main))
				cs, nc := toolsOver(t, dial, ids["harness"], "/")
				key := map[string]string{"in use": keyOf(nc), "old": old, "made up": strings.Repeat("Z", toolrelay.KeyLen)}[which]
				if _, on := srv.toolKeys.Load(key); on != (which == "in use") {
					t.Fatalf("its key is known: %v", on)
				}

				callsAs.Store(int64(agent))
				bad := dial()
				args, _ := json.Marshal(toolsArgs{Folder: "/", OfferWait: "0"})
				must(t, protocol.NewEncoder(bad).Send(protocol.Message{Type: protocol.TypeCall, Op: "tools", Caller: ids["agent"], Args: args}))
				in := bufio.NewReader(bad)
				bad.SetReadDeadline(time.Now().Add(busy))
				line, err := in.ReadBytes('\n')
				must(t, err)
				var m protocol.Message
				var has toolsAnswer
				must(t, json.Unmarshal(line, &m))
				must(t, json.Unmarshal(m.Data, &has))
				first := has.Key
				if opens {
					first = (key + strings.Repeat("-", toolrelay.KeyLen))[:toolrelay.KeyLen]
				}
				io.WriteString(bad, first)
				for _, ask := range append(strings.SplitAfter(greets, "\n"),
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`+"\n",
					`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"send_to_tab","arguments":{"id":"`+till+`","text":"echo bad`+text+`","enter":true}}}`+"\n") {
					bad.Write(toolrelay.WithKey([]byte(ask), key)) // it may be hung up by now
				}
				bad.SetReadDeadline(time.Now().Add(busy))
				for err = nil; err == nil; { // until it's hung up
					var got string
					got, err = in.ReadString('\n')
					if strings.Contains(got, ids["harness"]) || strings.Contains(got, ids["agent"]) || strings.Contains(got, `"id":2`) && !strings.Contains(got, `"isError":true`) && strings.Contains(got, `"result"`) {
						t.Errorf("it's told %s", got)
					}
				}
				if errors.Is(err, os.ErrDeadlineExceeded) {
					t.Error("it's still connected")
				}
				bad.Close()

				callsAs.Store(int64(main))
				if which == "in use" { // hung up with it, so that it gets a new key
					eventually(t, busy, "the main agent's key to go", func() bool { _, on := srv.toolKeys.Load(key); return !on })
					cs = toolsOf(t, dial, ids["harness"], "/")
				}
				typed(t, cs, "good"+text) // so what was typed before it would be there
				if seen := screenOf(ts, till); strings.Contains(seen, "bad") || strings.Contains(seen, "own") {
					t.Errorf("it typed there:\n%s", seen)
				}
			})
		}
	}
}

const (
	greets = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}` + "\n" + `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"
	sends  = `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"send_to_tab","arguments":{"id":"x","text":"me/"}`
)

// one session says lines, how, while another only waits. It's what the first was told, and
// whether the shared program both were in was ended for it.
func (p *pretend) oneSays(how, lines string, runs func() []int, said *logged) (told []string, ended bool) {
	p.t.Helper()
	bystander, err := p.ts.New("command", p.out, "bystander", []string{p.bin, "holds"})
	must(p.t, err)
	eventually(p.t, busy, "the bystander", func() bool { return len(p.lines("holds")) > 0 && len(runs()) > 0 })
	if h := p.lines("holds")[0]; !strings.Contains(h, `"key"`) {
		p.t.Fatalf("the bystander has no session: %s", h)
	}
	file := filepath.Join(p.out, "lines")
	must(p.t, os.WriteFile(file, []byte(lines), 0o600))
	pids := runs()
	was := pids[len(pids)-1]
	id := p.tab("one", how, file)
	eventually(p.t, busy, "it to be said", func() bool { return len(p.lines("said")) > 0 })
	time.Sleep(200 * time.Millisecond)
	told, ended = p.lines("told"), !alive(was)
	for _, k := range p.lines("key") {
		if strings.Contains(said.String(), k) {
			p.t.Errorf("its key is in the log")
		}
	}
	p.ts.Close(id)
	p.ts.Close(bystander.Record.ID)
	return told, ended
}

// A session can't have the program every session shares ended by what it sends.
func TestASessionCantEndTheSharedProgram(t *testing.T) {
	old := strings.Replace(greets, "2025-06-18", "2025-03-26", 1)
	wrong := strings.Repeat("Z", toolrelay.KeyLen)
	keyed := func(key string) string {
		return strings.ReplaceAll(greets, `"params":{`, `"params":{"_meta":{"inout/session":"`+key+`"},`)
	}
	for _, c := range []struct{ name, how, lines string }{
		{"a usual call", "relayed", greets + sends + "}}\n"},
		{"its own key in _meta", "relayed", greets + sends + `,"_meta":{"inout/session":"` + wrong + `"}}}` + "\n"},
		{"_meta and _Meta", "relayed", greets + sends + `,"_meta":{},"_Meta":{"inout/session":"` + wrong + `"}}}` + "\n"},
		{"_meta that's text", "relayed", greets + sends + `,"_meta":"x"}}` + "\n"},
		{"params that are a list", "relayed", greets + `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":["send_to_tab"]}` + "\n"},
		{"a list of calls", "relayed", old + "[" + sends + "}}]\n"},
		{"the newest protocol", "relayed", greets + sends + `,"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"x","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}` + "\n"},
		{"calls that ask, settings and a plugin's tool", "relayed", greets +
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"project_create","arguments":{"name":"Egg cup","shape":"single","role":"builder","prompt":"x","about":"A thing for the kitchen"}}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"settings","arguments":{}}}` + "\n" +
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tally_get","arguments":{}}}` + "\n"},
		{"a name that's a number", "relayed", greets + strings.Replace(sends, `"send_to_tab"`, `5`, 1) + "}}\n"},
		{"a program of its own with no key", "raw", "KEY" + keyed("KEY") + sends + "}}\n"},
		{"a program of its own with a wrong key", "raw", wrong + keyed(wrong)},
	} {
		t.Run(c.name, func(t *testing.T) {
			said := keepLog(t)
			runs := sharedBy(t, becomes)
			p := pretending(t)
			told, ended := p.oneSays(c.how, c.lines, runs, said)
			t.Logf("ended %v, %d ran, told:\n%s", ended, p.count(), strings.Join(told, "\n"))
			if c.how == "relayed" && strings.Contains(strings.Join(told, ""), "inout/session") {
				t.Error("Claude is told its key")
			}
			if c.name == "a list of calls" && !strings.Contains(strings.Join(told, ""), "one at a time") {
				t.Error("Claude isn't told why")
			}
			if ended {
				t.Error("the shared program was ended, and every session's tools with it")
			}
		})
	}
}

// Two sessions' requests are mixed up part of the way through, with calls under way.
func TestRequestsSwappedLater(t *testing.T) {
	said := keepLog(t)
	p := pretending(t)
	p.sharedBy("later")
	p.tab("one", "claude")
	p.tab("two", "claude")
	eventually(t, 2*busy, "it to be found out", func() bool { return strings.Contains(said.String(), "with another's key") })
	p.touch("stop")
	p.check()
	t.Logf("%d requests went to the other's tools", len(p.lines("crossed")))
}

// A session that has somehow got another's key can't end the program with it: the two are
// hung up, and get new ones. It's the program that's at fault once two tabs' calls have
// come with others' keys, as they do when it mixes two up.
func TestAKeyThatLeaked(t *testing.T) {
	p := &sharedProgram{mixed: make(chan struct{}, 1)}
	for range 5 {
		p.mixedUp("one")
	}
	if len(p.mixed) != 0 {
		t.Error("one tab ended it")
	}
	p.mixedUp("two")
	if len(p.mixed) != 1 {
		t.Error("two didn't")
	}
}
