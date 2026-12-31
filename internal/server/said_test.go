package server

// These tests have a stand-in agent say what it's doing, with the signal Codex
// prints and with inout report. No real agent is ever run.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	inout "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// talker puts a program called name first on PATH that runs what sayTo gives
// it, and writes every byte typed at it to <dir>/<tab id>.typed. With paste it
// turns on bracketed paste.
func talker(t *testing.T, dir, name string, paste bool) {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o700))
	mode := ""
	if paste {
		mode = `printf '\033[?2004h'` + "\n"
	}
	script := "#!/bin/sh\nstty raw -echo\nf=\"$STAND_IN_DIR/$INOUT_TAB_ID\"\n" + mode +
		"(n=0; while :; do if [ -e \"$f.say.$n\" ]; then . \"$f.say.$n\"; n=$((n+1)); else sleep 0.02; fi; done) </dev/null &\n" +
		"echo READY\nexec cat >> \"$f.typed\"\n"
	must(t, os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700))
	if !strings.HasPrefix(os.Getenv("PATH"), bin+":") {
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	}
	t.Setenv("STAND_IN_DIR", dir)
}

// sayTo has the talker in tab id run sh.
func sayTo(t *testing.T, dir, id, sh string) {
	t.Helper()
	next, err := filepath.Glob(filepath.Join(dir, id+".say.*"))
	must(t, err)
	file := filepath.Join(dir, id+".say."+strconv.Itoa(len(next)))
	must(t, os.WriteFile(filepath.Join(dir, "say.tmp"), []byte(sh+"\n"), 0o600))
	must(t, os.Rename(filepath.Join(dir, "say.tmp"), file))
}

// signals has the talker in tab id print the signal with those fields.
func signals(t *testing.T, dir, id string, fields ...string) {
	t.Helper()
	var sh strings.Builder
	for _, f := range fields {
		sh.WriteString(`printf '\033]7501;` + f + `\033\\';`)
	}
	sayTo(t, dir, id, sh.String())
}

func ready(t *testing.T, ts *Tabs, id string) {
	t.Helper()
	eventually(t, 10*time.Second, "the stand-in to be ready", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 40), "READY") })
}

// said waits for tab id's agent to be in state, known or not.
func saidIs(t *testing.T, ts *Tabs, id string, known bool, state claude.State) store.TabRecord {
	t.Helper()
	var r store.TabRecord
	eventually(t, 10*time.Second, "the state "+string(state), func() bool {
		r = ts.Get(id).Record
		return (r.Said != nil) == known && (!known || r.Said.State == state)
	})
	return r
}

type toldNews struct {
	sync.Mutex
	all []claudeNews
}

func (n *toldNews) got() []claudeNews {
	n.Lock()
	defer n.Unlock()
	return slices.Clone(n.all)
}

func newsOf(ts *Tabs) *toldNews {
	n := &toldNews{}
	ts.listen(func(_ string, news claudeNews, _ store.TabRecord) {
		n.Lock()
		defer n.Unlock()
		n.all = append(n.all, news)
	})
	return n
}

// talking is a server with a caller's tab and a talker as Codex in a tab the
// caller opened.
func talking(t *testing.T, paste bool, names ...string) (srv *Server, ts *Tabs, ids map[string]string, dir, id string) {
	t.Helper()
	srv, ts, ids, dir = callServer(t, append([]string{"caller"}, names...)...)
	talker(t, dir, "codex", paste)
	withSession(ts, ids["caller"], "sess-1")
	id, _ = startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	ready(t, ts, id)
	return srv, ts, ids, dir, id
}

