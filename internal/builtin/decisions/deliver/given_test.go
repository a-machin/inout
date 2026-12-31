package deliver

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// What Claude was given while the plugin wasn't there to hear of it. InOut
// forgets it too when it restarts, and so does the mod when it's reloaded, so
// only the conversation says so.

// held is d on its way to session in tab, as when the plugin stopped.
func (r *rig) held(st *store.Store, d *store.Decision, tab, session, as, delivery string) {
	r.t.Helper()
	d.HeldFor = &store.HeldFor{Tab: tab, Session: session, At: now(), As: as, Delivery: delivery}
	r.write(st, d)
}

func soon(n int) time.Time { return time.Now().Add(time.Duration(n) * 10 * time.Millisecond) }

func (k *talk) attach(a map[string]any, at time.Time) {
	b, _ := json.Marshal(map[string]any{"type": "attachment", "timestamp": stamp(at), "attachment": a})
	k.lines = append(k.lines, string(b))
	k.line("user", "on", at)
}

func TestAnAnswerClaudeHasIsNotSentAgainAfterARestart(t *testing.T) {
	text := Pointer([]string{"d1"}, nil, nil)
	for name, give := range map[string]func(k *talk){
		"as a prompt":            func(k *talk) { k.line("user", text, soon(1)) },
		"queued while it worked": func(k *talk) { k.attach(map[string]any{"type": "queued_command", "prompt": text}, soon(1)) },
		"by a hook": func(k *talk) {
			k.attach(map[string]any{"type": "hook_additional_context", "content": []string{text}}, soon(1))
		},
		"an overrule": func(k *talk) { k.line("user", Pointer(nil, nil, []string{"d1"}), soon(1)) },
	} {
		for _, back := range []bool{true, false} { // whether InOut lists the tab yet
			t.Run(fmt.Sprint(name, ", listed ", back), func(t *testing.T) {
				r := newRig(t)
				k := r.talk("s1")
				r.held(r.here, r.asked(r.here, k, "t1", "s1", "ready"), "t1", "s1", asAnswer, "held")
				give(k)
				var tabs []tabInfo
				if back {
					tabs = append(tabs, tabInfo{ID: "t1", Session: "s1"})
				}
				s := r.repairer(tabs...)
				if err := s.Start(); err != nil {
					t.Fatal(err)
				}
				s.Awaited("t1", "s1")
				s.Here("t1", "s1")
				s.giveUp()
				if ds := r.host.delivers(); len(ds) != 0 {
					t.Errorf("sent again: %v", ds)
				}
				if d := r.get(r.here, "d1"); d.HeldFor != nil || d.ToldAt == "" || d.ToldTo != "s1" || d.State != "ready" {
					t.Errorf("held for %+v, told %q to %q, %s", d.HeldFor, d.ToldAt, d.ToldTo, d.State)
				}
				if len(r.notices) != 0 {
					t.Errorf("told the person %q", r.notices)
				}
				s.Read(r.here.Dir(), "d1", "s1")
				if d := r.get(r.here, "d1"); d.State != "sent" {
					t.Errorf("once read it's %s", d.State)
				}
			})
		}
	}
}

// Read too before the plugin stopped, it's done with.
func TestAnAnswerClaudeHasReadIsSentAfterARestart(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	d := r.asked(r.here, k, "t1", "s1", "ready")
	r.held(r.here, d, "t1", "s1", asAnswer, "held")
	k.line("user", Pointer([]string{"d1"}, nil, nil), soon(1))
	k.call("get", "d1, this session:\n{\n  \"createdAt\": \""+d.CreatedAt+"\"\n}", soon(2), soon(3))
	if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.host.delivers()); n != 0 {
		t.Errorf("sent again %d times", n)
	}
	if d := r.get(r.here, "d1"); d.State != "sent" || d.HeldFor != nil {
		t.Errorf("%s, held for %+v", d.State, d.HeldFor)
	}
}

