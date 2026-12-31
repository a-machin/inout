package deliver

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Which session a decision goes to when Claude's session in a tab changes, and
// putting right what older builds moved to another tab's.

// talk is a made-up conversation's transcript.
type talk struct {
	t     *testing.T
	path  string
	lines []string
	calls int
}

func (r *rig) talk(session string) *talk {
	r.t.Helper()
	dir := filepath.Join(filepath.Dir(r.root), "projects", "-work-pantry")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.t.Fatal(err)
	}
	k := &talk{t: r.t, path: filepath.Join(dir, session+".jsonl")}
	k.line("user", "hello", time.Now())
	return k
}

func (k *talk) line(who string, content any, at time.Time) {
	k.t.Helper()
	b, err := json.Marshal(map[string]any{"type": who, "timestamp": stamp(at), "message": map[string]any{"role": who, "content": content}})
	if err != nil {
		k.t.Fatal(err)
	}
	k.lines = append(k.lines, string(b))
	if err := os.WriteFile(k.path, []byte(strings.Join(k.lines, "\n")+"\n"), 0o644); err != nil {
		k.t.Fatal(err)
	}
}

// call is a decisions tool called at from, answered with result at to.
func (k *talk) call(tool, result string, from, to time.Time) {
	k.calls++
	id := fmt.Sprintf("toolu_%d", k.calls)
	k.line("assistant", []any{map[string]any{"type": "tool_use", "id": id, "name": "mcp__inout__decisions_" + tool, "input": map[string]any{}}}, from)
	k.line("user", []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": result}}, to)
}

// asked adds a decision to st as session in tab does, with the add in its
// conversation.
func (r *rig) asked(st *store.Store, k *talk, tab, session, state string) *store.Decision {
	r.t.Helper()
	before := time.Now()
	d := &store.Decision{Session: session, Tab: tab, Title: "Where it lives", Scenario: "s", Kind: "choice", State: state,
		Options: []store.Option{{ID: 1, Label: "Here"}}}
	if state == "ready" || state == "sent" {
		one := 1
		d.Answer = &store.Answer{Option: &one, AnsweredAt: stamp(before)}
	}
	d = r.put(st, d)
	k.call("add", "Added "+d.ID+" to the pane. 1 open.", before, time.Now())
	return d
}

// stolen puts d under session, as the older builds did.
func (r *rig) stolen(st *store.Store, id, session string) {
	r.t.Helper()
	d := r.get(st, id)
	d.MovedFrom, d.Session = d.Session, session
	if d.ToldAt != "" {
		d.ToldTo = session
	}
	r.write(st, d)
}

func (r *rig) isOn(st *store.Store, id, session string) {
	r.t.Helper()
	if got := r.get(st, id); got.Session != session {
		r.t.Errorf("%s is on %s, want %s", id, got.Session, session)
	}
}

// repairer is a sender that has just started, with the tabs as listed.
func (r *rig) repairer(tabs ...tabInfo) *Sender {
	r.host.tabs = tabs
	return r.sender()
}

func (r *rig) repair(s *Sender) {
	r.t.Helper()
	s.mu.Lock()
	for _, t := range r.host.tabs { // as Start does
		if t.Session != "" {
			s.sessions[t.ID] = t.Session
		}
	}
	s.mu.Unlock()
	s.repair(r.host.tabs)
}

func TestAResumeLeavesAnotherTabsDecisions(t *testing.T) {
	r := newRig(t)
	k1, k2 := r.talk("s1"), r.talk("s2")
	r.asked(r.here, k1, "t1", "s1", "open")
	r.asked(r.here, k1, "t1", "s1", "open")
	// s2 has d1 in one of its own results, as when it looked at the list.
	k2.call("list", "d1 open: Where it lives", time.Now(), time.Now())
	r.s.SessionStart("t2", "s2", "resume", k2.path)
	r.isOn(r.here, "d1", "s1")
	r.isOn(r.here, "d2", "s1")
}

func TestClearLeavesAnotherTabsDecisions(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	r.asked(r.here, k, "t1", "s1", "open")
	r.asked(r.here, k, "t2", "s1", "open") // from when s1 was in t2
	r.s.SessionStart("t1", "s1", "startup", "")
	r.s.SessionStart("t1", "s1b", "clear", "")
	r.isOn(r.here, "d1", "s1b")
	r.isOn(r.here, "d2", "s1")
}

// A Claude in a tab's float has a /clear of its own.
func TestClearInAFloatLeavesTheTabsOwn(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	r.asked(r.here, k, "t1", "s1", "open")
	r.asked(r.here, r.talk("f1"), "t1", "f1", "open")
	r.s.SessionStart("t1", "s1", "startup", "")
	r.s.SessionStart("t1/float", "f1", "startup", "")
	r.s.SessionStart("t1/float", "f2", "clear", "")
	r.isOn(r.here, "d1", "s1")
	r.isOn(r.here, "d2", "f2")
	r.s.SessionStart("t1", "s2", "clear", "")
	r.isOn(r.here, "d1", "s2")
	r.isOn(r.here, "d2", "f2")
}

// The tabs are asked for as serve starts, and a /clear can come before the
// answer, which then has the session before it.
func TestStartKeepsASessionSeenMeanwhile(t *testing.T) {
	r := newRig(t)
	r.asked(r.here, r.talk("s2"), "t1", "s2", "open")
	r.s.SessionStart("t1", "s2", "clear", "")
	r.host.tabs = []tabInfo{{ID: "t1", Session: "s1"}}
	if err := r.s.Start(); err != nil {
		t.Fatal(err)
	}
	r.s.SessionStart("t1", "s3", "clear", "")
	r.isOn(r.here, "d1", "s3")
}

// An answer already acted on isn't ready to send again after /clear.
func TestClearMarksAnActedOnAnswerSent(t *testing.T) {
	r := newRig(t)
	d := r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
	d.ToldAt, d.ToldTo = now(), "s1"
	d.Outcomes = []store.Outcome{{At: now(), Did: "Moved it"}}
	r.write(r.here, d)
	r.s.SessionStart("t1", "s1", "startup", "")
	r.s.SessionStart("t1", "s2", "clear", "")
	if got := r.get(r.here, "d1"); got.State != "sent" || got.Session != "s2" {
		t.Errorf("state %q session %q", got.State, got.Session)
	}
}

// InOut starting 40 sessions again at once, in any order, some of them cleared
// as others start. Every conversation has seen every id.
func TestFortySessionsStartingAtOnce(t *testing.T) {
	r := newRig(t)
	const n = 40
	talks := make([]*talk, n)
	for i := range n {
		talks[i] = r.talk(fmt.Sprintf("s%d", i))
	}
	for range 2 {
		for i := range n {
			tab, session := fmt.Sprintf("t%d", i), fmt.Sprintf("s%d", i)
			r.asked(r.here, talks[i], tab, session, "open")
		}
	}
	var every []string
	for i := range 2 * n {
		every = append(every, fmt.Sprintf("d%d", i+1))
	}
	for i := range n {
		talks[i].call("list", strings.Join(every, " "), time.Now(), time.Now())
	}
	want := func(i int) string {
		switch {
		case i%5 == 0:
			return fmt.Sprintf("s%d-cleared", i)
		case i%7 == 0:
			return fmt.Sprintf("s%d-resumed", i) // a resume that comes up under a new id
		}
		return fmt.Sprintf("s%d", i)
	}
	for round := range 3 {
		var all sync.WaitGroup
		for _, i := range rand.New(rand.NewSource(int64(round))).Perm(n) {
			all.Add(1)
			go func() {
				defer all.Done()
				tab, session := fmt.Sprintf("t%d", i), fmt.Sprintf("s%d", i)
				if round > 0 {
					session = want(i)
				} else if i%5 != 0 {
					session = want(i)
				}
				r.s.SessionStart(tab, session, "resume", talks[i].path)
				if i%5 == 0 && round == 0 {
					r.s.SessionStart(tab, want(i), "clear", "")
				}
			}()
		}
		all.Wait()
		for i := range n {
			r.isOn(r.here, fmt.Sprintf("d%d", i+1), want(i))
			r.isOn(r.here, fmt.Sprintf("d%d", n+i+1), want(i))
		}
	}
}

func TestRepairPutsBackWhatMovedToAnotherTab(t *testing.T) {
	r := newRig(t)
	const n = 40
	var tabs []tabInfo
	for i := range n {
		tab, session := fmt.Sprintf("t%d", i), fmt.Sprintf("s%d", i)
		r.asked(r.here, r.talk(session), tab, session, []string{"open", "ready", "sent", "parked"}[i%4])
		tabs = append(tabs, tabInfo{ID: tab, Session: session})
	}
	raw := map[string]string{}
	for i := range n {
		id := fmt.Sprintf("d%d", i+1)
		if i%3 != 0 {
			r.stolen(r.here, id, fmt.Sprintf("s%d", (i+1)%n))
			r.stolen(r.here, id, "s0") // and on again
		}
		b, _ := os.ReadFile(filepath.Join(r.here.Dir(), id+".json"))
		raw[id] = string(b)
	}
	s := r.repairer(tabs...)
	r.repair(s)
	for i := range n {
		id := fmt.Sprintf("d%d", i+1)
		r.isOn(r.here, id, fmt.Sprintf("s%d", i))
		kept, _ := filepath.Glob(filepath.Join(s.DataDir, "session-moves", "*", "pantry-0123abcd", id+".json"))
		if i%3 == 0 {
			if len(kept) != 0 {
				t.Errorf("%s was right, and was changed", id)
			}
			continue
		}
		if len(kept) != 1 {
			t.Fatalf("%s: %d copies", id, len(kept))
		}
		if b, _ := os.ReadFile(kept[0]); string(b) != raw[id] {
			t.Errorf("%s's copy isn't as it was", id)
		}
	}
	if n := len(r.host.delivers()); n != 0 {
		t.Errorf("%d answers sent", n)
	}
	// A second start changes nothing.
	r.repair(r.repairer(tabs...))
	if runs, _ := filepath.Glob(filepath.Join(s.DataDir, "session-moves", "*", "changes.log")); len(runs) != 1 {
		t.Errorf("%d repairs, want 1", len(runs))
	}
}

func TestRepairLeavesWhatItCannotBeSureOf(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	r.talk("s-fresh")
	r.asked(r.here, k, "t-gone", "s1", "open") // d1: its tab has closed
	r.asked(r.here, k, "t1", "s1", "open")     // d2: its tab is on a Claude started afresh
	r.stolen(r.here, "d1", "s9")
	r.stolen(r.here, "d2", "s9")
	s := r.repairer(tabInfo{ID: "t1", Session: "s-fresh"}, tabInfo{ID: "t9", Session: "s9"})
	r.repair(s)
	r.isOn(r.here, "d1", "s9")
	r.isOn(r.here, "d2", "s9")
	b, _ := os.ReadFile(filepath.Join(s.DataDir, "session-moves", "left-alone.log"))
	for _, want := range []string{"d1 in pantry-0123abcd", "d2 in pantry-0123abcd", "tab t-gone isn't one InOut has given"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the list of those left lacks %q:\n%s", want, b)
		}
	}
	s.Closed("t-gone")
	if b, _ := os.ReadFile(filepath.Join(s.DataDir, "session-moves", "left-alone.log")); !strings.Contains(string(b), "stays on s9: tab t-gone has closed\n") {
		t.Errorf("once InOut says it closed:\n%s", b)
	}
}

