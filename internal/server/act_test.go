package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

type actArgs = map[string]any

// actWindow is a window that takes acts and answers each with what says gives.
func actWindow(t *testing.T, srv *Server, says func(protocol.Act) protocol.Act) (w *client, asked func() []protocol.Act) {
	t.Helper()
	w = splitsWindow(t, srv)
	w.takesActs = true
	srv.greeted(w)
	got := make(chan protocol.Act, 100)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
			}
			w.mu.Lock()
			queue := w.queue
			w.queue = nil
			w.mu.Unlock()
			for _, m := range queue {
				if m.Type != protocol.TypeAct {
					continue
				}
				got <- *m.Act
				answer := says(*m.Act)
				w.handle(protocol.Message{Type: protocol.TypeAct, ID: m.ID, Act: &answer})
			}
		}
	}()
	return w, func() []protocol.Act {
		var out []protocol.Act
		for len(got) > 0 {
			out = append(out, <-got)
		}
		return out
	}
}

func did(said, undo string) func(protocol.Act) protocol.Act {
	return func(protocol.Act) protocol.Act { return protocol.Act{Said: said, Undo: undo} }
}

func TestActWithNoNameListsTheActions(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one")
	list, why := opCall(t, srv, "act", ids["one"], actArgs{})
	if why != "" {
		t.Fatal(why)
	}
	for _, want := range []string{"split-pane <tab>", "fold <heading>", "board [<project>]", "reopen-tab [<closed tab>]", "only when they asked"} {
		if !strings.Contains(list, want) {
			t.Errorf("the list has no %q:\n%s", want, list)
		}
	}
}

// Tabs go by id, by number or by name, and the answer says how to undo it.
func TestActAsksTheWindowAboutTheTabsNamed(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one", "two", "three")
	_, asked := actWindow(t, srv, did("put two beside three", "take-out-pane x"))
	for _, on := range []string{ids["two"], srv.numberOf(ids["two"]), "TWO"} {
		said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "split-pane", "on": on, "beside": "three", "side": "left"})
		if why != "" || !strings.Contains(said, "put two beside three") || !strings.Contains(said, "inout act take-out-pane x") {
			t.Fatalf("on %s: %q, %q", on, said, why)
		}
		got := asked()
		if len(got) != 1 || got[0] != (protocol.Act{Name: "split-pane", By: "one", Tab: ids["two"], Beside: ids["three"], Side: "left"}) {
			t.Fatalf("on %s the window was asked %+v", on, got)
		}
	}
	opCall(t, srv, "act", ids["one"], actArgs{"action": "split-pane", "on": "two"})
	if got := asked(); len(got) != 1 || got[0].Beside != ids["one"] {
		t.Errorf("with no beside: %+v, want the agent's own tab", got)
	}
}

func TestActNeedsATabThatIsClear(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one", "two", "three")
	ts.Rename(ids["three"], "two")
	_, asked := actWindow(t, srv, did("done", ""))
	for on, want := range map[string]string{"two": ids["three"], "nobody": "nobody", "": "needs a tab"} {
		if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "split-pane", "on": on}); !strings.Contains(why, want) {
			t.Errorf("on %q: %q, want %q in it", on, why, want)
		}
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("the window was asked %+v", got)
	}
}

func TestActRefusesWhatIsntAnAgents(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one")
	set, err := settings.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv.tabs.setSettings(set)
	_, asked := actWindow(t, srv, did("done", ""))
	_, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "quit-all"})
	if !strings.Contains(why, "only the user quits") || !strings.Contains(why, "ctrl+b Q") {
		t.Errorf("quit-all: %q, want why and the key", why)
	}
	if _, why = opCall(t, srv, "act", ids["one"], actArgs{"action": "make-tea"}); !strings.Contains(why, "make-tea") {
		t.Errorf("make-tea: %q", why)
	}
	if _, why = opCall(t, srv, "act", "", actArgs{"action": "zoom"}); why == "" {
		t.Error("a call from no tab was taken")
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("the window was asked %+v", got)
	}
}

