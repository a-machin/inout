package toolrelay

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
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
	t        *testing.T
	socket   string
	ln       net.Listener
	conns    chan *line // each connection to InOut
	whole    chan *line // and each whole program started
	claude   *line
	wasAgain chan bool
	again    bool // what the last connection, or whole program, was told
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
		Args       struct {
			Folder, OfferWait string
			Again             bool
		}
	}
	json.Unmarshal([]byte(l.next()), &ask)
	if ask.Op != "tools" || ask.Caller != "tab1" || ask.Args.Folder != "/work/kitchen" || ask.Args.OfferWait != "3" {
		w.t.Fatalf("it asked %+v", ask)
	}
	w.again = ask.Args.Again
	l.say(reply)
	return l
}

const yes = `{"type":"reply","data":{"run":"1"}}`

// asRun is yes from the nth run of InOut, so the cut before it was a restart.
func asRun(n int) string { return strings.Replace(yes, "1", strconv.Itoa(n), 1) }

// own is the next whole program it starts.
func (w *world) own() *line {
	w.t.Helper()
	select {
	case l := <-w.whole:
		w.again = <-w.wasAgain
		return l
	case <-time.After(20 * time.Second):
		w.t.Fatal("it didn't start the whole program")
	}
	return nil
}

// start is a relay that has been taken, with its first connection.
func start(t *testing.T) (*world, *line) {
	t.Helper()
	dir, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	w := &world{t: t, socket: filepath.Join(dir, "s"), conns: make(chan *line, 100), whole: make(chan *line, 100), wasAgain: make(chan bool, 100)}
	w.listen()
	t.Cleanup(func() { w.ln.Close() })
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	w.claude = newLine(t, outR, inW)
	o := Options{In: inR, Out: outW, Folder: "/work/kitchen",
		Env: func(k string) string {
			return map[string]string{"INOUT_SOCKET": w.socket, "INOUT_TAB_ID": "tab1", "INOUT_OFFER_WAIT": "3"}[k]
		},
		Whole: func(again bool) (io.ReadWriteCloser, error) {
			w.wasAgain <- again
			mine, its := net.Pipe()
			w.whole <- newLine(t, its, its)
			return mine, nil
		}}
	first := make(chan io.ReadWriteCloser, 1)
	var run string
	go func() { nc, r, _ := dial(o, false); run = r; first <- nc }()
	l := w.inout(yes)
	done := make(chan struct{})
	nc := <-first
	go func() { Run(o, nc, run); close(done) }()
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
	return w.backFrom(yes)
}

func (w *world) backFrom(reply string) *line {
	w.t.Helper()
	l := w.inout(reply)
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
			io.WriteString(l.w, asRun(n)+"\n")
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
	const off = `{"id":7,"jsonrpc":"2.0","result":{"content":[{"text":"InOut isn't running.","type":"text"}]}}`
	for { // one said before it has seen the cut may have been done
		w.claude.say(post)
		if says := w.claude.next(); says == off {
			break
		} else if text := toolError(t, says, "7"); text != cutOff {
			t.Fatal(text)
		}
	}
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
	whole := w.own()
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
		r := &relay{o: Options{Out: outW, Env: func(string) string { return "/nowhere" }}, server: from, again: true, waiting: map[string]*pending{"7": {id: []byte("7"), call: true}}}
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
	l = w.backFrom(asRun(2))
	l.hears(list)
	l.say(listed)
	w.claude.hears(listed)
	w.claude.say(post)
	l.hears(post)
}

// With no program for every session, it runs a whole one of its own.
func TestWithNoSharedProgram(t *testing.T) {
	w, l := opened(t)
	l.w.Close()
	raw, _ := json.Marshal(NoShare)
	w.inout(`{"type":"reply","error":` + string(raw) + `}`)
	whole := w.own()
	whole.hears(hello)
	whole.say(welcome)
	whole.hears(helloed)
	w.claude.say(read)
	whole.hears(read)
}