// The tab was cleared after its decision had gone elsewhere.
func TestRepairFollowsClearInTheTab(t *testing.T) {
	r := newRig(t)
	r.asked(r.here, r.talk("s1"), "t1", "s1", "open")
	r.stolen(r.here, "d1", "s9")
	r.talk("s2")
	if err := store.WriteSession(r.here.Dir(), &store.SessionRecord{Version: 1, Session: "s2", ContinuedFrom: "s1"}); err != nil {
		t.Fatal(err)
	}
	r.repair(r.repairer(tabInfo{ID: "t1", Session: "s2"}, tabInfo{ID: "t9", Session: "s9"}))
	r.isOn(r.here, "d1", "s2")
}

func TestRepairNeverSendsAnAnswerAgain(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	later := func() time.Time { return time.Now().Add(time.Second) }
	edit := func(id string, f func(d *store.Decision)) {
		d := r.get(r.here, id)
		f(d)
		r.write(r.here, d)
	}
	for range 7 {
		r.asked(r.here, k, "t1", "s1", "ready")
	}
	told := func(d *store.Decision) { d.ToldAt, d.ToldTo = now(), "s1" }
	edit("d1", func(d *store.Decision) { // acted on
		told(d)
		d.Outcomes = []store.Outcome{{At: stamp(later()), Did: "Done"}}
	})
	edit("d2", func(d *store.Decision) { d.Outcomes = []store.Outcome{{At: stamp(later()), Did: "Done"}} })
	k.call("get", "d3, this session:\nDecision d3 · Where it lives", later(), later()) // read, no outcome
	edit("d4", told)                                                                   // handed over
	k.line("user", "The person answered d4 in the decisions pane. Read it.", later())
	edit("d5", told) // no sign s1 was handed it
	edit("d6", func(d *store.Decision) { d.HeldFor = &store.HeldFor{Tab: "t9", Session: "s9", At: now()} })
	for i := range 7 {
		r.stolen(r.here, fmt.Sprintf("d%d", i+1), "s9")
	}
	s := r.repairer(tabInfo{ID: "t1", Session: "s1"}, tabInfo{ID: "t9", Session: "s9"})
	r.repair(s)
	for id, want := range map[string]string{
		"d1": "s1 sent false", "d2": "s1 sent false", "d3": "s1 sent false",
		"d4": "s1 sent false", "d5": "s9 ready true", "d6": "s9 ready false", "d7": "s1 ready false",
	} {
		d := r.get(r.here, id)
		if got := fmt.Sprintf("%s %s %t", d.Session, d.State, d.ToldAt != ""); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	if n := len(r.host.delivers()); n != 0 {
		t.Errorf("%d answers sent", n)
	}
}

// A tab whose session InOut doesn't know yet is repaired once it starts.
func TestRepairWaitsForATabsSession(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	r.asked(r.here, k, "t1", "s1", "open")
	r.stolen(r.here, "d1", "s9")
	s := r.repairer(tabInfo{ID: "t1"}, tabInfo{ID: "t9", Session: "s9"})
	r.repair(s)
	r.isOn(r.here, "d1", "s9")
	if s.SessionStart("t9", "s9", "startup", "") {
		t.Error("t9 had nothing to repair")
	}
	if !s.SessionStart("t1", "s1", "startup", "") {
		t.Error("t1 wasn't repaired")
	}
	r.isOn(r.here, "d1", "s1")
}

// Claude having the answer shows in other ways too, and in the sessions before a
// /clear. What was with the wrong session can have lost its mark of being handed
// over.
func TestRepairFindsAnAnswerClaudeAlreadyHas(t *testing.T) {
	later := func() time.Time { return time.Now().Add(time.Second) }
	attached := func(k *talk, a map[string]any) {
		b, _ := json.Marshal(map[string]any{"type": "attachment", "timestamp": stamp(later()), "attachment": a})
		k.lines = append(k.lines, string(b))
		k.line("user", "on", later())
	}
	const pointer = "The person answered d1 in the decisions pane. Read it."
	for name, x := range map[string]struct {
		show func(r *rig, k *talk, d *store.Decision)
		want string
	}{
		"handed over": {func(r *rig, k *talk, d *store.Decision) {
			k.line("user", "The inout plugin sent a message:\n"+pointer, later())
		}, "sent"},
		"queued while it worked": {func(r *rig, k *talk, d *store.Decision) {
			attached(k, map[string]any{"type": "queued_command", "prompt": pointer})
		}, "sent"},
		"by a hook": {func(r *rig, k *talk, d *store.Decision) {
			attached(k, map[string]any{"type": "hook_additional_context", "content": []string{pointer}})
		}, "sent"},
		"read while it was another's": {func(r *rig, k *talk, d *store.Decision) {
			k.call("get", "d1, another session, read-only:\n{\n  \"createdAt\": \""+d.CreatedAt+"\"\n}", later(), later())
		}, "sent"},
		"another repository's d1 read": {func(r *rig, k *talk, d *store.Decision) {
			k.call("get", "d1, this session:\n{\n  \"createdAt\": \"2020-01-01T00:00:00.000Z\"\n}", later(), later())
		}, "ready"},
		"another repository's d1 handed over": {func(r *rig, k *talk, d *store.Decision) {
			k.line("user", "The person answered d1 in garden-89abcdef and d4 in garden-89abcdef in the decisions pane.", later())
		}, "ready"},
	} {
		for _, cleared := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, cleared %t", name, cleared), func(t *testing.T) {
				r := newRig(t)
				k := r.talk("s1")
				x.show(r, k, r.asked(r.here, k, "t1", "s1", "ready"))
				r.stolen(r.here, "d1", "s9")
				on := "s1"
				if cleared {
					on = "s2"
					r.talk("s2")
					if err := store.WriteSession(r.here.Dir(), &store.SessionRecord{Version: 1, Session: "s2", ContinuedFrom: "s1"}); err != nil {
						t.Fatal(err)
					}
				}
				r.repair(r.repairer(tabInfo{ID: "t1", Session: on}, tabInfo{ID: "t9", Session: "s9"}))
				if d := r.get(r.here, "d1"); d.State != x.want || d.Session != on {
					t.Errorf("%s on %s", d.State, d.Session)
				}
			})
		}
	}
}

