package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

func TestToolCommand(t *testing.T) {
	// A JSON laid out over lines becomes one line, and \n inside a string
	// stays an escape.
	got, err := toolCommand("open_side_view", "{\"title\": \"Plan\",\n  \"text\": \"# One\\n\\ntwo\"}")
	if err != nil {
		t.Fatal(err)
	}
	if want := `open_side_view {"title":"Plan","text":"# One\n\ntwo"}`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if strings.Contains(got, "\n") {
		t.Fatal("the command has a real newline in it")
	}
	if got, err = toolCommand("close_side_view", ""); err != nil || got != "close_side_view {}" {
		t.Fatalf("no arguments gave %q, %v", got, err)
	}
	for name, c := range map[string][2]string{
		"no name":    {"", `{}`},
		"odd name":   {"open side view", `{}`},
		"bad json":   {"open_side_view", `{"title":`},
		"not object": {"open_side_view", `["a"]`},
		"trailing":   {"open_side_view", `{} {}`},
	} {
		if _, err := toolCommand(c[0], c[1]); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestParseToolCommand(t *testing.T) {
	line, _ := toolCommand("open_side_view", `{"title":"a b","text":"x\ny"}`)
	name, args, err := parseToolCommand(line)
	if err != nil || name != "open_side_view" || args["title"] != "a b" || args["text"] != "x\ny" {
		t.Fatalf("got %q %v %v", name, args, err)
	}
	if _, _, err := parseToolCommand("open_side_view nonsense"); err == nil {
		t.Fatal("bad arguments parsed")
	}
}

func TestWriteCommandTakesTool(t *testing.T) {
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	if err := writeCommand("t9", "tool", `close_side_view {}`); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(state, "demo", "t9.cmd"))
	if err != nil || string(b) != "tool close_side_view {}\n" {
		t.Fatalf("got %q, %v", b, err)
	}
}

// socketServer answers every call on a socket with answer, and keeps what it
// was asked.
type socketServer struct {
	mu    sync.Mutex
	calls []protocol.Message
}

func serveSocket(t *testing.T, answers map[string]any) (string, *socketServer) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "iodemo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &socketServer{}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer nc.Close()
				m, err := protocol.NewDecoder(nc).Next()
				if err != nil {
					return
				}
				s.mu.Lock()
				s.calls = append(s.calls, m)
				s.mu.Unlock()
				data, _ := json.Marshal(answers[m.Op])
				protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeReply, ID: m.ID, Data: data})
			}()
		}
	}()
	return socket, s
}

// A tab's call comes from that tab, as the server checks that it does: the
// fake there makes it and hands the answer back.
func TestCallFromATab(t *testing.T) {
	socket, srv := serveSocket(t, map[string]any{"project-create": map[string]any{"project": "garden", "tab": "t8"}})
	state := t.TempDir()
	t.Setenv("INOUT_SOCKET", socket)
	t.Setenv("INOUT_CONFIG_DIR", filepath.Dir(socket)) // the same InOut, or calls to it are refused
	t.Setenv("INOUT_STATE_DIR", state)
	f := &fake{out: io.Discard, dir: filepath.Join(state, "demo"), s: fakeSession{Tab: "t7"}}
	go f.listen()
	var made struct{ Project, Tab string }
	if err := callFrom("t7", "project-create", map[string]any{"name": "Garden\nplot"}, &made); err != nil {
		t.Fatal(err)
	}
	if err := callFrom("t7", "session-notes", map[string]any{"notes": []string{"x"}}, nil); err != nil {
		t.Errorf("a call whose answer isn't wanted: %v", err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if made.Tab != "t8" || len(srv.calls) != 2 || srv.calls[0].Caller != "t7" || string(srv.calls[0].Args) != `{"name":"Garden\nplot"}` {
		t.Fatalf("got %+v, the server %+v", made, srv.calls)
	}
}

// The fake's tool command starts a real inout mcp, calls the tool and
// prints the answer in its tab.
func TestFakeCallsATool(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "inout")
	build := exec.Command("go", "build", "-o", bin, "github.com/AaronMachin/inout/cmd/inout")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building inout: %v\n%s", err, out)
	}
	socket, srv := serveSocket(t, map[string]any{
		"side-open":  map[string]any{"onScreen": true, "replaced": "Old plan"},
		"side-close": map[string]any{"closed": ""},
	})
	t.Setenv("INOUT_SOCKET", socket)
	t.Setenv("INOUT_CONFIG_DIR", filepath.Dir(socket)) // the same InOut, or calls to it are refused
	t.Setenv("INOUT_TAB_ID", "t7")
	var out bytes.Buffer
	f := &fake{inout: bin, out: &out, dir: t.TempDir(), s: fakeSession{Tab: "t7"}}
	line, err := toolCommand("open_side_view", `{"title":"Plan","text":"# One\n\ntwo"}`)
	if err != nil {
		t.Fatal(err)
	}
	f.command("tool " + line)
	if got, want := strings.TrimSpace(out.String()), `● The user has this session on screen. It replaced "Old plan".`; got != want {
		t.Fatalf("printed %q, want %q", got, want)
	}
	srv.mu.Lock()
	var open *protocol.Message
	for i, c := range srv.calls {
		if c.Op == "side-open" {
			open = &srv.calls[i]
		}
	}
	srv.mu.Unlock()
	if open == nil || open.Caller != "t7" || string(open.Args) != `{"title":"Plan","text":"# One\n\ntwo","format":"markdown"}` {
		t.Fatalf("the server got %+v", open)
	}
	out.Reset()
	f.command("tool close_side_view {}")
	if got := strings.TrimSpace(out.String()); got != "● This session has no side view open." {
		t.Fatalf("printed %q", got)
	}
	out.Reset()
	f.command("tool nonsense")
	if !strings.Contains(out.String(), "seed-demo") {
		t.Fatalf("a bad tool command printed %q", out.String())
	}
}
