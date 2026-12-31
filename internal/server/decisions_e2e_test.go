package server

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	decisionsbuiltin "github.com/AaronMachin/inout/internal/builtin/decisions"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
)

// Importing decisions registers it, which would start it in every test here
// that loads plugins. Only the tests below want it, so they register it
// themselves.
func init() { plugin.ForgetBuiltin("decisions") }

// decisionsServer is a server that has just been installed, with the decisions
// built-in and nothing else. HOME is a folder of its own, as decisions are kept
// under $HOME/.claude/decisions, and the only claude on PATH is one that finds
// nothing wrong with a decision.
func decisionsServer(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	home, bin := t.TempDir(), t.TempDir()
	stand := "#!/bin/sh\ncat >/dev/null\necho '{\"is_error\":false,\"result\":\"OK\",\"usage\":{}}'\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(stand), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	plugin.RegisterBuiltin(decisionsbuiltin.Builtin())
	t.Cleanup(func() { plugin.ForgetBuiltin("decisions") })
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "decisions", plugin.StateRunning)
	return srv, ts, home
}

// decisionsPane talks to the plugin over its socket as a pane does: a hello
// naming its window, then what it shows comes in and what's pressed goes out.
type decisionsPane struct {
	c    net.Conn
	mu   sync.Mutex
	last paneShows
}

// paneShows is the part of what a pane is sent that the tests read.
type paneShows struct {
	Tab struct {
		ID string `json:"id"`
	} `json:"tab"`
	Session   string `json:"session"`
	Decisions []struct {
		ID     string `json:"id"`
		State  string `json:"state"`
		Folder string `json:"folder"`
	} `json:"decisions"`
}

func dialDecisions(t *testing.T, window string) *decisionsPane {
	t.Helper()
	p := &decisionsPane{}
	eventually(t, busy, "the pane socket", func() bool {
		var err error
		p.c, err = net.Dial("unix", filepath.Join(paths.PluginData("decisions"), "pane.sock"))
		return err == nil
	})
	t.Cleanup(func() { p.c.Close() })
	p.act(t, map[string]any{"window": window})
	go func() {
		sc := bufio.NewScanner(p.c)
		sc.Buffer(nil, 16<<20)
		for sc.Scan() {
			var s paneShows
			if json.Unmarshal(sc.Bytes(), &s) == nil {
				p.mu.Lock()
				p.last = s
				p.mu.Unlock()
			}
		}
	}()
	return p
}

func (p *decisionsPane) act(t *testing.T, a map[string]any) {
	t.Helper()
	b, _ := json.Marshal(a)
	if _, err := p.c.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}

// state waits for the pane to show decision id in state, and gives its folder.
func (p *decisionsPane) state(t *testing.T, id, state string) (folder string) {
	t.Helper()
	eventually(t, busy, id+" "+state+" in the pane", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, d := range p.last.Decisions {
			if d.ID == id && d.State == state {
				folder = d.Folder
				return true
			}
		}
		return false
	})
	return folder
}

// answerIn picks option and sends it, as Enter in the pane does.
func (p *decisionsPane) answerIn(t *testing.T, tab, session, id string, option int) (folder string) {
	t.Helper()
	folder = p.state(t, id, "open")
	p.act(t, map[string]any{"do": "choose", "folder": folder, "id": id, "option": option})
	p.state(t, id, "ready")
	p.act(t, map[string]any{"do": "send", "tab": tab, "session": session, "decisions": []map[string]string{{"folder": folder, "id": id}}})
	return folder
}

