package server

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// aProgramApart is a program that nothing ties to a tab, nor to what runs the
// tests: what started it has gone, and so has its terminal session.
func aProgramApart(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", "sleep 60 >/dev/null 2>&1 & echo $!")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.Output()
	must(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	must(t, err)
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	eventually(t, 10*time.Second, "the sleep", func() bool { return proc.Name(pid) == "sleep" }) // it's a copy of sh at first
	return pid
}

// answerApart answers the question that's up in the window, and is it.
func answerApart(t *testing.T, win *testClient, choice string) protocol.Message {
	t.Helper()
	q := win.next("the question", func(m protocol.Message) bool { return m.Type == protocol.TypeAsk && m.Open })
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: choice})
	return q
}

func questionsUp(srv *Server) int {
	srv.askMu.Lock()
	defer srv.askMu.Unlock()
	return len(srv.asks)
}

func TestEveryCallComesFromTheTabItNames(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "agent", "other")
	in := func(name string) int { return ts.Get(ids[name]).Term.ProgramPID() }
	for _, op := range []string{"whoami", "forum-post", "closed-tabs", "reopen-tab", "deliveries-ack", "hook", "board-add", "settings", "close-tab"} {
		m := protocol.Message{Op: op, Caller: ids["agent"]}
		callsFrom(t, in("agent"))
		if err := srv.notItsTab(m, nil); err != nil {
			t.Errorf("%s from its own tab: %v", op, err)
		}
		callsFrom(t, in("other"))
		if err := srv.notItsTab(m, nil); err == nil || !strings.Contains(err.Error(), "it came from a program running in tab") {
			t.Errorf("%s from another tab: %v", op, err)
		}
	}
	// A Claude's MCP server asks for these once, as it starts.
	for _, op := range anyTab {
		if err := srv.notItsTab(protocol.Message{Op: op, Caller: ids["agent"]}, nil); err != nil {
			t.Errorf("%s: %v", op, err)
		}
	}
}

// What started it has gone, but it's still in the terminal of the tab.
func TestAProgramWhoseParentHasGoneIsStillInItsTab(t *testing.T) {
	srv, ts, _, dir, _ := harnessServer(t)
	pidFile := dir + "/left.pid"
	tab, err := ts.New("command", dir, "left", []string{"sh", "-c", "(sleep 60 & echo $! > " + pidFile + ".tmp; mv " + pidFile + ".tmp " + pidFile + "); exec sleep 60"})
	must(t, err)
	pid := scriptPID(t, dir, "left")
	eventually(t, 10*time.Second, "what started it to go", func() bool { return proc.Parent(pid) == 1 })
	if !srv.runsIn(pid, tab.Record.ID) {
		t.Error("it isn't in its tab")
	}
}

// One InOut can't place is asked about once, refused until there's a yes, and
// then is in that tab and no other.
func TestAProgramApartIsAskedAboutOnce(t *testing.T) {
	srv, _, ids, _, win := askServer(t)
	pid, id := aProgramApart(t), ids["agent"]
	if err := srv.placeCaller(pid, id, "forum-read"); err == nil || !strings.Contains(err.Error(), "no InOut window is open") {
		t.Fatalf("with no window: %v", err)
	}
	win.greetAsking()
	for range 2 {
		if err := srv.placeCaller(pid, id, "forum-read"); err == nil || !strings.Contains(err.Error(), "has asked the user") {
			t.Fatalf("while it's asked: %v", err)
		}
	}
	if srv.runsIn(pid, id) {
		t.Fatal("it's in the tab with no yes")
	}
	if srv.asksWaiting() {
		t.Error("the question holds up an update")
	}
	q := answerApart(t, win, "y")
	if q.Name != "Let a program use InOut as the session agent?" {
		t.Errorf("asked %q: %s", q.Name, q.Text)
	}
	eventually(t, 10*time.Second, "the yes", func() bool { return srv.runsIn(pid, id) })
	must(t, srv.placeCaller(pid, id, "forum-read"))
	if err := srv.placeCaller(pid, ids["harness"], "forum-read"); err == nil || questionsUp(srv) > 0 {
		t.Errorf("as another tab: %v", err)
	}
	// A restart doesn't ask again.
	if got := loadApart().tab(pid); got != id {
		t.Errorf("kept as %q", got)
	}
}

func TestANoToAProgramApartHolds(t *testing.T) {
	srv, _, ids, _, win := askServer(t)
	win.greetAsking()
	pid, id := aProgramApart(t), ids["agent"]
	if srv.placeCaller(pid, id, "forum-read") == nil {
		t.Fatal("taken with no yes")
	}
	answerApart(t, win, "n")
	eventually(t, 10*time.Second, "the no", func() bool {
		err := srv.placeCaller(pid, id, "forum-read")
		return err != nil && strings.Contains(err.Error(), "the user said it isn't")
	})
	if questionsUp(srv) > 0 {
		t.Error("it asks again")
	}
}

// Another program that is later given the same pid has no yes.
func TestAYesIsForThatProgramOnly(t *testing.T) {
	setup(t)
	a := loadApart()
	pid := aProgramApart(t)
	a.said[pid] = apartSaid{Tab: "x", Started: startedAt(pid) - 1, Answer: askYes}
	if got := a.tab(pid); got != "" {
		t.Errorf("it's in %q", got)
	}
}

