package term

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/store"
)

// The holder drops what comes during a swap, so what was typed before one is
// asked for has to reach it first.
func TestASwapWaitsForWhatWasTyped(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "io") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	before := make(chan int, 1) // the bytes typed that came before each swap
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		hello, _ := json.Marshal(holder.HelloInfo{Version: holder.WireVersion, PID: 1, Build: "b"})
		holder.WriteFrame(nc, holder.Hello, hello)
		holder.WriteFrame(nc, holder.Output, nil)
		typed := 0
		for {
			typ, p, err := holder.ReadFrame(nc)
			if err != nil {
				return
			}
			switch typ {
			case holder.Input:
				typed += len(p)
			case holder.Reexec:
				before <- typed
				typed = 0
				holder.WriteFrame(nc, holder.ReexecFailed, []byte(`{"error":"not this time"}`))
			}
		}
	}()
	c, err := holder.Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	tm := Attach(c, 80, 24, 0, store.Modes{}, false)
	t.Cleanup(tm.Close)
	for i := range 500 {
		tm.Paste("typed")
		if err := tm.Reexec(10 * time.Second); err == nil {
			t.Fatal("the swap was refused, and Reexec didn't say so")
		}
		if n := <-before; n != len("typed") {
			t.Fatalf("round %d: %d bytes reached the holder before the swap, want %d", i, n, len("typed"))
		}
	}
}
