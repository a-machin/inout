package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// kinds is the kind of each entry, newest first.
func kinds(list []protocol.Notification) []string {
	var out []string
	for _, n := range list {
		out = append(out, n.Kind)
	}
	return out
}

// Every sort of toast or note is recorded, newest first, with the tab's name
// and emoji as they were then.
func TestHistoryRecordsEachKindNewestFirst(t *testing.T) {
	srv, ts, _, id, _ := notifyServer(t, false) // notify off: still recorded
	ts.update(id, func(r *store.TabRecord) bool { r.Emoji = "🚀"; return true })
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "ship it"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", NotificationType: "permission_prompt",
		Message: "which distro\nis home?"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if _, err := srv.look(id, "check the README", false); err != nil {
		t.Fatal(err)
	}
	cwd := ts.Get(id).Record.Cwd
	if _, err := srv.offer(id, filepath.Join(cwd, "docs", "roadmap.md"), 0); err != nil {
		t.Fatal(err)
	}
	srv.history.add(protocol.Notification{Kind: protocol.NotifyPlugin, Plugin: "Tally", Text: "built"})

	got := srv.history.list()
	want := []string{"plugin", "offer", "look", "done", "needs_you"}
	if k := kinds(got); fmt.Sprint(k) != fmt.Sprint(want) {
		t.Fatalf("kinds %v, want %v", k, want)
	}
	for _, n := range got[1:] {
		if n.Tab != id || n.Name != "deploy" || n.Emoji != "🚀" {
			t.Errorf("entry %+v isn't about the tab as it was", n)
		}
		if n.At == 0 {
			t.Errorf("entry %+v has no time", n)
		}
	}
	if got[3].Text != "ship it" {
		t.Errorf("done says %q, want the prompt that started the turn", got[3].Text)
	}
	if got[4].Text != "which distro is home?" || got[2].Text != "check the README" || got[1].Text != "docs/roadmap.md" {
		t.Errorf("texts %q, %q, %q", got[4].Text, got[2].Text, got[1].Text)
	}
	if got[0].Plugin != "Tally" {
		t.Errorf("plugin %+v", got[0])
	}

	// Renamed or closed, the entries still say what the tab was.
	ts.Rename(id, "other")
	for _, n := range srv.history.list()[1:] {
		if n.Name != "deploy" {
			t.Errorf("after a rename: %+v", n)
		}
	}
}

func TestHistoryRecordsPluginToast(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"ui.notify"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	if _, err := callAs(t, srv, "fake", "toast/show", map[string]any{"tab": x, "text": "about\nx"}); err != nil {
		t.Fatal(err)
	}
	got := srv.history.list()
	if len(got) != 1 || got[0].Kind != protocol.NotifyPlugin || got[0].Plugin != "Fake" || got[0].Tab != x || got[0].Text != "about x" {
		t.Fatalf("history %+v", got)
	}
}

func TestHistoryKeepsNewest500(t *testing.T) {
	setup(t)
	h := newHistory(paths.Notifications())
	for i := range 520 {
		h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: fmt.Sprint(i)})
	}
	h.close()
	got := h.list()
	if len(got) != 500 || got[0].Text != "519" || got[499].Text != "20" {
		t.Fatalf("%d entries, first %q last %q", len(got), got[0].Text, got[len(got)-1].Text)
	}
}

func TestHistorySurvivesARestart(t *testing.T) {
	setup(t)
	h := newHistory(paths.Notifications())
	h.add(protocol.Notification{Kind: protocol.NotifyDone, Tab: "a", Name: "zsh", Emoji: "🐙", Text: "one"})
	h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "two"})
	h.close()
	again := newHistory(paths.Notifications())
	got := again.list()
	if len(got) != 2 || got[0].Text != "two" || got[1].Name != "zsh" || got[1].Emoji != "🐙" {
		t.Fatalf("loaded %+v", got)
	}
	again.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "three"})
	again.close()
	if got := newHistory(paths.Notifications()).list(); len(got) != 3 || got[0].Text != "three" {
		t.Fatalf("after another entry %+v", got)
	}
}

