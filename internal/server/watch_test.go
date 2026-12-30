package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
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
		a := fmt.Sprintf("a%d", i)
		deliver(t, srv, id, a, "x", "s1", true)
		deliveryTo(t, c)
		var wg sync.WaitGroup
		var err string
		wg.Add(2)
		go func() { defer wg.Done(); c.conn.Close() }()
		go func() { defer wg.Done(); err = tryAck(srv, id, a, true) }()
		wg.Wait()
		if err != "" {
			t.Fatalf("round %d: the ack failed: %s", i, err)
		}
		eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
		hookGets(t, srv, tab, "s1", "")
	}
	eventually(t, 5*time.Second, "every claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == rounds })
}

// The same delivery queued again, as a plugin does when it has restarted and
// can't tell whether the first went, is never handed over twice: not while the
// watcher has it, nor once it has gone.
func TestTheSameDeliveryAgainIsNotHandedOverTwice(t *testing.T) {
	const onItsWay, gone = `{"queued":true,"watching":true}`, `{"queued":false,"watching":false}`
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	told := func(n int) map[string]any {
		t.Helper()
		eventually(t, 5*time.Second, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == n })
		return heard(msgs, "claude/delivered")[n-1]
	}
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	if got := deliver(t, srv, id, "a", "x", "s1", true); got != onItsWay {
		t.Fatalf("with the watcher: %s", got)
	}
	quiet(t, c)
	ack(t, srv, id, "a", true)
	told(1)
	if got := deliver(t, srv, id, "a", "x", "s1", true); got != gone {
		t.Fatalf("once it went: %s", got)
	}
	quiet(t, c)
	// The plugin may have been away when it went, so it is told again.
	if got := told(2); got["session"] != "s1" || got["event"] != "again" || fmt.Sprint(got["ids"]) != "[a]" {
		t.Fatalf("claude/delivered %v", got)
	}
	hookGets(t, srv, tab, "s1", "")

	deliver(t, srv, id, "b", "y", "s1", false)
	hookGets(t, srv, tab, "s1", "y")
	told(3)
	if got := deliver(t, srv, id, "b", "y", "s1", false); got != gone {
		t.Fatalf("once a hook took it: %s", got)
	}
	if got := told(4); got["session"] != "s1" || got["event"] != "again" {
		t.Fatalf("claude/delivered %v", got)
	}
	hookGets(t, srv, tab, "s1", "")

	// Under the same id, but not the same.
	deliver(t, srv, id, "b", "new", "s1", false)
	hookGets(t, srv, tab, "s1", "new")
}

// What Claude didn't take can be queued again.
func TestADeliveryHandedBackCanBeQueuedAgain(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	ack(t, srv, id, "a", false)
	deliver(t, srv, id, "a", "x", "s1", true)
	if d := deliveryTo(t, c); d["id"] != "a" {
		t.Fatalf("the watcher got %v", d)
	}
}

// Queued again after its watcher went, it is still the one that watcher had, so
// the late ack takes it out of the queue.
func TestLateAckAfterTheSameDeliveryIsQueuedAgain(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	c.conn.Close()
	eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
	deliver(t, srv, id, "a", "x", "s1", true)
	ack(t, srv, id, "a", true)
	hookGets(t, srv, tab, "s1", "")
}

// Queuing it again while a hook takes it: Claude is given it once.
func TestQueuingAgainRacingTheHook(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	for i := range 200 {
		x := delivery{Plugin: "fake", ID: fmt.Sprint(i), Text: "x", Session: "s1"}
		if _, _, err := srv.queueDelivery(id, x); err != nil {
			t.Fatal(err)
		}
		var first []delivery
		var wg sync.WaitGroup
		wg.Add(2)
		take := func() { defer wg.Done(); first, _ = srv.deliveries.take(id, "s1", false) }
		again := func() { defer wg.Done(); srv.queueDelivery(id, x) }
		if i%2 == 0 { // the last one started tends to run first
			take, again = again, take
		}
		go take()
		go again()
		wg.Wait()
		second, _ := srv.deliveries.take(id, "s1", false)
		if n := len(first) + len(second); n != 1 {
			t.Fatalf("round %d: handed over %d times", i, n)
		}
	}
}

