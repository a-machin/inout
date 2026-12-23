//go:build e2e

package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/cli"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// The decisions plugin end to end: InOut with the plugin from
// DECISIONS_PLUGIN_DIR installed, a Claude tab that adds decisions through
// plugin-tool, answers given over the pane's socket as the pane gives them,
// the pointer handed over by the hook op, and decisions_get marking it sent.
// Run with
//
//	DECISIONS_PLUGIN_DIR=~/inout-term-plugin-agent-decisions go test -tags e2e ./internal/server -run Decisions -v
//
// HOME is a temp folder, as the plugin keeps decisions under
// $HOME/.claude/decisions, so nothing touches the person's own.

// copyPlugin copies a plugin's source, leaving out its build and .git, into
// a temp folder, so installing it builds there and never in place.
func copyPlugin(t *testing.T, src string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == "bin" || rel == ".git" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// keepGoSettings sets Go's cache, module and settings folders to what they
// are now, so a build still finds them once HOME is a temp folder.
func keepGoSettings(t *testing.T) {
	t.Helper()
	out, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE", "GOPATH", "GOENV").Output()
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]string
	if err := json.Unmarshal(out, &env); err != nil {
		t.Fatal(err)
	}
	for k, v := range env {
		if v != "" && v != "off" {
			t.Setenv(k, v)
		}
	}
}

// snapDecision is the part of a decision in a pane snapshot the test reads.
type snapDecision struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	State   string `json:"state"`
	Session string `json:"session"`
	Folder  string `json:"folder"`
	HeldFor *struct {
		Tab string `json:"tab"`
	} `json:"heldFor"`
}

// snapshot is the part of what serve sends a pane that the test reads.
type snapshot struct {
	Tab struct {
		ID string `json:"id"`
	} `json:"tab"`
	Session   string         `json:"session"`
	Decisions []snapDecision `json:"decisions"`
	Notice    string         `json:"notice"`
}

func (s snapshot) find(id string) (snapDecision, bool) {
	for _, d := range s.Decisions {
		if d.ID == id {
			return d, true
		}
	}
	return snapDecision{}, false
}

// fakePane talks to decisions serve over its pane socket as `decisions
// pane` does: a hello naming its window, then snapshots in and actions out.
type fakePane struct {
	c    net.Conn
	mu   sync.Mutex
	last snapshot
	seen int
}

func dialPane(t *testing.T, window string) *fakePane {
	t.Helper()
	sock := filepath.Join(paths.PluginData("decisions"), "pane.sock")
	var c net.Conn
	eventually(t, 10*time.Second, "the pane socket", func() bool {
		var err error
		c, err = net.Dial("unix", sock)
		return err == nil
	})
	t.Cleanup(func() { c.Close() })
	p := &fakePane{c: c}
	hello, _ := json.Marshal(map[string]string{"window": window})
	if _, err := c.Write(append(hello, '\n')); err != nil {
		t.Fatal(err)
	}
	go func() {
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
		for sc.Scan() {
			var s snapshot
			if json.Unmarshal(sc.Bytes(), &s) == nil {
				p.mu.Lock()
				p.last = s
				p.seen++
				p.mu.Unlock()
			}
		}
	}()
	return p
}

// wait waits for a snapshot ok accepts, and returns it.
func (p *fakePane) wait(t *testing.T, what string, ok func(snapshot) bool) snapshot {
	t.Helper()
	var s snapshot
	eventually(t, 10*time.Second, what, func() bool {
		p.mu.Lock()
		s = p.last
		n := p.seen
		p.mu.Unlock()
		return n > 0 && ok(s)
	})
	return s
}

func (p *fakePane) act(t *testing.T, a map[string]any) {
	t.Helper()
	b, _ := json.Marshal(a)
	if _, err := p.c.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}

