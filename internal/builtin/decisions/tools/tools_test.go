package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/BurntSushi/toml"
)

type manifestTool struct {
	Name        string
	Description string
	InputSchema string
}

func manifestTools(t *testing.T) map[string]manifestTool {
	t.Helper()
	var m struct{ McpTools []manifestTool }
	if _, err := toml.DecodeFile("../inout-plugin.toml", &m); err != nil {
		t.Fatal(err)
	}
	out := map[string]manifestTool{}
	var names []string
	for _, tool := range m.McpTools {
		out[tool.Name] = tool
		names = append(names, tool.Name)
	}
	if !reflect.DeepEqual(names, []string{"decisions_add", "decisions_list", "decisions_update", "decisions_answer", "decisions_get", "decisions_calls", "decisions_session", "decisions_outcome"}) {
		t.Fatalf("manifest tools %v", names)
	}
	return out
}

func schemaOf(t *testing.T, tool manifestTool) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(tool.InputSchema)))
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("%s: %v", tool.InputSchema, err)
	}
	return s
}

func TestEveryManifestToolIsAnswered(t *testing.T) {
	for name, tool := range manifestTools(t) {
		eq(t, name+" schema file", tool.InputSchema, "schemas/"+name+".json")
		h := newHarness(t)
		text, _ := h.call(name, map[string]any{})
		if strings.HasPrefix(text, "No tool called") {
			t.Errorf("%s is not dispatched", name)
		}
	}
}

func TestAnUnknownToolBadArgumentsOrNoStoreAreErrors(t *testing.T) {
	h := newHarness(t)
	text, isError := h.call("decisions_nothing", map[string]any{})
	eq(t, "unknown", text, "No tool called decisions_nothing.")
	eq(t, "unknown is an error", isError, true)
	text, isError = h.call("decisions_add", "[1, 2]")
	eq(t, "not an object", text, "decisions_add refused: give the arguments as an object.")
	eq(t, "not an object is an error", isError, true)
	eq(t, "no arguments", h.ok("decisions_list", ""), lines(step2, "No open decisions in the pane."))
	eq(t, "null arguments", h.ok("decisions_list", "null"), lines(step2, "No open decisions in the pane."))
	env := h.env()
	env.Store = func(string) (*store.Store, error) { return nil, errors.New("no home folder") }
	text, isError = Call(env, Request{Tool: "decisions_list", Session: "s"})
	eq(t, "no store", text, "Could not open this repository's decisions: no home folder")
	eq(t, "no store is an error", isError, true)
}

// A session that loads every tool whole pays for each character of these.
// Before one goes up, look for what a refusal could say instead.
const (
	mostTools = 12500 // characters of all the tools as Claude is sent them
	mostTool  = 5850  // of decisions_add, the biggest
)

// sent is a tool as Claude is sent it, a rule being in its description or in
// a field's.
func sent(t *testing.T, tool manifestTool) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"name": tool.Name, "description": tool.Description, "inputSchema": schemaOf(t, tool)}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestTheToolsStayShort(t *testing.T) {
	all := 0
	for name, tool := range manifestTools(t) {
		n := jsLength(sent(t, tool))
		if all += n; n > mostTool {
			t.Errorf("%s takes %d characters, over %d", name, n, mostTool)
		}
	}
	if all > mostTools {
		t.Errorf("the tools take %d characters, over %d", all, mostTools)
	}
}

