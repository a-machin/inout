package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// TestMain keeps every test off the live InOut and the home folder of whoever
// runs it, and fails the run when a test runs what reaches their clipboard,
// notifications, browser or Claude. internal/testprocs does the same for
// InOut's own packages, which this module doesn't use.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tally-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("INOUT_CONFIG_DIR", filepath.Join(dir, "config"))
	os.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "state"))
	os.Setenv("INOUT_SOCKET", "")
	os.Setenv("INOUT_TAB_ID", "")
	home, bin, log := filepath.Join(dir, "home"), filepath.Join(dir, "outside"), filepath.Join(dir, "reached")
	for _, d := range []string{home, bin} {
		if err := os.Mkdir(d, 0o700); err != nil {
			panic(err)
		}
	}
	for _, name := range []string{"pbcopy", "pbpaste", "wl-copy", "wl-paste", "xclip", "xsel", "osascript", "notify-send", "open", "xdg-open", "claude"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho \"${0##*/} $*\" >> '"+log+"'\nexit 1\n"), 0o700); err != nil {
			panic(err)
		}
	}
	os.Setenv("HOME", home)
	os.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code := m.Run()
	if reached, err := os.ReadFile(log); err == nil {
		fmt.Printf("FAIL: tests ran these, which reach outside:\n%s", reached)
		code = max(code, 1)
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

// fakeHost is InOut's end of the pipes: it answers the plugin's requests
// and records everything the plugin sent.
type fakeHost struct {
	t   *testing.T
	in  *io.PipeWriter // to the plugin
	out *io.PipeReader // from the plugin
	dir string

	wmu        sync.Mutex
	subscribed []string
	closing    bool // set under wmu once the test is over, when writes may fail
	mu         sync.Mutex
	seen       []message
	waiters    map[int64]chan message
	sentIDs    map[string]int64
	nextID     int64
	handler    func(method string, params json.RawMessage) (any, *rpcError)
	done       chan struct{}
}

// shortDir is a temp folder with a path short enough for a unix socket.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ty")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// startHost runs serve against a fake host with dir as its data folder.
// tabs is what tabs/list answers.
func startHost(t *testing.T, dir string, tabs []map[string]any) *fakeHost {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := &fakeHost{t: t, in: inW, out: outR, dir: dir, waiters: map[int64]chan message{}, sentIDs: map[string]int64{}, done: make(chan struct{})}
	h.handler = func(method string, params json.RawMessage) (any, *rpcError) {
		switch method {
		case "tabs/list":
			return tabs, nil
		case "tab/get":
			var p struct{ Tab string }
			json.Unmarshal(params, &p)
			for _, tab := range tabs {
				if tab["id"] == p.Tab {
					return tab, nil
				}
			}
			return nil, &rpcError{Code: -32002, Message: "no such tab"}
		case "popup/show":
			return map[string]any{"popup": "p1"}, nil
		}
		return nil, nil
	}
	go h.readLoop()
	go func() { run(inR, outW, dir); close(h.done) }()
	t.Cleanup(func() {
		h.wmu.Lock()
		h.closing = true
		h.wmu.Unlock()
		inW.Close()
		select {
		case <-h.done:
		case <-time.After(10 * time.Second):
			t.Error("serve didn't stop when its input closed")
		}
		outW.Close()
	})
	h.initialize()
	return h
}

func (h *fakeHost) readLoop() {
	sc := bufio.NewScanner(h.out)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for sc.Scan() {
		var m message
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Method == "" {
			var id int64
			json.Unmarshal(m.ID, &id)
			h.mu.Lock()
			ch := h.waiters[id]
			h.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		h.mu.Lock()
		h.seen = append(h.seen, m)
		handler := h.handler
		h.mu.Unlock()
		if len(m.ID) == 0 {
			continue
		}
		res, e := handler(m.Method, m.Params)
		resp := map[string]any{"jsonrpc": "2.0", "id": m.ID}
		if e != nil {
			resp["error"] = e
		} else {
			resp["result"] = res
		}
		// Off the read loop: the pipes hold nothing, so a reply written here
		// while the plugin writes to us would deadlock.
		go h.send(resp)
	}
}

// request sends the plugin a request and waits for its answer.
func (h *fakeHost) request(method string, params any) message {
	h.t.Helper()
	h.mu.Lock()
	h.nextID++
	id := h.nextID
	h.sentIDs[method] = id
	ch := make(chan message, 1)
	h.waiters[id] = ch
	h.mu.Unlock()
	h.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	select {
	case m := <-ch:
		return m
	case <-time.After(10 * time.Second):
		h.t.Fatalf("no answer to %s", method)
	}
	return message{}
}

func (h *fakeHost) notify(method string, params any) {
	h.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (h *fakeHost) send(v any) {
	b, _ := json.Marshal(v)
	h.wmu.Lock()
	defer h.wmu.Unlock()
	if _, err := h.in.Write(append(b, '\n')); err != nil {
		if !h.closing {
			h.t.Errorf("writing to the plugin: %v", err)
		}
	}
}

func (h *fakeHost) initialize() {
	h.t.Helper()
	m := h.request("initialize", map[string]any{"api": 1, "apiCompatible": 1, "plugin": "tally", "dataDir": h.dir})
	if m.Error != nil {
		h.t.Fatalf("initialize: %v", m.Error)
	}
	var res struct{ Subscribe []string }
	json.Unmarshal(m.Result, &res)
	h.subscribed = res.Subscribe
}

// calls returns the plugin's requests of one method, as their params.
func (h *fakeHost) calls(method string) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, m := range h.seen {
		if m.Method == method {
			var p map[string]any
			json.Unmarshal(m.Params, &p)
			out = append(out, p)
		}
	}
	return out
}

// waitFor polls until cond holds.
func (h *fakeHost) waitFor(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.t.Fatalf("timed out waiting for %s; saw %s", what, h.dump())
}

func (h *fakeHost) dump() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := ""
	for _, m := range h.seen {
		s += fmt.Sprintf("\n  %s %s", m.Method, m.Params)
	}
	return s
}

// decorated is the text last set in slot of tab, and its style.
func (h *fakeHost) decorated(tab, slot string) (text, style string, ok bool) {
	for _, p := range h.calls("tab/decorate") {
		if p["tab"] == tab && p["slot"] == slot {
			text, _ = p["text"].(string)
			style, _ = p["style"].(string)
			ok = true
		}
	}
	return
}

func (h *fakeHost) stop(tab string) {
	h.notify("claude/stop", map[string]any{"tab": tab, "session": "s", "cwd": "/x"})
}

var tabA = map[string]any{"id": "aaaa", "number": 1, "name": "api", "kind": "claude", "state": "done"}
var tabB = map[string]any{"id": "bbbb", "number": 2, "name": "web", "kind": "claude", "state": "working"}

func TestStopDecorates(t *testing.T) {
	h := startHost(t, t.TempDir(), []map[string]any{tabA, tabB})
	h.stop("aaaa")
	h.stop("aaaa")
	h.waitFor("the second stop's decorations", func() bool {
		b, style, _ := h.decorated("aaaa", "tab.badge")
		s, _, _ := h.decorated("aaaa", "strip")
		return b == "#2" && style == "muted" && s == "2 turns · prefix T resets"
	})
	if n := len(h.calls("toast/show")); n != 0 {
		t.Errorf("%d toasts before 20 turns", n)
	}
	for i := 2; i < 20; i++ {
		h.stop("aaaa")
	}
	h.waitFor("the toast", func() bool { return len(h.calls("toast/show")) == 1 })
	h.stop("aaaa")
	h.waitFor("the 21st decoration", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		return b == "#21"
	})
	toasts := h.calls("toast/show")
	if len(toasts) != 1 || toasts[0]["text"] != "api has had 20 turns" {
		t.Errorf("toasts = %v", toasts)
	}
}

func TestCountsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	h := startHost(t, dir, []map[string]any{tabA})
	for range 3 {
		h.stop("aaaa")
	}
	h.waitFor("three turns", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		return b == "#3"
	})
	h.wmu.Lock()
	h.closing = true
	h.wmu.Unlock()
	h.in.Close()
	<-h.done

	// The same tab is still there: its badge comes back.
	h2 := startHost(t, dir, []map[string]any{tabA})
	h2.waitFor("the badge back", func() bool {
		b, style, _ := h2.decorated("aaaa", "tab.badge")
		return b == "#3" && style == "muted"
	})

	// The tab has gone: nothing is put on any other tab.
	h3 := startHost(t, dir, []map[string]any{tabB})
	h3.waitFor("tabs/list asked", func() bool { return len(h3.calls("tabs/list")) > 0 })
	time.Sleep(50 * time.Millisecond)
	if n := len(h3.calls("tab/decorate")); n != 0 {
		t.Errorf("decorated %d times with no tab to decorate: %v", n, h3.calls("tab/decorate"))
	}
}

func TestReset(t *testing.T) {
	h := startHost(t, t.TempDir(), []map[string]any{tabA})
	h.stop("aaaa")
	h.stop("aaaa")
	h.waitFor("two turns", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		return b == "#2"
	})
	h.notify("command/run", map[string]any{"command": "tally.reset", "tab": "aaaa", "window": "w"})
	h.waitFor("the popup", func() bool { return len(h.calls("popup/show")) == 1 })
	p := h.calls("popup/show")[0]
	if p["tab"] != "aaaa" || p["body"] != "Reset the count for this tab?" {
		t.Errorf("popup = %v", p)
	}
	choices, _ := p["choices"].([]any)
	if len(choices) != 2 || fmt.Sprint(choices[0]) != "map[key:y label:Yes]" || fmt.Sprint(choices[1]) != "map[key:n label:No]" {
		t.Errorf("choices = %v", choices)
	}

	// No changes nothing.
	h.notify("popup/answered", map[string]any{"popup": "p1", "choice": "n", "tab": "aaaa"})
	h.stop("aaaa")
	h.waitFor("a third turn", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		return b == "#3"
	})

	// Yes clears it.
	h.notify("command/run", map[string]any{"command": "tally.reset", "tab": "aaaa", "window": "w"})
	h.waitFor("the second popup", func() bool { return len(h.calls("popup/show")) == 2 })
	h.notify("popup/answered", map[string]any{"popup": "p1", "choice": "y", "tab": "aaaa"})
	h.waitFor("both slots cleared", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		s, _, _ := h.decorated("aaaa", "strip")
		return b == "" && s == ""
	})
	h.stop("aaaa")
	h.waitFor("a count of 1", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		return b == "#1"
	})
}

