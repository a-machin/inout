package decisions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

func TestQuestionsInChat(t *testing.T) {
	yes := []string{
		"1. Use Redis?\n2. Keep the cache?",
		"I looked at it. Should I push this?",
		"Which would you prefer? I will wait for you.",
		"Done with the plan. Do you want the short or the long version? Either is fine.",
		"Want me to drop the migration?",
	}
	for _, s := range yes {
		if !isQuestionsInChat(s) {
			t.Errorf("isQuestionsInChat(%q) = false", s)
		}
	}
	no := []string{
		"I pushed it. The tests pass.",
		"Why did this fail? Because the key was wrong.",
		"Done. Want me to carry on?",
		"Shall I continue?",
		"Should I go ahead with the rest?",
		"",
	}
	for _, s := range no {
		if isQuestionsInChat(s) {
			t.Errorf("isQuestionsInChat(%q) = true", s)
		}
	}
}

func TestWhyQuestionsInChat(t *testing.T) {
	for text, want := range map[string]string{
		"Questions:\n1. Redis?\n2. Postgres?":  "list",
		"I looked at it. Should I push this?":  "last",
		"Which would you prefer? I will wait.": "mid",
		"Done. Want me to carry on?":           "",
	} {
		if got := whyQuestionsInChat(text); got != want {
			t.Errorf("whyQuestionsInChat(%q) = %q, want %q", text, got, want)
		}
	}
}

// hookEnv is the environment a hook command gets.
func hookEnv(data string) func(string) string {
	return func(k string) string {
		switch k {
		case "INOUT_PLUGIN_DATA":
			return data
		case "INOUT_TAB_ID":
			return "7"
		}
		return ""
	}
}

// fire runs the hook once with event on its stdin and returns what it printed.
func fire(t *testing.T, home, data string, event map[string]any) string {
	t.Helper()
	b, _ := json.Marshal(event)
	var out strings.Builder
	hook(strings.NewReader(string(b)), &out, hookEnv(data), home)
	return out.String()
}