// Queuing it again just as its watcher claims it, which is how an answer to a
// decision reaches Claude, while a hook looks for it too: Claude is given it once.
func TestQueuingAgainRacingTheClaim(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := claiming(t, srv, id)
	for i := range 200 {
		x := delivery{Plugin: "fake", ID: fmt.Sprint(i), Text: "x", Session: "s1", Visible: true}
		queue := func() {
			if _, _, err := srv.queueDelivery(id, x); err != nil {
				t.Error(err)
			}
			srv.feed(id)
		}
		var given atomic.Int32
		claim := func(token string) {
			if claimAs(srv, id, "s1", x.ID, token) == claimX {
				given.Add(1)
				if err := ackAs(srv, id, x.ID, token, true); err != "" {
					t.Error(err)
				}
			}
		}
		hook := func() {
			now, _ := srv.deliveries.take(id, "s1", false)
			given.Add(int32(len(now)))
		}
		queue()
		deliveryTo(t, c)
		var wg sync.WaitGroup
		at := []func(){queue, func() { claim("k" + x.ID) }, hook}
		for n := range at { // the last one started tends to run first
			wg.Go(at[(n+i)%len(at)])
		}
		wg.Wait()
		queue() // and once more, now that it went
		claim("again" + x.ID)
		hook()
		if n := given.Load(); n != 1 {
			t.Fatalf("round %d: given %d times", i, n)
		}
	}
	quiet(t, c)
}

// A watcher from before claims may give Claude what it has at any time, so none of
// that is said to be taken back.
func TestAWatcherThatDoesNotClaimHasGivenWhatItHas(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := watching(t, srv, id, "s1")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	if got := takeBack(t, srv, id, "a"); got != hadGiven {
		t.Fatalf("with the watcher: %s", got)
	}
	c.conn.Close()
	eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(id) })
	if got := takeBack(t, srv, id, "a"); got != hadGiven {
		t.Fatalf("once it went: %s", got)
	}
	deliver(t, srv, id, "b", "y", "s1", false)
	if got := takeBack(t, srv, id, "b"); got != tookBack {
		t.Fatalf("one no watcher had: %s", got)
	}
	hookGets(t, srv, tab, "s1", "x")
}

// claiming opens a watcher that claims.
func claiming(t *testing.T, srv *Server, tab string) *testClient {
	t.Helper()
	callsFrom(t, srv.tabs.Get(tab).Term.ProgramPID())
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeCall, ID: "w", Op: "deliveries-watch", Caller: tab, Args: json.RawMessage(`{"session":"s1","claims":true}`)})
	c.next("watching", isType("watching"))
	return c
}

// claimAs is what a claim by session s1's watcher is answered.
func claimAs(srv *Server, tab, session, id, token string) string {
	args, _ := json.Marshal(map[string]string{"session": session, "plugin": "fake", "id": id, "token": token})
	r := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "deliveries-claim", Caller: tab, Args: args})
	return string(r.Data) + r.Error
}

// ackAs is the error of an ack of the claim token, "" for none.
func ackAs(srv *Server, tab, id, token string, went bool) string {
	args, _ := json.Marshal(map[string]any{"id": id, "plugin": "fake", "went": went, "token": token})
	return srv.call(protocol.Message{Type: protocol.TypeCall, Op: "deliveries-ack", Caller: tab, Args: args}).Error
}

const (
	noClaim = `{"claimed":false}`
	claimX  = `{"claimed":true,"text":"x"}`
)

// Only the tab's own watcher, for the session there now, can claim, and only once.
func TestClaim(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := claiming(t, srv, id)
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	for _, x := range []struct{ session, id, token, want string }{
		{"s2", "a", "k0", noClaim},
		{"s1", "b", "k0", noClaim},
		{"s1", "a", "k1", claimX},
		{"s1", "a", "k1", claimX}, // it missed the answer
		{"s1", "a", "k2", noClaim},
	} {
		if got := claimAs(srv, id, x.session, x.id, x.token); got != x.want {
			t.Errorf("%+v: %s", x, got)
		}
	}
	if got := takeBack(t, srv, id, "a"); got != hadGiven {
		t.Errorf("taking it back once claimed: %s", got)
	}
	if got := claimAs(srv, id, "", "a", "k"); !strings.Contains(got, "give a session") {
		t.Errorf("no session: %s", got)
	}
}

