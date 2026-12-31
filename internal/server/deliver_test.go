package server

import (
	"encoding/json"
	"fmt"
	"github.com/AaronMachin/inout/internal/claudewire"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

func deliveryIDs(list []delivery) []string {
	var out []string
	for _, x := range list {
		out = append(out, x.ID)
	}
	return out
}

func TestDeliveriesTakeInOrder(t *testing.T) {
	var d deliveries
	d.add("t1", delivery{ID: "a", Text: "x"})
	d.add("t1", delivery{ID: "b", Text: "y"})
	now, back := d.take("t1", "s1", false)
	if got := deliveryIDs(now); !slices.Equal(got, []string{"a", "b"}) || len(back) != 0 {
		t.Fatalf("take gave now %v, back %v", got, deliveryIDs(back))
	}
	if now, back := d.take("t1", "s1", false); len(now) != 0 || len(back) != 0 {
		t.Fatalf("a second take gave %v and %v", now, back)
	}
}

func TestDeliveriesOtherSessionComesBack(t *testing.T) {
	var d deliveries
	d.add("t1", delivery{ID: "a", Text: "x", Session: "s1"})
	d.add("t1", delivery{ID: "b", Text: "y"})
	now, back := d.take("t1", "s2", false)
	if !slices.Equal(deliveryIDs(now), []string{"b"}) || !slices.Equal(deliveryIDs(back), []string{"a"}) {
		t.Fatalf("now %v, back %v", deliveryIDs(now), deliveryIDs(back))
	}
	// What came back has left the queue, for every session.
	for _, s := range []string{"s1", "s2"} {
		if now, back := d.take("t1", s, false); len(now) != 0 || len(back) != 0 {
			t.Fatalf("%s then took %v and %v", s, deliveryIDs(now), deliveryIDs(back))
		}
	}
}

func TestDeliveriesSameIDReplaces(t *testing.T) {
	var d deliveries
	d.add("t1", delivery{Plugin: "decisions", ID: "d3", Text: "one"})
	d.add("t1", delivery{Plugin: "decisions", ID: "d3", Text: "two"})
	d.add("t1", delivery{Plugin: "other", ID: "d3", Text: "mine"})
	now, _ := d.take("t1", "s1", false)
	if len(now) != 2 || now[0].Text != "two" || now[1].Plugin != "other" {
		t.Fatalf("take gave %+v", now)
	}
}

func TestDeliveriesCaps(t *testing.T) {
	var d deliveries
	for i := range deliverMax {
		if err := d.add("t1", delivery{ID: fmt.Sprint(i), Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.add("t1", delivery{ID: "one more", Text: "x"}); err == nil || err.Error() != "t1's queue is full" {
		t.Fatalf("the 65th add gave %v", err)
	}
	var e deliveries
	if err := e.add("t1", delivery{ID: "big", Text: strings.Repeat("x", deliverBytes-1)}); err != nil {
		t.Fatal(err)
	}
	if err := e.add("t1", delivery{ID: "more", Text: "xx"}); err == nil || err.Error() != "t1's queue is full" {
		t.Fatalf("an add past 64 KiB gave %v", err)
	}
	// A replacement is judged on what is left, so it may be as big as the
	// one it replaces.
	if err := e.add("t1", delivery{ID: "big", Text: strings.Repeat("y", deliverBytes)}); err != nil {
		t.Fatalf("replacing the big one gave %v", err)
	}
}

func TestDeliverMethod(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "nope", []string{"tabs.read"}, []string{"startup"}, map[string]any{
		"afterInit": []map[string]any{{"method": "claude/deliver", "params": map[string]any{"tab": "x", "id": "a", "text": "hi"}}},
	})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "nope", "running")
	eventually(t, 5*time.Second, "the refusal", func() bool {
		for _, m := range fakeMessages(msgs) {
			if e, ok := m["error"].(map[string]any); ok && e["code"] == float64(plugin.CodeNotPermitted) {
				return strings.Contains(fmt.Sprint(e["message"]), "claude.deliver")
			}
		}
		return false
	})

	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	float, err := ownedShell(ts, tab.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	call := func(p map[string]any) (json.RawMessage, error) {
		raw, _ := json.Marshal(p)
		out, err := srv.pluginMethods["claude/deliver"](plugin.Caller{Plugin: "decisions", Granted: []string{"claude.deliver"}}, raw)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	}
	out, err := call(map[string]any{"tab": tab.Record.ID, "id": "d1", "text": "hello"})
	if err != nil || string(out) != `{"queued":true,"watching":false}` {
		t.Fatalf("got %s, %v", out, err)
	}
	// A float counts as its tab.
	if _, err := call(map[string]any{"tab": float.Record.ID, "id": "d2", "text": "hi"}); err != nil {
		t.Fatal(err)
	}
	now, _ := srv.deliveries.take(tab.Record.ID, "", false)
	if !slices.Equal(deliveryIDs(now), []string{"d1", "d2"}) || now[0].Plugin != "decisions" {
		t.Fatalf("queued %+v", now)
	}
	_, err = call(map[string]any{"tab": "x", "id": "d1", "text": "hello"})
	wantCode(t, err, plugin.CodeNoSuchThing, "no tab x")
	_, err = call(map[string]any{"tab": tab.Record.ID, "id": "d1"})
	wantCode(t, err, plugin.CodeBadParams, "give some text")
	_, err = call(map[string]any{"tab": tab.Record.ID, "text": "hi"})
	wantCode(t, err, plugin.CodeBadParams, "give an id")
}

func TestDeliverHandedBackOnClose(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read", "claude.deliver"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", "running")
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"tab": tab.Record.ID, "id": "d9", "text": "hi"})
	if _, err := srv.pluginMethods["claude/deliver"](plugin.Caller{Plugin: "fake"}, raw); err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.Close(id)
	eventually(t, 5*time.Second, "claude/undelivered", func() bool { return len(heard(msgs, "claude/undelivered")) == 1 })
	got := heard(msgs, "claude/undelivered")[0]
	if got["tab"] != id || got["reason"] != "closed" || fmt.Sprint(got["ids"]) != "[d9]" {
		t.Fatalf("claude/undelivered %v", got)
	}
}

