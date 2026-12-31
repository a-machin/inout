package server

import (
	"encoding/json"
	"fmt"
	"github.com/AaronMachin/inout/internal/barorder"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// opCall makes call op from tab caller with args, returning the answer
// (decoded as a string) or the error text.
func opCall(t *testing.T, srv *Server, op, caller string, args any) (string, string) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, PID: pidIn(srv, caller), Args: raw})
	if reply.Error != "" {
		return "", reply.Error
	}
	var got string
	if err := json.Unmarshal(reply.Data, &got); err != nil {
		t.Fatalf("the answer to %s %s: %v", op, reply.Data, err)
	}
	return got, ""
}

// callServer is a server with a projects store reading its events, with a
// tab running sleep for each name given, by name.
func callServer(t *testing.T, names ...string) (*Server, *Tabs, map[string]string, string) {
	t.Helper()
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	// Before the events are read: a tabs message lists the projects.
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = ws
	go srv.readEvents()
	ids := map[string]string{}
	for _, name := range names {
		tab, err := ts.New("command", dir, name, []string{"sleep", "60"})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = tab.Record.ID
	}
	return srv, ts, ids, dir
}

// withSession gives tab id a Claude session with that id, as SessionStart would.
func withSession(ts *Tabs, id, session string) {
	ts.update(id, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: session}
		return true
	})
}

// exactClaude puts a claude first on PATH that writes its arguments, each
// ended by a NUL, to <dir>/args-<tab id>, then sleeps.
func exactClaude(t *testing.T, dir string) {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	f := dir + "/args-$INOUT_TAB_ID"
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\0' \"$a\"; done > \"" + f + ".tmp\"\nmv \"" + f + ".tmp\" \"" + f + "\"\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

// A Claude tab gets its prompt intact as its last argument, after --, with
// quotes, newlines, emoji, a leading dash and 10 KB of it.
func TestNewTabClaudePromptIntact(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	exactClaude(t, dir)
	caller := ids["caller"]
	prompts := []string{
		`say "hi" and 'bye' $HOME \n`,
		"line one\nline two\n\ttabbed",
		"-v --help starts with a dash",
		"emoji 🎉👨‍👩‍👧 and ❤️",
		strings.Repeat("ten KB of prompt ", 600),
	}
	for _, prompt := range prompts {
		id, fail := opCall(t, srv, "new-tab", caller, map[string]any{"kind": "claude", "prompt": prompt})
		if fail != "" {
			t.Fatalf("new-tab failed: %s", fail)
		}
		tab := ts.Get(id)
		if tab == nil {
			t.Fatalf("no tab %s", id)
		}
		rec := tab.Record
		var got []string
		eventually(t, 10*time.Second, "the fake claude's arguments", func() bool {
			b, err := os.ReadFile(filepath.Join(dir, "args-"+id))
			if err != nil {
				return false
			}
			got = strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
			return true
		})
		want := []string{"--session-id", rec.ClaudeSession, "--", prompt}
		if !slices.Equal(got, want) {
			t.Fatalf("claude got %q, want %q", got, want)
		}
		if rec.Kind != "claude" || rec.ClaudeSession == "" || rec.Claude != nil {
			t.Fatalf("record %+v: want a claude tab with a session id and no session yet", rec)
		}
	}
}

// A new tab never moves any window's focus, and says who opened it.
func TestNewTabKeepsFocusAndSaysWhoOpenedIt(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller", "plain")
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	c := pipeClient(t, srv)
	c.hello()
	c.show(caller, 80, 24, caller)
	c.next("the caller's screen", isType(protocol.TypeScreen))

	id, fail := opCall(t, srv, "new-tab", caller, map[string]any{"kind": "shell", "name": "logs"})
	if fail != "" {
		t.Fatalf("new-tab failed: %s", fail)
	}
	rec := ts.Get(id).Record
	if rec.OpenedBy == nil || *rec.OpenedBy != (store.Opener{Tab: caller, Session: "sess-1"}) {
		t.Fatalf("opened by %+v", rec.OpenedBy)
	}
	// Real folders: once the caller's program is asked, its folder is saved as
	// the system has it, and /tmp is a link on a Mac.
	if rec.Name != "logs" || rec.Kind != "shell" || sameplace.Real(rec.Cwd) != sameplace.Real(ts.Get(caller).Record.Cwd) {
		t.Fatalf("record %+v: want a shell named logs in the caller's folder", rec)
	}
	c.next("the tabs with the new one", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.ID == id })
	})
	deadline := time.After(400 * time.Millisecond)
	for wait := true; wait; {
		select {
		case m := <-c.msgs:
			if m.Focused != "" {
				t.Fatalf("the window's focus moved: %+v", m)
			}
		case <-deadline:
			wait = false
		}
	}
	if got := c.srvFocus(srv); got != caller {
		t.Fatalf("the window is on %q, want %q", got, caller)
	}

	// A caller with no Claude session: the session is left empty.
	id, fail = opCall(t, srv, "new-tab", ids["plain"], map[string]any{"kind": "shell"})
	if fail != "" {
		t.Fatalf("new-tab failed: %s", fail)
	}
	if rec := ts.Get(id).Record; rec.OpenedBy == nil || *rec.OpenedBy != (store.Opener{Tab: ids["plain"]}) {
		t.Fatalf("opened by %+v", rec.OpenedBy)
	}
}

// srvFocus is the server's idea of which tab the test client's window is on.
func (c *testClient) srvFocus(srv *Server) string {
	for _, w := range srv.clientsNow() {
		return w.focusedNow()
	}
	return ""
}

// New tabs go after the caller and its children; --under makes them its
// children, and without it they're the caller's siblings.
func TestNewTabPlacing(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "a", "b", "c")
	a, b, c := ids["a"], ids["b"], ids["c"]
	open := func(caller string, args map[string]any) string {
		t.Helper()
		if args["kind"] == nil {
			args["kind"] = "command"
			args["argv"] = []string{"sleep", "60"}
		}
		id, fail := opCall(t, srv, "new-tab", caller, args)
		if fail != "" {
			t.Fatalf("new-tab failed: %s", fail)
		}
		return id
	}
	parent := func(id string) string { return ts.Get(id).Record.Parent }
	x := open(a, map[string]any{"under": true})
	y := open(a, map[string]any{"under": true, "group": "deploy"})
	if got, want := orderOf(ts), []string{a, x, y, b, c}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if parent(x) != a || parent(y) != a || ts.Get(y).Record.Group != "deploy" {
		t.Fatalf("x's parent %q, y's %q, y's group %q", parent(x), parent(y), ts.Get(y).Record.Group)
	}
	z := open(a, map[string]any{"group": "deploy"})
	if got, want := orderOf(ts), []string{a, x, y, z, b, c}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if parent(z) != "" || ts.Get(z).Record.Group != "deploy" {
		t.Fatalf("z's parent %q, group %q", parent(z), ts.Get(z).Record.Group)
	}
	// From a child, without --under: right after it, as its sibling.
	w := open(x, map[string]any{})
	if got, want := orderOf(ts), []string{a, x, w, y, z, b, c}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if parent(w) != a {
		t.Fatalf("w's parent %q, want %q", parent(w), a)
	}
	// From a float: the float's tab is the caller for placing.
	f, err := ownedShell(ts, b, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	v := open(f.Record.ID, map[string]any{"under": true})
	if got, want := orderOf(ts), []string{a, x, w, y, z, b, v, c}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if parent(v) != b || ts.Get(v).Record.OpenedBy.Tab != f.Record.ID {
		t.Fatalf("v's parent %q, opened by %+v", parent(v), ts.Get(v).Record.OpenedBy)
	}
}