// One on its way to its own tab's session goes on there.
func TestRepairKeepsAHoldForTheTabsOwn(t *testing.T) {
	r := newRig(t)
	d := r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
	d.HeldFor = &store.HeldFor{Tab: "t1", Session: "s1", At: now(), As: asAnswer, Delivery: "decisions-1"}
	r.write(r.here, d)
	r.stolen(r.here, "d1", "s9")
	if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}, tabInfo{ID: "t9", Session: "s9"}).Start(); err != nil {
		t.Fatal(err)
	}
	r.isOn(r.here, "d1", "s1")
	if ds := r.host.delivers(); len(ds) != 1 || ds[0]["tab"] != "t1" || ds[0]["id"] != "decisions-1" {
		t.Errorf("delivers %v", ds)
	}
}

// A conversation opened again in another tab takes what it asked along, and a
// /clear there does too, but not what it was wrongly given.
func TestAReopenedConversationKeepsItsDecisionsAtClear(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	r.asked(r.here, k, "t-gone", "s1", "open")
	r.asked(r.here, r.talk("s5"), "t5", "s5", "open")
	r.stolen(r.here, "d2", "s1")
	r.s.SessionStart("t9", "s1", "resume", k.path)
	r.s.SessionStart("t9", "s2", "clear", "")
	r.isOn(r.here, "d1", "s2")
	r.isOn(r.here, "d2", "s1")
	if d := r.get(r.here, "d2"); d.Tab != "t5" {
		t.Errorf("d2 is under %s", d.Tab)
	}
}

