package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// said is a line of a transcript, at.
func transcriptLine(kind string, at time.Time) string {
	kind, sub, _ := strings.Cut(kind, "/")
	return fmt.Sprintf(`{"type":%q,"subtype":%q,"timestamp":%q}`, kind, sub, at.UTC().Format(time.RFC3339Nano)) + "\n"
}

// unheard is a session brought back while no server was there to hear its
// hooks: its Claude runs and is at its empty box, and InOut knows neither its
// process nor what it's doing. Its conversation ended an hour ago.
func unheard(t *testing.T) (srv *Server, ts *Tabs, id, out, transcript string) {
	t.Helper()
	was := hookLimit
	hookLimit = 0
	t.Cleanup(func() { hookLimit = was })
	srv, ts, dir := forumServer(t)
	id, out = sessionTab(t, ts, dir, "1B1", "")
	transcript = filepath.Join(dir, "s-1B1.jsonl")
	ago := time.Now().Add(-time.Hour)
	says(t, transcript, transcriptLine("user", ago), transcriptLine("assistant", ago), transcriptLine("system/turn_duration", ago))
	ts.update(id, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s-1B1", Transcript: transcript}
		r.ClaudeSession, r.Argv = "s-1B1", []string{"claude", "--resume", "s-1B1"}
		return true
	})
	return srv, ts, id, out, transcript
}