func TestNewTabRefuses(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a")
	for _, tc := range []struct {
		caller string
		args   map[string]any
		want   string
	}{
		{"", map[string]any{"kind": "shell"}, "a new tab has to come from an InOut tab"},
		{"nope", map[string]any{"kind": "shell"}, "no tab has the id nope"},
		{ids["a"], map[string]any{"kind": "boat"}, `unknown kind of tab "boat": it's claude, shell, command or agent`},
		{ids["a"], map[string]any{"kind": "command"}, "a command tab needs a program to run"},
	} {
		if _, fail := opCall(t, srv, "new-tab", tc.caller, tc.args); fail != tc.want {
			t.Errorf("new-tab %v from %q failed with %q, want %q", tc.args, tc.caller, fail, tc.want)
		}
	}
}

// goto moves the window that last sent input, and only that one.
func TestGotoMovesOnlyTheLastUsedWindow(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a", "b", "c")
	a, b, c := ids["a"], ids["b"], ids["c"]
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	for _, w := range []*testClient{one, two} {
		w.hello()
		w.show(a, 80, 24, a)
		w.next("a's screen", isType(protocol.TypeScreen))
	}
	// A key, then a history request: its answer comes once the key is handled.
	key := func(w *testClient) {
		t.Helper()
		k := protocol.Key{Text: "x", Code: 'x'}
		w.send(protocol.Message{Type: protocol.TypeKey, Tab: a, Key: &k})
		w.send(protocol.Message{Type: protocol.TypeHistory, ID: "after-key", Tab: a, Count: 1})
		w.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "after-key" })
	}
	key(one)
	key(two)
	gotoAndCheck := func(target string, moved, stayed *testClient) {
		t.Helper()
		if got, fail := opCall(t, srv, "goto", a, map[string]string{"id": target}); got != "ok" {
			t.Fatalf("goto answered %q, %q", got, fail)
		}
		moved.next("the window going to "+target, func(m protocol.Message) bool {
			return m.Type == protocol.TypeScreen && m.Tab == target && m.Focused == target
		})
		deadline := time.After(400 * time.Millisecond)
		for {
			select {
			case m := <-stayed.msgs:
				if m.Focused != "" {
					t.Fatalf("the other window moved: %+v", m)
				}
				continue
			case <-deadline:
			}
			break
		}
	}
	gotoAndCheck(b, two, one)
	key(one)
	gotoAndCheck(c, one, two)
}

// A show sent as input (a click that went to a tab) makes its window the
// last used, as a key does; a plain show (a resize) doesn't.
func TestClickedShowMakesTheWindowLastUsed(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a", "b", "c")
	a, b, c := ids["a"], ids["b"], ids["c"]
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	for _, w := range []*testClient{one, two} {
		w.hello()
		w.show(a, 80, 24, a)
		w.next("a's screen", isType(protocol.TypeScreen))
	}
	k := protocol.Key{Text: "x", Code: 'x'}
	two.send(protocol.Message{Type: protocol.TypeKey, Tab: a, Key: &k})
	two.send(protocol.Message{Type: protocol.TypeHistory, ID: "after-key", Tab: a, Count: 1})
	two.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "after-key" })

	// one resizes: still two's turn.
	one.show(a, 100, 30, a)
	one.send(protocol.Message{Type: protocol.TypeHistory, ID: "after-show", Tab: a, Count: 1})
	one.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "after-show" })
	if got, fail := opCall(t, srv, "goto", a, map[string]string{"id": b}); got != "ok" {
		t.Fatalf("goto answered %q, %q", got, fail)
	}
	two.next("two going to b", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == b && m.Focused == b })

	// one clicks tab c: now one is the window goto moves.
	one.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: c, Cols: 100, Rows: 30}}, Focused: c, Input: true})
	one.send(protocol.Message{Type: protocol.TypeHistory, ID: "after-click", Tab: c, Count: 1})
	one.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "after-click" })
	if got, fail := opCall(t, srv, "goto", a, map[string]string{"id": a}); got != "ok" {
		t.Fatalf("goto answered %q, %q", got, fail)
	}
	one.next("one going to a", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == a && m.Focused == a })
}

// Going to a tab with a key (Ctrl+2 sends a show marked as input) or
// moving a tab makes the window the one goto moves.
func TestKeyGoToAndMoveMakeTheWindowLastUsed(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a", "b", "c")
	a, b := ids["a"], ids["b"]
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	for _, w := range []*testClient{one, two} {
		w.hello()
		w.show(a, 80, 24, a)
		w.next("a's screen", isType(protocol.TypeScreen))
	}
	settle := func(w *testClient, id string) {
		t.Helper()
		w.send(protocol.Message{Type: protocol.TypeHistory, ID: id, Tab: a, Count: 1})
		w.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == id })
	}
	gotoMoves := func(target string, w *testClient) {
		t.Helper()
		if got, fail := opCall(t, srv, "goto", a, map[string]string{"id": target}); got != "ok" {
			t.Fatalf("goto answered %q, %q", got, fail)
		}
		w.next("the window going to "+target, func(m protocol.Message) bool {
			return m.Type == protocol.TypeScreen && m.Tab == target && m.Focused == target
		})
	}
	// two hello'd last; one presses Ctrl+2.
	one.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: b, Cols: 80, Rows: 24}}, Focused: b, Input: true})
	settle(one, "after-ctrl-2")
	gotoMoves(a, one)
	// two moves a tab.
	two.send(protocol.Message{Type: protocol.TypeMove, Tab: b, To: 2})
	settle(two, "after-move")
	gotoMoves(b, two)
}

func TestGotoRefuses(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a")
	if _, fail := opCall(t, srv, "goto", ids["a"], map[string]string{"id": "nope"}); fail != "no tab has the id nope" {
		t.Errorf("goto nope failed with %q", fail)
	}
	if _, fail := opCall(t, srv, "goto", ids["a"], map[string]string{"id": ids["a"]}); fail != "no InOut window is open" {
		t.Errorf("goto with no window failed with %q", fail)
	}
}

var noteName = regexp.MustCompile(`^[0-9]{8}-[a-z0-9]{4}\.md$`)