// The window the user last typed in is the one that does it.
func TestActGoesToTheWindowLastTypedIn(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one")
	first, askedFirst := actWindow(t, srv, did("done", ""))
	_, askedSecond := actWindow(t, srv, did("done", ""))
	srv.used(first)
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "zoom"}); why != "" {
		t.Fatal(why)
	}
	if a, b := askedFirst(), askedSecond(); len(a) != 1 || len(b) != 0 {
		t.Errorf("the first was asked %d times, the second %d", len(a), len(b))
	}
}

// The window is told of a line half typed where its keys are, however long ago,
// when it's asked to go somewhere: the rest would go to another Claude.
func TestGoingWaitsForAHalfTypedLine(t *testing.T) {
	defer func(a, b time.Duration) { actBusyWait, actRetry = a, b }(actBusyWait, actRetry)
	actBusyWait, actRetry = 50*time.Millisecond, 5*time.Millisecond
	srv, ts, ids, _ := callServer(t, "one", "two")
	w, _ := actWindow(t, srv, func(a protocol.Act) protocol.Act {
		if a.Unsent {
			return protocol.Act{Busy: true, Unsent: true}
		}
		return protocol.Act{Said: "done"}
	})
	w.mu.Lock()
	w.focused = ids["one"]
	w.mu.Unlock()
	does := func(name string) string {
		_, why := opCall(t, srv, "act", ids["two"], actArgs{"action": name})
		return why
	}
	ts.setDraft(ids["one"], true)
	if why := does("previous-session"); !strings.Contains(why, "half typed") {
		t.Errorf("going with a line half typed: %q", why)
	}
	if why := does("zoom"); why != "" {
		t.Errorf("zoom: %s", why)
	}
	ts.setDraft(ids["one"], false)
	if why := does("previous-session"); why != "" {
		t.Errorf("once it's sent: %s", why)
	}
	ts.leaveDraft(ids["one"]) // a command for the user to read and send
	if why := does("previous-session"); !strings.Contains(why, "waiting to be sent") {
		t.Errorf("with a command left there: %q", why)
	}
}

// An agent's goto waits as its other moves do. The user's own doesn't, nor one
// to the tab the window is on, and an older window is still taken there.
func TestAnAgentsGotoWaitsForAHalfTypedLine(t *testing.T) {
	defer func(a, b time.Duration) { actBusyWait, actRetry = a, b }(actBusyWait, actRetry)
	actBusyWait, actRetry = 50*time.Millisecond, 5*time.Millisecond
	srv, ts, ids, _ := callServer(t, "one", "two", "agent", "user")
	ts.mu.Lock()
	ts.tabs[ids["agent"]].tab.Record.Kind = "claude"
	ts.mu.Unlock()
	knows := true
	w, asked := actWindow(t, srv, func(a protocol.Act) protocol.Act {
		switch {
		case !knows:
			return protocol.Act{Why: "this window doesn't know the action " + a.Name}
		case a.Unsent:
			return protocol.Act{Busy: true, Unsent: true}
		}
		return protocol.Act{Said: "yes"}
	})
	on := func() string {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.focused
	}
	goes := func(by, to string) string {
		_, why := opCall(t, srv, "goto", ids[by], map[string]string{"id": ids[to]})
		return why
	}
	w.goTo(ids["one"])
	ts.setDraft(ids["one"], true)
	if why := goes("agent", "two"); !strings.Contains(why, "half typed") || on() != ids["one"] {
		t.Errorf("with a line half typed: %q, on %s", why, on())
	}
	page := func(space string) {
		ts.mu.Lock()
		ts.tabs[ids["user"]].tab.Record.Space = space
		ts.mu.Unlock()
	}
	page("fake.all")
	if why := goes("user", "two"); why != "" || on() != ids["two"] {
		t.Errorf("a plugin's page: %q, on %s", why, on())
	}
	page("")
	w.goTo(ids["one"])
	asked()
	if why := goes("agent", "one"); why != "" || len(asked()) != 0 {
		t.Errorf("to the tab it's on: %q", why)
	}
	if why := goes("user", "two"); why != "" || on() != ids["two"] {
		t.Errorf("the user's own: %q, on %s", why, on())
	}
	w.goTo(ids["one"])
	ts.setDraft(ids["one"], false)
	if why := goes("agent", "two"); why != "" || on() != ids["two"] {
		t.Errorf("once it's sent: %q, on %s", why, on())
	}
	w.goTo(ids["one"])
	ts.setDraft(ids["one"], true)
	knows = false
	if why := goes("agent", "two"); why != "" || on() != ids["two"] {
		t.Errorf("an older window: %q, on %s", why, on())
	}
}

