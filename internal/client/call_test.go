package client

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

func TestCallNoServer(t *testing.T) {
	setup(t)
	t.Setenv("INOUT_SOCKET", "")
	start := time.Now()
	err := Call(ctx(t), "echo", "1", nil, nil)
	if !errors.Is(err, ErrNoServer) {
		t.Fatalf("Call = %v, want ErrNoServer", err)
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("Call took %v", d)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(paths.Socket()); err == nil {
		t.Fatal("Call started a server")
	}
	if _, err := os.Stat(paths.ServerLog()); err == nil {
		t.Fatal("Call started a server (it has a log)")
	}
}

// fakeServer answers one call on socket with answer, and hands over what it was sent.
func fakeServer(t *testing.T, socket string, answer protocol.Message) <-chan protocol.Message {
	t.Helper()
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan protocol.Message, 1)
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		m, err := protocol.NewDecoder(nc).Next()
		if err != nil {
			return
		}
		got <- m
		protocol.NewEncoder(nc).Send(answer)
	}()
	return got
}

func TestCallUsesInoutSocket(t *testing.T) {
	dir := setup(t)
	socket := filepath.Join(dir, "other.sock")
	t.Setenv("INOUT_SOCKET", socket)
	sent := fakeServer(t, socket, protocol.Message{Type: protocol.TypeReply, Data: json.RawMessage(`{"n":2}`)})
	var out struct{ N int }
	if err := Call(ctx(t), "double", "7", map[string]int{"n": 1}, &out); err != nil {
		t.Fatal(err)
	}
	if out.N != 2 {
		t.Fatalf("out = %+v", out)
	}
	m := <-sent
	if m.Type != protocol.TypeCall || m.Op != "double" || m.Caller != "7" || string(m.Args) != `{"n":1}` {
		t.Fatalf("sent %+v", m)
	}
}

func TestCallReturnsTheReplysError(t *testing.T) {
	dir := setup(t)
	socket := filepath.Join(dir, "other.sock")
	t.Setenv("INOUT_SOCKET", socket)
	fakeServer(t, socket, protocol.Message{Type: protocol.TypeReply, Error: "no such tab"})
	err := Call(ctx(t), "goto", "7", nil, nil)
	if err == nil || err.Error() != "no such tab" || errors.Is(err, ErrNoServer) {
		t.Fatalf("Call = %v", err)
	}
}

func TestCallGivesUpWithTheContext(t *testing.T) {
	dir := setup(t)
	socket := filepath.Join(dir, "other.sock")
	t.Setenv("INOUT_SOCKET", socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		nc, err := ln.Accept()
		if err == nil {
			t.Cleanup(func() { nc.Close() }) // never answers
		}
	}()
	c, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = Call(c, "slow", "", nil, nil)
	if err == nil || errors.Is(err, ErrNoServer) || !strings.Contains(err.Error(), "answer") {
		t.Fatalf("Call = %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Call took %v", d)
	}
}

func TestWatchReadsUntilClosed(t *testing.T) {
	dir := setup(t)
	socket := filepath.Join(dir, "other.sock")
	t.Setenv("INOUT_SOCKET", socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan protocol.Message, 1)
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		m, err := protocol.NewDecoder(nc).Next()
		if err != nil {
			return
		}
		got <- m
		enc := protocol.NewEncoder(nc)
		enc.Send(protocol.Message{Type: "watching"})
		enc.Send(protocol.Message{Type: "delivery", Data: json.RawMessage(`{"id":"a"}`)})
		enc.Send(protocol.Message{Type: "delivery", Data: json.RawMessage(`{"id":"b"}`)})
	}()
	var seen []string
	err = Watch(ctx(t), "7", "deliveries-watch", map[string]string{"session": "s"}, func(m protocol.Message) error {
		seen = append(seen, m.Type+" "+string(m.Data))
		return nil
	})
	if err != nil {
		t.Fatalf("Watch = %v", err)
	}
	want := []string{`watching `, `delivery {"id":"a"}`, `delivery {"id":"b"}`}
	if strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Fatalf("each saw %q", seen)
	}
	m := <-got
	if m.Type != protocol.TypeCall || m.Op != "deliveries-watch" || m.Caller != "7" || string(m.Args) != `{"session":"s"}` {
		t.Fatalf("sent %+v", m)
	}
}

// An error message from the server ends the watch with its text.
func TestWatchReturnsTheServersError(t *testing.T) {
	dir := setup(t)
	socket := filepath.Join(dir, "other.sock")
	t.Setenv("INOUT_SOCKET", socket)
	fakeServer(t, socket, protocol.Message{Type: protocol.TypeError, Text: "replaced by a newer watcher"})
	err := Watch(ctx(t), "7", "deliveries-watch", nil, func(protocol.Message) error { return nil })
	var we *WatchError
	if !errors.As(err, &we) || we.Text != "replaced by a newer watcher" {
		t.Fatalf("Watch = %v", err)
	}
}

func TestWatchNoServer(t *testing.T) {
	setup(t)
	t.Setenv("INOUT_SOCKET", "")
	err := Watch(ctx(t), "1", "deliveries-watch", nil, func(protocol.Message) error { return nil })
	if !errors.Is(err, ErrNoServer) {
		t.Fatalf("Watch = %v", err)
	}
}

func TestReachable(t *testing.T) {
	dir := setup(t)
	socket := filepath.Join(dir, "r.sock")
	t.Setenv("INOUT_SOCKET", socket)
	if Reachable(ctx(t)) {
		t.Fatal("Reachable with nothing listening")
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	if !Reachable(ctx(t)) {
		t.Fatal("not Reachable with a server listening")
	}
}
