package decisions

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

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// What the user does on a decision and in Claude's calls, through serve and a
// stand-in InOut.

const repo = "inout-0123abcd"

// stateOf answers tab/get with a Claude state, which says whether it is
// idle; it can be changed while serve runs.
type stateOf struct {
	mu    sync.Mutex
	state string
}

func (s *stateOf) set(state string) {
	s.mu.Lock()
	s.state = state
	s.mu.Unlock()
}

func (s *stateOf) answer(method string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if method == "tab/get" {
		return `{"id":"t1","session":"s1","state":"` + s.state + `"}`
	}
	return ""
}

func (r *paneRig) folder() string { return filepath.Join(r.home, ".claude", "decisions", repo) }

func (r *paneRig) read(id string) *store.Decision {
	r.t.Helper()
	d, err := store.Open(r.folder()).Read(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return d
}

// delivers is every claude/deliver serve asked of InOut, its params.
func delivers(t *testing.T, r *paneRig) []map[string]any {
	var out []map[string]any
	for _, m := range requests(t, r.out) {
		if m.Method == "claude/deliver" {
			var p map[string]any
			json.Unmarshal(m.Params, &p)
			out = append(out, p)
		}
	}
	return out
}

func waitDelivers(t *testing.T, r *paneRig, n int) []map[string]any {
	t.Helper()
	var got []map[string]any
	waitFor(t, "claude/deliver", func() bool { got = delivers(t, r); return len(got) >= n })
	return got
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func choice(title, session string, over func(d *store.Decision)) store.Decision {
	d := store.Decision{Kind: "choice", Title: title, Session: session, Section: "needs-you", State: "open", Scenario: "s",
		Options: []store.Option{{ID: 1, Label: "One"}, {ID: 2, Label: "Two"}}, CreatedAt: now()}
	if over != nil {
		over(&d)
	}
	return d
}

func readyWith(option int) func(d *store.Decision) {
	return func(d *store.Decision) {
		d.State = "ready"
		d.Answer = &store.Answer{Option: &option, AnsweredAt: now()}
	}
}

// onTab1 is a pane in window w1 on tab 1, once it shows ok.
func onTab1(t *testing.T, r *paneRig, ok func(pane.Snapshot) bool) (*testPane, pane.Snapshot) {
	t.Helper()
	p := r.connect("w1")
	r.notify("panel/opened", map[string]any{"panel": "decisions", "tab": "t1", "window": "w1"})
	s := p.until("tab 1", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" && (ok == nil || ok(s)) })
	return p, s
}

func TestChoosingThroughServeMakesItReadyAndSaysWhatReopened(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, choice("Where the config lives", "s1", readyWith(1)))
	r.add(repo, choice("Cache place", "s1", func(d *store.Decision) { readyWith(2)(d); d.DependsOn = []string{"d1"} }))
	r.add(repo, choice("Test runner", "s1", nil))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "choose", Folder: r.folder(), ID: "d1", Option: 2})
	p.until("the reopen notice", func(s pane.Snapshot) bool { return s.Notice == "d1 changed. Reopened d2." })
	if d := r.read("d2"); d.State != "open" {
		t.Errorf("d2 %s", d.State)
	}
	p.act(pane.Action{Do: "text", Folder: r.folder(), ID: "d3", Option: 3, Text: "after CI is green"})
	p.until("saved", func(s pane.Snapshot) bool {
		return s.Notice == "Saved d3 · Something else: after CI is green · s sends it"
	})
	p.act(pane.Action{Do: "condition", Folder: r.folder(), ID: "d2", Option: 1, Text: "it is cheap"})
	p.until("saved", func(s pane.Snapshot) bool { return s.Notice == "Saved d2 · 1 One, if it is cheap · s sends it" })
	if a := r.read("d2").Answer; a == nil || a.Condition != "it is cheap" || r.read("d2").State != "ready" {
		t.Errorf("d2 answer %+v", a)
	}
	p.act(pane.Action{Do: "choose", Folder: r.folder(), ID: "d3", Option: 9})
	p.until("refused", func(s pane.Snapshot) bool {
		return s.Notice == "Couldn't save that: option 9 is not one of d3's options."
	})
}

func TestSendIdleNotice(t *testing.T) {
	st := &stateOf{state: "idle"}
	r := startServeWith(t, twoTabs, st.answer)
	r.add(repo, choice("Where the config lives", "s1", readyWith(1)))
	r.add(repo, choice("Kept one docked panel", "s1", func(d *store.Decision) { readyWith(2)(d); d.Overruled = true }))
	p, _ := onTab1(t, r, nil)
	refs := []pane.Ref{{Folder: r.folder(), ID: "d1"}, {Folder: r.folder(), ID: "d2"}}
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1", Decisions: refs})
	p.until("the idle notice", func(s pane.Snapshot) bool {
		return s.Notice == "Sent 2 answers. They go with your next message in tab 1."
	})
	got := waitDelivers(t, r, 1)[0]
	text, _ := got["text"].(string)
	if got["tab"] != "t1" || got["session"] != "s1" || !strings.Contains(text, "The person answered d1") || !strings.Contains(text, "The person overruled your call on d2") {
		t.Errorf("claude/deliver %v", got)
	}
	if h := r.read("d1").HeldFor; h == nil || h.Tab != "t1" {
		t.Errorf("d1 not held: %+v", h)
	}
	// Claude at work hears at once.
	r.add(repo, choice("Test runner", "s1", readyWith(1)))
	st.set("working")
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1", Decisions: []pane.Ref{{Folder: r.folder(), ID: "d3"}}})
	p.until("the working notice", func(s pane.Snapshot) bool { return s.Notice == "Sent 1 answer. Claude reads it now." })
	// A send from a tab whose session has changed sends nothing.
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s-old", Decisions: refs})
	p.until("refused", func(s pane.Snapshot) bool {
		return s.Notice == "This tab's Claude session has changed, so nothing was sent."
	})
	eq(t, "deliveries", len(delivers(t, r)), 2)
}

func TestSendNotices(t *testing.T) {
	tab := tabRecord{ID: "t3", Number: 3}
	eq(t, "no answer", sendNotice(2, tab, false, false, errorsJoin()), "2 answers may not have gone: InOut didn't answer. They stay held and go again when the plugin restarts.")
	eq(t, "no answer, one", sendNotice(1, tab, false, false, errorsJoin()), "1 answer may not have gone: InOut didn't answer. It stays held and goes again when the plugin restarts.")
	eq(t, "refused", sendNotice(2, tab, false, false, errString("no such tab")), "Couldn't send: no such tab.")
	eq(t, "idle, no number", sendNotice(1, tabRecord{ID: "t3"}, true, false, nil), "Sent 1 answer. It goes with your next message in its tab.")
	eq(t, "working", sendNotice(2, tab, false, false, nil), "Sent 2 answers. Claude reads them now.")
	eq(t, "watching", sendNotice(2, tab, false, true, nil), "Sent 2 answers to tab 3.")
	eq(t, "watching, idle", sendNotice(1, tab, true, true, nil), "Sent 1 answer to tab 3.")
	eq(t, "watching, no number", sendNotice(1, tabRecord{ID: "t3"}, false, true, nil), "Sent 1 answer to its tab.")
}

func TestAskingSendsTheQuestionAtOnce(t *testing.T) {
	st := &stateOf{state: "working"}
	r := startServeWith(t, twoTabs, st.answer)
	r.add(repo, choice("Where the config lives", "s1", nil))
	r.add(repo, choice("Someone else's", "s2", nil))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "ask", Folder: r.folder(), ID: "d1", Text: "What would 2 cost?", Tab: "t1", Session: "s1"})
	p.until("asked", func(s pane.Snapshot) bool { return s.Notice == "Asked about d1. Claude hears at once." })
	d := r.read("d1")
	if d.State != "live" || len(d.Thread) != 1 || d.Thread[0].Text != "What would 2 cost?" || d.HeldFor == nil || d.HeldFor.As != "question" {
		t.Errorf("d1 %+v", d)
	}
	text, _ := waitDelivers(t, r, 1)[0]["text"].(string)
	if !strings.Contains(text, "The person asked about d1") {
		t.Errorf("pointer %q", text)
	}
	// Only the decision's own session is asked.
	p.act(pane.Action{Do: "ask", Folder: r.folder(), ID: "d2", Text: "Why?", Tab: "t1", Session: "s1"})
	p.until("refused", func(s pane.Snapshot) bool { return s.Notice == "Ask about d2 from the tab its session is in." })
	if len(r.read("d2").Thread) != 0 {
		t.Error("d2 got the question")
	}
}

func call(title, session string) store.Decision {
	return choice(title, session, func(d *store.Decision) {
		readyWith(1)(d)
		d.Section = "claudes-call"
		d.DecidedBy = "claude"
	})
}

func TestCallsAgree(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, call("Kept one docked panel at a time", "s1"))
	p, s := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Calls) == 1 })
	if c := s.Calls[0]; c.ID != "d1" || c.TabNumber != 1 || c.Folder != r.folder() || s.CallsSince != "" {
		t.Errorf("call %+v since %q", c, s.CallsSince)
	}
	other := r.connect("w2")
	other.until("w2's call", func(s pane.Snapshot) bool { return len(s.Calls) == 1 })
	// Opening Claude's calls is a look: this window keeps listing the calls
	// since the look before, another window lists none.
	p.act(pane.Action{Do: "looked"})
	other.until("w2's calls gone", func(s pane.Snapshot) bool { return len(s.Calls) == 0 && s.CallsSince != "" })
	p.act(pane.Action{Do: "agree", Folder: r.folder(), ID: "d1"})
	s = p.until("agreed", func(s pane.Snapshot) bool { return s.Notice == "Agreed with d1." })
	if len(s.Calls) != 1 || s.Calls[0].AgreedAt == "" {
		t.Errorf("calls %+v", s.Calls)
	}
	if d := r.read("d1"); d.AgreedAt == "" || d.State != "ready" || d.DecidedBy != "claude" {
		t.Errorf("d1 %+v", d)
	}
	if _, err := time.Parse(time.RFC3339Nano, readSeen(t, r)); err != nil {
		t.Errorf("seen.json: %v", err)
	}
}

func readSeen(t *testing.T, r *paneRig) string {
	t.Helper()
	var f struct{ LastLooked string }
	b, err := readFile(filepath.Join(r.dir, "seen.json"))
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(b, &f)
	return f.LastLooked
}

