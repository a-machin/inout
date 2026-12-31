package server

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// chatSession is a tab of srv whose Claude hooks are sent as its own would be.
type chatSession struct {
	t   *testing.T
	srv *Server
	id  string
	pid int
	n   *notified
}

// chatServer is a server with the plugins installed so far and a session in it
// that has been given a prompt. Waits are short.
func chatServer(t *testing.T) *chatSession {
	t.Helper()
	was, back := questionWait, sentBackFor
	questionWait, sentBackFor = 300*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { questionWait, sentBackFor = was, back })
	srv, ts := pluginServer(t)
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	n := &notified{}
	srv.notify = n.notify
	tab, err := ts.New("command", os.TempDir(), "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	c := &chatSession{t, srv, tab.Record.ID, tab.Term.ProgramPID(), n}
	c.hook(claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	c.prompt("build the till")
	return c
}

func (c *chatSession) hook(e claude.Event) hookAnswer {
	c.t.Helper()
	e.SessionID = "s1"
	raw, _ := json.Marshal(hookArgs{PID: c.pid, Event: e})
	ans, err := c.srv.calls["hook"](c.id, raw)
	if err != nil {
		c.t.Fatal(err)
	}
	return ans.(hookAnswer)
}

func (c *chatSession) prompt(text string) {
	c.hook(claude.Event{Name: "UserPromptSubmit", Prompt: text})
}

// says ends the turn with reply, read as Claude Code's own hook is, and gives
// its event.
func (c *chatSession) says(reply string) claude.Event {
	c.t.Helper()
	b, _ := json.Marshal(map[string]string{"hook_event_name": "Stop", "prompt_id": "p1", "last_assistant_message": reply})
	e, err := claude.ParseEvent(strings.NewReader(string(b)))
	if err != nil {
		c.t.Fatal(err)
	}
	c.hook(e)
	return e
}

// row is the tab as a window is told it.
func (c *chatSession) row() protocol.TabInfo {
	for _, tab := range c.srv.tabsMessage(c.srv.tabs.List()).Tabs {
		if tab.ID == c.id {
			return tab
		}
	}
	c.t.Fatal("the tab has gone")
	return protocol.TabInfo{}
}

// becomes waits for the tab to show state and what it asks.
func (c *chatSession) becomes(state, asks string) {
	c.t.Helper()
	eventually(c.t, 5*time.Second, "the tab to say "+state+" "+asks, func() bool {
		r := c.row()
		return r.State == state && r.NeedsYou == asks
	})
}

// told is what the user was notified of since the last time, once want have come.
func (c *chatSession) told(want ...string) {
	c.t.Helper()
	var got []string
	eventually(c.t, 5*time.Second, "to be told", func() bool { got = append(got, c.n.take()...); return len(got) >= len(want) })
	time.Sleep(50 * time.Millisecond)
	got = append(got, c.n.take()...)
	if len(got) != len(want) {
		c.t.Fatalf("told %q, want %q", got, want)
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			c.t.Fatalf("told %q, want %q", got, want)
		}
	}
}

func TestAQuestionInChatNeedsTheUserUntilAPromptComes(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.says("The till is built.\n\n**Which port should it use?**")
	c.becomes("needs_you", "Which port should it use?")
	c.told("needs you: Which port should it use?")
	if r := c.row(); !r.InChat {
		t.Error("the row doesn't say it was asked in chat")
	}
	if got := c.srv.tabs.waitingOrder(); !slices.Equal(got, []string{c.id}) {
		t.Errorf("waiting on the user: %v", got)
	}
	// Its box is open, so what is typed is a message and not an answer to a dialog.
	if asking(c.srv.tabs.Get(c.id)) {
		t.Error("taken for a dialog")
	}
	c.srv.tabs.Answered(c.id) // a key typed there
	c.becomes("needs_you", "Which port should it use?")

	// The hook coming again for the same reply isn't another question.
	c.says("The till is built.\n\n**Which port should it use?**")
	c.becomes("needs_you", "Which port should it use?")
	c.told()

	c.prompt("8080")
	c.becomes("working", "")
	c.says("Done, on 8080.")
	c.becomes("done", "")
	c.told("has finished")
	// Asked the same again after a prompt, it needs the user again.
	c.prompt("and the other till")
	c.says("The till is built.\n\n**Which port should it use?**")
	c.becomes("needs_you", "Which port should it use?")
	c.told("needs you")
}

