package deliver

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func TestPointer(t *testing.T) {
	outcome := "Once you've acted on this, record what came of it with decisions_outcome."
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n got %q\nwant %q", what, got, want)
		}
	}
	check("one answer", Pointer([]string{"d3"}, nil, nil),
		"The person answered d3 in the decisions pane. Read it with mcp__inout__decisions_get and act on it; don't ask again. A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks.\n\n"+outcome)
	check("several answers", Pointer([]string{"d3", "d4", "d7"}, nil, nil),
		"The person answered d3, d4 and d7 in the decisions pane. Read each with mcp__inout__decisions_get and act on them; don't ask again. A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks.\n\n"+outcome)
	check("two answers", Pointer([]string{"d3", "d4"}, nil, nil),
		"The person answered d3 and d4 in the decisions pane. Read each with mcp__inout__decisions_get and act on them; don't ask again. A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks.\n\n"+outcome)
	check("one question", Pointer(nil, []string{"d5"}, nil),
		"The person asked about d5 in the decisions pane. Read it with mcp__inout__decisions_get and reply to the question in chat.")
	check("several questions", Pointer(nil, []string{"d5", "d6"}, nil),
		"The person asked about d5 and d6 in the decisions pane. Read each with mcp__inout__decisions_get and reply to the questions in chat.")
	check("one overrule", Pointer(nil, nil, []string{"d7"}),
		"The person overruled your call on d7. Read it with mcp__inout__decisions_get and change course.\n\n"+outcome)
	check("several overrules", Pointer(nil, nil, []string{"d7", "d8"}),
		"The person overruled your calls on d7 and d8. Read each with mcp__inout__decisions_get and change course.\n\n"+outcome)
	check("all three, answers first", Pointer([]string{"d3"}, []string{"d5"}, []string{"d7"}),
		"The person answered d3 in the decisions pane. Read it with mcp__inout__decisions_get and act on it; don't ask again. A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks.\n\n"+
			"The person asked about d5 in the decisions pane. Read it with mcp__inout__decisions_get and reply to the question in chat.\n\n"+
			"The person overruled your call on d7. Read it with mcp__inout__decisions_get and change course.\n\n"+outcome)
	if strings.Contains(Pointer(nil, []string{"d5", "d6"}, nil), "decisions_outcome") {
		t.Error("questions alone mention decisions_outcome")
	}
	check("nothing", Pointer(nil, nil, nil), "")
}

// fakeHost answers the plugin's calls as InOut would, and keeps them.
type fakeHost struct {
	mu       sync.Mutex
	calls    []hostCall
	state    string    // tab/get's Claude state
	watching bool      // claude/deliver's reply says a Claude is watching
	older    bool      // InOut is older: claude/deliver replies only queued
	tabs     []tabInfo // tabs/list
	failing  string    // a method InOut refuses
	silent   string    // a method InOut doesn't answer in time
}

type hostCall struct {
	Method string
	Params map[string]any
}

func (h *fakeHost) Call(method string, params, result any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, _ := json.Marshal(params)
	var p map[string]any
	json.Unmarshal(b, &p)
	h.calls = append(h.calls, hostCall{method, p})
	if method == h.failing {
		return errors.New(method + " failed")
	}
	if method == h.silent {
		return fmt.Errorf("%s: %w", method, ErrNoAnswer)
	}
	var answer any
	switch method {
	case "tab/get":
		answer = map[string]any{"id": p["tab"], "state": h.state}
	case "tabs/list":
		answer = h.tabs
	case "claude/deliver":
		answer = map[string]any{"queued": true, "watching": h.watching}
		if h.older {
			answer = map[string]any{"queued": true}
		}
	}
	if result != nil && answer != nil {
		b, _ := json.Marshal(answer)
		return json.Unmarshal(b, result)
	}
	return nil
}

// delivers is every claude/deliver the host was asked for.
func (h *fakeHost) delivers() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, c := range h.calls {
		if c.Method == "claude/deliver" {
			out = append(out, c.Params)
		}
	}
	return out
}

// rig is two repositories' stores under one root and a Sender over them.
type rig struct {
	t       *testing.T
	root    string
	here    *store.Store
	there   *store.Store
	host    *fakeHost
	s       *Sender
	notices []string
	mu      *sync.Mutex // the lock of the last sender made
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root := filepath.Join(t.TempDir(), "decisions")
	r := &rig{
		t:     t,
		root:  root,
		here:  store.Open(filepath.Join(root, "pantry-0123abcd")),
		there: store.Open(filepath.Join(root, "garden-89abcdef")),
		host:  &fakeHost{state: "done"},
	}
	r.s = r.sender()
	return r
}

