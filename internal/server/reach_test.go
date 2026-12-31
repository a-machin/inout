package server

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// Each caller against each action on each kind of tab, none of which it
// opened: a main agent may do everything, any other session what it could
// before.
func TestWhoReachesWhichTab(t *testing.T) {
	session := &claude.Session{ID: "s"}
	rec := func(id, project, role, key string) store.TabRecord {
		return store.TabRecord{ID: id, Kind: "claude", ProjectID: project, Role: role, Key: key, Repo: "/r/" + id, Claude: session}
	}
	cleared := rec("cleared", "p1", "builder", "1A1")
	cleared.Claude = &claude.Session{ID: "after-clear"}
	mainCleared := rec("m1", "p1", "planner", "main")
	mainCleared.Claude = &claude.Session{ID: "after-clear"}
	float := rec("fl", "", "", "")
	float.FloatOf = "m1"
	harnessFloat := rec("hf", "", "", "")
	harnessFloat.FloatOf = "h"
	mains := map[string]string{"p1": "m1", "home": "m2", "standing": "m3", "": "top"}
	mainOf := func(p string) string { return mains[p] }

	callers := []struct {
		name string
		rec  store.TabRecord
		all  bool
	}{
		{"the main harness", rec("h", "", roles.Harness, ""), true},
		{"a project's main agent", rec("m1", "p1", "planner", "main"), true},
		{"a repo's main agent", rec("m2", "home", "repo", "main"), true},
		{"a standing project's main agent", rec("m3", "standing", "standing", "main"), true},
		{"a main agent after /clear", mainCleared, true},
		{"an ordinary session", rec("o", "p1", "builder", "1B1"), false},
		{"a session after /clear", cleared, false},
		{"a second tab with key main", rec("x", "p1", "builder", "main"), false},
		{"key main at the top level", rec("top", "", "", "main"), false},
		{"a session named main", store.TabRecord{ID: "n", ProjectID: "p1", Name: "main", Title: "main", Group: "main", Claude: session}, false},
		{"a main agent's role without its key", rec("r", "p1", "planner", "1A1"), false},
		{"a float over a main agent", float, false},
		{"a float over the harness", harnessFloat, false},
	}
	shell := store.TabRecord{ID: "shell", Kind: "shell", ProjectID: "p2", Repo: "/other"}
	targetFloat := store.TabRecord{ID: "tf", Kind: "shell", FloatOf: "elsewhere", Repo: "/other"}
	targets := []struct {
		name string
		rec  store.TabRecord
	}{
		{"another project's Claude", rec("c", "p2", "builder", "1A1")},
		{"another project's shell", shell},
		{"a float", targetFloat},
		{"a shell at the top level", store.TabRecord{ID: "ts", Kind: "shell", Repo: "/other"}},
		{"another project's main agent", rec("m9", "p2", "planner", "main")},
	}
	for _, c := range callers {
		for _, tg := range targets {
			for _, op := range []string{"read-tab", "send-tab", "close-tab", "update-tab", "flag-tab", "move-tab"} {
				err := mayTouch(op, c.rec, tg.rec, mainOf)
				if (err == nil) != c.all {
					t.Errorf("%s, %s on %s: %v", c.name, op, tg.name, err)
				}
			}
		}
		for _, op := range []string{"send-tab", "close-tab"} {
			if mayTouch(op, c.rec, c.rec, mainOf) == nil {
				t.Errorf("%s may %s itself", c.name, op)
			}
		}
		if err := mayTouch("flag-tab", c.rec, c.rec, mainOf); err != nil {
			t.Errorf("%s may not flag itself: %v", c.name, err)
		}
	}
	if mayTouch("move-tab", callers[1].rec, callers[1].rec, mainOf) == nil {
		t.Error("a main agent may move itself to another project")
	}
}

// reachServer is a forumServer with a main agent in ab-642 and an ordinary
// session, both with Claude sessions.
func reachServer(t *testing.T) (srv *Server, ts *Tabs, dir, main, other string) {
	t.Helper()
	srv, ts, dir = forumServer(t)
	main, _ = sessionTab(t, ts, dir, "main", claude.Working)
	other, _ = sessionTab(t, ts, dir, "1Z1", claude.Working)
	return srv, ts, dir, main, other
}

