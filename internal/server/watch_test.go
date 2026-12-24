package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// watchTab is hookTab with the tab's Claude session recorded as session.
func watchTab(t *testing.T, session string) (srv *Server, tab *Tab, msgs, dir string) {
	t.Helper()
	srv, tab, msgs, dir = hookTab(t)
	srv.tabs.update(tab.Record.ID, func(rec *store.TabRecord) bool { rec.ClaudeSession = session; return true })
	return srv, tab, msgs, dir
}

// watchFrom opens a deliveries-watch connection for tab and session.
func watchFrom(t *testing.T, srv *Server, tab, session string) *testClient {
	t.Helper()
	if tab := srv.tabs.Get(tab); tab != nil && tab.Term != nil {
		callsFrom(t, tab.Term.ProgramPID())
	}
	c := pipeClient(t, srv)
	args, _ := json.Marshal(map[string]string{"session": session})
	c.send(protocol.Message{Type: protocol.TypeCall, ID: "w", Op: "deliveries-watch", Caller: tab, Args: args})
	return c
}

// watching opens a watcher and waits for it to say it is watching.
func watching(t *testing.T, srv *Server, tab, session string) *testClient {
	t.Helper()
	c := watchFrom(t, srv, tab, session)
	c.next("watching", isType("watching"))
	return c
}

// deliver calls claude/deliver as the fake plugin and returns its reply.
func deliver(t *testing.T, srv *Server, tab, id, text, session string, visible bool) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"tab": tab, "id": id, "text": text, "session": session, "visible": visible})
	out, err := srv.pluginMethods["claude/deliver"](plugin.Caller{Plugin: "fake"}, raw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// deliveryTo is the next delivery the watcher is sent, within a second.
func deliveryTo(t *testing.T, c *testClient) map[string]string {
	t.Helper()
	select {
	case m, ok := <-c.msgs:
		if !ok {
			t.Fatal("the watcher was closed")
		}
		if m.Type != "delivery" {
			t.Fatalf("the watcher was sent %+v", m)
		}
		var d map[string]string
		if err := json.Unmarshal(m.Data, &d); err != nil {
			t.Fatal(err)
		}
		return d
	case <-time.After(time.Second):
		t.Fatal("no delivery within a second")
	}
	return nil
}

// quiet checks the watcher is sent nothing for a moment.
func quiet(t *testing.T, c *testClient) {
	t.Helper()
	select {
	case m, ok := <-c.msgs:
		if ok {
			t.Fatalf("the watcher was sent %+v", m)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

// closedBy waits for the server to close the watcher's connection.
func closedBy(t *testing.T, c *testClient) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-c.msgs:
			if !ok {
				return
			}
		case <-timeout:
			t.Fatal("the connection wasn't closed")
		}
	}
}

func ack(t *testing.T, srv *Server, tab, id string, went bool) {
	t.Helper()
	if err := tryAck(srv, tab, id, went); err != "" {
		t.Fatalf("deliveries-ack: %s", err)
	}
}

// tryAck is ack's error, "" when it answered {}.
func tryAck(srv *Server, tab, id string, went bool) string {
	args, _ := json.Marshal(map[string]any{"id": id, "plugin": "fake", "went": went})
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "deliveries-ack", Caller: tab, Args: args})
	if reply.Error != "" || string(reply.Data) != "{}" {
		return fmt.Sprintf("%s %s", reply.Data, reply.Error)
	}
	return ""
}

// toldWhy waits for the error a watcher is sent before it is closed, and
// for the close.
func toldWhy(t *testing.T, c *testClient) string {
	t.Helper()
	m := c.next("the error", isType(protocol.TypeError))
	closedBy(t, c)
	return m.Text
}

// hookGets checks a PostToolUse hook for session hands over want.
func hookGets(t *testing.T, srv *Server, tab *Tab, session, want string) {
	t.Helper()
	a := hookReply(t, srv, tab.Record.ID, tab.Term.ProgramPID(), claude.Event{Name: "PostToolUse", SessionID: session})
	if a.Context != want {
		t.Fatalf("the hook got %q, want %q", a.Context, want)
	}
}