// It's found by a rule with no model, so it's flagged on low as well.
func TestLowStillFlagsAQuestion(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.srv.spend.Set(spend.Low)
	c.says("Tidied.\n\nShall I push it?")
	c.becomes("needs_you", "Shall I push it?")
	c.told("needs you: Shall I push it?")
}

func TestAQuestionInChatOutlastsATurnClaudeStartsItself(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.says("Which port?")
	c.becomes("needs_you", "Which port?")
	c.told("needs you: Which port?")
	for _, prompt := range []string{"", "<task-notification>\n<task-id>b1</task-id>"} {
		c.prompt(prompt)
		c.hook(claude.Event{Name: "PreToolUse", ToolName: "Read"})
		c.becomes("needs_you", "Which port?")
		c.says("The tests in the background passed.")
		c.becomes("needs_you", "Which port?")
		c.told()
	}
	saved, _ := os.ReadFile(paths.Notifications())
	if n := strings.Count(string(saved), "Which port?"); n != 1 {
		t.Errorf("%d in the list of notifications, want the one", n)
	}
}

func TestAQuestionInChatGoesWhenSettled(t *testing.T) {
	setup(t)
	installFake(t, "pane", []string{"claude.events"}, []string{"startup"}, map[string]any{})
	c := chatServer(t)
	settle := map[string]func(){
		"in a plugin": func() {
			if _, err := callAs(t, c.srv, "pane", "claude/questionSettled", map[string]any{"tab": c.id, "session": "s1"}); err != nil {
				t.Fatal(err)
			}
		},
		"by the session": func() {
			if said, err := c.srv.clearFlag(c.id, c.id); err != nil || said != flagCleared {
				t.Fatal(said, err)
			}
		},
	}
	for how, does := range settle {
		c.prompt("go on")
		c.says("Which port?")
		c.becomes("needs_you", "Which port?")
		if _, err := callAs(t, c.srv, "pane", "claude/questionSettled", map[string]any{"tab": c.id, "session": "another"}); err != nil {
			t.Fatal(err)
		}
		c.becomes("needs_you", "Which port?")
		does()
		c.becomes("done", "")
		c.says("Which port?") // the hook again, for what is settled
		time.Sleep(50 * time.Millisecond)
		if r := c.row(); r.State != "done" {
			t.Errorf("settled %s, the same reply again says %s", how, r.State)
		}
	}
}

// stopHook is a manifest's Stop hook, which InOut waits for.
const stopHook = "\n[[claudeHooks]]\nevent = \"Stop\"\ncommand = [\"true\"]\ntimeout = 1\n"

func TestAQuestionAPluginSentBackIsNotFlagged(t *testing.T) {
	setup(t)
	installFakeWith(t, "pane", []string{"claude.hooks"}, []string{"startup"}, map[string]any{}, stopHook)
	c := chatServer(t)
	took := func(e claude.Event, kept bool) {
		raw, _ := json.Marshal(map[string]any{"key": e.InChat.Key, "kept": kept})
		if _, err := c.srv.calls["stop-took"](c.id, raw); err != nil {
			t.Fatal(err)
		}
	}
	e := c.says("Which port?")
	time.Sleep(50 * time.Millisecond)
	if r := c.row(); r.State != "working" {
		t.Fatalf("while the plugin's hook runs it says %s %q", r.State, r.NeedsYou)
	}
	took(e, true)
	c.hook(claude.Event{Name: "PreToolUse", ToolName: "mcp__inout__decisions_add"})
	c.says("Added 1 decision to the pane.")
	c.becomes("done", "")
	c.told("has finished")

	// Not sent back, with the plugins' hook the first to be heard.
	c.prompt("go on")
	took(e, false)
	c.says("Which port?")
	c.becomes("needs_you", "Which port?")
	c.told("needs you: Which port?")

	// A hook that is never heard from holds it up and no more.
	c.prompt("go on")
	c.says("Which host?")
	c.becomes("needs_you", "Which host?")
}