func inElsewhere(ts *Tabs, id string) {
	ts.update(id, func(r *store.TabRecord) bool { r.ProjectID, r.Repo = "elsewhere", "/elsewhere"; return true })
}

func wantFail(t *testing.T, what, fail, want string) {
	t.Helper()
	if want == "" && fail != "" || want != "" && !strings.Contains(fail, want) {
		t.Errorf("%s: %q, want %q", what, fail, want)
	}
}

func TestAMainAgentTypesIntoAnotherProjectsTabs(t *testing.T) {
	srv, ts, dir, main, other := reachServer(t)
	id, out := boxedTab(t, ts, dir, "1A1", emptyBox)
	inElsewhere(ts, id)
	send := func(caller, id, text string) string {
		_, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": text, "enter": true})
		return fail
	}
	wantFail(t, "an ordinary session", send(other, id, "no"), "wasn't opened by this session")
	wantFail(t, "a finished Claude", send(main, id, "carry on"), "")
	eventually(t, busy, "the text", func() bool { return typed(out) == "carry on\n" })

	ts.setDraft(id, true)
	wantFail(t, "half typed", send(main, id, "x"), "something typed and not sent")
	ts.setDraft(id, false)
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
	wantFail(t, "asking", send(main, id, "x"), "waiting on an answer")
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	wantFail(t, "a working Claude", send(main, id, "and this"), "")
	if got := typed(out); strings.Contains(got, "x") {
		t.Errorf("typed %q", got)
	}

	// A Claude that hasn't said it started may be asking about its folder.
	ts.update(id, func(r *store.TabRecord) bool { r.Claude = nil; return true })
	wantFail(t, "a Claude not started", send(main, id, "x"), "isn't at a prompt")

	shell := mustNew(t, ts, "shell", dir, "sh")
	inElsewhere(ts, shell)
	eventually(t, busy, "the shell's prompt", func() bool { return strings.TrimSpace(lastLines(ts.Get(shell).Term, 5)) != "" })
	wantFail(t, "a shell at its prompt", send(main, shell, "read answer; sleep 60"), "")
	eventually(t, busy, "the shell to run it", func() bool { return strings.Contains(lastLines(ts.Get(shell).Term, 5), "read answer") })
	wantFail(t, "itself", send(main, main, "x"), "this session's own tab")
	busyShell := mustNew(t, ts, "shell", dir, "busy")
	typeInShell(t, ts, busyShell, "sleep 60")
	eventually(t, busy, "the shell to be busy", func() bool { return !atPrompt(ts.Get(busyShell)) })
	wantFail(t, "a shell running something", send(main, busyShell, "y"), "isn't at a prompt")

	for _, kind := range []string{"forum", "board", "notes", "panel"} {
		own := mustNew(t, ts, "command", dir, kind, "cat")
		ts.update(own, func(r *store.TabRecord) bool { r.Kind = kind; return true })
		wantFail(t, "the "+kind, send(main, own, "x"), "isn't at a prompt")
	}
}

// What Claude Code draws, as captured from version 2.1.356: the box between
// two rules, its hint faint, and the folder question, coloured and with no
// numbers.
const (
	testRule = "\x1b[38;2;136;136;136m────────────────────\x1b[39m"
	emptyBox = testRule + "\n❯ \x1b[2mTry \"fix typecheck errors\"\x1b[22m\n" + testRule + "\n  auto mode on"
	typedBox = testRule + "\n❯ half typed\n" + testRule + "\n  auto mode on"
	trustAsk = "\x1b[38;2;255;193;7m────────────────────\x1b[39m\n Trust this folder?\n\n \x1b[38;2;177;185;249m❯ No, exit\x1b[39m\n   Yes, I trust this folder"
	// The top rule of a session with a name, and with one too long for it.
	namedRule = "\x1b[38;2;136;136;136m──────────────────── main Beta ─\x1b[39m"
	longRule  = "\x1b[38;2;136;136;136m Sorting out the kitchen timer so that it rings twice when the oven is … ─\x1b[39m"
	permAsk   = testRule + "\n Do you want to proceed?\n \x1b[38;5;153m❯\x1b[39m \x1b[2m1.\x1b[22m \x1b[38;5;153mYes\x1b[39m\n   2. No"
)

