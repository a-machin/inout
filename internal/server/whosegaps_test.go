package server

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
)

// usersShellIn is a shell the user opened in project, ready to be typed in.
func usersShellIn(t *testing.T, srv *Server, one, project string) string {
	t.Helper()
	tab, err := srv.tabs.New("shell", srv.tabs.Get(one).Record.Cwd, "", nil)
	must(t, err)
	inThe(srv.tabs, tab.Record.ID, project)
	return tab.Record.ID
}

// What a Claude leaves running outlives it, and nothing but the user's next line
// says the shell is theirs again.
func TestWhatAnEndedClaudeLeftIsStillItsOwn(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	id := usersShellIn(t, srv, one, project)
	pid := ts.Get(id).Term.ProgramPID()
	ts.Hook(id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	ts.Hook(id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "prompt_input_exit"})
	if by := srv.agentTab(ts.Get(id).Record, 0); by != id {
		t.Errorf("a call from it once the Claude has ended is by %q, want %q", by, id)
	}
	ts.sent(id, false) // the user's own line
	if by := srv.agentTab(ts.Get(id).Record, 0); by != "" {
		t.Errorf("after the user's own line it's by %q", by)
	}
}

// A Claude the user starts in a shell where an agent once started one is theirs.
func TestTheUsersClaudeWhereAnAgentsWas(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	id := usersShellIn(t, srv, one, project)
	pid := ts.Get(id).Term.ProgramPID()
	run := func(session string) *store.Placed {
		ts.Hook(id, pid, claude.Event{Name: "SessionStart", SessionID: session})
		p := ts.Get(id).Record.Placed
		ts.Hook(id, pid, claude.Event{Name: "SessionEnd", SessionID: session, Reason: "prompt_input_exit"})
		ts.update(id, func(r *store.TabRecord) bool { r.Ended = &store.EndedClaude{PID: 1}; return true }) // the next is another process
		return p
	}
	ts.sentBy(id, one)
	ts.sent(id, true)
	if p := run("s1"); p == nil || p.By != one {
		t.Fatalf("the agent's is placed %+v", p)
	}
	if p := run("s2"); p == nil || p.By != one {
		t.Errorf("one started by what that left running is placed %+v", p)
	}
	ts.sent(id, false)
	if p := run("s3"); !p.ByUser() {
		t.Errorf("the user's own is placed %+v", p)
	}
}

// A shell runs a line on more keys than enter.
func TestAKeyThatRunsALineIsALineSent(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	main, _ := sessionTab(t, ts, ts.Get(one).Record.Cwd, "main", claude.Working)
	inThe(ts, main, project)
	for text, want := range map[string]string{"true\x0f": main, "tr\tue": ""} {
		id := usersShellIn(t, srv, one, project)
		eventually(t, busy, "the prompt", func() bool {
			_, fail := opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": text})
			return fail == ""
		})
		if by := srv.agentTab(ts.Get(id).Record, 0); by != want {
			t.Errorf("after %q a call from it is by %q, want %q", text, by, want)
		}
	}
}

// A call from a program that has gone, or that nobody can name, isn't the user's.
func TestACallerThatHasGoneIsAnAgent(t *testing.T) {
	srv, _, project, one, _ := decidesServer(t)
	id := usersShellIn(t, srv, one, project)
	gone := exec.Command("true")
	must(t, gone.Run())
	for _, pid := range []int{gone.Process.Pid, noPID} {
		if by := srv.whoseDoing(id, pid); by != id {
			t.Errorf("from process %d it's by %q, want %q", pid, by, id)
		}
	}
	if by := srv.whoseDoing(id, srv.tabs.Get(id).Term.ProgramPID()); by != "" {
		t.Errorf("from the user's own shell it's by %q", by)
	}
}