func TestCallsOverruleDelivers(t *testing.T) {
	st := &stateOf{state: "working"}
	r := startServeWith(t, twoTabs, st.answer)
	r.add(repo, call("Kept one docked panel at a time", "s1"))
	r.add(repo, call("Toasts last 4 s", "s1"))
	r.add(repo, call("Top bar hides under 60 columns", "s-closed"))
	p, _ := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Calls) == 3 })
	p.act(pane.Action{Do: "overrule", Folder: r.folder(), ID: "d1", Option: 2})
	s := p.until("overruled", func(s pane.Snapshot) bool { return s.Notice == "Overruled d1. Claude hears at once." })
	// Overruled calls stay listed.
	listed := false
	for _, c := range s.Calls {
		listed = listed || (c.ID == "d1" && c.Overruled)
	}
	if len(s.Calls) != 3 || !listed {
		t.Errorf("calls %+v", s.Calls)
	}
	d := r.read("d1")
	if !d.Overruled || d.Answer == nil || d.Answer.Option == nil || *d.Answer.Option != 2 || d.Section != "needs-you" || d.HeldFor == nil || d.HeldFor.As != "overrule" {
		t.Errorf("d1 %+v", d)
	}
	got := waitDelivers(t, r, 1)[0]
	if text, _ := got["text"].(string); got["tab"] != "t1" || got["session"] != "s1" || text != "The person overruled your call on d1 (\"Kept one docked panel at a time\"). Read it with mcp__inout__decisions_get and change course.\n\nOnce you've acted on this, record what came of it with decisions_outcome." {
		t.Errorf("claude/deliver %v", got)
	}
	st.set("idle")
	p.act(pane.Action{Do: "overrule", Folder: r.folder(), ID: "d2", Text: " keep both "})
	p.until("held", func(s pane.Snapshot) bool {
		return s.Notice == "Overruled d2. It goes with your next message in tab 1."
	})
	if a := r.read("d2").Answer; a == nil || a.Text != "keep both" || a.Option != nil {
		t.Errorf("d2 answer %+v", a)
	}
	p.act(pane.Action{Do: "overrule", Folder: r.folder(), ID: "d3", Option: 2})
	p.until("no tab", func(s pane.Snapshot) bool {
		return s.Notice == "Overruled d3. d3's session can't be reopened: its conversation isn't on this machine. It waits as a ready answer."
	})
	p.act(pane.Action{Do: "overrule", Folder: r.folder(), ID: "d1", Option: 1})
	p.until("refused", func(s pane.Snapshot) bool { return s.Notice == "Couldn't overrule: d1 is already overruled." })
	eq(t, "deliveries", len(delivers(t, r)), 2)
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, want)
	}
}

// errorsJoin is a host error for a call InOut never answered.
func errorsJoin() error { return fmt.Errorf("tab/get: %w", deliver.ErrNoAnswer) }

type errString string

func (e errString) Error() string { return string(e) }

func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

// An answer Claude was handed counts as sent, so s leaves it out.
func TestSendSkipsAnswersClaudeWasHanded(t *testing.T) {
	st := &stateOf{state: "working"}
	r := startServeWith(t, twoTabs, st.answer)
	r.add(repo, choice("Where the config lives", "s1", readyWith(1)))
	r.add(repo, choice("Cache place", "s1", func(d *store.Decision) { readyWith(2)(d); d.ToldAt = now(); d.ToldTo = "s1" }))
	r.add(repo, choice("Test runner", "s1", readyWith(1)))
	r.add(repo, choice("Someone else's", "s2", readyWith(1)))
	r.add("other-89abcdef", choice("In another repository", "s1", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	// The pane's snapshot only had d1 ready; d3 was chosen just before.
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1", Decisions: []pane.Ref{{Folder: r.folder(), ID: "d1"}}})
	p.until("sent", func(s pane.Snapshot) bool { return s.Notice == "Sent 3 answers. Claude reads them now." })
	text, _ := waitDelivers(t, r, 1)[0]["text"].(string)
	if !strings.Contains(text, "d1 in "+repo) || strings.Contains(text, "d2 ") || !strings.Contains(text, "d3 (") || !strings.Contains(text, "d1 in other-89abcdef") || strings.Contains(text, "d4") {
		t.Errorf("pointer %q", text)
	}
}

// Claude was handed d5 and never read it. The strip doesn't count it as not
// sent, and s says there's nothing to send: the two agree.
func TestAToldAnswerIsNotCountedOrSentAgain(t *testing.T) {
	st := &stateOf{state: "working"}
	r := startServeWith(t, twoTabs, st.answer)
	for i := 0; i < 4; i++ {
		r.add(repo, choice("Earlier", "s1", func(d *store.Decision) { d.State = "sent" }))
	}
	r.add(repo, choice("Cache place", "s1", func(d *store.Decision) { readyWith(2)(d); d.ToldAt = now(); d.ToldTo = "s1" }))
	p, _ := onTab1(t, r, nil)
	time.Sleep(200 * time.Millisecond)
	for _, m := range requests(t, r.out) {
		b, _ := json.Marshal(m.Params)
		if m.Method == "tab/decorate" && strings.Contains(string(b), `"strip"`) && strings.Contains(string(b), "not sent") {
			t.Errorf("strip counts a told answer: %s", b)
		}
	}
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	p.until("nothing", func(s pane.Snapshot) bool { return s.Notice == "Nothing to send." })
	eq(t, "deliveries", len(delivers(t, r)), 0)
}

// Clearing the conversation moves a told answer to the new session, which was
// never told of it, so it is ready to send and counts again.
func TestClearStillCarriesToldAnswersOver(t *testing.T) {
	st := &stateOf{state: "working"}
	r := startServeWith(t, twoTabs, st.answer)
	r.add(repo, choice("Where the config lives", "s1", func(d *store.Decision) { readyWith(1)(d); d.ToldAt = now(); d.ToldTo = "s1" }))
	p, _ := onTab1(t, r, nil)
	r.notify("claude/userPromptSubmit", map[string]any{"tab": "t1", "session": "s1"})
	r.notify("tab/changed", map[string]any{"tab": map[string]any{"id": "t1", "number": 1, "name": "api", "session": "s1b", "project": "InOut"}})
	r.notify("claude/sessionStart", map[string]any{"tab": "t1", "session": "s1b", "source": "clear", "cwd": "/work"})
	p.until("counts again", func(s pane.Snapshot) bool {
		return s.Session == "s1b" && len(s.Decisions) == 1 && s.Decisions[0].ToldAt == "" && s.Decisions[0].State == "ready"
	})
}

func TestLeavingClaudesCallsListsFromTheNewLookAgain(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, call("Kept one docked panel at a time", "s1"))
	p, _ := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Calls) == 1 })
	p.act(pane.Action{Do: "looked"})
	p.until("looked", func(s pane.Snapshot) bool { return len(s.Calls) == 1 && s.CallsSince == "" && s.Notice == "" })
	p.act(pane.Action{Do: "leftCalls"})
	p.until("calls gone", func(s pane.Snapshot) bool { return len(s.Calls) == 0 && s.CallsSince != "" })
}

func TestAnAnswerToldToASessionClearedSinceGoesToTheNewOne(t *testing.T) {
	st := &stateOf{state: "working"}
	r := startServeWith(t, twoTabs, st.answer)
	r.add(repo, choice("Where the config lives", "s1", func(d *store.Decision) { readyWith(1)(d); d.ToldAt = now(); d.ToldTo = "s1" }))
	p, _ := onTab1(t, r, nil)
	r.notify("claude/userPromptSubmit", map[string]any{"tab": "t1", "session": "s1"})
	r.notify("tab/changed", map[string]any{"tab": map[string]any{"id": "t1", "number": 1, "name": "api", "session": "s1b", "project": "InOut"}})
	r.notify("claude/sessionStart", map[string]any{"tab": "t1", "session": "s1b", "source": "clear", "cwd": "/work"})
	p.until("the new session", func(s pane.Snapshot) bool {
		return s.Session == "s1b" && len(s.Decisions) == 1 && s.Decisions[0].ToldAt == ""
	})
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1b"})
	p.until("sent", func(s pane.Snapshot) bool { return s.Notice == "Sent 1 answer. Claude reads it now." })
	got := waitDelivers(t, r, 1)[0]
	if text, _ := got["text"].(string); got["session"] != "s1b" || !strings.Contains(text, "d1") {
		t.Errorf("claude/deliver %v", got)
	}
}

// heldSender is a delivery that waits until the test lets it go, so a
// second action is applied while the first is on its way.
type heldSender struct {
	mu    sync.Mutex
	calls [][]string // the ids of each Send: answered, then overruled with a "!"
	go_   chan struct{}
}

func (s *heldSender) Send(tab, session string, answered, asked, overruled []*store.Decision) (bool, bool, error) {
	var ids []string
	for _, d := range answered {
		ids = append(ids, d.ID)
	}
	for _, d := range overruled {
		ids = append(ids, d.ID+"!")
	}
	s.mu.Lock()
	s.calls = append(s.calls, ids)
	s.mu.Unlock()
	<-s.go_
	return false, false, nil
}

func (s *heldSender) Withdrawn(tab, session string, d *store.Decision) (bool, error) {
	return false, nil
}

func (s *heldSender) sent() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.calls...)
}

// heldRig is the panes on their own with a stand-in delivery, over a store
// in a temporary root.
func heldRig(t *testing.T) (*panes, *paneRig, *heldSender, *store.Store) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "decisions")
	st := store.Open(filepath.Join(root, repo))
	snd := &heldSender{go_: make(chan struct{})}
	w := twoTabWorld
	w.step = func(string, string) int { return 2 }
	w.title = func(string, string) string { return "" }
	dir := shortDir(t)
	h, err := listenPanes(dir, func() world { return w }, newStepKeeper(threshold.NewSteps(dir), &fakeHost{}, func() map[string]tabRecord { return w.tabs }, func() {}), &fakeHost{}, paneDeps{root: root, lock: &sync.Mutex{}, sender: snd})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(snd.go_); h.Close() })
	return h, &paneRig{t: t, dir: dir}, snd, st
}

func TestASecondSendWhileTheFirstIsOnItsWayFindsNothing(t *testing.T) {
	h, r, snd, st := heldRig(t)
	for _, title := range []string{"Where the config lives", "Cache place"} {
		d := choice(title, "s1", readyWith(1))
		if err := st.Add(&d); err != nil {
			t.Fatal(err)
		}
	}
	h.Focus("w1", "t1")
	p := r.connect("w1")
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	waitFor(t, "the first send", func() bool { return len(snd.sent()) == 1 })
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	p.until("nothing", func(s pane.Snapshot) bool { return s.Notice == "Nothing to send." })
	eq(t, "sends", snd.sent(), [][]string{{"d1", "d2"}})
}

