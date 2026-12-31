package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// hostRig is a host over a registry of fake plugins in a temp state folder,
// recording what it says and logs.
type hostRig struct {
	t    *testing.T
	host *Host
	reg  Registry
	msgs map[string]string // plugin id -> the file its fake logs messages to

	mu      sync.Mutex
	said    []string
	logged  []string
	changed int
	gone    []string
}

func newHostRig(t *testing.T, methods map[string]Method) *hostRig {
	t.Helper()
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	setVar(t, &Backoff, []time.Duration{20 * time.Millisecond, 40 * time.Millisecond})
	setVar(t, &ShutdownWait, 200*time.Millisecond)
	r := &hostRig{t: t, msgs: map[string]string{}}
	st, err := settings.Load(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	st.Plugins["fake"] = json.RawMessage(`{"colour":"blue"}`)
	r.host = NewHost(Options{
		Version:  "0.6.0-test",
		Settings: st,
		Reserved: ReservedFor(st),
		Methods:  methods,
		Theme:    map[string]string{"accent": "#a98bff"},
		Logf: func(format string, args ...any) {
			r.mu.Lock()
			r.logged = append(r.logged, fmt.Sprintf(format, args...))
			r.mu.Unlock()
		},
		Changed: func() {
			r.mu.Lock()
			r.changed++
			r.mu.Unlock()
		},
		Say: func(text string) {
			r.mu.Lock()
			r.said = append(r.said, text)
			r.mu.Unlock()
		},
		Gone: func(id string) {
			r.mu.Lock()
			r.gone = append(r.gone, id)
			r.mu.Unlock()
		},
	})
	t.Cleanup(r.host.Stop)
	return r
}

// install writes a fake plugin's manifest into its folder and records it in
// the registry, granted what it declares.
func (r *hostRig) install(id string, perms, activation []string, script map[string]any, version string) {
	r.t.Helper()
	r.installWith(id, perms, activation, script, version, "")
}

// installWith is install with extra TOML appended to the manifest.
func (r *hostRig) installWith(id string, perms, activation []string, script map[string]any, version, extra string) {
	r.t.Helper()
	dir := paths.PluginDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.t.Fatal(err)
	}
	body, err := json.Marshal(script)
	if err != nil {
		r.t.Fatal(err)
	}
	msgs := filepath.Join(filepath.Dir(dir), id+"-messages.log")
	r.msgs[id] = msgs
	quote := func(list []string) string {
		var q []string
		for _, s := range list {
			q = append(q, fmt.Sprintf("%q", s))
		}
		return "[" + strings.Join(q, ", ") + "]"
	}
	manifest := fmt.Sprintf(`schema = 1
id = %q
name = %q
version = %q
api = 1
activation = %s
permissions = %s

[run]
command = [%q]

[run.env]
FAKEPLUGIN = '%s'
FAKEPLUGIN_LOG = %q
%s`, id, strings.ToUpper(id[:1])+id[1:], version, quote(activation), quote(perms), fakeBin, body, msgs, extra)
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), []byte(manifest), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.reg.Put(id, Installed{Source: dir, Granted: slices.Clone(perms), Enabled: true})
}