// What the repair leaves, a resume leaves too.
func TestAResumeLeavesWhatTheRepairDoes(t *testing.T) {
	for name, x := range map[string]struct {
		session string // the one t1 resumes
		change  func(d *store.Decision)
	}{
		"it only saw the id":             {"s-fresh", func(d *store.Decision) {}},
		"the answer was handed to s9":    {"s1", func(d *store.Decision) { d.ToldAt, d.ToldTo = now(), "s9" }},
		"the answer is on its way there": {"s1", func(d *store.Decision) { d.HeldFor = &store.HeldFor{Tab: "t9", Session: "s9", At: now()} }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			fresh := r.talk("s-fresh")
			fresh.call("list", "d1 ready: Where it lives", time.Now(), time.Now())
			d := r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
			x.change(d)
			d.Session, d.MovedFrom = "s9", "s1"
			r.write(r.here, d)
			want := r.get(r.here, "d1")
			r.s.SessionStart("t1", x.session, "resume", "")
			if got := r.get(r.here, "d1"); got.Session != "s9" || got.ToldTo != want.ToldTo || got.State != "ready" {
				t.Errorf("on %s, told to %q, %s", got.Session, got.ToldTo, got.State)
			}
		})
	}
}

// Asked by s1, cleared to s2, the tab closed, s2 opened again in t2, and cleared.
func TestAReopenedConversationKeepsWhatItWasClearedWith(t *testing.T) {
	r := newRig(t)
	r.asked(r.here, r.talk("s1"), "t1", "s1", "open")
	k := r.talk("s2")
	r.s.SessionStart("t1", "s1", "startup", "")
	r.s.SessionStart("t1", "s2", "clear", "")
	r.s.Closed("t1")
	r.s.SessionStart("t2", "s2", "resume", k.path)
	r.s.SessionStart("t2", "s3", "clear", "")
	r.isOn(r.here, "d1", "s3")
}

