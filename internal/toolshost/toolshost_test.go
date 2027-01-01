package toolshost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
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
	key    string // what its Claude's requests have
	line   *net.UnixConn
	calls  chan call
}

type call struct {
	net.Conn
	key string
	protocol.Message
}

func (c call) answer(v any) {
	data, _ := json.Marshal(v)
	protocol.NewEncoder(c).Send(protocol.Message{Type: protocol.TypeReply, Data: data})
	c.Close()
}

// keyFor is tab's key, and keyIn puts it in what's written, as the small program does.
func keyFor(tab string) string {
	return (tab + strings.Repeat("k", toolrelay.KeyLen))[:toolrelay.KeyLen]
}

type keyIn struct {
	net.Conn
	key string
}

func (k keyIn) Write(b []byte) (int, error) {
	if _, err := k.Conn.Write(toolrelay.WithKey(b, k.key)); err != nil {
		return 0, err
	}
	return len(b), nil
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
	_, err = io.WriteString(claude, keyFor(tab))
	must(h.t, err)
	s := &session{host: h, claude: claude, key: keyFor(tab), line: line, calls: make(chan call, 100)}
	h.t.Cleanup(func() { claude.Close(); line.Close() })
	go func() {
		defer close(s.calls)
		for {
			got, err := fdpass.Receive(line, 1)
			if err != nil || len(got) != 1 {
				return
			}
			line.Write([]byte{0})
			key := make([]byte, toolrelay.KeyLen)
			io.ReadFull(got[0], key)
			m, err := protocol.NewDecoder(got[0]).Next()
			if err != nil {
				got[0].Close()
				continue
			}
			c := call{got[0], string(key), m}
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
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, &sdk.IOTransport{Reader: s.claude, Writer: keyIn{s.claude, s.key}}, nil)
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
	if _, err := io.ReadAll(c.Conn); err != nil {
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
	go io.Copy(big.claude, strings.NewReader(ask+strings.Repeat("x", toolrelay.MaxMessage+1<<11)))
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

// A call goes with the key its request had, whichever session's program it's in, and so
// does the answer, as either end finds a mix-up by that.
func TestEachCallHasItsRequestsKey(t *testing.T) {
	h := start(t)
	one := h.give("one")
	in := bufio.NewReader(one.claude)
	ask := func(key, method, params string) {
		_, err := one.claude.Write(toolrelay.WithKey([]byte(`{"jsonrpc":"2.0","id":7,"method":"`+method+`","params":`+params+"}\n"), key))
		must(t, err)
	}
	told := func() string {
		one.claude.SetReadDeadline(time.Now().Add(long))
		line, err := in.ReadString('\n')
		must(t, err)
		var m struct {
			Result struct {
				Meta map[string]any `json:"_meta"`
			}
		}
		must(t, json.Unmarshal([]byte(line), &m))
		has, _ := m.Result.Meta[toolrelay.MetaKey].(string)
		return has
	}
	ask(one.key, "initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}`)
	if has := told(); has != one.key {
		t.Errorf("the first answer has %q", has)
	}
	io.WriteString(one.claude, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	none := strings.Repeat("-", toolrelay.KeyLen)
	for _, c := range [][3]string{{one.key, one.key, one.key}, {keyFor("two"), keyFor("two"), keyFor("two")}, {"", none, ""}, {"short", none, "short"}} {
		ask(c[0], "tools/call", `{"name":"whoami"}`)
		call := one.next()
		if call.key != c[1] {
			t.Errorf("a request with %q makes a call with %q", c[0], call.key)
		}
		call.answer("x")
		if has := told(); has != c[2] {
			t.Errorf("a request with %q has an answer with %q", c[0], has)
		}
	}
}

// A session that asks and doesn't read the answers is read from no further, until it
// does: what it asks would otherwise fill the memory every session shares.
func TestASessionThatDoesntReadItsAnswers(t *testing.T) {
	h := start(t)
	other, one := h.give("other"), h.give("one")
	still := other.open()
	io.WriteString(one.claude, string(toolrelay.WithKey([]byte(`{"jsonrpc":"2.0","id":"open","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`+"\n"), one.key))+
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	const asks = 1000
	var taken atomic.Int64
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for i := range asks {
			one.claude.Write(toolrelay.WithKey(fmt.Appendf(nil, `{"jsonrpc":"2.0","id":%d,"method":"tools/list","params":{"_meta":{"pad":%q}}}`+"\n", i, strings.Repeat("x", 1000)), one.key))
			taken.Add(1)
		}
	}()
	for was := int64(-1); was != taken.Load(); time.Sleep(time.Second) { // until it takes no more
		was = taken.Load()
	}
	if n := taken.Load(); n > 200 {
		t.Errorf("it took %d of them", n)
	}
	got := use(still, "whoami")
	other.next().answer("me")
	says(t, got, "me")

	in := bufio.NewReader(one.claude)
	one.claude.SetReadDeadline(time.Now().Add(2 * long))
	for range asks + 1 {
		if _, err := in.ReadString('\n'); err != nil {
			t.Fatalf("once it reads, with %d taken: %v", taken.Load(), err)
		}
	}
	<-sent
}

// A session that can't be taken costs only itself: the program goes on with the others.
func TestASessionThatCantBeTaken(t *testing.T) {
	h := start(t)
	other := h.give("other")
	still := other.open()
	a, b, err := fdpass.Pair()
	must(t, err)
	defer a.Close()
	defer b.Close()
	for _, bad := range [][]net.Conn{{a}, {a, b, a}} {
		must(t, fdpass.Send(h.control, bad...))
		got := use(still, "whoami")
		other.next().answer("me")
		says(t, got, "me")
		next := h.give("next")
		got = use(next.open(), "whoami")
		next.next().answer("you")
		says(t, got, "you")
	}
}