func says(t *testing.T, transcript string, lines ...string) {
	t.Helper()
	if err := os.WriteFile(transcript, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// looks has InOut look for such sessions as often as finding one takes.
func looks(ts *Tabs) {
	for range 5 {
		ts.findClaudes()
	}
}

func postTo1B(t *testing.T, srv *Server, text string) work.Post {
	t.Helper()
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "note", Text: text, Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestASessionInOutHeardNothingFromIsFound(t *testing.T) {
	srv, ts, id, out, _ := unheard(t)
	waiting := postTo1B(t, srv, "It returns 409.")
	time.Sleep(200 * time.Millisecond)
	if typed(out) != "" || claudeAtPrompt(ts.Get(id)) {
		t.Fatalf("known before InOut looked: typed %q", typed(out))
	}
	looks(ts)
	tab := ts.Get(id)
	if c := tab.Record.Claude; c.PID != tab.Term.ProgramPID() || c.State != "" || !c.TurnOver() || !claudeAtPrompt(tab) {
		t.Fatalf("not found: %+v", c)
	}
	eventually(t, 5*time.Second, "the post that waited", func() bool { return strings.Contains(typed(out), wakeText(waiting)) })
	looks(ts)
	srv.stopped(id)
	time.Sleep(300 * time.Millisecond)
	if n := strings.Count(typed(out), wakeText(waiting)); n != 1 {
		t.Fatalf("typed %d times", n)
	}
}

// One whose hooks were heard, and has had no turn since, is given posts too.
func TestASessionBackFromARestartIsWokenForAPost(t *testing.T) {
	srv, ts, id, out, _ := unheard(t)
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	looks(ts)
	p := postTo1B(t, srv, "It returns 409.")
	eventually(t, 5*time.Second, "the post", func() bool { return strings.Contains(typed(out), wakeText(p)) })
}

// A record with nothing of its Claude is given one.
func TestASessionWithNoClaudeInItsRecordIsFound(t *testing.T) {
	srv, ts, id, _, transcript := unheard(t)
	projects := filepath.Join(ts.homeOfClaude(), ".claude", "projects", "x")
	if err := os.MkdirAll(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(transcript)
	says(t, filepath.Join(projects, "s-1B1.jsonl"), string(b))
	ts.update(id, func(r *store.TabRecord) bool { r.Claude = nil; return true })
	looks(ts)
	c := ts.Get(id).Record.Claude
	if c == nil || c.ID != "s-1B1" || c.PID == 0 || !c.TurnOver() || c.Transcript != filepath.Join(projects, "s-1B1.jsonl") {
		t.Fatalf("got %+v", c)
	}
	_ = srv
}

// Nothing is typed into one that may be doing something, asks something or
// has something typed in it, and what InOut can't tell it leaves.
func TestWhatIsntTakenAsAtRest(t *testing.T) {
	now := time.Now().Add(time.Minute) // after its Claude started
	ago := now.Add(-time.Hour)
	gone := strings.Repeat("\n", 80) // the box has scrolled away
	for name, c := range map[string]struct {
		screen string
		lines  []string
		record func(r *store.TabRecord)
		pid    bool // its process is known all the same
	}{
		"part way through a turn since": {lines: []string{transcriptLine("system/turn_duration", ago), transcriptLine("user", now)}, pid: true},
		"a line half written":           {lines: []string{transcriptLine("system/turn_duration", ago), `{"type":"us`}, pid: true},
		"no transcript":                 {record: func(r *store.TabRecord) { r.Claude.Transcript += "x" }, pid: true},
		"half typed":                    {screen: strings.Replace(idleBox, "❯ ", "❯ half a thou", 1), pid: true},
		"working":                       {screen: strings.Replace(idleBox, "auto mode on", "auto mode on · esc to interrupt", 1), pid: true},
		"work in the background":        {screen: strings.Replace(idleBox, "auto mode on", "auto mode on · 1 shell", 1), pid: true},
		"a question":                    {screen: gone + "Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\nEsc to cancel\n"},
		"asking to trust the folder":    {screen: gone + "Do you trust the files in this folder?\n\n ❯ 1. Yes, proceed\n   2. No, exit\n\n Enter to confirm · Esc to exit\n"},
		"asking to sign in":             {screen: gone + "Select login method:\n\n ❯ 1. Claude account with subscription\n   2. Anthropic Console account\n"},
		"at a usage limit":              {screen: idleBox + "What do you want to do?\n\n ❯ 1. Stop and wait for limit to reset\n   2. Upgrade your plan\n\n Enter to confirm · Esc to cancel\n"},
		"asking how to resume":          {screen: gone + "This session is 5d old.\n\n ❯ 1. Resume from summary\n   2. Resume full session as-is\n"},
		"picking what to resume":        {screen: gone + "Resume Session\n╭────────────────────────────────────╮\n│ ⌕ Search…                          │\n╰────────────────────────────────────╯\n❯ Work on the parser\n  2 days ago\n"},
		"cleared":                       {record: func(r *store.TabRecord) { r.Claude.ID = "another" }, pid: true},
		"stopped on an error":           {record: func(r *store.TabRecord) { r.Claude.State = claude.Error }, pid: true},
		"not started as Claude":         {record: func(r *store.TabRecord) { r.Argv = []string{"/bin/sh"} }},
		"waking":                        {record: func(r *store.TabRecord) { r.Waking = true }},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, id, out, transcript := unheard(t)
			if c.lines != nil {
				says(t, transcript, c.lines...)
			}
			if c.record != nil {
				ts.update(id, func(r *store.TabRecord) bool {
					s := *r.Claude
					r.Claude = &s
					c.record(r)
					return true
				})
			}
			if c.screen != "" {
				was := typed(out)
				paint(t, srv, id, c.screen)
				// It shows before all of it is in the file, on a busy Mac.
				eventually(t, busy, "the screen to be written down", func() bool { return len(typed(out)) >= len(was)+len(c.screen) })
			}
			before := typed(out)
			looks(ts)
			postTo1B(t, srv, "It returns 409.")
			time.Sleep(300 * time.Millisecond)
			got := ts.Get(id).Record.Claude
			if got.TurnOver() || (got.PID != 0) != c.pid {
				t.Errorf("taken as %+v", got)
			}
			if typed(out) != before {
				t.Errorf("typed %q", strings.TrimPrefix(typed(out), before))
			}
		})
	}
}

// One that had a turn while no server listened, and finished it, is at rest.
func TestATurnNobodyHeardIsOver(t *testing.T) {
	_, ts, id, _, transcript := unheard(t)
	now := time.Now().Add(time.Minute)
	says(t, transcript, transcriptLine("user", now), transcriptLine("assistant", now), transcriptLine("system/turn_duration", now))
	looks(ts)
	if c := ts.Get(id).Record.Claude; !c.TurnOver() {
		t.Fatalf("got %+v", c)
	}
}

// One killed part way through a turn has nothing going once it's back.
func TestATurnCutOffBeforeItCameBackIsOver(t *testing.T) {
	_, ts, id, _, transcript := unheard(t)
	says(t, transcript, transcriptLine("user", time.Now().Add(-time.Hour)))
	looks(ts)
	if c := ts.Get(id).Record.Claude; !c.TurnOver() {
		t.Fatalf("got %+v", c)
	}
}

// Its first hook may only be late: taken for a second one, it would say the
// session had moved to another conversation.
func TestAHookThatMayStillComeIsWaitedFor(t *testing.T) {
	_, ts, id, _, _ := unheard(t)
	hookLimit = time.Hour
	looks(ts)
	if c := ts.Get(id).Record.Claude; c.PID != 0 || c.TurnOver() {
		t.Fatalf("got %+v", c)
	}
}

// A post too old to matter, or to everyone, waits for its next prompt.
func TestOldPostsDontWakeOneJustFound(t *testing.T) {
	srv, ts, id, out, _ := unheard(t)
	ts.update(id, func(r *store.TabRecord) bool { r.Created = 1; return true })
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		to string
		at time.Time
	}{{"1B", time.Now().Add(-25 * time.Hour)}, {"all", time.Now().Add(-time.Minute)}} {
		if _, err := pf.forum.Post(work.Post{From: work.From{Key: "1C1"}, Kind: "note", Text: "Hello", Affects: []string{p.to}}, p.at); err != nil {
			t.Fatal(err)
		}
	}
	looks(ts)
	srv.stopped(id)
	time.Sleep(300 * time.Millisecond)
	if !ts.Get(id).Record.Claude.TurnOver() || typed(out) != "" {
		t.Fatalf("typed %q", typed(out))
	}
	if n, again := len(srv.pendingPosts(id)), len(srv.pendingPosts(id)); n != 2 || again != 0 {
		t.Errorf("its next prompt brings %d posts and the one after %d, want both and none", n, again)
	}
	p := postTo1B(t, srv, "New.")
	eventually(t, 5*time.Second, "a new post", func() bool { return strings.Contains(typed(out), wakeText(p)) })
}

// One that never settles is looked at less and less often, and one that's
// known no more.
func TestTheLooksGetFewer(t *testing.T) {
	srv, ts, id, _, _ := unheard(t)
	paint(t, srv, id, strings.Replace(idleBox, "❯ ", "❯ half a thou", 1))
	look := func() restLook {
		ts.mu.Lock()
		ts.tabs[id].restLook.next = time.Time{}
		ts.mu.Unlock()
		ts.findClaudes()
		ts.mu.Lock()
		defer ts.mu.Unlock()
		return ts.tabs[id].restLook
	}
	look() // its box has just come up, so the next look is at the next check
	last := time.Duration(0)
	for range 10 {
		got := look().wait
		if got < last || got == last && got != longestRest {
			t.Fatalf("waits %s after %s", got, last)
		}
		last = got
	}
	if last != longestRest {
		t.Errorf("waits %s at most", last)
	}
	paint(t, srv, id, idleBox)
	for range 3 {
		look()
	}
	if r := ts.Get(id).Record; notHeard(r) {
		t.Errorf("still looked at: %+v", r.Claude)
	}
}

// One that has had no turn, or was cleared, is looked at less often too.
func TestTheLooksGetFewerWithNothingToFind(t *testing.T) {
	for name, change := range map[string]func(r *store.TabRecord){
		"no transcript yet": func(r *store.TabRecord) { r.Claude.Transcript += "x" },
		"cleared":           func(r *store.TabRecord) { r.SwitchedPID = r.Claude.PID },
	} {
		t.Run(name, func(t *testing.T) {
			_, ts, id, _, _ := unheard(t)
			pid := ts.Get(id).Term.ProgramPID()
			ts.update(id, func(r *store.TabRecord) bool {
				c := *r.Claude
				c.PID = pid
				r.Claude = &c
				change(r)
				return true
			})
			looks(ts)
			ts.mu.Lock()
			defer ts.mu.Unlock()
			if l := ts.tabs[id].restLook; l.wait < claudeCheckEvery || !l.next.After(time.Now()) {
				t.Errorf("looked at again at once: %+v", l)
			}
		})
	}
}

// One whose turn nobody heard start has its box open as it works. What came
// of a wait, and a "carry on", aren't typed into it.
func TestNothingIsTypedIntoAnUnheardTurn(t *testing.T) {
	srv, ts, id, out, transcript := unheard(t)
	says(t, transcript, transcriptLine("user", time.Now().Add(time.Minute)))
	looks(ts)
	tab := ts.Get(id)
	if tab.Record.Claude.PID == 0 || srv.mayGive(tab) {
		t.Errorf("a wait's end may be typed into %+v", tab.Record.Claude)
	}
	if err := srv.typeResting(tab, "carry on", finishRests); err == nil || typed(out) != "" {
		t.Errorf("typed %q, error %v", typed(out), err)
	}
	now := time.Now().Add(time.Minute)
	says(t, transcript, transcriptLine("user", now), transcriptLine("system/turn_duration", now))
	ts.mu.Lock()
	ts.tabs[id].restLook = restLook{}
	ts.mu.Unlock()
	looks(ts)
	if !srv.mayGive(ts.Get(id)) {
		t.Errorf("not once it's over: %+v", ts.Get(id).Record.Claude)
	}
}

// A server that takes over a session found at rest looks again: a prompt may
// have come while there was none.
func TestRestIsntTrustedAfterASwap(t *testing.T) {
	_, ts, id, _, _ := unheard(t)
	looks(ts)
	if !ts.Get(id).Record.Claude.TurnOver() {
		t.Fatal("not found at rest")
	}
	tm, rec, launched, _, err := ts.bringBack(ts.Get(id).Record, false, func() {})
	if err != nil || launched {
		t.Fatalf("launched %v, %v", launched, err)
	}
	defer tm.Detach()
	if c := rec.Claude; c.TurnOver() || c.PID == 0 {
		t.Errorf("taken over as %+v", c)
	}
}

// Many found at once are taken one a look, so what waited for them doesn't
// start all their turns together.
func TestSessionsAreFoundOneALook(t *testing.T) {
	_, ts, id, _, transcript := unheard(t)
	dir := filepath.Dir(transcript)
	ids := []string{id}
	for _, key := range []string{"1C1", "1D1"} {
		other, _ := sessionTab(t, ts, dir, key, "")
		ts.update(other, func(r *store.TabRecord) bool {
			r.Claude = &claude.Session{ID: "s-" + key, Transcript: transcript}
			r.ClaudeSession, r.Argv = "s-"+key, []string{"claude", "--resume", "s-" + key}
			return true
		})
		ids = append(ids, other)
	}
	over := func() (known, n int) {
		for _, id := range ids {
			if c := ts.Get(id).Record.Claude; c.TurnOver() {
				n++
			}
			if ts.Get(id).Record.Claude.PID != 0 {
				known++
			}
		}
		return known, n
	}
	for i, want := range []struct{ known, rest int }{{0, 0}, {3, 0}, {3, 1}, {3, 2}, {3, 3}, {3, 3}} {
		ts.findClaudes()
		if known, n := over(); n != want.rest || known != want.known {
			t.Fatalf("after %d looks %d at rest and %d known, want %+v", i+1, n, known, want)
		}
	}
}

// One put to sleep before it had a turn is woken for a post as well.
func TestASleepingSessionWithNoStateIsWokenForAPost(t *testing.T) {
	srv, ts, id, transcript := sleeper(t)
	says(t, transcript, transcriptLine("user", time.Now().Add(-time.Hour)))
	wakesInto(t, drawBox+"; "+wokenCat())
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.State, c.Since = "", time.Time{}
		r.Claude = &c
		return true
	})
	if len(srv.sleepIdle(later2h())) != 1 {
		t.Fatal("it didn't go to sleep")
	}
	looks(ts)
	p := postTo1B(t, srv, "It returns 409.")
	eventually(t, 15*time.Second, "it to wake", func() bool { return ts.Get(id).Record.Waking && atEmptyPrompt(srv.screen(id)) })
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	waitWoken(t, wakeText(p))
}