// A resume that comes up under a new id has the conversation before it in its
// transcript, with an answer already handed over.
func TestAResumeUnderANewID(t *testing.T) {
	r := newRig(t)
	k := r.talk("s-new")
	d := r.asked(r.here, k, "t1", "s-old", "ready")
	r.asked(r.here, k, "t1", "s-old", "open")
	d.ToldAt, d.ToldTo = now(), "s-old"
	r.write(r.here, d)
	k.line("user", "The person answered d1 in the decisions pane. Read it.", time.Now().Add(time.Second))
	r.s.SessionStart("t1", "s-new", "resume", k.path)
	r.isOn(r.here, "d1", "s-new")
	r.isOn(r.here, "d2", "s-new")
	if got := r.get(r.here, "d1"); got.State != "sent" {
		t.Errorf("d1 is %s", got.State)
	}
}

// A tab with no session at first, whose session a prompt gave, then cleared.
func TestClearAfterASessionSeenInAPrompt(t *testing.T) {
	r := newRig(t)
	r.asked(r.here, r.talk("s1"), "t1", "s1", "open")
	s := r.repairer(tabInfo{ID: "t1"})
	r.repair(s)
	s.Seen("t1", "s1")
	s.SessionStart("t1", "s2", "clear", "")
	r.isOn(r.here, "d1", "s2")
}