// hookReply sends a hook as inout hook does and returns the op's answer.
func hookReply(t *testing.T, srv *Server, tab string, pid int, e claude.Event) hookAnswer {
	t.Helper()
	args, err := json.Marshal(hookArgs{PID: pid, Event: e})
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "hook", Caller: tab, Args: args})
	if reply.Error != "" {
		t.Fatalf("%s: %s", e.Name, reply.Error)
	}
	var a hookAnswer
	if err := json.Unmarshal(reply.Data, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// hookTab is a tab running sleep, a server with a plugin allowed to
// deliver, and the plugin's message log.
func hookTab(t *testing.T) (srv *Server, tab *Tab, msgs, dir string) {
	t.Helper()
	dir = setup(t)
	msgs = installFake(t, "fake", []string{"tabs.read", "claude.deliver"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", "running")
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	return srv, tab, msgs, dir
}

func queue(t *testing.T, srv *Server, tab, id, text, session string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"tab": tab, "id": id, "text": text, "session": session})
	if _, err := srv.pluginMethods["claude/deliver"](plugin.Caller{Plugin: "fake"}, raw); err != nil {
		t.Fatal(err)
	}
}

func TestHookHandsOverOnPostToolUse(t *testing.T) {
	srv, tab, msgs, _ := hookTab(t)
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	queue(t, srv, id, "d3", "On decision 3: yes", "")
	a := hookReply(t, srv, id, pid, claude.Event{Name: "PostToolUse", SessionID: "s1"})
	if !a.Taken || a.Context != "On decision 3: yes" || a.Block != "" {
		t.Fatalf("answer %+v", a)
	}
	eventually(t, 5*time.Second, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
	got := heard(msgs, "claude/delivered")[0]
	if got["tab"] != id || got["session"] != "s1" || got["event"] != "postToolUse" || fmt.Sprint(got["ids"]) != "[d3]" {
		t.Fatalf("claude/delivered %v", got)
	}
	if a := hookReply(t, srv, id, pid, claude.Event{Name: "PostToolUse", SessionID: "s1"}); a.Context != "" || a.Block != "" {
		t.Fatalf("a second hook answered %+v", a)
	}
}

// A subagent's tool call fires PostToolUse with the parent's session id. It
// gets nothing: what is queued is for the main conversation's Claude, which
// takes it on its own next hook.
func TestHookSubagentToolCallLeavesQueue(t *testing.T) {
	srv, tab, msgs, _ := hookTab(t)
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	queue(t, srv, id, "d3", "On decision 3: yes", "")
	a := hookReply(t, srv, id, pid, claude.Event{Name: "PostToolUse", SessionID: "s1", AgentID: "a1"})
	if !a.Taken || a.Context != "" || a.Block != "" {
		t.Fatalf("the subagent got %+v", a)
	}
	if a := hookReply(t, srv, id, pid, claude.Event{Name: "PostToolUse", SessionID: "s1"}); a.Context != "On decision 3: yes" {
		t.Fatalf("the main Claude got %+v", a)
	}
	eventually(t, 5*time.Second, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
}

func TestHookJoinsInOrder(t *testing.T) {
	srv, tab, _, _ := hookTab(t)
	queue(t, srv, tab.Record.ID, "a", "one", "")
	queue(t, srv, tab.Record.ID, "b", "two", "")
	a := hookReply(t, srv, tab.Record.ID, tab.Term.ProgramPID(), claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go"})
	if a.Context != "one\n\ntwo" {
		t.Fatalf("answer %+v", a)
	}
}

func TestHookStopBlocks(t *testing.T) {
	srv, tab, msgs, _ := hookTab(t)
	queue(t, srv, tab.Record.ID, "d3", "go on", "")
	a := hookReply(t, srv, tab.Record.ID, tab.Term.ProgramPID(), claude.Event{Name: "Stop", SessionID: "s1"})
	if a.Block != "go on" || a.Context != "" {
		t.Fatalf("answer %+v", a)
	}
	eventually(t, 5*time.Second, "claude/delivered", func() bool { return len(heard(msgs, "claude/delivered")) == 1 })
	if got := heard(msgs, "claude/delivered")[0]; got["event"] != "stop" {
		t.Fatalf("claude/delivered %v", got)
	}
}

func TestHookNothingQueuedStopDoesNotBlock(t *testing.T) {
	srv, tab, _, _ := hookTab(t)
	a := hookReply(t, srv, tab.Record.ID, tab.Term.ProgramPID(), claude.Event{Name: "Stop", SessionID: "s1"})
	if !a.Taken || a.Block != "" || a.Context != "" {
		t.Fatalf("answer %+v", a)
	}
}

func TestHookNotificationLeavesQueue(t *testing.T) {
	srv, tab, _, _ := hookTab(t)
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	queue(t, srv, id, "d3", "wait", "")
	a := hookReply(t, srv, id, pid, claude.Event{Name: "Notification", SessionID: "s1", NotificationType: "permission_prompt", Message: "?"})
	if !a.Taken || a.Context != "" || a.Block != "" {
		t.Fatalf("answer %+v", a)
	}
	if now, _ := srv.deliveries.take(id, "s1", false); !slices.Equal(deliveryIDs(now), []string{"d3"}) {
		t.Fatalf("the queue held %v", deliveryIDs(now))
	}
}

func TestHookNotTakenLeavesQueue(t *testing.T) {
	srv, tab, _, _ := hookTab(t)
	id := tab.Record.ID
	queue(t, srv, id, "d3", "wait", "")
	a := hookReply(t, srv, id, tab.Term.ProgramPID()+1, claude.Event{Name: "PostToolUse", SessionID: "s1"})
	if a.Taken || a.Context != "" {
		t.Fatalf("answer %+v", a)
	}
	if now, _ := srv.deliveries.take(id, "s1", false); len(now) != 1 {
		t.Fatalf("the queue held %v", deliveryIDs(now))
	}
}

func TestHookFloatUsesBarTab(t *testing.T) {
	srv, tab, _, dir := hookTab(t)
	float, err := ownedShell(srv.tabs, tab.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	queue(t, srv, tab.Record.ID, "d3", "for the float", "")
	a := hookReply(t, srv, float.Record.ID, float.Term.ProgramPID(), claude.Event{Name: "PostToolUse", SessionID: "f1"})
	if a.Context != "for the float" {
		t.Fatalf("answer %+v", a)
	}
}

func TestHookOtherSessionHandsBack(t *testing.T) {
	srv, tab, msgs, _ := hookTab(t)
	id := tab.Record.ID
	queue(t, srv, id, "d3", "for s1", "s1")
	a := hookReply(t, srv, id, tab.Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "s2", Source: "clear"})
	if a.Context != strings.TrimLeft(looseEndsNote, "\n") || a.Block != "" {
		t.Fatalf("answer %+v", a)
	}
	eventually(t, 5*time.Second, "claude/undelivered", func() bool { return len(heard(msgs, "claude/undelivered")) == 1 })
	got := heard(msgs, "claude/undelivered")[0]
	if got["tab"] != id || got["reason"] != "session" || fmt.Sprint(got["ids"]) != "[d3]" {
		t.Fatalf("claude/undelivered %v", got)
	}
	if n := len(heard(msgs, "claude/delivered")); n != 0 {
		t.Fatalf("claude/delivered sent %d times", n)
	}
	// A second hook from the same session has nothing left to hand back.
	hookReply(t, srv, id, tab.Term.ProgramPID(), claude.Event{Name: "PostToolUse", SessionID: "s2"})
	time.Sleep(300 * time.Millisecond)
	if n := len(heard(msgs, "claude/undelivered")); n != 1 {
		t.Fatalf("claude/undelivered sent %d times", n)
	}
}

func TestSessionStartEventHasSource(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read", "claude.events"}, []string{"startup"},
		map[string]any{"subscribe": []string{"claude/sessionStart"}})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", "running")
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	hookReply(t, srv, tab.Record.ID, tab.Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "s1", Source: "resume", Cwd: dir})
	eventually(t, 5*time.Second, "claude/sessionStart", func() bool { return len(heard(msgs, "claude/sessionStart")) == 1 })
	if got := heard(msgs, "claude/sessionStart")[0]; got["source"] != "resume" {
		t.Fatalf("claude/sessionStart %v", got)
	}
}

// A SessionStart's context is the plugins' instructions, then any delivered
// text after a blank line. Other events never carry the instructions.
func TestHookSessionStartStartsWithInstructions(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"tabs.read", "claude.deliver"}, []string{"startup"}, map[string]any{})
	giveInstructions(t, "fake", "Ask before you add.")
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", "running")
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	rules := strings.TrimLeft(looseEndsNote, "\n") + "\n\n## Fake\n\nAsk before you add."

	if a := hookReply(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"}); a.Context != rules {
		t.Errorf("with nothing delivered, context %q", a.Context)
	}
	queue(t, srv, id, "d3", "On decision 3: yes", "")
	if a := hookReply(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Source: "clear"}); a.Context != rules+"\n\nOn decision 3: yes" {
		t.Errorf("with text delivered, context %q", a.Context)
	}
	if _, fail := rawCall(t, srv, "rules-given", id, map[string]any{"session": "s1"}); fail != "" {
		t.Fatal(fail)
	}
	if a := hookReply(t, srv, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1"}); a.Context != "" {
		t.Errorf("a prompt's context %q", a.Context)
	}
}

