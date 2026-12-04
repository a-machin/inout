package server

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// opCall makes call op from tab caller with args, returning the answer
// (decoded as a string) or the error text.
func opCall(t *testing.T, srv *Server, op, caller string, args any) (string, string) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, Args: raw})
	if reply.Error != "" {
		return "", reply.Error
	}
	var got string
	if err := json.Unmarshal(reply.Data, &got); err != nil {
		t.Fatalf("the answer to %s %s: %v", op, reply.Data, err)
	}
	return got, ""
}

// callServer is a server reading its events, with a tab running sleep for
// each name given, by name.
func callServer(t *testing.T, names ...string) (*Server, *Tabs, map[string]string, string) {
	t.Helper()
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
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
	if rec.Name != "logs" || rec.Kind != "shell" || rec.Cwd != ts.Get(caller).Record.Cwd {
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
	f, err := ts.NewFloat(b, os.TempDir(), false)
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
		{ids["a"], map[string]any{"kind": "boat"}, `unknown kind of tab "boat"`},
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

// notes-path makes the tab's notes file under the main checkout (for a tab
// in a worktree) with its heading, once, and gives the same path after.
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
	if filepath.Dir(path) != filepath.Join(main, ".nvim", "fterm", "notes") || !noteName.MatchString(filepath.Base(path)) {
		t.Fatalf("notes at %s, want <id>.md under %s/.nvim/fterm/notes", path, main)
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
	f, err := ts.NewFloat(id, os.TempDir(), false)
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
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, Args: raw})
	if reply.Error != "" {
		t.Fatalf("%s failed: %s", op, reply.Error)
	}
	if err := json.Unmarshal(reply.Data, out); err != nil {
		t.Fatalf("the answer to %s %s: %v", op, reply.Data, err)
	}
}

// projectKnown waits until the tabs' projects are worked out (outside git,
// a tab's project is its folder).
func projectKnown(t *testing.T, ts *Tabs, ids ...string) {
	t.Helper()
	for _, id := range ids {
		eventually(t, 10*time.Second, "tab "+id+"'s project", func() bool {
			tab := ts.Get(id)
			return tab != nil && tab.Record.Project != ""
		})
	}
}

// read-tab gives the last lines of a tab's scrollback and screen as plain
// text: a wrapped line joined, blank lines at the end dropped, 50 unless
// asked, never more than 500. Only tabs in the caller's project.
func TestReadTab(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	caller := ids["caller"]
	script := `i=1; while [ $i -le 600 ]; do echo "line $i"; i=$((i+1)); done; printf 'x%.0s' $(seq 1 200); echo; exec sleep 60`
	printer, err := ts.New("command", dir, "printer", []string{"/bin/sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	id := printer.Record.ID
	projectKnown(t, ts, caller, id)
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
	projectKnown(t, ts, elsewhere.Record.ID)
	if _, fail := opCall(t, srv, "read-tab", caller, map[string]any{"id": elsewhere.Record.ID}); fail != "tab 3 is in another project" {
		t.Fatalf("reading another project's tab failed with %q", fail)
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
	if _, err := ts.NewFloat(caller, os.TempDir(), false); err != nil {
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
	f, err := ts.NewFloat(owner, dir, false)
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

// A tab A opens goes right after the tab the window is on, past that tab's
// children, and at the end when the window is on no tab in the bar.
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

	// A child straight after a: the new tab goes after it.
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