// InOut lists only the tabs it has brought back when the plugin starts. The
// Claudes in the others run on, so nothing says they start: the first word of
// each has its decisions put right, and its held answers go.
func TestTabsThatComeBackAfterTheStart(t *testing.T) {
	r := newRig(t)
	var all []tabInfo
	for i := range 6 {
		tab, session := fmt.Sprintf("t%d", i), fmt.Sprintf("s%d", i)
		k := r.talk(session)
		r.asked(r.here, k, tab, session, "open")
		d := r.asked(r.here, k, tab, session, "ready")
		d.HeldFor = &store.HeldFor{Tab: tab, Session: session, At: now(), As: asAnswer, Delivery: "held-" + tab}
		r.write(r.here, d)
		all = append(all, tabInfo{ID: tab, Session: session})
	}
	for i := range 6 {
		r.stolen(r.here, fmt.Sprintf("d%d", 2*i+1), fmt.Sprintf("s%d", (i+1)%6))
	}
	s := r.repairer(all[:2]...)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	eqN := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %d, want %d", what, got, want)
		}
	}
	eqN("sent at the start", len(r.host.delivers()), 2)
	eqN("notices", len(r.notices), 0)
	r.isOn(r.here, "d1", "s0")
	r.isOn(r.here, "d5", "s3")
	if s.Awaited("t0", "s0") || s.Awaited("t2", "") {
		t.Error("nothing to wait for")
	}
	for _, x := range all[2:] {
		if !s.Awaited(x.ID, x.Session) || !s.Here(x.ID, x.Session) {
			t.Errorf("%s changed nothing", x.ID)
		}
	}
	files := func() string {
		out := ""
		for i := range 12 {
			b, _ := os.ReadFile(filepath.Join(r.here.Dir(), fmt.Sprintf("d%d.json", i+1)))
			out += string(b)
		}
		return out
	}
	before := files()
	for i, x := range all {
		r.isOn(r.here, fmt.Sprintf("d%d", 2*i+1), x.Session)
		if s.Awaited(x.ID, x.Session) {
			t.Errorf("%s is waited for still", x.ID)
		}
		s.Here(x.ID, x.Session)
	}
	if files() != before {
		t.Error("a second look changed a decision")
	}
	eqN("sent", len(r.host.delivers()), 6)
	if b, _ := os.ReadFile(filepath.Join(s.DataDir, "session-moves", "left-alone.log")); len(b) != 0 {
		t.Errorf("left alone:\n%s", b)
	}
}

