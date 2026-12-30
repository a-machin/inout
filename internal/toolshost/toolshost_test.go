package toolshost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/fdpass"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/toolrelay"
	"github.com/AaronMachin/inout/internal/version"
)

const long = 20 * time.Second

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// host is the shared program with the test as its server.
type host struct {
	t       *testing.T
	control *net.UnixConn
	ended   chan error
}

func start(t *testing.T) *host {
	t.Helper()
	mine, its, err := fdpass.Pair()
	must(t, err)
	h := &host{t: t, control: mine, ended: make(chan error, 1)}
	go func() { h.ended <- Serve(its) }()
	t.Cleanup(func() { mine.Close() })
	mine.SetReadDeadline(time.Now().Add(long))
	hello, err := bufio.NewReader(mine).ReadString('\n')
	must(t, err)
	if hello != version.Version+"\n" {
		t.Fatalf("it said %q", hello)
	}
	return h
}

// session is one session's side: its Claude's connection, and the line its calls
// come down.
type session struct {
	*host
	claude net.Conn
	line   *net.UnixConn
	calls  chan call
}

type call struct {
	net.Conn
	protocol.Message
}

func (c call) answer(v any) {
	data, _ := json.Marshal(v)
	protocol.NewEncoder(c).Send(protocol.Message{Type: protocol.TypeReply, Data: data})
	c.Close()
}

// give passes the program a session of tab, whose plugins have nothing to add.
func (h *host) give(tab string) *session {
	h.t.Helper()
	claude, small, err := fdpass.Pair()
	must(h.t, err)
	line, its, err := fdpass.Pair()
	must(h.t, err)
	must(h.t, fdpass.Send(h.control, small, its))
	must(h.t, json.NewEncoder(line).Encode(toolrelay.Session{Tab: tab, Folder: "/", OfferWait: "0"}))
	line.SetReadDeadline(time.Now().Add(long))
	_, err = io.ReadFull(line, make([]byte, 1))
	must(h.t, err)
	line.SetReadDeadline(time.Time{})
	small.Close()
	its.Close()
	s := &session{host: h, claude: claude, line: line, calls: make(chan call, 100)}
	h.t.Cleanup(func() { claude.Close(); line.Close() })
	go func() {
		defer close(s.calls)
		for {
			got, err := fdpass.Receive(line, 1)
			if err != nil || len(got) != 1 {
				return
			}
			line.Write([]byte{0})
			m, err := protocol.NewDecoder(got[0]).Next()
			if err != nil {
				got[0].Close()
				continue
			}
			c := call{got[0], m}
			switch m.Op {
			case "plugin-instructions", "plugin-tools":
				c.answer(nil)
			default:
				s.calls <- c
			}
		}
	}()
	return s
}

func (s *session) open() *sdk.ClientSession {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), long)
	defer cancel()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, &sdk.IOTransport{Reader: s.claude, Writer: s.claude}, nil)
	must(s.t, err)
	return cs
}

func (s *session) next() call {
	s.t.Helper()
	select {
	case c, ok := <-s.calls:
		if !ok {
			s.t.Fatal("its line has closed")
		}
		return c
	case <-time.After(long):
		s.t.Fatal("no call came")
	}
	return call{}
}

func use(cs *sdk.ClientSession, tool string) chan string {
	got := make(chan string, 1)
	go func() {
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: tool})
		if err != nil {
			got <- "failed: " + err.Error()
			return
		}
		got <- res.Content[0].(*sdk.TextContent).Text
	}()
	return got
}

func says(t *testing.T, got chan string, want string) {
	t.Helper()
	select {
	case text := <-got:
		if !strings.Contains(text, want) {
			t.Errorf("it says %q, not %q", text, want)
		}
	case <-time.After(long):
		t.Fatal("no answer")
	}
}

func ends[T any](t *testing.T, what string, done <-chan T) {
	t.Helper()
	for until := time.After(long); ; {
		select {
		case _, more := <-done:
			if !more {
				return
			}
		case <-until:
			t.Fatal(what + " didn't end")
		}
	}
}