// messages is what plugin id's fake has received so far.
func (r *hostRig) messages(id string) []map[string]any {
	data, err := os.ReadFile(r.msgs[id])
	if err != nil {
		return nil
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func (r *hostRig) methods(id string) []string {
	var out []string
	for _, m := range r.messages(id) {
		if s, ok := m["method"].(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (r *hostRig) pluginLog(id string) string {
	data, _ := os.ReadFile(paths.PluginLog(id))
	return string(data)
}

// waitStartedLine waits for id's log to say it started, which is written a
// moment after its state is running.
func (r *hostRig) waitStartedLine(id string) {
	r.t.Helper()
	waitFor(r.t, id+"'s started line", func() bool { return strings.Contains(r.pluginLog(id), "inout: started\n") })
}

func (r *hostRig) saidLines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.said)
}

func (r *hostRig) loggedLines() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.logged, "\n")
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *hostRig) waitState(id, want string) {
	r.t.Helper()
	waitFor(r.t, id+" "+want, func() bool {
		st, _ := r.host.State(id)
		return st == want
	})
}

func TestStartupActivation(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", []string{"tabs.read"}, []string{"startup"}, map[string]any{}, "0.1.0")
	r.install("lazy", nil, nil, map[string]any{}, "0.1.0")
	r.host.Load(r.reg)

	r.waitState("fake", "running")
	if st, _ := r.host.State("lazy"); st != "idle" {
		t.Errorf("lazy is %s, want idle", st)
	}
	if got := r.methods("lazy"); len(got) != 0 {
		t.Errorf("lazy was started: %v", got)
	}

	init := r.messages("fake")[0]
	want := map[string]any{
		"api": 1.0, "apiCompatible": 1.0, "inout": "0.6.0-test", "plugin": "fake",
		"granted": []any{"tabs.read"}, "asks": []any{"claude/question"}, "pluginDir": paths.PluginDir("fake"),
		"dataDir": paths.PluginData("fake"), "settings": map[string]any{"colour": "blue"},
		"theme": map[string]any{"accent": "#a98bff"}, "tokenUse": "high",
		"placed": true,
	}
	if !reflect.DeepEqual(init["params"], want) {
		t.Errorf("initialize params\n got %v\nwant %v", init["params"], want)
	}
	r.waitStartedLine("fake")
	if r.host.Catalogue().Find("lazy") == nil {
		t.Error("lazy isn't in the catalogue")
	}
}

func TestEventActivation(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("stopper", []string{"claude.events"}, []string{"event:claude/stop"},
		map[string]any{"subscribe": []string{"claude/stop"}}, "0.1.0")
	r.install("deaf", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"claude/stop", "tab/closed", "popup/answered"}}, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("deaf", "running")
	if st, _ := r.host.State("stopper"); st != "idle" {
		t.Fatalf("stopper is %s before its event, want idle", st)
	}

	r.host.Event("claude/stop", map[string]any{"tab": "t1"})
	r.host.Event("tab/closed", map[string]any{"id": "t2"})

	waitFor(t, "stopper to get claude/stop", func() bool {
		return slices.Equal(r.methods("stopper"), []string{"initialize", "claude/stop"})
	})
	if p := r.messages("stopper")[1]["params"]; !reflect.DeepEqual(p, map[string]any{"tab": "t1"}) {
		t.Errorf("claude/stop params %v", p)
	}
	waitFor(t, "deaf to get tab/closed", func() bool {
		return slices.Contains(r.methods("deaf"), "tab/closed")
	})
	if got := r.methods("deaf"); !slices.Equal(got, []string{"initialize", "tab/closed"}) {
		t.Errorf("deaf received %v", got)
	}
	r.waitStartedLine("deaf") // it comes after the lines about what was left out
	log := r.pluginLog("deaf")
	for _, want := range []string{"left out claude/stop: needs claude.events", "left out popup/answered: no such event"} {
		if !strings.Contains(log, want) {
			t.Errorf("deaf's log lacks %q:\n%s", want, log)
		}
	}
}

func TestQueuedWhileStarting(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, nil, map[string]any{"initDelayMs": 200}, "0.1.0")
	r.host.Load(r.reg)
	for n := 1; n <= 3; n++ {
		if err := r.host.Send("fake", "command/run", map[string]any{"command": "fake.go", "n": n}); err != nil {
			t.Fatal(err)
		}
	}
	if st, _ := r.host.State("fake"); st != "starting" {
		t.Errorf("state %s while initialize waits, want starting", st)
	}
	waitFor(t, "three command/run", func() bool { return len(r.messages("fake")) == 4 })
	got := r.messages("fake")
	if got[0]["method"] != "initialize" {
		t.Fatalf("first message %v", got[0])
	}
	for i, m := range got[1:] {
		p, _ := m["params"].(map[string]any)
		if m["method"] != "command/run" || p["n"] != float64(i+1) {
			t.Errorf("message %d: %v", i+1, m)
		}
	}
}