// A session whose message was under way both times the shared program ended may be
// what ends it, so it has a whole one of its own from then on.
func TestUnderWayInTwoCrashes(t *testing.T) {
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for _, say := range []string{post, list} {
		w, l := opened(t)
		w.claude.say(say)
		l.hears(say)
		l.w.Close()
		if say == post {
			toolError(t, w.claude.next(), "7")
		}
		l = w.back()
		if say == post {
			w.claude.say(post)
		}
		l.hears(say) // the list is asked for again by itself
		l.w.Close()
		if say == post {
			toolError(t, w.claude.next(), "7")
		}
		w.inout(yes) // the same InOut, so it was the program that ended
		for range 2 {
			whole := w.own()
			whole.hears(hello)
			whole.say(welcome)
			whole.hears(helloed)
			if say == list {
				whole.hears(list)
			}
			whole.w.Close() // and it's never given the shared one again
		}
		if len(w.conns) > 0 {
			t.Error("it asked InOut again")
		}
	}
}

// Claude's opening message can be what ends it.
func TestCrashesAtTheWelcome(t *testing.T) {
	w, l := start(t)
	w.claude.say(hello)
	l.hears(hello)
	l.w.Close()
	l = w.inout(yes)
	l.hears(hello)
	l.w.Close()
	w.inout(yes)
	whole := w.own()
	whole.hears(hello)
	whole.say(welcome)
	w.claude.hears(welcome)
}

// Neither InOut restarting nor a crash between its calls counts against a session.
func TestCrashesThatArentItsOwn(t *testing.T) {
	w, l := opened(t)
	reply := yes
	for i := range 6 {
		if i%2 == 0 {
			w.claude.say(post)
			l.hears(post)
			reply = asRun(i + 2) // InOut restarted
		}
		l.w.Close()
		if i%2 == 0 {
			toolError(t, w.claude.next(), "7")
		}
		l = w.backFrom(reply)
	}
	w.claude.say(read)
	l.hears(read)
	if len(w.whole) > 0 {
		t.Error("it started the whole program")
	}
}

// A message too long for the shared program isn't passed on, and the session
// carries on.
func TestAMessageTooLong(t *testing.T) {
	w, l := opened(t)
	long := func(id string) string {
		return `{"jsonrpc":"2.0",` + id + `"method":"tools/call","params":{"name":"open_side_view","arguments":{"text":"` + strings.Repeat("x", MaxMessage) + `"}}}`
	}
	w.claude.say(long(`"id":7,`))
	if says := toolError(t, w.claude.next(), "7"); !strings.Contains(says, "4 MB") || !strings.Contains(says, "nothing was done") {
		t.Errorf("it says %q", says)
	}
	w.claude.say(long("")) // one with no answer to give
	most := `{"jsonrpc":"2.0","id":"r","method":"tools/call","params":{"x":"`
	most += strings.Repeat("x", MaxMessage-len(most)-len(`"}}`)-1) + `"}}`
	w.claude.say(most)
	l.hears(most)
	l.say(reads)
	w.claude.hears(reads)
}

// A whole program that keeps ending before it's ready isn't started for ever. It's
// tried again when Claude next asks for something.
func TestAWholeProgramThatWontOpen(t *testing.T) {
	defer firstAgain.Store(firstAgain.Swap(int64(5 * time.Millisecond)))
	w, l := opened(t)
	l.w.Close()
	raw, _ := json.Marshal(NoShare)
	starts := func() (n int) {
		for {
			select {
			case nc := <-w.conns:
				nc.next()
				nc.say(`{"type":"reply","error":` + string(raw) + `}`)
			case whole := <-w.whole:
				n++
				whole.hears(hello)
				whole.w.Close()
			case <-time.After(time.Second):
				return n
			}
		}
	}
	if n := starts(); n != wholeTries {
		t.Errorf("it was started %d times", n)
	}
	for _, ask := range []string{read, `{"jsonrpc":"2.0","id":"r","method":"tools/list"}`} {
		go w.claude.say(ask)
		if n := starts(); n != 1 {
			t.Errorf("for a message it was started %d times", n)
		}
		if says := w.claude.next(); !strings.Contains(says, cantRun) {
			t.Errorf("it says %q", says)
		}
	}
}

const key = "abcdefghijklmnopqrstuvwxyz"

// openedWithKey is opened, by an InOut that gives the session a key.
func openedWithKey(t *testing.T) (*world, *line) {
	t.Helper()
	w, l := opened(t)
	l.w.Close()
	return w, w.backWithKey()
}