// sender is a Sender over the rig's stores, as the plugin makes one when it
// starts.
func (r *rig) sender() *Sender {
	r.mu = &sync.Mutex{}
	s := New(r.host, r.root, r.mu)
	s.Projects = filepath.Join(filepath.Dir(r.root), "projects")
	s.DataDir = filepath.Join(filepath.Dir(r.root), "data")
	s.Notice = func(tab, text string) { r.notices = append(r.notices, tab+": "+text) }
	return s
}

// question adds an open question for session to st.
func (r *rig) question(st *store.Store, session string) *store.Decision {
	r.t.Helper()
	return r.put(st, &store.Decision{Session: session, Title: "Which account", Scenario: "s", Kind: "question"})
}

// put adds a decision to st and returns it as stored.
func (r *rig) put(st *store.Store, d *store.Decision) *store.Decision {
	r.t.Helper()
	if d.Kind == "" {
		d.Kind = "choice"
	}
	if err := st.Add(d); err != nil {
		r.t.Fatal(err)
	}
	return r.get(st, d.ID)
}

func (r *rig) get(st *store.Store, id string) *store.Decision {
	r.t.Helper()
	d, err := st.Read(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return d
}

func (r *rig) write(st *store.Store, d *store.Decision) {
	r.t.Helper()
	if err := st.Write(d); err != nil {
		r.t.Fatal(err)
	}
}

// answered adds a ready decision for session to st.
func (r *rig) answered(st *store.Store, session string) *store.Decision {
	r.t.Helper()
	one := 1
	return r.put(st, &store.Decision{
		Session: session, Title: "Where the config file lives", Scenario: "s", State: "ready",
		Options: []store.Option{{ID: 1, Label: "Project root"}},
		Answer:  &store.Answer{Option: &one, AnsweredAt: "2026-12-04T09:00:00.000Z"},
	})
}

// inTab has a decision as added in tab.
func (r *rig) inTab(st *store.Store, id, tab string) *store.Decision {
	r.t.Helper()
	d := r.get(st, id)
	d.Tab = tab
	r.write(st, d)
	return r.get(st, id)
}

// lastID is the id of the last delivery queued.
func (r *rig) lastID() string {
	r.t.Helper()
	ds := r.host.delivers()
	if len(ds) == 0 {
		r.t.Fatal("nothing was delivered")
	}
	return ds[len(ds)-1]["id"].(string)
}

func TestDeliveredMarksTold(t *testing.T) {
	r := newRig(t)
	// The same id in two repositories: only the one sent is held.
	r.answered(r.here, "s-other")
	d := r.answered(r.there, "s1")
	idle, _, err := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !idle {
		t.Error("a Claude that is done should be idle")
	}
	ds := r.host.delivers()
	if len(ds) != 1 {
		t.Fatalf("delivered %v", ds)
	}
	got := ds[0]
	if !strings.HasPrefix(got["id"].(string), "decisions-") || got["tab"] != "t1" || got["session"] != "s1" || got["text"] != Pointer([]string{`d1 ("Where the config file lives")`}, nil, nil) {
		t.Errorf("claude/deliver %v", got)
	}
	held := r.get(r.there, "d1")
	if held.HeldFor == nil || held.HeldFor.Tab != "t1" || held.HeldFor.Session != "s1" || held.HeldFor.At == "" {
		t.Errorf("heldFor %+v", held.HeldFor)
	}
	if other := r.get(r.here, "d1"); other.HeldFor != nil {
		t.Errorf("the other repository's d1 was held: %+v", other.HeldFor)
	}

	r.s.Delivered("t1", "s1", []string{got["id"].(string)})
	told := r.get(r.there, "d1")
	if told.HeldFor != nil || told.ToldAt == "" || told.State != "ready" {
		t.Errorf("after delivered: heldFor %+v toldAt %q state %q", told.HeldFor, told.ToldAt, told.State)
	}
}

func TestSendSaysWhetherClaudeIsIdle(t *testing.T) {
	r := newRig(t)
	d := r.answered(r.here, "s1")
	for state, want := range map[string]bool{"done": true, "": true, "working": false, "needs_you": false} {
		r.host.state = state
		if idle, _, _ := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); idle != want {
			t.Errorf("state %q: idle %v, want %v", state, idle, want)
		}
	}
	// Not knowing isn't a failure to send.
	r.host.failing = "tab/get"
	if idle, _, err := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); idle || err != nil {
		t.Errorf("tab/get failing: idle %v err %v", idle, err)
	}
}

func TestSendThatFailsLeavesNothingHeld(t *testing.T) {
	r := newRig(t)
	d := r.answered(r.here, "s1")
	r.host.failing = "claude/deliver"
	if _, _, err := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); err == nil {
		t.Fatal("no error")
	}
	if got := r.get(r.here, "d1"); got.HeldFor != nil {
		t.Errorf("still held: %+v", got.HeldFor)
	}
}