func TestPermissionRefused(t *testing.T) {
	var mu sync.Mutex
	var callers []Caller
	methods := map[string]Method{
		"tabs/list": func(c Caller, params json.RawMessage) (any, error) {
			mu.Lock()
			callers = append(callers, c)
			mu.Unlock()
			return []string{"t1"}, nil
		},
		"panel/show": func(c Caller, params json.RawMessage) (any, error) { return nil, nil },
	}
	r := newHostRig(t, methods)
	r.install("fake", []string{"tabs.read"}, []string{"startup"}, map[string]any{
		"afterInit": []map[string]any{
			{"method": "tab/read", "params": map[string]any{"tab": "t1"}},
			{"method": "tab/explode", "params": map[string]any{}},
			{"method": "tabs/list"},
			{"method": "panel/show", "params": map[string]any{"panel": "other.pane"}},
			{"method": "log", "params": map[string]any{"level": "warn", "text": "hello\nthere"}},
			{"method": "panel/show", "params": map[string]any{}},
		},
	}, "0.1.0")
	r.host.Load(r.reg)

	answers := map[float64]map[string]any{}
	waitFor(t, "six answers", func() bool {
		for _, m := range r.messages("fake") {
			if id, ok := m["id"].(float64); ok && m["method"] == nil {
				answers[id] = m
			}
		}
		return len(answers) == 6
	})
	code := func(id float64) (float64, string) {
		e, _ := answers[id]["error"].(map[string]any)
		c, _ := e["code"].(float64)
		msg, _ := e["message"].(string)
		return c, msg
	}
	if c, msg := code(1); c != CodeNotPermitted || msg != "tab/read needs the tabs.read-screen permission" {
		t.Errorf("tab/read answered %v %q", c, msg)
	}
	if c, _ := code(2); c != CodeNoMethod {
		t.Errorf("unknown method answered %v", c)
	}
	if res := answers[3]["result"]; !reflect.DeepEqual(res, []any{"t1"}) {
		t.Errorf("tabs/list answered %v", answers[3])
	}
	if c, msg := code(6); c != CodeBadParams || !strings.Contains(msg, "panel") {
		t.Errorf("panel/show with no panel answered %v %q", c, msg)
	}
	if c, msg := code(4); c != CodeNoSuchThing || !strings.Contains(msg, "other.pane") {
		t.Errorf("someone else's panel answered %v %q", c, msg)
	}
	if _, ok := answers[5]["result"]; !ok {
		t.Errorf("log answered %v", answers[5])
	}
	if log := r.pluginLog("fake"); !strings.Contains(log, "warn: hello there") {
		t.Errorf("plugin log lacks its log line:\n%s", log)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []Caller{{Plugin: "fake", Granted: []string{"tabs.read"}}}; !reflect.DeepEqual(callers, want) {
		t.Errorf("callers %+v, want %+v", callers, want)
	}
}

// space/open and space/close only take one of the caller's own spaces.
func TestSpaceMethodsTakeOwnSpaces(t *testing.T) {
	var mu sync.Mutex
	var served []string
	serve := func(name string) Method {
		return func(c Caller, params json.RawMessage) (any, error) {
			mu.Lock()
			served = append(served, name+" "+string(params))
			mu.Unlock()
			return nil, nil
		}
	}
	r := newHostRig(t, map[string]Method{"space/open": serve("space/open"), "space/close": serve("space/close")})
	r.installWith("fake", nil, []string{"startup"}, map[string]any{
		"afterInit": []map[string]any{
			{"method": "space/open", "params": map[string]any{"tab": "t1", "space": "fake.notes"}},
			{"method": "space/open", "params": map[string]any{"tab": "t1", "space": "other.notes"}},
			{"method": "space/close", "params": map[string]any{"tab": "t1"}},
			{"method": "space/close", "params": map[string]any{"tab": "t1", "space": "fake.notes"}},
		},
	}, "0.1.0", "\n[[spaces]]\nid = \"fake.notes\"\ntitle = \"Notes\"\nicon = \"✎\"\ncommand = [\"sleep\", \"60\"]\n")
	r.host.Load(r.reg)

	answers := map[float64]map[string]any{}
	waitFor(t, "four answers", func() bool {
		for _, m := range r.messages("fake") {
			if id, ok := m["id"].(float64); ok && m["method"] == nil {
				answers[id] = m
			}
		}
		return len(answers) == 4
	})
	code := func(id float64) (float64, string) {
		e, _ := answers[id]["error"].(map[string]any)
		c, _ := e["code"].(float64)
		msg, _ := e["message"].(string)
		return c, msg
	}
	if c, msg := code(2); c != CodeNoSuchThing || !strings.Contains(msg, "other.notes") {
		t.Errorf("someone else's space answered %v %q", c, msg)
	}
	if c, msg := code(3); c != CodeBadParams || !strings.Contains(msg, "space") {
		t.Errorf("space/close with no space answered %v %q", c, msg)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{`space/open {"space":"fake.notes","tab":"t1"}`, `space/close {"space":"fake.notes","tab":"t1"}`}
	if !reflect.DeepEqual(served, want) {
		t.Errorf("served %q, want %q", served, want)
	}
}

func TestCrashRestartsThenStops(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, []string{"startup"}, map[string]any{"exitAfterInit": true, "exitCode": 3}, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("fake", "stopped")

	if n := strings.Count(strings.Join(r.methods("fake"), " "), "initialize"); n != 3 {
		t.Errorf("started %d times, want 3", n)
	}
	line := "Fake stopped after 3 crashes: inout plugin doctor fake"
	if err := r.host.Send("fake", "command/run", map[string]any{}); err == nil || err.Error() != line {
		t.Errorf("Send to a stopped plugin: %v", err)
	}
	if _, err := r.host.Request(context.Background(), "fake", "mcp/call", nil); err == nil || err.Error() != line {
		t.Errorf("Request to a stopped plugin: %v", err)
	}
	_, why := r.host.State("fake")
	if !strings.Contains(why, "status 3") {
		t.Errorf("why %q", why)
	}
	// It is stopped a moment before that is logged and said; Stop waits for both.
	r.host.Stop()
	if logged := r.loggedLines(); !strings.Contains(logged, "status 3") {
		t.Errorf("server log lacks the reason:\n%s", logged)
	}
	if log := r.pluginLog("fake"); !strings.Contains(log, "inout: stopped after 3 crashes") {
		t.Errorf("plugin log lacks the stop:\n%s", log)
	}
	if said := r.saidLines(); !slices.Equal(said, []string{line}) {
		t.Errorf("said %q, want once %q", said, line)
	}
}

func TestReloadRestartsChanged(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("same", nil, []string{"startup"}, map[string]any{}, "0.1.0")
	r.install("changes", nil, []string{"startup"}, map[string]any{}, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("same", "running")
	r.waitState("changes", "running")

	r.install("changes", nil, []string{"startup"}, map[string]any{}, "0.2.0")
	r.host.Reload(r.reg)
	waitFor(t, "changes to start again", func() bool {
		return slices.Equal(r.methods("changes"), []string{"initialize", "shutdown", "initialize"})
	})
	r.waitState("changes", "running")
	if got := r.methods("same"); !slices.Equal(got, []string{"initialize"}) {
		t.Errorf("same received %v", got)
	}
	if v := r.host.Catalogue().Find("changes").Manifest.Version; v != "0.2.0" {
		t.Errorf("catalogue has version %s", v)
	}

	r.reg.Remove("same")
	r.host.Reload(r.reg)
	waitFor(t, "same to be stopped", func() bool {
		return slices.Contains(r.methods("same"), "shutdown")
	})
	if st, _ := r.host.State("same"); st != "" {
		t.Errorf("removed plugin's state %q", st)
	}
}

func TestReloadRestartsNamedUnchanged(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, []string{"startup"}, map[string]any{}, "0.1.0")
	r.install("other", nil, []string{"startup"}, map[string]any{}, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("fake", "running")
	r.waitState("other", "running")

	r.host.Reload(r.reg, "fake")
	waitFor(t, "fake to start again", func() bool {
		return slices.Equal(r.methods("fake"), []string{"initialize", "shutdown", "initialize"})
	})
	if got := r.methods("other"); !slices.Equal(got, []string{"initialize"}) {
		t.Errorf("other received %v", got)
	}
}

func TestReloadNamedClearsStopped(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, []string{"startup"}, map[string]any{"exitAfterInit": true, "exitCode": 3}, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("fake", "stopped")

	r.host.Reload(r.reg)
	if st, _ := r.host.State("fake"); st != "stopped" {
		t.Fatalf("a reload that names nobody left it %q, want it still stopped", st)
	}
	r.host.Reload(r.reg, "fake")
	if st, _ := r.host.State("fake"); st == "stopped" {
		t.Fatal("a reload that names it left it stopped")
	}
}

func TestRequestStartsAndTimesOut(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, nil, map[string]any{"answerDelayMs": 300}, "0.1.0")
	r.host.Load(r.reg)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res, err := r.host.Request(ctx, "fake", "mcp/call", map[string]any{"tool": "fake_x"})
	if err != nil || !strings.Contains(string(res), `"ok"`) {
		t.Fatalf("Request: %s %v", res, err)
	}

	ctx, cancel = context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = r.host.Request(ctx, "fake", "mcp/call", nil)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeTimedOut || e.Message != "Fake didn't answer in time" {
		t.Errorf("slow answer: %v", err)
	}
}

func TestReloadWaitsForAStartInFlight(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, []string{"startup"}, map[string]any{"initDelayMs": 300}, "0.1.0")
	r.host.Load(r.reg)
	time.Sleep(50 * time.Millisecond) // its first initialize is waiting
	if st, _ := r.host.State("fake"); st != "starting" {
		t.Fatalf("state %s, want starting", st)
	}
	r.install("fake", nil, []string{"startup"}, map[string]any{"initDelayMs": 300}, "0.2.0")
	r.host.Reload(r.reg)
	r.waitState("fake", "running")
	waitFor(t, "the second start", func() bool { return len(r.methods("fake")) >= 3 })
	// The old copy answers, is stopped, and only then does the new one start.
	if got := r.methods("fake"); !slices.Equal(got, []string{"initialize", "shutdown", "initialize"}) {
		t.Errorf("messages %v, want the old copy gone before the new one starts", got)
	}
}

// TestTwoReloadsOfANeverStartedCopyWait: a copy that was reloaded before it
// ever started still waits for the copy before it to stop, however many
// reloads come in between.
func TestTwoReloadsOfANeverStartedCopyWait(t *testing.T) {
	r := newHostRig(t, nil)
	slow := map[string]any{"ignoreShutdown": true, "ignoreTerm": true}
	r.install("fake", nil, []string{"startup"}, slow, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("fake", "running")

	// Two quick updates that don't start it: the first copy is still
	// stopping (it takes two ShutdownWaits, 400 ms) through both.
	start := time.Now()
	r.install("fake", nil, nil, slow, "0.2.0")
	r.host.Reload(r.reg)
	r.install("fake", nil, nil, slow, "0.3.0")
	r.host.Reload(r.reg)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := r.host.Request(ctx, "fake", "mcp/call", map[string]any{"tool": "fake_x"}); err != nil {
		t.Fatal(err)
	}
	if got := r.methods("fake"); !slices.Equal(got[:3], []string{"initialize", "shutdown", "initialize"}) {
		t.Fatalf("messages %v", got)
	}
	if took := time.Since(start); took < 300*time.Millisecond {
		t.Errorf("the newest copy started %v after the reloads, before the first had gone", took)
	}
}

// TestRequestGivingUpForgetsTheCall has the caller give up just as the
// request is sent, from the start-up queue: whichever way it goes, the call
// mustn't stay open in the peer.
func TestRequestGivingUpForgetsTheCall(t *testing.T) {
	r := newHostRig(t, nil)
	const n = 8
	for i := range n {
		r.install(fmt.Sprintf("fake%d", i), nil, nil, map[string]any{"initDelayMs": 20, "answerDelayMs": 2000}, "0.1.0")
	}
	r.host.Load(r.reg)
	for i := range n {
		id := fmt.Sprintf("fake%d", i)
		setVar(t, &requestQueued, func(ctx context.Context) {
			r.waitState(id, "running")
			<-ctx.Done()
		})
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		_, err := r.host.Request(ctx, id, "mcp/call", nil)
		cancel()
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeTimedOut {
			t.Errorf("%s: %v", id, err)
		}
		r.host.mu.Lock()
		open := r.host.plugins[id].proc.Peer().Pending()
		r.host.mu.Unlock()
		if len(open) != 0 {
			t.Errorf("%s: calls still open %v", id, open)
		}
	}
}

func TestDropByInOutSaidOnce(t *testing.T) {
	r := newHostRig(t, nil)
	res := r.host.o.Reserved
	var key string
	for k := range res.AfterPrefix {
		if key == "" || k < key {
			key = k
		}
	}
	r.installWith("clash", nil, nil, map[string]any{}, "0.1.0", fmt.Sprintf(`
[[commands]]
id = "clash.go"
title = "Clash: go"

[[keys]]
key = "prefix %s"
command = "clash.go"
`, key))
	r.host.Load(r.reg)
	r.host.Reload(r.reg)
	r.host.Reload(r.reg)
	want := []string{fmt.Sprintf("Clash's key prefix %s is InOut's own now, so it was dropped", key)}
	if said := r.saidLines(); !slices.Equal(said, want) {
		t.Errorf("said %q, want %q", said, want)
	}
}

func TestRestartQueuesOnlySubscribedEvents(t *testing.T) {
	r := newHostRig(t, nil)
	setVar(t, &Backoff, []time.Duration{300 * time.Millisecond, 300 * time.Millisecond})
	setVar(t, &QueueLimit, 5)
	// It crashes on its first claude/stop, then on restart runs normally.
	r.install("fake", []string{"tabs.read", "claude.events"}, []string{"startup"}, map[string]any{
		"subscribe": []string{"claude/stop"},
		"on":        []map[string]any{{"event": "claude/stop", "method": "exit"}},
	}, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("fake", "running")
	r.host.Event("claude/stop", map[string]any{})
	waitFor(t, "the crash", func() bool { _, why := r.host.State("fake"); return why != "" })
	for range 20 {
		r.host.Event("tab/changed", map[string]any{})
	}
	if err := r.host.Send("fake", "command/run", map[string]any{"command": "fake.go"}); err != nil {
		t.Fatalf("command/run refused while it restarts: %v", err)
	}
}

// installTool installs a fake plugin with one Claude tool, fake_get.
func (r *hostRig) installTool(id string, activation []string, script map[string]any) {
	r.t.Helper()
	dir := paths.PluginDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "get.json"), []byte(`{"type":"object","properties":{}}`), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.installWith(id, []string{"claude.tools"}, activation, script, "0.1.0", fmt.Sprintf(`
[[mcpTools]]
name = "%s_get"
description = "Gets it."
inputSchema = "get.json"
`, id))
}

// mcpCallID is the id of the last mcp/call plugin id's fake received, or 0.
func (r *hostRig) mcpCallID(id string) int64 {
	var n int64
	for _, m := range r.messages(id) {
		if m["method"] == "mcp/call" {
			if f, ok := m["id"].(float64); ok {
				n = int64(f)
			}
		}
	}
	return n
}

func TestCallTool(t *testing.T) {
	r := newHostRig(t, nil)
	r.installTool("fake", nil, map[string]any{"answerDelayMs": 500,
		"toolResult": map[string]any{"content": []any{map[string]any{"type": "text", "text": "4 turns"}}}})
	r.host.Load(r.reg)

	call := MCPCall{Tool: "fake_get", Args: json.RawMessage(`{"n":1}`), Tab: "t1", Session: "s1", Repo: "/p", Cwd: "/p/sub"}
	type result struct {
		res json.RawMessage
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := r.host.CallTool(context.Background(), call)
		done <- result{res, err}
	}()
	waitFor(t, "the mcp/call", func() bool { return r.mcpCallID("fake") != 0 })
	id := r.mcpCallID("fake")
	if got, ok := r.host.OpenCall("fake", id); !ok || got.Tab != "t1" || got.Session != "s1" {
		t.Errorf("OpenCall while it waits: %+v %v", got, ok)
	}
	if _, ok := r.host.OpenCall("other", id); ok {
		t.Error("another plugin sees the call as open")
	}
	got := <-done
	if got.err != nil || !strings.Contains(string(got.res), "4 turns") {
		t.Fatalf("CallTool: %s %v", got.res, got.err)
	}
	if _, ok := r.host.OpenCall("fake", id); ok {
		t.Error("the call is still open once answered")
	}
	var sent map[string]any
	for _, m := range r.messages("fake") {
		if m["method"] == "mcp/call" {
			sent, _ = m["params"].(map[string]any)
		}
	}
	want := map[string]any{"tool": "fake_get", "args": map[string]any{"n": 1.0}, "tab": "t1", "session": "s1", "project": "/p", "projectId": "", "cwd": "/p/sub"}
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("mcp/call params %v, want %v", sent, want)
	}

	if _, err := r.host.CallTool(context.Background(), MCPCall{Tool: "fake_nope"}); err == nil || err.Error() != "no plugin has the tool fake_nope" {
		t.Errorf("unknown tool: %v", err)
	}
}

func TestCallToolTimesOutAndCancels(t *testing.T) {
	setVar(t, &MCPToolWait, 200*time.Millisecond)
	r := newHostRig(t, nil)
	r.installTool("fake", []string{"startup"}, map[string]any{"answerDelayMs": 2000})
	r.host.Load(r.reg)
	r.waitState("fake", "running")

	start := time.Now()
	_, err := r.host.CallTool(context.Background(), MCPCall{Tool: "fake_get"})
	if err == nil || err.Error() != "Fake didn't answer in time" || time.Since(start) > time.Second {
		t.Errorf("slow tool: %v after %v", err, time.Since(start))
	}
	if id := r.mcpCallID("fake"); id == 0 {
		t.Fatal("no mcp/call sent")
	} else if _, ok := r.host.OpenCall("fake", id); ok {
		t.Error("a timed-out call is still open")
	}

	// Claude giving up isn't the plugin being slow.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err = r.host.CallTool(ctx, MCPCall{Tool: "fake_get"})
	if err == nil || err.Error() != "the call was cancelled before Fake answered" {
		t.Errorf("cancelled: %v", err)
	}
}

// Review Focus 2: a plugin that exits with a call open fails it at once,
// and comes back on its backoff.
func TestCallToolPluginDies(t *testing.T) {
	r := newHostRig(t, nil)
	r.installTool("fake", []string{"startup"}, map[string]any{
		"on": []any{map[string]any{"event": "mcp/call", "method": "exit"}}, "exitCode": 4})
	r.host.Load(r.reg)
	r.waitState("fake", "running")

	start := time.Now()
	_, err := r.host.CallTool(context.Background(), MCPCall{Tool: "fake_get"})
	if err == nil || err.Error() != "Fake stopped: it exited with status 4" {
		t.Errorf("died: %v", err)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("the answer took %v", took)
	}
	if id := r.mcpCallID("fake"); id == 0 {
		t.Fatal("no mcp/call sent")
	} else if _, ok := r.host.OpenCall("fake", id); ok {
		t.Error("the dead plugin's call is still open")
	}
	waitFor(t, "a second initialize", func() bool {
		n := 0
		for _, m := range r.methods("fake") {
			if m == "initialize" {
				n++
			}
		}
		return n >= 2
	})
	r.waitState("fake", "running")
}

func TestCallToolStopped(t *testing.T) {
	r := newHostRig(t, nil)
	r.installTool("fake", []string{"startup"}, map[string]any{"exitAfterInit": true, "exitCode": 3})
	r.host.Load(r.reg)
	r.waitState("fake", "stopped")
	_, err := r.host.CallTool(context.Background(), MCPCall{Tool: "fake_get"})
	if err == nil || err.Error() != "Fake stopped after 3 crashes: inout plugin doctor fake" {
		t.Errorf("stopped: %v", err)
	}
}

func (r *hostRig) goneCount(id string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, g := range r.gone {
		if g == id {
			n++
		}
	}
	return n
}

// Gone is told each time a plugin's process goes: a crash, a reload that
// changed it, or its removal. A plugin left as it was isn't.
func TestGoneTold(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("crashes", nil, []string{"startup"}, map[string]any{"exitAfterInit": true, "exitCode": 3}, "0.1.0")
	r.install("keeps", nil, []string{"startup"}, map[string]any{}, "0.1.0")
	r.install("changes", nil, []string{"startup"}, map[string]any{}, "0.1.0")
	r.install("goes", nil, []string{"startup"}, map[string]any{}, "0.1.0")
	r.host.Load(r.reg)
	r.waitState("crashes", "stopped")
	r.waitState("changes", "running")
	r.waitState("goes", "running")
	if n := r.goneCount("crashes"); n != 3 {
		t.Errorf("gone told of crashes %d times, want 3", n)
	}

	r.install("changes", nil, []string{"startup"}, map[string]any{}, "0.2.0")
	r.reg.Remove("goes")
	r.host.Reload(r.reg)
	waitFor(t, "gone for changes and goes", func() bool { return r.goneCount("changes") == 1 && r.goneCount("goes") == 1 })
	if n := r.goneCount("keeps"); n != 0 {
		t.Errorf("gone told of keeps %d times", n)
	}
}

func TestListMethodsTakeOwnLists(t *testing.T) {
	var mu sync.Mutex
	var served []string
	serve := func(name string) Method {
		return func(c Caller, params json.RawMessage) (any, error) {
			mu.Lock()
			served = append(served, name+" "+string(params))
			mu.Unlock()
			return nil, nil
		}
	}
	r := newHostRig(t, map[string]Method{"list/set": serve("list/set"), "list/close": serve("list/close")})
	r.installWith("fake", nil, []string{"startup"}, map[string]any{
		"afterInit": []map[string]any{
			{"method": "list/set", "params": map[string]any{"list": "fake.picker", "rows": []any{}}},
			{"method": "list/set", "params": map[string]any{"list": "other.picker", "rows": []any{}}},
			{"method": "list/close", "params": map[string]any{}},
			{"method": "list/close", "params": map[string]any{"list": "fake.picker"}},
		},
	}, "0.1.0", "\n[[lists]]\nid = \"fake.picker\"\ntitle = \"Notes\"\n")
	r.host.Load(r.reg)

	answers := map[float64]map[string]any{}
	waitFor(t, "four answers", func() bool {
		for _, m := range r.messages("fake") {
			if id, ok := m["id"].(float64); ok && m["method"] == nil {
				answers[id] = m
			}
		}
		return len(answers) == 4
	})
	code := func(id float64) (float64, string) {
		e, _ := answers[id]["error"].(map[string]any)
		c, _ := e["code"].(float64)
		msg, _ := e["message"].(string)
		return c, msg
	}
	if c, msg := code(2); c != CodeNoSuchThing || !strings.Contains(msg, "other.picker") {
		t.Errorf("someone else's list answered %v %q", c, msg)
	}
	if c, msg := code(3); c != CodeBadParams || !strings.Contains(msg, "list") {
		t.Errorf("list/close with no list answered %v %q", c, msg)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{`list/set {"list":"fake.picker","rows":[]}`, `list/close {"list":"fake.picker"}`}
	if !reflect.DeepEqual(served, want) {
		t.Errorf("served %q, want %q", served, want)
	}
}

// A built-in that keeps crashing is reported in InOut's words, with no
// doctor hint (it can't be installed or debugged), as "Notes stopped
// working after 3 crashes".
func TestBuiltinCrashWording(t *testing.T) {
	r := newHostRig(t, nil)
	bin := filepath.Join(t.TempDir(), "inout")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_BIN", bin)
	RegisterBuiltin(Builtin{ID: "notes", Manifest: []byte(strings.Replace(strings.ReplaceAll(echoManifest, "echo", "notes"), "Echo", "Notes", 1))})
	t.Cleanup(func() { ForgetBuiltin("notes") })
	r.host.Load(r.reg)
	r.waitState("notes", "stopped")

	line := "Notes stopped working after 3 crashes"
	if err := r.host.Send("notes", "command/run", map[string]any{}); err == nil || err.Error() != line {
		t.Errorf("Send to the stopped built-in: %v", err)
	}
	r.host.Stop()
	if said := r.saidLines(); !slices.Equal(said, []string{line}) {
		t.Errorf("said %q, want once %q", said, line)
	}
	if log := r.pluginLog("notes"); !strings.Contains(log, "inout: stopped after 3 crashes") {
		t.Errorf("plugin log lacks the stop:\n%s", log)
	}
}

// A server that is stopping doesn't wait long for a plugin that is still starting:
// the window waits for the server, and gives up on it.
func TestStopEndsAPluginThatIsStillStarting(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, []string{"startup"}, map[string]any{"initDelayMs": 60_000}, "0.1.0")
	r.host.Load(r.reg)
	waitFor(t, "the plugin to have a process", func() bool { return len(r.host.Programs()) == 1 })
	began := time.Now()
	r.host.Stop()
	if took := time.Since(began); took > 4*time.Second {
		t.Errorf("stopping took %v", took)
	}
	if left := r.host.Programs(); len(left) != 0 {
		t.Errorf("still running: %v", left)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, line := range r.logged {
		if strings.Contains(line, "crashed") {
			t.Errorf("it's put down as a crash: %s", line)
		}
	}
}

// Nor does turning one off, or putting another version in its place.
func TestAPluginReplacedWhileItStartsIsEnded(t *testing.T) {
	r := newHostRig(t, nil)
	r.install("fake", nil, []string{"startup"}, map[string]any{"initDelayMs": 60_000}, "0.1.0")
	r.host.Load(r.reg)
	waitFor(t, "the plugin to have a process", func() bool { return len(r.host.Programs()) == 1 })
	began := time.Now()
	r.install("fake", nil, []string{"startup"}, map[string]any{}, "0.2.0")
	r.host.Reload(r.reg)
	waitFor(t, "the new version to run", func() bool { s, _ := r.host.State("fake"); return s == StateRunning })
	if took := time.Since(began); took > 4*time.Second {
		t.Errorf("it took %v", took)
	}
}

// The older Decisions add-on for Claude Code does nothing in a tab where
// <state>/plugins/decisions is there, so a built-in can keep a folder by its
// own id while it's on.
func TestABuiltinKeepsAFolderByItsIDWhileItIsOn(t *testing.T) {
	r := newHostRig(t, nil)
	bin := filepath.Join(t.TempDir(), "inout")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec cat >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_BIN", bin)
	RegisterBuiltin(Builtin{ID: "echo", Manifest: []byte(echoManifest), KeepsFolder: true})
	t.Cleanup(func() { ForgetBuiltin("echo") })
	dir := paths.PluginDir("echo")
	load := func(on bool) {
		reg := registryOf()
		reg.Put("echo", Installed{Enabled: on})
		r.host.Reload(reg)
	}
	there := func(want bool, when string) {
		t.Helper()
		if _, err := os.Stat(dir); (err == nil) != want {
			t.Errorf("%s: the folder is there: %v, want %v", when, err == nil, want)
		}
	}

	r.host.Load(registryOf()) // a new install, which lists nothing
	there(true, "a new install")
	load(true)
	there(true, "on")
	load(true)
	there(true, "on again")
	load(false)
	there(false, "off")

	// The link an install by hand left, which an older InOut still runs from.
	code := t.TempDir()
	if err := os.Symlink(code, dir); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		load(on)
		if to, err := os.Readlink(dir); err != nil || to != code {
			t.Errorf("on %v: the link goes to %q, %v", on, to, err)
		}
	}

	// Its folder has gone, so the link leads nowhere.
	if err := os.Remove(code); err != nil {
		t.Fatal(err)
	}
	load(true)
	there(true, "on with a link to nothing")

	if err := os.WriteFile(filepath.Join(dir, "main.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	load(false)
	there(true, "off with something in it")
}

func TestABuiltinKeepsNoFolderByItsIDUnlessItAsks(t *testing.T) {
	r := newHostRig(t, nil)
	registerEcho(t)
	t.Setenv("INOUT_BIN", "/usr/bin/false")
	r.host.Load(registryOf())
	if _, err := os.Lstat(paths.PluginDir("echo")); err == nil {
		t.Error("it made one")
	}
}