// backFromARestart has the session in tab started again with its hook heard,
// and nothing known of it since.
func backFromARestart(t *testing.T, srv *Server, ts *Tabs, tab, key string) {
	t.Helper()
	was := hookLimit
	hookLimit = 0
	t.Cleanup(func() { hookLimit = was })
	transcript := filepath.Join(t.TempDir(), "s-"+key+".jsonl")
	ago := time.Now().Add(-time.Hour)
	says(t, transcript, transcriptLine("user", ago), transcriptLine("system/turn_duration", ago))
	ts.update(tab, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s-" + key, Transcript: transcript}
		r.ClaudeSession, r.Argv = "s-"+key, []string{"claude", "--resume", "s-" + key}
		return true
	})
	hookVia(t, srv, tab, ts.Get(tab).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-" + key})
}

// The time to carry on may come before InOut has looked at the sessions it
// started again. Each carries on once it's found at rest, and once only.
func TestCarryOnWaitsForASessionToBeFound(t *testing.T) {
	srv, ts, project, one, out, noon := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	carrySays(t, srv, project, "6pm", "Carrying on at 18:00")
	backFromARestart(t, srv, ts, one, "1B1")
	setTime(srv, noon.Add(6*time.Hour))
	srv.checkCarry()
	nothingTyped(t, out)
	looks(ts)
	wantTyped(t, out)
	looks(ts)
	srv.stopped(one)
	time.Sleep(300 * time.Millisecond)
	if typed(out) != "carry on\n" {
		t.Errorf("typed %q", typed(out))
	}
	if ans := finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit"}); ans.Finish {
		t.Error("its prompt's hook tells it to carry on as well")
	}
}