// boxedTab is sessionTab with screen drawn first, as Claude Code would, and
// the commands in then run before anything typed is read.
func boxedTab(t *testing.T, ts *Tabs, dir, key, screen string, then ...string) (string, string) {
	t.Helper()
	out, drawn := filepath.Join(dir, "typed-"+key), filepath.Join(dir, "screen-"+key)
	if err := os.WriteFile(drawn, []byte(screen+"\nDRAWN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tab, err := ts.New("command", dir, key, []string{"/bin/sh", "-c", strings.Join(append([]string{"stty -echo; cat " + drawn}, append(then, "exec cat > "+out)...), "; ")})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key = "claude", forumProject, key
		r.Claude = &claude.Session{ID: "s-" + key, PID: tab.Term.ProgramPID(), State: claude.Working}
		return true
	})
	eventually(t, busy, "the screen", func() bool { return strings.Contains(lastLines(tab.Term, 40), "DRAWN") })
	return id, out
}

// The screen says what its state doesn't: a question still up, and text
// still in the box after the mark for it has gone.
func TestTheScreenIsLookedAt(t *testing.T) {
	srv, ts, dir, main, _ := reachServer(t)
	for i, tc := range []struct {
		name, screen, want string
		opened             string // the same, for the session that opened it
	}{
		{"an empty box", emptyBox, "", ""},
		{"text in the box", typedBox, "something typed and not sent", ""},
		{"a long draft, scrolled", "─── ↑ 28 more ─────\n  line 29\n  line 30\n" + testRule, "something typed and not sent", ""},
		{"a named session's box", namedRule + "\n❯\u00a0\n" + testRule, "", ""},
		{"text in a named session's box", namedRule + "\n❯\u00a0half typed\n" + testRule, "something typed and not sent", ""},
		{"a name that leaves few dashes", "── kitchen timer ─\n❯\u00a0\n" + testRule, "", ""},
		{"a name wider than the tab", longRule + "\n❯\u00a0\n" + testRule, "", ""},
		{"text under a name wider than the tab", longRule + "\n❯\u00a0half typed\n" + testRule, "something typed and not sent", ""},
		{"a named session's long draft", "─── ↑ 57 more ──── main Beta ─\n  line 58\n" + testRule, "something typed and not sent", ""},
		{"a paste in the box", namedRule + "\n❯\u00a0[Pasted text #1 +29 lines]\n" + testRule, "something typed and not sent", ""},
		{"the slash menu", "  ❯ /rename   Rename the conversation\n    /recap    Recap\n" + namedRule + "\n❯\u00a0/re\n" + testRule, "something typed and not sent", ""},
		{"a permission prompt over a named rule", permAsk + "\n tab to amend · esc to cancel\n" + namedRule, "waiting on an answer", "waiting on an answer"},
		{"a question over a long name", testRule + "\n  Ask · Drink\n\n  Tea or coffee?\n\n  ❯ 1. Tea\n       Go with tea\n    2. Coffee\n\n" + longRule, "waiting on an answer", "waiting on an answer"},
		{"a line of dashes in the box", testRule + "\n❯ \n  ──────\n  and more\n" + testRule, "something typed and not sent", ""},
		{"a shell command in the box", testRule + "\n! ls\n" + testRule, "something typed and not sent", ""},
		{"the folder question", trustAsk, "waiting on an answer", "waiting on an answer"},
		{"a permission prompt", permAsk, "waiting on an answer", "waiting on an answer"},
		{"a permission prompt under an old box", emptyBox + "\n" + permAsk, "waiting on an answer", "waiting on an answer"},
		{"no box", "Showing detailed transcript", "isn't at a prompt", ""},
		{"a numbered prompt above an empty box", "❯ 1. fix the header\n  2. fix the footer\n● Done.\n" + emptyBox, "", ""},
	} {
		id, _ := boxedTab(t, ts, dir, fmt.Sprintf("3A%d", i), tc.screen)
		if tc.want != "" {
			_, fail := opCall(t, srv, "send-tab", main, map[string]any{"id": id, "enter": true})
			wantFail(t, tc.name, fail, tc.want)
		} else if why := typingHeld(ts.Get(id), false); why != nil {
			t.Errorf("%s: %v", tc.name, why)
		}
		if why := typingHeld(ts.Get(id), true); (why == nil) != (tc.opened == "") {
			t.Errorf("%s, opened by the caller: %v", tc.name, why)
		}
		_, fail := opCall(t, srv, "close-tab", main, map[string]any{"id": id})
		if tc.want == "isn't at a prompt" {
			tc.want = ""
		}
		wantFail(t, "closing "+tc.name, fail, tc.want)
	}
}

