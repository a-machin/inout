package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	inoutclient "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/term"
)

// boxClaude is a claude with a prompt box: the file box, which ctrl+g gives
// to $VISUAL as Claude Code does. With deaf there it ignores ctrl+g; with
// late, it waits for go first. Every other key it gets lands in keys.
const boxClaude = `#!/bin/sh
cd "$(dirname "$0")"
stty raw -echo
echo $$ > pid
while :; do
	c=$(dd bs=1 count=1 2>/dev/null | od -An -tx1 | tr -d ' \n')
	if [ "$c" != 07 ]; then echo "$c" >> keys; continue; fi
	[ -e deaf ] && continue
	if [ -e late ]; then while [ ! -e go ]; do sleep 0.05; done; fi
	name=claude-prompt-1-2.md
	[ -e plan ] && name=plan.md
	cp box "$name"
	$VISUAL "$name" && cp "$name" box
	echo x >> edits
done
`

type box struct {
	*testClient
	dir, tab, logs string
}

func (b *box) put(name, text string) {
	b.t.Helper()
	if err := os.WriteFile(filepath.Join(b.dir, name), []byte(text), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *box) get(name string) string {
	text, _ := os.ReadFile(filepath.Join(b.dir, name))
	return string(text)
}

func (b *box) improve(id string, i protocol.Improve) {
	b.t.Helper()
	b.send(protocol.Message{Type: protocol.TypeImprove, ID: id, Tab: b.tab, Improve: &i})
}

func (b *box) answer(id string) protocol.Improve {
	b.t.Helper()
	m := b.next("an answer to "+id, func(m protocol.Message) bool { return m.Type == protocol.TypeImprove && m.ID == id })
	if m.Tab != b.tab || m.Improve == nil {
		b.t.Fatalf("answered %+v", m)
	}
	return *m.Improve
}

// boxed is a window on a server with a claude that has draft in its box, and
// a model that answers with brief.
func boxed(t *testing.T, draft, brief string) *box {
	t.Helper()
	state := setup(t)
	dir := filepath.Join(state, "box")
	os.MkdirAll(dir, 0o700)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.MkdirAll(filepath.Join(home, ".claude"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("Write like the user."), 0o600)
	editor := filepath.Join(dir, "ed")
	os.WriteFile(editor, []byte("#!/bin/sh\necho \"$*\" >> '"+dir+"/opened'\n"), 0o755)
	t.Setenv("VISUAL", editor)
	os.WriteFile(filepath.Join(dir, "claude"), []byte(boxClaude), 0o755)

	model, err := filepath.Abs("../builtin/notes/record/testdata/fakeclaude.sh")
	if err != nil {
		t.Fatal(err)
	}
	logs := t.TempDir()
	reply, _ := json.Marshal(map[string]any{"result": "", "structured_output": map[string]any{"brief": brief}})
	for k, v := range map[string]string{"FAKE_DIR": logs, "FAKE_REPLY": string(reply), "FAKE_EXIT": "", "FAKE_SLEEP": "", "FAKE_STDERR": ""} {
		t.Setenv(k, v)
	}
	set := testSettings
	raw, _ := json.Marshal(map[string]any{"claude": model, "record": false})
	set.Plugins = map[string]json.RawMessage{"notes": raw}

	b := &box{dir: dir, logs: logs}
	b.testClient = startBox(t, state, set)
	b.put("box", draft)
	b.tab = b.newTab("command", filepath.Join(dir, "claude"))
	b.show(b.tab, 80, 24, b.tab)
	eventually(t, 10*time.Second, "the claude to start", func() bool { return strings.TrimSpace(b.get("pid")) != "" })
	pid, _ := strconv.Atoi(strings.TrimSpace(b.get("pid")))
	hook := map[string]any{"pid": pid, "event": claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir}}
	callsFrom(t, pid)
	if err := inoutclient.Call(context.Background(), "hook", b.tab, hook, nil); err != nil {
		t.Fatal(err)
	}
	return b
}

func startBox(t *testing.T, state string, set settings.Settings) *testClient {
	runServerWith(t, state, set)
	c := dial(t)
	c.hello()
	return c
}

func shorten(t *testing.T, d *time.Duration, to time.Duration) {
	old := *d
	*d = to
	t.Cleanup(func() { *d = old })
}

func TestImproveADraftAndTakeIt(t *testing.T) {
	draft := "fix the flaky login test\n\n  it's \"odd\" 🍉 "
	b := boxed(t, draft, "Fix the flaky login test. (Question: which one?)")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveStart})
	if got := b.answer("i1"); got.State != protocol.ImproveDraft || got.Draft != draft {
		t.Fatalf("first %+v", got)
	}
	got := b.answer("i1")
	if got.State != protocol.ImproveBrief || got.Brief != "Fix the flaky login test. (Question: which one?)" || got.Draft != draft {
		t.Fatalf("then %+v", got)
	}
	if b.get("box") != draft {
		t.Fatalf("the box changed before it was taken: %q", b.get("box"))
	}
	in, _ := os.ReadFile(filepath.Join(b.logs, "stdin"))
	if !strings.Contains(string(in), "Write like the user.") || !strings.Contains(string(in), draft) {
		t.Errorf("the model was given:\n%s", in)
	}
	argv, _ := os.ReadFile(filepath.Join(b.logs, "argv"))
	if !strings.Contains(string(argv), "--model\x00sonnet\x00") {
		t.Errorf("ran %q", argv)
	}

	b.improve("i1", protocol.Improve{Do: protocol.ImproveTake, Draft: draft, Brief: got.Brief})
	if a := b.answer("i1"); a.State != protocol.ImproveTaken {
		t.Fatalf("taking: %+v", a)
	}
	if b.get("box") != got.Brief {
		t.Fatalf("the box has %q", b.get("box"))
	}
	if b.get("keys") != "" || b.get("opened") != "" {
		t.Errorf("keys %q reached Claude, and A's editor opened with %q", b.get("keys"), b.get("opened"))
	}

	// A's own ctrl+g still opens A's editor.
	b.typeText(b.tab, "\a")
	eventually(t, 10*time.Second, "A's editor", func() bool { return strings.Contains(b.get("opened"), "claude-prompt-1-2.md") })
}

