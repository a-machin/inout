package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// askServer is a server with a socket, and a window on it.
func askServer(t *testing.T) (*Server, *Tabs, map[string]string, func() net.Conn, *testClient) {
	t.Helper()
	srv, ts, ids, dir, _ := harnessServer(t, "agent")
	set := ts.cfg()
	set.ShareTools = true // as it is unless the user turns it off
	ts.setSettings(set)
	ln, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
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
	dial := func() net.Conn {
		t.Helper()
		nc, err := net.Dial("unix", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { nc.Close() })
		return nc
	}
	win := newTestClient(t, dial())
	return srv, ts, ids, dial, win
}

// askThere sends a question, and reply waits for its answer.
func askThere(t *testing.T, nc net.Conn) (reply func() protocol.Message) {
	t.Helper()
	raw, _ := json.Marshal(questionArgs{Title: "Install Tally 0.1.0?", Body: "It may type into any tab.", Yes: "install it"})
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "ask", Args: raw}); err != nil {
		t.Fatal(err)
	}
	return func() protocol.Message {
		t.Helper()
		nc.SetReadDeadline(time.Now().Add(busy))
		m, err := protocol.NewDecoder(nc).Next()
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
}

func (c *testClient) greetAsking() {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, TakesAsks: true})
	c.next("welcome", isType(protocol.TypeWelcome))
}

// A question goes to the window, says who asked, and only the window's answer
// is one.
func TestAskIsAnsweredInAWindow(t *testing.T) {
	for choice, want := range map[string]string{"y": `"yes"`, "n": `"no"`, "": `"no"`} {
		_, _, _, dial, win := askServer(t)
		win.greetAsking()
		reply := askThere(t, dial())
		q := win.next("the question", isType(protocol.TypeAsk))
		if !q.Open || q.ID == "" || q.Name != "Install Tally 0.1.0?" || len(q.Choices) != 2 || q.Choices[0].Label != "install it" ||
			!strings.HasPrefix(q.Text, "It may type into any tab.\n\nAsked by ") {
			t.Fatalf("the window was sent %+v", q)
		}
		win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: choice})
		if got := reply(); got.Error != "" || string(got.Data) != want {
			t.Errorf("%q gave %+v", choice, got)
		}
	}
}

// Nobody is there to ask with no window, or only one too old to show it.
func TestAskWithNoWindowToAskIn(t *testing.T) {
	_, _, _, dial, win := askServer(t)
	if got := askThere(t, dial())(); string(got.Data) != `"nobody"` {
		t.Errorf("with no window: %+v", got)
	}
	win.hello()
	if got := askThere(t, dial())(); string(got.Data) != `"nobody"` {
		t.Errorf("with an old window: %+v", got)
	}
}

// One whose command was stopped is taken off the screen, and one still waiting
// is shown in a window that opens later.
func TestAskGoesWithItsCommand(t *testing.T) {
	srv, _, _, dial, win := askServer(t)
	win.greetAsking()
	nc := dial()
	askThere(t, nc)
	q := win.next("the question", isType(protocol.TypeAsk))
	second := newTestClient(t, dial())
	second.greetAsking()
	if again := second.next("the question", isType(protocol.TypeAsk)); again.ID != q.ID {
		t.Errorf("the second window got %+v", again)
	}
	if srv.idle() {
		t.Error("InOut would update itself with a question up")
	}
	nc.Close()
	for _, w := range []*testClient{win, second} {
		if gone := w.next("the question to go", isType(protocol.TypeAsk)); gone.Open || gone.ID != q.ID {
			t.Errorf("got %+v", gone)
		}
	}
}

// What only the window may answer isn't a call any program can make.
func TestNoCallAnswersAQuestion(t *testing.T) {
	_, _, _, dial, win := askServer(t)
	win.greetAsking()
	reply := askThere(t, dial())
	q := win.next("the question", isType(protocol.TypeAsk))
	nc := dial()
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"}); err != nil {
		t.Fatal(err)
	}
	nc.SetReadDeadline(time.Now().Add(busy))
	if m, err := protocol.NewDecoder(nc).Next(); err != nil || m.Type != protocol.TypeError {
		t.Errorf("one that hasn't said hello got %+v, %v", m, err)
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "n"})
	if got := reply(); string(got.Data) != `"no"` {
		t.Errorf("it was answered %+v", got)
	}
}

