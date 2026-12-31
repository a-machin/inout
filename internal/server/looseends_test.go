package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

func setEnds(t *testing.T, srv *Server, id string, ends ...string) (answer, fail string) {
	t.Helper()
	if ends == nil {
		ends = []string{}
	}
	return opCall(t, srv, "loose-ends", id, map[string]any{"ends": ends})
}

func looseIn(srv *Server, ts *Tabs, id string) protocol.LooseEnds {
	if l := looseEndsOf(ts.Get(id).Record); l != nil {
		return *l
	}
	return protocol.LooseEnds{}
}

func TestLooseEndsAreRecorded(t *testing.T) {
	srv, ts, id, dir, pid := sessionNotesServer(t)
	at := time.Date(2026, 12, 31, 14, 2, 0, 0, time.UTC)
	srv.clock = func() time.Time { return at }
	for _, c := range []struct {
		ends, want []string
		answer     string
	}{
		{[]string{"debug logging in till.go", " no test for\na narrow till ", ""}, []string{"debug logging in till.go", "no test for a narrow till"}, "Recorded 2 loose ends."},
		{[]string{"debug logging in till.go"}, []string{"debug logging in till.go"}, "Recorded 1 loose end."},
		{nil, nil, "No loose ends."},
	} {
		if got, fail := setEnds(t, srv, id, c.ends...); fail != "" || got != c.answer {
			t.Fatalf("%q: answer %q, error %q", c.ends, got, fail)
		}
		if got := looseIn(srv, ts, id); !slices.Equal(got.Ends, c.want) || len(c.want) > 0 && got.At != at.Unix() {
			t.Fatalf("%q: shows %+v", c.ends, got)
		}
	}
	setEnds(t, srv, id, "Not run.\x1b]0;SECRET\x07")
	if got := looseIn(srv, ts, id).Ends; !slices.Equal(got, []string{"Not run. (11 hidden characters taken out)"}) {
		t.Fatalf("words in a code left %q", got)
	}
	setEnds(t, srv, id, "the key is password: hunter2horse\x1b[31m")
	if got := looseIn(srv, ts, id).Ends; len(got) != 1 || strings.Contains(got[0], "hunter2horse") || strings.Contains(got[0], "\x1b") {
		t.Fatalf("not cleaned: %q", got)
	}
	for _, info := range srv.tabsMessage(ts.List()).Tabs {
		if info.ID == id && (info.LooseEnds == nil || len(info.LooseEnds.Ends) != 1) {
			t.Fatalf("windows aren't told: %+v", info.LooseEnds)
		}
	}
	if closedRecord(ts.Get(id).Record).LooseEnds == nil {
		t.Error("lost when the tab closes")
	}
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Cwd: dir, Reason: "clear"})
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: dir, Source: "clear"})
	if got := looseIn(srv, ts, id); got.Count() != 0 {
		t.Fatalf("another conversation has them: %+v", got)
	}
}

func TestLooseEndsLimits(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	setEnds(t, srv, id, "keep")
	nine := strings.Split("a b c d e f g h i", " ")
	if _, fail := setEnds(t, srv, id, nine...); !strings.Contains(fail, "at most 8 loose ends") {
		t.Errorf("nine: %q", fail)
	}
	if _, fail := setEnds(t, srv, id, strings.Repeat("x", 161)); !strings.Contains(fail, "loose end 1 is 161 characters") {
		t.Errorf("a long one: %q", fail)
	}
	if got := looseIn(srv, ts, id).Ends; !slices.Equal(got, []string{"keep"}) {
		t.Errorf("a refusal changed them to %q", got)
	}
}

// What the user says is fine goes, and the agent can't put it back.
func TestLooseEndsThatAreFine(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	setEnds(t, srv, id, "a", "b")
	ts.looseEndsFine(id, srv.now())
	if got := looseIn(srv, ts, id); got.Count() != 0 {
		t.Fatalf("still there: %+v", got)
	}
	got, _ := setEnds(t, srv, id, "a", "c")
	if want := "Recorded 1 loose end. Left out 1 the user said is fine as it is. Don't send it again in other words."; got != want {
		t.Errorf("answer %q, want %q", got, want)
	}
	if got := looseIn(srv, ts, id).Ends; !slices.Equal(got, []string{"c"}) {
		t.Errorf("shows %q", got)
	}
	setEnds(t, srv, id, "a\u200b", "c")
	if got := looseIn(srv, ts, id).Ends; !slices.Equal(got, []string{"c"}) {
		t.Errorf("one that's fine came back with something hidden in it: %q", got)
	}
	setEnds(t, srv, id, "d\u200b")
	ts.looseEndsFine(id, srv.now())
	setEnds(t, srv, id, "d", "d\u200b\u200b")
	if got := looseIn(srv, ts, id).Ends; len(got) != 0 {
		t.Errorf("one that's fine came back without what was hidden in it: %q", got)
	}
	setEnds(t, srv, id, "\u200b", "e", "e\u200b")
	if got := looseIn(srv, ts, id).Ends; !slices.Equal(got, []string{"e"}) {
		t.Errorf("one with nothing to see, or the same twice, shows: %q", got)
	}
	if _, fail := setEnds(t, srv, id, strings.Repeat("(9 hidden characters taken out) ", 8)); fail == "" {
		t.Error("what it says itself didn't count in its length")
	}
}

