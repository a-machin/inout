package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/toolrelay"
)

// askTools asks for tab's tools as the small program does, and is the connection
// and why it was refused.
func askTools(t *testing.T, dial func() net.Conn, tab, folder string) (net.Conn, string) {
	t.Helper()
	nc := dial()
	no, err := askOver(nc, tab, folder)
	must(t, err)
	return nc, no
}

// sessionKeys is the key each connection was given.
var sessionKeys sync.Map

// asSmall writes to nc as the small program does, each message with its session's key.
type asSmall struct{ nc net.Conn }

func (w asSmall) Write(b []byte) (int, error) {
	key, _ := sessionKeys.Load(w.nc)
	if _, err := w.nc.Write(toolrelay.WithKey(b, key.(string))); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (w asSmall) Close() error { return w.nc.Close() }

// askOver is askTools over nc.
func askOver(nc net.Conn, tab, folder string) (string, error) {
	args, _ := json.Marshal(toolsArgs{Folder: folder, OfferWait: "0"})
	return askWith(nc, tab, args)
}

func askWith(nc net.Conn, tab string, args []byte) (string, error) {
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, Op: "tools", Caller: tab, Args: args}); err != nil {
		return "", err
	}
	nc.SetReadDeadline(time.Now().Add(busy))
	line, err := bufio.NewReader(nc).ReadBytes('\n')
	if err != nil {
		return "", err
	}
	nc.SetReadDeadline(time.Time{})
	var m protocol.Message
	err = json.Unmarshal(line, &m)
	if err == nil && m.Error == "" {
		var a toolsAnswer
		if err = json.Unmarshal(m.Data, &a); err == nil {
			sessionKeys.Store(nc, a.Key)
			_, err = io.WriteString(nc, a.Key)
		}
	}
	return m.Error, err
}

// toolsOf is a session of tab's with its tools run by the server.
func toolsOf(t *testing.T, dial func() net.Conn, tab, folder string) *sdk.ClientSession {
	t.Helper()
	cs, _ := toolsOver(t, dial, tab, folder)
	return cs
}

// toolsOver is toolsOf with the connection it's over.
func toolsOver(t *testing.T, dial func() net.Conn, tab, folder string) (*sdk.ClientSession, net.Conn) {
	t.Helper()
	nc, no := askTools(t, dial, tab, folder)
	if no != "" {
		t.Fatalf("refused: %s", no)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), &sdk.IOTransport{Reader: nc, Writer: asSmall{nc}}, nil)
	must(t, err)
	t.Cleanup(func() { nc.Close() }) // a session's own Close waits for its calls
	return cs, nc
}

func useTool(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), busy)
	defer cancel()
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	must(t, err)
	return res.Content[0].(*sdk.TextContent).Text, res.IsError
}

// Only a program in the tab it names is given that tab's tools.
func TestToolsAreForAProgramInThatTab(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	agent := ts.Get(ids["agent"]).Term.ProgramPID()
	callsFrom(t, agent)
	for tab, want := range map[string]string{
		ids["harness"]: "it came from a program running in tab",
		"":             "tools needs a tab",
		"nobody":       "no open tab has the id",
	} {
		if _, no := askTools(t, dial, tab, "/"); !strings.Contains(no, want) {
			t.Errorf("as %q: %q", tab, no)
		}
	}
	if says, _ := useTool(t, toolsOf(t, dial, ids["agent"], "/"), "whoami", nil); !strings.Contains(says, ids["agent"]) {
		t.Errorf("it's told it's %s", says)
	}
	// One InOut can't place is asked about, and has them after a yes.
	callsFrom(t, aProgramApart(t))
	if _, no := askTools(t, dial, ids["agent"], "/"); !strings.Contains(no, "has asked the user") {
		t.Errorf("apart: %q", no)
	}
	answerApart(t, win, "y")
	eventually(t, busy, "the yes", func() bool { _, no := askTools(t, dial, ids["agent"], "/"); return no == "" })
	if _, no := askTools(t, dial, ids["harness"], "/"); no == "" {
		t.Error("a yes for one tab gave it another's")
	}
	for who, pid := range pluginPrograms(t, srv, "tabs.read") {
		callsFrom(t, pid)
		if _, no := askTools(t, dial, ids["harness"], "/"); !strings.Contains(no, "own program") {
			t.Errorf("a plugin's %s: %q", who, no)
		}
	}
}

// Each tool's call is checked as it's made, not once for the session, and it's the
// program on the other end of the socket that's checked.
func TestEachToolCallIsChecked(t *testing.T) {
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	cs := toolsOf(t, dial, ids["agent"], "/")
	callsFrom(t, ts.Get(ids["harness"]).Term.ProgramPID())
	for _, tool := range []string{"whoami", "project_restore", "settings"} { // answered at once, asked about, and one of its own
		args := map[string]map[string]any{"project_restore": {"project": "x"}}[tool]
		if says, bad := useTool(t, cs, tool, args); !bad || !strings.Contains(says, "it came from a program running in ") {
			t.Errorf("%s from another tab's program: %s", tool, says)
		}
	}

	dir, err := os.MkdirTemp("", "io") // short enough for a socket's path
	must(t, err)
	defer os.RemoveAll(dir)
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	must(t, err)
	defer ln.Close()
	go net.Dial("unix", ln.Addr().String())
	nc, err := ln.Accept()
	must(t, err)
	defer nc.Close()
	mine, its := net.Pipe()
	defer mine.Close()
	if pid := proc.Peer(asProgram{Conn: its, of: nc}); pid != os.Getpid() {
		t.Errorf("the program is %d, not %d", pid, os.Getpid())
	}

	// Its process id can be another program's once it has ended.
	cmd := exec.Command("sleep", "60")
	must(t, cmd.Start())
	from := toolCaller{conn: nc, pid: cmd.Process.Pid, started: startedAt(cmd.Process.Pid)}
	if !srv.takeCall(its, from) {
		t.Error("a program that's running can't call")
	}
	if !slices.ContainsFunc(srv.clientsNow(), func(c *client) bool { as, ok := c.conn.(asProgram); return ok && as.of == nc }) {
		t.Error("its call doesn't count as from the program at the other end of its socket")
	}
	cmd.Process.Kill()
	cmd.Wait()
	mine, its = net.Pipe()
	if srv.takeCall(its, from) {
		t.Error("a program that has ended still calls")
	}
	mine.SetReadDeadline(time.Now().Add(busy))
	if _, err := mine.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("its call is still open (%v)", err)
	}
}