// The last try has the window offer it, and the agent hears that it did and not
// to ask again. Nothing was done, so the log has nothing.
func TestTheLastTryIsAnOffer(t *testing.T) {
	defer func(a, b time.Duration) { actBusyWait, actRetry = a, b }(actBusyWait, actRetry)
	actBusyWait, actRetry = 50*time.Millisecond, 5*time.Millisecond
	srv, ts, ids, _ := callServer(t, "one", "two", "agent")
	ts.mu.Lock()
	ts.tabs[ids["agent"]].tab.Record.Kind = "claude"
	ts.mu.Unlock()
	w, asked := actWindow(t, srv, func(a protocol.Act) protocol.Act {
		if a.Offer {
			return protocol.Act{Offered: true}
		}
		return protocol.Act{Busy: true}
	})
	w.goTo(ids["one"])
	for op, args := range map[string]any{"goto": map[string]string{"id": ids["two"]}, "act": actArgs{"action": "overview"}} {
		asked()
		got, why := opCall(t, srv, op, ids["agent"], args)
		if why != "" || !strings.Contains(got, "Don't ask again") {
			t.Errorf("%s: %q, %q", op, got, why)
		}
		tries := asked()
		if last := tries[len(tries)-1]; len(tries) < 2 || tries[0].Offer || !last.Offer || last.By != "agent" || op == "goto" && last.Tab != ids["two"] {
			t.Errorf("%s: asked %+v", op, tries)
		}
		w.mu.Lock()
		on := w.focused
		w.mu.Unlock()
		if on != ids["one"] {
			t.Errorf("%s moved the window to %s", op, on)
		}
	}
	if b, err := os.ReadFile(paths.MainAgentActs()); err == nil && len(b) > 0 {
		t.Errorf("the log has %s", b)
	}
}

// The tab may close while the goto waits.
func TestAnAgentsGotoToATabThatClosesMeanwhile(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one", "two", "agent")
	ts.mu.Lock()
	ts.tabs[ids["agent"]].tab.Record.Kind = "claude"
	ts.mu.Unlock()
	w, _ := actWindow(t, srv, func(protocol.Act) protocol.Act {
		ts.Close(ids["two"])
		for end := time.Now().Add(5 * time.Second); ts.Get(ids["two"]) != nil && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		return protocol.Act{Said: "yes"}
	})
	w.goTo(ids["one"])
	if got, why := opCall(t, srv, "goto", ids["agent"], map[string]string{"id": ids["two"]}); !strings.Contains(why, "no tab has the id") {
		t.Errorf("answered %q, %q", got, why)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.focused != ids["one"] {
		t.Errorf("the window is on %s", w.focused)
	}
}

// In a plugin's float a letter may be a command, so nothing there counts, but for
// an agent's own prompt there.
func TestHalfTypedInAPluginsFloat(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one", "two")
	ts.mu.Lock()
	r := &ts.tabs[ids["one"]].tab.Record
	r.Kind, r.Space = "claude", "fake.all"
	ts.mu.Unlock()
	ts.setDraft(ids["one"], true)
	w := splitsWindow(t, srv)
	w.mu.Lock()
	w.focused = ids["one"]
	w.mu.Unlock()
	if in := srv.halfTypedIn(w, ids["one"]); in == "" {
		t.Error("a line to the agent that asks isn't seen")
	}
	if in := srv.halfTypedIn(w, ids["two"]); in != "" {
		t.Errorf("another agent's: %q", in)
	}
}

func TestActWaitsWhileTheUserIsTyping(t *testing.T) {
	defer func(a, b time.Duration) { actBusyWait, actRetry = a, b }(actBusyWait, actRetry)
	actBusyWait, actRetry = 300*time.Millisecond, 5*time.Millisecond
	srv, _, ids, _ := callServer(t, "one")
	busy := 3
	actWindow(t, srv, func(protocol.Act) protocol.Act {
		if busy--; busy >= 0 {
			return protocol.Act{Busy: true}
		}
		return protocol.Act{Said: "done"}
	})
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "previous-session"}); why != "" {
		t.Fatalf("it wasn't asked again: %s", why)
	}
	busy = 1 << 30
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "previous-session"}); !strings.Contains(why, "in the middle of something") {
		t.Errorf("%q", why)
	}
}