// An event can name a tab that isn't back, which nothing can be queued for yet.
func TestAHeldAnswerWaitsForItsTabToBeBack(t *testing.T) {
	r := newRig(t)
	d := r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
	d.HeldFor = &store.HeldFor{Tab: "t1", Session: "s1", At: now(), As: asAnswer, Delivery: "held"}
	r.write(r.here, d)
	s := r.repairer()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	r.host.failing = "tab/get"
	s.Awaited("t1", "s1")
	s.Here("t1", "s1")
	if n := len(r.host.delivers()); n != 0 || r.get(r.here, "d1").HeldFor == nil {
		t.Fatalf("%d sent, held for %+v", n, r.get(r.here, "d1").HeldFor)
	}
	r.host.failing = ""
	if !s.Awaited("t1", "s1") {
		t.Fatal("the next event isn't asked about")
	}
	s.Here("t1", "s1")
	if n := len(r.host.delivers()); n != 1 {
		t.Errorf("%d sent", n)
	}
}

// The answer was on its way to the session an older build had moved it to, whose
// tab has the same session still. It goes back to the tab that asked, unsent.
func TestAHeldAnswerDoesNotGoToASessionThatDidNotAsk(t *testing.T) {
	for _, late := range []bool{false, true} {
		r := newRig(t)
		r.talk("s2")
		d := r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
		r.stolen(r.here, "d1", "s2")
		d = r.get(r.here, "d1")
		d.HeldFor = &store.HeldFor{Tab: "t2", Session: "s2", At: now(), As: asAnswer, Delivery: "held"}
		r.write(r.here, d)
		tabs := []tabInfo{{ID: "t1", Session: "s1"}, {ID: "t2", Session: "s2"}}
		if late {
			tabs = tabs[:1]
		}
		s := r.repairer(tabs...)
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		if late {
			s.Awaited("t2", "s2")
			s.Here("t2", "s2")
		}
		// InOut may have it queued still, so it is replaced with one for nobody.
		if ds := r.host.delivers(); len(ds) != 1 || ds[0]["id"] != "held" || ds[0]["session"] != "none" || ds[0]["visible"] != false {
			t.Errorf("late %v: sent %v", late, ds)
		}
		r.isOn(r.here, "d1", "s1")
		if d := r.get(r.here, "d1"); d.HeldFor != nil || d.State != "ready" || len(r.notices) != 1 {
			t.Errorf("late %v: held for %+v, %s, notices %q", late, d.HeldFor, d.State, r.notices)
		}
		// Too late: s2 had been handed it, so it isn't ready to send any more,
		// though the one for nobody has come back.
		s.Undelivered("t2", []string{"held"}, "session")
		s.Delivered("t2", "s2", []string{"held"})
		if d := r.get(r.here, "d1"); d.ToldTo != "s2" {
			t.Errorf("late %v: told to %q", late, d.ToldTo)
		}
	}
}

