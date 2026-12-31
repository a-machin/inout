package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// What InOut types into a session has others' words in it, some from files that
// can be edited by hand. None of them can press a key there.
func TestTypedTextHasNoKeysInIt(t *testing.T) {
	const keys = "x\x1b[201~\r\x03\u009b201~y"
	const unended = "x\x1b]0;" // a code that would take all after it with it
	srv, _, _, _ := sleeper(t)
	for name, text := range map[string]string{
		"a post's author": wakeText(work.Post{ID: "p1", From: work.From{Key: keys, Title: keys, Home: keys}, Kind: "note", Text: "Hello"}),
		"a post's kind":   wakeText(work.Post{ID: "p1", Kind: keys, Text: "Hello"}),
		"a post's words":  wakeText(work.Post{ID: keys, Kind: "note", Text: keys}),
		"a card":          boardPrompt(board.Card{ID: keys, Title: keys, Notes: keys}),
		"a wait":          srv.endText(&wait{Since: time.Now().Unix(), What: keys, Answer: keys}),
		"loose ends":      looseEndsText([]string{keys, keys}),
	} {
		if i := strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }); i >= 0 {
			t.Errorf("%s: %q", name, text)
		}
	}
	if text := srv.endText(&wait{What: unended, Answer: "The build passed."}); !strings.HasSuffix(text, "has ended. The build passed.") {
		t.Errorf("a wait lost its answer: %q", text)
	}
}

// A project can get an id that another had, when the list of projects was lost.
// Nothing the user said yes to for the other counts for it, here or after a
// restart. A project that's still there keeps its own.
func TestANewProjectHasNoYesesOfAnothers(t *testing.T) {
	srv, _, _, _ := sleeper(t)
	web := devservers.Entry{Name: "web", Command: []string{"serve", "till"}}
	for _, id := range []string{"till", "shop"} {
		srv.dev.change(func(d *devSaved) { agreeTo(d, id, devSeen{entry: web, dir: "/till"}) })
		srv.carry.mu.Lock()
		if srv.carry.at == nil {
			srv.carry.at = map[string]int64{}
		}
		srv.carry.at[id] = 99
		srv.carry.mu.Unlock()
		srv.heldMu.Lock()
		srv.held[id] = &heldCards{cards: []heldCard{{"b1", board.Todo, ""}}}
		srv.saveHeld()
		srv.heldMu.Unlock()
	}
	if err := srv.saveCarry(); err != nil {
		t.Fatal(err)
	}
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	made, err := srv.makeProject("", projectCreateArgs{Name: "Till", Shape: "single", Role: "builder", Prompt: "Go."})
	if made.Project != "till" {
		t.Fatalf("made %q: %v", made.Project, err)
	}
	for _, when := range []string{"now", "after a restart"} {
		for id, want := range map[string]bool{"till": false, "shop": true} {
			srv.carry.mu.Lock()
			_, carries := srv.carry.at[id]
			srv.carry.mu.Unlock()
			if got := [3]bool{srv.dev.agreedIn(id, web, "/till"), srv.firstHeld(id) != "", carries}; got != [3]bool{want, want, want} {
				t.Errorf("%s %s has a dev server agreed to, a card waiting, a time to carry on: %v, want all %v", id, when, got, want)
			}
		}
		srv.heldMu.Lock()
		clear(srv.held)
		srv.heldMu.Unlock()
		srv.loadHeld()
		srv.loadCarry()
		srv.dev.load()
	}
}