// A key is marked in its turn, before text queued after it.
func TestTextAfterAKeySeesIt(t *testing.T) {
	srv, ts, dir, main, _ := reachServer(t)
	id, out := boxedTab(t, ts, dir, "1A1", emptyBox)
	w := pipeClient(t, srv)
	w.hello()
	w.show(id, 80, 24, id)
	hold, held := make(chan bool), make(chan bool)
	srv.input(id, "a wait", func(*tabInput) { close(held); <-hold })
	<-held
	w.typeText(id, "h")
	w.took() // so the key is in the queue
	fail := make(chan string, 1)
	go func() {
		raw, _ := json.Marshal(map[string]any{"id": id, "text": "MAIN", "enter": true})
		fail <- srv.call(protocol.Message{Type: protocol.TypeCall, Op: "send-tab", Caller: main, Args: raw}).Error
	}()
	time.Sleep(50 * time.Millisecond)
	close(hold)
	wantFail(t, "text after a key", <-fail, "something typed and not sent")
	if got := typed(out); strings.Contains(got, "MAIN") {
		t.Errorf("typed %q", got)
	}
}

func TestShellWaits(t *testing.T) {
	for line, want := range map[string]bool{
		"sam@mac app % ": false, "$ ": false, "~/app ❯ ": false, "bash-5.2$ ": false, "sam@mac ~> ": false,
		"> ": true, "dquote> ": true, "cmdsubst quote> ": true,
		"zsh: sure you want to delete all 3 files in /tmp/x [yn]? ": true, "Overwrite? ": true, "Carry on [y/N]: ": true,
	} {
		if shellAsks.MatchString(line) != want {
			t.Errorf("%q: want %v", line, want)
		}
	}
}

// What goes with a tab: a main agent under it, and a forum with something
// half typed in it.
func TestWhatMovesWithATab(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "over", "m", "s", "forum")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	q, err := srv.work.Create("Garden", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["over"], p.ID, "", "", "")
	inProject(ts, ids["m"], p.ID, "planner", "main", "")
	ts.update(ids["m"], func(r *store.TabRecord) bool { r.Parent = ids["over"]; return true })
	_, fail := opCall(t, srv, "move-tab", ids["m"], map[string]any{"id": ids["over"], "project": ""})
	wantFail(t, "a tab it's under", fail, "own tab under it")
	if r := ts.Get(ids["m"]).Record; r.Key != "main" || r.ProjectID != p.ID {
		t.Errorf("the main agent is now %+v", r)
	}

	inProject(ts, ids["s"], q.ID, "", "", "")
	ts.update(ids["forum"], func(r *store.TabRecord) bool { r.Kind, r.ProjectID, r.Draft = "forum", q.ID, true; return true })
	_, fail = opCall(t, srv, "move-tab", ids["m"], map[string]any{"id": ids["s"], "project": p.ID})
	wantFail(t, "a project's last session", fail, "")
	if q, _ := srv.work.Get(q.ID); q.Archived {
		t.Error("the project was archived with something half typed in its forum")
	}
	ts.setDraft(ids["s"], true)
	_, fail = opCall(t, srv, "project-close", ids["m"], nil)
	wantFail(t, "closing the project", fail, "something typed and not sent")
	_, fail = opCall(t, srv, "project-close", ids["m"], map[string]any{"confirmed": "yes, close it all"})
	wantFail(t, "closing it, confirmed", fail, "")
	b, _ := os.ReadFile(paths.MainAgentActs())
	closed, archived := 0, 0
	for line := range strings.Lines(string(b)) {
		if !strings.Contains(line, "yes, close it all") {
			continue
		}
		if strings.Contains(line, `"did":"closed"`) {
			closed++
		}
		if strings.Contains(line, `"did":"archived"`) {
			archived++
		}
	}
	if closed != 2 || archived != 1 {
		t.Errorf("%d closes and %d archives logged with what was said, want the 2 other tabs in it and the project:\n%s", closed, archived, b)
	}
}

