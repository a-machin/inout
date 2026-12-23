package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/AaronMachin/inout/internal/work"
)

func hints(keysAndLabels ...string) (out []protocol.TabHint) {
	for i := 0; i < len(keysAndLabels); i += 2 {
		out = append(out, protocol.TabHint{Key: keysAndLabels[i], Label: keysAndLabels[i+1]})
	}
	return out
}

// The keys here are those that the forums and boards of every build since they
// began to send them do, from 16 December on.
func TestAtRest(t *testing.T) {
	for _, c := range []struct {
		name, kind string
		hints      []protocol.TabHint
		want       bool
	}{
		{"a list", "forum", hints("⏎", "open", "type", "to post", "tab", "kind (note)", "↑/↓", "move"), true},
		{"an older list", "forum", hints("type", "to post", "tab", "kind (note)", "↑/↓", "move"), true},
		{"an older list on a decision", "forum", hints("⏎", "open d12", "type", "to post", "tab", "kind (note)", "↑/↓", "move"), true},
		{"an empty forum", "forum", hints("type", "to post", "tab", "kind (note)"), true},
		{"scrolled", "forum", hints("⏎", "open", "type", "to post", "tab", "kind (note)", "↑/↓", "move", "home", "newest"), false},
		{"an older one scrolled", "forum", hints("type", "to post", "tab", "kind (note)", "↑/↓", "move", "end", "newest"), false},
		{"writing", "forum", hints("⏎", "post", "tab", "kind (note)", "@1B", "who it affects", "esc", "back to posts"), false},
		{"a post open", "forum", hints("type", "to reply", "←/→", "previous/next", "esc", "back"), false},
		{"no hints", "forum", nil, false},
		{"a board", "board", hints("⏎", "open", "a", "add", "e", "edit", "s", "send to main", "H/L", "move", "/", "search"), true},
		{"an older board", "board", hints("a", "add", "e", "edit", "s", "send to main", "d", "delete", "/", "search", "H/L", "move"), true},
		{"an empty board", "board", hints("a", "add", "/", "search"), true},
		{"a new card's draft", "board", hints("a", "go on with draft", "/", "search"), false},
		{"an older new card", "board", hints("⏎", "add", "esc", "cancel"), false},
		{"the editor", "board", hints("⏎", "save", "tab", "notes", "^c", "throw away", "esc", "save and go back"), false},
		{"a question", "board", hints("y", "delete", "n", "keep"), false},
		{"searched", "board", hints("a", "add", "/", "search", "esc", "clear search"), false},
		{"a card open", "board", hints("e", "edit", "H/L", "move", "s", "send to main", "esc", "back"), false},
		{"no board hints", "board", nil, false},
	} {
		if got := atRest(store.TabRecord{Kind: c.kind, Hints: c.hints}); got != c.want {
			t.Errorf("%s: at rest is %v", c.name, got)
		}
	}
}