func TestActSaysWhenNoWindowCan(t *testing.T) {
	defer func(d time.Duration) { actAnswerWait = d }(actAnswerWait)
	actAnswerWait = 50 * time.Millisecond
	srv, _, ids, _ := callServer(t, "one")
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "zoom"}); !strings.Contains(why, "no InOut window is open") {
		t.Errorf("no window: %q", why)
	}
	w := splitsWindow(t, srv)
	srv.greeted(w)
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "zoom"}); !strings.Contains(why, "older") {
		t.Errorf("a window from an older build: %q", why)
	}
	w.takesActs = true
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "zoom"}); !strings.Contains(why, "didn't answer") {
		t.Errorf("a window that hangs: %q", why)
	}
}

func TestActWritesDownWhoDidIt(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one", "two")
	actWindow(t, srv, did("done", ""))
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "split-pane", "on": "two"}); why != "" {
		t.Fatal(why)
	}
	log, _ := os.ReadFile(paths.MainAgentActs())
	for _, want := range []string{`"did":"split-pane"`, `"id":"` + ids["one"] + `"`, `"id":"` + ids["two"] + `"`} {
		if !strings.Contains(string(log), want) {
			t.Errorf("no %s in the log: %s", want, log)
		}
	}
}

func TestActOpensAProjectByName(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts.update(ids["one"], func(r *store.TabRecord) bool { r.ProjectID = p.ID; return true })
	_, asked := actWindow(t, srv, did("done", ""))
	for _, on := range []string{"", "kitchen TIMER", p.ID} {
		if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "board", "on": on}); why != "" {
			t.Fatal(why)
		}
		if got := asked(); len(got) != 1 || got[0].Project != p.ID {
			t.Errorf("on %q: %+v", on, got)
		}
	}
	if err := srv.work.Archive(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "board"}); !strings.Contains(why, "archived") {
		t.Errorf("an archived one: %q", why)
	}
}

// The tab calls' own rules hold here too: this agent didn't open the tab.
func TestActKeepsTheRulesOnOthersTabs(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one", "two")
	for _, args := range []actArgs{
		{"action": "rename-tab", "on": "two", "name": "mine"},
		{"action": "close-tab", "on": "two"},
		{"action": "move-tab", "on": "two"},
	} {
		if said, why := opCall(t, srv, "act", ids["one"], args); why == "" {
			t.Errorf("%v: %q", args, said)
		}
	}
	if r := ts.Get(ids["two"]); r == nil || r.Record.Name != "two" {
		t.Fatalf("two is %+v", r)
	}
	said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "rename-tab", "name": "mine"})
	if why != "" || !strings.Contains(said, `rename-tab `+ids["one"]+` --name one`) {
		t.Errorf("its own: %q, %q", said, why)
	}
}

func TestActBringsBackTheTabThatClosed(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one", "two", "three")
	ts.Close(ids["two"])
	ts.Close(ids["three"])
	eventually(t, 10*time.Second, "both to close", func() bool { return len(ts.closedInfo()) == 2 })
	if list, _ := opCall(t, srv, "act", ids["one"], actArgs{"action": "tab-history"}); !strings.Contains(list, ids["two"]) {
		t.Errorf("the history: %q", list)
	}
	said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "reopen-tab", "on": "two"})
	if why != "" || !strings.Contains(said, "two is open again") {
		t.Fatalf("%q, %q", said, why)
	}
	// It didn't open two, so closing it again isn't its to do.
	if strings.Contains(said, "To undo it") {
		t.Errorf("it offers an undo it would be refused: %q", said)
	}
	if left := ts.closedInfo(); len(left) != 1 || left[0].ID != ids["three"] {
		t.Errorf("still closed: %+v", left)
	}
}