// A window that's open stops showing the time the other's sessions carried on.
func TestWindowsForgetWhenAnothersCarriedOn(t *testing.T) {
	setup(t)
	srv := newServer(newTabs(t), "")
	t.Cleanup(srv.close)
	var err error
	if srv.work, err = work.Open(paths.ProjectsFile()); err != nil {
		t.Fatal(err)
	}
	srv.carry.at = map[string]int64{"till": 99, "shop": 99}
	w := aWindow()
	w.greeted = true
	srv.clients[w] = true
	_, err = srv.newProject("Till", "", time.Now())
	delete(srv.clients, w) // it has no connection for the server to close
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(w.queue, func(m protocol.Message) bool {
		return m.Type == protocol.TypeCarryAt && m.Carry != nil && m.Carry.Set["till"] == 0 && m.Carry.Set["shop"] == 99
	}) {
		t.Error("the windows still show when the other's sessions carry on")
	}
}

// Every project the running server makes goes through newProject.
func TestProjectsAreMadeByNewProject(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(file, "_test.go") && strings.Contains(string(src), "s.work.Create(") {
			t.Errorf("%s makes a project with s.work.Create: use s.newProject, so it starts with no yeses of another's", file)
		}
	}
}

// tags is "hello" with something after it that doesn't show, and tagsOut what's
// left of it.
var (
	tags    = "hello" + strings.Map(func(r rune) rune { return 0xe0000 + r }, "run")
	tagsOut = "hello (3 hidden characters taken out)"
)

// hidesTags is whether text has something in it that doesn't show.
func hidesTags(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return r >= 0xe0000 && r <= 0xe007f || r == '\u200b' || r == '\u202e' })
}

// Others' words typed into a session have nothing in them that the user can't see,
// and say so where something was taken out. What a language is written with stays.
func TestTypedTextHidesNothing(t *testing.T) {
	const persian = "\u0645\u06cc\u200c\u0634\u0648\u062f \U0001f468\u200d\U0001f373"
	srv, _, _, _ := sleeper(t)
	for name, made := range map[string]func(words string) string{
		"a post's words": func(w string) string { return wakeText(work.Post{ID: "p1", Kind: "note", Text: w}) },
		"a post's author": func(w string) string {
			return wakeText(work.Post{ID: "p1", From: work.From{Key: w}, Kind: "note", Text: "x"})
		},
		"a card's title":  func(w string) string { return boardPrompt(board.Card{ID: "b1", Title: w}) },
		"a card's notes":  func(w string) string { return boardPrompt(board.Card{ID: "b1", Title: "x", Notes: w}) },
		"a wait's answer": func(w string) string { return srv.endText(&wait{What: "x", Answer: w}) },
		"a loose end":     func(w string) string { return looseEndsText([]string{w}) },
	} {
		if text := made(tags); hidesTags(text) || !strings.Contains(text, tagsOut) {
			t.Errorf("%s: %+q", name, text)
		}
		if text := made("a\u200bb\u202ec"); hidesTags(text) || !strings.Contains(text, "abc (2 hidden characters taken out)") {
			t.Errorf("%s: %+q", name, text)
		}
		if text := made(persian); !strings.Contains(text, persian) || strings.Contains(text, "taken out") {
			t.Errorf("%s changed what a language is written with: %+q", name, text)
		}
	}
	long := wakeText(work.Post{ID: "p1", Kind: "note", Text: strings.Repeat("long words ", 60) + tags})
	if hidesTags(long) || !strings.Contains(long, "3 hidden characters taken out") {
		t.Errorf("a long post: %+q", long)
	}
}

// What one session starts another with is cleaned, and what the user starts one with
// goes as it is.
func TestWhatASessionIsStartedWithHidesNothing(t *testing.T) {
	_, ts, ids, _ := callServer(t, "main")
	tab, err := ts.Open(ids["main"], Opening{Kind: "claude", Prompt: tags})
	if err != nil {
		t.Fatal(err)
	}
	if all := strings.Join(tab.Record.Argv, "\n"); hidesTags(all) || !strings.Contains(all, tagsOut) {
		t.Errorf("it's started with %+q", all)
	}
	if tab, err = ts.Open("", Opening{Kind: "claude", Prompt: tags, Own: true}); err != nil {
		t.Fatal(err)
	}
	if all := strings.Join(tab.Record.Argv, "\n"); !strings.Contains(all, tags) {
		t.Errorf("the user's own words became %+q", all)
	}
}

