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
	"github.com/AaronMachin/inout/internal/plugin"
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
func TestWhatAnOldViewsKeysSay(t *testing.T) {
	for _, c := range []struct {
		name, kind string
		hints      []protocol.TabHint
		want       viewState
	}{
		{"a list", "forum", hints("⏎", "open", "type", "to post", "tab", "kind (note)", "↑/↓", "move"), viewPlain},
		{"an older list", "forum", hints("type", "to post", "tab", "kind (note)", "↑/↓", "move"), viewPlain},
		{"an older list on a decision", "forum", hints("⏎", "open d12", "type", "to post", "tab", "kind (note)", "↑/↓", "move"), viewPlain},
		{"an empty forum", "forum", hints("type", "to post", "tab", "kind (note)"), viewPlain},
		{"scrolled", "forum", hints("⏎", "open", "type", "to post", "tab", "kind (note)", "↑/↓", "move", "home", "newest"), viewPlace},
		{"an older one scrolled", "forum", hints("type", "to post", "tab", "kind (note)", "↑/↓", "move", "end", "newest"), viewPlace},
		{"writing", "forum", hints("⏎", "post", "tab", "kind (note)", "@1B", "who it affects", "esc", "back to posts"), viewBegun},
		{"a post open", "forum", hints("type", "to reply", "←/→", "previous/next", "esc", "back"), viewPlace},
		{"no hints", "forum", nil, viewBegun},
		{"a board", "board", hints("⏎", "open", "a", "add", "e", "edit", "s", "send to main", "H/L", "move", "/", "search"), viewPlain},
		{"an older board", "board", hints("a", "add", "e", "edit", "s", "send to main", "d", "delete", "/", "search", "H/L", "move"), viewPlain},
		{"an empty board", "board", hints("a", "add", "/", "search"), viewPlain},
		{"a new card's draft", "board", hints("a", "go on with draft", "/", "search"), viewBegun},
		{"an older new card", "board", hints("⏎", "add", "esc", "cancel"), viewBegun},
		{"the editor", "board", hints("⏎", "save", "tab", "notes", "^c", "throw away", "esc", "save and go back"), viewBegun},
		{"a question", "board", hints("y", "delete", "n", "keep"), viewBegun},
		{"searched", "board", hints("a", "add", "/", "search", "esc", "clear search"), viewPlace},
		{"a card open", "board", hints("e", "edit", "H/L", "move", "m", "to project", "s", "send to main", "t", "take", "d", "delete", "←/→", "next card", "esc", "back"), viewPlace},
		{"no board hints", "board", nil, viewBegun},
		{"notes", "notes", hints("^⏎", "type line in session"), viewPlain},
	} {
		if got := viewAt(store.TabRecord{Kind: c.kind, Hints: c.hints}); got != c.want {
			t.Errorf("%s: it says %d, want %d", c.name, got, c.want)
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
	eventually(t, busy, "the old view to draw", func() bool {
		return strings.Contains(lastLines(tab.Term, 60), strings.TrimRight(rows[len(rows)-1], " "))
	})
	at := map[string][]protocol.TabHint{"forum": hints("type", "to post", "tab", "kind (note)"), "board": hints("a", "add", "/", "search")}[kind]
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Hints = kind, forumProject, at
		return true
	})
	return id
}

var forumRule = strings.Repeat("─", 40)

