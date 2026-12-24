package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/cli"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// copyTally copies plugins/tally's source, leaving out any build, into a
// temp folder, so installing it builds there and never in the repository.
func copyTally(t *testing.T) string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "..", "plugins", "tally"))
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "tally")
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == "bin" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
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

// hasDecoration is whether tab id's decorations in m include want.
func hasDecoration(m protocol.Message, id string, want protocol.Decoration) bool {
	got, ok := decorationsOf(m, id)
	if m.Type != protocol.TypeTabs || !ok {
		return false
	}
	for _, d := range got {
		if d == want {
			return true
		}
	}
	return false
}

// toolText is the text and isError of a plugin-tool answer.
func toolText(t *testing.T, data json.RawMessage) (string, bool) {
	t.Helper()
	var res struct {
		Content []struct{ Type, Text string }
		IsError bool
	}
	if err := json.Unmarshal(data, &res); err != nil || len(res.Content) != 1 {
		t.Fatalf("a tool answered %s", data)
	}
	return res.Content[0].Text, res.IsError
}

// agreeToAsks stands in for InOut with the user pressing y in its window, until
// it's stopped: installing asks there, and nowhere else.
func agreeToAsks(t *testing.T) (stop func()) {
	t.Helper()
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			if m, err := protocol.NewDecoder(nc).Next(); err == nil && m.Type == protocol.TypeCall && m.Op == "ask" {
				protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeReply, ID: m.ID, Data: json.RawMessage(`"yes"`)})
			}
			nc.Close()
		}
	}()
	return func() { ln.Close() }
}

// TestTallyEndToEnd installs the real tally plugin with inout plugin install
// and drives it through a server and a window: hooks, tools, a command with
// a popup, and its panel.
func TestTallyEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the tally plugin")
	}
	dir := setup(t)
	var out bytes.Buffer
	stop := agreeToAsks(t)
	if code := cli.Plugin([]string{"install", copyTally(t), "--yes"}, strings.NewReader(""), &out, &out, os.Getenv); code != 0 {
		t.Fatalf("install: exit %d\n%s", code, out.String())
	}
	stop()
	srv, ts := pluginServer(t)

	tab, err := ts.New("command", dir, "claude", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	w := windowOn(t, srv, id)

	// A Stop hook starts tally, and the badge follows.
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
	hookVia(t, srv, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go"})
	hookVia(t, srv, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	badge := protocol.Decoration{Plugin: "tally", Slot: "tab.badge", Text: "#1", Style: "muted"}
	w.next("tally's #1 badge", func(m protocol.Message) bool { return hasDecoration(m, id, badge) })

	// tally_get answers for the tab that asks.
	repoKnown(t, ts, id)
	data, fail := rawCall(t, srv, "plugin-tool", id, map[string]any{"tool": "tally_get", "args": map[string]any{}})
	if text, isErr := toolText(t, data); fail != "" || isErr || text != "1 turn" {
		t.Fatalf("tally_get: %q %v %q", text, isErr, fail)
	}

	// tally_send types into a shell this session opened, and is refused one
	// it didn't.
	shell := openFrom(t, srv, id, "cat")
	data, fail = rawCall(t, srv, "plugin-tool", id, map[string]any{"tool": "tally_send", "args": map[string]any{"tab": shell}})
	if text, isErr := toolText(t, data); fail != "" || isErr || text != "Typed 1 turn so far into tab "+shell {
		t.Fatalf("tally_send: %q %v %q", text, isErr, fail)
	}
	eventually(t, 10*time.Second, "1 turn so far on the shell's screen", func() bool {
		return strings.Contains(lastLines(ts.Get(shell).Term, 10), "1 turn so far")
	})
	other, err := ts.New("command", dir, "other", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	data, fail = rawCall(t, srv, "plugin-tool", id, map[string]any{"tool": "tally_send", "args": map[string]any{"tab": other.Record.ID}})
	if text, isErr := toolText(t, data); fail != "" || !isErr || !strings.Contains(text, "wasn't opened by this session") {
		t.Fatalf("tally_send into another session's tab: %q %v %q", text, isErr, fail)
	}

	// tally.reset asks first, and y clears the badge.
	w.send(protocol.Message{Type: protocol.TypeCommand, Name: "tally.reset", Tab: id})
	popup := w.next("tally's popup", func(m protocol.Message) bool { return m.Type == protocol.TypePopup && m.Open })
	if popup.Tab != id {
		t.Fatalf("the popup is on %s, want %s", popup.Tab, id)
	}
	w.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: popup.ID, Choice: "y"})
	w.next("the badge cleared", func(m protocol.Message) bool {
		got, ok := decorationsOf(m, id)
		return m.Type == protocol.TypeTabs && ok && len(got) == 0
	})

	// Another turn, so the panel has a count to show.
	hookVia(t, srv, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	w.next("tally's #1 badge again", func(m protocol.Message) bool { return hasDecoration(m, id, badge) })

	// The panel is a panel tab running tally pane, which reaches serve and
	// lists the Claude tab, tab number and name then its count (the "Tally"
	// title is the window's frame, not the pane's).
	w.send(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true})
	m := w.panelMessage("tally", true)
	panel := ts.Get(m.Tab)
	if panel == nil || panel.Record.Kind != "panel" || panel.Record.PanelOf != "tally/tally" {
		t.Fatalf("the panel's tab %+v", panel)
	}
	eventually(t, 5*time.Second, "the panel listing 1 claude with a count of 1", func() bool {
		screen := lastLines(panel.Term, 30)
		if strings.Contains(screen, "Waiting for tally") {
			return false
		}
		for _, line := range strings.Split(screen, "\n") {
			if f := strings.Fields(line); len(f) >= 3 && f[len(f)-3] == "1" && f[len(f)-2] == "claude" && f[len(f)-1] == "1" {
				return true
			}
		}
		return false
	})
}