// transcript writes a transcript with these (role, id, text) messages.
func transcript(t *testing.T, msgs ...[3]string) string {
	t.Helper()
	var lines []string
	for _, m := range msgs {
		var line map[string]any
		if m[0] == "user" {
			line = map[string]any{"type": "user", "message": map[string]any{"content": m[2]}}
		} else {
			line = map[string]any{"type": "assistant", "message": map[string]any{"id": m[1], "content": []any{map[string]any{"type": "text", "text": m[2]}}}}
		}
		b, _ := json.Marshal(line)
		lines = append(lines, string(b))
	}
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const nudgeOut = `{"decision":"block","reason":"Reminder from the decisions pane: your last turn ended with questions written in chat. Put them in the decisions pane instead with decisions_add, and say in one line what you added."}` + "\n"

func stopEvent(path string, extra ...any) map[string]any {
	e := map[string]any{"hook_event_name": "Stop", "session_id": "s1", "cwd": "/work/pantry", "transcript_path": path}
	for i := 0; i+1 < len(extra); i += 2 {
		e[extra[i].(string)] = extra[i+1]
	}
	return e
}

func TestStopNudgesOncePerMessage(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	path := transcript(t, [3]string{"user", "", "plan it"}, [3]string{"assistant", "m1", "1. Redis?\n2. Postgres?"})
	if got := fire(t, home, data, stopEvent(path)); got != nudgeOut {
		t.Fatalf("first Stop printed %q", got)
	}
	if got := fire(t, home, data, stopEvent(path)); got != "" {
		t.Errorf("second Stop for the same message printed %q", got)
	}
	// nudged.json keeps the message per session.
	b, err := os.ReadFile(filepath.Join(data, "nudged.json"))
	if err != nil {
		t.Fatal(err)
	}
	var kept map[string]string
	if json.Unmarshal(b, &kept) != nil || kept["s1"] != "m1" {
		t.Errorf("nudged.json = %s", b)
	}
	// A later message that asks again is nudged again.
	path = transcript(t, [3]string{"user", "", "plan it"}, [3]string{"assistant", "m2", "Should I push this?"})
	if got := fire(t, home, data, stopEvent(path)); got != nudgeOut {
		t.Errorf("next message printed %q", got)
	}
	if m, _ := filepath.Glob(filepath.Join(data, "nudged.json.*")); len(m) != 1 || !strings.HasSuffix(m[0], ".lock") {
		t.Errorf("temporary files left: %v", m)
	}
}

// Claude Code runs Stop before it has written the reply to the transcript, whose
// last one is then the turn before's. The event carries the reply itself.
func TestStopJudgesTheTurnThatEnded(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	msgs := [][3]string{}
	turn := func(n, reply string) string {
		t.Helper()
		msgs = append(msgs, [3]string{"user", "", "go on"})
		out := fire(t, home, data, stopEvent(transcript(t, msgs...), "last_assistant_message", reply, "prompt_id", "p"+n))
		msgs = append(msgs, [3]string{"assistant", "m" + n, reply})
		return out
	}
	for i, c := range []struct{ reply, want string }{
		{"The egg timer is green.", ""},
		{"Shall I paint the egg timer red?", nudgeOut},
		{"The egg timer is round.", ""},
		{"Shall I paint the egg timer red?", nudgeOut}, // asked again in a later turn
	} {
		if got := turn(strconv.Itoa(i), c.reply); got != c.want {
			t.Errorf("turn %d, %q: printed %q", i, c.reply, got)
		}
	}
}

// The same Stop can come twice, with the reply written to the transcript in
// between.
func TestStopNudgesOnceForTheReplyItIsGiven(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	reply := "Shall I paint the egg timer red?"
	before := transcript(t, [3]string{"user", "", "go"})
	after := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", reply})
	if got := fire(t, home, data, stopEvent(before, "last_assistant_message", reply, "prompt_id", "p1")); got != nudgeOut {
		t.Fatalf("first Stop printed %q", got)
	}
	if got := fire(t, home, data, stopEvent(after, "last_assistant_message", reply, "prompt_id", "p1")); got != "" {
		t.Errorf("second Stop printed %q", got)
	}
}

// A turn that ended with no text has asked nothing, whatever the one before did.
// Claude Code then names the turn and leaves the reply out.
func TestStopStaysQuietForATurnWithNoText(t *testing.T) {
	path := transcript(t, [3]string{"assistant", "m1", "Shall I paint the egg timer red?"}, [3]string{"user", "", "go"})
	for name, e := range map[string]map[string]any{
		"left out": stopEvent(path, "prompt_id", "p2"),
		"empty":    stopEvent(path, "last_assistant_message", "", "prompt_id", "p2"),
	} {
		if got := fire(t, t.TempDir(), t.TempDir(), e); got != "" {
			t.Errorf("%s: printed %q", name, got)
		}
	}
}

// The transcript that has nothing to read yet doesn't stop the reply given
// from being judged.
func TestStopJudgesTheReplyWithNoTranscriptYet(t *testing.T) {
	if got := fire(t, t.TempDir(), t.TempDir(), stopEvent("/no/such/file.jsonl", "last_assistant_message", "Shall I paint the egg timer red?", "prompt_id", "p1")); got != nudgeOut {
		t.Errorf("printed %q", got)
	}
}

// The reply it is given still counts as a discussion when the user typed "On decision".
func TestStopLeavesAGivenDiscussionReplyAlone(t *testing.T) {
	path := transcript(t, [3]string{"user", "", "On decision 3 · Where it lives: why not the root?"})
	if got := fire(t, t.TempDir(), t.TempDir(), stopEvent(path, "last_assistant_message", "Because of packages. Does that change your answer?", "prompt_id", "p1")); got != "" {
		t.Errorf("printed %q", got)
	}
}

func TestStopStaysQuiet(t *testing.T) {
	cases := map[string][]any{
		"a statement":        {"Done. Tests pass."},
		"an offer":           {"Done. Want me to carry on?"},
		"a discussion reply": {"Because of packages. Does that change your answer?", "On decision 3 · Where it lives: why not the root?"},
		"stop_hook_active":   {"Should I push this?", "", "stop_hook_active", true},
	}
	for name, c := range cases {
		prompt := "go"
		if len(c) > 1 && c[1].(string) != "" {
			prompt = c[1].(string)
		}
		path := transcript(t, [3]string{"user", "", prompt}, [3]string{"assistant", "m1", c[0].(string)})
		event := stopEvent(path)
		if len(c) > 3 {
			event[c[2].(string)] = c[3]
		}
		if got := fire(t, t.TempDir(), t.TempDir(), event); got != "" {
			t.Errorf("%s: printed %q", name, got)
		}
	}
}

func TestStopWithNothingToReadPrintsNothing(t *testing.T) {
	for name, e := range map[string]map[string]any{
		"no transcript":      stopEvent(""),
		"missing transcript": stopEvent("/no/such/file.jsonl"),
	} {
		if got := fire(t, t.TempDir(), t.TempDir(), e); got != "" {
			t.Errorf("%s: printed %q", name, got)
		}
	}
	// Without a data folder a message can't be remembered, so it isn't nudged.
	path := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", "Should I push this?"})
	if got := fire(t, t.TempDir(), "", stopEvent(path)); got != "" {
		t.Errorf("no data folder: printed %q", got)
	}
}

var askQuestions = []any{
	map[string]any{"question": "Where should shared recipe links live?", "header": "Links", "multiSelect": false,
		"options": []any{
			map[string]any{"label": "Database", "description": "a table of tokens"},
			map[string]any{"label": "Signed URL", "description": "nothing stored"},
		}},
	map[string]any{"question": "What should the link page be called?", "header": "Naming", "kind": "text", "options": []any{}, "multiSelect": false},
	map[string]any{"question": "Which of these should links expire with?", "header": "Expiry", "multiSelect": true,
		"options": []any{map[string]any{"label": "Time"}, map[string]any{"label": "First view"}, map[string]any{"label": "Never"}}},
}

func askEvent(qs []any) map[string]any {
	return map[string]any{"hook_event_name": "PreToolUse", "tool_name": "AskUserQuestion", "session_id": "s1", "cwd": "/work/pantry",
		"tool_input": map[string]any{"questions": qs}}
}

func storeFor(t *testing.T, home string) *store.Store {
	t.Helper()
	dir, err := store.Dir(home, "/work/pantry")
	if err != nil {
		t.Fatal(err)
	}
	return store.Open(dir)
}

// Claude's own question dialog skips what decisions_add checks, so it is
// turned down, nothing is stored, and Claude is sent to decisions_add.
func TestAskUserQuestionIsSentToDecisionsAdd(t *testing.T) {
	home := t.TempDir()
	got := fire(t, home, t.TempDir(), askEvent(askQuestions))
	for _, want := range []string{`"permissionDecision":"deny"`, "Nothing was asked", "decisions_add", "what you checked", "main session"} {
		if !strings.Contains(got, want) {
			t.Errorf("printed %q, want %q in it", got, want)
		}
	}
	if ds, _, err := storeFor(t, home).ForSession("s1"); err != nil || len(ds) != 0 {
		t.Errorf("stored %d, err %v, want nothing", len(ds), err)
	}
}

// With nothing to ask, or no session to add a decision for, the dialog is
// left alone.
func TestAskUserQuestionIsLeftAloneWhenDecisionsAddCannotTakeIt(t *testing.T) {
	if got := fire(t, t.TempDir(), t.TempDir(), askEvent(nil)); got != "" {
		t.Errorf("no questions printed %q", got)
	}
	ev := askEvent(askQuestions[:1])
	ev["session_id"] = ""
	if got := fire(t, t.TempDir(), t.TempDir(), ev); got != "" {
		t.Errorf("no session printed %q", got)
	}
}

func TestSessionStartListsTheSessionsDecisions(t *testing.T) {
	home := t.TempDir()
	event := map[string]any{"hook_event_name": "SessionStart", "session_id": "s1", "cwd": "/work/pantry", "source": "startup"}
	if got := fire(t, home, t.TempDir(), event); got != "" {
		t.Errorf("no decisions printed %q", got)
	}
	st := storeFor(t, home)
	for _, session := range []string{"s1", "other"} {
		if err := st.Add(&store.Decision{Kind: "question", Title: "Which port for " + session + "?", Scenario: "y", Options: []store.Option{}, Sources: []store.Source{}, DependsOn: []string{}, Session: session, Group: "Ports"}); err != nil {
			t.Fatal(err)
		}
	}
	got := fire(t, home, t.TempDir(), event)
	var out struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatalf("printed %q: %v", got, err)
	}
	ctx := out.HookSpecificOutput.AdditionalContext
	const lead = "Decisions pane, as at the start of this conversation (call decisions_list for the current list):\n"
	if out.HookSpecificOutput.HookEventName != "SessionStart" || !strings.HasPrefix(ctx, lead) {
		t.Fatalf("printed %q", got)
	}
	if !strings.Contains(ctx, "Which port for s1?") || strings.Contains(ctx, "other") {
		t.Errorf("list = %q", ctx)
	}
}

