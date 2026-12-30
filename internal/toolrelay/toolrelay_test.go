package toolrelay

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	hello   = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{}}`
	helloed = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	welcome = `{"jsonrpc":"2.0","id":0,"result":{"who":"inout"}}`
	post    = `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"forum_post"}}`
	posted  = `{"jsonrpc":"2.0","id":7,"result":{"content":[]}}`
	read    = `{"jsonrpc":"2.0","id":"r","method":"tools/call","params":{"name":"forum_read"}}`
	reads   = `{"jsonrpc":"2.0","id":"r","result":{"content":[]}}`
)

// world is a relay with the test as its Claude and as InOut.
type world struct {
	t      *testing.T
	socket string
	ln     net.Listener
	conns  chan *line // each connection to InOut
	whole  chan *line // and each whole program started
	claude *line
}

// line is one end of a connection, read a message at a time.
type line struct {
	t    *testing.T
	w    io.WriteCloser
	msgs chan string // closed at its end
}

func newLine(t *testing.T, r io.Reader, w io.WriteCloser) *line {
	l := &line{t: t, w: w, msgs: make(chan string, 100)}
	go func() {
		defer close(l.msgs)
		in := bufio.NewReader(r)
		for {
			s, err := in.ReadString('\n')
			if err != nil {
				return
			}
			l.msgs <- strings.TrimSpace(s)
		}
	}()
	return l
}

func (l *line) say(msgs ...string) {
	l.t.Helper()
	for _, m := range msgs {
		if _, err := io.WriteString(l.w, m+"\n"); err != nil {
			l.t.Fatal(err)
		}
	}
}

func (l *line) next() string {
	l.t.Helper()
	select {
	case m, ok := <-l.msgs:
		if !ok {
			l.t.Fatal("it ended")
		}
		return m
	case <-time.After(20 * time.Second):
		l.t.Fatal("nothing came")
	}
	return ""
}

func (l *line) hears(want ...string) {
	l.t.Helper()
	for _, w := range want {
		if got := l.next(); got != w {
			l.t.Fatalf("got %s\nwant %s", got, w)
		}
	}
}

// quiet is that nothing more has come. What's said next comes after it, so it's
// used once something later has been heard.
func (l *line) quiet() {
	l.t.Helper()
	select {
	case m, ok := <-l.msgs:
		if ok {
			l.t.Fatalf("it also got %s", m)
		}
	default:
	}
}

func (w *world) listen() {
	w.t.Helper()
	ln, err := net.Listen("unix", w.socket)
	if err != nil {
		w.t.Fatal(err)
	}
	w.ln = ln
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			w.conns <- newLine(w.t, nc, nc)
		}
	}()
}

// inout is the next connection, once it has asked for the tools and been told reply.
func (w *world) inout(reply string) *line {
	w.t.Helper()
	var l *line
	select {
	case l = <-w.conns:
	case <-time.After(20 * time.Second):
		w.t.Fatal("it didn't connect")
	}
	var ask struct {
		Op, Caller string
		Args       struct{ Folder, OfferWait string }
	}
	json.Unmarshal([]byte(l.next()), &ask)
	if ask.Op != "tools" || ask.Caller != "tab1" || ask.Args.Folder != "/work/kitchen" || ask.Args.OfferWait != "3" {
		w.t.Fatalf("it asked %+v", ask)
	}
	l.say(reply)
	return l
}

const yes = `{"type":"reply"}`

// start is a relay that has been taken, with its first connection.
func start(t *testing.T) (*world, *line) {
	t.Helper()
	dir, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	w := &world{t: t, socket: filepath.Join(dir, "s"), conns: make(chan *line, 100), whole: make(chan *line, 100)}
	w.listen()
	t.Cleanup(func() { w.ln.Close() })
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	w.claude = newLine(t, outR, inW)
	o := Options{In: inR, Out: outW, Folder: "/work/kitchen",
		Env: func(k string) string {
			return map[string]string{"INOUT_SOCKET": w.socket, "INOUT_TAB_ID": "tab1", "INOUT_OFFER_WAIT": "3"}[k]
		},
		Whole: func() (io.ReadWriteCloser, error) {
			mine, its := net.Pipe()
			w.whole <- newLine(t, its, its)
			return mine, nil
		}}
	first := make(chan io.ReadWriteCloser, 1)
	go func() { nc, _ := dial(o); first <- nc }()
	l := w.inout(yes)
	done := make(chan struct{})
	nc := <-first
	go func() { Run(o, nc); close(done) }()
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("it didn't end with Claude")
		}
	})
	return w, l
}

// opened is start once Claude and InOut have said hello.
func opened(t *testing.T) (*world, *line) {
	t.Helper()
	w, l := start(t)
	w.claude.say(hello)
	l.hears(hello)
	l.say(welcome)
	w.claude.hears(welcome)
	w.claude.say(helloed)
	l.hears(helloed)
	return w, l
}

// back is the connection after a cut, once it has been told Claude's opening.
func (w *world) back() *line {
	w.t.Helper()
	l := w.inout(yes)
	l.hears(hello)
	l.say(`{"jsonrpc":"2.0","method":"notifications/message","params":{}}`, welcome) // the first isn't the answer
	l.hears(helloed)
	return l
}

func toolError(t *testing.T, msg, id string) string {
	t.Helper()
	var m struct {
		ID     json.RawMessage
		Result struct {
			IsError bool
			Content []struct{ Type, Text string }
		}
	}
	if json.Unmarshal([]byte(msg), &m) != nil || string(m.ID) != id || !m.Result.IsError || len(m.Result.Content) != 1 || m.Result.Content[0].Type != "text" {
		t.Fatalf("not a tool's error for %s: %s", id, msg)
	}
	return m.Result.Content[0].Text
}

// InOut has carried out the call when the connection is cut. Claude is told it may
// have been done, and it's never sent again.
func TestACallCutOffIsNeverSentAgain(t *testing.T) {
	w, l := opened(t)
	w.claude.say(post)
	l.hears(post) // it's done from here
	l.w.Close()
	if says := toolError(t, w.claude.next(), "7"); !strings.Contains(says, "may or may not have been done") {
		t.Errorf("it says %q", says)
	}
	l = w.back()
	w.claude.say(read)
	l.hears(read) // and not the post before it
	l.say(reads)
	w.claude.hears(reads) // and no second welcome or answer before it
	w.claude.quiet()
}

// The answer was cut off part of the way through.
func TestHalfAnAnswerIsNone(t *testing.T) {
	w, l := opened(t)
	w.claude.say(post)
	l.hears(post)
	io.WriteString(l.w, posted[:20])
	l.w.Close()
	toolError(t, w.claude.next(), "7")
	w.back()
}

// One of two calls was answered before the cut.
func TestOnlyWhatIsWaitingIsCutOff(t *testing.T) {
	w, l := opened(t)
	w.claude.say(read, post)
	l.hears(read, post)
	l.say(posted)
	w.claude.hears(posted)
	w.claude.say(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{}}`)
	l.next()
	w.claude.say(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":9}}`)
	l.next()
	l.w.Close()
	toolError(t, w.claude.next(), `"r"`)
	l = w.back()
	w.claude.say(post)
	l.hears(post)
	l.say(posted)
	w.claude.hears(posted) // nothing for the one answered or the one cancelled
}

