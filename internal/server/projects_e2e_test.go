package server

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/work"
)

// A planned project from the harness to woken workstreams, with the fake
// claude: the harness makes the project, whose main agent starts as the
// planner; the main agent starts two workstreams under it; a contract from
// one wakes the other once; a status to main wakes the main agent; and
// project-status shows the tree with each session's state. A shell A opens
// from the top level afterwards stays there.
func TestPlannedProjectEndToEnd(t *testing.T) {
	srv, ts, ids, _, argvFile := harnessServer(t)
	harness := ids["harness"]

	// The harness makes a planned project: its main agent is the planner.
	var made projectCreated
	opAnswer(t, srv, "project-create", harness, map[string]any{"name": "AB-616 Sign-in", "ticket": "AB-616",
		"shape": "planned", "prompt": "A wants AB-616 planned and built."}, &made)
	project, main := made.Project, made.Tab
	mainRec := ts.Get(main).Record
	if mainRec.Role != "planner" || mainRec.Key != "main" || mainRec.ProjectID != project || mainRec.Parent != "" {
		t.Fatalf("the main agent's record %+v", mainRec)
	}
	planner, err := roles.Load(paths.Roles(), "planner")
	if err != nil {
		t.Fatal(err)
	}
	wantArgv := append(roleArgv(t, planner, "")[1:], "--session-id", mainRec.ClaudeSession, "--name=main AB-616 Sign-in", "--", "A wants AB-616 planned and built.")
	if got := fakeClaudeArgv(t, argvFile); !slices.Equal(got, wantArgv) {
		t.Fatalf("the main agent's claude got %q\nwant %q", got, wantArgv)
	}
	startClaude(t, srv, main)

	// The main agent starts two workstreams, each a tab under it.
	start := func(key, title string) string {
		t.Helper()
		id, fail := opCall(t, srv, "start-session", main, map[string]any{"role": "builder", "key": key, "title": title,
			"prompt": "Build " + key + "."})
		if fail != "" {
			t.Fatalf("start-session %s failed: %s", key, fail)
		}
		if r := ts.Get(id).Record; r.Parent != main || r.ProjectID != project || r.Key != key || r.Role != "builder" {
			t.Fatalf("%s's record %+v", key, r)
		}
		startClaude(t, srv, id)
		return id
	}
	b1 := start("1B1", "Expired sign-in")
	c1 := start("1C1", "Session policy")

	// A's window shows the harness, so 1B1, done, is shown in no window;
	// 1C1 works on, and posts a contract affecting workstream 1B.
	w := pipeClient(t, srv)
	w.hello()
	w.show(harness, 80, 24, harness)
	eventually(t, 10*time.Second, "the window to be on the harness", func() bool { return w.srvFocus(srv) == harness })
	stopClaude(t, srv, b1)
	if !srv.shownInWindow(harness) || srv.shownInWindow(b1) {
		t.Fatalf("shown: harness %v, 1B1 %v; want the harness only", srv.shownInWindow(harness), srv.shownInWindow(b1))
	}
	contractID, fail := opCall(t, srv, "forum-post", c1, map[string]any{"kind": "contract", "affects": []string{"1B"},
		"text": "The session policy endpoint now returns 409 for an expired policy.\n```diff\n+ 409\n```"})
	if fail != "" {
		t.Fatalf("1C1's contract: %s", fail)
	}
	contract := postIn(t, project, contractID)
	eventually(t, 10*time.Second, "1B1 to be woken", func() bool { return slices.Contains(inoutNotes(t, project), "woke 1B1") })
	waitTyped(t, ts, b1, wakeText(contract))
	srv.wake(project, contract) // the same post again wakes nobody
	inputSettled(t, srv, b1)
	if got := typedCount(ts, b1, wakeText(contract)); got != 1 {
		t.Fatalf("1B1 was given the wake text %d times", got)
	}
	if got := inoutNotes(t, project); !slices.Equal(got, []string{"woke 1B1"}) {
		t.Fatalf("InOut's notes %q, want only woke 1B1", got)
	}

	// 1B1 takes the wake up, finishes, and posts status to main, which
	// wakes the main agent, done since it started the workstreams. 1C1 is
	// done too, and nothing names it.
	hookVia(t, srv, b1, pidOf(ts, b1), claude.Event{Name: "UserPromptSubmit", SessionID: sessionOf(ts, b1), Prompt: wakeText(contract)})
	stopClaude(t, srv, main)
	stopClaude(t, srv, c1)
	statusID, fail := opCall(t, srv, "forum-post", b1, map[string]any{"kind": "status", "affects": []string{"main"},
		"text": "Done: expired sign-in returns 409 and is merged."})
	if fail != "" {
		t.Fatalf("1B1's status: %s", fail)
	}
	status := postIn(t, project, statusID)
	eventually(t, 10*time.Second, "the main agent to be woken", func() bool { return slices.Contains(inoutNotes(t, project), "woke main") })
	waitTyped(t, ts, main, wakeText(status))
	inputSettled(t, srv, c1)
	if got := typedCount(ts, c1, "New forum post"); got != 0 || slices.Contains(inoutNotes(t, project), "woke 1C1") {
		t.Fatalf("1C1, which no post named, was woken %d times", got)
	}

	// project-status, for the harness and for the main agent, shows the
	// tree with each session's state.
	var st projectStatus
	opAnswer(t, srv, "project-status", harness, map[string]any{"project": project}, &st)
	var lines []string
	for _, tab := range st.Tabs {
		lines = append(lines, fmt.Sprintf("%d %s|%s|%s|%s|%s", tab.Depth, tab.Name, tab.Key, tab.Title, tab.Role, tab.State))
	}
	want := []string{
		"0 Forum||||",
		"0 main AB-616 Sign-in|main|AB-616 Sign-in|planner|done",
		"1 1B1 Expired sign-in|1B1|Expired sign-in|builder|working",
		"1 1C1 Session policy|1C1|Session policy|builder|done",
	}
	if st.ID != project || st.Main != main || !slices.Equal(lines, want) {
		t.Fatalf("project-status %s\n%s\nwant\n%s", st.ID, strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	var own projectStatus
	opAnswer(t, srv, "project-status", main, nil, &own)
	if own.ID != project || len(own.Tabs) != len(st.Tabs) {
		t.Fatalf("the main agent's own status %+v", own)
	}

	// A, on the harness at the top level, opens a shell: it stays at the
	// top level.
	before := map[string]bool{}
	for _, tab := range ts.List() {
		before[tab.Record.ID] = true
	}
	w.send(protocol.Message{Type: protocol.TypeNew, Kind: "shell", Cwd: os.TempDir()})
	var shell string
	eventually(t, 10*time.Second, "A's shell", func() bool {
		for _, tab := range ts.List() {
			if !before[tab.Record.ID] {
				shell = tab.Record.ID
			}
		}
		return shell != ""
	})
	if r := ts.Get(shell).Record; r.ProjectID != "" || r.Parent != "" || r.Kind != "shell" {
		t.Fatalf("A's shell %+v, want it at the top level", r)
	}
}

// Posts reach the sessions they name in the ordinary cases: the main agent
// A answered a permission prompt in with "2" is still working when 1B1's
// status lands, and is woken for it once its turn ends; and a float A has
// open over 1B1 doesn't take 1B1's posts, which 1B1's own Claude gets.
func TestProjectPostsReachTheirSessions(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t)
	harness := ids["harness"]
	var made projectCreated
	opAnswer(t, srv, "project-create", harness, map[string]any{"name": "AB-616 Sign-in", "ticket": "AB-616",
		"shape": "planned", "prompt": "A wants AB-616 planned and built."}, &made)
	project, main := made.Project, made.Tab
	startClaude(t, srv, main)
	start := func(key string) string {
		t.Helper()
		id, fail := opCall(t, srv, "start-session", main, map[string]any{"role": "builder", "key": key, "prompt": "Build " + key + "."})
		if fail != "" {
			t.Fatalf("start-session %s failed: %s", key, fail)
		}
		startClaude(t, srv, id)
		return id
	}
	b1, c1 := start("1B1"), start("1C1")

	// The main agent asks A's permission; A answers 2 in its tab, and it
	// works on.
	w := pipeClient(t, srv)
	w.hello()
	w.show(main, 300, 24, main) // wide, so the wake text shows on one line
	eventually(t, 10*time.Second, "the window to be on the main agent", func() bool { return w.srvFocus(srv) == main })
	hookVia(t, srv, main, pidOf(ts, main), claude.Event{Name: "Notification", SessionID: sessionOf(ts, main), Message: "Claude needs your permission to use Bash"})
	if got := state(ts, main); got != claude.NeedsYou {
		t.Fatalf("the main agent is %q, want needs you", got)
	}
	w.typeText(main, "2")
	eventually(t, 10*time.Second, "the answer to start it working", func() bool { return state(ts, main) == claude.Working })

	// A opens a float over 1B1 and looks at it there, so the main agent is
	// shown in no window and 1B1 is shown through its float.
	fl, err := ownedShell(ts, b1, dir)
	if err != nil {
		t.Fatal(err)
	}
	w.show(fl.Record.ID, 80, 24, fl.Record.ID)
	eventually(t, 10*time.Second, "the window to show the float", func() bool { return srv.shownInWindow(fl.Record.ID) })
	if srv.shownInWindow(main) || !srv.shownInWindow(b1) {
		t.Fatalf("shown: main %v, 1B1 %v; want 1B1 only", srv.shownInWindow(main), srv.shownInWindow(b1))
	}

	// 1C1 posts a contract for 1B. The float's Claude, asking as its hook
	// would, is given nothing; 1B1's own Claude is given the contract.
	contractID, fail := opCall(t, srv, "forum-post", c1, map[string]any{"kind": "contract", "affects": []string{"1B"},
		"text": "The session policy endpoint now returns 409 for an expired policy."})
	if fail != "" {
		t.Fatalf("1C1's contract: %s", fail)
	}
	var got forumPending
	opAnswer(t, srv, "forum-pending", fl.Record.ID, nil, &got)
	if len(got.Posts) != 0 {
		t.Fatalf("the float's Claude was given %+v", got.Posts)
	}
	opCall(t, srv, "forum-delivered", fl.Record.ID, map[string]any{"ids": []string{contractID}})
	opAnswer(t, srv, "forum-pending", b1, nil, &got)
	if len(got.Posts) != 1 || got.Posts[0].ID != contractID {
		t.Fatalf("1B1's own Claude was given %+v, want %s", got.Posts, contractID)
	}

	// 1B1 posts status to main while the main agent works on; its turn
	// ends with no hook left to give it the post, and it is woken for it.
	statusID, fail := opCall(t, srv, "forum-post", b1, map[string]any{"kind": "status", "affects": []string{"main"},
		"text": "Done: expired sign-in returns 409 and is merged."})
	if fail != "" {
		t.Fatalf("1B1's status: %s", fail)
	}
	status := postIn(t, project, statusID)
	inputSettled(t, srv, main)
	if slices.Contains(inoutNotes(t, project), "woke main") {
		t.Fatal("the main agent was woken while it worked")
	}
	stopClaude(t, srv, main)
	eventually(t, 10*time.Second, "the main agent to be woken", func() bool { return slices.Contains(inoutNotes(t, project), "woke main") })
	waitTyped(t, ts, main, wakeText(status))
}

// inputSettled waits for everything queued for tab's input before now (a
// wake's typing, say) to have run, by queueing a step that does nothing.
func inputSettled(t *testing.T, srv *Server, tab string) {
	t.Helper()
	ran := make(chan struct{})
	if !srv.input(tab, "a test's no-op", func(*tabInput) { close(ran) }) {
		t.Fatalf("tab %s isn't taking input", tab)
	}
	select {
	case <-ran:
	case <-time.After(10 * time.Second):
		t.Fatalf("tab %s's input didn't get to the no-op", tab)
	}
}

// startClaude sends tab's SessionStart and first prompt, as its Claude
// would, so it is working.
func startClaude(t *testing.T, srv *Server, tab string) {
	t.Helper()
	r := srv.tabs.Get(tab).Record
	pid := pidOf(srv.tabs, tab)
	hookVia(t, srv, tab, pid, claude.Event{Name: "SessionStart", SessionID: r.ClaudeSession, Cwd: r.Cwd})
	hookVia(t, srv, tab, pid, claude.Event{Name: "UserPromptSubmit", SessionID: r.ClaudeSession, Prompt: "start"})
}

// stopClaude sends tab's Stop, as its Claude would on finishing a turn, with
// its prompt box drawn.
func stopClaude(t *testing.T, srv *Server, tab string) {
	t.Helper()
	paint(t, srv, tab, "\n"+idleBox) // below anything typed there
	hookVia(t, srv, tab, pidOf(srv.tabs, tab), claude.Event{Name: "Stop", SessionID: sessionOf(srv.tabs, tab)})
	if got := state(srv.tabs, tab); got != claude.Done {
		t.Fatalf("tab %s is %q after Stop", tab, got)
	}
}

// sessionOf is tab's Claude session id.
func sessionOf(ts *Tabs, tab string) string { return ts.Get(tab).Record.ClaudeSession }

// postIn is the post with id in project's forum.
func postIn(t *testing.T, project, id string) work.Post {
	t.Helper()
	for _, p := range projectPosts(t, project) {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no post %s in %s's forum", id, project)
	return work.Post{}
}

// projectPosts is every post in project's forum.
func projectPosts(t *testing.T, project string) []work.Post {
	t.Helper()
	f, err := work.OpenForum(paths.ProjectDir(project))
	if err != nil {
		t.Fatal(err)
	}
	posts, err := f.Read("", "")
	if err != nil {
		t.Fatal(err)
	}
	return posts
}

// inoutNotes is the notes InOut has posted in project's forum.
func inoutNotes(t *testing.T, project string) []string {
	t.Helper()
	var out []string
	for _, p := range projectPosts(t, project) {
		if p.From == inoutFrom {
			out = append(out, p.Text)
		}
	}
	return out
}

// typedCount is how many times text shows in tab's terminal, which echoes
// what is typed into it.
func typedCount(ts *Tabs, tab, text string) int {
	return strings.Count(lastLines(ts.Get(tab).Term, maxReadLines), text)
}

// waitTyped waits for text to show in tab's terminal.
func waitTyped(t *testing.T, ts *Tabs, tab, text string) {
	t.Helper()
	eventually(t, 10*time.Second, "the wake text in tab "+tab, func() bool { return typedCount(ts, tab, text) > 0 })
}