// The step it gives is the session's. Decisions from before they kept their project
// don't say which that is, so it gives none.
func TestSessionStartGivesTheStepOnlyWhenItKnowsIt(t *testing.T) {
	event := map[string]any{"hook_event_name": "SessionStart", "session_id": "s1", "cwd": "/work/pantry", "source": "resume"}
	for project, want := range map[string]string{"p1": "This project is on step 1", "": ""} {
		home, data := t.TempDir(), t.TempDir()
		if err := threshold.NewSteps(data).SetProject("p1", 1); err != nil {
			t.Fatal(err)
		}
		if err := storeFor(t, home).Add(&store.Decision{Kind: "question", Title: "Which port?", Scenario: "y", Session: "s1", Project: "/work/pantry", ProjectID: project}); err != nil {
			t.Fatal(err)
		}
		got := fire(t, home, data, event)
		if !strings.Contains(got, "Which port?") || want != "" && !strings.Contains(got, want) || want == "" && strings.Contains(got, "on step") {
			t.Errorf("project %q printed %q", project, got)
		}
	}
}

func TestHookWithoutAHomeFolderPrintsNothing(t *testing.T) {
	var out strings.Builder
	b, _ := json.Marshal(askEvent(askQuestions[:1]))
	hook(strings.NewReader(string(b)), &out, hookEnv(t.TempDir()), "")
	if out.String() != "" {
		t.Errorf("printed %q", out.String())
	}
}