func TestTakingLeavesAChangedDraft(t *testing.T) {
	b := boxed(t, "one", "x")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveTake, Draft: "another", Brief: "brief"})
	if a := b.answer("i1"); a.State != protocol.ImproveFailed || a.Error != errDraftChanged.Error() {
		t.Fatalf("%+v", a)
	}
	b.improve("i2", protocol.Improve{Do: protocol.ImproveTake, Draft: "one", Brief: " "})
	if a := b.answer("i2"); a.State != protocol.ImproveFailed {
		t.Fatalf("an empty brief: %+v", a)
	}
	if b.get("box") != "one" {
		t.Fatalf("the box has %q", b.get("box"))
	}
}

func TestImproveWithNoDraftToRead(t *testing.T) {
	b := boxed(t, " \n", "x")
	b.improve("empty", protocol.Improve{Do: protocol.ImproveStart})
	if a := b.answer("empty"); a.State != protocol.ImproveFailed || !strings.Contains(a.Error, "no draft") {
		t.Errorf("empty: %+v", a)
	}
	b.put("box", "a plan")
	b.put("plan", "")
	b.improve("plan", protocol.Improve{Do: protocol.ImproveStart})
	if a := b.answer("plan"); a.Error != errDraftNoBox.Error() {
		t.Errorf("a plan: %+v", a)
	}
	os.Remove(filepath.Join(b.dir, "plan"))
	if b.get("opened") != "" {
		t.Error("A's editor opened")
	}

	shorten(t, &draftOpens, 300*time.Millisecond)
	b.put("deaf", "")
	b.improve("deaf", protocol.Improve{Do: protocol.ImproveStart})
	if a := b.answer("deaf"); a.Error != errDraftSilent.Error() {
		t.Errorf("deaf: %+v", a)
	}

	// A tab that isn't a claude InOut set up.
	other := b.newTab("command", "sleep", "60")
	b.send(protocol.Message{Type: protocol.TypeImprove, ID: "old", Tab: other, Improve: &protocol.Improve{Do: protocol.ImproveStart}})
	m := b.next("an answer", func(m protocol.Message) bool { return m.ID == "old" })
	if m.Improve == nil || m.Improve.Error != errDraftOld.Error() {
		t.Errorf("another program: %+v", m)
	}
}