// What has to be known before a call, as no refusal would say it.
func TestTheAddDescriptionCarriesTheRules(t *testing.T) {
	tools := manifestTools(t)
	add := sent(t, tools["decisions_add"])
	for _, phrase := range []string{"decisions pane", "one line in chat", "decisions_list", "AskUserQuestion", "starts with the area", "main session", "recommendation",
		"review finding", "every problem a review finds", "scenario", "supersedes", "impact", "One call per decision", "Always give one: the piece of work", "never assume it",
		"Give every option pros and cons, and each one you don't recommend notChosen", "in short phrases"} {
		if !strings.Contains(add, phrase) {
			t.Errorf("decisions_add lacks %q", phrase)
		}
	}
	if !strings.Contains(tools["decisions_list"].Description, "after /clear or compaction") {
		t.Errorf("decisions_list doesn't say to call it after /clear")
	}
	update := tools["decisions_update"].Description
	for _, phrase := range []string{"On decision <n>", "not the answer", "subagent", "get round an answer"} {
		if !strings.Contains(update, phrase) {
			t.Errorf("decisions_update description lacks %q", phrase)
		}
	}
	// The list's description uses the list's own word for an answer Claude hasn't had yet.
	list := tools["decisions_list"].Description
	if !strings.Contains(list, "answered but not sent") || strings.Contains(list, "not yet read") || !strings.Contains(list, "It starts with the session's step.") {
		t.Errorf("decisions_list description: %q", list)
	}
	answer := tools["decisions_answer"].Description
	if jsLength(answer) > 1200 || !strings.Contains(answer, "happy with your recommendations") || !strings.Contains(answer, "Never") {
		t.Errorf("decisions_answer description: %q", answer)
	}
	for name, tool := range tools {
		if strings.Contains(tool.Description, "decisions_search") || strings.Contains(tool.Description, "decisions_related") {
			t.Errorf("%s names a tool the plugin doesn't have", name)
		}
	}
}

func TestTheSchemas(t *testing.T) {
	tools := manifestTools(t)
	for name, tool := range tools {
		s := schemaOf(t, tool)
		eq(t, name+" type", s["type"].(string), "object")
		text, _ := json.Marshal(s)
		all := tool.Description + string(text)
		if regexp.MustCompile(`\brows? \d+|\(\d{3}\)`).MatchString(all) {
			t.Errorf("%s names a decision row", name)
		}
		if strings.Contains(all, "—") {
			t.Errorf("%s has an em-dash", name)
		}
	}
	add := schemaOf(t, tools["decisions_add"])
	if !reflect.DeepEqual(add["required"], []any{"kind", "title", "scenario", "impact", "checked"}) {
		t.Errorf("decisions_add required %v", add["required"])
	}
	props := add["properties"].(map[string]any)
	impact := props["impact"].(map[string]any)
	if !reflect.DeepEqual(impact["enum"], []any{"easy-to-undo", "changes-outcome", "hard-to-undo", "leaves-machine"}) {
		t.Errorf("impact enum %v", impact["enum"])
	}
	for _, phrase := range []string{"be changed later without anyone noticing", "a migration on real data", "a push, a PR, a deploy"} {
		if !strings.Contains(strings.ToLower(impact["description"].(string)), strings.ToLower(phrase)) {
			t.Errorf("impact description lacks %q", phrase)
		}
	}
	if props["supersedes"].(map[string]any)["type"] != "string" {
		t.Errorf("no supersedes")
	}
	kind := props["kind"].(map[string]any)["description"].(string)
	if !regexp.MustCompile(`question[^.]*types (the|its) answer in the pane's answer box`).MatchString(kind) {
		t.Errorf("kind description: %q", kind)
	}
	update := schemaOf(t, tools["decisions_update"])
	for _, s := range []map[string]any{add["properties"].(map[string]any)["options"].(map[string]any), update["properties"].(map[string]any)["addOptions"].(map[string]any)} {
		p := s["items"].(map[string]any)["properties"].(map[string]any)
		for _, f := range []string{"pros", "cons"} {
			if p[f].(map[string]any)["type"] != "array" || p[f].(map[string]any)["items"].(map[string]any)["type"] != "string" {
				t.Errorf("%s is not a list of strings", f)
			}
		}
		if p["notChosen"].(map[string]any)["type"] != "string" {
			t.Errorf("notChosen is not a string")
		}
	}
	if !strings.Contains(add["properties"].(map[string]any)["options"].(map[string]any)["description"].(string), "pros and cons") {
		t.Errorf("options description lacks pros and cons")
	}
	if !reflect.DeepEqual(update["required"], []any{"id"}) {
		t.Errorf("decisions_update required %v", update["required"])
	}
	answer := schemaOf(t, tools["decisions_answer"])
	if !reflect.DeepEqual(answer["required"], []any{"id", "quote"}) {
		t.Errorf("decisions_answer required %v", answer["required"])
	}
	get := schemaOf(t, tools["decisions_get"])
	if !reflect.DeepEqual(get["required"], []any{"id"}) {
		t.Errorf("decisions_get required %v", get["required"])
	}
}