// Each session's calls come down its own line, as its own tab, and its answers go
// to it alone, though many are asking at once.
func TestEachSessionHasItsOwnLine(t *testing.T) {
	h := start(t)
	const sessions, calls = 20, 10
	done := make(chan bool, sessions)
	for i := range sessions {
		tab := string(rune('a' + i))
		s := h.give(tab)
		cs := s.open()
		go func() {
			defer func() { done <- true }()
			var got []chan string
			for range calls {
				got = append(got, use(cs, "whoami"))
			}
			for range calls {
				c := <-s.calls
				if c.Caller != tab || c.Op != "whoami" {
					t.Errorf("%s from %q came down %s's line", c.Op, c.Caller, tab)
				}
				c.answer(map[string]string{"id": "for " + tab + "."})
			}
			for _, g := range got {
				if text := <-g; !strings.Contains(text, "for "+tab+".") {
					t.Errorf("%s was told %q", tab, text)
				}
			}
		}()
	}
	for range sessions {
		select {
		case <-done:
		case <-time.After(long):
			t.Fatal("not every session was answered")
		}
	}
}

// A call that isn't answered holds up neither another session nor its own.
func TestASlowCallHoldsUpNoOther(t *testing.T) {
	h := start(t)
	one, two := h.give("one"), h.give("two")
	first, second := one.open(), two.open()
	slow := use(first, "notes_path")
	held := one.next()
	for _, s := range []struct {
		*session
		cs *sdk.ClientSession
	}{{one, first}, {two, second}} {
		got := use(s.cs, "whoami")
		s.next().answer("me")
		says(t, got, "me")
	}
	held.answer("there")
	says(t, slow, "there")
}

// A session that goes takes its calls with it, so the server lets go of a question
// it was asking, and one the server lets go of ends too.
func TestASessionEnds(t *testing.T) {
	h := start(t)
	other := h.give("other")
	still := other.open()
	gone := h.give("gone")
	use(gone.open(), "whoami")
	c := gone.next()
	gone.claude.Close()
	c.SetReadDeadline(time.Now().Add(long))
	if _, err := io.ReadAll(c); err != nil {
		t.Errorf("its call is still open: %v", err)
	}
	ends(t, "its line", gone.calls)

	cut := h.give("cut")
	cut.open()
	cut.line.Close()
	cut.claude.SetReadDeadline(time.Now().Add(long))
	if _, err := io.ReadAll(cut.claude); err != nil && !errors.Is(err, net.ErrClosed) { // its client closes it too
		t.Errorf("one the server let go of is still open: %v", err)
	}

	got := use(still, "whoami")
	other.next().answer("me")
	says(t, got, "me")
}

// One message can't fill the memory every session shares: a session that sends one
// over the limit is cut off, and no other is.
func TestAMessageOverTheLimit(t *testing.T) {
	h := start(t)
	other, big := h.give("other"), h.give("big")
	still := other.open()
	big.open()
	ask := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"whoami","arguments":{"x":"`
	go io.Copy(big.claude, strings.NewReader(ask+strings.Repeat("x", toolrelay.MaxMessage)))
	ends(t, "its line", big.calls)
	got := use(still, "whoami")
	other.next().answer("me")
	says(t, got, "me")
}

// It answers when the server asks whether it still does, whatever its sessions wait on.
func TestItSaysItsStillThere(t *testing.T) {
	h := start(t)
	s := h.give("one")
	use(s.open(), "whoami")
	s.next() // never answered
	for range 3 {
		must(t, fdpass.Send(h.control))
		h.control.SetReadDeadline(time.Now().Add(long))
		_, err := io.ReadFull(h.control, make([]byte, 1))
		must(t, err)
	}
}

// It ends with the server that started it, whatever its sessions are doing.
func TestItEndsWithItsServer(t *testing.T) {
	h := start(t)
	s := h.give("one")
	use(s.open(), "whoami")
	s.next()
	h.control.Close()
	select {
	case err := <-h.ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(long):
		t.Fatal("it's still going")
	}
}

// However many sessions end badly, the log has a line a minute, with how many it left
// out.
func TestBadEndsArentLoggedOneByOne(t *testing.T) {
	var said []string
	b := badEnds{say: func(line string) { said = append(said, line) }}
	now := time.Now()
	for range 500 {
		b.add(now, "t1", errors.New("bad"))
	}
	if len(said) != 1 || !strings.Contains(said[0], "tab t1: bad") {
		t.Fatalf("it has %q", said)
	}
	b.add(now.Add(time.Minute), "t2", errors.New("bad"))
	if len(said) != 2 || !strings.Contains(said[1], "tab t2: bad (and 499 more like it since the last line)") {
		t.Errorf("it has %q", said)
	}
}