func TestReadAfterToldMarksSent(t *testing.T) {
	r := newRig(t)
	d := r.answered(r.here, "s1")
	r.s.Read(r.here.Dir(), "d1", "s1")
	if got := r.get(r.here, "d1"); got.State != "ready" {
		t.Errorf("read before told: state %q", got.State)
	}
	r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil)
	r.s.Delivered("t1", "s1", []string{r.lastID()})
	r.s.Read(r.here.Dir(), "d1", "s1")
	got := r.get(r.here, "d1")
	if got.State != "sent" || got.SentAt == "" || got.ToldAt != "" {
		t.Errorf("state %q sentAt %q toldAt %q", got.State, got.SentAt, got.ToldAt)
	}
}

func TestReadByOtherSessionDoesNotMarkSent(t *testing.T) {
	r := newRig(t)
	d := r.answered(r.here, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil)
	r.s.Delivered("t1", "s1", []string{r.lastID()})
	r.s.Read(r.here.Dir(), "d1", "s2")
	// The same id in another repository isn't this one.
	r.s.Read(r.there.Dir(), "d1", "s1")
	if got := r.get(r.here, "d1"); got.State != "ready" || got.ToldAt == "" || got.ToldTo != "s1" {
		t.Errorf("state %q toldAt %q toldTo %q", got.State, got.ToldAt, got.ToldTo)
	}
	// Carried over by /clear, it belongs to s2, but s2 was never told: it
	// is no longer told at all, so it can be sent to s2.
	r.s.SessionStart("t1", "s2", "clear", "")
	r.s.Read(r.here.Dir(), "d1", "s2")
	if got := r.get(r.here, "d1"); got.Session != "s2" || got.State != "ready" || got.ToldAt != "" || got.ToldTo != "" {
		t.Errorf("after clear: session %q state %q toldAt %q toldTo %q", got.Session, got.State, got.ToldAt, got.ToldTo)
	}
	r.s.Read(r.here.Dir(), "d1", "s1")
	if got := r.get(r.here, "d1"); got.State != "ready" {
		t.Errorf("read by the cleared session: state %q", got.State)
	}
}

func TestUndeliveredBackToReady(t *testing.T) {
	r := newRig(t)
	d1 := r.answered(r.here, "s1")
	d2 := r.answered(r.there, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d1, d2}, nil, nil)
	r.s.Undelivered("t1", []string{r.lastID()}, "session")
	for _, st := range []*store.Store{r.here, r.there} {
		if got := r.get(st, "d1"); got.HeldFor != nil || got.ToldAt != "" || got.State != "ready" {
			t.Errorf("%s: heldFor %+v toldAt %q state %q", st.Dir(), got.HeldFor, got.ToldAt, got.State)
		}
	}
	q := r.question(r.here, "s1")
	q2 := r.question(r.here, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d1}, []*store.Decision{q, q2}, nil)
	r.s.Undelivered("t1", []string{r.lastID()}, "closed")
	if got := r.get(r.here, q.ID); got.HeldFor != nil || got.State != "open" {
		t.Errorf("question: heldFor %+v state %q", got.HeldFor, got.State)
	}
	// A hold a later send took over isn't this delivery's to clear or count.
	r.s.Send("t1", "s1", []*store.Decision{d1}, nil, nil)
	first := r.lastID()
	r.s.Send("t2", "s1", []*store.Decision{d1}, nil, nil)
	r.s.Undelivered("t1", []string{first}, "session")
	if got := r.get(r.here, "d1"); got.HeldFor == nil || got.HeldFor.Tab != "t2" {
		t.Errorf("the later hold was cleared: %+v", got.HeldFor)
	}
	want := []string{
		"t1: 2 not sent: the session changed. They are back to ready.",
		": 1 not sent: the tab closed. They are back to ready.",
		": 2 questions not sent: the tab closed. Ask again from the pane.",
	}
	if !reflect.DeepEqual(r.notices, want) {
		t.Errorf("notices %q", r.notices)
	}
	// An id it never queued changes nothing and says nothing.
	r.s.Undelivered("t1", []string{"decisions-1"}, "closed")
	if len(r.notices) != 3 {
		t.Errorf("notices %q", r.notices)
	}
	r.notices = nil
	r.s.Send("t1", "s1", nil, []*store.Decision{q}, nil)
	r.s.Undelivered("t1", []string{r.lastID()}, "session")
	if want := []string{"t1: 1 question not sent: the session changed. Ask again from the pane."}; !reflect.DeepEqual(r.notices, want) {
		t.Errorf("notices %q", r.notices)
	}
}

