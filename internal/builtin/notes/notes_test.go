package notes

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

// testDirs keeps a test off A's live InOut: its own config and state
// folders, and no socket or tab to reach.
func testDirs(t *testing.T) {
	t.Helper()
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("INOUT_TAB_ID", "")
	// ~/.claude/projects and ~/.claude/decisions are looked up from here:
	// a temp folder, unless the test has given one already. The run's own is
	// shared by every test.
	if home := os.Getenv("HOME"); !strings.HasPrefix(home, os.TempDir()) || home == filepath.Join(os.TempDir(), "home") {
		t.Setenv("HOME", t.TempDir())
	}
}

func TestManifestParses(t *testing.T) {
	testDirs(t)
	t.Setenv("INOUT_BIN", "/opt/inout")
	b, ok := pluginapi.FindBuiltin("notes")
	if !ok || b.Main == nil || b.Programs["edit"] != nil || b.Programs["notebook"] == nil || b.Programs["record"] != nil {
		t.Fatalf("notes isn't registered with its main and notebook programs, and no others: %+v", b)
	}
	m, err := pluginapi.BuiltinManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "notes" || m.Name != "Notes" || !slices.Equal(m.Activation, []string{"startup"}) {
		t.Fatalf("manifest %s %q activation %v", m.ID, m.Name, m.Activation)
	}
	perms := []string{"tabs.read", "tabs.read-screen", "tabs.write", "tabs.type", "tabs.decorate", "claude.events", "ui.notify", "ui.popup"}
	if !slices.Equal(m.Permissions, perms) {
		t.Errorf("permissions %v", m.Permissions)
	}
	var slots []string
	for _, d := range m.Decorations {
		slots = append(slots, d.Slot)
	}
	if !slices.Equal(slots, []string{"tab.badge", "tab.label", "strip"}) {
		t.Errorf("slots %v", slots)
	}

	run := []string{"/opt/inout", "builtin", "notes"}
	if !slices.Equal(m.Run.Command, run) {
		t.Errorf("run %v", m.Run.Command)
	}
	wantSpaces := []pluginapi.Space{
		{ID: "notes.notes", Title: "Notes", Icon: "✎", Command: append(slices.Clone(run), "notebook")},
	}
	if len(m.Spaces) != len(wantSpaces) {
		t.Fatalf("spaces %+v", m.Spaces)
	}
	for i, s := range wantSpaces {
		got := m.Spaces[i]
		if got.ID != s.ID || got.Title != s.Title || got.Icon != s.Icon || !slices.Equal(got.Command, s.Command) {
			t.Errorf("space %d is %+v, want %+v", i, got, s)
		}
	}

	if len(m.Lists) != 2 {
		t.Fatalf("lists %+v", m.Lists)
	}
	picker, asks := m.Lists[0], m.Lists[1]
	if picker.ID != "notes.picker" || picker.Title != "Notes" || picker.Empty != "No notes in this project. Find 'add a line' in the palette." ||
		!slices.Equal(picker.Keys, []pluginapi.ListKey{{Key: "d", Label: "delete", Stay: true}}) {
		t.Errorf("picker %+v", picker)
	}
	if asks.ID != "notes.asks" || asks.Title != "Quick questions" || asks.Empty != "No quick questions yet. Find 'ask a quick question' in the palette." ||
		!slices.Equal(asks.Keys, []pluginapi.ListKey{{Key: "p", Label: "keep", Stay: true}, {Key: "x", Label: "close", Stay: true}}) {
		t.Errorf("asks %+v", asks)
	}

	// The palette's titles, and what each command opens.
	titles := map[string]string{}
	opens := map[string]string{}
	for _, c := range m.Commands {
		titles[c.ID] = c.Title
		opens[c.ID] = c.Space + c.List
	}
	for id, title := range map[string]string{
		"notes.picker":  "All notes in this project",
		"notes.line":    "Add a line to this tab's notes",
		"notes.refresh": "Refresh Claude's record",
		"notes.ask":     "Ask a quick question",
		"notes.asks":    "Your quick questions",
		"notes.keep":    "Keep this quick question open",
	} {
		if titles[id] != title {
			t.Errorf("command %s is titled %q, want %q", id, titles[id], title)
		}
	}
	if title, ok := titles["notes.open"]; ok {
		t.Errorf("notes.open (%q) is a second palette row for the window's own action", title)
	}
	for id, what := range map[string]string{"notes.picker": "notes.picker", "notes.asks": "notes.asks"} {
		if opens[id] != what {
			t.Errorf("command %s opens %q, want %q", id, opens[id], what)
		}
	}

	// The keys (d71), with their group and label in the prefix menu.
	type key struct{ command, group, label string }
	keys := map[string]key{}
	for _, k := range m.Keys {
		keys[k.Key] = key{k.Command, k.Group, k.Label}
	}
	for k, want := range map[string]key{
		"prefix O": {"notes.picker", "Project", "all notes"},
		"prefix E": {"notes.line", "Session", "add a note"},
		"prefix a": {"notes.ask", "Session", "quick question"},
		"prefix A": {"notes.asks", "Session", "your questions"},
	} {
		if keys[k] != want {
			t.Errorf("key %s is %+v, want %+v", k, keys[k], want)
		}
	}
	if len(keys) != 4 { // ctrl+shift+e and ctrl+shift+o are InOut's own, for the notes and Claude's record
		t.Errorf("keys %+v", m.Keys)
	}
	if !slices.Equal(m.Selections, []pluginapi.Selection{{Key: "Y", Command: "notes.selection", Label: "add to notes"}}) {
		t.Errorf("selections %+v", m.Selections)
	}

	want := []pluginapi.Setting{
		{Key: "record", Title: "Keep a record of each session", About: "After each reply, a small extra Claude reads the session and writes a summary of it, with its plan and its links. To see it, search InOut for Claude's record. Nothing is written by itself while InOut's token use is low.", Type: "bool", Default: true},
		{Key: "model", Title: "Model that writes the record", About: "The Claude model that writes the record of each session, and writes up the answers to your quick questions. Sonnet is the bigger model and uses more of your Claude plan.", Type: "choice", Choices: []string{"haiku", "sonnet"}, Default: "haiku"},
		{Key: "claude", Title: "Program that writes the record", About: "Which claude command InOut runs to write the record of each session and to improve a prompt. Leave it empty unless you have more than one. Give only the program, with no options after it.", Type: "text", Runs: true},
		{Key: "askHours", Title: "Hours before a quick question closes", About: "A quick question goes to a Claude in a tab of its own. The tab closes this many hours after its last answer, unless you keep it.", Type: "number", Min: 1, Max: 48, Default: int64(4)},
	}
	if len(m.Settings) != len(want) {
		t.Fatalf("settings %+v", m.Settings)
	}
	for i, s := range want {
		got := m.Settings[i]
		if got.Key != s.Key || got.Title != s.Title || got.About != s.About || got.Type != s.Type || got.Runs != s.Runs || got.Shown != s.Shown ||
			!slices.Equal(got.Choices, s.Choices) || got.Min != s.Min || got.Max != s.Max || got.Default != s.Default {
			t.Errorf("setting %d is %+v, want %+v", i, got, s)
		}
	}
}

