package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

type logs struct {
	mu sync.Mutex
	l  []string
}

func (l *logs) logf(f string, a ...any) {
	l.mu.Lock()
	l.l = append(l.l, fmt.Sprintf(f, a...))
	l.mu.Unlock()
}
func (l *logs) count() int { l.mu.Lock(); defer l.mu.Unlock(); return len(l.l) }

// pair joins two peers with pipes.
func pair(t *testing.T, ha, hb Handlers) (a, b *Peer) {
	t.Helper()
	ar, aw := io.Pipe()
	br, bw := io.Pipe()
	var sa, sb sync.Mutex
	a = NewPeer(func(l []byte) error { sa.Lock(); defer sa.Unlock(); _, err := aw.Write(l); return err }, ha)
	b = NewPeer(func(l []byte) error { sb.Lock(); defer sb.Unlock(); _, err := bw.Write(l); return err }, hb)
	go a.Serve(br)
	go b.Serve(ar)
	t.Cleanup(func() { a.Close(nil); b.Close(nil); aw.Close(); bw.Close() })
	return
}

func echoHandlers(prefix string) Handlers {
	return Handlers{Request: func(m string, p json.RawMessage) (any, error) {
		return map[string]any{"from": prefix, "method": m}, nil
	}}
}

func TestCallAndAnswer(t *testing.T) {
	a, b := pair(t, echoHandlers("a"), echoHandlers("b"))
	ctx := context.Background()
	for i, want := range []int64{1, 2} {
		var got int64
		res, err := a.CallID(ctx, "ping", nil, func(id int64) { got = id })
		if err != nil || got != want {
			t.Fatalf("call %d: id %d err %v", i, got, err)
		}
		if !strings.Contains(string(res), `"from":"b"`) {
			t.Fatalf("result %s", res)
		}
	}
	if res, err := b.Call(ctx, "pong", map[string]int{"x": 1}); err != nil || !strings.Contains(string(res), `"from":"a"`) {
		t.Fatalf("reverse: %s %v", res, err)
	}
	if len(a.Pending()) != 0 {
		t.Fatalf("pending %v", a.Pending())
	}
}

func TestStringIDEchoed(t *testing.T) {
	var lines = make(chan string, 4)
	p := NewPeer(func(l []byte) error { lines <- string(l); return nil }, echoHandlers("p"))
	defer p.Close(nil)
	go p.Serve(strings.NewReader(`{"jsonrpc":"2.0","id":"abc","method":"m"}` + "\n"))
	select {
	case l := <-lines:
		if !strings.Contains(l, `"id":"abc"`) || !strings.Contains(l, `"result"`) {
			t.Fatal(l)
		}
	case <-time.After(time.Second):
		t.Fatal("no answer")
	}
}

func TestRequestsInOrder(t *testing.T) {
	var mu sync.Mutex
	var seen []int
	slow := Handlers{Request: func(m string, p json.RawMessage) (any, error) {
		if m == "slow" {
			time.Sleep(50 * time.Millisecond)
		}
		var n int
		json.Unmarshal(p, &n)
		mu.Lock()
		seen = append(seen, n)
		mu.Unlock()
		return n, nil
	}}
	// b is fed raw lines; its answers are collected.
	answers := make(chan string, 200)
	b := NewPeer(func(l []byte) error { answers <- string(l); return nil }, slow)
	defer b.Close(nil)
	pr, pw := io.Pipe()
	defer pw.Close()
	go b.Serve(pr)
	for i := 0; i < 100; i++ {
		fmt.Fprintf(pw, `{"jsonrpc":"2.0","id":%d,"method":"slow","params":%d}`+"\n", i+1, i)
	}
	for i := 0; i < 100; i++ {
		select {
		case <-answers:
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d answers", i)
		}
	}
	mu.Lock()
	for i, n := range seen {
		if n != i {
			t.Fatalf("out of order at %d", i)
		}
	}
	mu.Unlock()
}

func TestSlowHandlerDoesNotBlockResponses(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	hb := Handlers{Request: func(m string, p json.RawMessage) (any, error) {
		started <- struct{}{}
		<-release
		return "late", nil
	}}
	a, b := pair(t, echoHandlers("a"), hb)
	go a.Call(context.Background(), "hold", nil) // b's handler sticks
	<-started
	// b is stuck in a handler; a's own call to b answered by a still works
	// in the other direction: b calls a and gets its answer.
	res, err := b.Call(context.Background(), "x", nil)
	if err != nil || !strings.Contains(string(res), `"from":"a"`) {
		t.Fatalf("%s %v", res, err)
	}
	close(release)
}