func TestUndeliveredNamesTheTab(t *testing.T) {
	r := newRig(t)
	r.s.TabLabel = func(tab string) string {
		if tab == "t1" {
			return "tab 3"
		}
		return ""
	}
	d1 := r.answered(r.here, "s1")
	d2 := r.answered(r.there, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d1, d2}, nil, nil)
	r.s.Undelivered("t1", []string{r.lastID()}, "closed")
	r.s.Send("t2", "s1", []*store.Decision{d1}, nil, nil)
	r.s.Undelivered("t2", []string{r.lastID()}, "closed")
	q := r.question(r.here, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d1}, []*store.Decision{q}, nil)
	r.s.Undelivered("t1", []string{r.lastID()}, "session")
	want := []string{
		": 2 not sent: tab 3 closed. They are back to ready.",
		": 1 not sent: the tab closed. They are back to ready.",
		"t1: 1 not sent: tab 3's session changed. They are back to ready.",
		"t1: 1 question not sent: tab 3's session changed. Ask again from the pane.",
	}
	if !reflect.DeepEqual(r.notices, want) {
		t.Errorf("notices %q", r.notices)
	}
}

// hold marks d held for tab and session as a Send before a restart left it.
func (r *rig) hold(st *store.Store, d *store.Decision, tab, session string) {
	r.t.Helper()
	d.HeldFor = &store.HeldFor{Tab: tab, Session: session, At: "2026-12-04T09:00:00.000Z"}
	r.write(st, d)
}

func TestRestartRequeuesHeld(t *testing.T) {
	r := newRig(t)
	a := r.answered(r.here, "s1")
	r.hold(r.here, a, "t1", "s1")
	q := r.put(r.here, &store.Decision{Session: "s1", Title: "Which account", Scenario: "s", Kind: "question"})
	r.hold(r.here, q, "t1", "s1")
	b := r.answered(r.there, "s2")
	r.hold(r.there, b, "t2", "s2")
	r.host.tabs = []tabInfo{{ID: "t1", Session: "s1"}, {ID: "t2", Session: "s2"}}
	if err := r.s.Start(); err != nil {
		t.Fatal(err)
	}
	ds := r.host.delivers()
	if len(ds) != 2 {
		t.Fatalf("delivered %v", ds)
	}
	byTab := map[string]map[string]any{}
	for _, d := range ds {
		byTab[d["tab"].(string)] = d
	}
	if d := byTab["t1"]; d == nil || d["session"] != "s1" || d["text"] != Pointer([]string{`d1 ("Where the config file lives")`}, []string{`d2 ("Which account")`}, nil) {
		t.Errorf("t1 got %v", d)
	}
	if d := byTab["t2"]; d == nil || d["session"] != "s2" || d["text"] != Pointer([]string{`d1 ("Where the config file lives")`}, nil, nil) {
		t.Errorf("t2 got %v", d)
	}
	if got := r.get(r.here, "d1"); got.HeldFor == nil || got.HeldFor.Tab != "t1" {
		t.Errorf("no longer held: %+v", got.HeldFor)
	}
	// Queued again, they are delivered as any other.
	r.s.Delivered("t1", "s1", []string{byTab["t1"]["id"].(string)})
	if got := r.get(r.here, "d1"); got.HeldFor != nil || got.ToldAt == "" {
		t.Errorf("after delivered: %+v %q", got.HeldFor, got.ToldAt)
	}
	if got := r.get(r.here, "d2"); got.HeldFor != nil || got.ToldAt != "" {
		t.Errorf("a question isn't told: %+v %q", got.HeldFor, got.ToldAt)
	}
}

func TestRestartClearsStaleHeld(t *testing.T) {
	r := newRig(t)
	a := r.answered(r.here, "s-old")
	r.hold(r.here, a, "t1", "s-old") // the tab has a new session
	b := r.answered(r.here, "s9")
	r.hold(r.here, b, "t9", "s9") // the tab never comes back
	q := r.put(r.here, &store.Decision{Session: "s9", Title: "Which account", Scenario: "s", Kind: "question"})
	r.hold(r.here, q, "t9", "s9")
	r.host.tabs = []tabInfo{{ID: "t1", Session: "s-new"}}
	if err := r.s.Start(); err != nil {
		t.Fatal(err)
	}
	if ds := r.host.delivers(); len(ds) != 0 {
		t.Errorf("delivered %v", ds)
	}
	if got := r.get(r.here, "d2"); got.HeldFor == nil {
		t.Error("d2 was let go of before its tab could be back")
	}
	r.s.giveUp()
	for _, id := range []string{"d1", "d2"} {
		if got := r.get(r.here, id); got.HeldFor != nil || got.State != "ready" {
			t.Errorf("%s: heldFor %+v state %q", id, got.HeldFor, got.State)
		}
	}
	// The user is told, as Undelivered tells it.
	want := []string{
		"t1: 1 not sent: the session changed. They are back to ready.",
		": 1 not sent: its tab hasn't come back. They are back to ready.",
		": 1 question not sent: its tab hasn't come back. Ask again from the pane.",
	}
	if !reflect.DeepEqual(r.notices, want) {
		t.Errorf("notices %q", r.notices)
	}
}