// What the conversation doesn't show it was given still goes, and nothing else.
func TestOnlyWhatClaudeDoesNotHaveIsSentAfterARestart(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	k.line("user", Pointer([]string{"d2"}, nil, nil), time.Now().Add(-time.Minute)) // an earlier answer to it
	for i := 1; i <= 3; i++ {
		r.held(r.here, r.asked(r.here, k, "t1", "s1", "ready"), "t1", "s1", asAnswer, fmt.Sprint("held", i))
	}
	k.line("user", Pointer([]string{"d1"}, nil, nil), soon(1))
	k.line("user", "The person answered d3 in garden-89abcdef and d9 in garden-89abcdef in the decisions pane.", soon(1))
	if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
		t.Fatal(err)
	}
	var ids []any
	for _, d := range r.host.delivers() {
		ids = append(ids, d["id"])
	}
	if fmt.Sprint(ids) != "[held2 held3]" {
		t.Errorf("sent %v", ids)
	}
}

// A question isn't put again either. Its reply is kept: from the conversation
// when that turn is over, else at its stop.
func TestAQuestionClaudeHasIsNotAskedAgainAfterARestart(t *testing.T) {
	for _, over := range []bool{true, false} {
		r := newRig(t)
		k := r.talk("s1")
		d := r.asked(r.here, k, "t1", "s1", "open")
		k.line("user", Pointer(nil, []string{"d1"}, nil), time.Now().Add(-time.Minute)) // one asked before
		d.Thread = []store.ThreadEntry{{Who: "person", Text: "Why here?", At: now()}}
		r.held(r.here, d, "t1", "s1", asQuestion, "held")
		k.line("user", Pointer(nil, []string{"d1"}, nil), soon(1))
		k.line("assistant", []any{map[string]any{"type": "text", "text": "It's nearest."}}, soon(2))
		if over {
			k.line("system", "", soon(3))
		}
		s := r.repairer(tabInfo{ID: "t1", Session: "s1"})
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		if n := len(r.host.delivers()); n != 0 {
			t.Errorf("over %v: asked again", over)
		}
		if !over {
			if d := r.get(r.here, "d1"); d.HeldFor != nil || len(d.Thread) != 1 {
				t.Errorf("before its stop: %+v, %+v", d.HeldFor, d.Thread)
			}
			k.line("system", "", soon(3))
			s.Stop("t1", "s1", k.path)
			s.stops.Wait()
		}
		d = r.get(r.here, "d1")
		if d.HeldFor != nil || len(d.Thread) != 2 || d.Thread[1].Who != "claude" || d.Thread[1].Text != "It's nearest." {
			t.Errorf("over %v: held for %+v, thread %+v", over, d.HeldFor, d.Thread)
		}
	}
}

// A pointer names no repository when it's for one, so with the same id held from
// two it doesn't say which it was. Neither is taken as given.
func TestAPointerForEitherRepositoryCountsForNeither(t *testing.T) {
	for _, state := range []string{"ready", "open"} {
		r := newRig(t)
		k := r.talk("s1")
		as, text := asAnswer, Pointer([]string{"d1"}, nil, nil)
		if state == "open" {
			as, text = asQuestion, Pointer(nil, []string{"d1"}, nil)
		}
		for i, st := range []*store.Store{r.here, r.there} {
			d := r.asked(st, k, "t1", "s1", state)
			if state == "open" {
				d.Thread = []store.ThreadEntry{{Who: "person", Text: "Why here?", At: now()}}
			}
			r.held(st, d, "t1", "s1", as, fmt.Sprint("held", i+1))
		}
		k.line("user", text, soon(1))
		if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
			t.Fatal(err)
		}
		if n := len(r.host.delivers()); n != 2 {
			t.Errorf("%s: sent %d, want both", state, n)
		}
		for _, st := range []*store.Store{r.here, r.there} {
			if d := r.get(st, "d1"); d.ToldAt != "" {
				t.Errorf("%s: %s taken as given", state, st.Dir())
			}
		}
	}
}