// A Claude in tmux shows its state once there's a yes, and is told why not at
// its next prompt until then.
func TestAClaudeApartShowsItsStateAfterAYes(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	pid, id := aProgramApart(t), ids["agent"]
	callsFrom(t, pid)
	hook := func(name string) hookAnswer {
		t.Helper()
		raw, _ := json.Marshal(hookArgs{PID: pid, Event: claude.Event{Name: name, SessionID: "s1", Prompt: "go"}})
		nc := dial()
		must(t, protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "hook", Caller: id, Args: raw}))
		nc.SetReadDeadline(time.Now().Add(busy))
		m, err := protocol.NewDecoder(nc).Next()
		must(t, err)
		var got hookAnswer
		must(t, json.Unmarshal(m.Data, &got))
		return got
	}
	if got := hook("SessionStart"); got.Taken || !strings.Contains(got.Context, "can't tell whether this program is running in tab") {
		t.Fatalf("before a yes: %+v", got)
	}
	if got := hook("PostToolUse"); got.Context != "" {
		t.Errorf("told between prompts: %+v", got)
	}
	if questionsUp(srv) > 0 {
		t.Error("its hooks had the user asked")
	}
	if srv.placeCaller(pid, id, "whoami") == nil {
		t.Fatal("a tool of its was taken before a yes")
	}
	answerApart(t, win, "y")
	eventually(t, 10*time.Second, "the yes", func() bool { return srv.runsIn(pid, id) })
	if got := hook("UserPromptSubmit"); !got.Taken {
		t.Errorf("after a yes: %+v", got)
	}
	if c := ts.Get(id).Record.Claude; c == nil || c.PID != pid || c.State != claude.Working {
		t.Errorf("the tab has %+v", c)
	}
}

// An ordinary session sees and opens only the closed tabs it could have read,
// by their places in its own list. The user in a shell of theirs sees them all.
func TestClosedTabsAreForWhoCouldReadThem(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "agent", "ours", "theirs", "mine")
	a, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	b, err := srv.work.Create("Egg cup", "", time.Now())
	must(t, err)
	repoKnown(t, ts, ids["agent"], ids["ours"], ids["theirs"], ids["mine"])
	for name, project := range map[string]string{"agent": a.ID, "ours": a.ID, "theirs": b.ID} {
		ts.update(ids[name], func(r *store.TabRecord) bool { r.ProjectID, r.Repo = project, ""; return true })
	}
	ts.update(ids["agent"], func(r *store.TabRecord) bool { r.Kind = "claude"; return true })
	withSession(ts, ids["agent"], "s-agent")
	for _, name := range []string{"ours", "theirs"} {
		ts.Close(ids[name])
		eventually(t, 10*time.Second, name+" to close", func() bool { return ts.Get(ids[name]) == nil })
	}
	list := func(caller string, all bool) (out []string) {
		t.Helper()
		var got []protocol.ClosedTab
		opAnswer(t, srv, "closed-tabs", caller, map[string]any{"all": all}, &got)
		for _, c := range got {
			out = append(out, c.Name)
		}
		slices.Sort(out)
		return out
	}
	for _, all := range []bool{false, true} {
		if got := list(ids["agent"], all); !slices.Equal(got, []string{"ours"}) {
			t.Errorf("the session sees %q", got)
		}
		for _, who := range []string{"harness", "mine"} {
			if got := list(ids[who], all); !slices.Equal(got, []string{"ours", "theirs"}) {
				t.Errorf("%s sees %q", who, got)
			}
		}
	}
	if _, fail := opCall(t, srv, "reopen-tab", ids["agent"], map[string]any{"id": ids["theirs"]}); !strings.Contains(fail, "no closed tab had the id") {
		t.Errorf("opening another project's gave %q", fail)
	}
	if said, _ := opCall(t, srv, "act", ids["agent"], actArgs{"action": "tab-history"}); strings.Contains(said, "theirs") {
		t.Errorf("run_action lists %q", said)
	}
	// theirs closed last, so it's 0 in the whole list and ours is 0 in its own.
	var got struct {
		ID string `json:"id"`
	}
	opAnswer(t, srv, "reopen-tab", ids["agent"], map[string]any{"index": 0}, &got)
	if r := ts.Get(got.ID); r == nil || r.Record.ProjectID != a.ID {
		t.Errorf("0 opened %+v", r)
	}
	// An agent a script runs in the user's shell isn't the user.
	agent := pidScript(t, dir, "codex", "sleep 60; :")
	must(t, os.Rename(agent, dir+"/codex"))
	cmd := exec.Command("sh", dir+"/codex")
	must(t, cmd.Start())
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	scriptPID(t, dir, "codex")
	if srv.seesEveryClosed(ts.Get(ids["mine"]).Record, cmd.Process.Pid) {
		t.Error("an agent in the user's shell sees every closed tab")
	}
	if _, err := srv.run(protocol.Message{Op: "closed-tabs"}); err == nil {
		t.Error("a call from no tab was answered")
	}
}

// tmux goes on after the tab it was started in has closed.
func TestAClaudeIsToldItsTabHasClosed(t *testing.T) {
	srv, _, _, _, _ := harnessServer(t)
	told := func(event string) string {
		t.Helper()
		var why unplaced
		if err := srv.notItsTab(protocol.Message{Op: "hook", Caller: "gone"}, nil); !errors.As(err, &why) {
			t.Fatalf("got %v", err)
		}
		raw, _ := json.Marshal(hookArgs{Event: claude.Event{Name: event}})
		return hookRefused(raw, why).Context
	}
	if got := told("UserPromptSubmit"); !strings.Contains(got, "no open tab has the id gone") {
		t.Errorf("at a prompt: %q", got)
	}
	if got := told("SessionStart") + told("Stop"); got != "" { // a tab still starting looks the same
		t.Errorf("otherwise: %q", got)
	}
}