func TestHookNeverPrintsOnBadInput(t *testing.T) {
	for name, in := range map[string]string{
		"empty":       "",
		"not json":    "hello",
		"other event": `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/x"}`,
		"no cwd":      `{"hook_event_name":"SessionStart","session_id":"s1"}`,
		"other tool":  `{"hook_event_name":"PreToolUse","tool_name":"Bash","session_id":"s1","cwd":"/x"}`,
	} {
		var out strings.Builder
		hook(strings.NewReader(in), &out, hookEnv(t.TempDir()), t.TempDir())
		if out.String() != "" {
			t.Errorf("%s: printed %q", name, out.String())
		}
	}
}

func TestStopTreatsAnUnreadableNudgedFileAsEmpty(t *testing.T) {
	for name, content := range map[string]string{"null": "null", "garbage": "{not json", "wrong shape": `["a"]`} {
		data := t.TempDir()
		if err := os.WriteFile(filepath.Join(data, "nudged.json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		path := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", "Should I push this?"})
		if got := fire(t, t.TempDir(), data, stopEvent(path)); got != nudgeOut {
			t.Errorf("%s: printed %q", name, got)
		}
	}
}

func TestStopSessionsRunningAtOnceAllRecordTheirNudge(t *testing.T) {
	data := t.TempDir()
	const n = 12
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			path := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", "Should I push this?"})
			fire(t, t.TempDir(), data, stopEvent(path, "session_id", fmt.Sprintf("s%d", i)))
		}()
	}
	wg.Wait()
	b, err := os.ReadFile(filepath.Join(data, "nudged.json"))
	if err != nil {
		t.Fatal(err)
	}
	var kept map[string]string
	if json.Unmarshal(b, &kept) != nil || len(kept) != n {
		t.Errorf("nudged.json has %d sessions, want %d: %s", len(kept), n, b)
	}
}