// The plugins' instructions are offered until a hook says it printed them, as
// one that gave up waiting has told Claude nothing.
func TestInstructionsAreOfferedUntilPrinted(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"tabs.read", "claude.deliver"}, []string{"startup"}, map[string]any{})
	giveInstructions(t, "fake", "Ask before you add.")
	file := filepath.Join(t.TempDir(), "settings.json")
	t.Setenv("CLAUDE_SETTINGS_FILE", file)
	if _, err := claudewire.UpdateSettings(file, `"/opt/x/inout" hook`, false, false); err != nil {
		t.Fatal(err)
	}
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", "running")
	rules := strings.TrimLeft(looseEndsNote, "\n") + "\n\n## Fake\n\nAsk before you add."

	// Each step is a hook of a session, "mcp" for the MCP server asking, or
	// "printed" for the hook saying so. A hook ending in + is given the text.
	for name, steps := range map[string][]string{
		"the start printed them":               {"SessionStart s1+", "printed s1", "mcp", "UserPromptSubmit s1", "PostToolUse s1"},
		"the start gave up waiting":            {"SessionStart s1+", "mcp", "UserPromptSubmit s1+", "printed s1", "UserPromptSubmit s1"},
		"the start never got here":             {"mcp", "UserPromptSubmit s1+", "printed s1", "PostToolUse s1"},
		"the prompt came before the MCP asked": {"UserPromptSubmit s1", "mcp", "PostToolUse s1+", "printed s1", "UserPromptSubmit s1"},
		"the prompt gave up too":               {"mcp", "UserPromptSubmit s1+", "PostToolUse s1+", "printed s1", "PostToolUse s1"},
		"a missed start after /clear":          {"SessionStart s1+", "printed s1", "UserPromptSubmit s2+", "printed s2", "UserPromptSubmit s2"},
		"a compaction whose hook gave up":      {"SessionStart s1+", "printed s1", "SessionStart s1+", "PostToolUse s1+", "printed s1", "PostToolUse s1"},
		"a late word about the session before": {"SessionStart s1+", "SessionStart s2+", "printed s1", "UserPromptSubmit s2+"},
		"a hook that never says":               {"SessionStart s1+", "PostToolUse s1+", "PostToolUse s1+", "PostToolUse s1", "UserPromptSubmit s1"},
		"InOut couldn't be reached at all":     {"late", "UserPromptSubmit s1+", "printed s1", "UserPromptSubmit s1"},
		"only the MCP server got no answer":    {"SessionStart s1+", "printed s1", "late", "UserPromptSubmit s1"},
		"a tab from before InOut restarted":    {"UserPromptSubmit s1", "PostToolUse s1"},
	} {
		tab, err := ts.New("claude", dir, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		id, pid := tab.Record.ID, tab.Term.ProgramPID()
		for i, step := range steps {
			step, given := strings.CutSuffix(step, "+")
			what, session, _ := strings.Cut(step, " ")
			switch what {
			case "mcp":
				if data, _ := rawCall(t, srv, "plugin-instructions", id, nil); string(data) != `{"text":""}` {
					t.Fatalf("%s: the MCP server was given %s", name, data)
				}
			case "late":
				if data, _ := rawCall(t, srv, "plugin-instructions", id, map[string]any{"late": true}); string(data) != `{"text":""}` {
					t.Fatalf("%s: the MCP server was given %s", name, data)
				}
			case "printed":
				if _, fail := rawCall(t, srv, "rules-given", id, map[string]any{"session": session}); fail != "" {
					t.Fatalf("%s: %s", name, fail)
				}
			default:
				a := hookReply(t, srv, id, pid, claude.Event{Name: what, SessionID: session})
				if (a.Context == rules) != given || a.Rules != given {
					t.Errorf("%s, step %d (%s): context %q, rules %v", name, i+1, step, a.Context, a.Rules)
				}
			}
		}
	}
}

// A main agent's note takes back a line of the instructions by its words.
func TestMainAgentNoteQuotesTheInstructions(t *testing.T) {
	const words = "Leave alone tabs you didn't open"
	src, err := os.ReadFile("../mcp/instructions.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), words) || !strings.Contains(mainAgentNote, `"`+words+`"`) {
		t.Errorf("the note and the instructions don't both say %q", words)
	}
}
