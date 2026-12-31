package decisions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/check"
	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
	"github.com/AaronMachin/inout/internal/spend"
)

// answers is every line serve wrote that answers a request, by its id.
func answers(t *testing.T, out *lockedBuffer) map[string]message {
	t.Helper()
	got := map[string]message{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var m message
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
		if m.Method == "" {
			got[string(m.ID)] = m
		}
	}
	return got
}

// writeRecord gives session a record in the store cwd's decisions go to
// under home, as decisions_add refuses a session with none.
func writeRecord(t *testing.T, home, cwd, session string) {
	t.Helper()
	dir, err := store.Dir(home, cwd)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteSession(dir, &store.SessionRecord{Version: 1, Session: session, Title: "Test session"}); err != nil {
		t.Fatal(err)
	}
}

type toolResult struct {
	Content []struct{ Type, Text string }
	IsError bool
}

func TestServeAnswersAToolCall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	writeRecord(t, home, cwd, "s1")
	was := checkRunner
	checkRunner = func() check.Runner { return fakeCheck{clarity: "OK"} }
	defer func() { checkRunner = was }()
	args, _ := json.Marshal(map[string]any{
		"kind": "go-ahead", "impact": "changes-outcome", "title": "Push the branch",
		"scenario": "s",
		"options":  []map[string]any{{"label": "Go ahead", "changes": "Claude pushes it"}, {"label": "Hold off", "changes": "Claude leaves it"}},
		"checked":  "Read the code and ran it to see what it does.", "ifNothing": "The person keeps hitting the same problem every day.",
		"recommendation": map[string]any{"option": 1, "reason": "clearer"},
	})
	params, _ := json.Marshal(map[string]any{"tool": "decisions_add", "args": json.RawMessage(args), "tab": "t1", "session": "s1", "project": "pantry", "cwd": cwd})
	pr, pw := io.Pipe()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":`+string(params)+"}\n")
	waitFor(t, "the tool's answer", func() bool { _, ok := answers(t, out)["1"]; return ok })
	var res toolResult
	if err := json.Unmarshal(answers(t, out)["1"].Result, &res); err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) != 1 || res.Content[0].Type != "text" || res.Content[0].Text != "Added d1 to the pane. 1 open." {
		t.Errorf("answer %+v", res)
	}
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "decisions", "*", "d1.json"))
	if len(files) != 1 {
		t.Errorf("stored %v, want one d1.json", files)
	}
	io.WriteString(pw, `{"jsonrpc":"2.0","id":2,"method":"shutdown"}`+"\n")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
	pw.Close()
}

func TestServeKeepsReadingWhileAToolRuns(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	release := make(chan struct{})
	was := callTool
	callTool = func(_ tools.Env, r tools.Request) (string, bool, *tools.Wait) {
		<-release
		return "done " + r.Tool, false, nil
	}
	defer func() { callTool = was }()
	pr, pw := io.Pipe()
	defer pw.Close()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":{"tool":"decisions_list","args":{}}}`+"\n")
	io.WriteString(pw, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"api":1}}`+"\n")
	waitFor(t, "initialize's answer", func() bool { _, ok := answers(t, out)["2"]; return ok })
	if _, ok := answers(t, out)["1"]; ok {
		t.Fatal("the tool answered before it was released")
	}
	close(release)
	waitFor(t, "the tool's answer", func() bool { _, ok := answers(t, out)["1"]; return ok })
	var res toolResult
	json.Unmarshal(answers(t, out)["1"].Result, &res)
	if res.Content[0].Text != "done decisions_list" {
		t.Errorf("answer %+v", res)
	}
	io.WriteString(pw, `{"jsonrpc":"2.0","id":3,"method":"shutdown"}`+"\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
}

func TestServeRefusesACallWithNoFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, err := newEnv(t.TempDir(), findHome()).Store("")
	if err == nil || err.Error() != "the call came with no folder" {
		t.Fatalf("Store(\"\") = %v, want the call came with no folder", err)
	}
}

// serveLines starts serve, writes each line, and waits for answers to ids.
func serveLines(t *testing.T, ids []string, lines ...string) map[string]message {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	pr, pw := io.Pipe()
	defer pw.Close()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	for _, l := range lines {
		io.WriteString(pw, l+"\n")
	}
	waitFor(t, "the answers", func() bool {
		got := answers(t, out)
		for _, id := range ids {
			if _, ok := got[id]; !ok {
				return false
			}
		}
		return true
	})
	io.WriteString(pw, `{"jsonrpc":"2.0","id":99,"method":"shutdown"}`+"\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
	return answers(t, out)
}

func TestServeAnswersACallItCannotRead(t *testing.T) {
	got := serveLines(t, []string{"1"}, `{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":"not an object"}`)
	m := got["1"]
	if m.Error == nil || m.Error.Code != codeBadParams || !strings.HasPrefix(m.Error.Message, "the tool call couldn't be read: ") {
		t.Errorf("answer %+v", m)
	}
}