// Nobody types at another session's question, the session that opened it
// included. What's half typed there doesn't stop the one that opened it.
func TestTheOpenerAndItsOwnTab(t *testing.T) {
	srv, ts, dir, _, other := reachServer(t)
	id, out := sessionTab(t, ts, dir, "1A1", claude.Done)
	ts.update(id, func(r *store.TabRecord) bool {
		r.OpenedBy = &store.Opener{Tab: other, Session: "s-1Z1"}
		return true
	})
	args := map[string]any{"id": id, "text": "hi", "enter": true}
	ts.setDraft(id, true)
	_, fail := opCall(t, srv, "send-tab", other, args)
	wantFail(t, "half typed", fail, "")
	eventually(t, busy, "the text", func() bool { return typed(out) == "hi\n" })
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
	_, fail = opCall(t, srv, "send-tab", other, args)
	wantFail(t, "asking", fail, "waiting on an answer")
	_, fail = opCall(t, srv, "close-tab", other, map[string]any{"id": id})
	wantFail(t, "closing it", fail, "")
}

func TestAMainAgentClosesAnyTab(t *testing.T) {
	srv, ts, dir, main, other := reachServer(t)
	closeTab := func(caller, id, confirmed string) (string, string) {
		return opCall(t, srv, "close-tab", caller, map[string]any{"id": id, "confirmed": confirmed})
	}
	gone := func(id string) {
		t.Helper()
		eventually(t, busy, "the tab to close", func() bool { return ts.Get(id) == nil })
	}
	working, _ := sessionTab(t, ts, dir, "1A1", claude.Working)
	inElsewhere(ts, working)
	_, fail := closeTab(other, working, "the user said so")
	wantFail(t, "an ordinary session", fail, "wasn't opened by this session")
	_, fail = closeTab(main, working, "")
	wantFail(t, "a working one", fail, "")
	gone(working)

	_, fail = closeTab(main, main, "close yourself")
	wantFail(t, "itself", fail, "this session's own tab")

	held := []struct {
		name string
		hold func(id string)
		want string
	}{
		{"half typed", func(id string) { ts.setDraft(id, true) }, "something typed and not sent"},
		{"asking", func(id string) { changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou }) }, "waiting on an answer"},
		{"half typed in its float", func(id string) {
			f, err := ownedShell(ts, id, dir)
			if err != nil {
				t.Fatal(err)
			}
			ts.setDraft(f.Record.ID, true)
		}, "something typed and not sent"},
	}
	for i, h := range held {
		id, _ := sessionTab(t, ts, dir, fmt.Sprintf("2A%d", i), claude.Done)
		h.hold(id)
		_, fail := closeTab(main, id, " \n ")
		wantFail(t, h.name, fail, h.want)
		wantFail(t, h.name, fail, "confirmed")
		_, fail = closeTab(main, id, "close all three")
		wantFail(t, h.name+", confirmed", fail, "")
		gone(id)
	}
	if n := len(ts.ClosedTabs()); n != 4 {
		t.Errorf("the tab history has %d tabs, want 4", n)
	}

	f, err := ownedShell(ts, other, dir)
	if err != nil {
		t.Fatal(err)
	}
	said, fail := closeTab(main, f.Record.ID, "")
	wantFail(t, "a float", fail, "")
	if !strings.Contains(said, "can't be reopened") {
		t.Errorf("closing a float said %q", said)
	}
}