// toolCall sends an mcp/call and returns its answer.
func (h *fakeHost) toolCall(tool, tab string, args any) (text string, isError bool) {
	h.t.Helper()
	m := h.request("mcp/call", map[string]any{"tool": tool, "args": args, "tab": tab, "session": "s"})
	if m.Error != nil {
		h.t.Fatalf("%s: %v", tool, m.Error)
	}
	var res struct {
		Content []struct{ Type, Text string }
		IsError bool
	}
	if err := json.Unmarshal(m.Result, &res); err != nil || len(res.Content) != 1 || res.Content[0].Type != "text" {
		h.t.Fatalf("%s answered %s", tool, m.Result)
	}
	return res.Content[0].Text, res.IsError
}

func TestTools(t *testing.T) {
	h := startHost(t, t.TempDir(), []map[string]any{tabA, tabB})
	for range 4 {
		h.stop("aaaa")
	}
	h.waitFor("four turns", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		return b == "#4"
	})
	if text, isErr := h.toolCall("tally_get", "aaaa", map[string]any{}); text != "4 turns" || isErr {
		t.Errorf("tally_get = %q %v", text, isErr)
	}

	text, isErr := h.toolCall("tally_send", "aaaa", map[string]any{"tab": "bbbb"})
	if isErr || text != "Typed 4 turns so far into tab bbbb" {
		t.Errorf("tally_send = %q %v", text, isErr)
	}
	sent := h.calls("tab/send")
	if len(sent) != 1 || sent[0]["tab"] != "bbbb" || sent[0]["text"] != "4 turns so far" {
		t.Fatalf("tab/send = %v", sent)
	}
	// call is the id the host gave the mcp/call it was answering.
	if id := h.lastRequestID("mcp/call"); sent[0]["call"] != float64(id) {
		t.Errorf("call = %v, want %d", sent[0]["call"], id)
	}

	h.setHandler(func(method string, params json.RawMessage) (any, *rpcError) {
		if method == "tab/send" {
			return nil, &rpcError{Code: -32003, Message: "tab 2 wasn't opened by this session"}
		}
		return nil, nil
	})
	text, isErr = h.toolCall("tally_send", "aaaa", map[string]any{"tab": "bbbb"})
	if !isErr || text != "tab 2 wasn't opened by this session" {
		t.Errorf("refused tally_send = %q %v", text, isErr)
	}
	if text, isErr = h.toolCall("tally_send", "aaaa", map[string]any{}); !isErr || text == "" {
		t.Errorf("tally_send with no tab = %q %v", text, isErr)
	}
}