func TestSendWhileAnOverruleOfTheSameSessionIsOnItsWayLeavesItOut(t *testing.T) {
	h, r, snd, st := heldRig(t)
	ready := choice("Where the config lives", "s1", readyWith(1))
	taken := call("Kept one docked panel", "s1")
	for _, d := range []*store.Decision{&ready, &taken} {
		if err := st.Add(d); err != nil {
			t.Fatal(err)
		}
	}
	h.Focus("w1", "t1")
	p := r.connect("w1")
	p.act(pane.Action{Do: "overrule", Folder: st.Dir(), ID: "d2", Option: 2})
	waitFor(t, "the overrule's send", func() bool { return len(snd.sent()) == 1 })
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	waitFor(t, "the s", func() bool { return len(snd.sent()) == 2 })
	eq(t, "sends", snd.sent(), [][]string{{"d2!"}, {"d1"}})
}

func TestAPaneThatComesBackListsCallsFromTheNewestLook(t *testing.T) {
	h, r := standalone(t, twoTabWorld)
	h.mu.Lock()
	h.since["w1"] = time.Now().Add(-time.Hour)
	h.mu.Unlock()
	p := r.connect("w1")
	p.until("hello", func(pane.Snapshot) bool { return true })
	h.mu.Lock()
	_, kept := h.since["w1"]
	h.mu.Unlock()
	eq(t, "cleared on hello", kept, false)
	h.mu.Lock()
	h.since["w1"] = time.Now()
	h.mu.Unlock()
	p.c.Close()
	waitFor(t, "cleared on drop", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, kept := h.since["w1"]
		return !kept
	})
}

// p parks a decision through serve, and p again brings it back.
func TestParkingThroughServe(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, choice("Where the config lives", "s1", nil))
	r.add(repo, choice("Sent already", "s1", func(d *store.Decision) { readyWith(1)(d); d.State = "sent" }))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "park", Folder: r.folder(), ID: "d1"})
	p.until("the park notice", func(s pane.Snapshot) bool {
		return s.Notice == "Parked d1. It no longer counts as waiting; p on it again brings it back."
	})
	if d := r.read("d1"); d.State != "parked" || d.ParkedReason != "Not needed" || d.ParkedAt == "" {
		t.Errorf("d1 %s %q %q", d.State, d.ParkedReason, d.ParkedAt)
	}
	p.act(pane.Action{Do: "park", Folder: r.folder(), ID: "d1"})
	p.until("the unpark notice", func(s pane.Snapshot) bool {
		return s.Notice == "Unparked d1. It waits for you again."
	})
	if d := r.read("d1"); d.State != "open" || d.ParkedReason != "" {
		t.Errorf("d1 %s %q", d.State, d.ParkedReason)
	}
	p.act(pane.Action{Do: "park", Folder: r.folder(), ID: "d2"})
	p.until("refused", func(s pane.Snapshot) bool {
		return s.Notice == "Couldn't park that: d2 is already sent, so it can't be parked."
	})
}

func TestAskAndOverruleNoticesCountAWatchingClaudeAsHeard(t *testing.T) {
	tab := tabRecord{ID: "t3", Number: 3}
	eq(t, "ask watching", askNotice("d1", tab, false, true), "Asked Claude about d1 in tab 3.")
	eq(t, "ask watching, idle", askNotice("d1", tab, true, true), "Asked Claude about d1 in tab 3.")
	eq(t, "ask idle", askNotice("d1", tab, true, false), "Asked about d1. It goes with your next message in tab 3.")
	eq(t, "ask working", askNotice("d1", tab, false, false), "Asked about d1. Claude hears at once.")
	eq(t, "overrule watching", overruleNotice("d2", tab, true, true), "Overruled d2. Sent to tab 3.")
	eq(t, "overrule idle", overruleNotice("d2", tab, true, false), "Overruled d2. It goes with your next message in tab 3.")
	eq(t, "overrule working", overruleNotice("d2", tab, false, false), "Overruled d2. Claude hears at once.")
}

func TestSendOnATabWithNoClaudeSaysSo(t *testing.T) {
	st := &stateOf{state: "idle"}
	r := startServeWith(t, `[{"id":"t1","number":1,"name":"api","session":"s1","project":"InOut"},{"id":"t3","number":3,"name":"shell","project":"InOut"}]`, st.answer)
	r.add(repo, choice("Where the config lives", "s1", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	refs := []pane.Ref{{Folder: r.folder(), ID: "d1"}}
	p.act(pane.Action{Do: "send", Tab: "t3", Session: "", Decisions: refs})
	p.until("no Claude", func(s pane.Snapshot) bool {
		return s.Notice == "This tab has no Claude session, so there's nowhere to send."
	})
	eq(t, "deliveries", len(delivers(t, r)), 0)
}

// The overlay's s holds the answers for five seconds before they go, u
// undoes the newest hold, and enter opens a decision in the docked pane.

// holdClock is a clock whose timers fire when the test says.
type holdClock struct {
	mu    sync.Mutex
	funcs []func()
	after time.Duration // how far the test has moved time on
}

type holdStop struct{}

func (holdStop) Stop() bool { return true }

func (c *holdClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC).Add(c.after)
}

// advance moves the clock on without firing anything.
func (c *holdClock) advance(d time.Duration) {
	c.mu.Lock()
	c.after += d
	c.mu.Unlock()
}
func (c *holdClock) AfterFunc(d time.Duration, f func()) deliver.Stopper {
	c.mu.Lock()
	c.funcs = append(c.funcs, f)
	c.mu.Unlock()
	return holdStop{}
}

// fire runs the i-th timer, as its time being up would.
func (c *holdClock) fire(i int) {
	c.mu.Lock()
	f := c.funcs[i]
	c.mu.Unlock()
	f()
}

// sentSender records each Send and returns at once.
type sentSender struct {
	mu        sync.Mutex
	calls     []sentCall
	withdrawn []sentCall
	err       error // what each Send and Withdrawn returns
	// moved is run by the next Send, which then finds its decisions have moved.
	moved func()
}

type sentCall struct {
	tab, session string
	ids          []string
}

func (s *sentSender) Send(tab, session string, answered, asked, overruled []*store.Decision) (bool, bool, error) {
	var ids []string
	for _, d := range answered {
		ids = append(ids, d.ID)
	}
	for _, d := range asked {
		ids = append(ids, d.ID+"?")
	}
	for _, d := range overruled {
		ids = append(ids, d.ID+"!")
	}
	if f := s.moved; f != nil {
		s.moved = nil
		f()
		return false, false, fmt.Errorf("d1 %w", deliver.ErrMoved)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, sentCall{tab, session, ids})
	return false, false, s.err
}

func (s *sentSender) Withdrawn(tab, session string, d *store.Decision) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.withdrawn = append(s.withdrawn, sentCall{tab, session, []string{d.ID}})
	return false, s.err
}

// withdrawals is every Withdrawn, its decision's id in ids.
func (s *sentSender) withdrawals() []sentCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sentCall(nil), s.withdrawn...)
}

func (s *sentSender) fail(err error) {
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
}

func (s *sentSender) sent() []sentCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sentCall(nil), s.calls...)
}

// openHost is InOut answering tab/open with tab t9 and recording every
// call.
type openHost struct{ fakeHost }

func (h *openHost) Call(method string, params, result any) error {
	if err := h.fakeHost.Call(method, params, nil); err != nil {
		return err
	}
	if method == "tab/open" && result != nil {
		return json.Unmarshal([]byte(`{"tab":"t9"}`), result)
	}
	return nil
}

type holdRigT struct {
	h     *panes
	r     *paneRig
	snd   *sentSender
	st    *store.Store
	clock *holdClock
	host  *openHost
	holds *deliver.Holds
	home  string

	tabsMu sync.Mutex
	tabs   map[string]tabRecord // what InOut has, as serve asks for it
}

// setTabs is InOut's tabs changing: one closing, or a session opening in
// one.
func (x *holdRigT) setTabs(tabs map[string]tabRecord) {
	x.tabsMu.Lock()
	x.tabs = tabs
	x.tabsMu.Unlock()
}