// By hand it's the same, and InOut says so.
func TestCarryOnByHandWaitsForASessionToBeFound(t *testing.T) {
	srv, ts, _, one, out, _ := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	backFromARestart(t, srv, ts, one, "1B1")
	if got := srv.finishUndo(); got != "1 session to carry on once InOut has checked for a turn under way" {
		t.Errorf("says %q", got)
	}
	nothingTyped(t, out)
	looks(ts)
	wantTyped(t, out)
}

// Asked to stop again before then, it doesn't start.
func TestStoppingAgainEndsACarryOnThatWaits(t *testing.T) {
	srv, ts, _, one, out, _ := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	backFromARestart(t, srv, ts, one, "1B1")
	srv.finishUndo()
	srv.finishUp()
	looks(ts)
	if !ts.Get(one).Record.Claude.TurnOver() {
		t.Fatal("not found at rest")
	}
	nothingTyped(t, out)
}

// One in a turn nobody heard start isn't typed into, however long it takes.
func TestCarryOnIsntTypedIntoAnUnheardTurn(t *testing.T) {
	srv, ts, _, one, out, _ := carryServer(t)
	srv.finishUp()
	hasFinished(t, srv, ts, one, "1B1")
	backFromARestart(t, srv, ts, one, "1B1")
	says(t, ts.Get(one).Record.Claude.Transcript, transcriptLine("user", time.Now().Add(time.Minute)))
	srv.finishUndo()
	looks(ts)
	srv.stopped(one)
	nothingTyped(t, out)
}