// Every window is told of a step that goes up, whoever raised it, and it's in the
// notifications. One that goes down is nobody's news.
func TestAStepGoingUpIsSaid(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t) // the project's is 2
	ts.update(one, func(r *store.TabRecord) bool { r.Name, r.Renamed = "Login page", true; return true })
	a, b := windowOn(t, srv, one), windowOn(t, srv, one)
	said := func() (out []string) {
		for _, n := range srv.history.list() {
			if strings.Contains(n.Text, "now decides") {
				out = append(out, strings.TrimSpace(n.Name+" "+n.Text))
			}
		}
		return out
	}
	say := func(projects, tabs map[string]int) {
		saySteps(t, srv, map[string]any{"projects": projects, "tabs": tabs, "default": 1, "kept": map[string]string{}})
	}
	at := func(n int) map[string]int { return map[string]int{project: n} }
	say(at(2), map[string]int{one: 1})
	if got := said(); len(got) != 0 {
		t.Fatalf("one going down was said: %q", got)
	}
	for _, c := range []struct {
		projects, tabs map[string]int
		want           string
	}{
		{at(2), map[string]int{one: 4}, "Login page now decides everything it can (it was: nothing)"},
		{at(3), map[string]int{one: 4}, "Recipe app now decides all but what's hard to undo (it was: the easy ones)"},
		{at(3), map[string]int{one: 1}, ""},
		{at(3), nil, "Login page now decides all but what's hard to undo (it was: nothing)"},
		{at(3), nil, ""},
	} {
		before := len(said())
		say(c.projects, c.tabs)
		got := said()
		if c.want == "" {
			if len(got) != before {
				t.Errorf("said %q", got)
			}
			continue
		}
		if len(got) != before+1 || !slices.Contains(got, c.want) {
			t.Fatalf("the notifications say %q, want %q", got, c.want)
		}
		for _, w := range []*testClient{a, b} {
			w.next(c.want, func(m protocol.Message) bool { return m.Type == protocol.TypeInfo && m.Text == c.want })
		}
	}
	other, err := srv.work.Create("Till", "", srv.clock())
	must(t, err)
	saySteps(t, srv, map[string]any{"projects": map[string]int{project: 3, other.ID: 1}, "default": 1})
	inThe(ts, one, other.ID)
	if _, err := srv.moveTab(one, project, ""); err != nil {
		t.Fatal(err)
	}
	if got := said(); !slices.Contains(got, "Login page now decides all but what's hard to undo (it was: nothing)") || len(got) != 4 {
		t.Errorf("moved by the user to a project on a higher step: %q", got)
	}
}

// Whoever last sent the session a line, what it leaves running is its own.
func TestWhatAClaudeSentALineLeftIsItsOwn(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	id := usersShellIn(t, srv, one, project)
	pid := ts.Get(id).Term.ProgramPID()
	ts.Hook(id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	ts.sentBy(id, one)
	ts.sent(id, true)
	ts.Hook(id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "prompt_input_exit"})
	if by := srv.agentTab(ts.Get(id).Record, 0); by != id {
		t.Errorf("a call from what it left is by %q, want %q", by, id)
	}
	// The user's next line makes it theirs, whatever is in front, as tmux may be.
	ts.update(id, func(r *store.TabRecord) bool { r.Argv, r.Draft = []string{"sleep"}, true; return true })
	if !entersOwn(ts.Get(id)) {
		t.Error("a line typed after it ended isn't the user's own")
	}

	shell := floatShellOf(t, srv, one, project)
	ts.update(shell, func(r *store.TabRecord) bool {
		r.Kind, r.Claude = "claude", &claude.Session{ID: "s2"}
		endClaude(r, "s2", true)
		return true
	})
	if by := srv.agentTab(ts.Get(shell).Record, 0); by != one {
		t.Errorf("in a float's shell an agent opened it's by %q, want %q", by, one)
	}
}

// A line typed once a Claude has crashed is the user's, though InOut only sees it
// has gone with that line.
func TestALineAfterAClaudeCrashed(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	id := usersShellIn(t, srv, one, project)
	eventually(t, busy, "the prompt", func() bool { r := ts.Get(id); return shellAtPrompt(r.Record, r.Term) })
	gone := exec.Command("true")
	must(t, gone.Run())
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.Claude, r.Draft = "claude", &claude.Session{ID: "s1", PID: gone.Process.Pid}, true
		return true
	})
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
	if r := ts.Get(id).Record; r.Claude != nil || srv.agentTab(r, 0) != "" {
		t.Errorf("the line is by %q, with the Claude %+v", srv.agentTab(r, 0), r.Claude)
	}
}

// A session that comes back with its own step hasn't gone up.
func TestAReopenedStepIsntSaid(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	steps := func(tabs map[string]int) {
		saySteps(t, srv, map[string]any{"projects": map[string]int{project: 2}, "tabs": tabs, "default": 1})
	}
	n := func() (n int) {
		for _, e := range srv.history.list() {
			if strings.Contains(e.Text, "now decides") {
				n++
			}
		}
		return n
	}
	steps(map[string]int{"old": 4})
	was := n()
	steps(nil)
	back, _ := sessionTab(t, ts, ts.Get(one).Record.Cwd, "1C1", claude.Working)
	ts.update(back, func(r *store.TabRecord) bool { r.ProjectID, r.Reopened = project, "old"; return true })
	steps(map[string]int{back: 4})
	if n() != was {
		t.Error("reopened on its own step, it was said to have gone up")
	}
	steps(nil)
	steps(map[string]int{back: 4})
	if n() != was+1 {
		t.Errorf("raised later, it was said %d times", n()-was)
	}
}

// A command nobody can look at any more isn't the user's own.
func TestACommandThatHasGoneIsntTheUsers(t *testing.T) {
	srv, _, project, one, _ := decidesServer(t)
	id := usersShellIn(t, srv, one, project)
	if !srv.usersOwn(srv.tabs.Get(id).Term.ProgramPID(), id, nil) {
		t.Fatal("one in the user's shell isn't theirs")
	}
	if srv.usersOwn(noPID, id, nil) {
		t.Error("one that has gone is")
	}
}

