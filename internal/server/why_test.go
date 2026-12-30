package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// recorded is the last entry of tab id in the permanent record's file.
func recorded(id string) store.TabEntry {
	e, _ := store.OpenTabLog(paths.TabRecord()).Get(id)
	return e
}

// Each way a tab closes says why in the tab history, the permanent record and
// the log.
func TestWhyATabClosed(t *testing.T) {
	logs := &logBuffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	srv, ts, _, id, other := notifyServer(t, true)
	dir := t.TempDir()
	fakeClaude(t, dir)
	check := func(id, want string) {
		t.Helper()
		eventually(t, 10*time.Second, "tab "+id+" in the history", func() bool { return slices.Contains(closedIDs(ts), id) })
		if got := ts.ClosedTabs()[0]; got.Record.ID != id || got.Reason != want {
			t.Errorf("tab history: %s closed for %q, want %q", got.Record.ID, got.Reason, want)
		}
		eventually(t, 5*time.Second, "the permanent record of "+id, func() bool { return recorded(id).Event == store.TabClosed })
		if got := recorded(id); got.Reason != want || got.Record.Kind == "" {
			t.Errorf("permanent record: %+v, want %q", got, want)
		}
		eventually(t, 5*time.Second, "the log of "+id, func() bool {
			return strings.Contains(logs.String(), "tab "+id+" (") && strings.Contains(logs.String(), ") closed: "+want+"\n")
		})
	}

	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeClose, Tab: id})
	check(id, "closed from the window")

	mustTake(t, ts, other, pidOf(ts, other), claude.Event{Name: "SessionStart", SessionID: "s0", Cwd: dir})
	opened, err := ts.Open(other, Opening{Kind: "shell", Cwd: dir, Name: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	ts.Rename(other, "opener")
	args, _ := json.Marshal(map[string]string{"id": opened.Record.ID})
	if _, err := srv.calls["close-tab"](other, args); err != nil {
		t.Fatal(err)
	}
	check(opened.Record.ID, "close_tab, by tab opener ("+other+")")

	check(mustNew(t, ts, "command", dir, "", "/bin/sh", "-c", "sleep 0.3; exit 3"), "its program exited with status 3")

	killed := mustNew(t, ts, "command", dir, "", "sleep", "60")
	syscall.Kill(pidOf(ts, killed), syscall.SIGKILL)
	check(killed, "its program exited with status 137 (killed)")

	planner := mustNew(t, ts, "claude", dir, "planner")
	pid := pidOf(ts, planner)
	mustTake(t, ts, planner, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
	mustTake(t, ts, planner, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "other"})
	syscall.Kill(pid, syscall.SIGTERM)
	check(planner, "Claude ended (other), its program exited with status 143 (terminated)")

	// A /clear ends one session and starts the next: that isn't why it closes.
	cleared := mustNew(t, ts, "claude", dir, "cleared")
	pid = pidOf(ts, cleared)
	mustTake(t, ts, cleared, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: dir})
	mustTake(t, ts, cleared, pid, claude.Event{Name: "SessionEnd", SessionID: "s2", Reason: "clear"})
	mustTake(t, ts, cleared, pid, claude.Event{Name: "SessionStart", SessionID: "s3", Cwd: dir})
	syscall.Kill(pid, syscall.SIGKILL)
	check(cleared, "Claude stopped without saying why, its program exited with status 137 (killed)")
}

// Archiving a project says so on its tabs.
func TestWhyAnArchivedProjectsTabsClosed(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts.update(ids["a"], func(r *store.TabRecord) bool { r.ProjectID = p.ID; return true })
	if err := srv.archiveProject(p.ID, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the tab in the history", func() bool { return len(ts.ClosedTabs()) == 1 })
	if got := ts.ClosedTabs()[0].Reason; got != "its project was archived" {
		t.Fatalf("closed for %q", got)
	}
}

// Closing a finished project says so on its tabs, the main agent's, which
// closes last, included, and also when the server stops before it could.
func TestWhyAFinishedProjectsTabsClosed(t *testing.T) {
	for _, stops := range []bool{false, true} {
		srv, ts, ids, _, _ := harnessServer(t, "m", "s")
		p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
		if _, fail := opCall(t, srv, "project-close", ids["m"], nil); fail != "" {
			t.Fatal(fail)
		}
		if stops {
			srv.closeMains()
		}
		eventually(t, 10*time.Second, "the project's tabs to close", func() bool { return len(projectTabs(ts, p)) == 0 })
		for _, id := range []string{ids["m"], ids["s"]} {
			i := slices.IndexFunc(ts.ClosedTabs(), func(c closedTab) bool { return c.Record.ID == id })
			if i < 0 {
				t.Fatalf("%s isn't in the tab history", id)
			}
			if got := ts.ClosedTabs()[i].Reason; got != "its project was finished, so it was closed" {
				t.Errorf("%s closed for %q", id, got)
			}
		}
	}
}

// A tab whose program ends as the server lets go of its tabs is in the
// history: the next server won't have it.
func TestATabEndingAsTheServerDetachesIsKept(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "")
	ts.mu.Lock()
	e := ts.tabs[id]
	ts.closed, ts.detaching = true, true
	ts.mu.Unlock()
	syscall.Kill(e.tab.Term.ProgramPID(), syscall.SIGKILL)
	eventually(t, 10*time.Second, "the tab in the history", func() bool { return slices.Equal(closedIDs(ts), []string{id}) })
}