// Nothing A sees names a plugin: every title, label, list text and
// settings row reads like InOut's own.
func TestManifestNeverSaysPlugin(t *testing.T) {
	testDirs(t)
	b, _ := pluginapi.FindBuiltin("notes")
	m, err := pluginapi.BuiltinManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, c := range m.Commands {
		seen = append(seen, c.Title)
	}
	for _, k := range m.Keys {
		seen = append(seen, k.Label)
	}
	for _, s := range m.Spaces {
		seen = append(seen, s.Title)
	}
	for _, l := range m.Lists {
		seen = append(seen, l.Title, l.Empty)
		for _, k := range l.Keys {
			seen = append(seen, k.Label)
		}
	}
	for _, s := range m.Selections {
		seen = append(seen, s.Label)
	}
	for _, s := range m.Settings {
		seen = append(seen, s.Title, s.About)
	}
	for _, text := range seen {
		low := strings.ToLower(text)
		if strings.Contains(low, "plugin") || strings.Contains(low, "builtin") || strings.Contains(low, "built-in") || strings.HasPrefix(text, "Notes:") {
			t.Errorf("%q names a plugin", text)
		}
	}
}

// host is InOut's end of the pipes to Main.
type host struct {
	t       *testing.T
	in      io.WriteCloser      // Main's stdin
	answers chan map[string]any // Main's answers to the host's requests
}

// startMain starts Main. Its own requests (asking for the tabs when it
// starts) are answered with nothing at once, so it never waits on them.
func startMain(t *testing.T) (*host, chan int) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		code := Main(inR, outW, io.Discard)
		outW.Close()
		done <- code
	}()
	t.Cleanup(func() { inW.Close() })
	h := &host{t: t, in: inW, answers: make(chan map[string]any, 100)}
	go func() {
		defer close(h.answers)
		out := bufio.NewScanner(outR)
		for out.Scan() {
			var m map[string]any
			json.Unmarshal(out.Bytes(), &m)
			switch {
			case m["method"] == nil:
				h.answers <- m
			case m["id"] != nil:
				// From a goroutine of its own, so this loop keeps reading
				// while Main waits to take it. Main may have gone already.
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": nil})
				go inW.Write(append(b, '\n'))
			}
		}
	}()
	return h, done
}

func (h *host) send(v any) {
	h.t.Helper()
	b, _ := json.Marshal(v)
	if _, err := h.in.Write(append(b, '\n')); err != nil {
		h.t.Fatal(err)
	}
}

// next is Main's next answer to the host, decoded.
func (h *host) next() map[string]any {
	h.t.Helper()
	select {
	case m, ok := <-h.answers:
		if !ok {
			h.t.Fatal("Main's output ended")
		}
		return m
	case <-time.After(5 * time.Second):
		h.t.Fatal("Main said nothing")
	}
	return nil
}