// keptDecision is decision id as it's kept in folder.
func keptDecision(t *testing.T, folder, id string) map[string]any {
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

// decisionsTool calls one of the plugin's tools from tab and gives its text.
func decisionsTool(t *testing.T, srv *Server, tab, name string, args map[string]any) string {
	t.Helper()
	data, fail := rawCall(t, srv, "plugin-tool", tab, map[string]any{"tool": name, "args": args})
	if fail != "" {
		t.Fatalf("%s: %s", name, fail)
	}
	text, isErr := toolText(t, data)
	if isErr {
		t.Fatalf("%s refused: %s", name, text)
	}
	return text
}

func addDecision(t *testing.T, srv *Server, tab, title, want string) {
	t.Helper()
	got := decisionsTool(t, srv, tab, "decisions_add", map[string]any{
		"group": "Bakery site", "kind": "choice", "impact": "changes-outcome", "title": title,
		"checked":   "Read the page and opened it in a browser at seven in the morning",
		"scenario":  "A customer opens the bakery site at 7am, looks for today's bread and finds last week's list.",
		"ifNothing": "Customers keep turning up for bread that isn't baked that day.",
		"options": []map[string]any{
			{"label": "Show today's list", "changes": "I put today's bread at the top of the page", "pros": []string{"quick to read"}, "cons": []string{"needs writing each day"}},
			{"label": "Leave it as it is", "changes": "I leave the page alone", "pros": []string{"no work"}, "cons": []string{"still wrong"}, "notChosen": "people come for today's bread"},
		},
		"recommendation": map[string]any{"option": 1, "reason": "it's what people come for"},
	})
	if !strings.HasPrefix(got, want) {
		t.Fatalf("decisions_add: %q, want %q", got, want)
	}
}

// decisionsPID is the pid InOut has for the plugin's process.
func decisionsPID(srv *Server) int {
	for pid, p := range srv.host.Programs() {
		if p.ID == "decisions" {
			return pid
		}
	}
	return 0
}

// TestDecisionsE2E: on a new install Claude asks, the answer given in the pane
// is handed to its session once, even when the plugin is started again in
// between, and reading it marks it sent.
func TestDecisionsE2E(t *testing.T) {
	dir := setup(t)
	srv, ts, home := decisionsServer(t)
	for _, r := range srv.host.Catalogue().Refused {
		t.Errorf("%s was refused: %s", r.ID, r.Detail)
	}
	for _, d := range srv.host.Catalogue().Dropped {
		t.Errorf("%s lost %s: %s", d.Plugin, d.What, d.Reason)
	}
	// What the older add-on for Claude Code looks for, to do nothing here.
	if at, err := os.Stat(paths.PluginDir("decisions")); err != nil || !at.IsDir() {
		t.Errorf("no folder for the older add-on to find: %v", err)
	}
	srv.watchersBack = time.Time{} // no watcher of Claude's to wait for

	tab, err := ts.New("command", dir, "claude", []string{"sleep", "300"})
	if err != nil {
		t.Fatal(err)
	}
	x, pid := tab.Record.ID, tab.Term.ProgramPID()
	hookVia(t, srv, x, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir, Source: "startup"})
	repoKnown(t, ts, x)
	windowOn(t, srv, x)

	decisionsTool(t, srv, x, "decisions_session", map[string]any{"title": "Bakery site", "summary": "Fixing the bread list", "now": map[string]any{"text": "Reading the page"}})
	addDecision(t, srv, x, "Which bread the front page lists", "Added d1 to the pane.")

	// The first hook has the plugins' instructions too, so what counts is how
	// often the decision is named.
	given := func(id string) {
		t.Helper()
		times := func() int {
			return strings.Count(hookReply(t, srv, x, pid, claude.Event{Name: "PostToolUse", SessionID: "s1"}).Context, "answered "+id)
		}
		n := 0
		eventually(t, busy, "the answer to "+id, func() bool { n = times(); return n > 0 })
		if n != 1 {
			t.Fatalf("%s was given %d times at once", id, n)
		}
		if again := times(); again != 0 {
			t.Fatalf("%s was given again", id)
		}
	}

	p := dialDecisions(t, "client-1")
	folder := p.answerIn(t, x, "s1", "d1", 2)
	if !strings.HasPrefix(folder, filepath.Join(home, ".claude", "decisions")) {
		t.Fatalf("d1 is kept in %s", folder)
	}
	given("d1")
	if got := decisionsTool(t, srv, x, "decisions_get", map[string]any{"id": "d1"}); !strings.Contains(got, "Leave it as it is") {
		t.Fatalf("decisions_get: %q", got)
	}
	if d := keptDecision(t, folder, "d1"); d["state"] != "sent" {
		t.Fatalf("d1 is %v once read", d["state"])
	}

	addDecision(t, srv, x, "Where the opening hours go", "Added d2 to the pane.")
	p.answerIn(t, x, "s1", "d2", 1)
	eventually(t, busy, "d2 queued", func() bool { return keptDecision(t, folder, "d2")["heldFor"] != nil })
	was := decisionsPID(srv)
	if was == 0 {
		t.Fatal("no process for the plugin")
	}
	if err := syscall.Kill(was, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "the plugin back", func() bool { now := decisionsPID(srv); return now != 0 && now != was })
	waitPlugin(t, srv, "decisions", plugin.StateRunning)
	given("d2")
}