// A tab reopened while the one it was under is still coming back stays under it.
func TestReopenUnderATabStillComingBack(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	ts.mu.Lock()
	ts.pending["p"] = store.TabRecord{ID: "p", Kind: "claude", ClaudeSession: "s1", Cwd: dir}
	ts.returning["p"] = true
	ts.mu.Unlock()
	ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "c", Kind: "shell", Cwd: dir, Parent: "p"}})
	if got, err := ts.Reopen("c", 0, ""); err != nil || got.Tab.Record.Parent != "p" {
		t.Fatalf("reopened %+v, %v", got, err)
	}
	// Nor does its conversation get a second tab meanwhile.
	ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "d", Kind: "claude", ClaudeSession: "s1", Cwd: dir}})
	if _, err := ts.Reopen("d", 0, ""); err == nil || !slices.Contains(closedIDs(ts), "d") {
		t.Fatalf("a second tab in a conversation coming back: %v", err)
	}
}

// A closed tab that is open again, or was reopened, isn't on the list after a
// server that died before saving it.
func TestStartForgetsClosedTabsThatAreOpen(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	for _, id := range []string{"open", "moved", "gone"} {
		ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: id, Kind: "shell", Cwd: dir}})
	}
	ts.record.Reopened(store.TabRecord{ID: "moved"}, "elsewhere")
	prepareStart(ts, []store.TabRecord{{ID: "open", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh"}}})
	if got := closedIDs(ts); !slices.Equal(got, []string{"gone"}) {
		t.Fatalf("listed %v", got)
	}
}

// Quitting puts no tab in the history, but the permanent record has each.
func TestQuittingIsInThePermanentRecord(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "kept")
	ts.CloseAll()
	if e := recorded(id); e.Event != store.TabClosed || e.Reason != "InOut was quit" || e.Record.Name != "kept" {
		t.Fatalf("recorded %+v", e)
	}
	next := newTabs(t)
	Start(next, saved(t))
	got, err := next.Reopen(id, 0, "")
	if err != nil || got.Tab.Record.Name != "kept" {
		t.Fatalf("reopened %+v, %v", got, err)
	}
}

// The permanent record follows a tab as it opens and changes, floats left out.
func TestPermanentRecordFollowsATab(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "one")
	float, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "its opening", func() bool { return recorded(id).Event == store.TabOpened })
	ts.Rename(id, "two")
	eventually(t, 5*time.Second, "its new name", func() bool {
		e := recorded(id)
		return e.Event == store.TabChanged && e.Record.Name == "two"
	})
	if e := recorded(float.Record.ID); e.Event != "" {
		t.Fatalf("a float is recorded: %+v", e)
	}
	if info, err := os.Stat(paths.TabRecord()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", info.Mode(), err)
	}
}