// A main agent renames, flags and moves tabs it didn't open, and each is in
// the log with who, what and which, but never what was typed.
func TestWhatAMainAgentDoesIsLogged(t *testing.T) {
	srv, ts, dir, main, other := reachServer(t)
	id, out := boxedTab(t, ts, dir, "1A1", emptyBox)
	do := func(op string, args map[string]any) {
		t.Helper()
		if _, fail := opCall(t, srv, op, main, args); fail != "" {
			t.Fatalf("%s: %s", op, fail)
		}
	}
	do("send-tab", map[string]any{"id": id, "text": "sekret words", "enter": true})
	eventually(t, busy, "the text", func() bool { return typed(out) != "" })
	if a := ts.Get(id).Record.Acted; a == nil || a.Did != "typed" || a.By == "" || a.At == 0 {
		t.Fatalf("the tab keeps %+v", a)
	}
	do("update-tab", map[string]any{"id": id, "name": "Tidy"})
	do("flag-tab", map[string]any{"id": id, "text": "look here"})
	do("read-tab", map[string]any{"id": id})
	do("update-tab", map[string]any{"name": "my own"}) // its own tab isn't logged
	if _, fail := opCall(t, srv, "flag-tab", other, map[string]any{"id": id, "text": "x"}); fail == "" {
		t.Error("an ordinary session flagged another's tab")
	}
	ts.setDraft(id, true)
	do("close-tab", map[string]any{"id": id, "confirmed": "yes, close it"})
	b, err := os.ReadFile(paths.MainAgentActs())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "sekret") || strings.Contains(string(b), "look here") {
		t.Errorf("the log has what was written:\n%s", b)
	}
	var did []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var a loggedAct
		if err := json.Unmarshal([]byte(line), &a); err != nil {
			t.Fatal(err)
		}
		if a.By.ID != main || a.Tab.ID != id || a.At == "" {
			t.Errorf("logged %+v", a)
		}
		did = append(did, a.Did+"|"+a.Confirmed)
	}
	if got := strings.Join(did, ","); got != "typed|,renamed|,flagged|,closed|yes, close it" {
		t.Errorf("logged %s", got)
	}
}

// Nothing a session can ask for makes it a main agent.
func TestASessionCantMakeItselfAMainAgent(t *testing.T) {
	srv, ts, _, _, _ := harnessServer(t, "main", "o", "target")
	ids := map[string]string{}
	for _, tab := range ts.List() {
		ids[tab.Record.Name] = tab.Record.ID
	}
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "")
	inProject(ts, ids["o"], p.ID, "builder", "1A1", "")
	withSession(ts, ids["o"], "s-o")
	for _, try := range []struct {
		op   string
		args map[string]any
	}{
		{"update-tab", map[string]any{"name": "main", "group": "main", "key": "main", "role": "harness"}},
		{"start-session", map[string]any{"role": "harness"}},
		{"start-session", map[string]any{"role": "Harness"}},
		{"start-session", map[string]any{"role": "builder", "key": "main"}},
		{"start-session", map[string]any{"role": "builder", "key": " MAIN\n"}},
		{"new-tab", map[string]any{"kind": "claude", "key": "main", "role": "harness", "name": "main"}},
		{"project-create", map[string]any{"name": "Mine", "shape": "single", "role": "builder"}},
		{"project-grow", map[string]any{"brief": "x"}},
		{"repo-home-create", map[string]any{"repo": "x"}},
		{"role-write", map[string]any{"name": "harness", "content": "x"}},
		{"move-tab", map[string]any{"id": ids["o"], "project": ""}},
	} {
		raw, _ := json.Marshal(try.args)
		srv.call(protocol.Message{Type: protocol.TypeCall, Op: try.op, Caller: ids["o"], Args: raw})
		for _, tab := range ts.List() {
			if r := tab.Record; r.ID != ids["main"] && r.ID != ids["harness"] && mainAgent(r, srv.mainOf) {
				t.Fatalf("%s %v made %s a main agent", try.op, try.args, r.Name)
			}
		}
		if _, fail := opCall(t, srv, "close-tab", ids["o"], map[string]any{"id": ids["target"]}); fail == "" {
			t.Fatalf("after %s an ordinary session closed another's tab", try.op)
		}
	}
}