func TestServeSurvivesAToolThatPanics(t *testing.T) {
	was := callTool
	callTool = func(tools.Env, tools.Request) (string, bool, *tools.Wait) { panic("boom") }
	defer func() { callTool = was }()
	got := serveLines(t, []string{"1", "2"},
		`{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":{"tool":"decisions_list","args":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"api":1}}`)
	var res toolResult
	json.Unmarshal(got["1"].Result, &res)
	if !res.IsError || len(res.Content) != 1 || res.Content[0].Text != "decisions_list failed: boom" {
		t.Errorf("answer %+v", got["1"])
	}
	if got["2"].Error != nil {
		t.Errorf("initialize after the panic: %+v", got["2"])
	}
}

// requests is every request serve sent to the host, in order.
func requests(t *testing.T, out *lockedBuffer) []message {
	t.Helper()
	var got []message
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m message
		if line == "" || json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		if m.Method != "" && len(m.ID) > 0 {
			got = append(got, m)
		}
	}
	return got
}

// request waits for serve's request for method and returns it.
func request(t *testing.T, out *lockedBuffer, method string) message {
	t.Helper()
	var found message
	waitFor(t, method, func() bool {
		for _, m := range requests(t, out) {
			if m.Method == method {
				found = m
				return true
			}
		}
		return false
	})
	return found
}

