package server

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	inout "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// TestCallRoundTrip makes calls to a server that has a test op, with a
// window connected throughout.
func TestCallRoundTrip(t *testing.T) {
	setup(t)
	t.Setenv("INOUT_SOCKET", "")
	srv := newServer(newTabs(t), "")
	type echoArgs struct {
		Say string `json:"say"`
	}
	srv.calls["echo"] = func(caller string, args json.RawMessage) (any, error) {
		var a echoArgs
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		return map[string]string{"said": a.Say, "by": caller}, nil
	}
	ln, err := listen(paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close(); srv.close() })

	window := pipeClient(t, srv)
	window.hello()
	window.next("the last of what a window opens on", isType(protocol.TypeCarryAt))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out struct{ Said, By string }
	if err := inout.Call(ctx, "echo", "3", echoArgs{Say: "hi"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Said != "hi" || out.By != "3" {
		t.Fatalf("echo answered %+v", out)
	}

	err = inout.Call(ctx, "nonsense", "3", nil, nil)
	if err == nil || !strings.Contains(err.Error(), `"nonsense"`) {
		t.Fatalf("an unknown op gave %v, want an error naming it", err)
	}

	// A call is never a window: it gets one reply and the connection closes.
	nc, err := net.Dial("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "x", Op: "echo", Args: json.RawMessage(`{"say":"yo"}`)})
	nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	dec := protocol.NewDecoder(nc)
	m, err := dec.Next()
	if err != nil || m.Type != protocol.TypeReply || m.ID != "x" || m.Error != "" || !strings.Contains(string(m.Data), `"yo"`) {
		t.Fatalf("got %+v, %v", m, err)
	}
	if m, err := dec.Next(); err == nil {
		t.Fatalf("after the reply came %+v", m)
	}

	select {
	case m := <-window.msgs:
		t.Fatalf("the window was sent %+v because of a call", m)
	case <-time.After(300 * time.Millisecond):
	}
}