// A person's own Claude may not be called claude, or resume as InOut's does.
func TestAPersonsOwnClaudeIsFound(t *testing.T) {
	srv, ts, id, _, _ := unheard(t)
	writeAgent(t, "claude", `{"extends": "claude", "command": ["my-claude"], "resume": ["--continue-from", "{session}"]}`)
	c, err := agent.Open(paths.Agents()).Choose(agent.Levels{})
	must(t, err)
	ts.update(id, func(r *store.TabRecord) bool {
		r.Agent, r.Argv = &c, []string{"my-claude", "--continue-from", "s-1B1"}
		return true
	})
	looks(ts)
	if got := ts.Get(id).Record.Claude; got.PID != 0 {
		t.Fatalf("its process, which may be a script, is taken for its Claude: %+v", got)
	}
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	looks(ts)
	if !srv.mayGive(ts.Get(id)) {
		t.Errorf("a wait's end isn't typed into %+v", ts.Get(id).Record.Claude)
	}
}

// A cleared session is idle until a prompt InOut hears of. A server that takes
// it over may have missed one.
func TestAClearedSessionIsntTrustedAfterASwap(t *testing.T) {
	srv, ts, id, _, _ := unheard(t)
	pid := ts.Get(id).Term.ProgramPID()
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", Source: "clear", SessionID: "s-new"})
	if !srv.mayGive(ts.Get(id)) {
		t.Fatal("not typed into though its clearing was heard")
	}
	saved, err := json.Marshal(ts.Get(id).Record)
	must(t, err)
	var next store.TabRecord
	must(t, json.Unmarshal(saved, &next))
	ts.update(id, func(r *store.TabRecord) bool { *r = next; return true })
	looks(ts)
	if srv.mayGive(ts.Get(id)) {
		t.Error("typed into by a server that never heard what came since")
	}
}

// A post held for a session still wakes it once another opens beside it.
func TestAHeldPostStillCountsBesideANewerSession(t *testing.T) {
	srv, ts, id, _, _ := unheard(t)
	looks(ts)
	r := ts.Get(id).Record
	p := work.Post{ID: "p1", At: time.Now().Unix(), Affects: []string{"1B"}}
	for _, c := range []struct {
		newest, held, past bool
	}{{true, false, false}, {false, false, true}, {false, true, false}} {
		if got := srv.pastFor(r, p, p.Names(r.ID, r.Key, c.newest || c.held)); got != c.past {
			t.Errorf("%+v: past is %v", c, got)
		}
	}
	p.Affects = []string{"all"}
	if !srv.pastFor(r, p, p.Names(r.ID, r.Key, true)) {
		t.Error("one for everyone wakes it")
	}
}