func TestServeDeliversThroughTheHost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	dir, err := store.Dir(home, cwd)
	if err != nil {
		t.Fatal(err)
	}
	st := store.Open(dir)
	one := 1
	held := &store.Decision{
		Kind: "choice", Session: "s1", Title: "Where the config file lives", Scenario: "s", State: "ready",
		Options: []store.Option{{ID: 1, Label: "Project root"}},
		Answer:  &store.Answer{Option: &one, AnsweredAt: "2026-12-04T09:00:00.000Z"},
		HeldFor: &store.HeldFor{Tab: "t1", Session: "s1", At: "2026-12-04T09:01:00.000Z"},
	}
	if err := st.Add(held); err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"api":1}}`+"\n")
	waitFor(t, "initialize's answer", func() bool { _, ok := answers(t, out)["1"]; return ok })
	var init struct{ Subscribe []string }
	json.Unmarshal(answers(t, out)["1"].Result, &init)
	for _, want := range []string{"claude/sessionStart", "claude/stop", "tab/closed"} {
		if !contains(init.Subscribe, want) {
			t.Errorf("subscribes to %v, not %s", init.Subscribe, want)
		}
	}

	// On start, the held answer is queued again for the tab that still has
	// its session.
	list := request(t, out, "tabs/list")
	io.WriteString(pw, `{"jsonrpc":"2.0","id":`+string(list.ID)+`,"result":[{"id":"t1","session":"s1"}]}`+"\n")
	dl := request(t, out, "claude/deliver")
	var params struct{ Tab, ID, Text, Session string }
	json.Unmarshal(dl.Params, &params)
	if params.Tab != "t1" || params.Session != "s1" || params.Text != deliver.Pointer([]string{`d1 ("Where the config file lives")`}, nil, nil) {
		t.Errorf("claude/deliver %s", dl.Params)
	}
	io.WriteString(pw, `{"jsonrpc":"2.0","id":`+string(dl.ID)+`,"result":{"queued":true}}`+"\n")

	// InOut hands it over, then Claude reads it: it is sent.
	io.WriteString(pw, `{"jsonrpc":"2.0","method":"claude/delivered","params":{"tab":"t1","session":"s1","ids":["`+params.ID+`"],"event":"userPromptSubmit"}}`+"\n")
	waitFor(t, "toldAt", func() bool { d, _ := st.Read("d1"); return d != nil && d.ToldAt != "" })
	call, _ := json.Marshal(map[string]any{"tool": "decisions_get", "args": map[string]any{"id": "d1"}, "tab": "t1", "session": "s1", "cwd": cwd})
	io.WriteString(pw, `{"jsonrpc":"2.0","id":2,"method":"mcp/call","params":`+string(call)+"}\n")
	waitFor(t, "decisions_get's answer", func() bool { _, ok := answers(t, out)["2"]; return ok })
	if d, _ := st.Read("d1"); d.State != "sent" || d.SentAt == "" || d.HeldFor != nil {
		t.Errorf("after reading: state %q sentAt %q heldFor %+v", d.State, d.SentAt, d.HeldFor)
	}

	io.WriteString(pw, `{"jsonrpc":"2.0","id":3,"method":"shutdown"}`+"\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestHostTellsRefusalFromNoAnswer(t *testing.T) {
	out := &lockedBuffer{}
	p := newPeer(out)
	pr, pw := io.Pipe()
	go p.read(pr, func(message) {})
	refused := make(chan error, 1)
	go func() { refused <- host{p}.Call("claude/deliver", map[string]any{"tab": "t9"}, nil) }()
	m := request(t, out, "claude/deliver")
	io.WriteString(pw, `{"jsonrpc":"2.0","id":`+string(m.ID)+`,"error":{"code":-32002,"message":"no tab t9"}}`+"\n")
	if err := <-refused; err == nil || errors.Is(err, deliver.ErrNoAnswer) {
		t.Errorf("a refusal: %v", err)
	}
	// InOut goes before answering.
	gone := make(chan error, 1)
	go func() { gone <- host{p}.Call("claude/deliver", map[string]any{"tab": "t1"}, nil) }()
	waitFor(t, "the second request", func() bool { return len(requests(t, out)) == 2 })
	pw.Close()
	if err := <-gone; !errors.Is(err, deliver.ErrNoAnswer) {
		t.Errorf("no answer: %v", err)
	}
}

func TestServeShowsTheTopBarAndBadgesFromTheStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".claude", "decisions", "pantry")
	for i := 0; i < 2; i++ {
		if err := store.Open(dir).Add(&store.Decision{Kind: "question", Title: "q", Session: "s1", Tab: "tab1"}); err != nil {
			t.Fatal(err)
		}
	}
	pr, pw := io.Pipe()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`+"\n")
	// InOut: lists the one tab when asked, and answers everything else.
	stopInOut := make(chan struct{})
	defer close(stopInOut)
	go func() {
		answered := map[string]bool{}
		for {
			select {
			case <-stopInOut:
				return
			case <-time.After(time.Millisecond):
			}
			for _, m := range requests(t, out) {
				id := string(m.ID)
				if answered[id] {
					continue
				}
				answered[id] = true
				result := "null"
				if m.Method == "tabs/list" {
					result = `[{"id":"tab1","number":2,"name":"n","session":"s1"}]`
				}
				io.WriteString(pw, `{"jsonrpc":"2.0","id":`+id+`,"result":`+result+"}\n")
			}
		}
	}()
	sent := func(slot, text string) func() bool {
		return func() bool {
			for _, m := range requests(t, out) {
				p := string(m.Params)
				if m.Method == "tab/decorate" && strings.Contains(p, slot) && strings.Contains(p, text) {
					return true
				}
			}
			return false
		}
	}
	waitFor(t, "the badge", sent(`"tab.badge"`, "◆ 2"))
	waitFor(t, "the top bar", sent(`"topbar"`, "◆2"))
	io.WriteString(pw, `{"jsonrpc":"2.0","id":9,"method":"shutdown"}`+"\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
	pw.Close()
}