// What was held for a tab that never asked goes home however the hold ends.
func TestAHoldThatEndsSendsTheDecisionHome(t *testing.T) {
	for name, end := range map[string]func(*Sender){
		"closed":          func(s *Sender) { s.Closed("t2") },
		"never back":      func(s *Sender) { s.giveUp() },
		"another session": func(s *Sender) { s.Awaited("t2", "s3"); s.Here("t2", "s3") },
	} {
		r := newRig(t)
		r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
		r.stolen(r.here, "d1", "s2")
		d := r.get(r.here, "d1")
		d.HeldFor = &store.HeldFor{Tab: "t2", Session: "s2", At: now(), As: asAnswer, Delivery: "held"}
		r.write(r.here, d)
		s := r.repairer(tabInfo{ID: "t1", Session: "s1"})
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		end(s)
		if d := r.get(r.here, "d1"); d.Session != "s1" || d.HeldFor != nil || len(r.host.delivers()) != 0 {
			t.Errorf("%s: on %s, held for %+v, %d sent", name, d.Session, d.HeldFor, len(r.host.delivers()))
		}
	}
}

// Only the plugin restarted, and InOut hands over what it had queued before the
// plugin has taken it up.
func TestWhatInOutHandsOverMeanwhileIsNotSentAgain(t *testing.T) {
	for _, before := range []bool{true, false} {
		r := newRig(t)
		d := r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
		d.HeldFor = &store.HeldFor{Tab: "t1", Session: "s1", At: now(), As: asAnswer, Delivery: "held"}
		r.write(r.here, d)
		s := r.repairer()
		if before {
			s.Delivered("t1", "s1", []string{"held"})
		}
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		if !before {
			s.Delivered("t1", "s1", []string{"held"})
		}
		s.Awaited("t1", "s1")
		s.Here("t1", "s1")
		if n := len(r.host.delivers()); n != 0 {
			t.Errorf("before %v: sent again", before)
		}
		if d := r.get(r.here, "d1"); d.HeldFor != nil || d.ToldTo != "s1" {
			t.Errorf("before %v: held for %+v, told to %q", before, d.HeldFor, d.ToldTo)
		}
	}
}

// One delivery can hold an answer of the tab's own beside one that isn't. The
// tab's own is queued again under the same id, which takes the other's place.
func TestADeliveryThatIsPartlyAstrayStillGoes(t *testing.T) {
	r := newRig(t)
	r.asked(r.here, r.talk("s1"), "t1", "s1", "ready")
	r.asked(r.here, r.talk("s2"), "t2", "s2", "ready")
	r.stolen(r.here, "d1", "s2")
	for _, id := range []string{"d1", "d2"} {
		d := r.get(r.here, id)
		d.HeldFor = &store.HeldFor{Tab: "t2", Session: "s2", At: now(), As: asAnswer, Delivery: "held"}
		r.write(r.here, d)
	}
	s := r.repairer(tabInfo{ID: "t1", Session: "s1"}, tabInfo{ID: "t2", Session: "s2"})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	ds := r.host.delivers()
	if len(ds) != 1 || ds[0]["id"] != "held" || ds[0]["session"] != "s2" {
		t.Fatalf("sent %v", ds)
	}
	if text := fmt.Sprint(ds[0]["text"]); !strings.Contains(text, "d2") || strings.Contains(text, "d1") {
		t.Errorf("sent %q", text)
	}
	r.isOn(r.here, "d1", "s1")
	if d := r.get(r.here, "d2"); d.HeldFor == nil {
		t.Error("d2 is no longer on its way")
	}
}