// git runs git in dir.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// A repo with notes in it from before keeps getting them there, for a tab in a
// worktree too.
func TestNotesPathInARepoWithOldNotes(t *testing.T) {
	dir, err := filepath.EvalSymlinks(setup(t))
	must(t, err)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	main, worktree := filepath.Join(dir, "main"), filepath.Join(dir, "wt")
	old := filepath.Join(main, ".nvim", "fterm", "notes")
	must(t, os.MkdirAll(old, 0o700))
	must(t, os.WriteFile(filepath.Join(old, "20261203-ab12.md"), []byte("# Till\nmine\n"), 0o600))
	git(t, main, "init", "-q")
	git(t, main, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, main, "worktree", "add", "-q", worktree)
	for _, cwd := range []string{main, worktree} {
		tab, err := ts.New("command", cwd, "Deploy notes", []string{"sleep", "60"})
		must(t, err)
		if path, fail := opCall(t, srv, "notes-path", tab.Record.ID, nil); fail != "" || filepath.Dir(path) != old {
			t.Errorf("a tab in %s got %q %s, want one in %s", cwd, path, fail, old)
		}
	}
	// A worktree cut off from its main checkout, as on a disk that's away,
	// doesn't start notes of its own.
	if worktreeCutOff(worktree) || worktreeCutOff(main) || worktreeCutOff(dir) {
		t.Error("cut off with everything there")
	}
	must(t, os.Rename(main, main+"-away"))
	must(t, os.MkdirAll(filepath.Join(worktree, "sub"), 0o700))
	if !worktreeCutOff(worktree) || !worktreeCutOff(filepath.Join(worktree, "sub")) {
		t.Error("not cut off with its main checkout away")
	}
	must(t, os.Rename(main+"-away", main))
	if b, _ := os.ReadFile(filepath.Join(old, "20261203-ab12.md")); string(b) != "# Till\nmine\n" {
		t.Errorf("the old note holds %q", b)
	}
}