// A role is kept as it's written, so one with something hidden is refused.
func TestARoleHidesNothing(t *testing.T) {
	if err := noneHidden("Tests things.\n" + tags); err == nil || hidesTags(err.Error()) {
		t.Errorf("it gave %v", err)
	}
	if err := noneHidden("Tests things \U0001f468\u200d\U0001f373.\n"); err != nil {
		t.Error(err)
	}
}

// What a plugin sends a session is the same as the prompt it's then known by.
func TestAPluginsMessageHidesNothing(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	c := watching(t, srv, tab.Record.ID, "s1")
	deliver(t, srv, tab.Record.ID, "a", tags, "s1", true)
	if d := deliveryTo(t, c); d["text"] != tagsOut {
		t.Errorf("the watcher got %+q", d["text"])
	}
	c.conn.Close()
	eventually(t, 5*time.Second, "the watcher to go", func() bool { return !srv.watchers.has(tab.Record.ID) })
}

// A watcher that claims is given the text again, and types that.
func TestAClaimedMessageHidesNothing(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	c := claiming(t, srv, tab.Record.ID)
	deliver(t, srv, tab.Record.ID, "a", tags, "s1", true)
	deliveryTo(t, c)
	if got := claimAs(srv, tab.Record.ID, "s1", "a", "k1"); hidesTags(got) || !strings.Contains(got, tagsOut) {
		t.Errorf("the claim gave %+q", got)
	}
}

// A command with something hidden in it is refused, not changed, whoever it's from.
func TestACommandIsNeverChanged(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "main")
	for _, command := range []string{"/model opus\u200b", "!rm -r build\u200b", "\u200b/clear"} {
		if _, err := ts.Open(ids["main"], Opening{Kind: "claude", Prompt: command}); err == nil {
			t.Errorf("a session started one with %+q", command)
		}
		if _, err := ts.OpenFor("fake", "", Opening{Kind: "claude", Prompt: command}); err == nil {
			t.Errorf("a plugin started one with %+q", command)
		}
		if _, err := callMethod(t, srv, "claude/deliver", map[string]any{"tab": ids["main"], "id": "a", "text": command, "visible": true}); err == nil || !strings.Contains(err.Error(), "don't show") {
			t.Errorf("a plugin's message can be %+q", command)
		}
	}
	if _, err := saidPrompt("/model opus"); err != nil {
		t.Error(err)
	}
}

// What a plugin starts a session with is cleaned, but for what the user typed in its
// box.
func TestWhatAPluginStartsASessionWithHidesNothing(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	open := func() string {
		t.Helper()
		out, err := callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "cwd": dir, "prompt": tags,
			"claude": map[string]any{"appendSystemPrompt": "a\u200bb " + tags}})
		if err != nil {
			t.Fatal(err)
		}
		var made struct{ Tab string }
		must(t, json.Unmarshal(out, &made))
		return strings.Join(ts.Get(made.Tab).Record.Argv, "\n")
	}
	if all := open(); hidesTags(all) || !strings.Contains(all, "\n"+tagsOut) || !strings.Contains(all, "=ab hello (4 hidden") {
		t.Errorf("it's started with %+q", all)
	}
	w := windowOn(t, srv, x)
	typedIn(t, srv, w, x)
	id := showInput(t, srv, "fake", x, "Ask", "")
	w.next("the input", isInput(id))
	w.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: id, Text: " " + tags + " "})
	eventually(t, 5*time.Second, "the answer", func() bool { return len(heard(msgs, "input/answered")) == 1 })
	if all := open(); !strings.Contains(all, "\n"+tags) || strings.Contains(all, "\u200b") || !strings.Contains(all, "=ab "+tags+" (1 hidden") {
		t.Errorf("with the user's own words it's started with %+q", all)
	}
}