// What it says it didn't test counts, until it has something else to do.
func TestNotTestedIsALooseEnd(t *testing.T) {
	srv, ts, id, _, _ := sessionNotesServer(t)
	answer := func(first string) {
		ts.update(id, func(r *store.TabRecord) bool {
			c := *r.Claude
			c.State, c.WorkFrom = claude.Done, time.Time{}
			r.Claude, r.ClosingAnswers = &c, &store.ClosingAnswers{Session: "s1", At: srv.now().Unix(), Answers: []string{first, "Old", "Slow"}}
			return true
		})
	}
	answer("")
	if got := looseIn(srv, ts, id); got.Count() != 0 {
		t.Fatalf("nothing untested counts: %+v", got)
	}
	answer("The refund")
	setEnds(t, srv, id, "a")
	if got := looseIn(srv, ts, id); got.NotTested != "The refund" || got.Count() != 2 {
		t.Fatalf("%+v", got)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.WorkFrom = srv.now() })
	if got := looseIn(srv, ts, id); got.NotTested != "" || got.Count() != 1 {
		t.Fatalf("about older work, and still counts: %+v", got)
	}
	answer("The refund")
	ts.looseEndsFine(id, srv.now())
	if got := looseIn(srv, ts, id); got.Count() != 0 {
		t.Fatalf("fine as it is, and still counts: %+v", got)
	}
}

// Sent back on low too, as the user asked, and not while it's busy.
func TestSentBackToFinish(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	srv.spend.Set(spend.Low)
	if err := srv.finishLooseEnds(id); err == nil || !strings.Contains(err.Error(), "no loose ends") {
		t.Fatalf("with none: %v", err)
	}
	setEnds(t, srv, id, "debug logging in till.go")
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	if err := srv.finishLooseEnds(id); err == nil {
		t.Fatal("typed into one that's working")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Done })
	must(t, srv.finishLooseEnds(id))
	eventually(t, 5*time.Second, "it to be typed", func() bool {
		s := screenOf(ts, id)
		return strings.Contains(s, "The user now wants the loose ends") && strings.Contains(s, "1. debug logging in till.go.")
	})
	if got := looseIn(srv, ts, id).Ends; len(got) != 1 {
		t.Errorf("gone before it said they're done: %q", got)
	}
}

// Not testing something is one line of an answer, and still left once the
// session has gone back to it.
func TestSentBackKeepsWhatItDidntTest(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.State, c.WorkFrom = claude.Done, time.Time{}
		r.Claude, r.ClosingAnswers = &c, &store.ClosingAnswers{Session: c.ID, At: srv.now().Unix(), Answers: []string{"The\nrefund", "", ""}}
		return true
	})
	must(t, srv.finishLooseEnds(id))
	changeClaude(ts, id, func(c *claude.Session) { c.WorkFrom = srv.now() })
	if got := looseIn(srv, ts, id); !slices.Equal(got.Ends, []string{"not tested: The refund"}) || got.NotTested != "" {
		t.Fatalf("%+v", got)
	}
	if text := looseEndsText(looseIn(srv, ts, id).Ends); strings.Contains(text, "\n") {
		t.Errorf("more than a line: %q", text)
	}
}

func TestTestedAll(t *testing.T) {
	for answer, want := range map[string]bool{
		"Nothing - I ran the whole suite.": true, "None: all of it ran.": true, "**Nothing**, it all ran": true,
		"Nothing on Windows": false, "Nothing, except the refund": false, "Nothing. I couldn't run the last one": false,
		"No, the refund": false, "The refund": false,
	} {
		if got := testedAll(answer); got != want {
			t.Errorf("%q: %v", answer, got)
		}
	}
}

// Nobody is told it's finished with nothing left.
func TestLooseEndsAreLeft(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	setEnds(t, srv, id, "debug logging in till.go", "b")
	holds, _ := srv.leftInTab(ts.Get(id))
	if want := `2 loose ends it says it left, the first "debug logging in till.go"`; !slices.Contains(holds, want) {
		t.Errorf("left %q", holds)
	}
}

// A session is told to say on high alone, and an agent that can't isn't.
func TestToldAboutLooseEnds(t *testing.T) {
	srv, _, id, _, _ := sessionNotesServer(t)
	if got := srv.startInstructions(id); !strings.Contains(got, "loose_ends") {
		t.Errorf("on high: %q", got)
	}
	srv.tabs.update(id, func(r *store.TabRecord) bool { r.FloatOf = "x"; return true })
	if got := srv.startInstructions(id); strings.Contains(got, "loose_ends") {
		t.Errorf("in a float, which has none: %q", got)
	}
	srv.tabs.update(id, func(r *store.TabRecord) bool { r.FloatOf, r.Kind = "", agentKind; return true })
	if got := srv.startInstructions(id); strings.Contains(got, "loose_ends") {
		t.Errorf("another agent: %q", got)
	}
	srv.tabs.update(id, func(r *store.TabRecord) bool { r.Kind = "claude"; return true })
	srv.spend.Set(spend.Low)
	if got := srv.startInstructions(id); strings.Contains(got, "loose_ends") {
		t.Errorf("on low: %q", got)
	}
}