func listedState(t *testing.T, srv *Server, caller, id string) listedTab {
	t.Helper()
	from, err := srv.callerRecord("list-tabs", caller)
	must(t, err)
	for _, l := range srv.listed(from, time.Now()) {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("tab %s isn't listed", id)
	return listedTab{}
}

// What the agent says shows in list_tabs, in the window's list, in the order
// of what needs the user and as news.
func TestAnotherAgentsStateShows(t *testing.T) {
	srv, ts, ids, dir, id := talking(t, true)
	news := newsOf(ts)
	if l := listedState(t, srv, ids["caller"], id); l.State != "" {
		t.Errorf("before it says anything it's %q", l.State)
	}
	for _, tc := range []struct{ say, state, ask, why string }{
		{"state=working", "working", "", ""},
		{"state=blocked:kind=permission", "needs_you", "wants your approval", ""},
		{"state=done", "done", "", ""},
		{"state=error", "error", "", "error"},
		{"state=idle", "", "", ""},
	} {
		signals(t, dir, id, tc.say)
		r := saidIs(t, ts, id, true, claude.State(tc.state))
		if l := listedState(t, srv, ids["caller"], id); l.State != tc.state || l.NeedsYou != tc.ask || l.Stopped != tc.why {
			t.Errorf("after %s list_tabs has %+v", tc.say, l)
		}
		for _, info := range srv.tabsMessage(ts.List()).Tabs {
			if info.ID == id && (info.State != tc.state || info.NeedsYou != tc.ask || info.Stopped != tc.why || info.Since == 0 && tc.state != "" || info.Replayed) {
				t.Errorf("after %s the window has %+v", tc.say, info)
			}
		}
		if waits := slices.Contains(ts.waitingOrder(), id); waits != (tc.state == "needs_you" || tc.state == "error") {
			t.Errorf("after %s it waits on the user: %v", tc.say, waits)
		}
		if r.Claude != nil {
			t.Errorf("after %s it has a Claude's record: %+v", tc.say, r.Claude)
		}
	}
	if got := news.got(); !slices.Equal(got, []claudeNews{newsNeedsYou, newsDone, newsFailed}) {
		t.Errorf("news %v", got)
	}
	if got := newsText(store.TabRecord{Kind: "shell", Name: "x", Said: &store.Said{State: claude.NeedsYou, Name: "aider"}}, newsNeedsYou, false); got != "x needs you: aider is waiting" {
		t.Errorf("the notification says %q", got)
	}
}

// A turn that finishes and is followed by another state in one write is still
// news, one that was cancelled isn't, and the same news isn't told twice in a
// moment.
func TestAnotherAgentsNews(t *testing.T) {
	_, ts, _, dir, id := talking(t, true)
	news := newsOf(ts)
	signals(t, dir, id, "state=working", "state=idle")
	saidIs(t, ts, id, true, "")
	if got := news.got(); len(got) != 0 {
		t.Errorf("a cancelled turn told of %v", got)
	}
	signals(t, dir, id, "state=working", "state=done", "state=idle", "state=working", "state=done", "state=working")
	saidIs(t, ts, id, true, claude.Working)
	eventually(t, 5*time.Second, "the news", func() bool { return len(news.got()) > 0 })
	time.Sleep(100 * time.Millisecond)
	if got := news.got(); !slices.Equal(got, []claudeNews{newsDone}) {
		t.Errorf("two turns in a moment told of %v", got)
	}
}

// An agent typed in a shell shows its state too, and that goes when it's
// killed, when it couldn't say so itself.
func TestAnAgentInAShellThatIsKilled(t *testing.T) {
	_, ts, _, dir := callServer(t, "caller")
	talker(t, dir, "codex", true)
	tab, err := ts.New("shell", dir, "sh", nil)
	must(t, err)
	id := tab.Record.ID
	tab.Term.Paste("codex\r")
	ready(t, ts, id)
	signals(t, dir, id, "state=working:app=Codex")
	r := saidIs(t, ts, id, true, claude.Working)
	if !otherAgent(ts.Get(id)) || agentName(r) != "Codex" || r.Kind != "shell" {
		t.Errorf("got %+v", r)
	}
	pid := 0
	eventually(t, 10*time.Second, "the agent's process", func() bool {
		pid, _, _ = ts.Get(id).Term.Info()
		return pid != 0 && pid != tab.Term.ProgramPID()
	})
	must(t, syscall.Kill(-pid, syscall.SIGKILL))
	saidIs(t, ts, id, false, "")
	if otherAgent(ts.Get(id)) {
		t.Error("the shell is still taken for an agent")
	}
}

// What a command in a shell ended as stays until the next command.
func TestAnEndedStateStaysInTheShell(t *testing.T) {
	srv, ts, _, dir := callServer(t, "caller")
	tab, err := ts.New("shell", dir, "sh", nil)
	must(t, err)
	id := tab.Record.ID
	tab.Term.Paste("printf '\\033]7501;state=working\\007\\033]7501;state=done\\007'\r")
	saidIs(t, ts, id, true, claude.Done)
	eventually(t, 5*time.Second, "the prompt", func() bool { return shellAtPrompt(ts.Get(id).Record, tab.Term) })
	ts.checkSaid(id)
	if r := ts.Get(id).Record; r.Said == nil || r.Said.State != claude.Done {
		t.Fatalf("it went: %+v", r.Said)
	}
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
	saidIs(t, ts, id, false, "")
}

// Enter goes to another agent only when it has said it's at its prompt.
func TestEnterInAnotherAgentsTab(t *testing.T) {
	srv, ts, ids, dir, id := talking(t, true)
	sends := 0
	send := func(what, wantSaid, refused string, enter bool) {
		t.Helper()
		sends++
		before := typedAt(dir, id)
		said, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hi", "enter": true})
		if !strings.Contains(said, wantSaid) || (refused == "") != (fail == "") || !strings.Contains(fail, refused) {
			t.Errorf("%s: answered %q, %q", what, said, fail)
		}
		want := before + "\x1b[200~hi\x1b[201~"
		if enter {
			want += "\r"
		}
		if refused != "" {
			want = before
		}
		eventually(t, 5*time.Second, what+": the text", func() bool { return len(typedAt(dir, id)) >= len(want) })
		time.Sleep(50 * time.Millisecond)
		if got := typedAt(dir, id); got != want {
			t.Errorf("%s: it was sent %q, want %q", what, strings.TrimPrefix(got, before), strings.TrimPrefix(want, before))
		}
		srv.drafting(id, false)
	}
	send("nothing said", "InOut can't see what Codex is doing", "", false)
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	send("working", "Codex is working", "", false)
	signals(t, dir, id, "state=blocked")
	saidIs(t, ts, id, true, claude.NeedsYou)
	send("asking", "", "waiting on an answer", false)
	for _, state := range []string{"idle", "done", "error"} {
		signals(t, dir, id, "state=working", "state="+state)
		saidIs(t, ts, id, true, shownAs[state])
		send(state, "ok", "", true)
	}
	send("again at once", "a moment ago", "", false)

	signals(t, dir, id, "state=working", "state=idle")
	saidIs(t, ts, id, true, "")
	srv.drafting(id, true)
	send("something half typed", "typed there and not sent", "", false)
	sayTo(t, dir, id, `printf '\033[?2004l'`)
	eventually(t, 5*time.Second, "pasting to go off", func() bool { return !ts.Get(id).Term.Modes().BracketedPaste })
	said, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hi", "enter": true})
	if fail != "" || !strings.Contains(said, "hasn't turned on pasting") {
		t.Errorf("idle without pasting: %q, %q", said, fail)
	}
}

var shownAs = map[string]claude.State{"idle": "", "done": claude.Done, "error": claude.Error}

// The state is looked at again just before typing: one that has changed since
// the call, with the change still only in the terminal, is seen.
func TestAStateThatChangesBeforeTyping(t *testing.T) {
	srv, ts, ids, dir, id := talking(t, true)
	signals(t, dir, id, "state=idle")
	saidIs(t, ts, id, true, "")
	gate := make(chan struct{})
	if !srv.input(id, "a test's hold", func(*tabInput) { <-gate }) {
		t.Fatal("the tab isn't taking input")
	}
	type answer struct{ said, fail string }
	done := make(chan answer)
	go func() {
		said, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hi", "enter": true})
		done <- answer{said, fail}
	}()
	time.Sleep(100 * time.Millisecond) // it has passed the first look
	signals(t, dir, id, "state=blocked")
	saidIs(t, ts, id, true, claude.NeedsYou)
	// As if this server hadn't got to it.
	ts.mu.Lock()
	e := ts.tabs[id]
	e.tab.Record.Said, e.signal.Seq = &store.Said{}, 0
	ts.mu.Unlock()
	close(gate)
	if a := <-done; !strings.Contains(a.fail, "waiting on an answer") {
		t.Errorf("answered %+v", a)
	}
	if got := typedAt(dir, id); got != "" {
		t.Errorf("%q was typed at a question", got)
	}
}

// With no bracketed paste a letter can answer a menu, so nothing is typed
// until the agent is known to be idle. The user's own keys always go through.
func TestNoTextWithoutPasting(t *testing.T) {
	srv, ts, ids, dir, id := talking(t, false)
	send := func() (string, string) {
		return opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "y"})
	}
	_, fail := send()
	wantFail(t, "nothing said", fail, "hasn't turned on pasting")
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	_, fail = send()
	wantFail(t, "working", fail, "hasn't turned on pasting")
	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Code: 'k', Text: "k"}})
	eventually(t, 5*time.Second, "the user's key", func() bool { return typedAt(dir, id) == "k" })
	srv.drafting(id, false)
	signals(t, dir, id, "state=idle")
	saidIs(t, ts, id, true, "")
	if _, fail = send(); fail != "" {
		t.Errorf("idle: %q", fail)
	}
}