// A Claude said to have ended that goes on sending hooks never did, so what the
// user types in it changes nothing about who started it.
func TestAClaudeThatNeverEndedStaysItsStarters(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	id := usersShellIn(t, srv, one, project)
	pid := ts.Get(id).Term.ProgramPID()
	hook := func(name string) { ts.Hook(id, pid, claude.Event{Name: name, SessionID: "s1", Reason: "other"}) }
	ts.sentBy(id, one)
	ts.sent(id, true)
	hook("SessionStart")
	hook("SessionEnd")
	ts.sent(id, false) // what the user types into it, as InOut takes it for a shell
	hook("UserPromptSubmit")
	r := ts.Get(id).Record
	if r.Placed == nil || r.Placed.By != one {
		t.Errorf("it's placed %+v, want it by %q still", r.Placed, one)
	}
	if !r.Sent || r.SentBy != one {
		t.Errorf("the line that started it is by %q (sent %v), want %q", r.SentBy, r.Sent, one)
	}
}

// What follows a Claude on a line an agent sent is that line's still, so an answer
// typed into it isn't a line of the user's own.
func TestAnAnswerToWhatFollowsAnAgentsClaude(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	for _, agents := range []bool{true, false} {
		id := usersShellIn(t, srv, one, project)
		pid := ts.Get(id).Term.ProgramPID()
		if agents {
			ts.sentBy(id, one)
			ts.sent(id, true)
		}
		ts.Hook(id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
		ts.Hook(id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "prompt_input_exit"})
		eventually(t, busy, "the prompt", func() bool { return shellAtPrompt(ts.Get(id).Record, ts.Get(id).Term) })
		ts.Get(id).Term.Paste("sleep 60")
		ts.Get(id).Term.SendKey(uv.Key{Code: uv.KeyEnter})
		eventually(t, busy, "the next command", func() bool {
			front := proc.Args(proc.Front(pid))
			return len(front) > 0 && front[0] == "sleep"
		})
		ts.update(id, func(r *store.TabRecord) bool { r.Draft = true; return true })
		if entersOwn(ts.Get(id)) == agents {
			t.Errorf("after a line that was an agent's (%v), an answer is taken for the user's own line: %v", agents, !agents)
		}
	}
}

func decidesSaid(srv *Server) (out []string) {
	for _, n := range srv.history.list() {
		if strings.Contains(n.Text, "now decides") {
			out = append(out, n.Name+" "+n.Text)
		}
	}
	return out
}

// Only the step a session had as it closed is what it comes back on.
func TestAReopenedSessionRaisedLaterIsSaid(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	steps := func(tabs map[string]int) {
		saySteps(t, srv, map[string]any{"projects": map[string]int{project: 2}, "tabs": tabs, "default": 1})
	}
	steps(map[string]int{one: 4})
	was := len(decidesSaid(srv))
	steps(nil) // on its project's again, and still open
	back, _ := sessionTab(t, ts, ts.Get(one).Record.Cwd, "1C1", claude.Working)
	ts.Close(one)
	eventually(t, busy, "it to close", func() bool { return ts.Get(one) == nil })
	ts.update(back, func(r *store.TabRecord) bool { r.ProjectID, r.Reopened = project, one; return true })
	steps(nil)
	steps(map[string]int{back: 4})
	if got := decidesSaid(srv); len(got) != was+1 {
		t.Errorf("raised once it was back, the notifications say %q", got)
	}
}

// A step that's higher than the last InOut knew is said once, and one that's as it
// was isn't, also for a session that comes back later.
func TestAStepThatWentUpWhileInOutWasDown(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	saySteps(t, srv, map[string]any{"projects": map[string]int{project: 2}, "tabs": map[string]int{one: 3, "closed": 4}, "default": 1})
	saySteps(t, srv, map[string]any{"projects": map[string]int{project: 2}, "tabs": map[string]int{one: 3}, "default": 1})
	was := len(decidesSaid(srv))
	again := func() { // as another server would start
		srv.plugMu.Lock()
		srv.decides, srv.decidesWas, srv.stepsGone = nil, nil, nil
		srv.plugMu.Unlock()
		srv.loadSteps()
	}
	again()
	ts.update(one, func(r *store.TabRecord) bool { r.Reopened = "another"; return true })
	back, _ := sessionTab(t, ts, ts.Get(one).Record.Cwd, "1C1", claude.Working)
	ts.update(back, func(r *store.TabRecord) bool { r.ProjectID, r.Reopened = project, "closed"; return true })
	same := map[string]any{"projects": map[string]int{project: 2}, "tabs": map[string]int{one: 3, back: 4}, "default": 1}
	saySteps(t, srv, same)
	if got := decidesSaid(srv); len(got) != was {
		t.Fatalf("nothing went up, and the notifications say %q", got)
	}
	again()
	higher := map[string]any{"projects": map[string]int{project: 2}, "tabs": map[string]int{one: 4, back: 4}, "default": 1}
	saySteps(t, srv, higher)
	again()
	saySteps(t, srv, higher)
	if got := decidesSaid(srv); len(got) != was+1 {
		t.Errorf("gone up while InOut was down, the notifications say %q", got)
	}
}
