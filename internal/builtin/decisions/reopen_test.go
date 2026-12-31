package decisions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Answering a session that has no tab open reopens its conversation in a
// new tab, through serve and a stand-in InOut.

// reopenAnswers answers tab/open with tab t9.
func reopenAnswers(method string) string {
	switch method {
	case "tab/open":
		return `{"tab":"t9"}`
	case "tab/get":
		return `{"id":"t9","state":"done"}`
	}
	return ""
}

// transcript puts a conversation for session under r's home, started in
// cwd.
func (r *paneRig) transcript(session, cwd string) string {
	r.t.Helper()
	dir := filepath.Join(r.home, ".claude", "projects", "-work-app")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		r.t.Fatal(err)
	}
	path := filepath.Join(dir, session+".jsonl")
	lines := `{"type":"summary","summary":"Cache work"}` + "\n" +
		`{"type":"user","cwd":"` + cwd + `","sessionId":"` + session + `","message":{"role":"user","content":"hi"}}` + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return path
}

// hostCalls is every request serve made of InOut by that method, its
// params.
func hostCalls(t *testing.T, r *paneRig, method string) []map[string]any {
	var out []map[string]any
	for _, m := range requests(t, r.out) {
		if m.Method == method {
			var p map[string]any
			json.Unmarshal(m.Params, &p)
			out = append(out, p)
		}
	}
	return out
}

func TestAnswerClosedSessionOpensTab(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	cwd := t.TempDir()
	path := r.transcript("s-closed", cwd)
	r.add(repo, choice("Where the cache lives", "s-closed", func(d *store.Decision) { readyWith(1)(d); d.Project = "Cache" }))
	r.add(repo, choice("Cache size", "s-closed", readyWith(2)))
	taken := call("Cache expiry", "s-closed")
	taken.State = "sent" // Claude's call, already acted on
	r.add(repo, taken)
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	p.until("opening", func(s pane.Snapshot) bool {
		return s.Notice == "Opening d1's session in a new tab. The 2 answers go to it when it starts."
	})
	var opens []map[string]any
	waitFor(t, "tab/open", func() bool { opens = hostCalls(t, r, "tab/open"); return len(opens) == 1 })
	o := opens[0]
	if o["kind"] != "claude" || o["resume"] != "s-closed" || o["cwd"] != cwd || o["group"] != "Cache" || o["name"] != "Decisions: Where the cache lives" {
		t.Errorf("tab/open %v", o)
	}
	if n := len(delivers(t, r)); n != 0 {
		t.Fatalf("%d deliveries before the session started", n)
	}

	// The overrule, with no tab open, goes to the same reopening.
	p.act(pane.Action{Do: "overrule", Folder: r.folder(), ID: "d3", Option: 2})
	p.until("added", func(s pane.Snapshot) bool {
		return s.Notice == "Overruled d3. It goes to d1's session when its new tab starts."
	})

	r.notify("claude/sessionStart", map[string]any{"tab": "t9", "session": "s-closed", "source": "resume", "cwd": cwd, "transcriptPath": path})
	got := waitDelivers(t, r, 1)[0]
	text, _ := got["text"].(string)
	if got["tab"] != "t9" || got["session"] != "s-closed" || !strings.Contains(text, "d1") || !strings.Contains(text, "d2") || !strings.Contains(text, "d3") {
		t.Errorf("claude/deliver %v", got)
	}
	p.until("sent", func(s pane.Snapshot) bool { return strings.HasPrefix(s.Notice, "Sent 3 answers.") })
	for _, id := range []string{"d1", "d2", "d3"} {
		if d := r.read(id); d.HeldFor == nil || d.HeldFor.Tab != "t9" || d.HeldFor.Session != "s-closed" {
			t.Errorf("%s held for %+v", id, d.HeldFor)
		}
	}
	eq(t, "tab/opens", len(hostCalls(t, r, "tab/open")), 1)
}