// A turn that was handed a question from the pane, at its start or while Claude
// worked, is the discussion the pane asked for, so what it ends with isn't
// nudged. The turn after it is, however the question was left.
func TestStopLeavesAReplyToAPaneQuestionAlone(t *testing.T) {
	const reply = "Option 2 needs a migration on the live table. Want me to switch the recommendation to it?"
	asked := deliver.Pointer(nil, []string{"d1"}, nil)
	queued, _ := json.Marshal(map[string]any{"type": "attachment", "attachment": map[string]any{"type": "queued_command", "prompt": asked}})
	home := t.TempDir()
	st := storeFor(t, home)
	d := &store.Decision{Kind: "question", Title: "Where it lives", Session: "s1", State: "live"}
	if err := st.Add(d); err != nil {
		t.Fatal(err)
	}
	d.Thread = []store.ThreadEntry{{Who: "person", Text: "why not option 2?", At: "2026-12-04T01:00:00.000Z"}} // never replied to
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		says, prompt, during, next string
		alone                      bool
	}{
		{"as the prompt", asked, "", "", true},
		{"while it worked", "go", string(queued), "", true},
		{"with an answer to another", deliver.Pointer([]string{"d2"}, []string{"d1"}, nil), "", "", true},
		{"a turn later", asked, "", "now fix the build", false},
		{"a turn after it was queued", "go", string(queued), "now fix the build", false},
		{"never handed over", "go", "", "", false},
		{"an answer only", deliver.Pointer([]string{"d1"}, nil, nil), "", "", false},
	} {
		msgs := [][3]string{{"user", "", x.prompt}, {"assistant", "m0", "Let me look."}}
		if x.next != "" {
			msgs = append(msgs, [3]string{"user", "", x.next})
		}
		path := transcript(t, append(msgs, [3]string{"assistant", "m1", reply})...)
		if x.during != "" {
			b, _ := os.ReadFile(path)
			lines := strings.SplitAfterN(string(b), "\n", 3)
			os.WriteFile(path, []byte(lines[0]+lines[1]+x.during+"\n"+lines[2]), 0o644)
		}
		want := nudgeOut
		if x.alone {
			want = ""
		}
		if got := fire(t, home, t.TempDir(), stopEvent(path)); got != want {
			t.Errorf("%s: printed %q", x.says, got)
		}
		// Given in the event, it can be only the reply's last part.
		_, last, _ := strings.Cut(reply, "table. ")
		if got := fire(t, home, t.TempDir(), stopEvent(path, "last_assistant_message", last+"\n", "prompt_id", "p1")); got != want {
			t.Errorf("%s, given in the event: printed %q", x.says, got)
		}
	}
}

// On low nothing sends Claude back for a turn, and a session starts with a
// line and not the whole list.
func TestTheHooksOnLowTokenUse(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	keepTokenUse(data, tokenUse{"low"})
	path := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", "Should I push this?"})
	if got := fire(t, home, data, stopEvent(path)); got != "" {
		t.Errorf("Stop printed %q", got)
	}
	event := map[string]any{"hook_event_name": "SessionStart", "session_id": "s1", "cwd": "/work/pantry", "source": "startup"}
	st := storeFor(t, home)
	for i, state := range []string{"open", "ready", "sent"} {
		d := &store.Decision{Kind: "question", Title: fmt.Sprintf("Which port %d?", i), Scenario: "y", Options: []store.Option{}, Sources: []store.Source{}, DependsOn: []string{}, Session: "s1", State: state}
		if err := st.Add(d); err != nil {
			t.Fatal(err)
		}
	}
	got := fire(t, home, data, event)
	if !strings.Contains(got, "2 of this conversation's decisions aren't finished with. Call decisions_list") || strings.Contains(got, "Which port") {
		t.Errorf("SessionStart printed %q", got)
	}
	keepTokenUse(data, tokenUse{"high"})
	if got := fire(t, home, data, event); !strings.Contains(got, "Which port 0") {
		t.Errorf("back on high it printed %q", got)
	}
}