// notes-path makes the tab's notes file in its main checkout's folder (for a
// tab in a worktree) with its heading, once, and gives the same path after.
func TestNotesPath(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	main, _ := filepath.EvalSymlinks(dir)
	main = filepath.Join(main, "main")
	worktree := filepath.Join(filepath.Dir(main), "wt")
	if err := os.MkdirAll(main, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, main, "init", "-q")
	git(t, main, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, main, "worktree", "add", "-q", worktree)
	tab, err := ts.New("command", worktree, "Deploy notes", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID

	path, fail := opCall(t, srv, "notes-path", id, nil)
	if fail != "" {
		t.Fatalf("notes-path failed: %s", fail)
	}
	if filepath.Dir(path) != paths.Notes(main) || strings.HasPrefix(path, main) || !noteName.MatchString(filepath.Base(path)) {
		t.Fatalf("notes at %s, want <id>.md in %s", path, paths.Notes(main))
	}
	for _, repo := range []string{main, worktree} {
		if _, err := os.Lstat(filepath.Join(repo, ".nvim")); err == nil {
			t.Fatalf("a folder was made in %s", repo)
		}
	}
	if !strings.HasPrefix(filepath.Base(path), time.Now().Format("20060102")+"-") {
		t.Fatalf("note id %s doesn't start with today", filepath.Base(path))
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "# Deploy notes\n" {
		t.Fatalf("the file holds %q, %v", b, err)
	}
	if got := ts.Get(id).Record.NoteID + ".md"; got != filepath.Base(path) {
		t.Fatalf("the tab's note id is %q, the file %s", got, filepath.Base(path))
	}
	if err := os.WriteFile(path, []byte("# Deploy notes\nmine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, fail := opCall(t, srv, "notes-path", id, nil)
	if fail != "" || again != path {
		t.Fatalf("the second time gave %q, %q, want %s", again, fail, path)
	}
	if b, _ := os.ReadFile(path); string(b) != "# Deploy notes\nmine\n" {
		t.Fatalf("the second call changed the file to %q", b)
	}

	// A float's notes are its tab's.
	f, err := ownedShell(ts, id, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, fail := opCall(t, srv, "notes-path", f.Record.ID, nil); got != path {
		t.Fatalf("from the float: %q, %q, want %s", got, fail, path)
	}

	if _, fail := opCall(t, srv, "notes-path", "", nil); fail != "notes have to be asked for from an InOut tab" {
		t.Errorf("notes-path from nowhere failed with %q", fail)
	}
}

// A note id is never one whose file is already there.
func TestNoteIDSkipsTaken(t *testing.T) {
	dir := t.TempDir()
	day := time.Now().Format("20060102")
	if err := os.WriteFile(filepath.Join(dir, day+"-aaaa.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := noteSuffix
	suffixes := []string{"aaaa", "bbbb"}
	noteSuffix = func() string { s := suffixes[0]; suffixes = suffixes[1:]; return s }
	t.Cleanup(func() { noteSuffix = old })
	if got := newNoteID(dir); got != day+"-bbbb" {
		t.Fatalf("got %s, want %s-bbbb", got, day)
	}
}

// opAnswer makes call op from tab caller with args and decodes its answer
// into out, failing the test when the op fails.
func opAnswer(t *testing.T, srv *Server, op, caller string, args, out any) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, PID: pidIn(srv, caller), Args: raw})
	if reply.Error != "" {
		t.Fatalf("%s failed: %s", op, reply.Error)
	}
	if err := json.Unmarshal(reply.Data, out); err != nil {
		t.Fatalf("the answer to %s %s: %v", op, reply.Data, err)
	}
}

// pidIn is the program of tab id, 0 with none.
func pidIn(srv *Server, id string) int {
	if tab := srv.tabs.Get(id); tab != nil && tab.Term != nil {
		return tab.Term.ProgramPID()
	}
	return 0
}

// repoKnown waits until the tabs' repos are worked out (outside git,
// a tab's repo is its folder).
func repoKnown(t *testing.T, ts *Tabs, ids ...string) {
	t.Helper()
	for _, id := range ids {
		eventually(t, 10*time.Second, "tab "+id+"'s repo", func() bool {
			tab := ts.Get(id)
			return tab != nil && tab.Record.Repo != ""
		})
	}
}

// read-tab gives the last lines of a tab's scrollback and screen as plain
// text: a wrapped line joined, blank lines at the end dropped, 50 unless
// asked, never more than 500. Only tabs in the caller's repo.
func TestReadTab(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	caller := ids["caller"]
	script := `i=1; while [ $i -le 600 ]; do echo "line $i"; i=$((i+1)); done; printf 'x%.0s' $(seq 1 200); echo; exec sleep 60`
	printer, err := ts.New("command", dir, "printer", []string{"/bin/sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	id := printer.Record.ID
	repoKnown(t, ts, caller, id)
	long := strings.Repeat("x", 200)
	var got string
	eventually(t, 10*time.Second, "the printer's last line", func() bool {
		var fail string
		got, fail = opCall(t, srv, "read-tab", caller, map[string]any{"id": id, "lines": 1000})
		return fail == "" && strings.HasSuffix(got, long)
	})
	lines := strings.Split(got, "\n")
	if len(lines) != 500 || lines[0] != "line 102" || lines[498] != "line 600" || lines[499] != long {
		t.Fatalf("got %d lines, from %q to %q", len(lines), lines[0], lines[len(lines)-1])
	}
	got, fail := opCall(t, srv, "read-tab", caller, map[string]any{"id": id})
	if fail != "" {
		t.Fatalf("read-tab failed: %s", fail)
	}
	if lines := strings.Split(got, "\n"); len(lines) != 50 || lines[0] != "line 552" || lines[49] != long {
		t.Fatalf("by default got %d lines, from %q", len(lines), lines[0])
	}

	elsewhere, err := ts.New("command", t.TempDir(), "elsewhere", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	repoKnown(t, ts, elsewhere.Record.ID)
	if _, fail := opCall(t, srv, "read-tab", caller, map[string]any{"id": elsewhere.Record.ID}); fail != "tab 3 is in another repo" {
		t.Fatalf("reading another repo's tab failed with %q", fail)
	}
	if _, fail := opCall(t, srv, "read-tab", caller, map[string]any{"id": "nope"}); fail != "no tab has the id nope" {
		t.Fatalf("reading no tab failed with %q", fail)
	}
}

// openFrom opens a tab running argv from tab caller, as new-tab does.
func openFrom(t *testing.T, srv *Server, caller string, argv ...string) string {
	t.Helper()
	id, fail := opCall(t, srv, "new-tab", caller, map[string]any{"kind": "command", "argv": argv})
	if fail != "" {
		t.Fatalf("new-tab failed: %s", fail)
	}
	return id
}

// send-tab types text into a tab this session opened: 10 KB of lines with
// quotes reaches cat intact, enter included. Not into a tab another
// session opened, nor one this tab's session opened before a /clear.
func TestSendTab(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller", "plain")
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	out := filepath.Join(dir, "typed")
	id := openFrom(t, srv, caller, "/bin/sh", "-c", "exec cat > "+out)
	var b strings.Builder
	for i := 0; b.Len() < 10*1024; i++ {
		fmt.Fprintf(&b, "line %d says \"hello\" and 'bye', $HOME `ls` \\ back\tslash\n", i)
	}
	text := strings.TrimSuffix(b.String(), "\n")
	if got, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": text, "enter": true}); fail != "" || got != "ok" {
		t.Fatalf("send-tab answered %q, %q", got, fail)
	}
	eventually(t, 10*time.Second, "cat to write what was typed", func() bool {
		got, _ := os.ReadFile(out)
		return string(got) == text+"\n"
	})

	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": ids["plain"], "text": "x"}); fail != "tab 3 wasn't opened by this session" {
		t.Fatalf("sending to a tab not opened here failed with %q", fail)
	}
	withSession(ts, caller, "sess-2") // after a /clear
	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": "x"}); fail != "tab 2 wasn't opened by this session" {
		t.Fatalf("sending after a /clear failed with %q", fail)
	}
}

// close-tab closes a tab this session opened, and only such a tab.
func TestCloseTab(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller", "plain")
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	id := openFrom(t, srv, caller, "sleep", "60")
	if _, fail := opCall(t, srv, "close-tab", caller, map[string]any{"id": ids["plain"]}); fail != "tab 3 wasn't opened by this session" {
		t.Fatalf("closing a tab not opened here failed with %q", fail)
	}
	if got, fail := opCall(t, srv, "close-tab", caller, map[string]any{"id": id}); fail != "" || got != "ok" {
		t.Fatalf("close-tab answered %q, %q", got, fail)
	}
	eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
	if ts.Get(ids["plain"]) == nil {
		t.Fatal("the other tab closed too")
	}
}

// list gives every tab in the bar, numbered as the bar numbers them, with
// whether this session opened it; whoami gives the caller's own.
func TestListAndWhoami(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller", "plain")
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	ts.update(caller, func(r *store.TabRecord) bool {
		// Copied, not changed in place: Get and List hand out the pointer.
		c := *r.Claude
		c.State = claude.Working
		r.Claude, r.Group = &c, "deploy"
		return true
	})
	id := openFrom(t, srv, caller, "sleep", "60")
	if _, err := ownedShell(ts, caller, os.TempDir()); err != nil {
		t.Fatal(err)
	}
	var list []listedTab
	opAnswer(t, srv, "list", caller, nil, &list)
	if len(list) != 3 {
		t.Fatalf("listed %+v, want three tabs and no float", list)
	}
	for i, want := range []struct {
		id       string
		openedBy bool
	}{{caller, false}, {id, true}, {ids["plain"], false}} {
		got := list[i]
		if got.ID != want.id || got.Number != i+1 || got.OpenedByMe != want.openedBy || got.IdleSeconds < 0 {
			t.Errorf("tab %d is %+v, want %s with openedByMe %v", i+1, got, want.id, want.openedBy)
		}
	}
	if list[0].State != "working" || list[0].Group != "deploy" || list[2].State != "" {
		t.Errorf("states %q and %q, group %q", list[0].State, list[2].State, list[0].Group)
	}

	var me listedTab
	opAnswer(t, srv, "whoami", caller, nil, &me)
	if me.ID != caller || me.Number != 1 || me.Name != "caller" || me.State != "working" || me.Group != "deploy" {
		t.Fatalf("whoami gave %+v", me)
	}
	if _, fail := opCall(t, srv, "whoami", "", nil); fail != "whoami has to come from an InOut tab" {
		t.Fatalf("whoami from nowhere failed with %q", fail)
	}
}

// With own, list gives a session its own project's tabs, numbered as in the
// whole list, and one at the top level every tab.
func TestListOwnProject(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "top", "one", "two", "other")
	for name, project := range map[string]string{"one": "ab-616", "two": "ab-616", "other": "ab-430"} {
		ts.update(ids[name], func(r *store.TabRecord) bool { r.ProjectID = project; return true })
	}
	names := func(caller string, args any) (out []string) {
		var all, list []listedTab
		opAnswer(t, srv, "list", ids[caller], nil, &all)
		opAnswer(t, srv, "list", ids[caller], args, &list)
		for _, l := range list {
			if i := slices.IndexFunc(all, func(a listedTab) bool { return a.ID == l.ID }); i < 0 || all[i].Number != l.Number {
				t.Errorf("%s is numbered %d, not as in the whole list", l.Name, l.Number)
			}
			out = append(out, l.Name)
		}
		slices.Sort(out)
		return out
	}
	withSession(ts, ids["one"], "s-one")
	ts.update(ids["other"], func(r *store.TabRecord) bool {
		r.OpenedBy = &store.Opener{Tab: ids["two"], Session: "s-two"}
		return true
	})
	own := map[string]bool{"own": true}
	if got := names("one", own); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("a session in a project is given %v", got)
	}
	// One it opened is its own wherever it is: it may type into it and close it.
	ts.update(ids["other"], func(r *store.TabRecord) bool {
		r.OpenedBy = &store.Opener{Tab: ids["one"], Session: "s-one"}
		return true
	})
	if got := names("one", own); !slices.Equal(got, []string{"one", "other", "two"}) {
		t.Errorf("a session that opened a tab in another project is given %v", got)
	}
	if got := names("top", own); len(got) != 4 {
		t.Errorf("a tab at the top level is given %v, want all four", got)
	}
	if got := names("one", map[string]bool{"own": false}); len(got) != 4 {
		t.Errorf("asking for all gives %v", got)
	}
}

// list gives what a waiting Claude asked, and the path of a tab's notes
// once it has a note, so the Claude tab can draw a tab's workstreams.
func TestListGivesNeedsYouAndNotes(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller", "plain")
	caller := ids["caller"]
	ts.update(caller, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "sess-1", State: claude.NeedsYou, NeedsYou: "Which region?"}
		r.NoteID = "20261208-abcd"
		return true
	})
	var list []listedTab
	opAnswer(t, srv, "list", caller, nil, &list)
	want := filepath.Join(paths.Notes(ts.repoOf(ts.Get(caller).Record)), "20261208-abcd.md")
	if list[0].NeedsYou != "Which region?" || list[0].Notes != want {
		t.Fatalf("listed %+v, want needsYou and notes %s", list[0], want)
	}
	if list[1].NeedsYou != "" || list[1].Notes != "" {
		t.Fatalf("a tab with no Claude and no note listed %+v", list[1])
	}
}

