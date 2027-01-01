package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeBin is the fake plugin, built once by TestMain.
var fakeBin string

// fakeLaunch is a Launch of the fake plugin following script. It returns
// the file the fake logs every message it receives to.
func fakeLaunch(t *testing.T, script map[string]any) (Launch, string) {
	t.Helper()
	dir := t.TempDir()
	pdir := filepath.Join(dir, "plugin")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manifest{ID: "fake", Dir: pdir}
	m.Run.Command = []string{fakeBin}
	body, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	msgs := filepath.Join(dir, "messages.log")
	return Launch{
		Manifest: m,
		DataDir:  filepath.Join(dir, "data", "fake"),
		LogPath:  filepath.Join(dir, "plugin-fake.log"),
		Env:      append(os.Environ(), "FAKEPLUGIN="+string(body), "FAKEPLUGIN_LOG="+msgs),
	}, msgs
}

// received is every message the fake has logged.
func received(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func setVar[T any](t *testing.T, v *T, to T) {
	t.Helper()
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

func TestStartInitialises(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "/tmp/not-for-plugins.sock")
	t.Setenv("INOUT_TAB_ID", "0123456789abcdef")
	t.Setenv("INOUT_DECISIONS_DIR", "/tmp/a-trials/decisions") // so a trial's plugin leaves the user's alone
	l, msgs := fakeLaunch(t, map[string]any{"subscribe": []string{"tab/closed"}})
	l.Manifest.Run.Env = map[string]string{"FAKE_RUN_ENV": "from-manifest"}
	l.Init = InitParams{
		API: APILevel, APICompatible: APICompatible, InOut: "0.6.0-test", Plugin: "fake",
		Granted: []string{"tabs.read"}, PluginDir: l.Manifest.Dir, DataDir: l.DataDir,
		Settings: json.RawMessage(`{"colour":"blue"}`), Theme: map[string]string{"accent": "#a98bff"},
	}
	p, res, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	if res.API != 1 || !reflect.DeepEqual(res.Subscribe, []string{"tab/closed"}) {
		t.Errorf("result %+v", res)
	}
	if st, err := os.Stat(l.DataDir); err != nil || !st.IsDir() {
		t.Errorf("data folder not made: %v", err)
	}

	got := received(t, msgs)
	if len(got) != 1 || got[0]["method"] != "initialize" {
		t.Fatalf("fake received %v", got)
	}
	l.Init.Placed = true // every start says so
	want, _ := json.Marshal(l.Init)
	var wantParams any
	json.Unmarshal(want, &wantParams)
	if !reflect.DeepEqual(got[0]["params"], wantParams) {
		t.Errorf("initialize params\n got %v\nwant %v", got[0]["params"], wantParams)
	}

	log, err := os.ReadFile(l.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	var env []string
	cwd := ""
	for _, line := range strings.Split(string(log), "\n") {
		if v, ok := strings.CutPrefix(line, "fakeplugin: env "); ok {
			env = append(env, v)
		}
		if v, ok := strings.CutPrefix(line, "fakeplugin: cwd "); ok {
			cwd = v
		}
	}
	wantEnv := []string{
		"FAKE_RUN_ENV=from-manifest",
		"INOUT_DECISIONS_DIR=/tmp/a-trials/decisions",
		"INOUT_PLUGIN_API=1",
		"INOUT_PLUGIN_DATA=" + l.DataDir,
		"INOUT_PLUGIN_DIR=" + l.Manifest.Dir,
		"INOUT_PLUGIN_ID=fake",
	}
	if !reflect.DeepEqual(env, wantEnv) {
		t.Errorf("env (from its stderr, in the log)\n got %q\nwant %q", env, wantEnv)
	}
	realDir, _ := filepath.EvalSymlinks(l.Manifest.Dir)
	if cwd != realDir {
		t.Errorf("cwd %q, want %q", cwd, realDir)
	}
}

// fakeGone fails the test if the fake that l started is still running. The
// fake writes its pid to stderr, which lands in l.LogPath.
func fakeGone(t *testing.T, l Launch) {
	t.Helper()
	log, err := os.ReadFile(l.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	pid := 0
	for _, line := range strings.Split(string(log), "\n") {
		if v, ok := strings.CutPrefix(line, "fakeplugin: pid "); ok {
			pid, _ = strconv.Atoi(v)
		}
	}
	if pid == 0 {
		t.Fatal("the fake's pid isn't in its log")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("fake %d still running after Start failed (kill 0: %v)", pid, err)
	}
}

func TestStartFails(t *testing.T) {
	t.Run("no answer in time", func(t *testing.T) {
		setVar(t, &InitWait, 200*time.Millisecond)
		l, _ := fakeLaunch(t, map[string]any{"initDelayMs": 6000})
		began := time.Now()
		_, _, err := Start(l)
		if err == nil || !strings.Contains(err.Error(), "didn't answer initialize within 200ms") {
			t.Fatalf("err %v", err)
		}
		fakeGone(t, l)
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("took %v", took)
		}
	})
	t.Run("api out of range", func(t *testing.T) {
		l, _ := fakeLaunch(t, map[string]any{"api": 2})
		_, _, err := Start(l)
		if err == nil || !strings.Contains(err.Error(), "speaks plugin API 2; this InOut speaks 1 to 1") {
			t.Fatalf("err %v", err)
		}
		fakeGone(t, l)
	})
	t.Run("exits before answering", func(t *testing.T) {
		l, _ := fakeLaunch(t, map[string]any{
			"exitCode": 3,
			"on":       []map[string]any{{"event": "initialize", "method": "exit"}},
		})
		began := time.Now()
		_, _, err := Start(l)
		if err == nil || !strings.Contains(err.Error(), "exited with status 3") {
			t.Fatalf("err %v", err)
		}
		fakeGone(t, l)
		if !strings.Contains(err.Error(), "fakeplugin: cwd") {
			t.Errorf("err %q doesn't carry its stderr", err)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("took %v", took)
		}
	})
}

func TestExitAfterInitIsAfterAnswering(t *testing.T) {
	l, _ := fakeLaunch(t, map[string]any{"exitAfterInit": true, "exitCode": 2})
	p, _, err := Start(l)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	select {
	case <-p.Exited():
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
	if !strings.Contains(p.Reason(), "it exited with status 2") {
		t.Errorf("reason %q", p.Reason())
	}
}

func TestDyingAnswersCallersAtOnce(t *testing.T) {
	l, _ := fakeLaunch(t, map[string]any{
		"exitCode": 2,
		"on":       []map[string]any{{"event": "mcp/call", "method": "exit"}},
	})
	p, _, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	began := time.Now()
	_, err = p.Peer().Call(ctx, "mcp/call", map[string]any{"name": "fake_x"})
	if err == nil || !strings.Contains(err.Error(), "it exited with status 2") {
		t.Fatalf("err %v", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("caller answered after %v", took)
	}
	<-p.Exited()
	if err := p.Peer().Notify("tab/closed", nil); err == nil {
		t.Error("peer still open after the process went")
	}
}

func TestQueueFillKills(t *testing.T) {
	setVar(t, &QueueLimit, 10)
	l, _ := fakeLaunch(t, map[string]any{"noRead": true})
	p, _, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	// Each is bigger than a pipe's buffer, so the first blocks the writer and
	// the rest wait in the queue.
	big := strings.Repeat("x", 256<<10)
	for range 11 {
		p.Peer().Notify("tab/changed", map[string]any{"pad": big})
	}
	select {
	case <-p.Exited():
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
	if !strings.HasPrefix(p.Reason(), "its queue filled") {
		t.Errorf("reason %q", p.Reason())
	}
}

func TestStopSequence(t *testing.T) {
	setVar(t, &ShutdownWait, 100*time.Millisecond)
	limit := 2*ShutdownWait + 200*time.Millisecond
	for _, c := range []struct {
		name     string
		script   map[string]any
		atLeast  time.Duration
		shutdown bool
	}{
		{"exits on shutdown", map[string]any{}, 0, true},
		{"ended by SIGTERM", map[string]any{"ignoreShutdown": true}, ShutdownWait, true},
		{"ended by SIGKILL", map[string]any{"ignoreShutdown": true, "ignoreTerm": true}, 2 * ShutdownWait, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			l, msgs := fakeLaunch(t, c.script)
			p, _, err := Start(l)
			if err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			p.Stop()
			took := time.Since(began)
			select {
			case <-p.Exited():
			default:
				t.Fatal("Stop returned with it still running")
			}
			if took > limit || took < c.atLeast {
				t.Errorf("took %v, want %v to %v", took, c.atLeast, limit)
			}
			got := received(t, msgs)
			if last := got[len(got)-1]; last["method"] != "shutdown" {
				t.Errorf("last message %v, want shutdown", last)
			}
		})
	}
}

func TestCrashBackoff(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	check := func(c *crashes, at time.Duration, wait time.Duration, stop bool) {
		t.Helper()
		w, s := c.record(t0.Add(at))
		if w != wait || s != stop {
			t.Errorf("crash at %v: wait %v stop %v, want %v %v", at, w, s, wait, stop)
		}
	}
	var c crashes
	check(&c, 0, time.Second, false)
	check(&c, 30*time.Second, 2*time.Second, false)
	check(&c, 60*time.Second, 0, true)

	var d crashes
	check(&d, 0, time.Second, false)
	check(&d, 6*time.Minute, time.Second, false)
	check(&d, 12*time.Minute, time.Second, false)
}

func TestPluginCallsReachHandlersOnceInitialised(t *testing.T) {
	l, msgs := fakeLaunch(t, map[string]any{"on": []map[string]any{
		{"event": "initialize", "method": "tab/list"},
		{"event": "tab/changed", "method": "tab/decorate", "count": 3, "noWait": true,
			"params": map[string]any{"tab": "$params.tab.id", "whole": "$tab"}},
	}})
	var mu sync.Mutex
	var got []string
	l.Handlers.Request = func(method string, params json.RawMessage) (any, error) {
		mu.Lock()
		got = append(got, method+" "+string(params))
		mu.Unlock()
		return nil, nil
	}
	p, _, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	if err := p.Peer().Notify("tab/changed", map[string]any{"tab": map[string]any{"id": "abc"}}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 3 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	want := `tab/decorate {"tab":"abc","whole":{"id":"abc"}}`
	if len(got) != 3 || got[0] != want || got[2] != want {
		t.Errorf("handler got %q, want 3 of %q (and no tab/list, sent before initialize was answered)", got, want)
	}
	// The tab/list sent before answering initialize was refused, not served.
	for _, m := range received(t, msgs) {
		if e, ok := m["error"].(map[string]any); ok && e["code"] == float64(CodeNotReady) {
			return
		}
	}
	t.Error("the fake's tab/list before initialize wasn't refused with CodeNotReady")
}

func TestCallsStraightAfterAnsweringAreServed(t *testing.T) {
	l, msgs := fakeLaunch(t, map[string]any{"afterInit": []map[string]any{
		{"method": "tab/list"},
		{"method": "plugin/hello", "notify": true},
	}})
	var mu sync.Mutex
	var got []string
	l.Handlers.Request = func(method string, _ json.RawMessage) (any, error) {
		mu.Lock()
		got = append(got, method)
		mu.Unlock()
		return nil, nil
	}
	l.Handlers.Notification = func(method string, _ json.RawMessage) {
		mu.Lock()
		got = append(got, method)
		mu.Unlock()
	}
	p, _, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(got, []string{"tab/list", "plugin/hello"}) {
		t.Errorf("handlers got %q, want tab/list then plugin/hello", got)
	}
	for _, m := range received(t, msgs) {
		if _, ok := m["error"]; ok {
			t.Errorf("fake was refused: %v", m)
		}
	}
}

// A plugin that sends many requests without waiting, and reads the answers
// slowly, is made to wait for them rather than stopped: answers wait for
// room in its queue.
func TestSlowReaderOfAnswersKeepsRunning(t *testing.T) {
	setVar(t, &QueueLimit, 20)
	const sent = 300
	l, msgs := fakeLaunch(t, map[string]any{"readDelayMs": 2, "afterInit": []map[string]any{{"method": "flood", "count": sent}}})
	big := strings.Repeat("x", 8<<10) // so a pipe holds only a few
	l.Handlers.Request = func(string, json.RawMessage) (any, error) { return big, nil }
	p, _, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	deadline := time.Now().Add(20 * time.Second)
	for {
		answers := 0
		for _, m := range received(t, msgs) {
			if m["result"] == big {
				answers++
			}
		}
		if answers == sent {
			break
		}
		select {
		case <-p.Exited():
			t.Fatalf("stopped after %d answers: %s", answers, p.Reason())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d answers", answers)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A plugin that floods calls and never reads their answers is stopped as
// "its queue filled" once an answer has waited RequestWait for room, rather
// than everything waiting on everything else for good.
func TestFloodWithoutReadingIsStopped(t *testing.T) {
	setVar(t, &RequestWait, 500*time.Millisecond)
	l, _ := fakeLaunch(t, map[string]any{"noRead": true, "afterInit": []map[string]any{{"method": "flood", "count": 3000}}})
	big := strings.Repeat("x", 1<<10)
	l.Handlers.Request = func(string, json.RawMessage) (any, error) { return big, nil }
	p, _, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	select {
	case <-p.Exited():
	case <-time.After(10 * time.Second):
		t.Fatal("still running")
	}
	if !strings.HasPrefix(p.Reason(), "its queue filled") {
		t.Errorf("reason %q", p.Reason())
	}
}

// macOS can hold a program for about 3 seconds before any of it runs, and a
// busy one then has its own start to make. That isn't a crash.
func TestAPluginHeldAsItStartsHasNotCrashed(t *testing.T) {
	l, _ := fakeLaunch(t, map[string]any{"initDelayMs": 5500})
	p, _, err := Start(l)
	if err != nil {
		t.Fatal(err)
	}
	p.Stop()
}