// A tab reopened by its old id from the permanent record follows Reopen's
// rules, and asked for again goes to the tab it is now.
func TestReopenFromThePermanentRecord(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-1")
	ts.onProjects(func(id string) bool { return id == "live" })
	ts.record.Closed(
		store.TabEntry{Record: store.TabRecord{ID: "c1", Name: "talk", Renamed: true, Kind: "claude", ClaudeSession: "sess-1", Cwd: dir, ProjectID: "live", Role: "builder", Key: "1B1"}, Reason: "x"},
		store.TabEntry{Record: store.TabRecord{ID: "c2", Name: "same talk", Renamed: true, Kind: "claude", ClaudeSession: "sess-1", Cwd: dir}},
		store.TabEntry{Record: store.TabRecord{ID: "c3", Kind: "shell", Cwd: dir, ProjectID: "archived", Key: "2A1", Parent: "c1"}},
		store.TabEntry{Record: store.TabRecord{ID: "f1", Kind: "forum", Cwd: dir}},
	)
	got, err := ts.Reopen("c1", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Tab.Record; r.Name != "talk" || r.ClaudeSession != "sess-1" || r.ProjectID != "live" || r.Role != "builder" || r.Key != "1B1" {
		t.Fatalf("reopened %+v", r)
	}
	for _, id := range []string{"c1", "c2"} {
		again, err := ts.Reopen(id, 0, "")
		if err != nil || !again.Existing || again.Tab.Record.ID != got.Tab.Record.ID {
			t.Fatalf("%s again: %+v, %v", id, again, err)
		}
	}
	top, err := ts.Reopen("c3", 0, "")
	if err != nil || top.Tab.Record.ProjectID != "" || top.Tab.Record.Key != "" || top.Tab.Record.Parent != "" {
		t.Fatalf("out of an archived project: %+v, %v", top, err)
	}
	if _, err := ts.Reopen("f1", 0, ""); err == nil || !strings.Contains(err.Error(), "forum") {
		t.Fatalf("a forum: %v", err)
	}
	if _, err := ts.Reopen("nobody", 0, ""); err == nil {
		t.Fatal("reopened a tab that never was")
	}
	if left := ts.everClosed(); len(left) != 0 {
		t.Fatalf("still listed: %+v", left)
	}
}

// Two reopens of one tab at once open it once.
func TestReopenTwiceAtOnce(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	gone := store.TabRecord{ID: "s1", Kind: "shell", Cwd: dir}
	both := store.TabRecord{ID: "s2", Kind: "shell", Cwd: dir}
	ts.record.Closed(store.TabEntry{Record: gone}, store.TabEntry{Record: both})
	ts.closedTabs.push(closedTab{Record: both})
	for i, id := range []string{"s1", "s2"} {
		errs := make(chan error)
		for range 4 {
			go func() { _, err := ts.Reopen(id, 0, ""); errs <- err }()
		}
		for range 4 {
			if err := <-errs; err != nil && !errors.Is(err, errReopening) {
				t.Error(err)
			}
		}
		if n := len(ts.List()); n != i+1 {
			t.Fatalf("%s: %d tabs opened", id, n-i)
		}
	}
}

// endedTabs is n saved tabs whose programs ran in real holders and were killed
// with no server, in projects, with roles, keys and parents.
func endedTabs(t *testing.T, dir string, n int) []store.TabRecord {
	t.Helper()
	first := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 100, ReopenTabs: true})
	t.Cleanup(first.CloseAll)
	var ids, sessions []string
	for i := range n {
		kind := "shell"
		if i%6 == 1 {
			kind = "claude"
		}
		id := mustNew(t, first, kind, dir, fmt.Sprintf("tab %02d", i))
		first.update(id, func(r *store.TabRecord) bool {
			if kind == "claude" {
				sessions = append(sessions, r.ClaudeSession)
			}
			switch i % 6 {
			case 5: // a tab at the top level, right after a project's
			case 0:
				r.Key, r.ProjectID = "main", fmt.Sprintf("p%d", i/6)
			default:
				r.Key, r.ProjectID, r.Parent = fmt.Sprintf("%dA%d", i/6, i%6), fmt.Sprintf("p%d", i/6), ids[i-i%6]
				if kind == "claude" {
					r.Role = "builder"
				}
			}
			return true
		})
		ids = append(ids, id)
	}
	pids := map[string]int{}
	for _, id := range ids {
		pids[id] = pidOf(first, id)
	}
	first.DetachAll()
	for id, pid := range pids {
		syscall.Kill(-pid, syscall.SIGKILL)
		eventually(t, 20*time.Second, "the holder of "+id+" to go", func() bool {
			_, err := os.Stat(paths.HolderExit(id))
			return err == nil && !answers(paths.HolderSocket(id))
		})
	}
	for _, s := range sessions {
		p := filepath.Join(dir, "claude-home", ".claude", "projects", "x", s+".jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return saved(t)
}

// What happened on 21 December: every tab's program ended with no server. The
// next one has them all in its history, in bar order, and each comes back as
// it was, whichever order they're reopened in.
func TestMoreThanFiftyEndedTabsAllComeBack(t *testing.T) {
	for _, order := range []string{"top first", "bottom first"} {
		t.Run(order, func(t *testing.T) {
			dir := setup(t)
			fakeClaude(t, dir)
			was := endedTabs(t, dir, 54)
			ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 100, ReopenTabs: true})
			t.Cleanup(ts.CloseAll)
			ts.claudeHome = filepath.Join(dir, "claude-home")
			said := restoreToasts(ts)
			Start(ts, was)
			var wantIDs []string
			for _, r := range was {
				wantIDs = append(wantIDs, r.ID)
			}
			if got := closedIDs(ts); !slices.Equal(got, wantIDs) {
				t.Fatalf("tab history %v, want %v", got, wantIDs)
			}
			for _, c := range ts.ClosedTabs() {
				if c.Reason != "found ended when InOut started: its program exited with status 137 (killed)" {
					t.Fatalf("%s: %q", c.Record.Name, c.Reason)
				}
			}
			if got := said(); !slices.Contains(got, "54 tabs had ended. \"Closed tabs\" in the palette has them") {
				t.Fatalf("said %q", got)
			}
			ask := slices.Clone(wantIDs)
			if order == "bottom first" {
				slices.Reverse(ask)
			}
			// From a tab under another, in a project of its own.
			boss := mustNew(t, ts, "shell", dir, "boss")
			focused := mustNew(t, ts, "shell", dir, "focused")
			ts.update(boss, func(r *store.TabRecord) bool { r.ProjectID = "p0"; return true })
			ts.update(focused, func(r *store.TabRecord) bool { r.ProjectID, r.Parent = "p0", boss; return true })
			now := map[string]string{"": ""}
			for _, id := range ask {
				got, err := ts.Reopen(id, 0, focused)
				if err != nil || got.Existing {
					t.Fatalf("reopening %s: %+v, %v", id, got, err)
				}
				now[id] = got.Tab.Record.ID
			}
			for _, w := range was {
				r := ts.Get(now[w.ID]).Record
				if r.Name != w.Name || r.ProjectID != w.ProjectID || r.Role != w.Role || r.Key != w.Key || r.Parent != now[w.Parent] {
					t.Errorf("%s came back as %q in %q, role %q, key %q, under %q; was %q, %q, %q, under %q", w.Name,
						r.Name, r.ProjectID, r.Role, r.Key, r.Parent, w.ProjectID, w.Role, w.Key, now[w.Parent])
				}
				if w.Kind == "claude" && r.ClaudeSession != w.ClaudeSession {
					t.Errorf("%s is in conversation %q, was %q", w.Name, r.ClaudeSession, w.ClaudeSession)
				}
			}
			if order == "top first" {
				var names, want []string
				for _, id := range barIDs(ts) {
					if id == boss || id == focused {
						continue
					}
					names = append(names, ts.Get(id).Record.Name)
				}
				for _, w := range was {
					want = append(want, w.Name)
				}
				if !slices.Equal(names, want) {
					t.Errorf("the bar is %v", names)
				}
			}
			if left := ts.everClosed(); len(left) != 0 {
				t.Errorf("%d still listed", len(left))
			}
		})
	}
}