// oldView is a tab of kind in ab-616 whose program is from before they moved
// by themselves: one that shows rows, and is at rest by its keys.
func oldView(t *testing.T, ts *Tabs, dir, kind string, rows ...string) string {
	t.Helper()
	shown := filepath.Join(t.TempDir(), "screen")
	if err := os.WriteFile(shown, []byte(strings.Join(rows, "\r\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	// Its last row is the screen's, as a forum's is.
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", "i=0; while [ $i -lt 60 ]; do echo; i=$((i+1)); done; cat " + shown + "; exec sleep 600"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, busy, "the old view to draw", func() bool { return strings.Contains(lastLines(tab.Term, 60), rows[len(rows)-1]) })
	at := map[string][]protocol.TabHint{"forum": hints("type", "to post", "tab", "kind (note)"), "board": hints("a", "add", "/", "search")}[kind]
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Hints = kind, forumProject, at
		return true
	})
	return id
}

var rule = strings.Repeat("─", 40)

// A forum or board from before this is started again as this build's program,
// in the same tab, once it has been at rest twice. It isn't looked at again.
func TestOldViewsAreRenewedAtRest(t *testing.T) {
	srv, ts, dir := forumServer(t)
	forum := oldView(t, ts, dir, "forum", "a post", rule)
	boardTab := oldView(t, ts, dir, "board", "TODO")
	old := ts.oldViews()
	if len(old) != 2 {
		t.Fatalf("%d old views, want 2", len(old))
	}
	before := ts.Get(forum).Term.ProgramPID()
	rested := srv.renewRested(old, nil)
	if !rested[forum] || !rested[boardTab] || ts.Get(forum).Term.ProgramPID() != before {
		t.Fatalf("after one look, at rest %v and the program is %d, was %d", rested, ts.Get(forum).Term.ProgramPID(), before)
	}
	srv.renewRested(old, rested)
	for id, argv := range map[string][]string{forum: forumArgv(forumProject), boardTab: boardArgv(forumProject)} {
		if r := ts.Get(id).Record; !slices.Equal(r.Argv, argv) || !r.MovesItself {
			t.Errorf("it runs %q, moves itself %v", r.Argv, r.MovesItself)
		}
	}
	if left := ts.oldViews(); len(left) != 0 {
		t.Errorf("still old: %+v", left)
	}
}

func TestOldViewsLeftAlone(t *testing.T) {
	srv, ts, dir := forumServer(t)
	twice := func(id string) bool {
		t.Helper()
		pid := ts.Get(id).Term.ProgramPID()
		srv.renewRested(ts.oldViews(), srv.renewRested(ts.oldViews(), nil))
		return ts.Get(id).Term.ProgramPID() == pid
	}
	if !twice(oldView(t, ts, dir, "forum", "a post", rule, "draft › half a post")) {
		t.Error("a forum with a draft under its rule was ended")
	}
	writing := oldView(t, ts, dir, "forum", "a post", rule)
	ts.SetHints(writing, hints("⏎", "post", "esc", "back to posts"), "", "")
	if !twice(writing) {
		t.Error("a forum that's being written in was ended")
	}
	shown := oldView(t, ts, dir, "forum", "a post", rule)
	windowOn(t, srv, shown)
	if !twice(shown) {
		t.Error("a forum on screen was ended")
	}
	// Something begun after the look, before the program ends.
	begun := oldView(t, ts, dir, "board", "TODO")
	ts.SetHints(begun, hints("⏎", "add", "esc", "cancel"), "", "")
	if err := srv.renewView(begun); err == nil {
		t.Error("a board that something was begun in was ended")
	}
}

// After an install, an open forum and board run the new build by themselves,
// in the same process, where they were. One with a draft waits until it's
// cleared.
func TestOpenForumAndBoardMoveToANewBuild(t *testing.T) {
	dir := setup(t)
	bin := filepath.Join(dir, "bin", "inout")
	install := func(build string) {
		t.Helper()
		built := filepath.Join(testBinDir, "inout-"+build)
		if err := testprocs.BuildInout(built, build); err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(bin), 0o700)
		os.Remove(bin)
		if out, err := exec.Command("cp", built, bin).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		exec.Command(bin, "version").Run() // macOS checks a new file as it first runs
	}
	install("one")
	t.Setenv("INOUT_BIN", bin)
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"AB-616", "AB-700"} {
		if _, err := ws.Create(name, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	start := func(build string) *running {
		ctx, stop := context.WithCancel(context.Background())
		r := &running{done: make(chan struct{})}
		go func() { r.err = Run(ctx, paths.Socket(), testSettings, build); close(r.done) }()
		t.Cleanup(func() { stop(); <-r.done })
		return r
	}
	srv := start("one")
	c := dial(t)
	c.hello()
	open := func(kind, project string) string {
		t.Helper()
		c.send(protocol.Message{Type: kind, Project: project})
		id := c.movedTo("", project)
		c.show(id, 80, 24, id)
		return id
	}
	forum := open(protocol.TypeForum, "ab-616")
	c.waitScreen(forum, "the forum", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "No posts yet") })
	c.typeText(forum, "first post")
	c.typeText(forum, "\r")
	c.waitScreen(forum, "the post", func(rows []string) bool { return strings.Contains(strings.Join(rows[:20], "\n"), "first post") })
	drafted := open(protocol.TypeForum, "ab-700")
	c.typeText(drafted, "half a post")
	c.waitScreen(drafted, "the draft", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "half a post") })
	boardTab := open(protocol.TypeBoard, "ab-616")
	c.waitScreen(boardTab, "the board", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "TODO") })

	program := map[string]int{}
	for _, id := range []string{forum, drafted, boardTab} {
		program[id] = childOf(holderPID(t, id))
	}
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)
	install("two")
	start("two")
	c = dial(t)
	c.helloRestored(forum, drafted, boardTab)

	// The new build takes the place out of its environment as it starts, so the
	// old one's has none and the new one's process was started with it.
	moved := func(id string) bool {
		pid := strconv.Itoa(program[id])
		env, err := os.ReadFile("/proc/" + pid + "/environ")
		if err != nil {
			env, _ = exec.Command("ps", "-E", "-ww", "-o", "command=", "-p", pid).Output()
		}
		return strings.Contains(string(env), "INOUT_CARRIED=")
	}
	eventually(t, 60*time.Second, "the forum and the board to move to the new build", func() bool { return moved(forum) && moved(boardTab) })
	if moved(drafted) {
		t.Fatal("the forum with a draft moved")
	}
	for _, id := range []string{forum, boardTab} {
		if now := childOf(holderPID(t, id)); now != program[id] {
			t.Errorf("its program was %d and is %d", program[id], now)
		}
	}
	c.show(forum, 80, 24, forum)
	c.waitScreen(forum, "the post in the new build", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "first post") })
	c.show(drafted, 80, 24, drafted)
	c.waitScreen(drafted, "the draft kept", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "half a post") })
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: drafted, Key: &protocol.Key{Code: 'c', Mod: int(uv.ModCtrl)}})
	eventually(t, 60*time.Second, "the other to move once its draft is cleared", func() bool { return moved(drafted) })
}