func TestRestartLeavesHeldWhenTabsCannotBeListed(t *testing.T) {
	r := newRig(t)
	a := r.answered(r.here, "s1")
	r.hold(r.here, a, "t1", "s1")
	r.host.failing = "tabs/list"
	if err := r.s.Start(); err == nil {
		t.Fatal("no error")
	}
	if got := r.get(r.here, "d1"); got.HeldFor == nil {
		t.Error("the hold was cleared without knowing the tabs")
	}
}

func TestReplyFromTranscript(t *testing.T) {
	path := filepath.Join("testdata", "transcript.jsonl")
	text, err := LastAssistantText(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "Staging is the account the preview builds use.\n\nIt has no customer data."
	if text != want {
		t.Errorf("LastAssistantText %q", text)
	}

	// The Stop hook reads only what was written after the question was
	// handed over, so the same transcript with its lines written now.
	waitFor(t, 50*time.Millisecond, 10*time.Millisecond)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "transcript.jsonl")
	fresh := strings.ReplaceAll(string(raw), `"sessionId":"s1"}`, `"sessionId":"s1","timestamp":"`+stamp(time.Now())+`"}`)
	if err := os.WriteFile(path, []byte(fresh), 0o644); err != nil {
		t.Fatal(err)
	}

	r := newRig(t)
	q := r.put(r.here, &store.Decision{Session: "s1", Title: "Which account", Scenario: "s", Kind: "question"})
	q.Thread = []store.ThreadEntry{{Who: "person", Text: "what does staging mean here?", At: "t"}}
	r.write(r.here, q)
	// A stop before the question is handed over is not its reply.
	r.s.Stop("t1", "s1", path)
	if _, _, err := r.s.Send("t1", "s1", nil, []*store.Decision{q}, nil); err != nil {
		t.Fatal(err)
	}
	r.s.Stop("t1", "s1", path)
	if got := r.get(r.here, "d1"); len(got.Thread) != 1 {
		t.Fatalf("thread before delivery %+v", got.Thread)
	}
	r.s.Delivered("t1", "s1", []string{r.lastID()})
	r.s.Stop("t1", "s1", path)
	r.s.stops.Wait()
	got := r.get(r.here, "d1")
	if len(got.Thread) != 2 {
		t.Fatalf("thread %+v", got.Thread)
	}
	e := got.Thread[1]
	if e.Who != "claude" || e.Text != want || !e.SeenByMain || e.At == "" {
		t.Errorf("reply %+v", e)
	}
	if got.State != "open" || got.ToldAt != "" || got.HeldFor != nil {
		t.Errorf("state %q toldAt %q heldFor %+v", got.State, got.ToldAt, got.HeldFor)
	}
	// Only the next stop carries the reply.
	r.s.Stop("t1", "s1", path)
	r.s.stops.Wait()
	if got := r.get(r.here, "d1"); len(got.Thread) != 2 {
		t.Errorf("a later stop added %+v", got.Thread[2:])
	}
}

func TestClearCarriesOver(t *testing.T) {
	r := newRig(t)
	r.answered(r.here, "s1")
	r.answered(r.there, "s1")
	r.answered(r.here, "s-else")
	r.s.SessionStart("t1", "s1", "startup", "")
	r.s.SessionStart("t1", "s1", "compact", "")
	if got := r.get(r.here, "d1"); got.Session != "s1" {
		t.Fatalf("moved to %q", got.Session)
	}
	r.s.SessionStart("t1", "s2", "clear", "")
	for _, st := range []*store.Store{r.here, r.there} {
		if got := r.get(st, "d1"); got.Session != "s2" || got.MovedFrom != "s1" {
			t.Errorf("%s: session %q movedFrom %q", st.Dir(), got.Session, got.MovedFrom)
		}
	}
	if got := r.get(r.here, "d2"); got.Session != "s-else" {
		t.Errorf("another session's moved to %q", got.Session)
	}
	// A new conversation started fresh in the tab carries nothing.
	r.s.SessionStart("t1", "s4", "startup", "")
	if got := r.get(r.here, "d1"); got.Session != "s2" {
		t.Errorf("after startup: session %q", got.Session)
	}
	// A tab never seen before has nothing to carry.
	r.s.SessionStart("t7", "s8", "clear", "")
	if got := r.get(r.here, "d2"); got.Session != "s-else" {
		t.Errorf("unknown tab moved %q", got.Session)
	}
}