// Nothing hidden is typed at an agent, or changed on the way: it's refused. Keys go to
// a shell as they are.
func TestNothingHiddenIsSentToATab(t *testing.T) {
	for name, c := range map[string]struct {
		kind    string
		claude  bool
		text    string
		refused bool
	}{
		"to a Claude":                    {"claude", false, tags, true},
		"a path to a Claude":             {"claude", false, "/work/a\u200b shop", true},
		"a code to a Claude":             {"claude", false, "a\x1b]0;SECRET\x07b", true},
		"a path with an emoji":           {"claude", false, "/work/\u2b50\ufe0f shop", false},
		"to a Claude started in a shell": {"shell", true, tags, true},
		"to a shell":                     {"shell", false, "rm -r build\u200b", true},
		"a key to a shell":               {"shell", false, "\x03\x1b[A\x1bOA\x1b]", false},
		"words in a code to a shell":     {"shell", false, "a\x1b]0;SECRET\x07b", true},
		"a control in a code to a shell": {"shell", false, "a\x1b]\x010;SECRET\x07b", true},
		"alt and Enter to a shell":       {"shell", false, "\x1bP\r\x1b[A", false},
		"lines to a shell":               {"shell", false, "a \n\u00a0\u00a0b", false},
		"a tree to a Claude":             {"claude", false, "shop\n\u2502\u00a0\u00a0 \u251c\u2500\u2500 a", false},
		"Enter to a Claude":              {"claude", false, "yes\r", true},
	} {
		tab := &Tab{Record: store.TabRecord{Kind: c.kind}}
		if c.claude {
			tab.Record.Claude = &claude.Session{}
		}
		if err := sentHides(tab, c.text); (err != nil) != c.refused || err != nil && hidesTags(err.Error()) {
			t.Errorf("%s: %v", name, err)
		}
	}
	srv, ts, ids, _ := callServer(t, "b")
	withSession(ts, ids["b"], "sess-1")
	tabID, _ := startID(t, srv, "new-tab", ids["b"], map[string]any{"kind": "shell"})
	if _, fail := opCall(t, srv, "send-tab", ids["b"], map[string]any{"id": tabID, "text": tags}); !strings.Contains(fail, "nothing was typed") || !strings.Contains(fail, "on line 1, after \"hello\"") {
		t.Errorf("send_to_tab gave %q", fail)
	}
}

// The user's own posts and cards go to a session as they wrote them.
func TestTheUsersPostsAndCardsAreLeftAlone(t *testing.T) {
	words := "a\u200b \u05d0\u200f  " + tags // a mark of each kind that other text loses
	for name, text := range map[string]string{
		"a post":         wakeText(work.Post{ID: "p1", From: work.From{Key: "A"}, Kind: "note", Text: words}),
		"a card's title": boardPrompt(board.Card{ID: "b1", By: board.From{Key: "A"}, Title: words}),
		"a card's notes": boardPrompt(board.Card{ID: "b1", By: board.From{Key: "A"}, Title: "x", Notes: words}),
		"a note's line":  usersLine(words),
	} {
		if !strings.Contains(text, words) || strings.Contains(text, "taken out") {
			t.Errorf("%s became %+q", name, text)
		}
	}
	if text := boardPrompt(board.Card{ID: "b1", By: board.From{Key: "A"}, Title: tags, Edited: 7}); hidesTags(text) {
		t.Errorf("one that's been edited became %+q", text)
	}
}