func TestOneTabPerSession(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	cwd := t.TempDir()
	path := r.transcript("s-closed", cwd)
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	p.until("opening", func(s pane.Snapshot) bool {
		return s.Notice == "Opening d1's session in a new tab. The answer goes to it when it starts."
	})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	// Nothing new to send: d1 is already waiting for the tab.
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	p.until("nothing", func(s pane.Snapshot) bool { return s.Notice == "Nothing to send." })
	r.add(repo, choice("Cache size", "s-closed", readyWith(2)))
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	p.until("added", func(s pane.Snapshot) bool {
		return s.Notice == "The answer goes to d1's session when its new tab starts."
	})
	eq(t, "tab/opens", len(hostCalls(t, r, "tab/open")), 1)

	r.notify("claude/sessionStart", map[string]any{"tab": "t9", "session": "s-closed", "source": "resume", "cwd": cwd, "transcriptPath": path})
	got := waitDelivers(t, r, 1)
	text, _ := got[0]["text"].(string)
	if len(got) != 1 || !strings.Contains(text, "d1") || !strings.Contains(text, "d2") {
		t.Errorf("claude/deliver %v", got)
	}
	eq(t, "tab/opens", len(hostCalls(t, r, "tab/open")), 1)
}

func TestReopenedSessionWithANewIDGetsTheAnswers(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	cwd := t.TempDir()
	r.transcript("s-closed", cwd)
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	r.add(repo, choice("Still open", "s-closed", nil))
	// One in another repository, which wasn't sent, goes along too.
	other := "web-89abcdef"
	r.add(other, choice("Elsewhere", "s-closed", nil))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	// The resume came up as a new session, and its transcript names no
	// decision, so nothing was adopted.
	r.notify("claude/sessionStart", map[string]any{"tab": "t9", "session": "s-new", "source": "resume", "cwd": cwd, "transcriptPath": ""})
	got := waitDelivers(t, r, 1)[0]
	if got["tab"] != "t9" || got["session"] != "s-new" {
		t.Errorf("claude/deliver %v", got)
	}
	for _, id := range []string{"d1", "d2"} {
		if d := r.read(id); d.Session != "s-new" || d.MovedFrom != "s-closed" {
			t.Errorf("%s session %q moved from %q", id, d.Session, d.MovedFrom)
		}
	}
	if h := r.read("d1").HeldFor; h == nil || h.Session != "s-new" {
		t.Errorf("d1 held for %+v", h)
	}
	if d, err := store.Open(filepath.Join(r.home, ".claude", "decisions", other)).Read("d1"); err != nil || d.Session != "s-new" {
		t.Errorf("the other repository's d1 %+v %v", d, err)
	}
}

func TestReopenTabClosedBeforeItStarts(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	r.transcript("s-closed", t.TempDir())
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	p.until("opening", func(s pane.Snapshot) bool { return strings.HasPrefix(s.Notice, "Opening d1's session") })
	r.notify("tab/closed", map[string]any{"id": "t9"})
	p.until("back", func(s pane.Snapshot) bool {
		return s.Notice == "d1's new tab closed before Claude started in it. It waits as a ready answer."
	})
	if d := r.read("d1"); d.State != "ready" || d.HeldFor != nil {
		t.Errorf("d1 %s held %+v", d.State, d.HeldFor)
	}
	// It is free to send again, which opens another tab.
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "a second tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 2 })
	eq(t, "deliveries", len(delivers(t, r)), 0)
}

func TestAnswerClosedSessionWithNoTranscriptWaits(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	r.add(repo, choice("Where the cache lives", "s-gone", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-gone"})
	p.until("can't", func(s pane.Snapshot) bool {
		return s.Notice == "d1's session can't be reopened: its conversation isn't on this machine. It waits as a ready answer."
	})
	eq(t, "tab/opens", len(hostCalls(t, r, "tab/open")), 0)
}

func TestReopenOverruleFirstOpensTab(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	cwd := t.TempDir()
	path := r.transcript("s-closed", cwd)
	taken := call("Cache expiry", "s-closed")
	taken.State = "sent"
	r.add(repo, taken)
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "overrule", Folder: r.folder(), ID: "d1", Option: 2})
	p.until("opening", func(s pane.Snapshot) bool {
		return s.Notice == "Overruled d1. Opening d1's session in a new tab. The answer goes to it when it starts."
	})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	r.notify("claude/sessionStart", map[string]any{"tab": "t9", "session": "s-closed", "source": "resume", "cwd": cwd, "transcriptPath": path})
	got := waitDelivers(t, r, 1)[0]
	if text, _ := got["text"].(string); got["tab"] != "t9" || !strings.Contains(text, "overruled") {
		t.Errorf("claude/deliver %v", got)
	}
}