func TestAPluginSaysAQuestionIsItsOwn(t *testing.T) {
	for name, tc := range map[string]struct {
		script map[string]any
		perms  []string
		state  string
		asked  bool
	}{
		"it is":              {map[string]any{"answers": map[string]any{"claude/question": map[string]any{"taken": true}}}, []string{"claude.events"}, "done", true},
		"it isn't":           {map[string]any{"answers": map[string]any{"claude/question": map[string]any{"taken": false}}}, []string{"claude.events"}, "needs_you", true},
		"it says nothing":    {map[string]any{"answers": map[string]any{"claude/question": nil}}, []string{"claude.events"}, "needs_you", true},
		"it is too slow":     {map[string]any{"answerDelayMs": 5000, "answers": map[string]any{"claude/question": map[string]any{"taken": true}}}, []string{"claude.events"}, "needs_you", true},
		"it doesn't answer":  {map[string]any{}, []string{"claude.events"}, "needs_you", false},
		"it may not be told": {map[string]any{"answers": map[string]any{"claude/question": map[string]any{"taken": true}}}, []string{"tabs.read"}, "needs_you", false},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			msgs := installFake(t, "pane", tc.perms, []string{"startup"}, tc.script)
			c := chatServer(t)
			waitPlugin(t, c.srv, "pane", plugin.StateRunning)
			c.says("It's built. Which port?")
			asks := ""
			if tc.state == "needs_you" {
				asks = "Which port?"
			}
			c.becomes(tc.state, asks)
			got := heard(msgs, "claude/question")
			if len(got) == 1 != tc.asked {
				t.Fatalf("the plugin was asked %v", got)
			}
			if tc.asked && (got[0]["tab"] != c.id || got[0]["session"] != "s1" || got[0]["promptId"] != "p1" || got[0]["question"] != "Which port?" || got[0]["replyEnd"] != "It's built. Which port?") {
				t.Errorf("the plugin was asked with %v", got[0])
			}
			if first := heard(msgs, "initialize"); len(first) != 1 || !slices.Contains(first[0]["asks"].([]any), any("claude/question")) {
				t.Errorf("it was started with %v", first)
			}
		})
	}
}