// An action whose answer never came may still have been done.
func TestActWritesDownWhatWasntAnswered(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one", "two")
	was := actAnswerWait
	actAnswerWait = 20 * time.Millisecond
	t.Cleanup(func() { actAnswerWait = was })
	w := splitsWindow(t, srv)
	w.takesActs = true
	srv.greeted(w)
	if _, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "zoom"}); !strings.Contains(why, "didn't answer") {
		t.Fatalf("it says %q", why)
	}
	if b, err := os.ReadFile(paths.MainAgentActs()); err != nil || !strings.Contains(string(b), `"unanswered":true`) {
		t.Errorf("the log: %s, %v", b, err)
	}
}

func TestActSaysEscGoesBack(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one")
	actWindow(t, srv, did("took you here", protocol.ActUndoEsc))
	if said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "settings"}); why != "" || !strings.Contains(said, "Esc") || strings.Contains(said, "inout") {
		t.Errorf("%q, %q", said, why)
	}
}

// The way back is the tab the window was on, and there's none when it stayed.
func TestActSaysTheWayBackOnlyWhenItWent(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one", "two")
	w, _ := actWindow(t, srv, func(a protocol.Act) protocol.Act {
		if a.Name == "overview" {
			return protocol.Act{Said: "took you here", Undo: protocol.ActUndoBack}
		}
		return protocol.Act{Said: "that's where the window was already"}
	})
	on := ids["two"]
	w.mu.Lock()
	w.focused, w.base = on, on
	w.mu.Unlock()
	if said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "overview"}); why != "" || !strings.HasSuffix(said, "inout goto "+on) {
		t.Errorf("%q, %q", said, why)
	}
	if said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "help"}); why != "" || strings.Contains(said, "undo") {
		t.Errorf("%q, %q", said, why)
	}
}

// A shell it starts in a float is its own to type in and close. Another
// project's float, and the global one, are for main agents.
func TestActStartsAShellInAFloat(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one", "top")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	other, err := srv.work.Create("Other", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts.update(ids["one"], func(r *store.TabRecord) bool {
		r.ProjectID, r.Kind = p.ID, "claude"
		r.Claude = &claude.Session{ID: "s1", State: claude.Working}
		return true
	})
	said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "float-shell"})
	if why != "" || !strings.Contains(said, "Kitchen timer's float") {
		t.Fatalf("%q, %q", said, why)
	}
	var shell *Tab
	for _, tab := range ts.List() {
		if tab.Record.FloatShell {
			shell = tab
		}
	}
	me := ts.Get(ids["one"]).Record
	if shell == nil || shell.Record.ProjectID != p.ID || mayTouch("send-tab", me, shell.Record, nil) != nil || mayTouch("close-tab", me, shell.Record, nil) != nil {
		t.Errorf("the shell is %+v", shell)
	}
	for _, c := range []struct{ who, on string }{{"one", other.ID}, {"one", "top level"}, {"top", ""}, {"top", "top level"}} {
		if said, why := opCall(t, srv, "act", ids[c.who], actArgs{"action": "float-shell", "on": c.on}); !strings.Contains(why, "main agent") {
			t.Errorf("%s on %q: %q, %q", c.who, c.on, said, why)
		}
	}
	// With no session of its own it couldn't close the shell, so it isn't told it can.
	ts.update(ids["one"], func(r *store.TabRecord) bool { r.Claude = nil; return true })
	if said, why := opCall(t, srv, "act", ids["one"], actArgs{"action": "float-shell"}); why != "" || strings.Contains(said, "To undo it") {
		t.Errorf("%q, %q", said, why)
	}
}

// Each action does what its call does, by whichever map the call is in, and a
// move says whose it was.
func TestActMovesATab(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a")
	q, err := srv.work.Create("Kiln", "", time.Now())
	must(t, err)
	if said, why := opCall(t, srv, "act", ids["harness"], actArgs{"action": "move-tab", "on": ids["a"], "project": q.ID}); why != "" {
		t.Fatalf("%q, %q", said, why)
	}
	if r := ts.Get(ids["a"]).Record; r.ProjectID != q.ID || r.Placed == nil || r.Placed.By != ids["harness"] {
		t.Errorf("it's in %q, placed %+v", r.ProjectID, r.Placed)
	}
}