// After a restart the last state shows, but it's no news and isn't enough to
// press Enter on.
func TestAnotherAgentsStateAfterARestart(t *testing.T) {
	_, ts, ids, dir, id := talking(t, true)
	signals(t, dir, id, "state=working", "state=done")
	saidIs(t, ts, id, true, claude.Done)
	run := ts.Get(id).Record.Run
	ts.DetachAll()

	srv, ts := startAgain(t)
	news := newsOf(ts)
	eventually(t, 10*time.Second, "the tab to be back", func() bool { return ts.Get(id) != nil })
	r := saidIs(t, ts, id, true, claude.Done)
	if !r.Said.Replayed || !r.Said.Since.IsZero() || r.Run != run || run == "" {
		t.Errorf("got %+v, run %q, want %q", r.Said, r.Run, run)
	}
	for _, info := range srv.tabsMessage(ts.List()).Tabs {
		if info.ID == id && (info.State != "done" || !info.Replayed) {
			t.Errorf("the window has %+v", info)
		}
	}
	said, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hi", "enter": true})
	if fail != "" || !strings.Contains(said, "since InOut restarted") {
		t.Errorf("answered %q, %q", said, fail)
	}
	if got := news.got(); len(got) != 0 {
		t.Errorf("news %v", got)
	}
	srv.drafting(id, false)
	signals(t, dir, id, "state=idle")
	eventually(t, 5*time.Second, "it to say so again", func() bool { return !ts.Get(id).Record.Said.Replayed })
	if said, fail = opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hi", "enter": true}); said != "ok" {
		t.Errorf("once it has said so: %q, %q", said, fail)
	}
}