// An answer the conversation before a /clear was given isn't one the new
// conversation has, so the person can send it.
func TestAnAnswerGivenBeforeAClearCanBeSentAfterARestart(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	r.talk("s2")
	d := r.asked(r.here, k, "t1", "s1", "ready")
	r.held(r.here, d, "t1", "s1", asAnswer, "held")
	d.Session, d.MovedFrom = "s2", "s1"
	r.write(r.here, d)
	k.line("user", Pointer([]string{"d1"}, nil, nil), soon(1))
	if err := r.repairer(tabInfo{ID: "t1", Session: "s2"}).Start(); err != nil {
		t.Fatal(err)
	}
	if d := r.get(r.here, "d1"); d.ToldAt != "" || d.HeldFor != nil || d.State != "ready" {
		t.Errorf("told %q, held for %+v, %s", d.ToldAt, d.HeldFor, d.State)
	}
	if len(r.notices) != 1 {
		t.Errorf("told the person %q", r.notices)
	}
}

// A question's reply is what ended its own turn, whatever has been said since,
// and one cut short has none, so it's asked again.
func TestTheReplyKeptAfterARestartIsThatTurns(t *testing.T) {
	say := func(text string) []any { return []any{map[string]any{"type": "text", "text": text}} }
	for _, x := range []struct {
		says  string
		turn  func(k *talk)
		reply string
		sent  int
	}{
		{"another turn since", func(k *talk) {
			k.line("assistant", say("It's nearest."), soon(2))
			k.line("system", "", soon(3))
			k.line("user", "now fix the build", soon(4))
			k.line("assistant", say("Build fixed."), soon(5))
			k.line("system", "", soon(6))
		}, "It's nearest.", 0},
		{"with no system line between", func(k *talk) {
			k.line("assistant", say("It's nearest."), soon(2))
			k.line("user", "now fix the build", soon(4))
			k.line("assistant", say("Build fixed."), soon(5))
		}, "It's nearest.", 0},
		{"cut short", func(k *talk) {
			k.line("user", "now fix the build", soon(4))
			k.line("assistant", say("Build fixed."), soon(5))
			k.line("system", "", soon(6))
		}, "", 1},
	} {
		r := newRig(t)
		k := r.talk("s1")
		d := r.asked(r.here, k, "t1", "s1", "open")
		d.Thread = []store.ThreadEntry{{Who: "person", Text: "Why here?", At: now()}}
		r.held(r.here, d, "t1", "s1", asQuestion, "held")
		k.line("user", Pointer(nil, []string{"d1"}, nil), soon(1))
		x.turn(k)
		if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
			t.Fatal(err)
		}
		got := ""
		if d := r.get(r.here, "d1"); len(d.Thread) > 1 {
			got = d.Thread[1].Text
		}
		if n := len(r.host.delivers()); got != x.reply || n != x.sent {
			t.Errorf("%s: kept %q, asked again %d times", x.says, got, n)
		}
	}
}

// A question whose turn isn't over waits for a stop of the session it was put
// to. Another's in the same tab is no reply to it, and the person is told.
func TestAnotherSessionsReplyIsNotKeptAfterARestart(t *testing.T) {
	for _, moved := range []string{"before the start", "after it"} {
		r := newRig(t)
		k := r.talk("s1")
		other := r.talk("s2")
		d := r.asked(r.here, k, "t1", "s1", "open")
		d.Thread = []store.ThreadEntry{{Who: "person", Text: "Why here?", At: now()}}
		r.held(r.here, d, "t1", "s1", asQuestion, "held")
		k.line("user", Pointer(nil, []string{"d1"}, nil), soon(1))
		on := "s1"
		if moved == "before the start" {
			on = "s2"
		}
		s := r.repairer(tabInfo{ID: "t1", Session: on})
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		other.line("assistant", []any{map[string]any{"type": "text", "text": "Build fixed."}}, soon(5))
		other.line("system", "", soon(6))
		s.Stop("t1", "s2", other.path)
		s.stops.Wait()
		if d := r.get(r.here, "d1"); len(d.Thread) != 1 || d.HeldFor != nil {
			t.Errorf("%s: thread %+v, held for %+v", moved, d.Thread, d.HeldFor)
		}
		if len(r.notices) != 1 || !strings.Contains(r.notices[0], "Ask again") {
			t.Errorf("%s: told the person %q", moved, r.notices)
		}
	}
}