// A list that can't be read is moved aside, as tabs.json is, so no save
// replaces it.
func TestAnUnreadableListIsMovedAside(t *testing.T) {
	setup(t)
	for _, path := range []string{paths.Notifications(), paths.Closed()} {
		if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHistory(paths.Notifications())
	ts := newTabs(t)
	h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "x"})
	ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "a", Kind: "shell"}})
	h.close()
	ts.closedTabs.close()
	for _, path := range []string{paths.Notifications(), paths.Closed()} {
		if b, err := os.ReadFile(path + ".unreadable"); err != nil || string(b) != "{not json" {
			t.Errorf("%s set aside: %q, %v", path, b, err)
		}
	}
	if got := newHistory(paths.Notifications()).list(); len(got) != 1 || got[0].Text != "x" {
		t.Errorf("the new history is %+v", got)
	}
	if got := closedIDs(newTabs(t)); len(got) != 1 || got[0] != "a" {
		t.Errorf("the new closed tabs are %v", got)
	}
}

// One that can't be moved aside either is left alone: the new list works
// but isn't saved over it.
func TestAnUnreadableListThatCantBeMovedIsLeft(t *testing.T) {
	dir := setup(t)
	path := paths.Notifications()
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A folder that isn't empty can't be renamed over.
	if err := os.MkdirAll(path+".unreadable/x", 0o700); err != nil {
		t.Fatal(err)
	}
	h := newHistory(path)
	h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "x"})
	h.close()
	if len(h.list()) != 1 {
		t.Errorf("the list has %+v", h.list())
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{not json" {
		t.Errorf("%s in %s now has %q, %v", path, dir, b, err)
	}
}

func TestHistoryIgnoresAFileThatIsntOne(t *testing.T) {
	setup(t)
	if err := os.WriteFile(paths.Notifications(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHistory(paths.Notifications())
	if len(h.list()) != 0 {
		t.Fatal("entries from nowhere")
	}
	h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "x"})
	h.close()
	var saved []protocol.Notification
	b, _ := os.ReadFile(paths.Notifications())
	if err := json.Unmarshal(b, &saved); err != nil || len(saved) != 1 {
		t.Fatalf("saved %q: %v", b, err)
	}
}

// A window asks for the history and is sent each new entry as it comes.
func TestHistoryAskedForAndPushed(t *testing.T) {
	srv, _, _, id, _ := notifyServer(t, false)
	srv.look(id, "first", false)
	w := pipeClient(t, srv)
	w.hello()
	w.send(protocol.Message{Type: protocol.TypeNotifications, ID: "n1"})
	m := w.next("the history", func(m protocol.Message) bool { return m.Type == protocol.TypeNotifications })
	if m.ID != "n1" || len(m.Notifications) != 1 || m.Notifications[0].Text != "first" {
		t.Fatalf("reply %+v", m)
	}
	srv.look(id, "second", false)
	m = w.next("the new entry", func(m protocol.Message) bool { return m.Type == protocol.TypeNotified })
	if len(m.Notifications) != 1 || m.Notifications[0].Text != "second" {
		t.Fatalf("pushed %+v", m)
	}
}

// Recording never waits on the disk.
func TestHistoryWritesInTheBackground(t *testing.T) {
	setup(t)
	h := newHistory(filepath.Join(t.TempDir(), "no", "such", "dir", "n.json")) // can't be written
	start := time.Now()
	for range 1000 {
		h.add(protocol.Notification{Kind: protocol.NotifyLook, Text: "x"})
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("1000 entries took %v", d)
	}
	h.close()
}

// With no prompt known a done row says Claude finished.
func TestHistoryDoneWithoutAPrompt(t *testing.T) {
	srv, ts, _, id, _ := notifyServer(t, false)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := srv.history.list(); len(got) == 0 || got[0].Kind != protocol.NotifyDone || got[0].Text != "Claude has finished" {
		t.Fatalf("history %+v", got)
	}
}

// A Claude whose program has gone is a "stopped" row; one A ended, or a tab
// A closed, isn't.
func TestHistoryRecordsAStoppedProgram(t *testing.T) {
	srv, ts, _, id, other := notifyServer(t, false)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.PID = pid + 1_000_000
		r.Claude = &c
		return true
	})
	ts.checkClaudesOnce()
	got := srv.history.list()
	if len(got) != 1 || got[0].Kind != protocol.NotifyStopped || got[0].Text != "its program exited" || got[0].Tab != id {
		t.Fatalf("history %+v", got)
	}
	// A session A ended isn't a stop.
	opid := pidOf(ts, other)
	mustTake(t, ts, other, opid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: os.TempDir()})
	mustTake(t, ts, other, opid, claude.Event{Name: "SessionEnd", SessionID: "s2", Reason: "prompt_input_exit"})
	if n := len(srv.history.list()); n != 1 {
		t.Fatalf("%d entries after A ended a session: %+v (other is %s)", n, srv.history.list(), other)
	}
}