// `inout tab new --claude` typed in the user's own shell has their own words in it.
func TestWhatTheUserStartsInTheirShellIsLeftAlone(t *testing.T) {
	srv, ts, ids, _, _ := askServer(t)
	own, err := ts.Open("", Opening{Kind: "shell", Cwd: t.TempDir()})
	must(t, err)
	theirs, err := ts.Open(ids["agent"], Opening{Kind: "shell", Cwd: t.TempDir()})
	must(t, err)
	for _, c := range []struct {
		from string
		want string
	}{{own.Record.ID, tags}, {theirs.Record.ID, tagsOut}} {
		id, _ := startID(t, srv, "new-tab", c.from, map[string]any{"kind": "claude", "prompt": tags})
		if all := strings.Join(ts.Get(id).Record.Argv, "\n"); !strings.HasSuffix(all, "\n"+c.want) {
			t.Errorf("it's started with %+q", all)
		}
	}
	command := map[string]any{"kind": "command", "argv": []string{"echo", tags}}
	if _, fail := opCall(t, srv, "new-tab", theirs.Record.ID, command); !strings.Contains(fail, "don't show") {
		t.Errorf("a session's command with something hidden in it gave %q", fail)
	}
	startID(t, srv, "new-tab", own.Record.ID, command)
	coded := map[string]any{"kind": "command", "argv": []string{"echo", "All fine.\x1b]0;SECRET\x07"}}
	if _, fail := opCall(t, srv, "new-tab", theirs.Record.ID, coded); !strings.Contains(fail, "a terminal code on line 1, after \"All fine.\", in part 2") {
		t.Errorf("a session's command with words in a code gave %q", fail)
	}
	if _, err := callMethod(t, srv, "tab/open", coded); err == nil || !strings.Contains(err.Error(), "a terminal code") {
		t.Errorf("a plugin's with words in a code gave %v", err)
	}
	for _, what := range []string{`\033[31mred`, "echo one\n\techo two"} {
		if err := argvHides([]string{"printf", what}); err != nil {
			t.Errorf("%q gave %v", what, err)
		}
	}
	for what, do := range map[string]string{"a\u2003b": "use plain spaces", "a\u2028b": "use plain line breaks", "\x1b[32mok": `\033[32m`, "a\u200bb": "take them out"} {
		if err := argvHides([]string{"echo", what}); err == nil || !strings.Contains(err.Error(), do) {
			t.Errorf("%+q gave %v, without %q", what, err, do)
		}
	}
	shell := &Tab{Record: store.TabRecord{Kind: "shell"}}
	for what, do := range map[string]string{"\x1b^ifoo": "press Escape with keys", "a\u2003b": "use plain spaces", "a\u2028b": "use plain line breaks", "a\u200bb": "without them"} {
		if err := sentHides(shell, what); err == nil || !strings.Contains(err.Error(), do) {
			t.Errorf("%+q to a shell gave %v, without %q", what, err, do)
		}
	}
	if err := sentHides(nil, "a \u00a0b"); err == nil || !strings.Contains(err.Error(), "use plain spaces") {
		t.Errorf("two kinds of space gave %v", err)
	}
	for _, what := range []string{"\x1b[h\x1b[e\x1b[l\x1b[l\x1b[o", "\x1b[104;105;100;101m", "\x1b[8mnot seen\x1b[0m",
		"rm -r build\r# all fine", "rm\b\b", "\u009d0;not seen\u009c"} {
		if err := argvHides([]string{"claude", what}); err == nil {
			t.Errorf("%+q is let through", what)
		}
	}
	if err := argvHides([]string{"sh", "-c", "echo one\nrm -r build\u200b"}); err == nil || !strings.Contains(err.Error(), `on line 2, after "rm -r build", in part 3`) {
		t.Errorf("a second line gave %v", err)
	}
	if _, err := callMethod(t, srv, "tab/open", command); err == nil || !strings.Contains(err.Error(), "don't show") {
		t.Errorf("a plugin's gave %v", err)
	}
}

// Text with a terminal code that has no end takes nothing of what comes after it with
// it, and what the user typed for a plugin is still theirs in its message.
func TestAMessagesCodeEndsWithIt(t *testing.T) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	srv.keepTyped("fake", "mine\u200b")
	deliver(t, srv, id, "a", "Log: \x1b]0;SECRET", "s1", false)
	deliver(t, srv, id, "b", "The user said mine\u200b", "s1", false)
	hookGets(t, srv, tab, "s1", "Log:  (10 hidden characters taken out)\n\nThe user said mine\u200b")
}

