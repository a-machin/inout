package forumview

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// answerOnce serves one call on a socket INOUT_SOCKET points at, replying
// with reply, and returns the call it was sent.
func answerOnce(t *testing.T, reply protocol.Message) chan protocol.Message {
	t.Helper()
	dir, err := os.MkdirTemp("", "fv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	t.Setenv("INOUT_SOCKET", sock)
	t.Setenv("INOUT_CONFIG_DIR", dir) // the same InOut, or calls to it are refused
	got := make(chan protocol.Message, 1)
	go func() {
		nc, err := l.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		m, err := protocol.NewDecoder(nc).Next()
		if err != nil {
			return
		}
		got <- m
		reply.Type = protocol.TypeReply
		protocol.NewEncoder(nc).Send(reply)
	}()
	return got
}

// The forum program's OpenSpace sends the space-open call as its own tab.
func TestOpenSpaceSendsTheCall(t *testing.T) {
	data, _ := json.Marshal("ok")
	got := answerOnce(t, protocol.Message{Data: data})
	if err := (socketServer{tab: "t7"}).OpenSpace("decisions", "decisions.overlay", "d201"); err != nil {
		t.Fatal(err)
	}
	m := <-got
	var args map[string]string
	if err := json.Unmarshal(m.Args, &args); err != nil {
		t.Fatal(err)
	}
	if m.Op != "space-open" || m.Caller != "t7" || args["plugin"] != "decisions" || args["space"] != "decisions.overlay" || args["arg"] != "d201" || len(args) != 3 {
		t.Fatalf("call %+v args %v", m, args)
	}
}

// The server's reason comes back as the error, which the view answers with
// where to find it.
func TestOpenSpaceReturnsTheServersError(t *testing.T) {
	answerOnce(t, protocol.Message{Error: "no window is showing that tab"})
	err := (socketServer{tab: "t7"}).OpenSpace("decisions", "decisions.overlay", "d201")
	if err == nil || err.Error() != "no window is showing that tab" {
		t.Fatalf("error %v", err)
	}
}