// The plugin's own note that an answer was given in chat isn't a question.
func TestALineThePluginWroteIsNotAQuestion(t *testing.T) {
	d := &store.Decision{HeldFor: &store.HeldFor{At: stamp(soon(9))}, Thread: []store.ThreadEntry{
		{Who: "person", Text: "Why here?", At: stamp(soon(1))}, {Who: "person", Text: "Answered in chat: here", At: stamp(soon(5))}}}
	if got, want := lastAsked(d), parseTime(d.Thread[0].At); !got.Equal(want) {
		t.Errorf("last asked %v, want %v", got, want)
	}
}

// The repair before a restart's sending goes by the same rule: an answer to the
// same id in another repository isn't this one's, however far that has moved.
func TestARepairTakesNoOtherRepositorysAnswerAsGiven(t *testing.T) {
	for _, away := range []bool{false, true} {
		r := newRig(t)
		k := r.talk("s1")
		r.talk("s2")
		r.asked(r.here, k, "t1", "s1", "ready")
		r.asked(r.there, k, "t1", "s1", "ready")
		if away {
			d := r.get(r.here, "d1")
			d.Session, d.MovedFrom = "s8", "s7"
			r.write(r.here, d)
		}
		r.stolen(r.there, "d1", "s2")
		k.line("user", Pointer([]string{"d1"}, nil, nil), soon(1))
		s := r.repairer(tabInfo{ID: "t1", Session: "s1"})
		r.repair(s)
		r.isOn(r.there, "d1", "s1")
		if d := r.get(r.there, "d1"); d.State != "ready" {
			t.Errorf("moved away %v: %s, though Claude may only have the other's", away, d.State)
		}
	}
}

// One moved on by /clear twice, or that can't be read, may still be whose it was.
func TestAPointerCountsForNeitherWhereverTheOtherIs(t *testing.T) {
	for _, other := range []string{"moved twice", "unreadable"} {
		r := newRig(t)
		k := r.talk("s1")
		d := r.asked(r.here, k, "t1", "s1", "sent")
		if d.Session, d.MovedFrom, d.Tab = "s3", "s2", "t9"; other == "moved twice" {
			r.write(r.here, d)
		} else if err := os.WriteFile(filepath.Join(r.here.Dir(), "d1.json"), []byte("{"), 0o644); err != nil {
			t.Fatal(err)
		}
		r.held(r.there, r.asked(r.there, k, "t1", "s1", "ready"), "t1", "s1", asAnswer, "held")
		k.line("user", Pointer([]string{"d1"}, nil, nil), soon(1))
		if err := r.repairer(tabInfo{ID: "t1", Session: "s1"}).Start(); err != nil {
			t.Fatal(err)
		}
		if n := len(r.host.delivers()); n != 1 {
			t.Errorf("%s: sent %d times, want once", other, n)
		}
	}
}

// Words said on the way aren't the reply while a tool still runs after them.
func TestTextBeforeAToolIsNotTheReply(t *testing.T) {
	r := newRig(t)
	k := r.talk("s1")
	from := time.Now()
	soon := func(n int) time.Time { return from.Add(time.Duration(n) * time.Second) }
	k.line("user", Pointer(nil, []string{"d1"}, nil), from)
	k.line("assistant", []any{map[string]any{"type": "text", "text": "Let me look."}}, soon(2))
	k.line("system", "", soon(3))
	for i, x := range []map[string]any{{"type": "tool_use", "id": "a", "name": "Read"}, {"type": "tool_result", "tool_use_id": "a"}} {
		k.line([]string{"assistant", "user"}[i], []any{x}, soon(4+i))
		if text, over, err := turnReply(k.path, parseTime(stamp(from))); over || err != nil {
			t.Errorf("taken as over with %q, %v", text, err)
		}
	}
}