func TestResumeWithoutTranscriptCarriesNothing(t *testing.T) {
	r := newRig(t)
	r.answered(r.here, "s-prev")
	r.s.SessionStart("t1", "s-prev", "startup", "")
	r.s.SessionStart("t1", "s-new", "resume", "")
	r.s.SessionStart("t1", "s-new2", "resume", filepath.Join("testdata", "missing.jsonl"))
	if got := r.get(r.here, "d1"); got.Session != "s-prev" {
		t.Errorf("moved to %q", got.Session)
	}
}

func TestPointerNamesRepositoriesAcrossStores(t *testing.T) {
	r := newRig(t)
	a := r.answered(r.here, "s1")
	b := r.answered(r.there, "s1")
	q := r.question(r.there, "s1")
	r.s.Send("t1", "s1", []*store.Decision{a, b}, []*store.Decision{q}, nil)
	want := "The person answered d1 in pantry-0123abcd (\"Where the config file lives\") and d1 in garden-89abcdef (\"Where the config file lives\") in the decisions pane. Read each with mcp__inout__decisions_get and act on them; don't ask again. A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks.\n\n" +
		"The person asked about d2 (\"Which account\") in the decisions pane. Read it with mcp__inout__decisions_get and reply to the question in chat.\n\n" +
		"Once you've acted on this, record what came of it with decisions_outcome.\n\n" +
		"Pass that repo to each decisions tool."
	if got := r.host.delivers()[0]["text"]; got != want {
		t.Errorf("pointer:\n got %q\nwant %q", got, want)
	}
	// Nothing says so when it goes on its own, so it's named all the same.
	r.s.Send("t1", "s1", []*store.Decision{b}, []*store.Decision{q}, nil)
	if got := r.host.delivers()[1]["text"]; got != pointer([]string{`d1 in garden-89abcdef ("Where the config file lives")`}, []string{`d2 ("Which account")`}, nil, nil, true) {
		t.Errorf("one store: %q", got)
	}
	// Questions alone need repo too.
	q2 := r.question(r.here, "s1")
	r.s.Send("t1", "s1", nil, []*store.Decision{q2, q}, nil)
	want = "The person asked about d2 in pantry-0123abcd (\"Which account\") and d2 in garden-89abcdef (\"Which account\") in the decisions pane. Read each with mcp__inout__decisions_get and reply to the questions in chat.\n\n" +
		"Pass that repo to each decisions tool."
	if got := r.host.delivers()[2]["text"]; got != want {
		t.Errorf("questions only:\n got %q\nwant %q", got, want)
	}
}

func TestRestartKeepsWhatItWasSentAs(t *testing.T) {
	r := newRig(t)
	// The user asks about an answer that hasn't gone yet: it goes as a question.
	d := r.answered(r.here, "s1")
	r.s.Send("t1", "s1", nil, []*store.Decision{d}, nil)
	if got := r.get(r.here, "d1"); got.HeldFor == nil || got.HeldFor.As != "question" {
		t.Fatalf("heldFor %+v", got.HeldFor)
	}
	first := r.lastID()
	r.host.tabs = []tabInfo{{ID: "t1", Session: "s1"}}
	restarted := r.sender()
	if err := restarted.Start(); err != nil {
		t.Fatal(err)
	}
	again := r.host.delivers()[1]
	if again["text"] != Pointer(nil, []string{`d1 ("Where the config file lives")`}, nil) {
		t.Errorf("requeued as %q", again["text"])
	}
	// The same id, so InOut replaces its queued entry rather than adding one.
	if again["id"] != first {
		t.Errorf("requeued as %v, first queued as %s", again["id"], first)
	}
	restarted.Delivered("t1", "s1", []string{first})
	if got := r.get(r.here, "d1"); got.ToldAt != "" || got.HeldFor != nil {
		t.Errorf("a question was told: toldAt %q heldFor %+v", got.ToldAt, got.HeldFor)
	}
}

func TestSendNotAnsweredKeepsTheHold(t *testing.T) {
	r := newRig(t)
	d := r.answered(r.here, "s1")
	r.host.silent = "claude/deliver"
	_, _, err := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil)
	if !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("err %v", err)
	}
	got := r.get(r.here, "d1")
	if got.HeldFor == nil {
		t.Fatal("the hold went, though InOut may have queued it")
	}
	// InOut had queued it after all.
	r.s.Delivered("t1", "s1", []string{got.HeldFor.Delivery})
	if got := r.get(r.here, "d1"); got.ToldAt == "" || got.HeldFor != nil {
		t.Errorf("toldAt %q heldFor %+v", got.ToldAt, got.HeldFor)
	}
}