// What the shared program says of a call isn't believed: one that came down a
// session's line is from that session's tab, whichever tab it names.
func TestACallThatNamesAnotherTab(t *testing.T) {
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	line, call := aLine(t, srv, dial(), nil)
	defer line.Close()
	ask := func(tab string) protocol.Message {
		return call(lineKey, protocol.Message{Type: protocol.TypeCall, Op: "whoami", Caller: tab})
	}
	if m := ask(ids["agent"]); m.Error != "" {
		t.Errorf("as its own tab: %s", m.Error)
	}
	if m := ask(ids["harness"]); !strings.Contains(m.Error, "it came from a program running in tab") {
		t.Errorf("as another: %q, %s", m.Error, m.Data)
	}
}

// A session that isn't a main agent is still only that: what the user has to say
// yes to is asked, and the question goes when the session does.
func TestAToolThatAsksTheUser(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	cs, nc := toolsOver(t, dial, ids["agent"], "/")
	create := func(name string) chan string {
		got := make(chan string, 1)
		go func() {
			res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "project_create", Arguments: map[string]any{"name": name, "shape": "single", "role": "builder", "prompt": "x", "about": "A thing for the kitchen"}})
			if err != nil {
				got <- err.Error()
				return
			}
			got <- res.Content[0].(*sdk.TextContent).Text
		}()
		return got
	}
	asked := func(got chan string) {
		t.Helper()
		eventually(t, busy, "the question", func() bool {
			select {
			case says := <-got:
				t.Fatalf("not asked: %s", says)
			default:
			}
			return questionsUp(srv) == 1
		})
	}
	no := create("Egg cup")
	asked(no)
	answerApart(t, win, "n")
	if says := <-no; strings.Contains(says, `"id"`) || len(srv.work.List()) != 0 {
		t.Errorf("after a no it said %s", says)
	}
	left := create("Tea cosy")
	asked(left)
	nc.Close()
	<-left
	eventually(t, busy, "the question to go", func() bool { return questionsUp(srv) == 0 })
	if len(srv.work.List()) != 0 {
		t.Error("it was made with nobody's yes")
	}
}

// Paths are from the folder Claude started it in, never the server's.
func TestToolsUseTheSessionsFolder(t *testing.T) {
	_, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "plan.md"), []byte("the plan"), 0o600))
	cs := toolsOf(t, dial, ids["agent"], dir)
	if says, bad := useTool(t, cs, "open_side_view", map[string]any{"title": "Plan", "path": "plan.md"}); bad {
		t.Error(says)
	}
	if says, _ := useTool(t, cs, "open_side_view", map[string]any{"title": "Plan", "path": "../nothing.md"}); !strings.Contains(says, filepath.Join(filepath.Dir(dir), "nothing.md")) {
		t.Error(says)
	}
}

// A call that's under way as the server stops isn't answered at all, so the small
// program says it may have been done. Nothing the server says itself gets there
// first.
func TestAToolCallAsTheServerStops(t *testing.T) {
	srv, ts, ids, dial, _ := askServer(t)
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	began, finish := make(chan struct{}, 20), make(chan struct{})
	srv.callsBy["notes-path"] = func(string, int, json.RawMessage) (any, error) {
		began <- struct{}{}
		<-finish
		return "done", nil
	}
	const sessions = 3
	answers := make(chan string, sessions)
	for range sessions {
		nc, no := askTools(t, dial, ids["agent"], "/")
		if no != "" {
			t.Fatal(no)
		}
		in := bufio.NewReader(nc)
		for _, say := range []string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"notes_path","arguments":{}}}`,
		} {
			_, err := asSmall{nc}.Write([]byte(say + "\n"))
			must(t, err)
			if strings.Contains(say, `"id":1`) {
				_, err := in.ReadBytes('\n')
				must(t, err)
			}
		}
		go func() { line, _ := in.ReadString('\n'); answers <- line }()
	}
	for range sessions {
		select {
		case <-began:
		case <-time.After(busy):
			t.Fatal("a call didn't come")
		}
	}
	srv.stopTools()
	for range sessions {
		select {
		case line := <-answers:
			if line != "" {
				t.Errorf("it was answered %s", line)
			}
		case <-time.After(busy):
			t.Fatal("it's still waiting")
		}
	}
	close(finish)
	if _, no := askTools(t, dial, ids["agent"], "/"); no == "" {
		t.Error("it still takes sessions")
	}
	_, its := net.Pipe()
	if srv.takeCall(its, toolCaller{pid: os.Getpid(), started: startedAt(os.Getpid())}) {
		t.Error("it still takes calls")
	}
}
