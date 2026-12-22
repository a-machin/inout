package client

import (
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// refusingServer answers every hello on the socket with a protocol error,
// as an older server does to a newer window, until stop is called; then the
// socket goes, as when that server swaps itself for the new build.
func refusingServer(t *testing.T) (stop func()) {
	t.Helper()
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer nc.Close()
				if _, err := protocol.NewDecoder(nc).Next(); err != nil {
					return
				}
				protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeError, Text: "this server speaks protocol version 0, not 1"})
			}()
		}
	}()
	var once sync.Once
	stop = func() { once.Do(func() { ln.Close() }) }
	t.Cleanup(stop)
	return stop
}

// A window opened while the old server is still going away keeps trying,
// and connects to the new one that takes its place.
func TestConnectWaitsOutARefusingServer(t *testing.T) {
	setup(t)
	stop := refusingServer(t)
	time.AfterFunc(500*time.Millisecond, stop)
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	c.Close()
}

// The old server can also hang up on a hello as it goes, without a word.
// After a refusal that is waited out too.
func TestConnectWaitsOutAServerHangingUpAfterRefusing(t *testing.T) {
	setup(t)
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for n := 0; ; n++ {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			if _, err := protocol.NewDecoder(nc).Next(); err == nil && n == 0 {
				protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeError, Text: "this server speaks protocol version 0, not 1"})
			} else {
				ln.Close()
			}
			nc.Close()
		}
	}()
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	c.Close()
}

// A server that keeps refusing is given up on after refusedWait.
func TestConnectGivesUpOnARefusingServer(t *testing.T) {
	setup(t)
	refusingServer(t)
	old := refusedWait
	refusedWait = 300 * time.Millisecond
	t.Cleanup(func() { refusedWait = old })
	start := time.Now()
	_, err := Connect(ctx(t))
	if err == nil || !strings.Contains(err.Error(), "protocol version") {
		t.Fatalf("Connect = %v, want the refusal", err)
	}
	if d := time.Since(start); d < 300*time.Millisecond || d > 3*time.Second {
		t.Errorf("gave up after %v", d)
	}
}