// transcript puts session's conversation under the rig's home, so it can
// be reopened.
func (x *holdRigT) transcript(session string) string {
	x.r.t.Helper()
	cwd := x.r.t.TempDir()
	dir := filepath.Join(x.home, "projects", "-work-app")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		x.r.t.Fatal(err)
	}
	line := `{"type":"user","cwd":"` + cwd + `","sessionId":"` + session + `","message":{"role":"user","content":"hi"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, session+".jsonl"), []byte(line), 0o600); err != nil {
		x.r.t.Fatal(err)
	}
	return cwd
}

// holdRig is the panes on their own with holds on a test clock, over a
// store in a temporary root, on twoTabWorld.
func holdRig(t *testing.T) *holdRigT {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, "decisions")
	st := store.Open(filepath.Join(root, repo))
	if err := os.MkdirAll(st.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	x := &holdRigT{st: st, snd: &sentSender{}, clock: &holdClock{}, host: &openHost{}, home: home, tabs: twoTabWorld.tabs}
	x.holds = deliver.NewHolds(x.clock, deliver.HoldFor, nil)
	w := twoTabWorld
	w.step = func(string, string) int { return 2 }
	w.title = func(string, string) string { return "" }
	dir := shortDir(t)
	h, err := listenPanes(dir, func() world { return w }, newStepKeeper(threshold.NewSteps(dir), x.host, func() map[string]tabRecord { return w.tabs }, func() {}), x.host,
		paneDeps{root: root, lock: &sync.Mutex{}, sender: x.snd, holds: x.holds, projects: filepath.Join(home, "projects"),
			tabs: func() map[string]tabRecord {
				x.tabsMu.Lock()
				defer x.tabsMu.Unlock()
				return x.tabs
			}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	x.h, x.r = h, &paneRig{t: t, dir: dir}
	return x
}

func (x *holdRigT) add(d store.Decision) {
	x.r.t.Helper()
	if err := x.st.Add(&d); err != nil {
		x.r.t.Fatal(err)
	}
}

// overlay is the decisions tab, with the user on tab 1.
func (x *holdRigT) overlay() *testPane {
	x.h.Focus("w1", "t1")
	x.h.Shown(tabSpace, "w1", "t1", "", "", "")
	return x.r.connectAs(pane.Hello{Mode: "tab"})
}

func (x *holdRigT) claims() int {
	x.h.mu.Lock()
	defer x.h.mu.Unlock()
	return len(x.h.sending)
}

func (x *holdRigT) notice(window string) string {
	x.h.mu.Lock()
	defer x.h.mu.Unlock()
	return x.h.notices[window].text
}

func (x *holdRigT) running(n int) {
	x.r.t.Helper()
	waitFor(x.r.t, fmt.Sprintf("%d holds", n), func() bool { return len(x.holds.Running()) == n })
}

func TestOverlaySendHoldsThenSends(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	hd := x.holds.Running()[0]
	eq(t, "owner", hd.Owner, "t1")
	eq(t, "ids", hd.IDs, []string{"d1"})
	eq(t, "sent before the time is up", len(x.snd.sent()), 0)
	eq(t, "notice during the hold", x.notice(tabKey), "")
	eq(t, "claims during the hold", x.claims(), 1)
	x.clock.fire(0)
	eq(t, "sends", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}})
	eq(t, "claims after", x.claims(), 0)
	o.until("sent", func(s pane.Snapshot) bool { return s.Notice == "Sent 1 answer. Claude reads it now." })
}

func TestDockedSendStillSendsAtOnce(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	x.h.Focus("w1", "t1")
	p := x.r.connect("w1")
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	waitFor(t, "the send", func() bool { return len(x.snd.sent()) == 1 })
	eq(t, "holds", len(x.holds.Running()), 0)
	p.until("sent", func(s pane.Snapshot) bool { return s.Notice == "Sent 1 answer. Claude reads it now." })
}

func TestSecondSendDuringHoldSendsNothing(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	o.until("nothing", func(s pane.Snapshot) bool { return s.Notice == "Nothing to send in tab 1." })
	eq(t, "holds", len(x.holds.Running()), 1)
}

func TestUndoPutsItBack(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	o.act(pane.Action{Do: "undo"})
	o.until("put back", func(s pane.Snapshot) bool { return s.Notice == "Put back d1. It hasn't been sent." })
	eq(t, "holds", len(x.holds.Running()), 0)
	eq(t, "claims", x.claims(), 0)
	x.clock.fire(0)
	eq(t, "sends", len(x.snd.sent()), 0)
	d, err := x.st.Read("d1")
	if err != nil || d.State != "open" || d.TakenBack == nil {
		t.Fatalf("d1 %+v %v", d, err)
	}

	// Several. d1 waits for the user again, so it isn't one of them.
	for _, title := range []string{"Cache place", "Cache size", "Cache name"} {
		x.add(choice(title, "s1", readyWith(2)))
	}
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	o.act(pane.Action{Do: "undo"})
	o.until("put back 3", func(s pane.Snapshot) bool { return s.Notice == "Put back 3 answers. They haven't been sent." })
}

func TestUndoTooLate(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	x.clock.fire(0)
	o.act(pane.Action{Do: "undo"})
	o.until("too late", func(s pane.Snapshot) bool { return s.Notice == "Too late: d1 has gone to tab 1." })

	// The stand-in sender leaves d1 ready, so it goes again with these two.
	for _, title := range []string{"Cache place", "Cache size"} {
		x.add(choice(title, "s1", readyWith(2)))
	}
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	x.clock.fire(1)
	o.act(pane.Action{Do: "undo"})
	o.until("too late 3", func(s pane.Snapshot) bool { return s.Notice == "Too late: 3 answers have gone to tab 1." })
}

func TestUndoNothing(t *testing.T) {
	x := holdRig(t)
	o := x.overlay()
	o.act(pane.Action{Do: "undo"})
	o.until("nothing", func(s pane.Snapshot) bool { return s.Notice == "Nothing to undo." })
}

func TestNothingToSendSaysWhatIsLeft(t *testing.T) {
	x := holdRig(t)
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	o.until("nothing at all", func(s pane.Snapshot) bool { return s.Notice == "Nothing to send in tab 1." })
	x.add(choice("Where the config lives", "s1", nil))
	x.add(choice("Cache place", "s1", nil))
	x.add(choice("Cache size", "s1", func(d *store.Decision) { d.State = "clarity-check" }))
	x.add(choice("Another session's", "s2", nil))
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	o.until("what is left", func(s pane.Snapshot) bool {
		return s.Notice == "Nothing to send in tab 1: 2 still need an answer, 1 being checked."
	})
	x.add(choice("Closed one", "s-closed", nil))
	o.act(pane.Action{Do: "send", Session: "s-closed"})
	o.until("closed", func(s pane.Snapshot) bool {
		return s.Notice == "Nothing to send in that session: 1 still needs an answer."
	})
	eq(t, "holds", len(x.holds.Running()), 0)
}

func TestOverlaySendOnClosedSessionHoldsThenReopens(t *testing.T) {
	x := holdRig(t)
	cwd := t.TempDir()
	dir := filepath.Join(x.home, "projects", "-work-app")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","cwd":"` + cwd + `","sessionId":"s-closed","message":{"role":"user","content":"hi"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "s-closed.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	x.add(choice("Where the cache lives", "s-closed", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Session: "s-closed"})
	x.running(1)
	hd := x.holds.Running()[0]
	eq(t, "hold tab", hd.Tab, "")
	eq(t, "tab/open before the time is up", len(x.host.with("tab/open", "")), 0)
	x.clock.fire(0)
	o.until("opening", func(s pane.Snapshot) bool {
		return s.Notice == "Opening d1's session in a new tab. The answer goes to it when it starts."
	})
	waitFor(t, "tab/open", func() bool { return len(x.host.with("tab/open", "")) == 1 })
	if o := x.host.with("tab/open", "")[0]; o["resume"] != "s-closed" || o["cwd"] != cwd {
		t.Errorf("tab/open %v", o)
	}
}

func TestOpenShowsTheDecisionInThePane(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	x.h.Focus("w2", "t2")
	x.h.Focus("w1", "t1")
	o := x.overlay()
	o.act(pane.Action{Do: "open", Folder: x.st.Dir(), ID: "d1"})
	waitFor(t, "panel/show", func() bool { return len(x.host.with("panel/show", "")) == 1 })
	x.h.mu.Lock()
	eq(t, "views", x.h.views, map[string]string{"w1": "decision:" + x.st.Dir() + "/d1"})
	x.h.mu.Unlock()
	eq(t, "panel/show", x.host.with("panel/show", "")[0], map[string]any{"panel": "decisions", "focus": true})

	// The window last focused, though it isn't the first one on its tab.
	y := holdRig(t)
	y.add(choice("Where the config lives", "s1", nil))
	y.h.Focus("w2", "t2")
	y.h.Focus("w3", "t2")
	o = y.r.connectAs(pane.Hello{Mode: "tab"})
	o.act(pane.Action{Do: "open", Folder: y.st.Dir(), ID: "d1"})
	waitFor(t, "panel/show", func() bool { return len(y.host.with("panel/show", "")) == 1 })
	y.h.mu.Lock()
	eq(t, "views", y.h.views, map[string]string{"w3": "decision:" + y.st.Dir() + "/d1"})
	y.h.mu.Unlock()
}

// When a hold's time is up, where the session is now and whether each
// answer is still ready are looked at again.

func TestHeldSendToATabClosedMeanwhileReopensIt(t *testing.T) {
	x := holdRig(t)
	cwd := x.transcript("s1")
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	x.setTabs(map[string]tabRecord{"t2": twoTabWorld.tabs["t2"]})
	x.clock.fire(0)
	waitFor(t, "tab/open", func() bool { return len(x.host.with("tab/open", "")) == 1 })
	if got := x.host.with("tab/open", "")[0]; got["resume"] != "s1" || got["cwd"] != cwd {
		t.Errorf("tab/open %v", got)
	}
	eq(t, "sends to the closed tab", len(x.snd.sent()), 0)
	o.act(pane.Action{Do: "undo"})
	o.until("too late", func(s pane.Snapshot) bool { return s.Notice == "Too late: d1 has gone to a new tab." })
}

func TestHeldSendToASessionReopenedMeanwhileGoesToItsTab(t *testing.T) {
	x := holdRig(t)
	x.transcript("s-closed")
	x.add(choice("Where the cache lives", "s-closed", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Session: "s-closed"})
	x.running(1)
	tabs := map[string]tabRecord{"t9": {ID: "t9", Number: 9, Name: "resumed", Session: "s-closed"}}
	for id, tr := range twoTabWorld.tabs {
		tabs[id] = tr
	}
	x.setTabs(tabs)
	x.clock.fire(0)
	waitFor(t, "the send", func() bool { return len(x.snd.sent()) == 1 })
	eq(t, "sends", x.snd.sent(), []sentCall{{"t9", "s-closed", []string{"d1"}}})
	eq(t, "tab/open", len(x.host.with("tab/open", "")), 0)
	o.act(pane.Action{Do: "undo"})
	o.until("too late", func(s pane.Snapshot) bool { return s.Notice == "Too late: d1 has gone to tab 9." })
}

func TestHeldSendLeavesOutWhatChangedMeanwhile(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	x.add(choice("Cache place", "s1", readyWith(2)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	withdraw := func(id string) {
		d, err := x.st.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		d.State = "withdrawn"
		if err := x.st.Write(d); err != nil {
			t.Fatal(err)
		}
	}
	withdraw("d1")
	x.clock.fire(0)
	waitFor(t, "the send", func() bool { return len(x.snd.sent()) == 1 })
	eq(t, "sends", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d2"}}})
	waitFor(t, "claims let go", func() bool { return x.claims() == 0 })

	// Every one changed: nothing goes.
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	withdraw("d2")
	x.clock.fire(1)
	o.until("nothing sent", func(s pane.Snapshot) bool { return s.Notice == "Nothing sent: d2 changed while it was held." })
	eq(t, "sends", len(x.snd.sent()), 1)
	eq(t, "claims", x.claims(), 0)
	o.act(pane.Action{Do: "undo"})
	o.until("nothing to undo", func(s pane.Snapshot) bool { return s.Notice == "Nothing to undo." })
}

// u after a hold fired says it went only when it did, and for 30 seconds.
func TestUndoAfterAFailedSendHasNothingToUndo(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	x.snd.fail(errString("InOut refused"))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	x.clock.fire(0)
	o.until("couldn't send", func(s pane.Snapshot) bool { return s.Notice == "Couldn't send: InOut refused." })
	o.act(pane.Action{Do: "undo"})
	o.until("nothing to undo", func(s pane.Snapshot) bool { return s.Notice == "Nothing to undo." })
}

func TestUndoAfterAFailedReopenHasNothingToUndo(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the cache lives", "s-closed", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Session: "s-closed"})
	x.running(1)
	x.clock.fire(0)
	o.until("can't reopen", func(s pane.Snapshot) bool { return strings.Contains(s.Notice, "can't be reopened") })
	o.act(pane.Action{Do: "undo"})
	o.until("nothing to undo", func(s pane.Snapshot) bool { return s.Notice == "Nothing to undo." })
}

func TestUndoLongAfterASendHasNothingToUndo(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	x.clock.advance(deliver.HoldFor)
	x.clock.fire(0)
	x.clock.advance(deliver.FiredFor + time.Second)
	o.act(pane.Action{Do: "undo"})
	o.until("nothing to undo", func(s pane.Snapshot) bool { return s.Notice == "Nothing to undo." })
}

// The hold is in serve, so closing the overlay leaves it running: it still
// sends, and an overlay opened again inside the window shows it and can
// undo it.
func TestHoldSurvivesTheOverlayClosing(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	o.c.Close()
	x.clock.fire(0)
	eq(t, "sends", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}})

	x.add(choice("Cache place", "s1", readyWith(2)))
	o = x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	o.c.Close()
	again := x.overlay()
	again.until("the hold", func(s pane.Snapshot) bool {
		return s.Overlay != nil && len(s.Overlay.Holds) == 1 && s.Overlay.Holds[0].ID == "h2"
	})
	again.act(pane.Action{Do: "undo"})
	again.until("put back", func(s pane.Snapshot) bool { return strings.HasPrefix(s.Notice, "Put back ") })
	eq(t, "holds", len(x.holds.Running()), 0)
	x.clock.fire(1)
	eq(t, "sends", len(x.snd.sent()), 1)
}

// Serve restarting during a hold loses the timer, so the next one puts the
// answer back to waiting, as u does. One that went, one answered again since and
// one only saved are left alone.
func TestRestartDuringAHoldPutsTheAnswerBack(t *testing.T) {
	x := holdRig(t)
	dir := t.TempDir()
	x.h.deps.held = heldFileIn(dir)
	for _, title := range []string{"Typed", "Goes", "Answered since", "Taken back by u"} {
		x.add(choice(title, "s1", nil))
	}
	x.add(choice("Only saved", "s1", readyWith(1)))
	x.h.Focus("w1", "t1")
	send := func(id string) {
		x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: id, Text: "my words", Session: "s1"})
	}
	for _, id := range []string{"d1", "d2", "d3", "d4"} {
		send(id)
	}
	x.running(4)
	x.clock.fire(1)
	waitFor(t, "d2 to go", func() bool { return len(x.snd.sent()) == 1 && x.claims() == 3 })
	newest, _ := x.holds.Newest()
	x.h.apply("w1", pane.Action{Do: "strip-undo", ID: newest.ID, Session: "s1"})
	d3 := x.read("d3")
	d3.Answer.AnsweredAt = "2030-01-01T00:00:00.000Z"
	if err := x.st.Write(d3); err != nil {
		t.Fatal(err)
	}

	heldFileIn(dir).putBackAll(filepath.Dir(x.st.Dir()))
	d1 := x.read("d1")
	if d1.State != "open" || d1.Answer != nil || d1.TakenBack == nil || !waitsForUser(d1) {
		t.Errorf("d1 %+v", d1)
	}
	if b, _ := os.ReadFile(filepath.Join(x.st.Dir(), "d1.draft.json")); !strings.Contains(string(b), "my words") {
		t.Errorf("d1's draft %q", b)
	}
	for _, id := range []string{"d2", "d3", "d5"} {
		if d := x.read(id); d.State != "ready" || d.TakenBack != nil {
			t.Errorf("%s %+v", id, d)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "held.json")); !os.IsNotExist(err) {
		t.Error("still kept", err)
	}
	// The old serve's timer, going off late, sends nothing.
	x.clock.fire(0)
	eq(t, "sent", len(x.snd.sent()), 1)
}

// The same with serve itself: stopped in the middle of the countdown, and
// started again on the same folders.
func TestServeStoppedDuringAHoldPutsTheAnswerBack(t *testing.T) {
	r := startServeWith(t, twoTabs, nil)
	r.add(repo, choice("Where it lives", "s1", nil))
	r.notify("window/focus", map[string]any{"window": "w1", "tab": "t1"})
	p := r.connectAs(pane.Hello{Mode: "strip", Window: "w1"})
	p.until("the decision", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
	p.act(pane.Action{Do: "strip-answer", Folder: r.folder(), ID: "d1", Option: 2, Session: "s1"})
	p.until("held", func(s pane.Snapshot) bool { return len(s.StripHolds) == 1 })
	r.close()
	eq(t, "stopped", r.read("d1").State, "ready")

	again := startServeIn(t, r.home, r.dir, twoTabs, nil)
	waitFor(t, "d1 to wait again", func() bool { return again.read("d1").State == "open" })
	if d := again.read("d1"); d.TakenBack == nil || *d.TakenBack.Option != 2 {
		t.Errorf("%+v", d)
	}
	eq(t, "deliveries", len(delivers(t, r))+len(delivers(t, again)), 0)
}

// /clear in the middle of the countdown moves the decision to the new session,
// and the answer goes there, whichever of InOut's words on it have come when its
// time is up: the tab on no session, then the start and the tab on the new one,
// in either order.
func TestClearDuringAHoldSendsToTheNewSession(t *testing.T) {
	type step = string
	const blank, start, moved = "blank", "start", "moved"
	for _, order := range [][]step{{blank, start, moved}, {blank, moved, start}} {
		for at := 0; at <= len(order); at++ {
			x := holdRig(t)
			x.h.build = x.world
			x.transcript("s1")
			x.transcript("s9")
			x.add(choice("Where it lives", "s1", nil))
			x.add(choice("Saved", "s1", readyWith(1)))
			x.h.Focus("w1", "t1")
			x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2})
			x.h.apply("w1", pane.Action{Do: "strip-send", Tab: "t1", Session: "s1", Decisions: []pane.Ref{{Folder: x.st.Dir(), ID: "d2"}}})
			x.running(2)
			tabOn := func(session string) {
				tabs := map[string]tabRecord{}
				for id, tab := range twoTabWorld.tabs {
					if id == "t1" {
						tab.Session = session
					}
					tabs[id] = tab
				}
				x.setTabs(tabs)
				x.h.TabOn("t1")
			}
			do := map[step]func(){
				blank: func() { tabOn("") },
				moved: func() { tabOn("s9") },
				start: func() {
					x.h.locked(func() { x.h.carryEverywhere("s1", "s9", "t1") })
					x.h.SessionStarted("t1", "s9")
				},
			}
			for _, s := range order[:at] {
				do[s]()
			}
			done := make(chan struct{})
			go func() { x.clock.fire(0); x.clock.fire(1); close(done) }()
			if at > 0 { // before any word of it, it goes to the session there is
				time.Sleep(50 * time.Millisecond)
			} else {
				<-done
			}
			for _, s := range order[at:] {
				do[s]()
			}
			<-done
			session := "s9"
			if at == 0 {
				session = "s1"
			}
			eq(t, fmt.Sprint(order, at), x.snd.sent(), []sentCall{{"t1", session, []string{"d1"}}, {"t1", session, []string{"d2"}}})
			eq(t, "new tabs", len(x.host.with("tab/open", "")), 0)
			eq(t, "claims", x.claims(), 0)
		}
	}
}

// Moved with its decision, a hold is undone from the new session's strip, and by
// a u pressed just before the strip had heard.
func TestUndoAfterClearDuringAHold(t *testing.T) {
	for _, from := range []string{"s9", "s1"} {
		x := holdRig(t)
		x.add(choice("Where it lives", "s1", nil))
		x.h.Focus("w1", "t1")
		x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2})
		x.running(1)
		x.h.locked(func() { x.h.carryEverywhere("s1", "s9", "t1") })
		x.h.SessionStarted("t1", "s9")
		hd, _ := x.holds.Newest()
		eq(t, "the hold's session", hd.Session, "s9")
		x.h.apply("w1", pane.Action{Do: "strip-undo", ID: hd.ID, Session: from})
		eq(t, "from "+from, x.read("d1").State, "open")
	}
}

// Resuming a conversation can move only some of a hold's decisions. Each goes to
// its own session: never to a tab that is on another.
func TestAHoldSplitByAResume(t *testing.T) {
	x := holdRig(t)
	x.transcript("s1")
	x.add(choice("Moves", "s1", readyWith(1)))
	x.add(choice("Stays", "s1", readyWith(1)))
	o := x.overlay()
	o.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	x.running(1)
	d := x.read("d1")
	d.Session = "s9"
	if err := x.st.Write(d); err != nil {
		t.Fatal(err)
	}
	tabs := map[string]tabRecord{"t1": twoTabWorld.tabs["t1"]}
	one := tabs["t1"]
	one.Session = "s9"
	tabs["t1"] = one
	x.setTabs(tabs)
	x.h.SessionStarted("t1", "s9")
	x.clock.fire(0)
	eq(t, "sent", x.snd.sent(), []sentCall{{"t1", "s9", []string{"d1"}}})
	waitFor(t, "s1 to be reopened for the other", func() bool { return len(x.host.with("tab/open", "")) == 1 })
}

// The same through serve, with InOut's own events for /clear.
func TestServeSendsAHeldAnswerAfterClear(t *testing.T) {
	r := startServeWith(t, twoTabs, nil)
	r.add(repo, choice("Where it lives", "s1", nil))
	r.notify("claude/sessionStart", map[string]any{"tab": "t1", "session": "s1", "source": "startup"})
	r.notify("window/focus", map[string]any{"window": "w1", "tab": "t1"})
	p := r.connectAs(pane.Hello{Mode: "strip", Window: "w1"})
	p.until("the decision", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
	p.act(pane.Action{Do: "strip-answer", Folder: r.folder(), ID: "d1", Option: 2, Session: "s1"})
	p.until("held", func(s pane.Snapshot) bool { return len(s.StripHolds) == 1 })
	// The time is up while the tab is on no session.
	tab := func(session string) {
		r.notify("tab/changed", map[string]any{"tab": map[string]any{"id": "t1", "number": 1, "session": session}})
	}
	time.Sleep(3 * time.Second)
	tab("")
	time.Sleep(3 * time.Second)
	eq(t, "sent while it's cleared", len(delivers(t, r)), 0)
	r.notify("claude/sessionStart", map[string]any{"tab": "t1", "session": "s9", "source": "clear"})
	tab("s9")
	for end := time.Now().Add(20 * time.Second); len(delivers(t, r)) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not sent after 20s")
		}
	}
	got := delivers(t, r)[0]
	eq(t, "tab", got["tab"], any("t1"))
	eq(t, "session", got["session"], any("s9"))
	eq(t, "new tabs", len(hostCalls(t, r, "tab/open")), 0)
}

// A file of what was held that can't be read is kept aside, not lost.
func TestAnUnreadableHeldFileIsKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "held.json")
	if err := os.WriteFile(path, []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	heldFileIn(dir).putBackAll(t.TempDir())
	if b, _ := os.ReadFile(path + ".bad"); string(b) != "{half" {
		t.Errorf("kept %q", b)
	}
}

// Stopped between saving an answer and knowing its time, it's put back too.
func TestRestartJustAfterSavingPutsTheAnswerBack(t *testing.T) {
	x := holdRig(t)
	dir := t.TempDir()
	x.add(choice("Where it lives", "s1", readyWith(1)))
	x.add(choice("Not saved yet", "s1", nil))
	x.add(choice("Only the one before", "s1", readyWith(1)))
	f := heldFileIn(dir)
	f.saving(x.st.Dir()+"/d1", "2020-01-01T00:00:00.000Z")
	f.saving(x.st.Dir()+"/d2", "")
	f.saving(x.st.Dir()+"/d3", x.read("d3").Answer.AnsweredAt)
	heldFileIn(dir).putBackAll(filepath.Dir(x.st.Dir()))
	eq(t, "d1", x.read("d1").State, "open")
	if d := x.read("d2"); d.State != "open" || d.TakenBack != nil {
		t.Errorf("d2 %+v", d)
	}
	eq(t, "d3, saved before and not held", x.read("d3").State, "ready")
}

// tab1On is InOut saying tab 1 is on session, "" for none.
func (x *holdRigT) tab1On(session string) {
	tabs := map[string]tabRecord{}
	for id, tab := range twoTabWorld.tabs {
		if id == "t1" {
			tab.Session = session
		}
		tabs[id] = tab
	}
	x.setTabs(tabs)
	x.h.TabOn("t1")
}

// While an answer waits for /clear to be done, or one is to be marked not
// needed, u still takes it back.
func TestUndoWhileWaitingForClear(t *testing.T) {
	for _, do := range []string{"strip-answer", "withdraw"} {
		x := holdRig(t)
		x.add(choice("Where it lives", "s1", nil))
		x.h.Focus("w1", "t1")
		a := pane.Action{Do: do, Folder: x.st.Dir(), ID: "d1"}
		if do == "strip-answer" {
			a.Option = 2
		}
		x.h.apply("w1", a)
		x.running(1)
		hd, _ := x.holds.Newest()
		x.tab1On("")
		done := make(chan struct{})
		go func() { x.clock.fire(0); close(done) }()
		time.Sleep(50 * time.Millisecond)
		x.h.apply("w1", pane.Action{Do: "strip-undo", ID: hd.ID, Session: "s1"})
		if n := x.notice("w1"); !strings.HasPrefix(n, "Put back d1.") {
			t.Errorf("%s: %q", do, n)
		}
		x.tab1On("s1")
		<-done
		eq(t, do, x.read("d1").State, "open")
		eq(t, "sent", len(x.snd.sent())+len(x.snd.withdrawals()), 0)
	}
}

// /clear landing after the hold's time was up, but before its answer is read,
// still opens no other tab.
func TestClearJustAsTheTimeIsUp(t *testing.T) {
	x := holdRig(t)
	x.transcript("s1")
	x.transcript("s9")
	x.add(choice("Where it lives", "s1", nil))
	x.h.Focus("w1", "t1")
	x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	done := make(chan struct{})
	x.h.deps.lock.Lock()
	go func() { x.clock.fire(0); close(done) }()
	x.running(0)
	x.tab1On("")
	x.h.deps.lock.Unlock()
	time.Sleep(50 * time.Millisecond)
	x.h.locked(func() { x.h.carryEverywhere("s1", "s9", "t1") })
	time.Sleep(50 * time.Millisecond)
	x.h.SessionStarted("t1", "s9")
	<-done
	eq(t, "sent", x.snd.sent(), []sentCall{{"t1", "s9", []string{"d1"}}})
	eq(t, "new tabs", len(x.host.with("tab/open", "")), 0)
}

// Answered while the tab is on no session, the hold is that tab's, so it moves
// to the new session with its decision.
func TestAnsweredDuringClear(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where it lives", "s1", nil))
	x.h.Focus("w1", "t1")
	x.tab1On("")
	x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	x.h.locked(func() { x.h.carryEverywhere("s1", "s9", "t1") })
	x.h.SessionStarted("t1", "s9")
	hd, _ := x.holds.Newest()
	eq(t, "tab and session", hd.Tab+" "+hd.Session, "t1 s9")
}

// A Claude started in a tab's float isn't the tab's own session. While the tab's
// is between two, InOut has the float's as the tab's, and an answer whose time is
// up then still waits rather than opening another tab.
func TestAFloatsSessionIsNotTheTabs(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	r.transcript("s1", t.TempDir())
	r.add(repo, choice("Where it lives", "s1", nil))
	r.notify("window/focus", map[string]any{"window": "w1", "tab": "t1"})
	p := r.connectAs(pane.Hello{Mode: "strip", Window: "w1"})
	p.until("the decision", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
	p.act(pane.Action{Do: "strip-answer", Folder: r.folder(), ID: "d1", Option: 2, Session: "s1"})
	p.until("held", func(s pane.Snapshot) bool { return len(s.StripHolds) == 1 })
	tab := func(session string) {
		r.notify("tab/changed", map[string]any{"tab": map[string]any{"id": "t1", "number": 1, "session": session}})
	}
	r.notify("claude/sessionStart", map[string]any{"tab": "t1", "session": "s-float", "source": "startup", "float": "f1"})
	tab("s-float")
	time.Sleep(deliver.HoldFor + time.Second)
	eq(t, "new tabs", len(hostCalls(t, r, "tab/open")), 0)
	eq(t, "sent while it waits", len(delivers(t, r)), 0)
	tab("s1")
	got := waitDelivers(t, r, 1)[0]
	eq(t, "tab", got["tab"], any("t1"))
	eq(t, "session", got["session"], any("s1"))
}

// The overlay's own answer and not-needed: one decision held, then sent or
// marked, as the floating panel does them.

// optionOf is d's stored answer's option, 0 for none.
func optionOf(d *store.Decision) int {
	if d.Answer == nil || d.Answer.Option == nil {
		return 0
	}
	return *d.Answer.Option
}

func (x *holdRigT) read(id string) *store.Decision {
	x.r.t.Helper()
	d, err := x.st.Read(id)
	if err != nil {
		x.r.t.Fatal(err)
	}
	return d
}

// docked is a docked pane in window w1 on tab 1.
func (x *holdRigT) docked() *testPane {
	x.h.Focus("w1", "t1")
	return x.r.connect("w1")
}

// world is the store as serve's world would list it.
func (x *holdRigT) world() world {
	x.r.t.Helper()
	ds, _, err := x.st.All()
	if err != nil {
		x.r.t.Fatal(err)
	}
	w := twoTabWorld
	w.root = filepath.Dir(x.st.Dir())
	w.step = func(string, string) int { return 2 }
	w.title = func(string, string) string { return "" }
	for _, d := range ds {
		w.every = append(w.every, store.Located{Repo: repo, Decision: d})
	}
	return w
}

func (x *holdRigT) listed(id string) bool {
	for _, g := range overlayFor(x.world(), "t1", x.holds.Running()).Groups {
		for _, d := range g.Decisions {
			if d.ID == id {
				return true
			}
		}
	}
	return false
}

func TestAnswerSendHoldsOneDecisionThenSends(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	x.add(choice("Cache place", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	d1 := x.read("d1")
	eq(t, "d1 state", d1.State, "ready")
	eq(t, "d1 option", optionOf(d1), 2)
	eq(t, "ids", x.holds.Running()[0].IDs, []string{"d1"})
	eq(t, "kind", x.holds.Running()[0].Kind, "")
	eq(t, "d2 state", x.read("d2").State, "open")
	eq(t, "d1 listed while held", x.listed("d1"), false)
	eq(t, "sent before the time is up", len(x.snd.sent()), 0)
	x.clock.fire(0)
	eq(t, "sends", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}})
	eq(t, "claims after", x.claims(), 0)
}

func TestAnswerSendCarriesAConditionOrWords(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	x.add(choice("Cache place", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 1, Condition: "it is cheap"})
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d2", Text: "neither, ask me tomorrow"})
	x.running(2)
	d1, d2 := x.read("d1"), x.read("d2")
	eq(t, "d1 answer", [2]any{optionOf(d1), d1.Answer.Condition}, [2]any{1, "it is cheap"})
	eq(t, "d2 answer", [2]any{optionOf(d2), d2.Answer.Text}, [2]any{0, "neither, ask me tomorrow"})
}

func TestAnswerSendFromTheDockedPaneIsRefused(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	p := x.docked()
	p.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 2})
	p.until("refused", func(s pane.Snapshot) bool { return s.Notice == "Use s to send from here." })
	eq(t, "d1 state", x.read("d1").State, "open")
	eq(t, "holds", len(x.holds.Running()), 0)
}

func TestAnswerSendUndoKeepsTheAnswer(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	o.act(pane.Action{Do: "undo"})
	o.until("put back", func(s pane.Snapshot) bool { return s.Notice == "Put back d1. It hasn't been sent." })
	x.clock.fire(0)
	eq(t, "sends", len(x.snd.sent()), 0)
	d1 := x.read("d1")
	eq(t, "d1 state", d1.State, "open")
	eq(t, "d1 option", *d1.TakenBack.Option, 2)
	eq(t, "claims", x.claims(), 0)
}

func TestAnswerSendDroppedWhenTheAnswerChanged(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	p := x.docked()
	p.act(pane.Action{Do: "choose", Folder: x.st.Dir(), ID: "d1", Option: 1})
	waitFor(t, "the new answer", func() bool { return optionOf(x.read("d1")) == 1 })
	x.clock.fire(0)
	eq(t, "sends", len(x.snd.sent()), 0)
	eq(t, "notice", x.notice(tabKey), "d1's answer changed, so it wasn't sent. s sends the new one.")
	eq(t, "claims", x.claims(), 0)
	o.act(pane.Action{Do: "undo"})
	o.until("nothing to undo", func(s pane.Snapshot) bool { return s.Notice == "Nothing to undo." })
}

// A held answer-send whose decision isn't ready any more when the time is
// up says so, rather than that its answer changed.
func TestAnswerSendDroppedWhenNotReadyAnyMore(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	d, err := x.st.Read("d1")
	if err != nil {
		t.Fatal(err)
	}
	d.State = "withdrawn"
	if err := x.st.Write(d); err != nil {
		t.Fatal(err)
	}
	x.clock.fire(0)
	eq(t, "sends", len(x.snd.sent()), 0)
	eq(t, "notice", x.notice(tabKey), "d1 isn't ready any more, so it wasn't sent.")
	eq(t, "claims", x.claims(), 0)
}

func TestAnswerSendClosedSessionReopens(t *testing.T) {
	x := holdRig(t)
	cwd := x.transcript("s-closed")
	x.add(choice("Where the cache lives", "s-closed", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 1})
	x.running(1)
	eq(t, "hold tab", x.holds.Running()[0].Tab, "")
	x.clock.fire(0)
	waitFor(t, "tab/open", func() bool { return len(x.host.with("tab/open", "")) == 1 })
	if got := x.host.with("tab/open", "")[0]; got["resume"] != "s-closed" || got["cwd"] != cwd {
		t.Errorf("tab/open %v", got)
	}
	eq(t, "sends", len(x.snd.sent()), 0)
}

func TestWithdrawHoldsThenTellsClaude(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d1"})
	x.running(1)
	eq(t, "kind", x.holds.Running()[0].Kind, deliver.HoldWithdraw)
	eq(t, "d1 state during the hold", x.read("d1").State, "open")
	eq(t, "d1 listed while held", x.listed("d1"), false)
	x.clock.fire(0)
	d1 := x.read("d1")
	eq(t, "d1 state", d1.State, "withdrawn")
	eq(t, "withdrawn by", d1.WithdrawnBy, "person")
	eq(t, "told", x.snd.withdrawals(), []sentCall{{"t1", "s1", []string{"d1"}}})
	eq(t, "notice", x.notice(tabKey), "Marked d1 not needed and told tab 1.")
	eq(t, "claims", x.claims(), 0)
}

// A task goes the same way, and from the strip, with the user's reason.
func TestWithdrawATaskFromTheStrip(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Restart the server", "s1", func(d *store.Decision) { d.Kind, d.IsTask, d.Recommendation = "go-ahead", true, nil }))
	x.h.withdraw("w1", pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d1", Reason: " did it already "})
	x.running(1)
	eq(t, "the strip's hold", x.holds.Running()[0].Session, "s1")
	x.clock.fire(0)
	d1 := x.read("d1")
	eq(t, "d1", []string{d1.State, d1.WithdrawnBy, d1.WithdrawnReason}, []string{"withdrawn", "person", "did it already"})
}

func TestWithdrawTellingClaudeFailed(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{errString("InOut refused"), "Marked d1 not needed. Claude wasn't told: InOut refused."},
		{deliver.ErrNoAnswer, "Marked d1 not needed. Telling Claude may not have gone: InOut didn't answer."},
	} {
		x := holdRig(t)
		x.add(choice("Where the config lives", "s1", nil))
		x.snd.fail(c.err)
		o := x.overlay()
		o.act(pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d1"})
		x.running(1)
		x.clock.fire(0)
		eq(t, "d1 state", x.read("d1").State, "withdrawn")
		eq(t, "notice", x.notice(tabKey), c.want)
	}
}

func TestWithdrawDroppedWhenAnsweredMeanwhile(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d1"})
	x.running(1)
	p := x.docked()
	p.act(pane.Action{Do: "choose", Folder: x.st.Dir(), ID: "d1", Option: 1})
	waitFor(t, "the answer", func() bool { return x.read("d1").State == "ready" })
	x.clock.fire(0)
	d1 := x.read("d1")
	eq(t, "d1 state", d1.State, "ready")
	eq(t, "withdrawn by", d1.WithdrawnBy, "")
	eq(t, "told", len(x.snd.withdrawals()), 0)
	eq(t, "notice", x.notice(tabKey), "d1 changed while it was held, so it wasn't marked not needed. s sends its answer.")
	eq(t, "claims", x.claims(), 0)
}

func TestWithdrawClosedSessionStoresIt(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the cache lives", "s-closed", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d1"})
	x.running(1)
	x.clock.fire(0)
	eq(t, "d1 state", x.read("d1").State, "withdrawn")
	eq(t, "told", len(x.snd.withdrawals()), 0)
	eq(t, "tab/open", len(x.host.with("tab/open", "")), 0)
	eq(t, "notice", x.notice(tabKey), "Marked d1 not needed. Claude wasn't told: its session has closed.")
}

func TestOverlayAskUsesTheDecisionsTab(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	x.h.Shown(tabSpace, "w1", "t9", "", "", "")
	o := x.r.connectAs(pane.Hello{Mode: "tab"})
	o.act(pane.Action{Do: "ask", Folder: x.st.Dir(), ID: "d1", Text: "What would 2 cost?"})
	waitFor(t, "the question", func() bool { return len(x.snd.sent()) == 1 })
	eq(t, "asked", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1?"}}})
	d1 := x.read("d1")
	if len(d1.Thread) != 1 || d1.Thread[0].Text != "What would 2 cost?" {
		t.Errorf("thread %+v", d1.Thread)
	}
}

func TestOverlayAskClosedSessionRefused(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the cache lives", "s-closed", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "ask", Folder: x.st.Dir(), ID: "d1", Text: "Why?"})
	o.until("refused", func(s pane.Snapshot) bool {
		return s.Notice == "That session has closed, so there's no Claude to ask. s in the decisions tab reopens it."
	})
	eq(t, "thread", len(x.read("d1").Thread), 0)
	eq(t, "asked", len(x.snd.sent()), 0)
}

func TestAnswerSendWordsOnAnOptionKeepTheWords(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 3, Text: "after CI is green"})
	x.running(1)
	d1 := x.read("d1")
	eq(t, "d1 answer", [2]any{optionOf(d1), d1.Answer.Text}, [2]any{0, "after CI is green"})
}

func TestUndoAWithdrawPutsItBack(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d1"})
	x.running(1)
	o.act(pane.Action{Do: "undo"})
	o.until("put back", func(s pane.Snapshot) bool { return s.Notice == "Put back d1. It wasn't marked not needed." })
	x.clock.fire(0)
	eq(t, "d1 state", x.read("d1").State, "open")
	eq(t, "claims", x.claims(), 0)
}

func TestUndoAWithdrawTooLate(t *testing.T) {
	for _, session := range []string{"s1", "s-closed"} {
		x := holdRig(t)
		x.add(choice("Where the config lives", session, nil))
		o := x.overlay()
		o.act(pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d1"})
		x.running(1)
		x.clock.fire(0)
		o.act(pane.Action{Do: "undo"})
		o.until(session+" too late", func(s pane.Snapshot) bool { return s.Notice == "Too late: d1 is marked not needed." })
	}
}

func TestUnfocusGivesKeysBack(t *testing.T) {
	x := holdRig(t)
	x.h.apply("w1", pane.Action{Do: "unfocus"})
	calls := x.host.with("panel/focus", "")
	if len(calls) != 1 {
		t.Fatalf("panel/focus calls %v", calls)
	}
	eq(t, "panel/focus", calls[0], map[string]any{"panel": "decisions", "focused": false})

	x.host.mu.Lock()
	x.host.fail = func(m string, _ map[string]any) error {
		if m == "panel/focus" {
			return errors.New("gone")
		}
		return nil
	}
	x.host.mu.Unlock()
	x.h.apply("w1", pane.Action{Do: "unfocus"})
	eq(t, "notice", x.notice("w1"), "The pane didn't give the keys back: gone")
}

// every, from either of the tab's lists, shows the pane's every-session view
// in the window the user is in.
func TestEveryShowsThePaneOnEverySession(t *testing.T) {
	x := holdRig(t)
	x.h.Focus("w1", "t1")
	x.h.apply(tabKey, pane.Action{Do: "every"})
	x.h.mu.Lock()
	eq(t, "views", x.h.views, map[string]string{"w1": "every"})
	x.h.mu.Unlock()
	calls := x.host.with("panel/show", "")
	if len(calls) != 1 {
		t.Fatalf("panel/show calls %v", calls)
	}
	eq(t, "panel/show", calls[0], map[string]any{"panel": "decisions", "focus": true})

	// No window known yet: the first one to be focused gets it.
	y := holdRig(t)
	y.h.apply(tabBoardKey, pane.Action{Do: "every"})
	y.h.mu.Lock()
	eq(t, "openNext", y.h.openNext, "every")
	y.h.mu.Unlock()
	y.h.Shown(tabSpace, "w2", "t1", "", "", "")
	y.h.mu.Lock()
	eq(t, "views once known", y.h.views, map[string]string{"w2": "every"})
	y.h.mu.Unlock()
	eq(t, "panel/show calls", len(y.host.with("panel/show", "")), 1)
}

func TestAnswerStoresTheReason(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	x.add(choice("Cache place", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 1, Reason: "too slow"})
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d2", Text: "neither", Reason: ""})
	x.running(2)
	eq(t, "d1 reason", x.read("d1").Answer.OverruleReason, "too slow")
	eq(t, "d2 reason", x.read("d2").Answer.OverruleReason, "")
}

func TestChooseAndOverruleStoreTheReason(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, choice("Where the config lives", "s1", nil))
	r.add(repo, call("Kept one docked panel at a time", "s-closed"))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "choose", Folder: r.folder(), ID: "d1", Option: 1, Reason: "too slow"})
	p.until("saved", func(s pane.Snapshot) bool { return r.read("d1").State == "ready" })
	eq(t, "d1 reason", r.read("d1").Answer.OverruleReason, "too slow")
	p.act(pane.Action{Do: "overrule", Folder: r.folder(), ID: "d2", Option: 2, Reason: "costs too much"})
	p.until("overruled", func(s pane.Snapshot) bool { return r.read("d2").Overruled })
	eq(t, "d2 reason", r.read("d2").Answer.OverruleReason, "costs too much")
}

// The strip under a session's terminal asks InOut for its rows and hands the
// keys back through dock/size and dock/leave, naming its own window.
func TestStripAsksInOutForRowsAndLeaves(t *testing.T) {
	x := holdRig(t)
	x.h.apply("w1", pane.Action{Do: "dock-size", Rows: 7, Tab: "t1"})
	eq(t, "dock/size", x.host.with("dock/size", "")[0], map[string]any{"panel": "decisions.strip", "window": "w1", "rows": float64(7), "tab": "t1"})
	x.h.apply("w1", pane.Action{Do: "dock-size", Rows: 7, Focus: true, Keep: true, Tab: "t2"})
	eq(t, "jump to strip", x.host.with("dock/size", "")[1], map[string]any{"panel": "decisions.strip", "window": "w1", "rows": float64(7), "focus": true, "keep": true, "tab": "t2"})
	x.h.apply("w1", pane.Action{Do: "dock-leave"})
	eq(t, "dock/leave", x.host.with("dock/leave", "")[0], map[string]any{"panel": "decisions.strip", "window": "w1"})
	x.h.apply("w1", pane.Action{Do: "dock-leave", Reason: "d1 was withdrawn"})
	eq(t, "dock/leave", x.host.with("dock/leave", "")[1], map[string]any{"panel": "decisions.strip", "window": "w1", "why": "d1 was withdrawn"})
}

// /clear taken in between an answer being read for the last time and its send:
// it goes to the new session.
func TestClearBetweenTheLastReadAndTheSend(t *testing.T) {
	x := holdRig(t)
	x.transcript("s1")
	x.transcript("s9")
	x.add(choice("Where it lives", "s1", nil))
	x.h.Focus("w1", "t1")
	x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	x.snd.moved = func() {
		x.tab1On("s9")
		x.h.locked(func() { x.h.carryEverywhere("s1", "s9", "t1") })
		x.h.SessionStarted("t1", "s9")
	}
	x.clock.fire(0)
	eq(t, "sent", x.snd.sent(), []sentCall{{"t1", "s9", []string{"d1"}}})
	eq(t, "new tabs", len(x.host.with("tab/open", "")), 0)
	eq(t, "claims", x.claims(), 0)
}

// An edit and an order from the strip: saved as the person left them, and u
// puts them back to open on that.
func TestTheStripSendsAnEditAndAnOrder(t *testing.T) {
	x := holdRig(t)
	x.h.deps.held = heldFileIn(t.TempDir())
	x.add(choice("The note on the pantry door", "s1", func(d *store.Decision) {
		d.Kind, d.Options, d.Recommendation, d.Draft = "edit", nil, nil, "Tell Sam.\nThanks"
	}))
	x.add(choice("Which jobs go first", "s1", func(d *store.Decision) {
		d.Kind, d.Options, d.Recommendation, d.Items = "order", nil, nil, []string{"Shelf", "Jars", "Flour"}
	}))
	x.h.Focus("w1", "t1")
	x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Text: "Tell Alex.\nThanks", Session: "s1"})
	x.running(1)
	x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d2", Order: []int{3, 1, 2}, Session: "s1"})
	x.running(2)
	if a := x.read("d1").Answer; a == nil || a.Text != "Tell Alex.\nThanks" || a.Says != "edited, 1 line changed" {
		t.Errorf("d1's answer %+v", a)
	}
	if a := x.read("d2").Answer; a == nil || a.Says != "reordered, 1 item moved" || !strings.HasPrefix(a.Text, "1. Flour (moved, was 3)\n2. Shelf") {
		t.Errorf("d2's answer %+v", a)
	}
	for range 2 {
		newest, _ := x.holds.Newest()
		x.h.apply("w1", pane.Action{Do: "strip-undo", ID: newest.ID, Session: "s1"})
	}
	for _, id := range []string{"d1", "d2"} {
		if d := x.read(id); d.State != "open" || d.TakenBack == nil || d.TakenBack.Says == "" {
			t.Errorf("%s after u: %+v", id, d)
		}
		if _, err := os.Stat(filepath.Join(x.st.Dir(), id+".draft.json")); !os.IsNotExist(err) {
			t.Errorf("%s has a draft as well as the answer taken back", id)
		}
	}
}

// Every pane is told what the user did in any of them, no later than it sees the
// decision go, so the others don't take it for something the user knows nothing of.
func TestEveryPaneIsToldWhatADid(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, choice("Where the config lives", "s1", nil))
	r.add(repo, choice("Cache place", "s1", nil))
	r.add(repo, choice("Test runner", "s1", nil))
	p, _ := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Decisions) == 3 })
	strip := r.connectAs(pane.Hello{Window: "w1", Mode: "strip", Tab: "t1"})
	strip.until("the strip", func(s pane.Snapshot) bool { return len(s.Decisions) == 3 })
	for id, a := range map[string]pane.Action{
		"d1": {Do: "choose", Option: 2},
		"d2": {Do: "strip-answer", Option: 1},
		"d3": {Do: "withdraw"},
	} {
		a.Folder, a.ID = r.folder(), id
		p.act(a)
		s := strip.until(id+" gone", func(s pane.Snapshot) bool {
			for _, d := range s.Decisions {
				if d.ID == id {
					return d.State != "open" || d.Holding
				}
			}
			return false
		})
		if x := s.Did[r.folder()+"/"+id]; time.Since(x.At) > time.Minute {
			t.Errorf("%s: %s went, and the strip was told %v", a.Do, id, s.Did)
		}
	}
}

func (x *holdRigT) did(id string) bool {
	x.h.mu.Lock()
	defer x.h.mu.Unlock()
	_, did := x.h.did[x.st.Dir()+"/"+id]
	return did
}

// Taken back, or refused, it waits again, and its going later is news.
func TestWhatIsTakenBackOrRefusedIsNotDone(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	x.add(choice("Cache place", "s1", nil))
	x.h.apply(tabKey, pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 2})
	eq(t, "answered", x.did("d1"), true)
	x.h.apply(tabKey, pane.Action{Do: "undo"})
	eq(t, "taken back", x.did("d1"), false)
	x.h.apply("w1", pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 2})
	eq(t, "refused", x.did("d1"), false)
	x.h.apply("w1", pane.Action{Do: "choose", Folder: x.st.Dir(), ID: "d2", Option: 9})
	eq(t, "no such option", x.did("d2"), false)
	x.h.apply("w1", pane.Action{Do: "park", Folder: x.st.Dir(), ID: "d2"})
	eq(t, "parked", x.did("d2"), true)
	x.h.apply("w1", pane.Action{Do: "park", Folder: x.st.Dir(), ID: "d2"})
	eq(t, "back", x.did("d2"), false)
}

// s sends what was saved before, which goes from the strip only then.
func TestASendIsWhatADid(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	x.h.Focus("w1", "t1")
	x.h.apply("w1", pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	eq(t, "sent", x.did("d1"), true)
}

// Whatever puts one back to waiting, its going after that is news: here an
// earlier answer the user changed, and marking it not needed failing at the end.
func TestOneThatWaitsAgainIsNotWhatADid(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", readyWith(1)))
	x.add(choice("Cache place", "s1", func(d *store.Decision) { d.DependsOn = []string{"d1"} }))
	x.h.apply("w1", pane.Action{Do: "choose", Folder: x.st.Dir(), ID: "d2", Option: 1})
	later := func() time.Time { return time.Now().Add(time.Millisecond) }
	asOf := func(from time.Time) map[string]pane.Done { return x.h.didAsOf(x.world(), from) }
	key := x.st.Dir() + "/d2"
	eq(t, "saved, not sent", asOf(later())[key].Saved, true)
	x.h.apply("w1", pane.Action{Do: "choose", Folder: x.st.Dir(), ID: "d1", Option: 2})
	eq(t, "d2 reopened", x.read("d2").State, "open")
	asOf(later())
	eq(t, "waiting again", x.did("d2"), false)

	x.h.apply(tabKey, pane.Action{Do: "withdraw", Folder: x.st.Dir(), ID: "d2"})
	asOf(later())
	eq(t, "on its way", x.did("d2"), true)
	before := time.Now()
	x.h.release([]string{key}) // as when it couldn't be written
	asOf(before)
	eq(t, "read before it ended", x.did("d2"), true)
	asOf(later())
	eq(t, "waiting after all", x.did("d2"), false)
}

// A call that couldn't be overruled is Claude's still.
func TestACallNotOverruledIsNotWhatADid(t *testing.T) {
	x := holdRig(t)
	x.add(call("Cache place", "s1"))
	x.h.apply(tabKey, pane.Action{Do: "overrule", Folder: x.st.Dir(), ID: "d1", Option: 9})
	eq(t, "refused", x.did("d1"), false)
	x.h.apply(tabKey, pane.Action{Do: "agree", Folder: x.st.Dir(), ID: "d1"})
	eq(t, "agreed", x.did("d1"), true)
}

// The decisions tab is told what became of one that has just left its list, for
// a while, and nothing of those it never listed or lists again.
func TestTheTabIsToldWhatBecameOfOne(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", nil))
	x.add(choice("Cache place", "s1", nil))
	x.add(choice("Settled long ago", "s1", func(d *store.Decision) { d.State = "withdrawn" }))
	gone := func() string {
		var out []string
		for _, d := range x.h.goneOf(x.world()) {
			out = append(out, d.Folder+"/"+d.ID+" "+d.State)
		}
		return strings.Join(out, ", ")
	}
	state := func(id, to string) {
		d := x.read(id)
		d.State = to
		if err := x.st.Write(d); err != nil {
			t.Fatal(err)
		}
	}
	eq(t, "at first", gone(), "")
	state("d1", "withdrawn")
	eq(t, "d1 withdrawn", gone(), x.st.Dir()+"/d1 withdrawn")
	eq(t, "and the next time", gone(), x.st.Dir()+"/d1 withdrawn")
	state("d1", "open")
	eq(t, "listed again", gone(), "")
	state("d2", "superseded")
	eq(t, "d2 replaced", gone(), x.st.Dir()+"/d2 superseded")
	x.h.tabLeft.left[x.st.Dir()+"/d2"] = time.Now().Add(-2 * leftLasts)
	eq(t, "long after", gone(), "")
}

// A pane is told, whole, what has just stopped waiting for the user, an answer
// included: every session doesn't list it any more.
func TestAPaneIsToldWhatStoppedWaiting(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, store.Decision{Kind: "choice", Title: "Where the config lives", Session: "s1", Project: "InOut"})
	o := r.connectAs(pane.Hello{Window: "client-1"})
	o.until("d1 waiting", func(s pane.Snapshot) bool { return len(s.Every) == 1 && len(s.Went) == 0 })
	st := store.Open(filepath.Join(r.home, ".claude", "decisions", repo))
	d, err := st.Read("d1")
	if err != nil {
		t.Fatal(err)
	}
	d.State, d.Answer = "ready", &store.Answer{Text: "In the home folder"}
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	o.until("d1 answered", func(s pane.Snapshot) bool {
		return len(s.Went) == 1 && s.Went[0].ID == "d1" && s.Went[0].State == "ready" && s.Went[0].Title == "Where the config lives" &&
			s.Went[0].Answer != nil && s.Went[0].Answer.Text == "In the home folder"
	})
}

// A serve that has just started tells of one that changed a moment before it did.
func TestANewServeTellsWhatStoppedWaiting(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s1", func(d *store.Decision) { d.State = "withdrawn" }))
	x.add(choice("Cache place", "s1", nil))
	gone := x.h.wentOf(x.world())
	if len(gone) != 1 || gone[0].ID != "d1" {
		t.Errorf("it told of %+v", gone)
	}
}

// The tab that's open hears of it with the list it has gone from.
func TestTheOpenTabHearsWhatBecameOfOne(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, store.Decision{Kind: "choice", Title: "Where the config lives", Session: "s1", Project: "InOut"})
	o := r.connectAs(pane.Hello{Mode: "tab"})
	o.until("d1 listed", func(s pane.Snapshot) bool { return s.Overlay != nil && len(s.Overlay.Groups) == 1 })
	st := store.Open(filepath.Join(r.home, ".claude", "decisions", repo))
	d, err := st.Read("d1")
	if err != nil {
		t.Fatal(err)
	}
	d.State = "withdrawn"
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	o.until("what became of d1", func(s pane.Snapshot) bool {
		return s.Overlay != nil && len(s.Overlay.Gone) == 1 && s.Overlay.Gone[0].ID == "d1" && s.Overlay.Gone[0].State == "withdrawn"
	})
}