// Nothing a Claude prints counts, before or after its hooks have come.
func TestAClaudesSignalIsIgnored(t *testing.T) {
	_, ts, _, dir := callServer(t, "caller")
	talker(t, dir, "claude", true)
	news := newsOf(ts)
	shell, err := ts.New("shell", dir, "sh", nil)
	must(t, err)
	id := shell.Record.ID
	shell.Term.Paste(filepath.Join(dir, "bin", "claude") + "\r") // by its path, as a login shell has its own order
	ready(t, ts, id)
	pid := 0
	eventually(t, 10*time.Second, "claude's process", func() bool {
		pid, _, _ = shell.Term.Info()
		return pid != 0 && pid != shell.Term.ProgramPID()
	})
	if !ts.Hook(id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s", Prompt: "go"}) {
		t.Fatal("the hook wasn't taken")
	}
	signals(t, dir, id, "state=done")
	eventually(t, 5*time.Second, "the signal to be read", func() bool { return shell.Term.Signal().Seq > 0 })
	time.Sleep(100 * time.Millisecond)
	ts.readSignal(id)
	if r := ts.Get(id).Record; r.Said != nil || doing(r).State != claude.Working {
		t.Errorf("got %+v, %+v", r.Said, r.Claude)
	}
	if got := news.got(); !slices.Equal(got, []claudeNews{newsGoesOn}) { // the prompt's own, from the hook
		t.Errorf("news %v", got)
	}
	if _, err := ts.Report(id, reportArgs{State: "done"}); err == nil {
		t.Error("a report was taken in a Claude's tab")
	}
	ts.Hook(id, pid, claude.Event{Name: "SessionEnd", SessionID: "s", Reason: "prompt_input_exit"})
	ts.readSignal(id)
	if r := ts.Get(id).Record; r.Kind != "shell" || r.Said != nil {
		t.Errorf("once it has ended: %s, %+v", r.Kind, r.Said)
	}
}