// decisionFile is a decision file as the plugin wrote it.
func decisionFile(t *testing.T, folder, id string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(folder, id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// tool calls one of the decisions tools from tab caller and returns its text,
// failing the test on a refusal.
func tool(t *testing.T, srv *Server, caller, name string, args map[string]any) string {
	t.Helper()
	data, fail := rawCall(t, srv, "plugin-tool", caller, map[string]any{"tool": name, "args": args})
	if fail != "" {
		t.Fatalf("%s: %s", name, fail)
	}
	text, isErr := toolText(t, data)
	if isErr {
		t.Fatalf("%s refused: %s", name, text)
	}
	return text
}

// choice is decisions_add's arguments for a choice with this title and impact.
func choice(title, impact string) map[string]any {
	return map[string]any{
		"group":    "End to end",
		"kind":     "choice",
		"impact":   impact,
		"title":    title,
		"scenario": "The test asks it, so there is something to answer.",
		"options": []map[string]any{
			{"label": "Repo root", "changes": "one file at the root", "pros": []string{"one place to look"}, "cons": []string{"long paths"}},
			{"label": "Per package", "changes": "a file in each package", "pros": []string{"close to the code"}, "cons": []string{"copies drift"}, "notChosen": "no package needs its own"},
		},
		"recommendation": map[string]any{"option": 1, "reason": "other tools read from the root"},
	}
}

// claudeTab opens a tab with a Claude session in dir and waits for its repo.
func claudeTab(t *testing.T, srv *Server, ts *Tabs, dir, session string) (string, int) {
	t.Helper()
	tab, err := ts.New("command", dir, "claude", []string{"sleep", "120"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: session, Cwd: dir, Source: "startup"})
	repoKnown(t, ts, id)
	eventually(t, 5*time.Second, "tab "+id+"'s session", func() bool {
		tab := ts.Get(id)
		return tab != nil && tab.Record.Claude != nil && tab.Record.Claude.ID == session
	})
	return id, pid
}

// serveProcess is the pid of this test's decisions serve, found by its full
// command line, which names the test's own plugin folder, so no other
// InOut's plugin can match.
func serveProcess(t *testing.T) int {
	t.Helper()
	want := filepath.Join(paths.PluginDir("decisions"), "bin", "decisions") + " serve"
	out, err := exec.Command("ps", "-axo", "pid=,command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.Join(f[1:], " ") == want {
			pid, err := strconv.Atoi(f[0])
			if err == nil {
				return pid
			}
		}
	}
	return 0
}

// TestDecisionsEndToEnd drives the decisions plugin through InOut: Claude
// adds decisions, A answers in the pane, the answer reaches Claude through
// the hook, and Claude reading it marks it sent.
func TestDecisionsEndToEnd(t *testing.T) {
	src := os.Getenv("DECISIONS_PLUGIN_DIR")
	if src == "" {
		t.Skip("set DECISIONS_PLUGIN_DIR to the decisions plugin's source")
	}
	if strings.HasPrefix(src, "~/") {
		u, err := user.Current() // HOME is the run's own
		if err != nil {
			t.Fatal(err)
		}
		src = filepath.Join(u.HomeDir, src[2:])
	}
	keepGoSettings(t)
	dir := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(dir, "work")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if code := cli.Plugin([]string{"install", copyPlugin(t, src), "--yes"}, strings.NewReader(""), &out, &out, os.Getenv); code != 0 {
		t.Fatalf("install: exit %d\n%s", code, out.String())
	}
	// A second plugin hears the same tab and window events, so the test
	// can see what InOut sent decisions.
	spy := installFake(t, "spy", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"window/focus", "tab/closed"}})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "decisions", plugin.StateRunning)
	waitPlugin(t, srv, "spy", plugin.StateRunning)

	top := t
	x, xpid := claudeTab(t, srv, ts, repo, "s1")
	w := windowOn(t, srv, x)

	t.Run("add under step 2", func(t *testing.T) {
		if got := tool(t, srv, x, "decisions_add", choice("Where the config file lives", "changes-outcome")); got != "Added d1 to the pane. 1 open." {
			t.Fatalf("changes-outcome: %q", got)
		}
		got := tool(t, srv, x, "decisions_add", choice("Which test library to use", "easy-to-undo"))
		if !strings.HasPrefix(got, "Taken as your call under step 2 (d2): option 1, Repo root.") {
			t.Fatalf("easy-to-undo: %q", got)
		}
	})

	var window string
	t.Run("panel window is window/focus's window", func(t *testing.T) {
		w.send(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true})
		m := w.panelMessage("decisions", true)
		panel := ts.Get(m.Tab)
		if panel == nil || panel.Record.Kind != "panel" {
			t.Fatalf("the panel's tab %+v", panel)
		}
		for _, e := range panel.Record.Env {
			if v, ok := strings.CutPrefix(e, "INOUT_PANEL_WINDOW="); ok {
				window = v
			}
		}
		if window == "" {
			t.Fatalf("no INOUT_PANEL_WINDOW in %v", panel.Record.Env)
		}
		if !strings.HasSuffix(panel.Record.PanelOf, "@"+window) {
			t.Errorf("the panel is %q, its window %q", panel.Record.PanelOf, window)
		}
		eventually(t, 5*time.Second, "window/focus", func() bool { return len(heard(spy, "window/focus")) > 0 })
		focus := heard(spy, "window/focus")[0]
		if focus["window"] != window || focus["tab"] != x {
			t.Fatalf("window/focus %v, the pane's window %q", focus, window)
		}
		// The real pane, given that window, shows the window's tab.
		eventually(t, 10*time.Second, "the pane showing d1", func() bool {
			return strings.Contains(lastLines(panel.Term, 40), "Where the config")
		})
	})
	if window == "" {
		t.FailNow()
	}
	p := dialPane(t, window)

	var folder string
	t.Run("answer and send in the pane", func(t *testing.T) {
		s := p.wait(t, "d1 in the pane", func(s snapshot) bool { _, ok := s.find("d1"); return s.Tab.ID == x && ok })
		d1, _ := s.find("d1")
		folder = d1.Folder
		if d1.State != "open" || d1.Session != "s1" || s.Session != "s1" {
			t.Fatalf("d1 %+v in %+v", d1, s)
		}
		p.act(t, map[string]any{"do": "choose", "folder": folder, "id": "d1", "option": 2})
		p.wait(t, "d1 ready", func(s snapshot) bool { d, _ := s.find("d1"); return d.State == "ready" })
		p.act(t, map[string]any{"do": "send", "tab": x, "session": "s1", "decisions": []map[string]string{{"folder": folder, "id": "d1"}}})
		s = p.wait(t, "d1 held", func(s snapshot) bool {
			d, _ := s.find("d1")
			return d.HeldFor != nil && strings.HasPrefix(s.Notice, "Sent 1 answer")
		})
		if held, _ := decisionFile(t, folder, "d1")["heldFor"].(map[string]any); held["tab"] != x || held["session"] != "s1" {
			t.Fatalf("d1 is held for %v", held)
		}
	})

	t.Run("PostToolUse carries the pointer", func(t *testing.T) {
		a := hookReply(t, srv, x, xpid, claude.Event{Name: "PostToolUse", SessionID: "s1"})
		if !strings.HasPrefix(a.Context, "The person answered d1 in the decisions pane. Read it with decisions_get") {
			t.Fatalf("the hook gave %+v", a)
		}
		eventually(t, 5*time.Second, "d1 told to s1", func() bool {
			d := decisionFile(t, folder, "d1")
			return d["toldTo"] == "s1" && d["heldFor"] == nil
		})
		if a := hookReply(t, srv, x, xpid, claude.Event{Name: "PostToolUse", SessionID: "s1"}); a.Context != "" {
			t.Fatalf("the next hook gave %q too", a.Context)
		}
	})

	t.Run("decisions_get marks it sent", func(t *testing.T) {
		got := tool(t, srv, x, "decisions_get", map[string]any{"id": "d1"})
		if !strings.Contains(got, "Per package") {
			t.Fatalf("decisions_get: %q", got)
		}
		d := decisionFile(t, folder, "d1")
		if d["state"] != "sent" || d["sentAt"] == nil || d["toldAt"] != nil {
			t.Fatalf("d1 after decisions_get: state %v sentAt %v toldAt %v", d["state"], d["sentAt"], d["toldAt"])
		}
	})

	t.Run("decisions_calls lists Claude's call", func(t *testing.T) {
		got := tool(t, srv, x, "decisions_calls", map[string]any{})
		if !strings.HasPrefix(got, "d2 ") || !strings.Contains(got, "option 1, Repo root") || !strings.Contains(got, "impact easy-to-undo") || strings.Contains(got, "d1") {
			t.Fatalf("decisions_calls: %q", got)
		}
	})

	t.Run("held answer survives a plugin restart", func(t *testing.T) {
		if got := tool(t, srv, x, "decisions_add", choice("How long a session lasts", "changes-outcome")); !strings.HasPrefix(got, "Added d3") {
			t.Fatalf("d3: %q", got)
		}
		p.wait(t, "d3 in the pane", func(s snapshot) bool { _, ok := s.find("d3"); return ok })
		p.act(t, map[string]any{"do": "choose", "folder": folder, "id": "d3", "option": 1})
		p.wait(t, "d3 ready", func(s snapshot) bool { d, _ := s.find("d3"); return d.State == "ready" })
		p.act(t, map[string]any{"do": "send", "tab": x, "session": "s1", "decisions": []map[string]string{{"folder": folder, "id": "d3"}}})
		var before map[string]any
		eventually(t, 5*time.Second, "d3 held", func() bool {
			before, _ = decisionFile(t, folder, "d3")["heldFor"].(map[string]any)
			return before != nil
		})

		pid := serveProcess(t)
		if pid == 0 {
			t.Fatal("no decisions serve process found")
		}
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		eventually(t, 10*time.Second, "a new decisions serve", func() bool {
			again := serveProcess(t)
			return again != 0 && again != pid
		})
		waitPlugin(t, srv, "decisions", plugin.StateRunning)
		// Start queues the hold again under the same delivery, writing a new
		// hold time.
		var after map[string]any
		eventually(t, 10*time.Second, "d3 queued again", func() bool {
			after, _ = decisionFile(t, folder, "d3")["heldFor"].(map[string]any)
			return after != nil && after["at"] != before["at"]
		})
		if after["delivery"] != before["delivery"] {
			t.Fatalf("d3 was held by %v, now by %v", before["delivery"], after["delivery"])
		}

		a := hookReply(t, srv, x, xpid, claude.Event{Name: "PostToolUse", SessionID: "s1"})
		if n := strings.Count(a.Context, "answered d3"); n != 1 {
			t.Fatalf("the pointer to d3 came %d times: %q", n, a.Context)
		}
		if a := hookReply(t, srv, x, xpid, claude.Event{Name: "PostToolUse", SessionID: "s1"}); a.Context != "" {
			t.Fatalf("the next hook gave %q too", a.Context)
		}
		eventually(t, 5*time.Second, "d3 told to s1", func() bool {
			d := decisionFile(t, folder, "d3")
			return d["toldTo"] == "s1" && d["heldFor"] == nil
		})
		tool(t, srv, x, "decisions_get", map[string]any{"id": "d3"})
		if d := decisionFile(t, folder, "d3"); d["state"] != "sent" {
			t.Fatalf("d3 is %v", d["state"])
		}
		// serve went, and its panes with it: one comes back as the pane does.
		p = dialPane(top, window)
	})

	t.Run("focused tab closing moves the pane", func(t *testing.T) {
		y, _ := claudeTab(t, srv, ts, repo, "s3")
		z, _ := claudeTab(t, srv, ts, repo, "s4")
		tool(t, srv, y, "decisions_add", choice("What y asks", "changes-outcome"))
		tool(t, srv, z, "decisions_add", choice("What z asks", "changes-outcome"))
		w.show(y, 80, 24, y)
		p.wait(t, "the pane on y", func(s snapshot) bool { return s.Tab.ID == y && s.Session == "s3" })
		eventually(t, 5*time.Second, "window/focus to y", func() bool {
			f := heard(spy, "window/focus")
			return len(f) > 0 && f[len(f)-1]["tab"] == y
		})
		before := len(fakeMessages(spy))

		ts.Close(y)
		eventually(t, 5*time.Second, "tab/closed for y", func() bool {
			for _, m := range fakeMessages(spy)[before:] {
				if m["method"] == "tab/closed" {
					return true
				}
			}
			return false
		})
		var next string
		eventually(t, 5*time.Second, "window/focus after y closed", func() bool {
			for _, m := range fakeMessages(spy)[before:] {
				if params, _ := m["params"].(map[string]any); m["method"] == "window/focus" && params["window"] == window {
					next, _ = params["tab"].(string)
				}
			}
			return next != ""
		})
		var order []string
		for _, m := range fakeMessages(spy)[before:] {
			params, _ := m["params"].(map[string]any)
			order = append(order, fmt.Sprintf("%v %v", m["method"], params))
		}
		name := map[string]string{x: "x", y: "y", z: "z"}[next]
		t.Logf("after y closed the plugins heard: %v (the window went to %s)", order, name)
		if next == y {
			t.Fatalf("window/focus went to the closed tab")
		}
		session := ts.Get(next).Record.Claude.ID
		s := p.wait(t, "the pane on "+next, func(s snapshot) bool { return s.Tab.ID == next })
		if s.Session != session || len(s.Decisions) == 0 {
			t.Fatalf("the pane on %s shows session %q with %d decisions, want %q", next, s.Session, len(s.Decisions), session)
		}
		for _, d := range s.Decisions {
			if d.Session != session {
				t.Fatalf("the pane on %s shows %s of session %q", next, d.ID, d.Session)
			}
		}
	})

	t.Run("every file loads as the mod reads it", func(t *testing.T) {
		node, err := exec.LookPath("node")
		if err != nil {
			t.Skip("node isn't on PATH, so the files weren't checked the TypeScript tool's way")
		}
		files, _ := filepath.Glob(filepath.Join(home, ".claude", "decisions", "*", "d*.json"))
		if len(files) < 5 {
			t.Fatalf("only %d decision files: %v", len(files), files)
		}
		const check = `
const fs = require('fs')
const bad = []
for (const f of process.argv.slice(1)) {
  const d = JSON.parse(fs.readFileSync(f, 'utf8'))
  const want = { id: 'string', number: 'number', kind: 'string', title: 'string', state: 'string', createdAt: 'string', updatedAt: 'string' }
  for (const [k, t] of Object.entries(want)) if (typeof d[k] !== t) bad.push(f + ': ' + k + ' is ' + typeof d[k])
  if ('options' in d && !Array.isArray(d.options)) bad.push(f + ': options is not an array')
}
if (bad.length) { console.error(bad.join('\n')); process.exit(1) }
console.log(process.argv.length - 1 + ' files')
`
		out, err := exec.Command(node, append([]string{"-e", check}, files...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("node: %v\n%s", err, out)
		}
		if want := fmt.Sprintf("%d files", len(files)); strings.TrimSpace(string(out)) != want {
			t.Fatalf("node read %q, want %q", out, want)
		}
	})
}