// A forum or board from before this is started again as this build's program,
// in the same tab, once it has been at rest twice. It isn't looked at again.
func TestOldViewsAreRenewedAtRest(t *testing.T) {
	srv, ts, dir := forumServer(t)
	forum := oldView(t, ts, dir, "forum", "a post", forumRule)
	boardTab := oldView(t, ts, dir, "board", "TODO")
	old := ts.oldViews()
	if len(old) != 2 {
		t.Fatalf("%d old views, want 2", len(old))
	}
	before := ts.Get(forum).Term.ProgramPID()
	rested := srv.renewRested(old, nil)
	if rested[forum] != 1 || rested[boardTab] != 1 || ts.Get(forum).Term.ProgramPID() != before {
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

// One that is scrolled is the user's place in it, so it goes only once it has been
// out of sight for long enough.
func TestAScrolledOldViewIsRenewedLater(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id := oldView(t, ts, dir, "forum", "a post", forumRule)
	ts.SetHints(id, hints("type", "to post", "tab", "kind (note)", "↑/↓", "move", "end", "newest"), "", "")
	pid := ts.Get(id).Term.ProgramPID()
	var looks map[string]int
	for range placeLooks - 1 {
		looks = srv.renewRested(ts.oldViews(), looks)
	}
	if ts.Get(id).Term.ProgramPID() != pid {
		t.Fatal("it was ended too soon")
	}
	if srv.renewRested(ts.oldViews(), looks); len(ts.oldViews()) != 0 {
		t.Error("it's still old")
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
	if !twice(oldView(t, ts, dir, "forum", "a post", forumRule, "draft › half a post")) {
		t.Error("a forum with a draft under its rule was ended")
	}
	writing := oldView(t, ts, dir, "forum", "a post", forumRule, "note › half a post▏")
	ts.SetHints(writing, hints("⏎", "post", "esc", "back to posts"), "", "")
	if !twice(writing) {
		t.Error("a forum that's being written in was ended")
	}
	// The box stays up, empty, once a post has gone.
	for _, c := range []struct {
		name  string
		rows  []string
		begun bool
	}{
		{"an empty box", []string{forumRule, "note › ▏"}, false},
		{"an empty reply", []string{forumRule, "reply → 1A › "}, false},
		{"a word in it", []string{forumRule, "note › h▏"}, true},
		{"two lines in it", []string{forumRule, "note › ", "h▏"}, true},
		{"a post that didn't go", []string{"── Not posted: no server " + forumRule, "note › ▏"}, true},
	} {
		box := oldView(t, ts, dir, "forum", append([]string{"a post"}, c.rows...)...)
		ts.SetHints(box, hints("⏎", "post", "esc", "back to posts"), "", "")
		if got := begunIn(ts.Get(box)); got != c.begun {
			t.Errorf("%s: begun %v, want %v", c.name, got, c.begun)
		}
	}
	replying := oldView(t, ts, dir, "forum", "a post", "draft › half a reply")
	ts.SetHints(replying, hints("type", "to reply", "esc", "back"), "", "")
	if !begunIn(ts.Get(replying)) {
		t.Error("a draft under an open post isn't seen")
	}
	open := oldView(t, ts, dir, "forum", "a post", "its last reply")
	ts.SetHints(open, hints("type", "to reply", "esc", "back"), "", "")
	if begunIn(ts.Get(open)) {
		t.Error("an open post with replies and no draft counts as begun")
	}
	shown := oldView(t, ts, dir, "forum", "a post", forumRule)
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

// Reloading a view starts its program again, on screen or not, and leaves one
// with something half written, saying so.
func TestReloadStartsAViewAgain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	reload := func(id string) (how string, again bool) {
		t.Helper()
		pid := ts.Get(id).Term.ProgramPID()
		how, err := ts.Reload(id)
		if err != nil {
			t.Fatal(err)
		}
		return how, ts.Get(id).Term.ProgramPID() != pid
	}
	forum := oldView(t, ts, dir, "forum", "a post", forumRule)
	w := windowOn(t, srv, forum)
	if how, again := reload(forum); how != Restarted || !again || !slices.Equal(ts.Get(forum).Record.Argv, forumArgv(forumProject)) {
		t.Errorf("a forum at rest: %s, started again %v, running %q", how, again, ts.Get(forum).Record.Argv)
	}
	drafted := oldView(t, ts, dir, "forum", "a post", forumRule, "draft › half a post")
	if how, again := reload(drafted); how != Unsent || again {
		t.Errorf("a forum with a draft: %s, started again %v", how, again)
	}
	w.send(protocol.Message{Type: protocol.TypeReload, Tab: drafted})
	if m := w.next("why it wasn't", isType(protocol.TypeInfo)); !strings.HasPrefix(m.Text, "Something is half written in ") {
		t.Errorf("it said %q", m.Text)
	}
}

// The permanent tab of a plugin whose program has been built again runs the
// new one, once it's out of sight and nothing has been typed in it lately.
func TestAPluginsTabRunsItsNewProgram(t *testing.T) {
	srv, ts, dir := forumServer(t)
	bin := filepath.Join(dir, "tab.sh")
	build := func(at time.Time) {
		t.Helper()
		if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 600\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(bin, at, at); err != nil {
			t.Fatal(err)
		}
	}
	build(time.Now().Add(-time.Hour))
	tab, err := ts.OpenSpaceTab("", "fake", dir, plugin.Space{ID: "fake.all", Title: "All", Command: []string{bin}, Kind: plugin.SpaceKindTab, Scope: plugin.ScopeGlobal}, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	again := func(looks int) bool {
		t.Helper()
		var seen map[string]int
		for range looks {
			seen = srv.renewPluginTabs(seen)
		}
		now := ts.Get(id).Term.ProgramPID()
		was := pid
		pid = now
		return now != was
	}
	if again(placeLooks) {
		t.Fatal("it was started again with its program as it was")
	}
	time.Sleep(7 * time.Second) // so that its file can be newer than it, and not just written
	build(time.Now().Add(-5500 * time.Millisecond))
	ts.setDraft(id, true)
	if again(placeLooks) {
		t.Fatal("it was started again as it was typed in")
	}
	ts.setDraft(id, false)
	ts.mu.Lock()
	ts.tabs[id].tab.Typed = time.Now().Add(-time.Hour)
	ts.tabs[id].tab.Record.Draft = true
	ts.mu.Unlock()
	if again(restLooks) {
		t.Fatal("it was started again soon after a key with no Enter")
	}
	ts.setDraft(id, false)
	if !again(restLooks) {
		t.Fatal("it goes on with the old program")
	}
	if again(placeLooks) {
		t.Error("it was started again twice")
	}
}

// "Reload all tabs" leaves a plugin's tab running unless its program has
// changed and nothing may be typed in it. Asked for by itself, it starts again.
func TestReloadOfAPluginsTab(t *testing.T) {
	_, ts, dir := forumServer(t)
	bin := filepath.Join(dir, "tab.sh")
	write := func(at time.Time) {
		t.Helper()
		if err := os.WriteFile(bin, []byte("exec sleep 600\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(bin, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(time.Now().Add(-time.Hour))
	tab, err := ts.OpenSpaceTab("", "fake", dir, plugin.Space{ID: "fake.all", Title: "All", Command: []string{"sh", bin}, Kind: plugin.SpaceKindTab, Scope: plugin.ScopeGlobal}, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	again := func(asked bool) bool {
		t.Helper()
		pid := ts.Get(id).Term.ProgramPID()
		if _, err := ts.reload(id, asked); err != nil {
			t.Fatal(err)
		}
		return ts.Get(id).Term.ProgramPID() != pid
	}
	if again(false) {
		t.Error("started again with its program as it was")
	}
	time.Sleep(7 * time.Second) // so that its file can be newer than it, and not just written
	write(time.Now().Add(-5500 * time.Millisecond))
	ts.setDraft(id, true)
	if again(false) {
		t.Error("started again with something maybe typed in it")
	}
	ts.setDraft(id, false)
	if !again(false) {
		t.Error("it goes on with the old script")
	}
	if !again(true) {
		t.Error("asked for by itself, it wasn't started again")
	}
}

// A file a program works on isn't its program.
func TestAFileItWorksOnIsntItsProgram(t *testing.T) {
	_, ts, dir := forumServer(t)
	notes := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(notes, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tab, err := ts.New("command", dir, "", []string{"tail", "-f", notes})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(7 * time.Second)
	at := time.Now().Add(-5500 * time.Millisecond)
	if err := os.Chtimes(notes, at, at); err != nil {
		t.Fatal(err)
	}
	if programChanged(ts.Get(tab.Record.ID)) {
		t.Error("a change to a file it reads counts as another program")
	}
}

// Notes are started again with what was being typed in them saved.
func TestReloadStartsTheNotesAgain(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	f := openedNotes(t, srv, "beta")
	id, pid := f.Record.ID, f.Term.ProgramPID()
	typeKeys(windowOn(t, srv, id), id, "half a li")
	showsNotes(t, f, "half a li")
	if how, err := ts.Reload(id); err != nil || how != Restarted {
		t.Fatalf("Reload = %q, %v", how, err)
	}
	notesSaved(t, "beta", "half a li")
	if now := ts.Get(id); now.Term.ProgramPID() == pid {
		t.Error("the editor wasn't started again")
	} else {
		showsNotes(t, now, "half a li")
	}
}

// A key in a board is mostly a command, so it leaves nothing typed there.
func TestAKeyInAViewIsntADraft(t *testing.T) {
	_, ts, dir := forumServer(t)
	id := oldView(t, ts, dir, "board", "TODO")
	ts.setDraft(id, true) // as any key typed there does
	if halfTyped(ts.Get(id)) {
		t.Error("a key on a plain board counts as something typed")
	}
	ts.SetHints(id, hints("⏎", "add", "esc", "cancel"), "", "")
	if !halfTyped(ts.Get(id)) {
		t.Error("a card being written doesn't count")
	}
}

// After an install, an open forum, board and notes run the new build by themselves,
// in the same process, where they were. One with a draft waits until it's
// cleared.
func TestOpenViewsMoveToANewBuild(t *testing.T) {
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

	notes := open(protocol.TypeNotes, "ab-616")
	c.waitScreen(notes, "the notes", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "saved") })
	c.typeText(notes, "a line")

	program := map[string]int{}
	for _, id := range []string{forum, drafted, boardTab, notes} {
		program[id] = childOf(holderPID(t, id))
	}
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)
	install("two")
	start("two")
	c = dial(t)
	c.helloRestored(forum, drafted, boardTab, notes)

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
	eventually(t, 120*time.Second, "the forum, the board and the notes to move to the new build", func() bool { return moved(forum) && moved(boardTab) && moved(notes) })
	if moved(drafted) {
		t.Fatal("the forum with a draft moved")
	}
	for _, id := range []string{forum, boardTab, notes} {
		if now := childOf(holderPID(t, id)); now != program[id] {
			t.Errorf("its program was %d and is %d", program[id], now)
		}
	}
	c.show(forum, 80, 24, forum)
	c.waitScreen(forum, "the post in the new build", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "first post") })
	c.show(notes, 80, 24, notes)
	c.waitScreen(notes, "the line in the new build", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "a line") })
	c.show(drafted, 80, 24, drafted)
	c.waitScreen(drafted, "the draft kept", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "half a post") })
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: drafted, Key: &protocol.Key{Code: 'c', Mod: int(uv.ModCtrl)}})
	eventually(t, 120*time.Second, "the other to move once its draft is cleared", func() bool { return moved(drafted) })
}