// Between calls, Claude notices nothing.
func TestARestartBetweenCalls(t *testing.T) {
	w, l := opened(t)
	for range 3 {
		l.w.Close()
		l = w.back()
	}
	w.claude.say(post)
	l.hears(post)
	l.say(posted)
	w.claude.hears(posted)
	w.claude.quiet()
}

// Many calls are made while the connection is cut again and again: each gets one
// answer, and InOut has each at most once.
func TestCallsThroughManyCuts(t *testing.T) {
	w, l := opened(t)
	const calls = 300
	had := map[string]int{}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for n := 0; ; n++ {
			select {
			case <-stop:
				return
			case m, ok := <-l.msgs:
				if !ok {
					l = nil
				} else {
					had[m]++
					var got message
					json.Unmarshal([]byte(m), &got)
					if n%5 == 4 {
						l.w.Close() // done, and not answered
					} else {
						io.WriteString(l.w, `{"jsonrpc":"2.0","id":`+string(got.ID)+`,"result":{"content":[]}}`+"\n")
						continue
					}
				}
			}
			for l != nil { // what it had been sent already is done too
				m, ok := <-l.msgs
				if !ok {
					break
				}
				had[m]++
			}
			select {
			case <-stop:
				return
			case l = <-w.conns:
			}
			<-l.msgs
			io.WriteString(l.w, yes+"\n")
			<-l.msgs
			io.WriteString(l.w, welcome+"\n")
			<-l.msgs
		}
	}()
	answers := map[string]int{}
	for i := range calls {
		id, _ := json.Marshal(i + 100)
		w.claude.say(`{"jsonrpc":"2.0","id":` + string(id) + `,"method":"tools/call","params":{}}`)
		if i%3 == 0 {
			continue
		}
		var m message
		json.Unmarshal([]byte(w.claude.next()), &m)
		answers[string(m.ID)]++
	}
	for len(answers) < calls {
		var m message
		json.Unmarshal([]byte(w.claude.next()), &m)
		answers[string(m.ID)]++
	}
	close(stop)
	<-stopped
	w.claude.quiet()
	for id, n := range answers {
		if n != 1 {
			t.Errorf("%s was answered %d times", id, n)
		}
	}
	for m, n := range had {
		if n != 1 {
			t.Errorf("InOut had it %d times: %s", n, m)
		}
	}
}