// fakeCheck answers the clarity check with clarity, once release closes
// when it is set, and the impact check with impact.
type fakeCheck struct {
	clarity, impact string
	release         chan struct{}
}

func (f fakeCheck) Run(ctx context.Context, p *spend.Permit, prompt string) (string, error) {
	if !strings.HasPrefix(prompt, check.ClarityHead) {
		return f.impact, nil
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return f.clarity, nil
}

// A decision under the step is answered at once as being checked, and the
// check's result reaches the tab's Claude through claude/deliver.
func TestServeChecksADecisionBeforeTakingIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	was := checkRunner
	checkRunner = func() check.Runner { return fakeCheck{clarity: "OK", impact: "easy-to-undo"} }
	defer func() { checkRunner = was }()
	cwd := t.TempDir()
	writeRecord(t, home, cwd, "s1")
	args, _ := json.Marshal(map[string]any{
		"kind": "go-ahead", "impact": "easy-to-undo", "title": "Rename the helper",
		"scenario": "s",
		"options":  []map[string]any{{"label": "Go ahead", "changes": "Claude pushes it"}, {"label": "Hold off", "changes": "Claude leaves it"}},
		"checked":  "Read the code and ran it to see what it does.", "ifNothing": "The person keeps hitting the same problem every day.",
		"recommendation": map[string]any{"option": 1, "reason": "clearer"},
	})
	params, _ := json.Marshal(map[string]any{"tool": "decisions_add", "args": json.RawMessage(args), "tab": "t1", "session": "s1", "project": "pantry", "cwd": cwd})
	pr, pw := io.Pipe()
	defer pw.Close()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":`+string(params)+"}\n")
	waitFor(t, "the tool's answer", func() bool { _, ok := answers(t, out)["1"]; return ok })
	var res toolResult
	json.Unmarshal(answers(t, out)["1"].Result, &res)
	if res.IsError || res.Content[0].Text != "Added d1. It's being checked before it's taken as your call; carry on with other work, and the result arrives with a hook." {
		t.Errorf("answer %+v", res)
	}
	m := request(t, out, "claude/deliver")
	var p map[string]any
	json.Unmarshal(m.Params, &p)
	if p["tab"] != "t1" || p["session"] != "s1" || p["text"] != "Checked d1: taken as your call under step 2: option 1, Go ahead. Carry on; the person can overrule it." {
		t.Errorf("claude/deliver %v", p)
	}
	io.WriteString(pw, `{"jsonrpc":"2.0","id":`+string(m.ID)+`,"result":{"queued":true}}`+"\n")
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "decisions", "*", "d1.json"))
	if len(files) != 1 {
		t.Fatalf("stored %v", files)
	}
	d, err := store.Open(filepath.Dir(files[0])).Read("d1")
	if err != nil || d.Checking || d.State != "sent" || d.DecidedBy != "claude" {
		t.Errorf("d1 %+v %v", d, err)
	}
	io.WriteString(pw, `{"jsonrpc":"2.0","id":2,"method":"shutdown"}`+"\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
}

// served is serve running on a pipe, for the clarity tests.
type served struct {
	t    *testing.T
	home string
	cwd  string
	pw   *io.PipeWriter
	out  *lockedBuffer
	done chan error
}

// serveWith starts serve with f as the check, and a session s1 in tab t1
// with a record.
func serveWith(t *testing.T, f fakeCheck) *served {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	was := checkRunner
	checkRunner = func() check.Runner { return f }
	t.Cleanup(func() { checkRunner = was })
	cwd := t.TempDir()
	writeRecord(t, home, cwd, "s1")
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.Close() })
	s := &served{t: t, home: home, cwd: cwd, pw: pw, out: &lockedBuffer{}, done: make(chan error, 1)}
	go func() { s.done <- run(pr, s.out, t.TempDir()) }()
	return s
}