func TestLastAssistantTextSkipsAnOverlongLine(t *testing.T) {
	was := maxTranscriptLine
	maxTranscriptLine = 200
	defer func() { maxTranscriptLine = was }()
	path := filepath.Join(t.TempDir(), "t.jsonl")
	long := `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"` + strings.Repeat("x", 1000) + `"}]}}`
	text := `{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"Done."}]}}`
	after := `{"type":"assistant","message":{"id":"m2","content":[{"type":"text","text":"Done again."}]}}`
	if err := os.WriteFile(path, []byte(text+"\n"+long+"\n"+after), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LastAssistantText(path)
	if err != nil || got != "Done again." {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestPointerTellsSameNamedRepositoriesApart(t *testing.T) {
	r := newRig(t)
	work := store.Open(filepath.Join(r.root, "api-1a2b3c4d"))
	oss := store.Open(filepath.Join(r.root, "api-9f8e7d6c"))
	a := r.answered(work, "s1")
	b := r.answered(oss, "s1")
	r.s.Send("t1", "s1", []*store.Decision{a, b}, nil, nil)
	if got := r.host.delivers()[0]["text"].(string); !strings.HasPrefix(got, "The person answered d1 in api-1a2b3c4d (\"Where the config file lives\") and d1 in api-9f8e7d6c (\"Where the config file lives\") in the decisions pane.") {
		t.Errorf("pointer %q", got)
	}
}

func TestLastTurn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.jsonl")
	lines := []string{
		`{"type":"user","message":{"content":"plan it"}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"First."}]}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"x","name":"Bash","input":{}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"x","content":"ok"}]}}`,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"text","text":"Which one?"}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"id":"s1","content":[{"type":"text","text":"sub"}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LastTurn(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Which one?" || got.Key != "m2" || got.Prompt != "plan it" {
		t.Errorf("LastTurn = %+v", got)
	}
}

// What Claude Code writes into a turn, such as a skill's text, isn't its prompt.
func TestLastTurnKeepsThePromptPastASkill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	lines := `{"type":"user","message":{"content":"On decision 3 · why?"}}
{"type":"user","isMeta":true,"message":{"content":[{"type":"text","text":"A skill's text"}]}}
{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"Shall I?"}]}}
`
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := LastTurn(path); err != nil || got.Prompt != "On decision 3 · why?" {
		t.Errorf("%+v, %v", got, err)
	}
}

// A note is plain text for a decision's tab and session through
// claude/deliver, with an id of its own, and holds nothing.
func TestNoteDeliversPlainText(t *testing.T) {
	r := newRig(t)
	if err := r.s.Note("t1", "s1", "Checked d7: the check didn't finish, so it waits for the person."); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Note("t1", "", "second"); err != nil {
		t.Fatal(err)
	}
	got := r.host.delivers()
	if len(got) != 2 {
		t.Fatalf("delivers %v", got)
	}
	if got[0]["tab"] != "t1" || got[0]["session"] != "s1" || got[0]["text"] != "Checked d7: the check didn't finish, so it waits for the person." {
		t.Errorf("first %v", got[0])
	}
	if _, has := got[1]["session"]; has {
		t.Errorf("second names a session: %v", got[1])
	}
	if got[0]["id"] == got[1]["id"] || !strings.HasPrefix(got[0]["id"].(string), "decisions-") {
		t.Errorf("ids %v and %v", got[0]["id"], got[1]["id"])
	}
	// InOut handing it over, or giving it back, changes nothing.
	r.s.Delivered("t1", "s1", []string{got[0]["id"].(string)})
	r.s.Undelivered("t1", []string{got[1]["id"].(string)}, "closed")
	if len(r.notices) != 0 {
		t.Errorf("notices %v", r.notices)
	}

	// No tab, no note; a refusal is the error.
	if err := r.s.Note("", "s1", "x"); err == nil {
		t.Error("a note with no tab went")
	}
	r.host.failing = "claude/deliver"
	if err := r.s.Note("t1", "s1", "x"); err == nil {
		t.Error("a refused note gave no error")
	}
}

// Answers, questions and overrules go as visible prompts; a note doesn't.
func TestAnswersAreSentVisible(t *testing.T) {
	r := newRig(t)
	d := r.answered(r.here, "s1")
	if _, _, err := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); err != nil {
		t.Fatal(err)
	}
	got := r.host.delivers()
	if len(got) != 1 || got[0]["visible"] != true {
		t.Errorf("delivers %v", got)
	}
}

func TestQuestionsAreSentVisible(t *testing.T) {
	r := newRig(t)
	q := r.question(r.here, "s1")
	if _, _, err := r.s.Send("t1", "s1", nil, []*store.Decision{q}, nil); err != nil {
		t.Fatal(err)
	}
	got := r.host.delivers()
	if len(got) != 1 || got[0]["visible"] != true {
		t.Errorf("delivers %v", got)
	}
}

func TestNoteIsNotVisible(t *testing.T) {
	r := newRig(t)
	if err := r.s.Note("t1", "s1", "a note"); err != nil {
		t.Fatal(err)
	}
	got := r.host.delivers()
	if len(got) != 1 {
		t.Fatalf("delivers %v", got)
	}
	if _, has := got[0]["visible"]; has {
		t.Errorf("a note is visible: %v", got[0])
	}
}

// TestSendSaysWhetherClaudeIsWatching: claude/deliver's reply says whether a
// Claude was watching the tab and took the pointer straight away. An older
// InOut replies only queued, which counts as not watching.
func TestSendSaysWhetherClaudeIsWatching(t *testing.T) {
	r := newRig(t)
	d := r.answered(r.here, "s1")
	r.host.watching = true
	if _, watching, err := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); err != nil || !watching {
		t.Errorf("watching reply: watching %v err %v", watching, err)
	}
	r.host.watching = false
	if _, watching, _ := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); watching {
		t.Error("watching:false reply counted as watching")
	}
	r.host.watching, r.host.older = true, true
	if _, watching, _ := r.s.Send("t1", "s1", []*store.Decision{d}, nil, nil); watching {
		t.Error("an older InOut's reply counted as watching")
	}
}