// With no InOut each call says so, as today, and works once it's back.
func TestWithNoInOut(t *testing.T) {
	w, l := opened(t)
	w.ln.Close()
	l.w.Close()
	w.claude.say(post)
	w.claude.hears(`{"id":7,"jsonrpc":"2.0","result":{"content":[{"text":"InOut isn't running.","type":"text"}]}}`)
	w.claude.say(`{"jsonrpc":"2.0","id":8,"method":"ping"}`)
	w.claude.hears(`{"id":8,"jsonrpc":"2.0","result":{}}`)
	os.Remove(w.socket)
	w.listen()
	l = w.back()
	w.claude.say(post)
	l.hears(post)
}

// One that InOut won't have, as while it's still bringing the tab back, is told
// why, and tries again.
func TestRefusedThenTaken(t *testing.T) {
	w, l := opened(t)
	l.w.Close()
	w.inout(`{"type":"reply","error":"not yet"}`)
	said := make(chan struct{})
	go func() { defer close(said); w.claude.say(post) }()
	w.inout(`{"type":"reply","error":"not yet"}`)
	<-said
	for {
		select {
		case l := <-w.conns: // it tries by itself too
			l.next()
			l.say(`{"type":"reply","error":"not yet"}`)
			continue
		case m := <-w.claude.msgs:
			if says := toolError(t, m, "7"); says != "not yet" {
				t.Errorf("it says %q", says)
			}
		}
		break
	}
	l = w.back()
	w.claude.say(read)
	l.hears(read)
	if len(w.whole) > 0 {
		t.Error("it started the whole program, which would be refused too")
	}
}

// Cut before Claude's hello was answered, it has its answer from the next.
func TestCutBeforeTheWelcome(t *testing.T) {
	w, l := start(t)
	w.claude.say(hello)
	l.hears(hello)
	l.w.Close()
	l = w.inout(yes)
	l.hears(hello)
	l.say(welcome)
	w.claude.hears(welcome)
	w.claude.say(helloed)
	l.hears(helloed)
	w.claude.say(post)
	l.hears(post)
	l.say(posted)
	w.claude.hears(posted)
}

// After going back to an InOut that can't run the tools for it, it carries on with
// the whole program, which is told Claude's opening messages.
func TestAnOlderInOut(t *testing.T) {
	w, l := opened(t)
	w.claude.say(post)
	l.hears(post)
	l.w.Close()
	toolError(t, w.claude.next(), "7")
	w.inout(`{"type":"reply","error":"the server doesn't know the call \"tools\""}`)
	whole := <-w.whole
	whole.hears(hello)
	whole.say(welcome)
	whole.hears(helloed)
	w.claude.say(read)
	whole.hears(read)
	whole.say(reads)
	w.claude.hears(reads)
	// And when that ends it asks InOut again.
	whole.w.Close()
	w.back()
}

// The answer had come, and wasn't passed on yet, as the connection was found to be
// cut. Claude is told one thing or the other, not both.
func TestAnAnswerThatCameWithTheCut(t *testing.T) {
	for _, first := range []string{"the cut", "the answer"} {
		outR, outW := io.Pipe()
		claude := newLine(t, outR, nil)
		from, _ := net.Pipe()
		r := &relay{o: Options{Out: outW, Env: func(string) string { return "/nowhere" }}, server: from, waiting: map[string]*pending{"7": {call: true}}}
		if first == "the cut" {
			r.cut(from)
			r.answered(from, []byte(posted+"\n"))
			toolError(t, claude.next(), "7")
		} else {
			r.answered(from, []byte(posted+"\n"))
			r.cut(from)
			claude.hears(posted)
		}
		r.say([]byte("last\n"))
		claude.hears("last")
	}
}

// Asking for the list of tools changes nothing, so it's asked again: a session
// that was told no would have no tools.
func TestTheListIsAskedForAgain(t *testing.T) {
	const list, listed = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`
	w, l := opened(t)
	w.claude.say(list)
	l.hears(list)
	l.w.Close()
	l = w.back()
	l.hears(list)
	l.say(listed)
	w.claude.hears(listed)

	w.ln.Close()
	l.w.Close()
	w.claude.say(list)
	w.claude.say(`{"jsonrpc":"2.0","id":8,"method":"ping"}`)
	w.claude.hears(`{"id":8,"jsonrpc":"2.0","result":{}}`)
	os.Remove(w.socket)
	w.listen()
	l = w.back()
	l.hears(list)
	l.say(listed)
	w.claude.hears(listed)
	w.claude.say(post)
	l.hears(post)
}