func TestWaitSettledBeforeTheLimit(t *testing.T) {
	w := NewWait()
	r := Reply{Text: "sent back", IsError: true}
	settled := make(chan bool, 1)
	go func() {
		time.Sleep(10 * time.Millisecond)
		settled <- w.Settle(r)
	}()
	got, ok := w.Await(time.Second, nil)
	if !ok || got != r {
		t.Fatalf("Await = %+v, %v", got, ok)
	}
	if !<-settled {
		t.Fatal("Settle returned false though Await took the reply")
	}
}

func TestWaitSettledBeforeAwait(t *testing.T) {
	w := NewWait()
	r := Reply{Text: "Added d1 to the pane. 1 open."}
	if !w.Settle(r) {
		t.Fatal("Settle returned false before anyone waited")
	}
	got, ok := w.Await(0, nil)
	if !ok || got != r {
		t.Fatalf("Await = %+v, %v", got, ok)
	}
}

func TestSettledWaitIsAlreadySettled(t *testing.T) {
	r := Reply{Text: "Added d1 to the pane. 1 open."}
	w := SettledWait(r)
	got, ok := w.Await(0, nil)
	if !ok || got != r {
		t.Fatalf("Await = %+v, %v", got, ok)
	}
	if w.Settle(Reply{Text: "late"}) {
		t.Fatal("a second Settle returned true")
	}
}

func TestWaitGivesUpAtTheLimit(t *testing.T) {
	w := NewWait()
	if got, ok := w.Await(20*time.Millisecond, nil); ok {
		t.Fatalf("Await = %+v, true; want it to give up", got)
	}
	if w.Settle(Reply{Text: "too late"}) {
		t.Fatal("Settle returned true after Await gave up")
	}
}

func TestWaitStopsWhenStopCloses(t *testing.T) {
	w := NewWait()
	stop := make(chan struct{})
	close(stop)
	start := time.Now()
	if _, ok := w.Await(time.Hour, stop); ok {
		t.Fatal("Await returned a reply nobody settled")
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("Await took %v after stop closed", d)
	}
	if w.Settle(Reply{Text: "too late"}) {
		t.Fatal("Settle returned true after Await stopped")
	}
}

func TestWaitSettleAndGiveUpRace(t *testing.T) {
	for i := 0; i < 1000; i++ {
		w := NewWait()
		r := Reply{Text: "round " + strconv.Itoa(i)}
		settled := make(chan bool, 1)
		go func() { settled <- w.Settle(r) }()
		got, ok := w.Await(0, nil)
		s := <-settled
		if s != ok {
			t.Fatalf("round %d: Settle %v but Await %v", i, s, ok)
		}
		if ok && got != r {
			t.Fatalf("round %d: Await got %+v", i, got)
		}
	}
}

func TestCallStillAnswersWithoutAWait(t *testing.T) {
	h := newHarness(t)
	h.ok("decisions_add", obj(t, goodJSON))
	text, isError := h.call("decisions_list", map[string]any{})
	env := h.env()
	req := Request{Tool: "decisions_list", Args: json.RawMessage(`{}`), Tab: "t1", Session: h.session, Cwd: "/work/pantry"}
	text2, isError2, wait := CallWait(env, req)
	if text2 != text || isError2 != isError {
		t.Fatalf("CallWait = %q, %v; Call = %q, %v", text2, isError2, text, isError)
	}
	if wait != nil {
		t.Fatal("decisions_list handed back a wait")
	}
	if !strings.Contains(text, "d1") {
		t.Fatalf("list text %q", text)
	}
}