// idleSeconds counts from a tab's last output.
func TestListIdleSeconds(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	ticker, err := ts.New("command", dir, "ticker", []string{"/bin/sh", "-c", "while :; do echo tick; sleep 0.2; done"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	var list []listedTab
	opAnswer(t, srv, "list", ids["caller"], nil, &list)
	idle := map[string]int{}
	for _, l := range list {
		idle[l.ID] = l.IdleSeconds
	}
	if idle[ids["caller"]] < 2 || idle[ticker.Record.ID] > 1 {
		t.Fatalf("idle seconds %v: want the quiet tab at 2 or more, the ticker at 1 or less", idle)
	}
}

// update-tab renames, regroups and moves the caller or a tab its session
// opened, and nothing else.
func TestUpdateTab(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller", "plain")
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	id := openFrom(t, srv, caller, "sleep", "60")
	if got, fail := opCall(t, srv, "update-tab", caller, map[string]any{"name": "Fixing the build", "group": "deploy"}); fail != "" || got != "ok" {
		t.Fatalf("update-tab of itself answered %q, %q", got, fail)
	}
	if r := ts.Get(caller).Record; r.Name != "Fixing the build" || !r.Renamed || r.Group != "deploy" {
		t.Fatalf("the caller's record %+v", r)
	}
	if _, fail := opCall(t, srv, "update-tab", caller, map[string]any{"id": id, "position": 1, "group": ""}); fail != "" {
		t.Fatalf("update-tab of an opened tab failed: %s", fail)
	}
	if got, want := orderOf(ts), []string{id, caller, ids["plain"]}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if r := ts.Get(caller).Record; r.Name != "Fixing the build" || r.Group != "deploy" {
		t.Fatalf("moving another tab changed the caller: %+v", r)
	}
	if _, fail := opCall(t, srv, "update-tab", caller, map[string]any{"id": ids["plain"], "name": "mine"}); fail != "tab 3 wasn't opened by this session" {
		t.Fatalf("updating a tab not opened here failed with %q", fail)
	}
}

// A Claude in a float has its own Claude record on the float (the holder
// gives the float's program the float's id), so it is its own caller: it
// may update itself and tabs it opened, and never the tab it floats over,
// whose own Claude names that tab.
func TestFloatClaudeIsItsOwnCaller(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "owner")
	owner := ids["owner"]
	withSession(ts, owner, "owner-session")
	f, err := ownedShell(ts, owner, dir)
	if err != nil {
		t.Fatal(err)
	}
	fid := f.Record.ID
	out := filepath.Join(dir, "float-id")
	typeInShell(t, ts, fid, "echo $INOUT_TAB_ID > "+out)
	eventually(t, 10*time.Second, "the float's INOUT_TAB_ID", func() bool {
		b, _ := os.ReadFile(out)
		return strings.TrimSpace(string(b)) == fid
	})
	mustTake(t, ts, fid, f.Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "float-session"})
	if c := ts.Get(fid).Record.Claude; c == nil || c.ID != "float-session" {
		t.Fatalf("the float's Claude is %+v", c)
	}
	if c := ts.Get(owner).Record.Claude; c == nil || c.ID != "owner-session" {
		t.Fatalf("the owner's Claude became %+v", c)
	}

	if _, fail := opCall(t, srv, "update-tab", fid, map[string]any{"id": owner, "name": "taken over"}); fail != "tab 1 wasn't opened by this session" {
		t.Fatalf("the float updating its owner failed with %q", fail)
	}
	if got, fail := opCall(t, srv, "update-tab", fid, map[string]any{"name": "float work"}); fail != "" || got != "ok" {
		t.Fatalf("the float updating itself answered %q, %q", got, fail)
	}
	if r := ts.Get(owner).Record; r.Name != "owner" {
		t.Fatalf("the owner was renamed to %q", r.Name)
	}
	if r := ts.Get(fid).Record; r.Name != "float work" {
		t.Fatalf("the float is named %q", r.Name)
	}
	// What the float's Claude opens is its own; the owner's Claude can't touch it.
	id := openFrom(t, srv, fid, "sleep", "60")
	if _, fail := opCall(t, srv, "update-tab", fid, map[string]any{"id": id, "name": "mine"}); fail != "" {
		t.Fatalf("the float updating a tab it opened failed: %s", fail)
	}
	if _, fail := opCall(t, srv, "close-tab", owner, map[string]any{"id": id}); fail != "tab 2 wasn't opened by this session" {
		t.Fatalf("the owner closing the float's tab failed with %q", fail)
	}
}

// Ops that touch another tab refuse an unknown caller, no caller and no target.
func TestTouchRefusesMissingTabs(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a")
	for _, op := range []string{"send-tab", "close-tab", "update-tab", "read-tab"} {
		if _, fail := opCall(t, srv, op, "nope", map[string]any{"id": ids["a"]}); fail != "no tab has the id nope" {
			t.Errorf("%s from an unknown tab failed with %q", op, fail)
		}
		if _, fail := opCall(t, srv, op, "", map[string]any{"id": ids["a"]}); fail != op+" has to come from an InOut tab" {
			t.Errorf("%s from nowhere failed with %q", op, fail)
		}
	}
	for _, op := range []string{"send-tab", "close-tab", "read-tab"} {
		if _, fail := opCall(t, srv, op, ids["a"], map[string]any{}); fail != "no tab id given" {
			t.Errorf("%s with no id failed with %q", op, fail)
		}
	}
}