func (w *world) backWithKey() *line {
	w.t.Helper()
	l := w.inout(strings.Replace(yes, `"1"`, `"1","key":"`+key+`"`, 1))
	// The key comes before the first message, with no line's end.
	if first := l.next(); !strings.HasPrefix(first, key+`{`) || !strings.Contains(first, `"inout/session":"`+key+`"`) {
		w.t.Fatalf("it said %s", first)
	}
	l.say(withKeyIn(welcome, key))
	l.hears(helloed)
	return l
}

// withKeyIn is an answer as the shared program gives it for a request with key.
func withKeyIn(answer, key string) string {
	return strings.Replace(answer, `"result":{`, `"result":{"_meta":{"inout/session":"`+key+`"},`, 1)
}

// What a session asks has its key, and what it's told has it taken out again.
func TestTheKeyGoesWithEachRequest(t *testing.T) {
	w, l := openedWithKey(t)
	w.claude.say(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"x","arguments":{"text":"<a> & 1.50"},"_meta":{"progressToken":3}}}`)
	if got := l.next(); got != `{"id":7,"jsonrpc":"2.0","method":"tools/call","params":{"_meta":{"inout/session":"`+key+`","progressToken":3},"arguments":{"text":"<a> & 1.50"},"name":"x"}}` {
		t.Errorf("it said %s", got)
	}
	l.say(withKeyIn(`{"jsonrpc":"2.0","id":7,"result":{"content":[]}}`, key))
	w.claude.hears(`{"id":7,"jsonrpc":"2.0","result":{"content":[]}}`)
}

// An answer with another session's key, or none, isn't passed on. The call may have been
// done, and the connection isn't used again.
func TestAnAnswerThatIsAnothersIsntPassedOn(t *testing.T) {
	const answer = `{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"the surprise party"}]}}`
	for _, wrong := range []string{answer, withKeyIn(answer, strings.Repeat("z", len(key)))} {
		w, l := openedWithKey(t)
		w.claude.say(post)
		l.next()
		l.say(wrong)
		if says := toolError(t, w.claude.next(), "7"); says != cutOff {
			t.Errorf("Claude is told %q", says)
		}
		w.backWithKey()
	}
}

// Once Claude has had its opening answer, the tools it's connected to next are told so,
// or they'd have the session given the plugins' instructions again.
func TestAConnectionAfterTheFirstSaysSo(t *testing.T) {
	w, l := start(t)
	if w.again {
		t.Error("the first does")
	}
	w.claude.say(hello)
	l.hears(hello)
	l.w.Close() // before it's answered
	l = w.inout(yes)
	if w.again {
		t.Error("the one that answers Claude's opening message does")
	}
	l.hears(hello)
	l.say(welcome)
	w.claude.hears(welcome)
	w.claude.say(helloed)
	l.hears(helloed)
	l.w.Close()
	l = w.back()
	if !w.again {
		t.Error("the next doesn't")
	}
	l.w.Close()
	w.inout(`{"type":"reply","error":"` + NoShare + `"}`)
	w.again = false
	if w.own(); !w.again {
		t.Error("a whole program doesn't know")
	}
}

// The library writes an id's characters its own way.
func TestAnIdWrittenAnotherWay(t *testing.T) {
	w, l := opened(t)
	for asks, has := range map[string]string{`"<a> & b"`: `"\u003ca\u003e \u0026 b"`, `"\u0061"`: `"a"`, `7.0`: `7`, `7`: `7`, `"7"`: `"7"`} {
		w.claude.say(`{"jsonrpc":"2.0","id":` + asks + `,"method":"tools/call","params":{"name":"x"}}`)
		l.next()
		answer := `{"jsonrpc":"2.0","id":` + has + `,"result":{"content":[]}}`
		l.say(answer)
		w.claude.hears(answer)
	}
	if idKey([]byte(`7`)) == idKey([]byte(`"7"`)) {
		t.Error("a number and text are the same")
	}
	w.claude.say(`{"jsonrpc":"2.0","id":"<a>","method":"tools/call","params":{"name":"x"}}`)
	l.next()
	l.w.Close()
	if says := toolError(t, w.claude.next(), `"\u003ca\u003e"`); says != cutOff {
		t.Errorf("cut off, it says %q", says)
	}
}

// An error has no key, so one could be another session's, and the library's repeat what
// was sent.
func TestAnErrorThatCouldBeAnothersIsntPassedOn(t *testing.T) {
	w, l := openedWithKey(t)
	w.claude.say(post)
	l.next()
	l.say(`{"jsonrpc":"2.0","id":7,"error":{"code":-32602,"message":"not yours"}}`)
	if says := toolError(t, w.claude.next(), "7"); says != noKey {
		t.Errorf("Claude is told %s", says)
	}
}

// A list of messages is refused, each request in it by its id, and the server is sent
// none of it.
func TestAListOfCallsIsRefused(t *testing.T) {
	w, l := openedWithKey(t)
	w.claude.say(`[` + post + `,` + helloed + `,{"jsonrpc":"2.0","id":"p","method":"ping"}]`)
	if says := toolError(t, w.claude.next(), "7"); says != aList {
		t.Errorf("a call is told %q", says)
	}
	for _, id := range []string{`"p"`, `null`} {
		if says := w.claude.next(); !strings.Contains(says, `"id":`+id) || !strings.Contains(says, "one at a time") {
			t.Errorf("%s is told %s", id, says)
		}
		if id != `null` {
			w.claude.say(` []`)
		}
	}
	w.claude.say(read)
	if got := l.next(); !strings.Contains(got, "forum_read") {
		t.Errorf("the server was sent %s", got)
	}
}

const (
	discover   = `{"jsonrpc":"2.0","id":"probe","method":"server/discover","params":{}}`
	discovered = `{"jsonrpc":"2.0","id":"probe","result":{"instructions":"x"}}`
	listen     = `{"jsonrpc":"2.0","id":"listen:0","method":"subscriptions/listen","params":{}}`
	listening  = `{"jsonrpc":"2.0","method":"notifications/subscriptions/acknowledged","params":{"_meta":{"io.modelcontextprotocol/subscriptionId":"listen:0"}}}`
)

// The protocol of 2026 has no opening message. Claude asks what the server is, and
// leaves a request open for as long as it runs, to be told of changes. A cut doesn't
// show: told that request had failed, Claude asks for the list of tools again, and one
// that has changed since costs the session's whole prompt.
func TestTheProtocolWithNoOpeningMessage(t *testing.T) {
	w, l := start(t)
	w.claude.say(discover)
	l.hears(discover)
	l.w.Close() // before it's answered
	l = w.inout(yes)
	if w.again {
		t.Error("the connection that tells Claude what it is says that has been done")
	}
	l.hears(discover) // it changes nothing, so it's asked again
	l.say(discovered)
	w.claude.hears(discovered)
	w.claude.say(listen)
	l.hears(listen)
	l.say(listening)
	w.claude.hears(listening)
	for range crashes + 1 { // a request that's only open isn't what ended the program
		l.w.Close()
		l = w.inout(yes)
		if !w.again {
			t.Error("a later connection doesn't say so")
		}
		l.hears(listen)
		l.say(listening)
		w.claude.say(post)
		l.hears(post)
		l.say(posted)
		w.claude.hears(posted) // and nothing before it
	}
	const cancel = `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"listen:0"}}`
	w.claude.say(cancel)
	l.hears(cancel)
	l.w.Close()
	l = w.inout(yes)
	w.claude.say(read)
	l.hears(read)
}

// A Claude that opens in a way this doesn't know has a whole program of its own from the
// start: what it said first couldn't be said again after a cut, which would leave it with
// no tools. What it says goes on as it is.
func TestAnOpeningItDoesntKnow(t *testing.T) {
	w, l := start(t)
	const ping, hi, new = `{"jsonrpc":"2.0","id":"p","method":"ping"}`, `{"jsonrpc":"2.0","id":1,"method":"server/hello","params":{"a":1.50},"b":"<c>"}`, `{"jsonrpc":"2.0","method":"notifications/new"}`
	w.claude.say(ping) // says nothing of how it opens
	l.hears(ping)
	const pong = `{"jsonrpc":"2.0","id":"p","result":{}}`
	l.say(pong)
	w.claude.hears(pong)
	w.claude.say(hi)
	own := w.own()
	own.hears(hi)
	w.claude.say(new)
	own.hears(new)
	const answer = `{"jsonrpc":"2.0","id":1,"result":{"z":1}}`
	own.say(answer)
	w.claude.hears(answer)
}

// Once it's open, anything else goes on as it is as well, both ways.
func TestAMessageItDoesntKnow(t *testing.T) {
	w, l := opened(t)
	for _, m := range []string{`{"jsonrpc":"2.0","id":9,"method":"tools/other","params":[1.50,"<x>"],"b":1}`, `{"jsonrpc":"2.0","method":"notifications/new"}`, `{"jsonrpc":"2.0","id":"s","result":{}}`, `{"odd":1}`} {
		w.claude.say(m)
		l.hears(m)
	}
	for _, m := range []string{`{"jsonrpc":"2.0","id":9,"result":{"z":1.50}}`, `{"jsonrpc":"2.0","method":"notifications/other"}`, `{"jsonrpc":"2.0","id":"s","method":"roots/other"}`, `{"odd":2}`} {
		l.say(m)
		w.claude.hears(m)
	}
}

// A whole program that Claude's call started has that call, whatever the ones before it
// did, so Claude is never told that nothing was done.
func TestACallAfterManyWholeProgramsEnded(t *testing.T) {
	const wait = 20 * time.Millisecond // it doubles each time
	defer firstAgain.Store(firstAgain.Swap(int64(wait)))
	w, l := opened(t)
	l.w.Close()
	raw, _ := json.Marshal(NoShare)
	starts := func() *line {
		w.inout(`{"type":"reply","error":` + string(raw) + `}`)
		whole := w.own()
		whole.hears(hello)
		return whole
	}
	for range wholeTries {
		starts().w.Close()
	}
	// The wait to connect again is under way, and Claude's call comes first.
	w.claude.say(post)
	whole := starts()
	whole.say(welcome)
	whole.hears(helloed, post)
	time.Sleep(2 * wait << wholeTries) // it's over
	w.claude.quiet()
	whole.say(posted)
	w.claude.hears(posted)
}

// A request under way when the session moves to a program of its own is answered.
func TestAnOpeningItDoesntKnowAfterAnother(t *testing.T) {
	w, l := start(t)
	const ping, hi = `{"jsonrpc":"2.0","id":"p","method":"ping"}`, `{"jsonrpc":"2.0","id":1,"method":"server/hello"}`
	w.claude.say(ping)
	l.hears(ping)
	w.claude.say(hi)
	w.own().hears(hi)
	if says := w.claude.next(); !strings.Contains(says, `"id":"p"`) {
		t.Errorf("it says %s", says)
	}
}

// An error to an opening request has nothing of a session's, and Claude goes by what it
// says: which versions of the protocol there are. One that repeats a key is left out.
// Claude hasn't been told what the tools are by either.
func TestAnErrorToAnOpeningRequest(t *testing.T) {
	const versions = `{"jsonrpc":"2.0","id":"probe","error":{"code":-32022,"message":"unsupported protocol version","data":{"supported":["2026-07-28"],"requested":"2027-01-01"}}}`
	for _, c := range []struct{ asks, says, want string }{
		{discover, versions, versions},
		{hello, strings.Replace(versions, `"probe"`, `1`, 1), strings.Replace(versions, `"probe"`, `1`, 1)},
		{discover, strings.Replace(versions, "2027-01-01", key, 1), ""},
		{discover, strings.Replace(versions, "2027-01-01", MetaKey, 1), ""},
	} {
		w, l := start(t)
		l.w.Close()
		l = w.inout(strings.Replace(yes, `"1"`, `"2","key":"`+key+`"`, 1))
		w.claude.say(c.asks)
		l.next()
		l.say(c.says)
		if got := w.claude.next(); c.want != "" && got != c.want || strings.Contains(got, key) || strings.Contains(got, MetaKey) {
			t.Errorf("for %s it's told %s", c.says, got)
		}
		l.w.Close()
		if w.inout(yes); w.again {
			t.Error("the next connection says Claude has been told what the tools are")
		}
	}
}