// A question inside code isn't one, and code after a question doesn't hide it,
// as InOut has it.
func TestQuestionsInCodeAreNotAsked(t *testing.T) {
	for text, want := range map[string]string{
		"I've written the prompt:\n\n```\nShould I water the beans?\n```":                         "",
		"The form has these:\n\n```\n- Which bed is it?\n- When was it sown?\n```\n\nIt's built.": "",
		"It prints `Should I water the beans?` when it's dry.":                                    "",
		"The last line is `Is it dry?`":                                                           "",
		"Shall I run this?\n\n```\nmake beans\n```":                                               "last",
		"Shall I run `make beans`?":                                                               "last",
		"Shall I go ahead and delete `users`, `orders`?":                                          "last",
		"Should I proceed with dropping `users` now?":                                             "last",
		"Shall I carry on with `users`?":                                                          "",
		"Should I run `make beans`? It takes a minute.":                                           "mid",
	} {
		if got := whyQuestionsInChat(text); got != want {
			t.Errorf("whyQuestionsInChat(%q) = %q, want %q", text, got, want)
		}
	}
}

// A curly quote closing after the question mark is stripped as a straight one
// is, as in InOut.
func TestQuestionsClosedWithCurlyQuotes(t *testing.T) {
	for text, want := range map[string]string{
		"The form only needs to ask “Which port?”":             "last",
		"The form only needs to ask ‘Which port?’":             "last",
		"**The form only needs to ask “Which port?”**":         "last",
		"- “Which port?”\n- ‘Which host?’\n\nI've built both.": "list",
		"It asks “Which port?” and it's built.":                "",
		"Shall I carry on?”":                                   "",
	} {
		if got := whyQuestionsInChat(text); got != want {
			t.Errorf("whyQuestionsInChat(%q) = %q, want %q", text, got, want)
		}
	}
}

// The rule as InOut and the plugin agreed it after trying it on real replies:
// a list Claude only tells of, an offer to carry on and an open floor aren't
// questions for the person.
func TestQuestionsThatAreNotForThePerson(t *testing.T) {
	const list = "Each piece of work now has to answer:\n\n1. Does it cost anything?\n2. Can it be undone?\n\n"
	for text, want := range map[string]string{
		list:                               "list",
		list + "Tell me which you'd drop.": "list",
		list + "I've put both in the template. The old ones are as they were.":             "",
		list + "I've put both in the template. Should I change the old ones too?":          "last",
		"1. Does it cost anything?\n\nIt does. It's in the notes.\n\n2. Can it be undone?": "list",

		"Would you like to go on to step 2?":              "",
		"Would you like me to go into more detail?":       "",
		"Would you like to carry on? The notes are done.": "",
		"Would you like to drop step 2?":                  "last",

		"I've read the notes and nothing is open. What do you want to work on?": "",
		"Nothing is open. What would you like to look at first, Robin?":         "",
		"All done. What do you need next?":                                      "",
		"I can retry or roll back. What would you like to do?":                  "last",
		"What do you want to start with, the parser or the tests?":              "last",
	} {
		if got := whyQuestionsInChat(text); got != want {
			t.Errorf("whyQuestionsInChat(%q) = %q, want %q", text, got, want)
		}
	}
}

// Asking to do something isn't an offer to carry on, and "Want me to" and "Can
// I" ask wherever they are (InOut's table).
func TestQuestionsThatAskToDoSomething(t *testing.T) {
	for text, want := range map[string]bool{
		"The copy is made. Shall I go ahead and delete users?":     true,
		"It's built. Would you like me to go ahead and deploy it?": true,
		"Should I go ahead and push it? It's all tested.":          true,
		"Want me to run it now? The rest is done.":                 true,
		"Can I commit that fix? Nothing would be pushed.":          true,
		"It's built. Shall I go ahead with it?":                    false,
		"Halfway. Shall I carry on and finish it?":                 false,
		"Want me to carry on? The rest is done.":                   false,
	} {
		if got := isQuestionsInChat(text); got != want {
			t.Errorf("isQuestionsInChat(%q) = %v", text, got)
		}
	}
}
