package decisions

import (
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

// stuckTranscript is a transcript whose reader waits until release is called.
func stuckTranscript(t *testing.T) (path string, release func()) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "s.jsonl")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		f, err := os.OpenFile(path, os.O_RDWR, 0) // lets the reader's open through
		if err != nil {
			t.Error(err)
			return
		}
		f.WriteString("{}\n")
		time.Sleep(50 * time.Millisecond)
		f.Close()
	}
	return path, release
}

// anotherSessions adds a decision of tab's that is on another session, so a
// resume in tab reads its transcript.
func anotherSessions(t *testing.T, tab string) {
	t.Helper()
	d := choice("Where it lives", "s9", func(d *store.Decision) { d.Tab = tab })
	if err := store.Open(filepath.Join(store.Root(os.Getenv("HOME")), repo)).Add(&d); err != nil {
		t.Fatal(err)
	}
}

// A restore of many tabs resumes many Claudes, and each one's transcript is
// read. serve must go on reading InOut's answers meanwhile, or every call it
// has made times out. Only tool calls from the tab being resumed wait, as
// they need the decisions it carries over.
func TestServeKeepsReadingWhileASessionResumes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	was := callTool
	callTool = func(_ tools.Env, r tools.Request) (string, bool, *tools.Wait) { return "done", false, nil }
	defer func() { callTool = was }()
	path, release := stuckTranscript(t)
	anotherSessions(t, "t1")
	pr, pw := io.Pipe()
	defer pw.Close()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	go func() {
		io.WriteString(pw, `{"jsonrpc":"2.0","method":"claude/sessionStart","params":{"tab":"t1","session":"s1","source":"resume","cwd":"/","transcriptPath":"`+path+`"}}`+"\n")
		io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":{"tool":"decisions_list","tab":"t1","args":{}}}`+"\n")
		io.WriteString(pw, `{"jsonrpc":"2.0","id":2,"method":"mcp/call","params":{"tool":"decisions_list","tab":"t2","args":{}}}`+"\n")
		io.WriteString(pw, `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"api":1}}`+"\n")
	}()
	defer release()
	waitFor(t, "answers while the transcript is read", func() bool {
		got := answers(t, out)
		_, two := got["2"]
		_, three := got["3"]
		return two && three
	})
	if _, ok := answers(t, out)["1"]; ok {
		t.Error("the resuming tab's own tool call didn't wait for its decisions")
	}
	io.WriteString(pw, `{"jsonrpc":"2.0","id":`+string(request(t, out, "tabs/list").ID)+`,"result":[]}`+"\n")
	waitFor(t, "the transcript to be read", func() bool { // opened to write, only once there is a reader
		f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return false
		}
		f.Close()
		return true
	})
	release()
	waitFor(t, "the resuming tab's answer", func() bool { _, ok := answers(t, out)["1"]; return ok })
	io.WriteString(pw, `{"jsonrpc":"2.0","id":4,"method":"shutdown"}`+"\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
}

func TestTabEventsKeepATabsOrder(t *testing.T) {
	var e tabEvents
	hold := make(chan struct{})
	var got []int
	e.add("a", func() { <-hold; got = append(got, 1) })
	e.add("a", func() { got = append(got, 2) })
	other := make(chan struct{})
	e.add("b", func() { close(other) })
	<-other // b doesn't wait for a
	wait := e.pending("a")
	close(hold)
	<-wait
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("ran %v, want 1 then 2", got)
	}
	waitFor(t, "a to be forgotten", func() bool { return e.pending("a") == nil })
}

// What moves a tab to its new session waits for the resume before it, and
// otherwise runs at once.
func TestInOrderWaitsOnlyBehindTheTabsOwnEvents(t *testing.T) {
	var e tabEvents
	ran := false
	e.inOrder("a", func() { ran = true })
	if !ran {
		t.Fatal("with nothing before it, it didn't run at once")
	}
	hold := make(chan struct{})
	var got []int
	e.add("a", func() { <-hold; got = append(got, 1) })
	e.inOrder("a", func() { got = append(got, 2) })
	other := false
	e.inOrder("b", func() { other = true })
	if !other {
		t.Error("another tab waited")
	}
	if left := e.finish(time.Millisecond); len(left) != 1 || left[0] != "a" {
		t.Errorf("not finished: %v, want a", left)
	}
	wait := e.pending("a")
	close(hold)
	<-wait
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("ran %v, want 1 then 2", got)
	}
}

// InOut drops a tool's reply after 10 seconds, so a call that has waited too
// long for a resume says so and does nothing, or Claude would add it twice.
func TestAToolCallGivesUpOnALongResume(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	was, wasWait := callTool, clarityWait
	var ran atomic.Bool
	callTool = func(tools.Env, tools.Request) (string, bool, *tools.Wait) { ran.Store(true); return "done", false, nil }
	clarityWait = 50 * time.Millisecond
	defer func() { callTool, clarityWait = was, wasWait }()
	path, release := stuckTranscript(t)
	anotherSessions(t, "t1")
	pr, pw := io.Pipe()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	defer func() { release(); pw.Close(); <-done }()
	io.WriteString(pw, `{"jsonrpc":"2.0","method":"claude/sessionStart","params":{"tab":"t1","session":"s1","source":"resume","cwd":"/","transcriptPath":"`+path+`"}}`+"\n")
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":{"tool":"decisions_add","tab":"t1","args":{}}}`+"\n")
	waitFor(t, "an answer", func() bool { _, ok := answers(t, out)["1"]; return ok })
	if ran.Load() {
		t.Error("the tool ran though the call had been given up on")
	}
}