// A call that says it's from a main agent is taken only from a program
// running in that agent's own tab. TestMain's binary isn't, so a call made
// from here is refused, and one made by a program in the tab isn't.
func TestACallFromAMainAgentComesFromItsTab(t *testing.T) {
	srv, ts, dir, main, _ := reachServer(t)
	ln, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			srv.addClient(nc)
		}
	}()
	id, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	nc, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	callsFrom(t, aProgramApart(t))
	raw, _ := json.Marshal(map[string]any{"id": id})
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "close-tab", Caller: main, Args: raw}); err != nil {
		t.Fatal(err)
	}
	nc.SetReadDeadline(time.Now().Add(busy))
	var reply protocol.Message
	if err := json.NewDecoder(nc).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply.Error, "can't tell whether this program is running in the tab main,") {
		t.Fatalf("answered %+v", reply)
	}
	if ts.Get(id) == nil {
		t.Fatal("the tab closed")
	}
	pid := ts.Get(main).Term.ProgramPID()
	if !srv.runsIn(pid, main) || srv.runsIn(pid, id) || srv.runsIn(os.Getpid(), main) || srv.runsIn(0, main) {
		t.Error("runsIn is wrong about whose program a process is")
	}
}

// listenAt serves srv on a socket in dir, and gives its path.
func listenAt(t *testing.T, srv *Server, dir string) string {
	t.Helper()
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			srv.addClient(nc)
		}
	}()
	return sock
}

// callOver sends op to sock from this program, as caller, and gives why it was refused.
func callOver(t *testing.T, sock, op, caller, args string) string {
	t.Helper()
	nc, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: op, Caller: caller, Args: json.RawMessage(args)}); err != nil {
		t.Fatal(err)
	}
	nc.SetReadDeadline(time.Now().Add(busy))
	var reply protocol.Message
	if err := json.NewDecoder(nc).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	return reply.Error
}

// A board is changed only by a program in the tab the call says it's from: the
// board tab's own, or the session that added the card.
func TestABoardIsChangedFromItsTab(t *testing.T) {
	srv, ts, dir := forumServer(t)
	sock := listenAt(t, srv, dir)
	session, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	if fail := boardCall(t, srv, "board-add", session, map[string]any{"title": "x"}, nil); fail != "" {
		t.Fatal(fail)
	}
	other, _ := sessionTab(t, ts, dir, "1C1", claude.Done)
	callsFrom(t, ts.Get(other).Term.ProgramPID())
	for _, caller := range []string{boardTab(t, ts, dir), session} {
		for _, op := range []string{"board-add", "board-update", "board-delete", "board-restore", "board-move", "board-send", "board-fold"} {
			if fail := callOver(t, sock, op, caller, `{"id":"b1","title":"y"}`); !strings.Contains(fail, "came from a program running in tab") {
				t.Errorf("%s: %q", op, fail)
			}
		}
	}
	if todo, _ := srv.boardFacts(forumProject); todo != 1 {
		t.Errorf("%d cards to do, want 1", todo)
	}
	// Just after a restart a tab isn't back yet, which is no fault of the caller's.
	ts.mu.Lock()
	ts.pending = map[string]store.TabRecord{"coming": {ID: "coming", Kind: "claude", ProjectID: forumProject}}
	ts.returning["coming"] = true
	ts.mu.Unlock()
	if fail := callOver(t, sock, "board-add", "coming", `{"title":"y"}`); !strings.Contains(fail, "still bringing it back") {
		t.Errorf("a tab on its way back: %q", fail)
	}
	ts.mu.Lock()
	delete(ts.pending, "coming")
	delete(ts.returning, "coming")
	ts.mu.Unlock()
}

// The tools an agent has, run in its tab, do change it.
func TestAnAgentsToolsChangeTheBoard(t *testing.T) {
	srv, ts, dir := forumServer(t)
	sock := listenAt(t, srv, dir)
	in, ready := filepath.Join(dir, "in"), filepath.Join(dir, "go")
	rpc := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"board_add","arguments":{"title":"from its tab"}}}