func TestReopenTabOpenFails(t *testing.T) {
	r := startServeWith(t, twoTabs, func(method string) string {
		if method == "tab/open" {
			return "error:no room"
		}
		return ""
	})
	r.transcript("s-closed", t.TempDir())
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	p.until("failed", func(s pane.Snapshot) bool {
		return strings.HasPrefix(s.Notice, "Couldn't open a tab for d1's session: ") && strings.Contains(s.Notice, "no room") &&
			strings.HasSuffix(s.Notice, ". It waits as a ready answer.")
	})
	// Free to send again.
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "a second tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 2 })
}

// heldOpen answers tab/open only once the test lets it go, so an event can
// come before the answer.
func heldOpen(release <-chan struct{}) func(string) string {
	return func(method string) string {
		if method == "tab/open" {
			<-release
		}
		return reopenAnswers(method)
	}
}

func TestReopenSessionStartBeforeTabOpenAnswer(t *testing.T) {
	release := make(chan struct{})
	r := startServeWith(t, twoTabs, heldOpen(release))
	cwd := t.TempDir()
	r.transcript("s-closed", cwd)
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	// The start is read before the answer, as it is written first.
	r.notify("claude/sessionStart", map[string]any{"tab": "t9", "session": "s-new", "source": "resume", "cwd": cwd})
	close(release)
	got := waitDelivers(t, r, 1)[0]
	if got["tab"] != "t9" || got["session"] != "s-new" {
		t.Errorf("claude/deliver %v", got)
	}
}

func TestReopenTabClosedBeforeTabOpenAnswer(t *testing.T) {
	release := make(chan struct{})
	r := startServeWith(t, twoTabs, heldOpen(release))
	r.transcript("s-closed", t.TempDir())
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	r.notify("tab/closed", map[string]any{"id": "t9"})
	close(release)
	p.until("closed", func(s pane.Snapshot) bool {
		return s.Notice == "d1's new tab closed before Claude started in it. It waits as a ready answer."
	})
	eq(t, "deliveries", len(delivers(t, r)), 0)
}

func TestReopenFolderGone(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	gone := filepath.Join(t.TempDir(), "deleted")
	r.transcript("s-closed", gone)
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	r.add(repo, choice("Cache size", "s-closed", readyWith(2)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	p.until("gone", func(s pane.Snapshot) bool {
		return s.Notice == "d1's session can't be reopened: its folder "+gone+" no longer exists. They wait as ready answers."
	})
	eq(t, "tab/opens", len(hostCalls(t, r, "tab/open")), 0)
}

func TestReopenNothingLeftAtStart(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	cwd := t.TempDir()
	r.transcript("s-closed", cwd)
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	// Answered in chat meanwhile.
	d := r.read("d1")
	d.State = "sent"
	if err := store.Open(r.folder()).Write(d); err != nil {
		t.Fatal(err)
	}
	r.notify("claude/sessionStart", map[string]any{"tab": "t9", "session": "s-closed", "source": "resume", "cwd": cwd})
	p.until("nothing left", func(s pane.Snapshot) bool {
		return s.Notice == "d1's session started, but there was nothing left to send."
	})
	eq(t, "deliveries", len(delivers(t, r)), 0)
}

// An answer Claude was handed counts as sent, so reopening a session doesn't
// send it again.
func TestReopenSkipsToldAnswers(t *testing.T) {
	r := startServeWith(t, twoTabs, reopenAnswers)
	cwd := t.TempDir()
	r.transcript("s-closed", cwd)
	r.add(repo, choice("Where the cache lives", "s-closed", readyWith(1)))
	r.add(repo, choice("Runner", "s-closed", func(d *store.Decision) { readyWith(1)(d); d.ToldAt = now(); d.ToldTo = "s-closed" }))
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "send", Session: "s-closed"})
	waitFor(t, "tab/open", func() bool { return len(hostCalls(t, r, "tab/open")) == 1 })
	r.notify("claude/sessionStart", map[string]any{"tab": "t9", "session": "s-closed", "source": "resume", "cwd": cwd})
	text, _ := waitDelivers(t, r, 1)[0]["text"].(string)
	if !strings.Contains(text, "d1 (") || strings.Contains(text, "d2 ") {
		t.Errorf("pointer %q", text)
	}
}