func TestMainAnswersInitializeAndShutdown(t *testing.T) {
	testDirs(t)
	h, done := startMain(t)
	h.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"api": 1, "plugin": "notes", "settings": map[string]any{"model": "sonnet"}}})
	m := h.next()
	res, _ := m["result"].(map[string]any)
	if m["id"] != float64(1) || res["api"] != float64(1) || res["subscribe"] == nil {
		t.Fatalf("initialize answered %v", m)
	}
	// A command not built yet is ignored, and so is anything else.
	h.send(map[string]any{"jsonrpc": "2.0", "method": "command/run", "params": map[string]any{"command": "notes.ask", "tab": "t1"}})
	h.send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "nonsense"})
	if m := h.next(); m["id"] != float64(2) || m["error"] == nil {
		t.Fatalf("an unknown request answered %v", m)
	}
	h.send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "shutdown"})
	if m := h.next(); m["id"] != float64(3) || m["error"] != nil {
		t.Fatalf("shutdown answered %v", m)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("Main exited %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Main didn't exit after shutdown")
	}
}

func TestOptionsFromInitializeAndChanges(t *testing.T) {
	p := &plugin{}
	if s := p.options(); s != defaultOptions() {
		t.Fatalf("before initialize: %+v", s)
	}
	p.setOptions(json.RawMessage(`{"model":"sonnet","askHours":12,"record":false,"claude":"/x/fake-claude","floattermAsks":"/x/asks.json"}`))
	want := options{Record: false, Model: "sonnet", AskHours: 12, Claude: "/x/fake-claude", FloattermAsks: "/x/asks.json"}
	if s := p.options(); s != want {
		t.Fatalf("got %+v, want %+v", s, want)
	}
	// A setting cleared from settings.json is its default again, and one
	// of the wrong type is left at its default rather than losing the rest.
	p.setOptions(json.RawMessage(`{"model":42,"askHours":2}`))
	want = defaultOptions()
	want.AskHours = 2
	if s := p.options(); s != want {
		t.Fatalf("got %+v, want %+v", s, want)
	}
}

func TestClientCallsAndNotifications(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var got []string
	handled := make(chan struct{}, 10)
	c := newClient(outW, func(method string, params json.RawMessage) {
		got = append(got, method+" "+string(params))
		handled <- struct{}{}
	}, func(method string, _ json.RawMessage) (any, error) { return nil, errNoMethod(method) })
	go c.read(inR)
	t.Cleanup(func() { inW.Close() })
	out := bufio.NewScanner(outR)

	answer := make(chan error, 1)
	var res struct{ Path string }
	go func() { answer <- c.call("tab/notes", map[string]string{"tab": "t1"}, &res) }()
	if !out.Scan() {
		t.Fatal("no request")
	}
	var req struct {
		ID     int64
		Method string
		Params map[string]string
	}
	json.Unmarshal(out.Bytes(), &req)
	if req.Method != "tab/notes" || req.Params["tab"] != "t1" {
		t.Fatalf("sent %s", out.Bytes())
	}
	// Notifications arrive while the call waits, and are handled in order.
	io.WriteString(inW, `{"jsonrpc":"2.0","method":"tab/changed","params":{"n":1}}`+"\n")
	io.WriteString(inW, `{"jsonrpc":"2.0","method":"tab/changed","params":{"n":2}}`+"\n")
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]string{"path": "/n.md"}})
	inW.Write(append(b, '\n'))
	if err := <-answer; err != nil || res.Path != "/n.md" {
		t.Fatalf("call gave %+v, %v", res, err)
	}
	for range 2 {
		select {
		case <-handled:
		case <-time.After(5 * time.Second):
			t.Fatal("a notification wasn't handled")
		}
	}
	if !slices.Equal(got, []string{`tab/changed {"n":1}`, `tab/changed {"n":2}`}) {
		t.Fatalf("handled %v", got)
	}

	go c.notify("log", map[string]string{"text": "hi"}) // the pipe waits for the read below
	if !out.Scan() || !strings.Contains(out.Text(), `"method":"log"`) || strings.Contains(out.Text(), `"id"`) {
		t.Fatalf("notify sent %s", out.Text())
	}
	// An error from the host is the call's error.
	go func() { answer <- c.call("tab/get", nil, nil) }()
	out.Scan()
	json.Unmarshal(out.Bytes(), &req)
	b, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32002, "message": "no tab t9"}})
	inW.Write(append(b, '\n'))
	if err := <-answer; err == nil || err.Error() != "no tab t9" {
		t.Fatalf("an error answer gave %v", err)
	}
}

// A value the settings page wouldn't show isn't used either: the page has the
// default for a model it doesn't offer, and the nearest end for hours.
func TestOptionsAreWhatThePageShows(t *testing.T) {
	for in, want := range map[string]struct {
		model string
		hours int
	}{
		`{"model":"gpt","askHours":0}`:     {"haiku", 1},
		`{"model":"","askHours":500}`:      {"haiku", 48},
		`{"model":"sonnet","askHours":48}`: {"sonnet", 48},
	} {
		p := &plugin{}
		p.setOptions(json.RawMessage(in))
		if o := p.options(); o.Model != want.model || o.AskHours != want.hours {
			t.Errorf("%s gave %q and %d hours, want %+v", in, o.Model, o.AskHours, want)
		}
	}
}