// inout report, run in the tab by a program there, and what refuses it.
func TestInoutReport(t *testing.T) {
	srv, ts, ids, dir, id := talking(t, true)
	ln, err := listen(paths.Socket())
	must(t, err)
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	news := newsOf(ts)
	answer := filepath.Join(dir, "answer")
	reports := func(args string) string {
		t.Helper()
		os.Remove(answer)
		sayTo(t, dir, id, `"`+inoutBin()+`" report `+args+` > "`+answer+`.tmp" 2>&1; mv "`+answer+`.tmp" "`+answer+`"`)
		var b []byte
		eventually(t, 10*time.Second, "the answer", func() bool { b, err = os.ReadFile(answer); return err == nil })
		return string(b)
	}
	if got := reports(`needs_you "Run it?" --session conv-1`); got != "reported\n" {
		t.Errorf("answered %q", got)
	}
	r := saidIs(t, ts, id, true, claude.NeedsYou)
	if r.Said.Ask != "Run it?" || !r.Said.Report || r.AgentSession != "conv-1" {
		t.Errorf("got %+v, session %q", r.Said, r.AgentSession)
	}
	if got := news.got(); !slices.Equal(got, []claudeNews{newsNeedsYou}) {
		t.Errorf("news %v", got)
	}
	// Another tab's, by its id alone.
	if got := reports(`done; INOUT_TAB_ID=` + ids["caller"] + ` "` + inoutBin() + `" report done`); !strings.Contains(got, "it came from a program running in tab") {
		// the first answer went to the terminal
		t.Errorf("for another tab it answered %q", got)
	}
	saidIs(t, ts, id, true, claude.Done)
	if r := ts.Get(ids["caller"]).Record; r.Said != nil {
		t.Errorf("another tab has %+v", r.Said)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := inout.Call(ctx, "report", id, reportArgs{State: "idle"}, nil); err == nil {
		t.Error("one from outside every tab was taken")
	}
	// The signal says it better, once there is one.
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	reports("done")
	if r := ts.Get(id).Record; r.Said.State != claude.Working {
		t.Errorf("a report won over the signal: %+v", r.Said)
	}
	for _, bad := range []reportArgs{{}, {State: "finished"}, {Session: "-x"}, {Session: "a b"}, {State: "done", Session: "a\x1bb"}} {
		if _, err := ts.Report(id, bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

// An agent may type into and close the tabs it opened, while it's the same
// start of the same agent.
func TestAnAgentOwnsTheTabsItOpened(t *testing.T) {
	srv, ts, _, _, id := talking(t, true)
	opened, _ := startID(t, srv, "new-tab", id, map[string]any{"kind": "command", "argv": []string{"cat"}})
	run := ts.Get(id).Record.Run
	if o := ts.Get(opened).Record.OpenedBy; o == nil || run == "" || *o != (store.Opener{Tab: id, Run: run}) {
		t.Fatalf("opened by %+v, run %q", o, run)
	}
	send := func() string {
		_, fail := opCall(t, srv, "send-tab", id, map[string]any{"id": opened, "text": "x"})
		return fail
	}
	if fail := send(); fail != "" {
		t.Errorf("its own tab: %q", fail)
	}
	was := ts.Get(id).Record
	for what, change := range map[string]func(r *store.TabRecord){
		"a shell it came back as": func(r *store.TabRecord) { r.Kind = "shell" },
		"another start of it":     func(r *store.TabRecord) { newRun(r) },
		"a Claude started there":  func(r *store.TabRecord) { r.Kind, r.Claude = "claude", &claude.Session{ID: "s"} },
	} {
		ts.update(id, func(r *store.TabRecord) bool { change(r); return true })
		if fail := send(); fail == "" {
			t.Errorf("%s may type into the tab", what)
		}
		ts.update(id, func(r *store.TabRecord) bool { *r = was; return true })
	}
	if _, fail := opCall(t, srv, "close-tab", id, map[string]any{"id": opened}); fail != "" {
		t.Errorf("closing it: %q", fail)
	}
	eventually(t, 10*time.Second, "it to close", func() bool { return ts.Get(opened) == nil })
}

// Closing a project waits for another agent as for a Claude, and asks when it
// can't tell. projects_list counts it.
func TestProjectWithAnotherAgent(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "m", "s")
	talker(t, dir, "codex", true)
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	id, _ := startID(t, srv, "new-tab", ids["m"], map[string]any{"agent": "codex"})
	inProject(ts, id, p, "builder", "1B2", "")
	ts.Rename(id, "x")
	ready(t, ts, id)
	summary := func() (s projectSummary) {
		for _, s = range srv.projectsList() {
			if s.ID == p {
				return s
			}
		}
		return s
	}
	before := summary()
	if before.Sessions != 3 {
		t.Errorf("%d sessions, want the main agent, the session and Codex", before.Sessions)
	}
	closing := func(args map[string]any) string {
		_, fail := opCall(t, srv, "project-close", ids["m"], args)
		return fail
	}
	wantFail(t, "not known", closing(nil), "x may be working")
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	wantFail(t, "working", closing(map[string]any{"confirmed": "close it"}), "x is working")
	signals(t, dir, id, "state=blocked")
	saidIs(t, ts, id, true, claude.NeedsYou)
	wantFail(t, "asking", closing(nil), "x is waiting on the user")
	if got := summary(); got.Waiting != before.Waiting+1 {
		t.Errorf("%d waiting, was %d", got.Waiting, before.Waiting)
	}
	signals(t, dir, id, "state=idle")
	saidIs(t, ts, id, true, "")
	if fail := closing(nil); fail != "" {
		t.Errorf("idle: %q", fail)
	}
}

// A forum post is typed to another agent's session once that is known to be
// idle, and waits until then.
func TestAPostWakesAnotherAgent(t *testing.T) {
	srv, ts, dir := forumServer(t)
	talker(t, dir, "codex", true)
	codex, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Agent: "codex"}})
	must(t, err)
	made, err := ts.Open("", Opening{Cwd: dir, Choice: &codex, Project: forumProject, Key: "1B1"})
	must(t, err)
	id := made.Record.ID
	ready(t, ts, id)
	_, err = srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "One thing", Affects: []string{"1B1"}})
	must(t, err)
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	time.Sleep(200 * time.Millisecond)
	if got := typedAt(dir, id); got != "" {
		t.Fatalf("typed %q before it was idle", got)
	}
	signals(t, dir, id, "state=done")
	eventually(t, 10*time.Second, "the post", func() bool { return strings.HasSuffix(typedAt(dir, id), "\x1b[201~\r") })
	if got := typedAt(dir, id); strings.Count(got, "\r") != 1 {
		t.Errorf("typed %q", got)
	}
}

func TestReportArgsAreWhatTheCommandSends(t *testing.T) {
	b, err := json.Marshal(reportArgs{State: "done"})
	must(t, err)
	if string(b) != `{"state":"done","message":"","session":""}` {
		t.Errorf("got %s", b)
	}
}