// A tab A opens goes under the tab the window is on, after that tab's
// other children, and at the end when the window is on no tab in the bar.
func TestNewTabFromAWindowGoesAfterTheFocusedTab(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "a", "b", "c")
	a, b, c := ids["a"], ids["b"], ids["c"]
	w := pipeClient(t, srv)
	w.hello()
	newTab := func() string {
		t.Helper()
		before := orderOf(ts)
		w.send(protocol.Message{Type: protocol.TypeNew, Kind: "shell", Cwd: os.TempDir()})
		var id string
		eventually(t, 10*time.Second, "the new tab", func() bool {
			for _, got := range orderOf(ts) {
				if !slices.Contains(before, got) {
					id = got
				}
			}
			return id != ""
		})
		return id
	}

	w.show(a, 60, 15, a)
	w.next("a screen", isType(protocol.TypeScreen))
	one := newTab()
	if got, want := orderOf(ts), []string{a, one, b, c}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}

	// A child of a goes straight under it, before one, which sits beside a
	// at the top level; the next new tab goes after a and its children.
	child, fail := opCall(t, srv, "new-tab", a, map[string]any{"kind": "command", "argv": []string{"sleep", "60"}, "under": true})
	if fail != "" {
		t.Fatalf("new-tab failed: %s", fail)
	}
	if got, want := orderOf(ts), []string{a, child, one, b, c}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	two := newTab()
	if got, want := orderOf(ts), []string{a, child, two, one, b, c}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	for _, id := range []string{one, two} {
		if p := ts.Get(id).Record.Parent; p != "" {
			t.Fatalf("tab %s's parent is %q, want none at the top level", id, p)
		}
	}

	// No tab focused: the end.
	w.show("", 60, 15)
	three := newTab()
	if got, want := orderOf(ts), []string{a, child, two, one, b, c, three}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

// A window's active message (A scrolling or searching in it) makes it the
// window goto moves, as a key does.
func TestActiveMakesTheWindowLastUsed(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a", "b")
	a, b := ids["a"], ids["b"]
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	for _, w := range []*testClient{one, two} {
		w.hello()
		w.show(a, 80, 24, a)
		w.next("a's screen", isType(protocol.TypeScreen))
	}
	one.send(protocol.Message{Type: protocol.TypeActive})
	one.send(protocol.Message{Type: protocol.TypeHistory, ID: "after-active", Tab: a, Count: 1})
	one.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "after-active" })
	if got, fail := opCall(t, srv, "goto", a, map[string]string{"id": b}); got != "ok" {
		t.Fatalf("goto answered %q, %q", got, fail)
	}
	one.next("one going to b", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == b && m.Focused == b })
}

// inProject puts tab id in project with role, key and title, as starting it
// there would.
func inProject(ts *Tabs, id, project, role, key, title string) {
	ts.update(id, func(r *store.TabRecord) bool {
		r.ProjectID, r.Role, r.Key, r.Title = project, role, key, title
		return true
	})
}

// start-session opens a Claude as the role under the caller, in the
// caller's project (never one the caller names), named from its key and
// title, with the prompt as its first, and opened by the caller's session
// so it may send to and close it.
func TestStartSessionUnderCaller(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	role, argvFile := builderRole(t, dir)
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	inProject(ts, caller, "ab-616", "", "main", "AB-616")

	id, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "prompt": "Build 1B.",
		"key": "1B1", "title": "Expired sign-in", "projectId": "other", "parent": "x"})
	if fail != "" {
		t.Fatalf("start-session failed: %s", fail)
	}
	rec := ts.Get(id).Record
	want := append(roleArgv(t, role, "")[1:], "--session-id", rec.ClaudeSession, "--name=1B1 Expired sign-in", "--", "Build 1B.")
	if got := fakeClaudeArgv(t, argvFile); !slices.Equal(got, want) {
		t.Fatalf("claude got %q\nwant %q", got, want)
	}
	if rec.Kind != "claude" || rec.ClaudeSession == "" || rec.Parent != caller || rec.ProjectID != "ab-616" ||
		rec.Role != "builder" || rec.Key != "1B1" || rec.Title != "Expired sign-in" || rec.Name != "1B1 Expired sign-in" ||
		rec.OpenedBy == nil || *rec.OpenedBy != (store.Opener{Tab: caller, Session: "sess-1"}) {
		t.Fatalf("record %+v", rec)
	}
	if err := mayTouch("close-tab", ts.Get(caller).Record, rec, nil); err != nil {
		t.Fatalf("the caller may not close the session it started: %v", err)
	}

	// No key: the tab is named after the role.
	os.Remove(argvFile)
	id, fail = opCall(t, srv, "start-session", caller, map[string]any{"role": "builder"})
	if fail != "" {
		t.Fatalf("start-session with no key failed: %s", fail)
	}
	if r := ts.Get(id).Record; r.Name != "builder" || r.Key != "" {
		t.Fatalf("record %+v", r)
	}

	// A key a tab in the project already has is refused, whatever its case.
	tabs := len(ts.List())
	if _, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "key": "1b1"}); !strings.Contains(fail, "is already 1B1 in this project") {
		t.Fatalf("a second 1B1 failed with %q", fail)
	}
	if got := len(ts.List()); got != tabs {
		t.Fatalf("%d tabs after the refusal, want %d", got, tabs)
	}
}

// start-session never starts the harness (it reads every tab), nor a role
// that isn't there, nor no role; and a float over the harness isn't the
// harness.
func TestStartSessionRefuses(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	builderRole(t, dir)
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	inProject(ts, caller, "", roles.Harness, "", "")
	for _, tc := range []struct {
		args map[string]any
		fail string
	}{
		{map[string]any{"role": "harness"}, "only InOut starts the harness"},
		{map[string]any{"role": "builder", "key": "main"}, "a project's main agent is made with project_create, not start_session"},
		{map[string]any{"role": "builder", "key": " Main\n"}, "a project's main agent is made with project_create, not start_session"},
		{map[string]any{}, "start_session needs a role"},
		{map[string]any{"role": "nobody"}, "no role nobody"},
		{map[string]any{"role": "builder", "cwd": dir, "worktree": "x"}, "give a cwd or a worktree, not both"},
	} {
		if _, fail := opCall(t, srv, "start-session", caller, tc.args); !strings.Contains(fail, tc.fail) {
			t.Errorf("start-session %v failed with %q, want %q", tc.args, fail, tc.fail)
		}
	}
	if _, fail := opCall(t, srv, "start-session", "", map[string]any{"role": "builder"}); fail != "start-session has to come from an InOut tab" {
		t.Errorf("start-session from nowhere failed with %q", fail)
	}
	if got := len(ts.List()); got != 1 {
		t.Fatalf("%d tabs after refusals, want 1", got)
	}
	f, err := ownedShell(ts, caller, dir)
	if err != nil {
		t.Fatal(err)
	}
	if r := ts.Get(f.Record.ID).Record; r.Role != "" || r.ProjectID != "" {
		t.Fatalf("a float over the harness has Role %q and project %q", r.Role, r.ProjectID)
	}
	// It lists every tab, like any caller.
	inProject(ts, caller, "", roles.Harness, "", "")
	other, err := ts.New("command", dir, "other", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, other.Record.ID, "p", "", "", "")
	var list []listedTab
	opAnswer(t, srv, "list", f.Record.ID, nil, &list)
	if len(list) != 2 || list[0].ID != caller || list[1].ID != other.Record.ID {
		t.Fatalf("a float over the harness lists %+v, want the harness and the other tab", list)
	}
}