// InOut answering a stop with something else to do isn't the user's answer.
func TestAQuestionStandsWhileClaudeDoesWhatInOutGaveIt(t *testing.T) {
	setup(t)
	c := chatServer(t)
	if err := c.srv.deliveries.add(c.id, delivery{Plugin: "pane", ID: "x", Text: "read this", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	c.says("Which port?")
	c.hook(claude.Event{Name: "PreToolUse", ToolName: "Read"})
	c.becomes("needs_you", "Which port?")
	c.says("Read it.")
	c.becomes("needs_you", "Which port?")
	c.told("needs you: Which port?")
}

func TestAQuestionInChatHidesSecrets(t *testing.T) {
	setup(t)
	c := chatServer(t)
	key := "sk-ant-" + strings.Repeat("a1B2", 12)
	c.says("Should I use " + key + "?")
	eventually(t, 5*time.Second, "the question", func() bool { return c.row().NeedsYou != "" })
	if got := c.row().NeedsYou; strings.Contains(got, key) {
		t.Errorf("it shows %q", got)
	}
}

// It is still waiting after InOut starts again, and is let neither sleep nor be
// taken for finished with.
func TestAQuestionInChatOutlastsARestart(t *testing.T) {
	r := store.TabRecord{Claude: &claude.Session{ID: "s1", State: claude.Done, Asked: "Which port?", AskedAt: time.Now()}}
	forgetClaudeProcess(&r)
	if state, asks := r.Claude.Shows(); state != claude.NeedsYou || asks != "Which port?" {
		t.Errorf("it says %s %q", state, asks)
	}
	if !waitsOnA(r.Claude) {
		t.Error("it doesn't wait on the user")
	}
}

// sentBackBy is what the plugins' own hook says once it has sent e back.
func (c *chatSession) sentBackBy(e claude.Event) {
	c.t.Helper()
	raw, _ := json.Marshal(map[string]any{"key": e.InChat.Key, "kept": true})
	if _, err := c.srv.calls["stop-took"](c.id, raw); err != nil {
		c.t.Fatal(err)
	}
}

func TestOneSentBackThatDoesNothingHasFinished(t *testing.T) {
	setup(t)
	installFakeWith(t, "pane", []string{"claude.hooks"}, []string{"startup"}, map[string]any{}, stopHook)
	c := chatServer(t)
	c.sentBackBy(c.says("Which port?"))
	c.becomes("done", "")
	c.told("has finished")
}

func TestOneSentBackAndInterruptedHasNotFinished(t *testing.T) {
	setup(t)
	installFakeWith(t, "pane", []string{"claude.hooks"}, []string{"startup"}, map[string]any{}, stopHook)
	c := chatServer(t)
	e := c.says("Which port?")
	c.sentBackBy(e)
	c.hook(claude.Event{Name: "Interrupt", Source: "user"})
	time.Sleep(2 * sentBackFor)
	c.becomes("paused", "")
	c.told()
}

// A turn Claude starts itself while a plugin is asked doesn't lose the question.
func TestAQuestionOutlastsATurnStartedWhileItIsChecked(t *testing.T) {
	setup(t)
	installFake(t, "pane", []string{"claude.events"}, []string{"startup"}, map[string]any{"answers": map[string]any{"claude/question": nil}})
	c := chatServer(t)
	waitPlugin(t, c.srv, "pane", plugin.StateRunning)
	c.says("Which port?")
	c.prompt("<task-notification>\n<task-id>b1</task-id>")
	c.hook(claude.Event{Name: "PreToolUse", ToolName: "Read"})
	c.becomes("needs_you", "Which port?")
	c.told("needs you: Which port?")
	c.says("That passed.")
	c.told()
}

func TestAQuestionSettledWhileItIsCheckedIsNotFlagged(t *testing.T) {
	setup(t)
	installFake(t, "pane", []string{"claude.events"}, []string{"startup"}, map[string]any{"answers": map[string]any{"claude/question": nil}})
	c := chatServer(t)
	waitPlugin(t, c.srv, "pane", plugin.StateRunning)
	c.says("Which port?")
	c.becomes("working", "")
	c.srv.inChatSettled(c.id, "s1")
	c.becomes("done", "")
	c.told("has finished")
	time.Sleep(2 * questionWait)
	c.becomes("done", "")
}

// A session can say its own question is settled beside a flag it can't clear.
func TestASessionClearsItsQuestionBesideAMainAgentsFlag(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.says("Which port?")
	c.becomes("needs_you", "Which port?")
	c.srv.tabs.changeClaude(c.id, func(s *claude.Session) bool { s.SetFlags("", "read this"); return true })
	if said, err := c.srv.clearFlag(c.id, c.id); err != nil || said != flagLeft {
		t.Fatalf("%q %v", said, err)
	}
	if got := c.srv.tabs.Get(c.id).Record.Claude; got.InChat() != "" || got.Look == "" {
		t.Errorf("asks %q, flag %q", got.InChat(), got.Look)
	}
}

func TestAQuestionInChatIsNotIdle(t *testing.T) {
	r := store.TabRecord{Kind: "claude", Claude: &claude.Session{State: claude.Done, Asked: "Which port?"}}
	if !harnessBusy(r) {
		t.Error("the harness would be started again over it")
	}
	if got := sessionBusy(r); got != waitingOnUser {
		t.Errorf("closing its project says %q", got)
	}
}

// One not looked into yet when InOut stopped is asked rather than lost.
func TestAQuestionBeingCheckedOutlastsARestart(t *testing.T) {
	setup(t)
	at := time.Now().Round(0)
	if err := store.Save(paths.Tabs(), []store.TabRecord{{ID: "a", Claude: &claude.Session{State: claude.Done, Pending: "Which port?", PendingAt: at, PendingKey: "k"}}}); err != nil {
		t.Fatal(err)
	}
	got, err := loadRecords()
	if err != nil || len(got) != 1 || got[0].Claude.InChat() != "Which port?" || !got[0].Claude.AskedAt.Equal(at) || got[0].Claude.Pending != "" {
		t.Fatalf("%+v %v", got, err)
	}
}

// A plugin's call left out while a question had just been told is told once
// that is answered.
func TestAPluginsCallLeftOutForAQuestionInChatIsTold(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.says("Which port?")
	c.told("needs you: Which port?")
	c.srv.plugMu.Lock()
	c.srv.setAttention(c.id, "decisions", "blocked on a decision", "")
	c.srv.plugMu.Unlock()
	c.srv.waitsNews(c.id, "decisions", "blocked on a decision")
	c.told()
	c.prompt("8080")
	c.told("blocked on a decision")
}

// A Claude in a plugin's space clears its own question, not its tab's.
func TestAQuestionInAFloatIsClearedThere(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.says("Which port?")
	c.becomes("needs_you", "Which port?")
	f := shellOf(t, c.srv.tabs, c.id)
	c.srv.tabs.update(f, func(r *store.TabRecord) bool {
		r.Space, r.Claude = "pane/pane.main", &claude.Session{ID: "s2", State: claude.Done, Asked: "Which host?"}
		return true
	})
	if said, err := c.srv.clearFlag(f, f); err != nil || said != flagCleared {
		t.Fatalf("%q %v", said, err)
	}
	if got := c.srv.tabs.Get(f).Record.Claude.InChat(); got != "" {
		t.Errorf("the float still asks %q", got)
	}
	c.becomes("needs_you", "Which port?")
}

// What InOut types there by itself, such as that a wait has ended or a post has
// come, answers nothing. What another session types is as good as a message.
func TestAQuestionInChatOutlastsWhatInOutTypes(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.says("Which port?")
	c.becomes("needs_you", "Which port?")
	c.told("needs you: Which port?")
	for _, text := range []string{"InOut: a wait you set\nhas ended.", claude.ClosingAsk, carryOnText} {
		c.srv.tabs.typedByInOut(c.id, text)
		c.prompt(text)
		c.says("Read it.")
		c.becomes("needs_you", "Which port?")
		c.told()
	}
	c.srv.tabs.typedByInOut(c.id, "a post has come")
	c.prompt("8080\na post has come") // sent with what they had typed
	c.becomes("working", "")

	c.says("Which host?")
	c.becomes("needs_you", "Which host?")
	c.srv.tabs.typedFor(c.id, "The test one, they say.")
	c.prompt("The test one, they say.")
	c.becomes("working", "")
}

// A post that was waiting for the turn to end can be typed before it's known
// whether the question is a plugin's.
func TestAQuestionIsShownThoughInOutTypesWhileItIsChecked(t *testing.T) {
	setup(t)
	installFake(t, "pane", []string{"claude.events"}, []string{"startup"}, map[string]any{"answers": map[string]any{"claude/question": nil}})
	c := chatServer(t)
	waitPlugin(t, c.srv, "pane", plugin.StateRunning)
	c.says("Which port?")
	c.srv.tabs.typedByInOut(c.id, "a post has come")
	c.prompt("a post has come")
	c.becomes("needs_you", "Which port?")
	c.told("needs you: Which port?")
}

// Work it does by itself with a question up is still work to finish up.
func TestARowSaysItWorksWithAQuestionUp(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.says("Which port?")
	c.becomes("needs_you", "Which port?")
	if r := c.row(); r.InTurn || r.AskedAt == 0 {
		t.Errorf("at its prompt: in a turn %v, asked at %d", r.InTurn, r.AskedAt)
	}
	at := c.row().AskedAt
	c.prompt("<task-notification>")
	if r := c.row(); r.State != "needs_you" || !r.InTurn {
		t.Errorf("working by itself it says %s, in a turn %v", r.State, r.InTurn)
	}
	c.hook(claude.Event{Name: "Notification", Message: "Allow it?"})
	if r := c.row(); r.InChat || r.AskedAt != at {
		t.Errorf("with a dialog up: in chat %v, asked at %d, want %d", r.InChat, r.AskedAt, at)
	}
}

// Nothing is closed over a question InOut hasn't finished looking into.
func TestATabIsNotClosedWhileItsQuestionIsChecked(t *testing.T) {
	setup(t)
	installFakeWith(t, "pane", []string{"claude.hooks"}, []string{"startup"}, map[string]any{}, stopHook)
	c := chatServer(t)
	c.says("Which port?")
	r := c.srv.tabs.Get(c.id).Record
	if r.Claude.Pending == "" {
		t.Fatal("it isn't being checked")
	}
	if c.srv.closeHeld(c.id, false) == nil {
		t.Error("a main agent could close it")
	}
	if got := sessionBusy(r); got != " is working" {
		t.Errorf("closing its project says %q", got)
	}
	if holds, _ := c.srv.leftInTab(c.srv.tabs.Get(c.id)); !slices.Contains(holds, "it's working") {
		t.Errorf("it's left open for %q", holds)
	}
}

// One found as InOut stopped is told once it's back, and only then.
func TestAQuestionNobodyWasToldOfIsToldAfterARestart(t *testing.T) {
	setup(t)
	c := chatServer(t)
	c.srv.tabs.changeClaude(c.id, func(s *claude.Session) bool {
		s.State, s.Asked, s.AskedAt = claude.Done, "Which port?", time.Now()
		return true
	})
	c.srv.untoldQuestions()
	c.told("needs you: Which port?")
	c.srv.untoldQuestions()
	c.told()
}

// knownAsInOuts checks that the server would know a prompt starting with text,
// which it has just typed in tab id, as its own.
func knownAsInOuts(t *testing.T, ts *Tabs, id, text string) {
	t.Helper()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if !slices.ContainsFunc(ts.tabs[id].byInOut, func(s string) bool { return strings.HasPrefix(s, oneSpace(text)) }) {
		t.Errorf("a prompt of %q would be taken for an answer", text)
	}
}

// A built-in's Stop hook is waited for as any plugin's is.
func TestABuiltInsStopHookIsWaitedFor(t *testing.T) {
	setup(t)
	plugin.RegisterBuiltin(plugin.Builtin{ID: "pane", Manifest: []byte(`schema = 1
id = "pane"
name = "Pane"
version = "0.1.0"
api = 1
permissions = ["claude.hooks"]
[[claudeHooks]]
event = "Stop"
command = ["hook"]
timeout = 1
`)})
	t.Cleanup(func() { plugin.ForgetBuiltin("pane") })
	c := chatServer(t)
	if got, want := c.srv.stopHooksFor(), time.Second+stopHooksWait; got != want {
		t.Errorf("waits %v for it, want %v", got, want)
	}
}
