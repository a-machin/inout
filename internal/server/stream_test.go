package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claudeplugin"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// takeStreams has srv take streams, from any program when anyone is set.
func takeStreams(t *testing.T, srv *Server, anyone bool) net.Listener {
	t.Helper()
	if anyone {
		srv.mayStream = func(net.Conn, string) error { return nil }
	}
	ln := srv.listenForStreams(paths.Socket())
	if ln == nil {
		t.Fatal("no socket for streams")
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

// testStream is a stream as the mod has it. lines is closed when it ends.
type testStream struct {
	conn  net.Conn
	lines chan string
}

func openStream(t *testing.T, tab, session string) *testStream {
	t.Helper()
	conn, err := net.Dial("unix", streamSocket(paths.Socket()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	fmt.Fprintf(conn, "GET /deliveries?tab=%s&session=%s HTTP/1.1\r\nHost: inout\r\nAccept: */*\r\n\r\n", tab, session)
	st := &testStream{conn, make(chan string, 64)}
	go func() {
		defer close(st.lines)
		body := false
		for sc := bufio.NewScanner(conn); sc.Scan(); {
			switch {
			case body:
				st.lines <- sc.Text()
			case sc.Text() == "":
				body = true
			}
		}
	}()
	return st
}

// says checks the next line is want, "" for the stream's end.
func (st *testStream) says(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-st.lines:
		if got != want {
			t.Fatalf("the stream said %q, want %q", got, want)
		}
	case <-time.After(busy):
		t.Fatalf("the stream never said %q", want)
	}
}

func line(id, text string) string {
	b, _ := json.Marshal(map[string]string{"id": id, "plugin": "fake", "text": text})
	return string(b)
}

const (
	saysWatching = `{"watching":true}`
	saysRenew    = `{"end":"renew"}`
	claimed      = `{"claimed":true,"text":%q}`
)

// A stream is a watcher that claims: what is sent comes as a line, is given once,
// and goes back for a hook when the stream closes first.
func TestAStreamIsAWatcher(t *testing.T) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	takeStreams(t, srv, true)
	deliver(t, srv, id, "d0", "before it opened", "s1", true)
	st := openStream(t, id, "s1")
	st.says(t, saysWatching)
	st.says(t, line("d0", "before it opened"))
	if got := deliver(t, srv, id, "d1", "two\nlines", "s1", true); got != withMod {
		t.Fatalf("queued as %s", got)
	}
	st.says(t, line("d1", "two\nlines"))
	if got := claimAs(srv, id, "s1", "d1", "t1"); got != fmt.Sprintf(claimed, "two\nlines") {
		t.Fatalf("claimed %s", got)
	}
	if got := claimAs(srv, id, "s1", "d1", "t2"); got != `{"claimed":false}` {
		t.Fatalf("claimed twice: %s", got)
	}
	ackAs(srv, id, "d1", "t1", true)
	eventually(t, busy, "the plugin to be told", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
	st.conn.Close()
	eventually(t, busy, "the stream to go", func() bool { return !srv.watchers.has(id) })
	hookGets(t, srv, tab, "s1", "before it opened")
}

// Each way a stream ends for good, or before it has begun.
func TestHowAStreamEnds(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	takeStreams(t, srv, true)
	old := openStream(t, id, "s1")
	old.says(t, saysWatching)
	wrong := openStream(t, id, "s0")
	wrong.says(t, `{"end":"not current"}`)
	wrong.says(t, "")
	st := openStream(t, id, "s1")
	st.says(t, saysWatching)
	old.says(t, `{"end":"replaced"}`)
	old.says(t, "")
	// A process takes over from a stream too, and a stream from a process.
	c := watching(t, srv, id, "s1")
	st.says(t, `{"end":"replaced"}`)
	st = openStream(t, id, "s1")
	st.says(t, saysWatching)
	if got := toldWhy(t, c); got != watchReplaced {
		t.Fatalf("the process was told %q", got)
	}
	srv.tabs.update(id, func(r *store.TabRecord) bool { r.ClaudeSession = "s2"; return true })
	deliver(t, srv, id, "d1", "for the new one", "", true)
	st.says(t, `{"end":"not current"}`)
	st.says(t, "")
	nobody := openStream(t, "nothing", "s1")
	nobody.says(t, `{"end":"refused","why":"no tab has the id nothing"}`)
	if srv.watchers.has(id) {
		t.Error("the tab still has a watcher")
	}
}

// What isn't a request for deliveries is refused, and one that never comes isn't
// waited for.
func TestARequestThatIsntForDeliveries(t *testing.T) {
	was := streamRequest
	streamRequest = 50 * time.Millisecond
	t.Cleanup(func() { streamRequest = was })
	srv, _, _, _ := watchTab(t, "s1")
	takeStreams(t, srv, true)
	for _, ask := range []string{"POST /deliveries?tab=a&session=b HTTP/1.1\r\n\r\n", "GET /other HTTP/1.1\r\n\r\n", "nonsense\r\n\r\n",
		"GET /" + strings.Repeat("x", 5000), ""} {
		conn, err := net.Dial("unix", streamSocket(paths.Socket()))
		if err != nil {
			t.Fatal(err)
		}
		conn.Write([]byte(ask))
		conn.SetReadDeadline(time.Now().Add(busy))
		first, err := bufio.NewReader(conn).ReadString('\n')
		if first != "HTTP/1.1 404 Not Found\r\n" {
			t.Errorf("%.40q was answered %q, %v", ask, first, err)
		}
		conn.Close()
	}
}

// shortStreams has a stream renewed as soon as most bytes have gone, and its
// place kept for place.
func shortStreams(t *testing.T, most int, place time.Duration) {
	wasMost, wasPlace := streamMost, streamPlace
	streamMost, streamPlace = most, place
	t.Cleanup(func() { streamMost, streamPlace = wasMost, wasPlace })
}

// Across a renewal nothing is lost, taken by a hook or given twice: one sent just
// before it, the one there was no room for, and one queued during it.
func TestARenewalKeepsTheSessionsPlace(t *testing.T) {
	shortStreams(t, 150, time.Hour)
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	takeStreams(t, srv, true)
	st := openStream(t, id, "s1")
	st.says(t, saysWatching)
	deliver(t, srv, id, "d1", "just before", "s1", true)
	st.says(t, line("d1", "just before"))
	big := strings.Repeat("x", 100)
	if got := deliver(t, srv, id, "d2", big, "s1", true); got != withMod {
		t.Fatalf("queued as %s", got)
	}
	st.says(t, saysRenew)
	st.says(t, "")
	deliver(t, srv, id, "d3", "during", "s1", true)
	hookGets(t, srv, tab, "s1", "")
	// One listed before the renewal can be claimed in the middle of it.
	if got := claimAs(srv, id, "s1", "d1", "t1"); got != fmt.Sprintf(claimed, "just before") {
		t.Fatalf("claimed %s", got)
	}
	streamMost = 2 << 20
	st = openStream(t, id, "s1")
	st.says(t, saysWatching)
	st.says(t, line("d2", big))
	st.says(t, line("d3", "during"))
	for i, d := range []struct{ id, text string }{{"d2", big}, {"d3", "during"}} {
		if got := claimAs(srv, id, "s1", d.id, fmt.Sprint("n", i)); got != fmt.Sprintf(claimed, d.text) {
			t.Errorf("%s claimed %s", d.id, got)
		}
		if got := claimAs(srv, id, "s1", d.id, fmt.Sprint("m", i)); got != `{"claimed":false}` {
			t.Errorf("%s claimed twice: %s", d.id, got)
		}
	}
	hookGets(t, srv, tab, "s1", "")
}

// A new watcher for the same session is sent what the old one had, with no moment
// in which a hook could take it: hooks ask all the while.
func TestAHookDuringAHandoverGetsNothing(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	takeStreams(t, srv, true)
	st := openStream(t, id, "s1")
	st.says(t, saysWatching)
	deliver(t, srv, id, "d1", "a prompt", "s1", true)
	st.says(t, line("d1", "a prompt"))
	stop, took := make(chan struct{}), make(chan string, 1)
	go func() {
		for {
			select {
			case <-stop:
				took <- ""
				return
			default:
			}
			if now, _ := srv.deliveries.take(id, "s1", false); len(now) > 0 {
				took <- now[0].Text
				return
			}
		}
	}()
	for range 200 {
		st = openStream(t, id, "s1")
		st.says(t, saysWatching)
		if len(took) > 0 {
			break
		}
		st.says(t, line("d1", "a prompt"))
	}
	close(stop)
	if got := <-took; got != "" {
		t.Errorf("a hook got %q", got)
	}
}

// A renewal nobody follows up gives the place up, for a hook to take what waits.
func TestARenewalNobodyFollowsUp(t *testing.T) {
	shortStreams(t, 60, 100*time.Millisecond)
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	takeStreams(t, srv, true)
	st := openStream(t, id, "s1")
	st.says(t, saysWatching)
	deliver(t, srv, id, "d1", strings.Repeat("y", 60), "s1", true)
	st.says(t, saysRenew)
	eventually(t, busy, "its place to be given up", func() bool { return !srv.watchers.has(id) })
	hookGets(t, srv, tab, "s1", strings.Repeat("y", 60))
}

// Streams end by themselves before Claude Code ends them, and not all at once.
func TestStreamsAreRenewedInTime(t *testing.T) {
	if longest := streamFor + streamSpread; longest > 9*time.Minute+30*time.Second || streamSpread < 30*time.Second {
		t.Errorf("a stream lasts up to %v, spread over %v; Claude Code ends one at 10 minutes", longest, streamSpread)
	}
	if streamMost+6*deliverBytes > 4<<20 {
		t.Errorf("a stream may write %d bytes and a delivery more; Claude Code ends one at 4 MB", streamMost)
	}
	wasFor, wasSpread := streamFor, streamSpread
	streamFor, streamSpread = 0, 50*time.Millisecond
	t.Cleanup(func() { streamFor, streamSpread = wasFor, wasSpread })
	srv, tab, _, _ := watchTab(t, "s1")
	takeStreams(t, srv, true)
	st := openStream(t, tab.Record.ID, "s1")
	st.says(t, saysWatching)
	st.says(t, saysRenew)
	st.says(t, "")
}

// A session that doesn't read what it's sent holds up nothing else, and is cut off.
func TestAStreamNobodyReads(t *testing.T) {
	was := streamWrite
	streamWrite = 200 * time.Millisecond
	t.Cleanup(func() { streamWrite = was })
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	takeStreams(t, srv, true)
	conn, err := net.Dial("unix", streamSocket(paths.Socket()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /deliveries?tab=%s&session=s1 HTTP/1.1\r\n\r\n", id)
	eventually(t, busy, "the stream", func() bool { return srv.watchers.has(id) })
	text := strings.Repeat("z", 60<<10)
	within(t, "queuing it", func() { deliver(t, srv, id, "d1", text, "s1", true) })
	eventually(t, busy, "it to be cut off", func() bool { return !srv.watchers.has(id) })
	hookGets(t, srv, tab, "s1", text)
}

// Only a program running in the tab may have its deliveries, whatever it says.
func TestOnlyTheTabsOwnProgramStreams(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl isn't installed")
	}
	srv, tab, _, dir := watchTab(t, "s1")
	takeStreams(t, srv, false)
	st := openStream(t, tab.Record.ID, "s1")
	if got := <-st.lines; !strings.HasPrefix(got, `{"end":"refused","why":"InOut can't`) { // from the test itself
		t.Fatalf("a program in no tab was told %q", got)
	}
	st.says(t, "")
	if srv.watchers.has(tab.Record.ID) {
		t.Fatal("it was made the tab's watcher")
	}
	run := filepath.Join(dir, "ask")
	if err := os.WriteFile(run, []byte("#!/bin/sh\ncurl -sN --unix-socket \"$1\" \"http://inout/deliveries?tab=${2:-$INOUT_TAB_ID}&session=s1\" >\"$3\"\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := func(name, as string) string {
		out := filepath.Join(dir, name)
		own, err := srv.tabs.New("command", dir, "", []string{run, streamSocket(paths.Socket()), as, out})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { srv.tabs.Close(own.Record.ID) })
		var b []byte
		eventually(t, busy, "an answer", func() bool { b, _ = os.ReadFile(out); return len(b) > 0 })
		return string(b)
	}
	if s := got("other", tab.Record.ID); !strings.Contains(s, "it came from a program running in tab") {
		t.Errorf("another tab's program was told %q", s)
	}
	if s := got("own", ""); s != saysWatching+"\n" {
		t.Errorf("a program was told %q of its own tab", s)
	}
}

// The mod gives up on a stream that is slow to begin and opens another. The slow
// one, once InOut gets to it, doesn't put out the one that came after it.
func TestAStreamHeldUpDoesntReplaceALaterOne(t *testing.T) {
	for _, later := range modWays {
		srv, tab, _, _ := watchTab(t, "s1")
		id := tab.Record.ID
		held, first := make(chan struct{}), make(chan struct{})
		var calls atomic.Int32
		srv.mayStream = func(net.Conn, string) error {
			if calls.Add(1) == 1 {
				close(first)
				<-held
			}
			return nil
		}
		takeStreams(t, srv, false)
		slow := openStream(t, id, "s1")
		<-first
		var says func(id, text string)
		if later == "stream" {
			st := openStream(t, id, "s1")
			st.says(t, saysWatching)
			says = func(id, text string) { st.says(t, line(id, text)) }
		} else {
			c := watching(t, srv, id, "s1")
			says = func(id, text string) {
				if got := deliveryTo(t, c); got["text"] != text {
					t.Errorf("the process was sent %v", got)
				}
			}
		}
		close(held)
		slow.says(t, saysWatching)
		slow.says(t, `{"end":"replaced"}`)
		if got := deliver(t, srv, id, "d1", "still here", "s1", true); got != withMod {
			t.Errorf("%s: queued as %s", later, got)
		}
		says("d1", "still here")
	}
}

// failingListener fails its first Accept, as with too many files open.
type failingListener struct {
	net.Listener
	failed atomic.Bool
}

func (l *failingListener) Accept() (net.Conn, error) {
	if !l.failed.Swap(true) {
		return nil, errors.New("too many open files")
	}
	return l.Listener.Accept()
}

func TestStreamsGoOnAfterAFailedAccept(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	srv.mayStream = func(net.Conn, string) error { return nil }
	ln, err := net.Listen("unix", streamSocket(paths.Socket()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	srv.wg.Add(1)
	go srv.acceptStreams(&failingListener{Listener: ln})
	openStream(t, tab.Record.ID, "s1").says(t, saysWatching)
}

// The mod may give up on a stream before InOut has got to it, and have run the
// program by then. The stream comes later than the program, but nobody reads it.
func TestAStreamThatWasGivenUpOnReplacesNothing(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	held, came := make(chan struct{}), make(chan struct{})
	srv.mayStream = func(net.Conn, string) error { close(came); <-held; return nil }
	c := watching(t, srv, id, "s1")
	takeStreams(t, srv, false)
	left := openStream(t, id, "s1")
	<-came
	left.conn.Close()
	close(held)
	deliver(t, srv, id, "d1", "still here", "s1", true)
	if got := deliveryTo(t, c); got["text"] != "still here" {
		t.Errorf("the program was sent %v", got)
	}
	quiet(t, c)
	if got := claimAs(srv, id, "s1", "d1", "k"); got != fmt.Sprintf(claimed, "still here") {
		t.Errorf("claimed %s", got)
	}
}

// A Claude inside tmux isn't asked about for its deliveries alone. It has them once
// there's a yes to something it wanted.
func TestAStreamFromAProgramApart(t *testing.T) {
	srv, ts, ids, _, win := askServer(t)
	id := ids["agent"]
	ts.update(id, func(r *store.TabRecord) bool { r.ClaudeSession = "s1"; return true })
	takeStreams(t, srv, false)
	win.greetAsking()
	callsFrom(t, aProgramApart(t))
	deliver(t, srv, id, "d1", "waits", "s1", true)
	st := openStream(t, id, "s1")
	if got := <-st.lines; !strings.Contains(got, "InOut can't tell") || questionsUp(srv) != 0 {
		t.Fatalf("told %q, with %d questions", got, questionsUp(srv))
	}
	if srv.placeCaller(peerPID(nil), id, "whoami") == nil {
		t.Fatal("taken with no yes")
	}
	answerApart(t, win, "y")
	eventually(t, busy, "a stream after the yes", func() bool {
		st = openStream(t, id, "s1")
		return <-st.lines == saysWatching
	})
	st.says(t, line("d1", "waits"))
}

// A server with another mod than the one before leaves that one's files alone: a
// Claude that's open loads its mod again when they change, and what the old copy was
// about to give it would be lost.
func TestAnOlderModIsLeftAlone(t *testing.T) {
	setup(t)
	older := []string{filepath.Join(paths.StateDir(), "claude-plugin"), filepath.Join(paths.StateDir(), "claude-plugin-0123456789ab")}
	for _, dir := range older {
		must(t, os.MkdirAll(filepath.Join(dir, "hooks"), 0o700))
		must(t, os.WriteFile(filepath.Join(dir, "hooks", "watch.ts"), []byte("older"), 0o600))
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = run(ctx, paths.Socket(), testSettings, "test") }()
	dial(t).hello()
	stop()
	<-done
	if !claudeplugin.Current(claudeplugin.Dir()) {
		t.Error("this build's mod isn't there")
	}
	for _, dir := range older {
		if b, _ := os.ReadFile(filepath.Join(dir, "hooks", "watch.ts")); string(b) != "older" {
			t.Errorf("%s was changed", dir)
		}
	}
}