// lastRequestID is the id the host last used for method.
func (h *fakeHost) lastRequestID(method string) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sentIDs[method]
}

func TestTabClosedForgetsTab(t *testing.T) {
	dir := t.TempDir()
	h := startHost(t, dir, []map[string]any{tabA})
	h.stop("aaaa")
	h.notify("tab/closed", map[string]any{"id": "aaaa"})
	h.waitFor("counts.json to be empty", func() bool {
		data, err := os.ReadFile(filepath.Join(dir, "counts.json"))
		return err == nil && string(data) == "{}"
	})
}

func (h *fakeHost) setHandler(f func(string, json.RawMessage) (any, *rpcError)) {
	h.mu.Lock()
	h.handler = f
	h.mu.Unlock()
}

func TestTurnWording(t *testing.T) {
	h := startHost(t, t.TempDir(), []map[string]any{tabA})
	h.stop("aaaa")
	h.waitFor("one turn", func() bool {
		b, _, _ := h.decorated("aaaa", "tab.badge")
		s, _, _ := h.decorated("aaaa", "strip")
		return b == "#1" && s == "1 turn · prefix T resets"
	})
	if text, isErr := h.toolCall("tally_get", "aaaa", map[string]any{}); text != "1 turn" || isErr {
		t.Errorf("tally_get = %q %v", text, isErr)
	}
	text, isErr := h.toolCall("tally_send", "aaaa", map[string]any{"tab": "bbbb"})
	if isErr || text != "Typed 1 turn so far into tab bbbb" {
		t.Errorf("tally_send = %q %v", text, isErr)
	}
	if sent := h.calls("tab/send"); len(sent) != 1 || sent[0]["text"] != "1 turn so far" {
		t.Errorf("tab/send = %v", sent)
	}
}

func TestPanelOpenedSeedsFocus(t *testing.T) {
	dir := shortDir(t)
	h := startHost(t, dir, []map[string]any{tabA, tabB})
	if subs := h.subscribed; !slices.Contains(subs, "panel/opened") {
		t.Errorf("subscribe = %v", subs)
	}
	h.notify("panel/opened", map[string]any{"panel": "tally", "tab": "bbbb", "window": "w"})
	var c net.Conn
	var err error
	for range 200 {
		if c, err = net.Dial("unix", filepath.Join(dir, "panel.sock")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := bufio.NewReader(c)
	// Either the broadcast for panel/opened or the first snapshot has it.
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var s snapshotMsg
	json.Unmarshal(line, &s)
	if s.Focused != "bbbb" {
		t.Errorf("focused = %q", s.Focused)
	}
}

func TestStartPrunesTabsTheHostNoLongerHas(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "counts.json"), []byte(`{"aaaa":3,"gone":9}`), 0o644)
	h := startHost(t, dir, []map[string]any{tabA})
	h.waitFor("the badge back", func() bool { b, _, _ := h.decorated("aaaa", "tab.badge"); return b == "#3" })
	h.waitFor("counts.json pruned", func() bool {
		data, _ := os.ReadFile(filepath.Join(dir, "counts.json"))
		return string(data) == `{"aaaa":3}`
	})
}

func TestOnlyClaudeTabsAreListed(t *testing.T) {
	dir := shortDir(t)
	shellWithState := map[string]any{"id": "ssss", "number": 3, "name": "sh1", "kind": "shell", "state": "working"}
	plainShell := map[string]any{"id": "pppp", "number": 4, "name": "sh2", "kind": "shell", "state": ""}
	h := startHost(t, dir, []map[string]any{tabA, shellWithState, plainShell})
	h.stop("aaaa")
	var c net.Conn
	var err error
	for range 200 {
		if c, err = net.Dial("unix", filepath.Join(dir, "panel.sock")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var s snapshotMsg
	json.Unmarshal(line, &s)
	var ids []string
	for _, tab := range s.Tabs {
		ids = append(ids, tab.ID)
	}
	if !slices.Equal(ids, []string{"aaaa", "ssss"}) {
		t.Errorf("listed %v", ids)
	}
}

func TestShutdownTwiceDoesNotPanic(t *testing.T) {
	h := startHost(t, t.TempDir(), nil)
	h.request("shutdown", nil)
	h.send(map[string]any{"jsonrpc": "2.0", "id": 99, "method": "shutdown"})
	<-h.done
}