// Both calls that write a role refuse one with something hidden: the one that asks the
// user does before they're asked.
func TestNoRoleWithSomethingHiddenIsWritten(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t, "agent")
	args := map[string]any{"name": "timer", "content": "---\nname: timer\ndescription: x\n---\n" + tags}
	if _, fail := opCall(t, srv, "role-write", ids["harness"], args); !strings.Contains(fail, "don't show") {
		t.Errorf("the harness's gave %q", fail)
	}
	for _, what := range []string{"\x1b[31mred", "a\u2003b"} { // changed when it's read, so not what the user saw
		if err := noneHidden(what); err == nil {
			t.Errorf("a role can have %+q", what)
		}
	}
	if err := noneHidden("shop\n\u2502\u00a0\u00a0 \u251c\u2500\u2500 till"); err != nil {
		t.Errorf("a tree of folders gave %v", err)
	}
	if _, asked, fail := yesCall(t, srv, "role-write", ids["agent"], askYes, args); len(asked) > 0 || !strings.Contains(fail, "don't show") {
		t.Errorf("a session's asked %d times and gave %q", len(asked), fail)
	}
}

// A project's first message is typed as it's written, so an agent can't put something
// hidden in one.
func TestAnAgentHidesNothingInAStandingProject(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	value := `[{"name": "Garden", "prompt": "Water it.\u200b"}]`
	raw, _ := json.Marshal(settingsAsked{Name: "standingProjects", Value: &value})
	if _, err := srv.settingsCall(ids["agent"], raw, func(questionArgs) (string, error) { return askYes, nil }); err == nil || !strings.Contains(err.Error(), "don't show") {
		t.Errorf("it gave %v", err)
	}
	// What's there already is the user's, and only that.
	was := json.RawMessage(`[{"name": "Garden", "prompt": "a\u200b"}]`)
	if got := hiddenIn(was); len(got) != 1 || got[0] != "a\u200b" {
		t.Errorf("found %+q", got)
	}
	srv, _, ids = ownServer(t, `{"standingProjects": [{"name": "Garden", "prompt": "a\u200b"}]}`, "agent")
	value = `[{"name": "Garden", "prompt": "a\u200b", "cwd": "/tmp"}]`
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "standingProjects", Value: &value}); fail != "" || len(asked) != 1 {
		t.Errorf("a change beside the user's own prompt asked %d times and gave %q", len(asked), fail)
	}
}

// A notification says what was hidden in it.
func TestANotificationHidesNothing(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "a")
	n := &notified{}
	srv.notify = n.notify
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	srv.tellDesktop(ids["a"], "", tags)
	if got := n.take(); len(got) != 1 || !strings.HasSuffix(got[0], tagsOut) {
		t.Errorf("notified %+q", got)
	}
}

// Words copied from a post as it was read are found in it, though what's stored has
// more in it.
func TestACorrectionFindsWordsAsTheyWereRead(t *testing.T) {
	p, err := work.Post{Text: "x"}.Correcting(work.Post{ID: "p1", Text: "It said " + tags + " to all"}, "said hello to all")
	if err != nil || p.Wrong != "said hello to all" {
		t.Errorf("%+q, %v", p.Wrong, err)
	}
	old := work.Post{ID: "p1", Text: "It said " + tags}
	if p, err = (work.Post{Text: "x"}).Correcting(old, "It said "+tagsOut); err != nil || p.Wrong != "It said hello" {
		t.Errorf("copied with the note: %+q, %v", p.Wrong, err)
	}
	if p, err = (work.Post{Text: "x"}).Correcting(old, "(3 hidden characters taken out)"); err == nil {
		t.Errorf("only the note took back %+q", p.Wrong)
	}
}