// add sends decisions_add as call id.
func (s *served) add(id string) {
	args, _ := json.Marshal(map[string]any{
		"kind": "go-ahead", "impact": "changes-outcome", "title": "Push the branch",
		"scenario": "s",
		"options":  []map[string]any{{"label": "Go ahead", "changes": "Claude pushes it"}, {"label": "Hold off", "changes": "Claude leaves it"}},
		"checked":  "Read the code and ran it to see what it does.", "ifNothing": "The person keeps hitting the same problem every day.",
		"recommendation": map[string]any{"option": 1, "reason": "clearer"},
	})
	params, _ := json.Marshal(map[string]any{"tool": "decisions_add", "args": json.RawMessage(args), "tab": "t1", "session": "s1", "project": "pantry", "cwd": s.cwd})
	io.WriteString(s.pw, `{"jsonrpc":"2.0","id":`+id+`,"method":"mcp/call","params":`+string(params)+"}\n")
}

// answer waits for the answer to call id.
func (s *served) answer(id string) toolResult {
	s.t.Helper()
	waitFor(s.t, "the answer to "+id, func() bool { _, ok := answers(s.t, s.out)[id]; return ok })
	var res toolResult
	if err := json.Unmarshal(answers(s.t, s.out)[id].Result, &res); err != nil {
		s.t.Fatal(err)
	}
	if len(res.Content) != 1 {
		s.t.Fatalf("answer to %s: %+v", id, res)
	}
	return res
}

// d1 reads d1 from the store.
func (s *served) d1() *store.Decision {
	s.t.Helper()
	dir, err := store.Dir(s.home, s.cwd)
	if err != nil {
		s.t.Fatal(err)
	}
	d, err := store.Open(dir).Read("d1")
	if err != nil {
		s.t.Fatal(err)
	}
	return d
}

