package decisions

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// waitFor waits up to five seconds for ok to hold, failing the test if it doesn't.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// lockedBuffer is a bytes.Buffer safe to write from the peer and read from the test.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestCallMatchesItsAnswer(t *testing.T) {
	out := &lockedBuffer{}
	p := newPeer(out)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- p.read(pr, func(message) {}) }()

	got := make(chan string, 1)
	go func() {
		var res struct{ Name string }
		if err := p.call("tab/get", map[string]any{"tab": "t1"}, &res); err != nil {
			got <- "error: " + err.Error()
			return
		}
		got <- res.Name
	}()
	waitFor(t, "the call", func() bool { return strings.Contains(out.String(), `"method":"tab/get"`) })
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"result":{"name":"main"}}`+"\n")
	if name := <-got; name != "main" {
		t.Fatalf("call returned %q, want main", name)
	}
	pw.Close()
	<-done
}

func TestCallReturnsTheHostsError(t *testing.T) {
	out := &lockedBuffer{}
	p := newPeer(out)
	pr, pw := io.Pipe()
	go p.read(pr, func(message) {})
	got := make(chan error, 1)
	go func() { got <- p.call("tab/get", nil, nil) }()
	waitFor(t, "the call", func() bool { return strings.Contains(out.String(), `"method":"tab/get"`) })
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"no permission"}}`+"\n")
	err := <-got
	if err == nil || err.Error() != "no permission" {
		t.Fatalf("call returned %v, want the host's error", err)
	}
	pw.Close()
}

func TestCallEndsWhenInputEnds(t *testing.T) {
	p := newPeer(&lockedBuffer{})
	pr, pw := io.Pipe()
	go p.read(pr, func(message) {})
	got := make(chan error, 1)
	go func() { got <- p.call("tabs/list", nil, nil) }()
	pw.Close()
	if err := <-got; err == nil || !strings.Contains(err.Error(), "InOut has gone") {
		t.Fatalf("call returned %v, want InOut has gone", err)
	}
}

func TestReadSkipsLinesThatAreNotJSONRPC(t *testing.T) {
	p := newPeer(&lockedBuffer{})
	var methods []string
	in := "not json\n" + `{"jsonrpc":"2.0","method":"a"}` + "\n" + `{"jsonrpc":"2.0","id":"x","result":1}` + "\n" + `{"jsonrpc":"2.0","method":"b"}` + "\n"
	if err := p.read(strings.NewReader(in), func(m message) { methods = append(methods, m.Method) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "a,b" {
		t.Fatalf("handled %v, want a and b", methods)
	}
}

func TestServeAnswersInitializeAndShutdown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"api":1}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"nothing/here"}` + "\n" +
		`{"jsonrpc":"2.0","id":3,"method":"shutdown"}` + "\n"
	pr, pw := io.Pipe()
	go func() {
		io.WriteString(pw, in)
		// Held open: serve must stop on shutdown, not on the input ending.
	}()
	out := &lockedBuffer{}
	if err := run(pr, out, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	pw.Close()
	var answers []message
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m message
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
		if m.Method != "" {
			continue // a request of serve's own, such as tabs/list on start
		}
		answers = append(answers, m)
	}
	if len(answers) != 3 {
		t.Fatalf("got %d answers, want 3: %s", len(answers), out.String())
	}
	var init struct{ API int }
	json.Unmarshal(answers[0].Result, &init)
	if init.API != 1 {
		t.Errorf("initialize answered api %d, want 1", init.API)
	}
	if answers[1].Error == nil || answers[1].Error.Code != codeNoMethod {
		t.Errorf("unknown method answered %+v, want -32601", answers[1])
	}
	if string(answers[2].ID) != "3" || answers[2].Error != nil {
		t.Errorf("shutdown answered %+v", answers[2])
	}
}