// closed.json and tabs.json as builds before the permanent record wrote them
// load: the closed tabs keep no reason, and both are in the record from then.
func TestFilesFromBeforeThePermanentRecordLoad(t *testing.T) {
	dir := setup(t)
	closed := `[{"record":{"id":"old1","name":"deploy","renamed":true,"kind":"shell","cwd":"` + dir + `","project":"","argv":["/bin/sh","-l"],` +
		`"claudeSession":"","order":0,"modes":{"kitty":null,"altScreen":false,"mouse":null}},"colour":"#aabbcc","after":"x","at":1797888909000}]`
	tabs := `[{"id":"open1","name":"logs","renamed":true,"kind":"shell","cwd":"` + dir + `","project":"","argv":["/bin/sh","-l"],` +
		`"claudeSession":"","order":0,"modes":{"kitty":null,"altScreen":false,"mouse":null},"parent":"old1"}]`
	for p, s := range map[string]string{paths.Closed(): closed, paths.Tabs(): tabs} {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runServerWith(t, dir, settings.Settings{Shell: "/bin/sh", Scrollback: 100, ReopenTabs: true})
	eventually(t, 10*time.Second, "both in the permanent record", func() bool {
		return recorded("open1").Event == store.TabOpened && recorded("old1").Event == store.TabClosed
	})
	if e := recorded("old1"); e.At != 1797888909000 || e.Record.Name != "deploy" || e.Colour != "#aabbcc" || e.Reason != "" {
		t.Fatalf("the closed tab is %+v", e)
	}
	copies, _ := filepath.Glob(filepath.Join(paths.TabCopies(), "tabs-*.json"))
	if len(copies) != 1 {
		t.Fatalf("copies %v", copies)
	}
	if b, _ := os.ReadFile(copies[0]); string(b) != tabs {
		t.Fatalf("the copy isn't tabs.json as it was: %s", b)
	}
}

// A copy that can't be made doesn't stop the start.
func TestAFailedCopyDoesNotStopTheStart(t *testing.T) {
	setup(t)
	if err := store.Save(paths.Tabs(), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.TabCopies(), nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	logs := &logBuffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	if _, _, err := loadState(time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "couldn't keep a dated copy") {
		t.Fatalf("log %q", logs.String())
	}
}

// With tabs.json unreadable, the permanent record still has every tab that
// was open.
func TestUnreadableTabsFileLosesNothing(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	first.record.Saw([]store.TabRecord{{ID: "a", Name: "one", Renamed: true, Kind: "shell", Cwd: dir}})
	if err := os.WriteFile(paths.Tabs(), []byte("[{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	next := newTabs(t)
	Start(next, records)
	all := next.everClosed()
	if len(all) != 1 || all[0].ID != "a" || all[0].Reason != whyUnseen {
		t.Fatalf("listed %+v", all)
	}
	// Not while its program still runs, though.
	fakeHolder(t, "a")
	if _, err := next.Reopen("a", 0, ""); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("with its program running: %v", err)
	}
	os.Remove(paths.HolderSocket("a"))
	if got, err := next.Reopen("a", 0, ""); err != nil || got.Tab.Record.Name != "one" {
		t.Fatalf("reopened %+v, %v", got, err)
	}
}

// /exit in a project's main agent closes its tab as A asked, with no news of
// it, but the conversation is kept: the project's harness reopens in it, not
// as a plain shell. A Claude typed into a shell is forgotten as before, main
// agent or not, and so is any other session's.
func TestMainAgentsConversationIsKeptAfterExit(t *testing.T) {
	_, ts, n, _, _ := notifyServer(t, true)
	dir := t.TempDir()
	fakeClaude(t, dir)
	ts.claudeHome = dir
	for _, c := range []struct {
		name, kind, key, resume string
	}{
		{"main agent", "claude", "main", "s1"},
		{"workstream", "claude", "1B", ""},
		{"main's shell", "shell", "main", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var id string
			var pid int
			if c.kind == "claude" {
				id = mustNew(t, ts, "claude", dir, c.name)
				pid = pidOf(ts, id)
			} else {
				id = mustNew(t, ts, "command", dir, c.name, "/bin/sh", "-c", "sleep 60 & wait")
				eventually(t, 10*time.Second, "the shell's child", func() bool {
					pid = childOf(pidOf(ts, id))
					return pid != 0
				})
			}
			ts.update(id, func(r *store.TabRecord) bool { r.Key, r.ProjectID = c.key, "p-"+c.kind; return true })
			mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
			mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "prompt_input_exit"})
			syscall.Kill(-pidOf(ts, id), syscall.SIGKILL)
			eventually(t, 10*time.Second, "the tab in the history", func() bool { return slices.Contains(closedIDs(ts), id) })
			got := ts.ClosedTabs()[0]
			if got.Record.Resume != c.resume {
				t.Errorf("kept conversation %q, want %q", got.Record.Resume, c.resume)
			}
			if c.kind == "claude" && !strings.HasPrefix(got.Reason, "Claude ended (/exit)") {
				t.Errorf("closed for %q", got.Reason)
			}
			time.Sleep(200 * time.Millisecond)
			if told := n.take(); len(told) != 0 {
				t.Errorf("notified %q", told)
			}
			if c.resume == "" {
				return
			}
			transcripts(t, ts, "s1")
			back, err := ts.Reopen(id, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if r := back.Tab.Record; r.Kind != "claude" || r.ClaudeSession != "s1" || r.Key != "main" {
				t.Errorf("reopened %+v", r)
			}
		})
	}
}

// childOf is a child process of pid, or 0.
func childOf(pid int) int {
	out, _ := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
	first, _, _ := strings.Cut(string(out), "\n")
	child, _ := strconv.Atoi(first)
	return child
}