func TestVisibleDeliveryGoesToTheWatcherAtOnce(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	if got := deliver(t, srv, id, "early", "x", "s1", true); got != `{"queued":true,"watching":false}` {
		t.Fatalf("with no watcher the reply was %s", got)
	}
	hookGets(t, srv, tab, "s1", "x")
	c := watching(t, srv, id, "s1")
	if got := deliver(t, srv, id, "a", "x", "s1", true); got != `{"queued":true,"watching":true}` {
		t.Fatalf("the reply was %s", got)
	}
	if d := deliveryTo(t, c); d["id"] != "a" || d["plugin"] != "fake" || d["text"] != "x" {
		t.Fatalf("the watcher got %v", d)
	}
	hookGets(t, srv, tab, "s1", "")
	// Only the early one went by hook.
	time.Sleep(100 * time.Millisecond)
	if got := heard(msgs, "claude/delivered"); len(got) != 1 || fmt.Sprint(got[0]["ids"]) != "[early]" {
		t.Fatalf("claude/delivered %v", got)
	}
}

func TestAckWentSendsDelivered(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	ack(t, srv, id, "a", true)
	eventually(t, 5*time.Second, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
	got := heard(msgs, "claude/delivered")[0]
	if got["tab"] != id || got["session"] != "s1" || got["event"] != "prompt" || fmt.Sprint(got["ids"]) != "[a]" {
		t.Fatalf("claude/delivered %v", got)
	}
}

func TestAckBackSendsUndelivered(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	ack(t, srv, id, "a", false)
	eventually(t, 5*time.Second, "claude/undelivered", func() bool { return len(heard(msgs, "claude/undelivered")) == 1 })
	got := heard(msgs, "claude/undelivered")[0]
	if got["tab"] != id || got["reason"] != "dropped" || fmt.Sprint(got["ids"]) != "[a]" {
		t.Fatalf("claude/undelivered %v", got)
	}
	// Dropped means gone: no hook gets it either.
	hookGets(t, srv, tab, "s1", "")
}

func TestHiddenDeliveryWaitsForAHook(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	if got := deliver(t, srv, id, "a", "x", "s1", false); got != `{"queued":true,"watching":false}` {
		t.Fatalf("the reply was %s", got)
	}
	quiet(t, c)
	hookGets(t, srv, tab, "s1", "x")
}

func TestNoWatcherMeansHookRoute(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	deliver(t, srv, tab.Record.ID, "a", "x", "s1", true)
	hookGets(t, srv, tab, "s1", "x")
}

func TestWatcherGoneFallsBackToHooks(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	c.conn.Close()
	eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
	if got := deliver(t, srv, id, "a", "x", "s1", true); got != `{"queued":true,"watching":false}` {
		t.Fatalf("the reply was %s", got)
	}
	hookGets(t, srv, tab, "s1", "x")
}

func TestDeliveryQueuedBeforeWatcherIsSentWhenItConnects(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	deliver(t, srv, id, "hidden", "h", "s1", false)
	deliver(t, srv, id, "a", "x", "s1", true)
	c := watching(t, srv, id, "s1")
	if d := deliveryTo(t, c); d["id"] != "a" {
		t.Fatalf("the watcher got %v", d)
	}
	quiet(t, c)
	hookGets(t, srv, tab, "s1", "h")
}

func TestWatcherForAnOldSessionGetsNothing(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s2")
	id := tab.Record.ID
	c := watchFrom(t, srv, id, "s1")
	m := c.next("the refusal", func(protocol.Message) bool { return true })
	if m.Type != protocol.TypeError || !strings.HasPrefix(m.Text, watchNotCurrent) {
		t.Fatalf("the old session's watcher was sent %+v", m)
	}
	closedBy(t, c)
	if got := deliver(t, srv, id, "a", "x", "s2", true); got != `{"queued":true,"watching":false}` {
		t.Fatalf("the reply was %s", got)
	}
	hookGets(t, srv, tab, "s2", "x")
}

func TestNewWatcherReplacesTheOld(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	first := watching(t, srv, id, "s1")
	second := watching(t, srv, id, "s1")
	if why := toldWhy(t, first); why != watchReplaced {
		t.Fatalf("the old watcher was told %q", why)
	}
	deliver(t, srv, id, "a", "x", "s1", true)
	if d := deliveryTo(t, second); d["id"] != "a" {
		t.Fatalf("the new watcher got %v", d)
	}
}

func TestUnackedDeliveryComesBackWhenTheWatcherGoes(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	c.conn.Close()
	eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
	hookGets(t, srv, tab, "s1", "x")
	hookGets(t, srv, tab, "s1", "")
	eventually(t, 5*time.Second, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
	if got := heard(msgs, "claude/delivered")[0]; got["event"] != "postToolUse" {
		t.Fatalf("claude/delivered %v", got)
	}
}

func TestDeliveryToAFloatGoesToItsOwnersWatcher(t *testing.T) {
	srv, tab, _, dir := watchTab(t, "s1")
	id := tab.Record.ID
	float, err := ownedShell(srv.tabs, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := watching(t, srv, id, "s1")
	if got := deliver(t, srv, float.Record.ID, "a", "x", "s1", true); got != `{"queued":true,"watching":true}` {
		t.Fatalf("the reply was %s", got)
	}
	if d := deliveryTo(t, c); d["id"] != "a" {
		t.Fatalf("the watcher got %v", d)
	}
}

func TestLateAckAfterTheWatcherWent(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	c.conn.Close()
	eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
	ack(t, srv, id, "a", true)
	eventually(t, 5*time.Second, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
	if got := heard(msgs, "claude/delivered")[0]; got["event"] != "prompt" || got["session"] != "s1" {
		t.Fatalf("claude/delivered %v", got)
	}
	hookGets(t, srv, tab, "s1", "")
}

// An ack only takes back what a watcher had: not a hidden delivery, nor a
// new one reusing the id.
func TestAckLeavesWhatNoWatcherHad(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	deliver(t, srv, id, "a", "x", "s1", false)
	if err := tryAck(srv, id, "a", true); err == "" {
		t.Fatal("an ack took a hidden delivery")
	}
	hookGets(t, srv, tab, "s1", "x")

	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "b", "y", "s1", true)
	deliveryTo(t, c)
	c.conn.Close()
	eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
	deliver(t, srv, id, "b", "fresh", "s1", true) // replaces the one put back
	if err := tryAck(srv, id, "b", true); err == "" {
		t.Fatal("an ack took a fresh delivery")
	}
	hookGets(t, srv, tab, "s1", "fresh")
}

func TestReplacementIsSentWhatTheOldHadNotAcked(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	first := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, first)
	second := watching(t, srv, id, "s1")
	if d := deliveryTo(t, second); d["id"] != "a" {
		t.Fatalf("the new watcher got %v", d)
	}
	quiet(t, second)
	ack(t, srv, id, "a", true)
	hookGets(t, srv, tab, "s1", "")
}

func TestTabClosingWithUnackedDeliveries(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	srv.tabs.Close(id)
	if why := toldWhy(t, c); !strings.HasPrefix(why, watchNotCurrent) {
		t.Fatalf("the watcher was told %q", why)
	}
	eventually(t, 5*time.Second, "claude/undelivered", func() bool { return len(heard(msgs, "claude/undelivered")) == 1 })
	if got := heard(msgs, "claude/undelivered")[0]; got["reason"] != "closed" || fmt.Sprint(got["ids"]) != "[a]" {
		t.Fatalf("claude/undelivered %v", got)
	}
}

func TestWatcherBeforeAnySessionGoesWhenAnotherIsRecorded(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	srv.tabs.update(id, func(rec *store.TabRecord) bool { rec.ClaudeSession = "s2"; return true })
	if got := deliver(t, srv, id, "a", "x", "", true); got != `{"queued":true,"watching":false}` {
		t.Fatalf("the reply was %s", got)
	}
	if why := toldWhy(t, c); !strings.HasPrefix(why, watchNotCurrent) {
		t.Fatalf("the watcher was told %q", why)
	}
	hookGets(t, srv, tab, "s2", "x")
}

// An ack racing the watcher's going: either way the plugin hears once and
// no hook hands the text over again.
func TestAckRacingTheWatcherGoing(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	const rounds = 20
	for i := range rounds {
		c := watching(t, srv, id, "s1")
		deliver(t, srv, id, "a", "x", "s1", true)
		deliveryTo(t, c)
		var wg sync.WaitGroup
		var err string
		wg.Add(2)
		go func() { defer wg.Done(); c.conn.Close() }()
		go func() { defer wg.Done(); err = tryAck(srv, id, "a", true) }()
		wg.Wait()
		if err != "" {
			t.Fatalf("round %d: the ack failed: %s", i, err)
		}
		eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
		hookGets(t, srv, tab, "s1", "")
	}
	eventually(t, 5*time.Second, "every claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == rounds })
}