// What's typed while Claude's editor runs, in any window, reaches Claude once
// the brief is in its box, in order and not before.
func TestTypingWaitsForTheSwap(t *testing.T) {
	b := boxed(t, "one", "x")
	b.put("late", "")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveTake, Draft: "one", Brief: "brief"})
	time.Sleep(300 * time.Millisecond)
	b.typeText(b.tab, "ab")
	time.Sleep(300 * time.Millisecond)
	b.put("go", "")
	if a := b.answer("i1"); a.State != protocol.ImproveTaken || b.get("box") != "brief" {
		t.Fatalf("%+v, the box has %q", a, b.get("box"))
	}
	eventually(t, 10*time.Second, "the typing", func() bool { return b.get("keys") == "61\n62\n" })
}

func TestImproveRefusesAVeryLongDraft(t *testing.T) {
	long := strings.Repeat("word ", draftMax/2)
	b := boxed(t, long, "x")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveStart})
	if a := b.answer("i1"); a.Error != errDraftLong.Error() || b.get("box") != long || b.get("opened") != "" {
		t.Fatalf("%q", a.Error)
	}
}

// Stopped before Claude has run its editor: nothing is answered, and the
// editor, when it comes, neither changes the box nor opens A's.
func TestImproveStoppedWhileReading(t *testing.T) {
	b := boxed(t, "one", "x")
	b.put("late", "")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveStart})
	time.Sleep(300 * time.Millisecond)
	b.improve("i1", protocol.Improve{Do: protocol.ImproveStop})
	time.Sleep(200 * time.Millisecond)
	b.put("go", "")
	eventually(t, 10*time.Second, "the editor to close", func() bool { return b.get("edits") == "x\n" })
	if b.get("box") != "one" || b.get("opened") != "" {
		t.Fatalf("the box has %q, A's editor %q", b.get("box"), b.get("opened"))
	}
	b.none("an answer", 200*time.Millisecond, isType(protocol.TypeImprove))
	b.improve("i2", protocol.Improve{Do: protocol.ImproveStart})
	if a := b.answer("i2"); a.State != protocol.ImproveDraft || a.Draft != "one" {
		t.Fatalf("again: %+v", a)
	}
}

func TestImproveStoppedWhileWriting(t *testing.T) {
	b := boxed(t, "one", "x")
	t.Setenv("FAKE_SLEEP", "30")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveStart})
	b.answer("i1")
	eventually(t, 10*time.Second, "the model to start", func() bool { _, err := os.Stat(filepath.Join(b.logs, "env")); return err == nil })
	b.improve("i1", protocol.Improve{Do: protocol.ImproveStop})
	b.none("an answer", 500*time.Millisecond, isType(protocol.TypeImprove))
	if b.get("box") != "one" {
		t.Fatalf("the box has %q", b.get("box"))
	}
}

func TestImproveSaysWhyTheModelFailed(t *testing.T) {
	b := boxed(t, "one", "x")
	t.Setenv("FAKE_EXIT", "1")
	t.Setenv("FAKE_STDERR", "not logged in")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveStart})
	b.answer("i1")
	if a := b.answer("i1"); a.State != protocol.ImproveFailed || !strings.Contains(a.Error, "not logged in") {
		t.Fatalf("%+v", a)
	}
}