// shutdown asks serve to stop and returns how long it took.
func (s *served) shutdown() time.Duration {
	s.t.Helper()
	start := time.Now()
	io.WriteString(s.pw, `{"jsonrpc":"2.0","id":99,"method":"shutdown"}`+"\n")
	select {
	case err := <-s.done:
		if err != nil {
			s.t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		s.t.Fatal("serve didn't stop")
	}
	return time.Since(start)
}

const refusedScenario = "decisions_add refused by the clarity check: scenario: states a property. It's kept as withdrawn (d1) and the person won't see it. Rewrite the scenario as what someone sees or does, step by step, and add it again; the same text will be refused again."

// A refusal the check gives within the wait is the call's own answer.
func TestServeRefusesAnUnclearDecisionInTheCall(t *testing.T) {
	s := serveWith(t, fakeCheck{clarity: "REFUSE scenario: states a property"})
	s.add("1")
	res := s.answer("1")
	if !res.IsError || res.Content[0].Text != refusedScenario {
		t.Errorf("answer %+v", res)
	}
	s.shutdown()
}

// A check slower than the wait: the call answers "being checked", and the
// refusal reaches the tab's Claude as a note.
func TestServeRepliesBeingCheckedThenNotesALateRefusal(t *testing.T) {
	wasWait := clarityWait
	clarityWait = 50 * time.Millisecond
	defer func() { clarityWait = wasWait }()
	release := make(chan struct{})
	s := serveWith(t, fakeCheck{clarity: "REFUSE scenario: states a property", release: release})
	s.add("1")
	res := s.answer("1")
	if res.IsError || res.Content[0].Text != tools.ClarityWaitText("d1") {
		t.Errorf("answer %+v", res)
	}
	close(release)
	m := request(t, s.out, "claude/deliver")
	var p map[string]any
	json.Unmarshal(m.Params, &p)
	if p["tab"] != "t1" || p["session"] != "s1" || p["text"] != refusedScenario {
		t.Errorf("claude/deliver %v", p)
	}
	io.WriteString(s.pw, `{"jsonrpc":"2.0","id":`+string(m.ID)+`,"result":{"queued":true}}`+"\n")
	s.shutdown()
}

// Another tool call is answered while a clarity check is still running.
func TestServeKeepsAnsweringWhileAClarityCheckRuns(t *testing.T) {
	release := make(chan struct{})
	s := serveWith(t, fakeCheck{clarity: "OK", release: release})
	s.add("1")
	waitFor(t, "d1 stored", func() bool {
		dir, _ := store.Dir(s.home, s.cwd)
		d, err := store.Open(dir).Read("d1")
		return err == nil && d.State == store.StateClarityCheck
	})
	list, _ := json.Marshal(map[string]any{"tool": "decisions_list", "args": map[string]any{}, "tab": "t1", "session": "s1", "cwd": s.cwd})
	io.WriteString(s.pw, `{"jsonrpc":"2.0","id":2,"method":"mcp/call","params":`+string(list)+"}\n")
	if res := s.answer("2"); res.IsError {
		t.Errorf("decisions_list %+v", res)
	}
	if _, ok := answers(t, s.out)["1"]; ok {
		t.Fatal("decisions_add answered before its check was released")
	}
	close(release)
	if res := s.answer("1"); res.IsError || res.Content[0].Text != "Added d1 to the pane. 1 open." {
		t.Errorf("decisions_add %+v", res)
	}
	s.shutdown()
}

// Shutdown while a check runs: the call still gets a reply, serve stops
// within 2 seconds, and the decision is left clarity-check for the next
// start to open.
func TestServeShutdownStopsTheClarityWait(t *testing.T) {
	wasWait := clarityWait
	clarityWait = time.Minute
	defer func() { clarityWait = wasWait }()
	s := serveWith(t, fakeCheck{clarity: "OK", release: make(chan struct{})})
	s.add("1")
	waitFor(t, "d1 stored", func() bool {
		dir, _ := store.Dir(s.home, s.cwd)
		d, err := store.Open(dir).Read("d1")
		return err == nil && d.State == store.StateClarityCheck
	})
	if took := s.shutdown(); took > 2*time.Second {
		t.Errorf("serve took %v to stop", took)
	}
	res := s.answer("1")
	if res.IsError || res.Content[0].Text != tools.ClarityWaitText("d1") {
		t.Errorf("answer %+v", res)
	}
	if d := s.d1(); d.State != store.StateClarityCheck {
		t.Errorf("d1 state %q, want clarity-check", d.State)
	}
}

func TestAddedDecisionLandsInInoutDecisionsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	own := filepath.Join(t.TempDir(), "own")
	t.Setenv("INOUT_DECISIONS_DIR", own)
	cwd := t.TempDir()
	writeRecord(t, home, cwd, "s1")
	was := checkRunner
	checkRunner = func() check.Runner { return fakeCheck{clarity: "OK"} }
	defer func() { checkRunner = was }()
	args, _ := json.Marshal(map[string]any{
		"kind": "go-ahead", "impact": "changes-outcome", "title": "Push the branch",
		"scenario": "s",
		"options":  []map[string]any{{"label": "Go ahead", "changes": "Claude pushes it"}, {"label": "Hold off", "changes": "Claude leaves it"}},
		"checked":  "Read the code and ran it to see what it does.", "ifNothing": "The person keeps hitting the same problem every day.",
		"recommendation": map[string]any{"option": 1, "reason": "clearer"},
	})
	params, _ := json.Marshal(map[string]any{"tool": "decisions_add", "args": json.RawMessage(args), "tab": "t1", "session": "s1", "project": "pantry", "cwd": cwd})
	pr, pw := io.Pipe()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(pr, out, t.TempDir()) }()
	io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"mcp/call","params":`+string(params)+"}\n")
	waitFor(t, "the tool's answer", func() bool { _, ok := answers(t, out)["1"]; return ok })
	if in, _ := filepath.Glob(filepath.Join(own, "*", "d1.json")); len(in) != 1 {
		t.Errorf("under INOUT_DECISIONS_DIR: %v, want one d1.json", in)
	}
	if under, _ := filepath.Glob(filepath.Join(home, ".claude", "decisions", "*", "d1.json")); len(under) != 0 {
		t.Errorf("under HOME: %v, want none", under)
	}
	io.WriteString(pw, `{"jsonrpc":"2.0","id":2,"method":"shutdown"}`+"\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serve didn't stop")
	}
	pw.Close()
}