func TestUndeliveredDroppedSaysClaudeDidNotTakeIt(t *testing.T) {
	r := newRig(t)
	r.s.TabLabel = func(tab string) string { return "tab 3" }
	d1 := r.answered(r.here, "s1")
	d2 := r.answered(r.there, "s1")
	r.s.Send("t1", "s1", []*store.Decision{d1}, nil, nil)
	r.s.Undelivered("t1", []string{r.lastID()}, "dropped")
	r.s.Send("t1", "s1", []*store.Decision{d1, d2}, nil, nil)
	r.s.Undelivered("t1", []string{r.lastID()}, "dropped")
	for _, st := range []*store.Store{r.here, r.there} {
		if got := r.get(st, "d1"); got.HeldFor != nil || got.ToldAt != "" || got.State != "ready" {
			t.Errorf("%s: heldFor %+v toldAt %q state %q", st.Dir(), got.HeldFor, got.ToldAt, got.State)
		}
	}
	want := []string{
		"t1: 1 answer not sent: Claude in tab 3 didn't take it. It's back to ready.",
		"t1: 2 answers not sent: Claude in tab 3 didn't take it. They're back to ready.",
	}
	if !reflect.DeepEqual(r.notices, want) {
		t.Errorf("notices %q", r.notices)
	}
}

func TestPointerSaysNotNeeded(t *testing.T) {
	got := pointer(nil, nil, nil, []string{"d112"}, false)
	if !strings.Contains(got, "The person marked d112 as not needed. If they said why, it's withdrawnReason in mcp__inout__decisions_get.") {
		t.Errorf("pointer %q", got)
	}
	if got := pointer(nil, nil, nil, []string{"d3", "d4"}, false); got != "The person marked d3 and d4 as not needed. If they said why, it's withdrawnReason in mcp__inout__decisions_get." {
		t.Errorf("several: %q", got)
	}
}

// withdrawnRig is a rig with one decision, d1, withdrawn to tab t1.
func withdrawnRig(t *testing.T) (*rig, *store.Decision) {
	t.Helper()
	r := newRig(t)
	d := r.answered(r.here, "s1")
	if _, err := r.s.Withdrawn("t1", "s1", d); err != nil {
		t.Fatal(err)
	}
	return r, d
}

func TestWithdrawnGoesVisibleAndLeavesNoHold(t *testing.T) {
	r, _ := withdrawnRig(t)
	got := r.host.delivers()
	if len(got) != 1 || got[0]["visible"] != true || got[0]["tab"] != "t1" || got[0]["session"] != "s1" {
		t.Fatalf("delivers %v", got)
	}
	if !strings.Contains(got[0]["text"].(string), "The person marked d1 (\"Where the config file lives\") as not needed. If they said why, it's withdrawnReason in mcp__inout__decisions_get.") {
		t.Errorf("text %q", got[0]["text"])
	}
	if held := r.get(r.here, "d1"); held.HeldFor != nil {
		t.Errorf("heldFor %+v", held.HeldFor)
	}
}

func TestDeliveredWithdrawnSetsNoToldAt(t *testing.T) {
	r, _ := withdrawnRig(t)
	r.s.Delivered("t1", "s1", []string{r.lastID()})
	if got := r.get(r.here, "d1"); got.ToldAt != "" || got.ToldTo != "" {
		t.Errorf("toldAt %q toldTo %q", got.ToldAt, got.ToldTo)
	}
}

func TestUndeliveredWithdrawnSaysClaudeWasntTold(t *testing.T) {
	r, _ := withdrawnRig(t)
	r.s.Undelivered("t1", []string{r.lastID()}, "closed")
	if len(r.notices) != 1 || !strings.Contains(r.notices[0], "Claude wasn't told d1 was not needed") || strings.Contains(r.notices[0], "ready to send") {
		t.Errorf("notices %q", r.notices)
	}
}
