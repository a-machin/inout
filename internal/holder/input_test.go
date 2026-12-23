package holder

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stalled is a holder whose program reads nothing until go is made in dir,
// then writes what it reads to dir/got.
func stalled(t *testing.T) (r *running, dir string) {
	t.Helper()
	dir = shortDir(t)
	r = start(t, dir, "sh", "-c", "stty raw -echo; touch ready; while [ ! -e go ]; do sleep 0.05; done; exec cat > got")
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "ready")); return err == nil }, "raw mode")
	return r, dir
}

func readsAgain(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func got(dir string) []byte {
	b, _ := os.ReadFile(filepath.Join(dir, "got"))
	return b
}

func sendInput(t *testing.T, c *Conn, p string) {
	t.Helper()
	if err := c.Send(Input, []byte(p)); err != nil {
		t.Fatal(err)
	}
}

// What's typed while a program isn't reading waits for it, in order, however
// much the pointer moves meanwhile.
func TestTypedWhileTheProgramIsNotReading(t *testing.T) {
	r, dir := stalled(t)
	c := dial(t, r.opts.Socket)
	var want strings.Builder
	for i := range 20_000 {
		sendInput(t, c, fmt.Sprintf("\x1b[<35;%d;%dM", i%200+1, i%50+1))
		if i%20 == 0 {
			key := string(rune('a' + i/20%26))
			sendInput(t, c, key)
			want.WriteString(key)
		}
	}
	readsAgain(t, dir)
	typed := func() string {
		var out []byte
		for _, part := range bytes.Split(got(dir), []byte("\x1b[<")) {
			_, after, cut := bytes.Cut(part, []byte("M"))
			if !cut {
				after = part
			}
			out = append(out, after...)
		}
		return string(out)
	}
	waitFor(t, func() bool { return len(typed()) >= want.Len() }, "the keys")
	if typed() != want.String() {
		t.Fatal("the keys came in another order")
	}
	if n := len(got(dir)); n > 2*moveRoom {
		t.Errorf("%d bytes came, most of them old moves of the pointer", n)
	}
}

// A server that goes and comes back while the program isn't reading has what
// it sends come after what the one before it sent.
func TestTypedAcrossAServerRestart(t *testing.T) {
	r, dir := stalled(t)
	first := strings.Repeat("a", 5000)
	c := dial(t, r.opts.Socket)
	for i := range 50 {
		sendInput(t, c, first[i*100:(i+1)*100])
	}
	if err := c.Send(InfoRequest, nil); err != nil { // answered once all that has been taken
		t.Fatal(err)
	}
	for f := range c.Frames() {
		if f.Type == Info {
			break
		}
	}
	c.Close()
	c = dial(t, r.opts.Socket)
	second := strings.Repeat("b", 5000)
	for i := range 50 {
		sendInput(t, c, second[i*100:(i+1)*100])
	}
	readsAgain(t, dir)
	waitFor(t, func() bool { return len(got(dir)) >= 10_000 }, "all of it")
	if string(got(dir)) != first+second {
		t.Fatal("the two servers' keys came mixed up")
	}
}

// Typing that is lost, with no room left for it, is said, and again for a key
// after that: the window's line about it goes at the next key.
func TestTypedLostIsSaid(t *testing.T) {
	r, _ := stalled(t)
	c := dial(t, r.opts.Socket)
	chunk := strings.Repeat("x", 1<<20)
	for range inputRoom>>20 + 4 {
		sendInput(t, c, chunk)
	}
	said := func(within time.Duration) (n int) {
		for deadline := time.After(within); ; {
			select {
			case f := <-c.Frames():
				if f.Type == InputLost {
					n++
				}
			case <-deadline:
				return n
			}
		}
	}
	if said(2*time.Second) == 0 {
		t.Fatal("nothing was said")
	}
	sendInput(t, c, "k")
	if n := said(time.Second); n != 1 {
		t.Fatalf("a key lost after that was said %d times, want once", n)
	}
	sendInput(t, c, "\x1b[<35;10;10M")
	if said(300*time.Millisecond) != 0 {
		t.Fatal("a move of the pointer counts as typing")
	}
}

func TestInputQueue(t *testing.T) {
	move, key := []byte("\x1b[<35;10;10M"), []byte("k")
	q := newInputQueue()
	for q.add(move); q.size+len(move) <= moveRoom; {
		q.add(move)
	}
	size := q.size
	if q.add(move); q.size != size {
		t.Fatal("moves go on past their room")
	}
	// Moves make way for what's typed.
	if q.add(bytes.Repeat([]byte("x"), inputRoom-size)) || q.add(key) {
		t.Fatal("typing was lost with moves still waiting")
	}
	if q.size != inputRoom-size+len(key) {
		t.Fatalf("%d bytes wait, want only what was typed", q.size)
	}
	// Once something typed is lost, so is what follows it until there's room
	// again: an enter without its text would run something else.
	if !q.add(make([]byte, inputRoom)) {
		t.Fatal("nothing was said of what was lost")
	}
	size = q.size
	if !q.add([]byte("\r")) || q.size != size {
		t.Fatal("an enter was kept after its text was lost")
	}
	q.done(q.next())
	if q.add(key); q.size != 2*len(key) {
		t.Fatalf("%d bytes wait, want the two keys", q.size)
	}
	// With room again the pointer's moves go too, before anything is typed.
	q.add(make([]byte, inputRoom))
	for q.size > 0 {
		q.done(q.next())
	}
	if q.add(move); q.size != len(move) {
		t.Fatal("a move was dropped with nothing waiting")
	}
}

// Moves of the pointer waiting aren't typing. The one being written counts, as
// the program may have been given the start of it.
func TestTypingWaits(t *testing.T) {
	q := newInputQueue()
	q.add([]byte("\x1b[<35;10;10M"))
	q.add([]byte("\x1b[<35;11;10M"))
	if !q.pause(0) {
		t.Fatal("moves count as typing")
	}
	q.resume()
	move := q.next()
	if q.pause(0) {
		t.Fatal("a move being written doesn't count")
	}
	q.done(move)
	q.add([]byte("k"))
	if q.pause(0) {
		t.Fatal("a key waiting doesn't count")
	}
	q = newInputQueue()
	q.add([]byte("k"))
	p := q.next()
	if q.pause(0) {
		t.Fatal("a key being written doesn't count")
	}
	if q.done(p); !q.pause(0) {
		t.Fatal("a key written counts")
	}
}

// Once a swap has been told that only moves wait, none of them is given to the
// program: the swap could cut it in half. One that fails lets them go on.
func TestNothingIsWrittenDuringASwap(t *testing.T) {
	q := newInputQueue()
	move := []byte("\x1b[<35;10;10M")
	q.add(move)
	if !q.pause(0) {
		t.Fatal("a move waiting counts as typing")
	}
	got := make(chan []byte, 1)
	go func() { got <- q.next() }()
	select {
	case p := <-got:
		t.Fatalf("%q was given out after the swap was let go ahead", p)
	case <-time.After(200 * time.Millisecond):
	}
	q.add([]byte("k")) // wakes the writer
	select {
	case p := <-got:
		t.Fatalf("%q was given out when a key came", p)
	case <-time.After(200 * time.Millisecond):
	}
	q.resume()
	select {
	case p := <-got:
		if !bytes.Equal(p, move) {
			t.Fatalf("%q came first", p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was given out after the swap failed")
	}
	q.done(move)
	if p := q.next(); string(p) != "k" {
		t.Fatalf("then %q", p)
	}
}

// A holder that's told to stop while a swap goes on isn't left waiting.
func TestCloseDuringASwap(t *testing.T) {
	q := newInputQueue()
	q.add([]byte("\x1b[<35;10;10M"))
	q.pause(0)
	got := make(chan []byte, 1)
	go func() { got <- q.next() }()
	q.close()
	select {
	case p := <-got:
		if p != nil {
			t.Fatalf("got %q", p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the writer still waits")
	}
}

func TestIsMove(t *testing.T) {
	for in, want := range map[string]bool{
		"\x1b[<35;10;10M":  true,  // moving
		"\x1b[<32;10;10M":  true,  // dragging
		"\x1b[<51;10;10M":  true,  // moving with ctrl
		"\x1b[<0;10;10M":   false, // a press
		"\x1b[<0;10;10m":   false, // a release
		"\x1b[<64;10;10M":  false, // the wheel
		"\x1b[MC!!":        true,  // moving, the old way
		"\x1b[M !!":        false, // a press
		"\x1b[M`!!":        false, // the wheel
		"a":                false,
		"":                 false,
		"\x1b[<35":         false,
		"\x1b[<35;1;1M ls": false,
	} {
		if isMove([]byte(in)) != want {
			t.Errorf("isMove(%q) = %v", in, !want)
		}
	}
}
