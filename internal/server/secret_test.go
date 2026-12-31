package server

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

const madeUpSecret = "hunter2madeup"

// hookOf is the event before or after a Bash command, as the server gets it: read
// from what Claude sends by inout hook, which passes only some of it on.
func hookOf(t *testing.T, name, command string) (e claude.Event) {
	t.Helper()
	sent, err := json.Marshal(map[string]any{"hook_event_name": name, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]string{"command": command}})
	must(t, err)
	read, err := claude.ParseEvent(strings.NewReader(string(sent)))
	must(t, err)
	passed, err := json.Marshal(read)
	must(t, err)
	must(t, json.Unmarshal(passed, &e))
	if strings.Contains(string(passed), madeUpSecret) {
		t.Errorf("inout hook passes on %s", passed)
	}
	return e
}

// What a command is given can be a password. Of one with nothing said of it only
// the program's name is on the row, in what's saved and in what plugins are sent.
func TestACommandsArgumentsAreKeptNowhere(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	tab, err := ts.New("claude", dir, "", []string{"sleep", "60"})
	must(t, err)
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	command := "cat -H 'key: " + madeUpSecret + "' x"
	for _, name := range []string{"PreToolUse", "PostToolUse", "PreToolUse"} {
		mustTake(t, ts, id, pid, hookOf(t, name, command))
	}
	info := listMessage([]*Tab{ts.Get(id)}, "").Tabs[0]
	if info.Tool != "Bash: cat" || info.LastAction != "Bash: cat" {
		t.Errorf("a window is sent %q and %q", info.Tool, info.LastAction)
	}
	ts.save()
	saved, err := os.ReadFile(paths.Tabs())
	must(t, err)
	if strings.Contains(string(saved), madeUpSecret) {
		t.Error("it's in tabs.json")
	}
}

// What an InOut from before that saved is cut down as it's read.
func TestACommandSavedBeforeIsCutDown(t *testing.T) {
	setup(t)
	old := "Bash cat " + madeUpSecret
	must(t, store.Save(paths.Tabs(), []store.TabRecord{
		{ID: "a", Claude: &claude.Session{Tool: old, LastAction: old}}, {ID: "b", Claude: &claude.Session{LastAction: "Edit till.go"}}, {ID: "c"},
	}))
	recs, err := store.LoadTabs(paths.Tabs())
	must(t, err)
	if c := recs[0].Claude; c.Tool != "Bash" || c.LastAction != "Bash" || recs[1].Claude.LastAction != "Edit till.go" {
		t.Errorf("read as %+v", recs)
	}
	ask := protocol.Notification{Kind: "needs_you", Text: "approve Bash: cat " + madeUpSecret}
	h := newHistory(paths.Notifications())
	h.add(ask)
	b, err := json.Marshal([]protocol.Notification{ask, {Kind: "done", Text: "approve it: now"}})
	must(t, err)
	must(t, store.WriteFile(paths.Notifications(), b))
	for _, n := range newHistory(paths.Notifications()).list() {
		if strings.Contains(n.Text, madeUpSecret) || n.Kind == "done" && n.Text != "approve it: now" {
			t.Errorf("read as %+v", n)
		}
	}
}

// A Claude typed in a shell says what it asks in what it prints, with the whole
// command, and so may any agent: only the tool and the program's name are taken.
func TestAnAgentsAskDoesNotShowTheCommand(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	talker(t, dir, "talker", false)
	tab, err := ts.New("command", dir, "", []string{"talker"})
	must(t, err)
	id := tab.Record.ID
	ready(t, ts, id)
	for msg, want := range map[string]string{
		"approve Bash: cat " + madeUpSecret:           "approve Bash",
		"approve Bash: PASS=" + madeUpSecret + " x9":  "approve Bash",
		"approve Fetch: https://x/?k=" + madeUpSecret: "approve Fetch",
		"Run this? $ cat " + madeUpSecret:             "Run this?",
		"trust this folder":                           "trust this folder",
	} {
		signals(t, dir, id, "state=working:app=talker", "state=blocked:app=talker:kind=permission:msg="+base64.StdEncoding.EncodeToString([]byte(msg)))
		eventually(t, 10*time.Second, "the ask "+want, func() bool {
			c := doing(ts.Get(id).Record)
			if c != nil && strings.Contains(c.NeedsYou, madeUpSecret) {
				t.Fatalf("%q asks %q", msg, c.NeedsYou)
			}
			return c != nil && c.State == claude.NeedsYou && c.NeedsYou == want
		})
	}
	// Anything else it says is kept, less what looks like a password.
	for _, says := range []string{"state=blocked", "state=blocked:kind=question", "state=error"} {
		msg := "Run this? password=" + madeUpSecret
		signals(t, dir, id, "state=working:app=talker", says+":app=talker:msg="+base64.StdEncoding.EncodeToString([]byte(msg)))
		eventually(t, 10*time.Second, "what goes with "+says, func() bool {
			said := ""
			if c := doing(ts.Get(id).Record); c != nil {
				said = c.NeedsYou + c.Stopped
			}
			if strings.Contains(said, madeUpSecret) {
				t.Fatalf("%s says %q", says, said)
			}
			return strings.HasPrefix(said, "Run this?")
		})
	}
	for _, n := range srv.history.list() {
		if strings.Contains(n.Text, madeUpSecret) {
			t.Errorf("the notifications list has %q", n.Text)
		}
	}
}

// Where copied text came from can be passed to a plugin that keeps it.
func TestAWindowIsNotSentACommandsArguments(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"tail", "-f", "/dev/null", "--", "/dev/null"})
	must(t, err)
	eventually(t, 5*time.Second, "its command", func() bool { return ts.Get(tab.Record.ID).Command != "" })
	if got := listMessage([]*Tab{ts.Get(tab.Record.ID)}, "").Tabs[0].Command; got != "tail …" {
		t.Errorf("a window is sent %q", got)
	}
}