// The user has pressed y in the Weekly suggestions tab already, so what that tab
// runs isn't asked about again. No other tab can say so.
func TestAskFromTheImprovementsTab(t *testing.T) {
	srv, ts, ids, _, _ := askServer(t)
	pid := ts.Get(ids["agent"]).Term.ProgramPID()
	if srv.answeredThere(pid, "improvements/improvements.tab") {
		t.Fatal("an agent's tab counts")
	}
	ts.update(ids["agent"], func(r *store.TabRecord) bool { r.Space = "improvements/improvements.tab"; return true })
	if !srv.answeredThere(pid, "improvements/improvements.tab") {
		t.Error("the Weekly suggestions tab doesn't count")
	}
	if srv.answeredThere(pid, "") || srv.answeredThere(1, "improvements/improvements.tab") {
		t.Error("something else counts")
	}
}

// No agent presses keys in a plugin's own tab: a y there is the user's.
func TestNobodyTypesInAPluginsTab(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "page")
	ts.update(ids["page"], func(r *store.TabRecord) bool { r.Space = "improvements/improvements.tab"; return true })
	if _, fail := opCall(t, srv, "send-tab", ids["harness"], map[string]any{"id": ids["page"], "text": "y"}); !strings.Contains(fail, "only the user types in") {
		t.Errorf("typing there gave %q", fail)
	}
}

// The first window's answer counts, and a second one's does nothing.
func TestAskTakesTheFirstAnswer(t *testing.T) {
	_, _, _, dial, win := askServer(t)
	win.greetAsking()
	second := newTestClient(t, dial())
	second.greetAsking()
	reply := askThere(t, dial())
	q := win.next("the question", isType(protocol.TypeAsk))
	second.next("the question", isType(protocol.TypeAsk))
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "n"})
	second.next("the question to go", isType(protocol.TypeAsk))
	second.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	if got := reply(); string(got.Data) != `"no"` {
		t.Errorf("it was answered %+v", got)
	}
}

// With no window, a command in a tab isn't sent to ask in its terminal, which
// an agent could be typing in.
func TestAskInATabNeedsAWindow(t *testing.T) {
	srv, ts, ids, _, _ := askServer(t)
	raw, _ := json.Marshal(questionArgs{Title: "Install Tally 0.1.0?", Yes: "install it"})
	answer, err := srv.ask(protocol.Message{Args: raw}, ts.Get(ids["agent"]).Term.ProgramPID(), nil)
	if err == nil || !strings.Contains(err.Error(), "open InOut's window") {
		t.Errorf("it was told %q, %v", answer, err)
	}
}

// The window has the whole text to show at a key. The desktop's notification and
// the server's log have none of it.
func TestAskKeepsTheWholeTextToTheWindow(t *testing.T) {
	const secret = "made-up-word"
	srv, _, ids, _, win := askServer(t)
	win.greetAsking()
	var logged logBuffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	set := srv.tabs.cfg()
	set.Notify = true
	srv.tabs.setSettings(set)
	srv.notify = func(title, text, _ string) { fmt.Fprintln(&logged, title, text) }
	srv.settingsFile = paths.Settings()
	raw, _ := json.Marshal(settingsAsked{Name: "plugins.tally.note", Value: value(secret)})
	done := make(chan error, 1)
	go func() {
		_, err := srv.settingsCall(ids["agent"], raw, func(q questionArgs) (string, error) {
			args, _ := json.Marshal(q)
			return srv.ask(protocol.Message{Args: args}, os.Getpid(), nil)
		})
		done <- err
	}()
	q := win.next("the question", isType(protocol.TypeAsk))
	if strings.Contains(q.Text+q.Name, secret) || !strings.Contains(q.Whole, secret) || !strings.Contains(q.Whole, "Asked by") {
		t.Errorf("the window has %+v", q)
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "n"})
	if err := <-done; err == nil {
		t.Error("it went ahead")
	}
	if got := logged.String(); strings.Contains(got, secret) || !strings.Contains(got, "InOut asks") {
		t.Errorf("the notification and log are: %s", got)
	}
}