`
	must(t, os.WriteFile(in, []byte(rpc), 0o600))
	script := `while [ ! -f "$1" ]; do sleep 0.05; done; (cat "$2"; sleep 30) | INOUT_SOCKET="$3" "$4" mcp`
	tab, err := ts.New("command", dir, "", []string{"/bin/sh", "-c", script, "sh", ready, in, sock, os.Getenv("INOUT_BIN")})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(tab.Record.ID, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key = "claude", forumProject, "1B2"
		return true
	})
	must(t, os.WriteFile(ready, nil, 0o600))
	eventually(t, busy, "the card", func() bool { todo, _ := srv.boardFacts(forumProject); return todo == 1 })
}

// Only the harness and main agents are told, as they start, that the rule
// for other sessions isn't theirs.
func TestAMainAgentIsToldWhatItMayDo(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main", "worker", "float", "shell")
	inProject(ts, ids["main"], forumProject, "planner", "main", "")
	inProject(ts, ids["worker"], forumProject, "builder", "1B1", "")
	ts.update(ids["float"], func(r *store.TabRecord) bool { r.FloatOf = ids["main"]; return true })
	for who, want := range map[string]bool{"harness": true, "main": true, "worker": false, "float": false, "shell": false} {
		for _, e := range []claude.Event{{Name: "SessionStart", Source: "startup"}, {Name: "SessionStart", Source: "compact"}, {Name: "UserPromptSubmit"}} {
			got := strings.Contains(srv.handOver(ids[who], e).Context, mainAgentNote)
			if got != (want && e.Name == "SessionStart") {
				t.Errorf("%s at %s %s: told %v", who, e.Name, e.Source, got)
			}
		}
	}
}

// A main agent whose role is to direct is told to leave the work to the
// sessions under it. A one-session project's session is its main agent too,
// but it's there to do the work, so it isn't told.
func TestOnlyMainAgentsThatDirectAreToldNotToDoTheWork(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main", "worker")
	inProject(ts, ids["worker"], forumProject, "planner", "1B1", "")
	told := func(id string) bool {
		return strings.Contains(srv.handOver(id, claude.Event{Name: "SessionStart", Source: "compact"}).Context, directNote)
	}
	for role, want := range map[string]bool{"planner": true, "repo": true, "standing": true,
		"builder": false, "writer": false, "scout": false, "reviewer": false, "improver": false, "gardener": false, "": false} {
		inProject(ts, ids["main"], forumProject, role, "main", "")
		if got := told(ids["main"]); got != want {
			t.Errorf("main agent with role %q: told %v", role, got)
		}
	}
	if !told(ids["harness"]) {
		t.Error("the harness isn't told")
	}
	if told(ids["worker"]) {
		t.Error("a workstream's session is told")
	}
}

// Something typed and deleted again leaves the mark on, but the box is empty.
func TestADeletedDraftIsntHalfTyped(t *testing.T) {
	_, ts, dir, _, _ := reachServer(t)
	id, _ := boxedTab(t, ts, dir, "1A1", emptyBox)
	ts.setDraft(id, true)
	if tab := ts.Get(id); !halfTyped(tab) {
		t.Error("a key Claude may not have drawn yet doesn't count")
	}
	tab := ts.Get(id)
	tab.Typed = time.Now().Add(-2 * drawWait)
	tab.LastOutput = tab.Typed.Add(-time.Second)
	if !halfTyped(tab) {
		t.Error("a key a hung Claude hasn't drawn doesn't count")
	}
	tab.LastOutput = tab.Typed.Add(time.Second)
	if halfTyped(tab) {
		t.Error("an empty box counts as half typed")
	}
	tab.Typed = time.Time{} // marked before the server started
	if halfTyped(tab) {
		t.Error("an empty box counts as half typed after a restart")
	}
	full, _ := boxedTab(t, ts, dir, "1A2", typedBox)
	if !halfTyped(ts.Get(full)) {
		t.Error("text in the box with no mark doesn't count")
	}
}