// What was claimed never goes back in the queue, whatever becomes of the watcher.
func TestAClaimOutlivesItsWatcher(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := claiming(t, srv, id)
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	claimAs(srv, id, "s1", "a", "k")
	c2 := claiming(t, srv, id)
	quiet(t, c2)
	if got := claimAs(srv, id, "s1", "a", "k2"); got != noClaim {
		t.Errorf("the next watcher: %s", got)
	}
	c2.conn.Close()
	eventually(t, busy, "the watcher to go", func() bool { return !srv.watchers.has(id) })
	hookGets(t, srv, tab, "s1", "")
	if got := takeBack(t, srv, id, "a"); got != hadGiven {
		t.Errorf("taking it back: %s", got)
	}
	if got := deliver(t, srv, id, "a", "x", "s1", true); got != withMod {
		t.Errorf("queued again: %s", got)
	}
	if err := ackAs(srv, id, "a", "k", true); err != "" {
		t.Error(err)
	}
	eventually(t, busy, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
}

// An ack that comes twice, its answer lost, doesn't settle what came after.
func TestAnAckSettlesItsOwnClaim(t *testing.T) {
	for _, went := range []bool{true, false} {
		srv, tab, msgs, _ := watchTab(t, "s1")
		id := tab.Record.ID
		c := claiming(t, srv, id)
		deliver(t, srv, id, "a", "x", "s1", true)
		deliveryTo(t, c)
		claimAs(srv, id, "s1", "a", "k")
		deliver(t, srv, id, "a", "y", "s1", true)
		deliveryTo(t, c)
		for range 2 {
			if err := ackAs(srv, id, "a", "k", went); err != "" {
				t.Errorf("went %v: %s", went, err)
			}
		}
		if got := claimAs(srv, id, "s1", "a", "k2"); !strings.HasPrefix(got, `{"claimed":true,"text":"y"`) {
			t.Errorf("went %v: the one after: %s", went, got)
		}
		what := map[bool]string{true: "claude/delivered", false: "claude/undelivered"}[went]
		eventually(t, busy, what, func() bool { return len(heard(msgs, what)) == 1 })
	}
}

// An entry set back to what Claude had last isn't given again, and the change
// that waited is dropped. Set back to what it had before that, it is.
func TestAnEntrySetBack(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	deliver(t, srv, id, "a", "one", "s1", false)
	hookGets(t, srv, tab, "s1", "one")
	deliver(t, srv, id, "a", "two", "s1", false)
	if got := deliver(t, srv, id, "a", "one", "s1", false); got != hadItReply {
		t.Fatal(got)
	}
	hookGets(t, srv, tab, "s1", "")
	deliver(t, srv, id, "a", "two", "s1", false)
	hookGets(t, srv, tab, "s1", "two")
	deliver(t, srv, id, "a", "one", "s1", false)
	hookGets(t, srv, tab, "s1", "one")
}

// A claim whose ack never comes counts as gone to Claude, after a while or when
// the tab closes.
func TestAClaimNeverAcked(t *testing.T) {
	old := claimWait
	t.Cleanup(func() { claimWait = old })
	for _, closes := range []bool{false, true} {
		claimWait = time.Hour
		if !closes {
			claimWait = 50 * time.Millisecond
		}
		srv, tab, msgs, _ := watchTab(t, "s1")
		id := tab.Record.ID
		c := claiming(t, srv, id)
		deliver(t, srv, id, "a", "x", "s1", true)
		deliveryTo(t, c)
		claimAs(srv, id, "s1", "a", "k")
		if closes {
			srv.tabs.Close(id)
		}
		eventually(t, busy, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
		if n := len(heard(msgs, "claude/undelivered")); n != 0 {
			t.Errorf("closes %v: %d undelivered", closes, n)
		}
		srv.watchers.mu.Lock()
		if n := len(srv.watchers.claims); closes && n != 0 {
			t.Errorf("%d claims kept for a closed tab", n)
		}
		srv.watchers.mu.Unlock()
	}
}

// A session on its way to sleep can't claim. If it stays awake it is sent it again.
func TestClaimWhileFallingAsleep(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := claiming(t, srv, id)
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	// It stays awake after all, just as the claim has seen that it won't.
	srv.setWakeFact(id, func(f *wakeFacts) { f.Sleeping = true })
	srv.watchers.mu.Lock()
	got := make(chan string)
	go func() { got <- claimAs(srv, id, "s1", "a", "k") }()
	time.Sleep(100 * time.Millisecond)
	srv.setWakeFact(id, func(f *wakeFacts) { f.Sleeping = false })
	srv.watchers.mu.Unlock()
	if got := <-got; got == claimX {
		t.Skip("the claim came after")
	}
	deliveryTo(t, c)
	if got := claimAs(srv, id, "s1", "a", "k2"); got != claimX {
		t.Fatal(got)
	}
}

// A new watcher for the same session is sent again what the old one hadn't
// claimed, so its mod can hold it twice. However the claims fall, one has it.
func TestTheSameLineFromTwoWatchersIsClaimedOnce(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := claiming(t, srv, id)
	for i := range 20 {
		did := fmt.Sprint(i)
		deliver(t, srv, id, did, "x", "s1", true)
		deliveryTo(t, c)
		next := claiming(t, srv, id)
		deliveryTo(t, next)
		c = next
		got := make([]string, 2)
		var wg sync.WaitGroup
		for n := range got {
			wg.Add(1)
			go func() { defer wg.Done(); got[n] = claimAs(srv, id, "s1", did, fmt.Sprintf("k%d-%d", i, n)) }()
		}
		wg.Wait()
		slices.Sort(got)
		if want := []string{noClaim, claimX}; !slices.Equal(got, want) {
			t.Fatalf("round %d: %v", i, got)
		}
	}
}

// Two claims under one id both succeed when the plugin changed the text between
// them, and each gets its own text.
func TestAChangeAfterAClaimIsClaimedToo(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	c := claiming(t, srv, id)
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, c)
	if got := claimAs(srv, id, "s1", "a", "k1"); got != claimX {
		t.Fatal(got)
	}
	deliver(t, srv, id, "a", "y", "s1", true)
	c2 := claiming(t, srv, id) // is sent the change, and not what was claimed
	if d := deliveryTo(t, c2); d["text"] != "y" {
		t.Fatalf("the new watcher got %v", d)
	}
	quiet(t, c2)
	if got := claimAs(srv, id, "s1", "a", "k2"); !strings.HasPrefix(got, `{"claimed":true,"text":"y"`) {
		t.Fatal(got)
	}
	if got := claimAs(srv, id, "s1", "a", "k3"); got != noClaim {
		t.Fatal(got)
	}
}

// InOut forgets its claims when it restarts, and the plugin queues the delivery
// again before the watcher is back: no hook gives Claude what may be going in.
func TestHooksLeaveVisibleOnesToTheWatchersAfterARestart(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	srv.watchersBack = time.Now().Add(time.Hour)
	deliver(t, srv, id, "a", "x", "s1", true)
	deliver(t, srv, id, "b", "hidden", "s1", false)
	hookGets(t, srv, tab, "s1", "hidden")
	deliveryTo(t, claiming(t, srv, id))
	if got := claimAs(srv, id, "s1", "a", "k"); got != claimX {
		t.Fatal(got)
	}
}

// An ack after the claim was counted as gone is taken, and settles nothing else.
func TestALateAckOfAClaim(t *testing.T) {
	old := claimWait
	claimWait = 50 * time.Millisecond
	t.Cleanup(func() { claimWait = old })
	for _, went := range []bool{true, false} {
		srv, tab, msgs, _ := watchTab(t, "s1")
		id := tab.Record.ID
		c := claiming(t, srv, id)
		deliver(t, srv, id, "a", "x", "s1", true)
		deliveryTo(t, c)
		claimAs(srv, id, "s1", "a", "k")
		eventually(t, busy, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
		deliver(t, srv, id, "a", "y", "s1", true)
		deliveryTo(t, c)
		if err := ackAs(srv, id, "a", "k", went); err != "" {
			t.Errorf("went %v: %s", went, err)
		}
		if got := claimAs(srv, id, "s1", "a", "k2"); !strings.HasPrefix(got, `{"claimed":true,"text":"y"`) {
			t.Errorf("went %v: the one after: %s", went, got)
		}
	}
}

// What is queued as InOut starts may be with Claude already, so it is never said
// to be taken back, before its watcher is there or after.
func TestTakingBackAfterARestart(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	srv.watchersBack = time.Now().Add(time.Hour)
	deliver(t, srv, id, "a", "x", "s1", true)
	if got := takeBack(t, srv, id, "a"); got != hadGiven {
		t.Errorf("before its watcher is back: %s", got)
	}
	srv.watchersBack = time.Time{}
	deliver(t, srv, id, "a", "x", "s1", true)
	c := claiming(t, srv, id)
	deliveryTo(t, c)
	if got := takeBack(t, srv, id, "a"); got != hadGiven {
		t.Errorf("with its watcher: %s", got)
	}
	if got := claimAs(srv, id, "s1", "a", "k"); got != claimX {
		t.Errorf("it doesn't go: %s", got)
	}
}

// A claim says when Claude had another text under the id last, from a hook too.
func TestAClaimSaysItChanged(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	deliver(t, srv, id, "a", "two", "s1", true)
	hookGets(t, srv, tab, "s1", "two")
	deliver(t, srv, id, "a", "x", "s1", true)
	deliveryTo(t, claiming(t, srv, id))
	for range 2 {
		if got := claimAs(srv, id, "s1", "a", "k"); got != `{"claimed":true,"text":"x","changed":true}` {
			t.Error(got)
		}
	}
}

func TestAStartWaitsForTheWatchers(t *testing.T) {
	setup(t)
	var srv *Server
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = run(ctx, paths.Socket(), testSettings, "test", func(s *Server) { srv = s })
	}()
	c := dial(t)
	c.hello()
	stop()
	<-done
	if d := time.Until(srv.watchersBack); d <= 0 || d > watcherWait {
		t.Errorf("watchers are waited for %v more", d)
	}
}