// slowGit puts a git first on PATH that sleeps for wait on worktree add
// and runs the real git for everything else.
func slowGit(t *testing.T, dir string, wait time.Duration) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "slowgit")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = worktree ] && exec sleep %g; done\nexec %q \"$@\"\n", wait.Seconds(), real)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

// worktreeCaller is a tab with a session in a new git repo, whose repo is
// known.
func worktreeCaller(t *testing.T, ts *Tabs, dir string) string {
	t.Helper()
	repo := filepath.Join(dir, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q")
	git(t, repo, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "first")
	tab, err := ts.New("command", repo, "caller", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	withSession(ts, tab.Record.ID, "sess-1")
	repoKnown(t, ts, tab.Record.ID)
	return tab.Record.ID
}

// A git worktree add that takes too long is stopped and is the call's
// error, and no session starts.
func TestStartSessionWorktreeTimesOut(t *testing.T) {
	srv, ts, _, dir := callServer(t)
	builderRole(t, dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	caller := worktreeCaller(t, ts, dir)
	slowGit(t, dir, 30*time.Second)
	old := worktreeWait
	worktreeWait = 300 * time.Millisecond
	t.Cleanup(func() { worktreeWait = old })
	start := time.Now()
	_, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "worktree": "slow"})
	if !strings.Contains(fail, "git worktree add took longer than 300ms, so it was stopped") {
		t.Fatalf("a slow worktree failed with %q", fail)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the call took %v", took)
	}
	if n := len(ts.List()); n != 1 {
		t.Fatalf("%d tabs, want only the caller", n)
	}
}

// A caller that closes while git makes its worktree gets no session.
func TestStartSessionCallerGoneDuringWorktree(t *testing.T) {
	srv, ts, _, dir := callServer(t)
	builderRole(t, dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	caller := worktreeCaller(t, ts, dir)
	slowGit(t, dir, time.Second)
	done := make(chan string, 1)
	go func() {
		_, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "worktree": "gone"})
		done <- fail
	}()
	time.Sleep(200 * time.Millisecond)
	ts.Close(caller)
	eventually(t, 10*time.Second, "the caller to close", func() bool { return ts.Get(caller) == nil })
	if fail := <-done; fail != "no tab has the id "+caller {
		t.Fatalf("start-session failed with %q", fail)
	}
	if n := len(ts.List()); n != 0 {
		t.Fatalf("%d tabs left, want none", n)
	}
}

// start-session with a worktree adds a git worktree on a new branch beside
// the caller's repo and starts there; git's own refusal is the call's.
func TestStartSessionWorktree(t *testing.T) {
	srv, ts, _, dir := callServer(t)
	builderRole(t, dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	caller := worktreeCaller(t, ts, dir)
	root := ts.Get(caller).Record.Repo

	id, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "worktree": "1b-expired"})
	if fail != "" {
		t.Fatalf("start-session failed: %s", fail)
	}
	want := root + "-1b-expired"
	if got := ts.Get(id).Record.Cwd; got != want {
		t.Fatalf("started in %q, want %q", got, want)
	}
	if out, err := exec.Command("git", "-C", want, "branch", "--show-current").Output(); err != nil || strings.TrimSpace(string(out)) != "1b-expired" {
		t.Fatalf("the worktree is on %q (%v)", out, err)
	}
	if _, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "worktree": "1b-expired"}); !strings.Contains(fail, "already exists") {
		t.Fatalf("a second worktree on the branch failed with %q", fail)
	}
	if _, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "worktree": "1c-hidden", "prompt": "/review\u200b"}); !strings.Contains(fail, "don't show") || there(root+"-1c-hidden") {
		t.Fatalf("a refused prompt left a worktree, or gave %q", fail)
	}
	if _, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "worktree": "../out"}); fail == "" {
		t.Fatal("a branch that leaves the folder was taken")
	}
}

// forum-post answers with the post's id, and says which names in affects
// no open session in the project has; "all", a key and a workstream with a
// session open all name someone.
func TestForumPostSaysWhoItNamedNobody(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "main", "worker")
	if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], forumProject, "planner", "main", "AB-616")
	inProject(ts, ids["worker"], forumProject, "builder", "1B1", "Expired sign-in")
	got, fail := opCall(t, srv, "forum-post", ids["worker"], map[string]any{"kind": "note", "text": "x", "affects": []string{"all", "main", "1B", "1B1"}})
	if fail != "" || got != "p1" {
		t.Fatalf("forum-post answered %q, %q", got, fail)
	}
	got, fail = opCall(t, srv, "forum-post", ids["worker"], map[string]any{"kind": "note", "text": "x", "affects": []string{"mian", "1b", "1B"}})
	if want := "p2, but no open session in this project is named mian or 1b, so nobody was woken for it"; fail != "" || got != want {
		t.Fatalf("forum-post answered %q, %q, want %q", got, fail, want)
	}
}