// quietKinds are the messages a toast or note would be: neither a forum
// post nor a session starting sends one, only the history entry.
func quietKinds(m protocol.Message) bool {
	return m.Type == protocol.TypeToast || m.Type == protocol.TypeNote
}

// A forum post is a history entry of kind forum, about the poster, with its
// kind and first line; it sends no toast, note or system notification.
func TestForumPostGoesInHistory(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "main", "worker")
	n := &notified{}
	srv.notify = n.notify
	if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], forumProject, "planner", "main", "AB-616")
	inProject(ts, ids["worker"], forumProject, "builder", "1B1", "Expired sign-in")
	w := pipeClient(t, srv)
	w.hello()
	if _, fail := opCall(t, srv, "forum-post", ids["worker"], map[string]any{"kind": "status", "text": "1B is done.\nSecond line.", "affects": []string{"main"}}); fail != "" {
		t.Fatal(fail)
	}
	m := w.next("the history entry", func(m protocol.Message) bool {
		return m.Type == protocol.TypeNotified && len(m.Notifications) == 1 && m.Notifications[0].Kind == protocol.NotifyForum
	})
	if got := m.Notifications[0]; got.Tab != ids["worker"] || got.Text != "status: 1B is done." {
		t.Fatalf("entry %+v", got)
	}
	w.none("a toast or note", 300*time.Millisecond, quietKinds)
	if got := n.take(); len(got) != 0 {
		t.Fatalf("a system notification %v", got)
	}
}

// Opening a Claude session is a history entry of kind started, named for the
// tab; it sends no toast, note or system notification.
func TestStartedGoesInHistory(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	builderRole(t, dir)
	n := &notified{}
	srv.notify = n.notify
	withSession(ts, ids["caller"], "sess-1")
	inProject(ts, ids["caller"], "ab-616", "", "main", "AB-616")
	w := pipeClient(t, srv)
	w.hello()
	id, fail := opCall(t, srv, "start-session", ids["caller"], map[string]any{"role": "builder", "key": "1B1", "title": "Expired sign-in"})
	if fail != "" {
		t.Fatal(fail)
	}
	m := w.next("the history entry", func(m protocol.Message) bool {
		return m.Type == protocol.TypeNotified && len(m.Notifications) == 1 && m.Notifications[0].Kind == protocol.NotifyStarted
	})
	if got := m.Notifications[0]; got.Tab != id || got.Name != "1B1 Expired sign-in" || got.Text != "1B1 Expired sign-in" {
		t.Fatalf("entry %+v", got)
	}
	w.none("a toast or note", 300*time.Millisecond, quietKinds)
	if got := n.take(); len(got) != 0 {
		t.Fatalf("a system notification %v", got)
	}
	// A shell tab is not a session.
	if _, err := ts.New("command", dir, "plain", []string{"sleep", "60"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	for _, e := range srv.history.list() {
		if e.Kind == protocol.NotifyStarted && e.Name != "1B1 Expired sign-in" {
			t.Fatalf("a started entry for %+v", e)
		}
	}
}

// An entry says which project it is about: a tab's, a forum's, or none for a
// tab at the top level.
func TestNotificationsCarryTheirProject(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	srv.recordNews(ids["a2"], newsNeedsYou, ts.Get(ids["a2"]).Record)
	if got := srv.history.list()[0]; got.Kind != protocol.NotifyNeedsYou || got.Project != "ab-616" {
		t.Fatalf("needs-you on a tab in ab-616: %+v", got)
	}
	srv.recordNews(ids["top"], newsNeedsYou, ts.Get(ids["top"]).Record)
	if got := srv.history.list()[0]; got.Tab != ids["top"] || got.Project != "" {
		t.Fatalf("needs-you on a top-level tab: %+v", got)
	}
	srv.record(protocol.NotifyLook, ids["b1"], "look", "")
	if got := srv.history.list()[0]; got.Project != "ab-700" {
		t.Fatalf("look on a tab in ab-700: %+v", got)
	}
	srv.record(protocol.NotifyInOut, "", "hello", "InOut")
	if got := srv.history.list()[0]; got.Project != "" {
		t.Fatalf("a toast about no tab: %+v", got)
	}
	if _, fail := opCall(t, srv, "forum-post", ids["main"], map[string]any{"kind": "note", "text": "hi"}); fail != "" {
		t.Fatal(fail)
	}
	if got := srv.history.list()[0]; got.Kind != protocol.NotifyForum || got.Project != "ab-616" {
		t.Fatalf("a forum post in ab-616: %+v", got)
	}
}