func TestCallTimeout(t *testing.T) {
	var l logs
	hb := Handlers{Request: func(m string, p json.RawMessage) (any, error) {
		time.Sleep(50 * time.Millisecond)
		return "late", nil
	}}
	a, _ := pair(t, Handlers{Logf: l.logf}, hb)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := a.Call(ctx, "slow", nil)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeTimedOut {
		t.Fatalf("err %v", err)
	}
	if len(a.Pending()) != 0 {
		t.Fatalf("pending %v", a.Pending())
	}
	deadline := time.Now().Add(time.Second)
	for l.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if l.count() == 0 {
		t.Fatal("late answer not logged")
	}
}

func TestBadLines(t *testing.T) {
	var l logs
	answers := make(chan string, 8)
	p := NewPeer(func(b []byte) error { answers <- string(b); return nil }, Handlers{
		Request: func(m string, _ json.RawMessage) (any, error) { return "ok", nil },
		Logf:    l.logf,
	})
	defer p.Close(nil)
	pr, pw := io.Pipe()
	defer pw.Close()
	go p.Serve(pr)
	go func() {
		w := bufio.NewWriter(pw)
		w.WriteString(strings.Repeat("x", 17<<20) + "\n")
		w.WriteString("not json\n")
		w.WriteString(`{"jsonrpc":"1.0"}` + "\n")
		w.WriteString("  []\n")
		w.WriteString(`{"jsonrpc":"2.0","id":7,"method":"m"}` + "\n")
		w.Flush()
	}()
	first := <-answers
	if !strings.Contains(first, `"code":-32600`) {
		t.Fatalf("batch answer: %s", first)
	}
	second := <-answers
	if !strings.Contains(second, `"id":7`) || !strings.Contains(second, `"ok"`) {
		t.Fatalf("request answer: %s", second)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	want := []string{"over", "not JSON", "not JSON-RPC 2.0"}
	if len(l.l) != len(want) {
		t.Fatalf("logged %q, want %d lines", l.l, len(want))
	}
	for i, w := range want {
		if !strings.Contains(l.l[i], w) {
			t.Fatalf("log %d = %q, want it to mention %q", i, l.l[i], w)
		}
	}
	if protocol.MaxLine != 16<<20 {
		t.Fatal("MaxLine changed")
	}
}

func TestCloseFailsPending(t *testing.T) {
	hb := Handlers{Request: func(m string, p json.RawMessage) (any, error) {
		time.Sleep(time.Second)
		return nil, nil
	}}
	a, _ := pair(t, Handlers{}, hb)
	res := make(chan error, 1)
	go func() { _, err := a.Call(context.Background(), "x", nil); res <- err }()
	for len(a.Pending()) == 0 {
		time.Sleep(time.Millisecond)
	}
	a.Close(errors.New("gone"))
	select {
	case err := <-res:
		if err == nil || err.Error() != "gone" {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Millisecond):
		t.Fatal("Call still waiting")
	}
	if _, err := a.Call(context.Background(), "y", nil); err == nil || err.Error() != "gone" {
		t.Fatalf("after close: %v", err)
	}
}

func TestUnknownMethod(t *testing.T) {
	hb := Handlers{Request: func(m string, p json.RawMessage) (any, error) {
		return nil, &Error{CodeNoMethod, "nope " + m}
	}}
	a, _ := pair(t, Handlers{}, hb)
	_, err := a.Call(context.Background(), "zap", nil)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeNoMethod || e.Message != "nope zap" {
		t.Fatalf("%v", err)
	}
}

func TestPlainErrorIsInternal(t *testing.T) {
	hb := Handlers{Request: func(m string, p json.RawMessage) (any, error) { return nil, errors.New("boom") }}
	a, _ := pair(t, Handlers{}, hb)
	_, err := a.Call(context.Background(), "z", nil)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeInternal || e.Message != "boom" {
		t.Fatalf("%v", err)
	}
}

func TestNotificationsInOrder(t *testing.T) {
	var mu sync.Mutex
	var seen []int
	done := make(chan struct{})
	hb := Handlers{Notification: func(m string, p json.RawMessage) {
		var n int
		json.Unmarshal(p, &n)
		mu.Lock()
		seen = append(seen, n)
		if len(seen) == 50 {
			close(done)
		}
		mu.Unlock()
	}}
	a, _ := pair(t, Handlers{}, hb)
	for i := 0; i < 50; i++ {
		a.Notify("n", i)
	}
	<-done
	for i, n := range seen {
		if n != i {
			t.Fatalf("order %v", seen)
		}
	}
}

func TestNilResultIsNull(t *testing.T) {
	lines := make(chan string, 1)
	p := NewPeer(func(l []byte) error { lines <- string(l); return nil },
		Handlers{Request: func(string, json.RawMessage) (any, error) { return nil, nil }})
	defer p.Close(nil)
	go p.Serve(strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"m"}` + "\n"))
	l := <-lines
	if !strings.Contains(l, `"result":null`) {
		t.Fatal(l)
	}
	a, _ := pair(t, Handlers{}, Handlers{Request: func(string, json.RawMessage) (any, error) { return nil, nil }})
	res, err := a.Call(context.Background(), "x", nil)
	if err != nil || string(res) != "null" {
		t.Fatalf("%s %v", res, err)
	}
}

// A plugin that writes requests faster than they're handled is made to
// wait: no more than QueueLimit of them are held, and none is lost.
func TestIncomingQueueIsCapped(t *testing.T) {
	setVar(t, &QueueLimit, 50)
	release := make(chan struct{})
	var handled atomic.Int64
	p := NewPeer(func([]byte) error { return nil }, Handlers{Notification: func(string, json.RawMessage) {
		<-release
		handled.Add(1)
	}})
	defer p.Close(nil)
	pr, pw := io.Pipe()
	served := make(chan struct{})
	go func() { p.Serve(pr); close(served) }()
	const sent = 2000
	go func() {
		for i := 0; i < sent; i++ {
			fmt.Fprintf(pw, `{"jsonrpc":"2.0","method":"flood","params":%d}`+"\n", i)
		}
		pw.Close()
	}()
	time.Sleep(300 * time.Millisecond)
	p.qmu.Lock()
	held := len(p.queue)
	p.qmu.Unlock()
	if held > 50 {
		t.Fatalf("%d requests held while the worker was busy, want at most 50", held)
	}
	close(release)
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("Serve never finished")
	}
	deadline := time.Now().Add(10 * time.Second)
	for handled.Load() != sent && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := handled.Load(); n != sent {
		t.Fatalf("handled %d of %d", n, sent)
	}
}

// Closing a peer whose reader waits for room in a full queue lets Serve
// return.
func TestCloseFreesAReaderWaitingForRoom(t *testing.T) {
	setVar(t, &QueueLimit, 2)
	block := make(chan struct{})
	defer close(block)
	p := NewPeer(func([]byte) error { return nil }, Handlers{Notification: func(string, json.RawMessage) { <-block }})
	pr, pw := io.Pipe()
	defer pw.Close()
	served := make(chan struct{})
	go func() { p.Serve(pr); close(served) }()
	go func() {
		for i := 0; i < 10; i++ {
			if _, err := fmt.Fprintf(pw, `{"jsonrpc":"2.0","method":"flood"}`+"\n"); err != nil {
				return
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)
	p.Close(nil)
	pr.Close()
	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("Serve still waiting for room after Close")
	}
}

// A plugin's call that waits behind another, or takes long itself, is logged
// with both times, so a stall says which call caused it.
func TestSlowCallIsLogged(t *testing.T) {
	was := SlowCall
	SlowCall = 30 * time.Millisecond
	defer func() { SlowCall = was }()
	lines := make(chan string, 10)
	answered := make(chan struct{}, 10)
	p := NewPeer(func([]byte) error { answered <- struct{}{}; return nil }, Handlers{
		Request: func(method string, _ json.RawMessage) (any, error) {
			if method == "slow" {
				time.Sleep(400 * time.Millisecond)
			}
			return nil, nil
		},
		Logf: func(format string, args ...any) { lines <- fmt.Sprintf(format, args...) },
	})
	defer p.Close(nil)
	go p.Serve(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"slow"}` + "\n" + `{"jsonrpc":"2.0","id":2,"method":"behind"}` + "\n"))
	<-answered
	<-answered
	p.Close(nil)
	var took []string
	still := false
	for range len(lines) {
		if l := <-lines; strings.HasPrefix(l, "slow is still running after ") {
			still = true
		} else {
			took = append(took, l)
		}
	}
	if !still || len(took) != 2 {
		t.Fatalf("still running logged: %v, then %q", still, took)
	}
	first, second := took[0], took[1]
	if !strings.HasPrefix(first, "slow took ") || !strings.HasPrefix(second, "behind took ") || !strings.Contains(second, "after waiting ") {
		t.Errorf("logged %q and %q", first, second)
	}
}