// Presses given up on each open one editor later, and only the one after
// those is A's.
func TestLateEditorsAreNeverAs(t *testing.T) {
	now := time.Now()
	s := &Server{drafts: map[string]*draftSwap{}, clock: func() time.Time { return now }}
	text := "brief"
	box := draftOpened{text: "brief"}
	s.drafts["t"] = &draftSwap{quitAt: now, owed: 1}
	if mine, _ := s.draftOpen("t", draftOpened{err: errDraftNoBox}); mine {
		t.Error("another program's editor was taken")
	}
	for i, want := range []bool{true, true, false} {
		if mine, put := s.draftOpen("t", box); mine != want || put != nil {
			t.Errorf("editor %d: %v, %v", i+1, mine, put)
		}
	}
	d := &draftSwap{was: &text, now: &text, owed: 1, opened: make(chan draftOpened, 1), over: make(chan struct{})}
	s.drafts["t"] = d
	if mine, put := s.draftOpen("t", box); !mine || put == nil {
		t.Error("the swap wasn't given its brief")
	}
	s.draftDone("t", d)
	for i, want := range []bool{true, false} {
		if mine, _ := s.draftOpen("t", box); mine != want {
			t.Errorf("after the swap, editor %d: %v", i+1, mine)
		}
	}
	s.drafts["t"] = &draftSwap{quitAt: now}
	now = now.Add(draftLate + time.Second)
	if mine, _ := s.draftOpen("t", box); mine {
		t.Error("an editor long after is A's")
	}
	s.drafts["t"] = &draftSwap{quitAt: now, owed: 2}
	s.ownEditorKey("t")
	if mine, _ := s.draftOpen("t", box); mine {
		t.Error("A pressed ctrl+g, and it wasn't given to A")
	}
	// The editor opens just as the server gives up.
	d = &draftSwap{opened: make(chan draftOpened, 1), over: make(chan struct{})}
	s.drafts["t"] = d
	s.draftOpen("t", box)
	if got, opened := s.giveUp("t", d); !opened || got.text != "brief" {
		t.Errorf("it had opened: %+v, %v", got, opened)
	}
}

func TestShellBox(t *testing.T) {
	rule := strings.Repeat("─", 40)
	for name, c := range map[string]struct {
		rows []string
		want bool
	}{
		"a prompt":           {[]string{"! old", rule, "❯ ls !", rule, "  status"}, false},
		"a shell command":    {[]string{rule, "! ls", rule, "  ! for shell mode"}, true},
		"no box":             {[]string{"! ls"}, false},
		"a named box's rule": {[]string{"──────── name ─", "! ls", rule}, true},
	} {
		var rows []term.Plain
		for _, r := range c.rows {
			rows = append(rows, term.Plain{Text: r})
		}
		if got := shellBox(rows); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// InOut's stand-in for the editor dying, at any point, leaves the draft: the
// box only takes the file of an editor that ended well.
func TestDraftSurvivesTheEditorCrashing(t *testing.T) {
	shorten(t, &draftOpens, 3*time.Second)
	shorten(t, &draftCloses, time.Second)
	b := boxed(t, "my draft", "x")
	script := filepath.Join(filepath.Dir(b.dir), "editor", "ed")
	real, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"before it asks":      "#!/bin/sh\nkill -9 $$\n",
		"once it has written": "#!/bin/sh\n'" + os.Getenv("INOUT_BIN") + "' edit-draft \"$@\"\nkill -9 $$\n",
		"part-way through":    "#!/bin/sh\nprintf 'half a br' > \"$1\"\nkill -9 $$\n",
	} {
		if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		before := b.get("edits")
		b.improve(name, protocol.Improve{Do: protocol.ImproveTake, Draft: "my draft", Brief: "the brief"})
		b.answer(name)
		eventually(t, 10*time.Second, "the editor to end", func() bool { return b.get("edits") != before })
		if got := b.get("box"); got != "my draft" {
			t.Errorf("%s: the box has %q", name, got)
		}
	}
	// And it works again after.
	os.WriteFile(script, real, 0o700)
	b.improve("again", protocol.Improve{Do: protocol.ImproveTake, Draft: "my draft", Brief: "the brief"})
	if a := b.answer("again"); a.State != protocol.ImproveTaken || b.get("box") != "the brief" {
		t.Fatalf("again: %+v, the box has %q", a, b.get("box"))
	}
}

// The server going between pressing the key and the editor asking it: A's own
// editor opens on the draft, as with no InOut, and the draft is untouched.
func TestDraftSurvivesTheServerGoing(t *testing.T) {
	b := boxed(t, "my draft", "x")
	b.put("late", "")
	b.improve("i1", protocol.Improve{Do: protocol.ImproveTake, Draft: "my draft", Brief: "the brief"})
	time.Sleep(300 * time.Millisecond)
	b.send(protocol.Message{Type: protocol.TypeRestart})
	eventually(t, 10*time.Second, "the server to stop", func() bool { return !answers(paths.Socket()) })
	b.put("go", "")
	eventually(t, 20*time.Second, "the editor to close", func() bool { return b.get("edits") == "x\n" })
	if b.get("box") != "my draft" || !strings.Contains(b.get("opened"), "claude-prompt") {
		t.Fatalf("the box has %q, A's editor %q", b.get("box"), b.get("opened"))
	}
}