// forum-post, forum-read and project-path work only in a project: posts
// come from the caller's tab, key and title, and a float posts as its tab.
func TestForumToolsRefusedAtTopLevel(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "loose", "worker")
	for _, op := range []string{"forum-post", "forum-read", "project-path"} {
		want := "this tab isn't in a project"
		if op != "project-path" {
			want += ", so name the project with project" // see forumany_test.go for naming one
		}
		if _, fail := opCall(t, srv, op, ids["loose"], map[string]any{"kind": "note", "text": "hi"}); fail != want {
			t.Errorf("%s at the top level failed with %q", op, fail)
		}
	}

	if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
		t.Fatal(err)
	}
	worker := ids["worker"]
	inProject(ts, worker, forumProject, "builder", "1B1", "Expired sign-in")
	got, fail := opCall(t, srv, "project-path", worker, nil)
	if fail != "" || got != paths.ProjectDir(forumProject) {
		t.Fatalf("project-path answered %q, %q", got, fail)
	}
	// No main agent is open, so the poster is told nobody was woken.
	id, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "status", "text": "1B is done.", "affects": []string{"main"}})
	if fail != "" || id != "p1, but no open session in this project is named main, so nobody was woken for it" {
		t.Fatalf("forum-post answered %q, %q", id, fail)
	}
	f, err := ownedShell(ts, worker, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, fail := opCall(t, srv, "forum-post", f.Record.ID, map[string]any{"kind": "question", "text": "Which way?", "replyTo": "p1"}); fail != "" {
		t.Fatalf("forum-post from a float failed: %s", fail)
	}
	if _, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "gossip", "text": "x"}); fail != `unknown post kind "gossip": it's decision, contract, status, question, challenge or note` {
		t.Fatalf("an unknown kind failed with %q", fail)
	}
	var posts []work.Post
	opAnswer(t, srv, "forum-read", worker, nil, &posts)
	from := work.From{Tab: worker, Key: "1B1", Title: "Expired sign-in"}
	if len(posts) != 2 || posts[0].From != from || posts[1].From != from || posts[1].ReplyTo != "p1" ||
		!slices.Equal(posts[0].Affects, []string{"main"}) {
		t.Fatalf("posts %+v", posts)
	}
	opAnswer(t, srv, "forum-read", worker, map[string]any{"since": "p1"}, &posts)
	if len(posts) != 1 || posts[0].ID != "p2" {
		t.Fatalf("since p1: %+v", posts)
	}
	opAnswer(t, srv, "forum-read", worker, map[string]any{"affecting": "main"}, &posts)
	if len(posts) != 1 || posts[0].ID != "p1" {
		t.Fatalf("affecting main: %+v", posts)
	}
	opAnswer(t, srv, "forum-read", worker, map[string]any{"affecting": "1C"}, &posts)
	if posts == nil || len(posts) != 0 {
		t.Fatalf("affecting 1C: %+v, want an empty list", posts)
	}
}

// whoami gives the caller's project (its id and name), its role, key and
// title, the project's main agent and the caller's repo.
func TestWhoamiHasProjectAndRole(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "main", "worker")
	projects := srv.work
	p, err := projects.Create("AB-616 Sign-in", "AB-616", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "", "main", "")
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "Expired sign-in")
	// A second tab keyed main (made some other way): whoami agrees with mainOf.
	second, err := ts.New("command", os.TempDir(), "second", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, second.Record.ID, p.ID, "", "main", "")
	if srv.mainOf(p.ID) != ids["main"] {
		t.Fatalf("mainOf is %q, want the first main %q", srv.mainOf(p.ID), ids["main"])
	}
	repoKnown(t, ts, ids["worker"])
	var me listedTab
	opAnswer(t, srv, "whoami", ids["worker"], nil, &me)
	if me.Project != p.ID || me.ProjectName != "AB-616 Sign-in" || me.Role != "builder" || me.Key != "1B1" ||
		me.Title != "Expired sign-in" || me.Main != ids["main"] || me.Repo != ts.Get(ids["worker"]).Record.Repo {
		t.Fatalf("whoami gave %+v", me)
	}
	raw := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "whoami", Caller: ids["worker"]}).Data
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("whoami's answer %s: %v", raw, err)
	}
	if fields["project"] != p.ID || fields["repo"] != me.Repo {
		t.Fatalf("whoami's JSON %s: project should be the project's id and repo the git root", raw)
	}
}

// list gives every caller every tab, in every project and the top level,
// each with its project. Numbers are as each one's list shows them.
func TestListTabsListsEveryProject(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "a", "loose", "b", "harness")
	inProject(ts, ids["a"], "p", "", "main", "")
	inProject(ts, ids["b"], "p", "builder", "1A1", "")
	inProject(ts, ids["harness"], "", roles.Harness, "", "")
	listOf := func(caller string) []string {
		t.Helper()
		var list []listedTab
		opAnswer(t, srv, "list", caller, nil, &list)
		var got []string
		for _, l := range list {
			got = append(got, fmt.Sprintf("%d %s %s", l.Number, l.ID, l.Project))
		}
		return got
	}
	line := func(n int, name, project string) string { return fmt.Sprintf("%d %s %s", n, ids[name], project) }
	// Each numbered in column 2 as the window shows it: sessions only, so
	// p's main has no number (0) and 1A1 is 1; the top level's harness has
	// none (column 1 numbers it) and loose is 1.
	want := []string{line(0, "a", "p"), line(1, "loose", ""), line(1, "b", "p"), line(0, "harness", "")}
	for _, caller := range []string{"b", "loose", "harness"} {
		if got := listOf(ids[caller]); !slices.Equal(got, want) {
			t.Errorf("%s lists %q, want %q", caller, got, want)
		}
	}
}

// list numbers each tab as column 2 shows it: its place among its own
// project's sessions (or the top level's loose tabs), 0 for the forum, the
// main agent and the harness.
func TestListTabsNumbersMatchScreen(t *testing.T) {
	srv, _, ids, _ := projectWindow(t)
	var list []listedTab
	opAnswer(t, srv, "list", ids["top"], nil, &list)
	msg := srv.tabsMessage(srv.tabs.List())
	var all []protocol.TabInfo
	for _, tab := range msg.Tabs {
		if tab.FloatOf == "" && tab.PanelOf == "" {
			all = append(all, tab)
		}
	}
	got := map[string]int{}
	for _, l := range list {
		got[l.ID] = l.Number
		if want := barorder.Number(all, msg.Projects, l.ID); l.Number != want {
			t.Errorf("%s is %d in list, %d on screen", l.ID, l.Number, want)
		}
	}
	// The harness and the projects aren't numbered at the top level, so the
	// loose tab is 1.
	if got[ids["top"]] != 1 {
		t.Errorf("the top-level loose tab is %d, want 1", got[ids["top"]])
	}
	if got[ids["b2"]] != 2 {
		t.Errorf("AB-700's second tab is %d, want 2", got[ids["b2"]])
	}
}

// The tab numbers are worked out from each tab's Claude state as well, so
// the numbering can sort or group by it.
func TestNumberingSeesClaudeState(t *testing.T) {
	tab := func(id string, c *claude.Session) *Tab {
		return &Tab{Record: store.TabRecord{ID: id, Kind: "claude", Claude: c}}
	}
	all := []*Tab{
		tab("a", &claude.Session{ID: "s1", State: claude.NeedsYou, NeedsYou: "which distro?"}),
		tab("b", &claude.Session{ID: "s2", State: claude.Working}),
		tab("c", nil),
	}
	tabs, _ := numberingInfos(all, nil)
	if len(tabs) != 3 {
		t.Fatalf("%d tabs", len(tabs))
	}
	byID := map[string]protocol.TabInfo{}
	for _, i := range tabs {
		byID[i.ID] = i
	}
	if a := byID["a"]; a.State != "needs_you" || a.NeedsYou != "which distro?" {
		t.Errorf("a needs A: %+v", a)
	}
	if b := byID["b"]; b.State != "working" || b.NeedsYou != "" {
		t.Errorf("b is working: %+v", b)
	}
	if c := byID["c"]; c.State != "" || c.NeedsYou != "" {
		t.Errorf("c has no Claude: %+v", c)
	}
}
