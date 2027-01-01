package notes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/asks"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// fakeClaude points the record's runs at record/testdata/fakeclaude.sh,
// answering with reply, and has them start 10 ms after a turn. It returns
// the settings to start the host with, and the folder the fake writes what
// it was given into.
func fakeClaude(t *testing.T, reply string) (map[string]any, string) {
	t.Helper()
	script, err := filepath.Abs("record/testdata/fakeclaude.sh")
	if err != nil {
		t.Fatal(err)
	}
	logs := t.TempDir()
	t.Setenv("FAKE_DIR", logs)
	t.Setenv("FAKE_REPLY", reply)
	t.Setenv("FAKE_EXIT", "")
	t.Setenv("FAKE_SLEEP", "")
	t.Setenv("FAKE_STDERR", "")
	old := settle
	settle = 10 * time.Millisecond
	t.Cleanup(func() { settle = old })
	return map[string]any{"claude": script}, logs
}

// dossier is the fake claude's reply with fields as the record.
func dossier(t *testing.T, fields map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"result": "", "structured_output": fields})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// transcript is a transcript with a turn in it.
func transcript(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("record/testdata/latest.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// stop tells Main a turn of tab's Claude ended, in the tab's own Claude
// unless float is given.
func (h *fakeHost) stop(tab, cwd, float string) {
	params := map[string]any{"tab": tab, "session": "s1", "cwd": cwd, "transcriptPath": transcript(h.t)}
	if float != "" {
		params["float"] = float
	}
	h.notify("claude/stop", params)
}

// prompt tells Main a prompt was sent to tab's Claude, in the tab's own Claude
// unless float is given.
func (h *fakeHost) prompt(tab, text, float string) {
	params := map[string]any{"tab": tab, "session": "s1", "transcriptPath": transcript(h.t), "prompt": text}
	if float != "" {
		params["float"] = float
	}
	h.notify("claude/userPromptSubmit", params)
}

// recordTitle is the title in the .claude.json beside the note, or "".
func recordTitle(project, note string) string {
	b, err := os.ReadFile(filepath.Join(notesDir(project), note+".claude.json"))
	if err != nil {
		return ""
	}
	var d struct {
		Title string `json:"title"`
	}
	json.Unmarshal(b, &d)
	return d.Title
}

// rowDetail waits for the picker's row of a note to have detail.
func (h *fakeHost) rowDetail(what, detail string) {
	h.t.Helper()
	eventually(h.t, what, func() bool {
		for _, r := range h.lastRows() {
			if d, _ := r["detail"].(string); strings.HasPrefix(d, detail) {
				return true
			}
		}
		return false
	})
}

func noteOf(h *fakeHost, i int) string {
	var note string
	h.setTabs(func(tabs []fakeTab) { note = tabs[i].Note })
	return note
}

func TestStopRunsRecord(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Fix the deploy", "summary": "Deploys failing", "mark": "done", "for_you": ""}))
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "deploy", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "")
	h.wait("t1's notes", "tab/notes", func(p map[string]any) bool { return p["tab"] == "t1" })
	h.rowDetail("the picker to show Claude's title", "Fix the deploy")
	note := noteOf(h, 0)
	if got := recordTitle(project, note); got != "Fix the deploy" {
		t.Fatalf(".claude.json's title %q", got)
	}
	md, err := os.ReadFile(filepath.Join(notesDir(project), note+".claude.md"))
	if err != nil || !strings.HasPrefix(string(md), "Fix the deploy\nDeploys failing\n") {
		t.Fatalf(".claude.md %q (%v)", md, err)
	}
	if text, style, _ := h.decorated("t1", "tab.label"); text != "done" || style != "done" {
		t.Fatalf("label %q %q", text, style)
	}
	// Run in the tab's folder with the default model.
	env, _ := os.ReadFile(filepath.Join(logs, "env"))
	real, _ := filepath.EvalSymlinks(project)
	if !strings.Contains(string(env), "PWD=["+real+"]") {
		t.Errorf("claude ran with %s", env)
	}
	argv, _ := os.ReadFile(filepath.Join(logs, "argv"))
	if !strings.Contains(string(argv), "--model\x00haiku\x00") {
		t.Errorf("argv %q", argv)
	}
	if h.count("tab/flag", nil) != 0 || h.count("strip/say", nil) != 0 {
		t.Error("a record with nothing for A flagged or said something")
	}
}

func TestStopFromFloatIgnored(t *testing.T) {
	project := t.TempDir()
	settings, _ := fakeClaude(t, dossier(t, map[string]any{"title": "Main session", "mark": "review"}))
	h := startHostWith(t, settings,
		fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project},
		fakeTab{ID: "t2", Name: "two", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "f1")
	// t2's own Claude runs after it, so t1's would have by then.
	h.stop("t2", project, "")
	h.rowDetail("t2's record", "Main session")
	time.Sleep(50 * time.Millisecond)
	if h.count("tab/notes", func(p map[string]any) bool { return p["tab"] == "t1" }) != 0 || noteOf(h, 0) != "" {
		t.Fatal("a Claude in the floating terminal gave its tab a note")
	}
	if _, _, ok := h.decorated("t1", "tab.label"); ok {
		t.Fatal("a Claude in the floating terminal labelled its tab")
	}
}

func TestRecordOffSkips(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Back on", "mark": "done"}))
	settings["record"] = false
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "")
	time.Sleep(200 * time.Millisecond)
	if h.count("tab/notes", nil) != 0 {
		t.Fatal("a turn with the record off made notes")
	}
	if _, err := os.Stat(filepath.Join(logs, "argv")); err == nil {
		t.Fatal("claude ran with the record off")
	}

	// Turned on, with sonnet, on the settings page: the next turn runs.
	on := map[string]any{"record": true, "model": "sonnet", "claude": settings["claude"]}
	h.notify("settings/changed", map[string]any{"settings": on})
	h.stop("t1", project, "")
	h.rowDetail("the record", "Back on")
	argv, _ := os.ReadFile(filepath.Join(logs, "argv"))
	if !strings.Contains(string(argv), "--model\x00sonnet\x00") {
		t.Errorf("argv %q", argv)
	}
}

func TestLabelFromMark(t *testing.T) {
	project := t.TempDir()
	settings, _ := fakeClaude(t, "")
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	labels := func() int {
		return h.count("tab/decorate", func(p map[string]any) bool { return p["slot"] == "tab.label" })
	}
	for i, c := range []struct{ mark, text, style string }{
		{"done", "done", "done"},
		{"review", "review", "accent"},
		{"blocked", "blocked", "needs-you"},
		{"parked", "parked", "muted"},
		{"none", "", ""},
		{"parked", "parked", "muted"},
		// A mark Claude didn't give, or one it doesn't have, leaves the label.
		{"", "parked", "muted"},
		{"stuck", "parked", "muted"},
	} {
		before := labels()
		title := "Turn " + string(rune('a'+i))
		t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": title, "mark": c.mark}))
		h.stop("t1", project, "")
		h.rowDetail("the record of "+title, title)
		text, style, _ := h.decorated("t1", "tab.label")
		if text != c.text || style != c.style {
			t.Errorf("mark %q: label %q %q, want %q %q", c.mark, text, style, c.text, c.style)
		}
		if (c.mark == "" || c.mark == "stuck") && labels() != before {
			t.Errorf("mark %q set the label again", c.mark)
		}
	}
}

func TestFlagWhenForYou(t *testing.T) {
	project := t.TempDir()
	long := strings.Repeat("é", 250)
	settings, _ := fakeClaude(t, dossier(t, map[string]any{"title": "First", "for_you": "  PR note held\n   for your OK  "}))
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "")
	h.wait("the flag", "tab/flag", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["text"] == "PR note held for your OK"
	})

	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": "Second", "for_you": long}))
	h.stop("t1", project, "")
	h.wait("the long flag, cut", "tab/flag", func(p map[string]any) bool {
		return p["text"] == strings.Repeat("é", 199)+"…"
	})

	// Nothing for A: no flag.
	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": "Third", "for_you": " \n "}))
	h.stop("t1", project, "")
	h.rowDetail("the third record", "Third")
	// Told to answer "" for nothing, the model sometimes gives the quotes too.
	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": "Fourth", "for_you": `""`}))
	h.stop("t1", project, "")
	h.rowDetail("the fourth record", "Fourth")
	if n := h.count("tab/flag", nil); n != 2 {
		t.Fatalf("%d flags", n)
	}
}

func TestNoFlagWhenAlreadyFlagged(t *testing.T) {
	project := t.TempDir()
	settings, _ := fakeClaude(t, dossier(t, map[string]any{"title": "Held", "for_you": "Needs your OK"}))
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project, Look: "Claude flagged it itself"})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "")
	h.rowDetail("the record", "Held")
	if h.count("tab/flag", nil) != 0 {
		t.Fatal("a tab Claude flagged itself was flagged again")
	}
}

// What the session asked in its reply is on its row already.
func TestNoFlagWhenItAskedInItsReply(t *testing.T) {
	project := t.TempDir()
	settings, _ := fakeClaude(t, dossier(t, map[string]any{"title": "Held", "for_you": "Needs your OK"}))
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project, Asked: "Shall I push?"})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "")
	h.rowDetail("the record", "Held")
	if h.count("tab/flag", nil) != 0 {
		t.Fatal("a session that asked in its reply was flagged as well")
	}
}

func TestNoFlagSameLineTwice(t *testing.T) {
	project := t.TempDir()
	settings, _ := fakeClaude(t, dossier(t, map[string]any{"title": "One", "for_you": "Needs your OK"}))
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "")
	h.wait("the flag", "tab/flag", nil)
	// A looked, and the next turn's line is the same: no flag.
	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": "Two", "for_you": "Needs your OK"}))
	h.stop("t1", project, "")
	h.rowDetail("the second record", "Two")
	if n := h.count("tab/flag", nil); n != 1 {
		t.Fatalf("the same line flagged %d times", n)
	}
	// Another line is.
	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": "Three", "for_you": "Sign in, please"}))
	h.stop("t1", project, "")
	h.wait("the new line's flag", "tab/flag", func(p map[string]any) bool { return p["text"] == "Sign in, please" })
}

// saysNext makes the next record one with title that asks question.
func saysNext(t *testing.T, title, question string) {
	t.Helper()
	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": title, "for_you": question}))
}

func TestTheSameQuestionAskedAgainFlagsAgain(t *testing.T) {
	project := t.TempDir()
	settings, _ := fakeClaude(t, "")
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)
	flags := func(what string, want int) {
		t.Helper()
		if n := h.count("tab/flag", nil); n != want {
			t.Fatalf("%d flags %s, want %d", n, what, want)
		}
	}

	saysNext(t, "One", "Shall I push?")
	h.stop("t1", project, "")
	h.rowDetail("the first record", "One")
	flags("for the question", 1)

	// The turn's record made again.
	saysNext(t, "One again", "Shall I push?")
	h.stop("t1", project, "")
	h.rowDetail("the first turn's second record", "One again")
	flags("with the turn's record made twice", 1)

	// A turn begun by something other than the user.
	for i, prompt := range []string{
		"", // Claude's own, as when something in the background is done
		"<task-notification>\n<task-id>b1</task-id>", "Another Claude session sent a message:\nhello",
		"<cross-session-message from=\"x\">hello</cross-session-message>",
	} {
		h.prompt("t1", prompt, "")
		title := "Notice " + string(rune('a'+i))
		saysNext(t, title, "Shall I push?")
		h.stop("t1", project, "")
		h.rowDetail("the record after a notice", title)
		flags("after "+prompt, 1)
	}
	// Nor is what's asked in the tab's floating terminal.
	h.prompt("t1", "what is this?", "f1")
	saysNext(t, "Float", "Shall I push?")
	h.stop("t1", project, "")
	h.rowDetail("the record after the float's prompt", "Float")
	flags("after a prompt in the float", 1)

	// The user answers, and the last turn's record is made again before the
	// new turn has ended.
	h.prompt("t1", "not yet", "")
	saysNext(t, "Refreshed", "Shall I push?")
	h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t1", "window": "w1"})
	h.rowDetail("the refreshed record", "Refreshed")
	flags("for the old turn, with a new one going", 1)

	saysNext(t, "Two", "Shall I push?")
	h.stop("t1", project, "")
	h.rowDetail("the second turn's record", "Two")
	flags("once it's asked again", 2)
	saysNext(t, "Two again", "Shall I push?")
	h.stop("t1", project, "")
	h.rowDetail("the second turn's second record", "Two again")
	flags("with the second turn's record made twice", 2)
}

func TestLabelsBackAfterRestart(t *testing.T) {
	project := t.TempDir()
	now := time.Now()
	for id, record := range map[string]string{
		"20261201-aaaa": `{"title":"Waiting on A","mark":"review"}`,
		"20261201-bbbb": `{"title":"half`,
		"20261201-cccc": `{"title":["older shape"],"mark":7}`,
		"20261201-dddd": `{"title":"Nothing","mark":"none"}`,
		"20261201-eeee": `{"tasks":"not a list","mark":"blocked"}`,
	} {
		path := writeNote(t, project, id, "# Note\n\ntext\n", now)
		os.WriteFile(strings.TrimSuffix(path, ".md")+".claude.json", []byte(record), 0o644)
	}
	h := startHost(t,
		fakeTab{ID: "t1", Name: "review", Project: project, Note: "20261201-aaaa"},
		fakeTab{ID: "t2", Name: "broken", Project: project, Note: "20261201-bbbb"},
		fakeTab{ID: "t3", Name: "wrong type", Project: project, Note: "20261201-cccc"},
		fakeTab{ID: "t4", Name: "none", Project: project, Note: "20261201-dddd"},
		fakeTab{ID: "t5", Name: "old tasks", Project: project, Note: "20261201-eeee"},
		fakeTab{ID: "t6", Name: "no note", Project: project})
	// The labels are put back before the picker's rows are sent.
	h.wait("the picker's rows", "list/set", nil)
	for tab, want := range map[string][2]string{"t1": {"review", "accent"}, "t5": {"blocked", "needs-you"}} {
		if text, style, _ := h.decorated(tab, "tab.label"); text != want[0] || style != want[1] {
			t.Errorf("%s's label %q %q, want %q", tab, text, style, want)
		}
	}
	for _, tab := range []string{"t2", "t3", "t4", "t6"} {
		if _, _, ok := h.decorated(tab, "tab.label"); ok {
			t.Errorf("%s was labelled", tab)
		}
	}
}

func TestFailedRunShowsNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
	}{
		{"failing", map[string]string{"FAKE_EXIT": "1", "FAKE_STDERR": "out of credit"}},
		{"junk", map[string]string{"FAKE_REPLY": "not json at all"}},
		{"an error reply", map[string]string{"FAKE_REPLY": `{"is_error":true,"result":"overloaded"}`}},
		{"an empty record", map[string]string{"FAKE_REPLY": `{"result":"","structured_output":{}}`}},
		{"hanging", map[string]string{"FAKE_SLEEP": "10"}},
		{"missing", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			project := t.TempDir()
			settings, _ := fakeClaude(t, dossier(t, map[string]any{"title": "New", "mark": "done", "for_you": "Look here"}))
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			if c.name == "missing" {
				settings["claude"] = filepath.Join(project, "no-claude-here")
			}
			old := record.Timeout
			if c.name != "missing" { // a busy computer can take that long to find there's none
				record.Timeout = 300 * time.Millisecond
			}
			t.Cleanup(func() { record.Timeout = old })
			path := writeNote(t, project, "20261201-aaaa", "# Note\n\ntext\n", time.Now())
			base := strings.TrimSuffix(path, ".md")
			os.WriteFile(base+".claude.json", []byte(`{"title":"Old"}`+"\n"), 0o644)
			os.WriteFile(base+".claude.md", []byte("Old\n"), 0o644)

			h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project, Note: "20261201-aaaa"})
			h.wait("the picker's rows", "list/set", nil)
			h.stop("t1", project, "")
			eventually(t, "the failure in the log", func() bool { return strings.Contains(h.logged(), "claude") })
			time.Sleep(50 * time.Millisecond)

			if b, _ := os.ReadFile(base + ".claude.json"); string(b) != `{"title":"Old"}`+"\n" {
				t.Errorf(".claude.json is %q", b)
			}
			if b, _ := os.ReadFile(base + ".claude.md"); string(b) != "Old\n" {
				t.Errorf(".claude.md is %q", b)
			}
			for _, m := range []string{"tab/decorate", "tab/flag", "strip/say", "toast/show"} {
				if h.count(m, func(p map[string]any) bool { return p["slot"] != "tab.badge" }) > 0 {
					t.Errorf("a failed run called %s", m)
				}
			}
			log := h.logged()
			if c.name == "missing" { // where to put it right, and never the path, which can hold anything
				if !strings.Contains(log, `in the notes plugin's "claude" setting`) || strings.Contains(log, "no-claude-here") {
					t.Errorf("the log says %s", log)
				}
			} else if strings.Contains(strings.ToLower(log), "plugin") {
				t.Errorf("the log names a plugin: %s", log)
			}
		})
	}
}

func TestNoWriteWhenTabClosesOrNoteMoves(t *testing.T) {
	for _, c := range []string{"closes", "note moves"} {
		t.Run(c, func(t *testing.T) {
			project := t.TempDir()
			settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Late", "mark": "done", "for_you": "Look"}))
			t.Setenv("FAKE_SLEEP", "0.4")
			writeNote(t, project, "20261201-aaaa", "# Note\n\ntext\n", time.Now())
			h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project, Note: "20261201-aaaa"})
			h.wait("the picker's rows", "list/set", nil)
			h.stop("t1", project, "")
			eventually(t, "claude to start", func() bool { _, err := os.Stat(filepath.Join(logs, "env")); return err == nil })
			if c == "closes" {
				h.setTabs(func(tabs []fakeTab) { tabs[0].ID = "gone" })
				h.notify("tab/closed", map[string]any{"id": "t1"})
			} else {
				h.setTabs(func(tabs []fakeTab) { tabs[0].Note = "20261201-bbbb" })
			}
			time.Sleep(time.Second)
			for _, note := range []string{"20261201-aaaa", "20261201-bbbb"} {
				for _, suffix := range []string{".claude.json", ".claude.md"} {
					if _, err := os.Stat(filepath.Join(notesDir(project), note+suffix)); err == nil {
						t.Errorf("%s%s was written", note, suffix)
					}
				}
			}
			if h.count("tab/flag", nil) != 0 || h.count("tab/decorate", func(p map[string]any) bool { return p["slot"] == "tab.label" }) != 0 {
				t.Error("the tab was labelled or flagged")
			}
		})
	}
}

func TestRefreshRunsNow(t *testing.T) {
	project := t.TempDir()
	settings, _ := fakeClaude(t, dossier(t, map[string]any{"title": "Refreshed", "mark": "review"}))
	t.Setenv("FAKE_SLEEP", "0.2")
	settle = time.Hour // a turn's run would wait; a refresh doesn't
	// No turn heard since the start: the transcript is found from the
	// tab's session, where Claude Code keeps it.
	home := t.TempDir()
	t.Setenv("HOME", home)
	kept := filepath.Join(home, ".claude", "projects", "-work")
	os.MkdirAll(kept, 0o755)
	b, _ := os.ReadFile(transcript(t))
	os.WriteFile(filepath.Join(kept, "sess-1.jsonl"), b, 0o644)
	h := startHostWith(t, settings,
		fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project, Session: "sess-1"},
		fakeTab{ID: "t2", Name: "no claude", Cwd: project, Project: project},
		fakeTab{ID: "t3", Name: "Codex", Kind: "agent", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t1", "window": "w1"})
	h.wait("the strip", "tab/decorate", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["slot"] == "strip" && p["text"] == "Refreshing Claude's record…" && p["style"] == "muted"
	})
	if recordTitle(project, noteOf(h, 0)) != "" {
		t.Fatal("the strip came after the record")
	}
	h.wait("the strip to clear", "tab/decorate", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["slot"] == "strip" && p["text"] == ""
	})
	if got := recordTitle(project, noteOf(h, 0)); got != "Refreshed" {
		t.Fatalf("record %q", got)
	}
	if text, _, _ := h.decorated("t1", "tab.label"); text != "review" {
		t.Fatalf("label %q", text)
	}

	// A tab with no Claude session has nothing to refresh, and says so,
	// as InOut's own actions say why when they can't act.
	h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t2", "window": "w1"})
	h.wait("the strip to say why", "strip/say", func(p map[string]any) bool {
		return p["tab"] == "t2" && p["text"] == "No Claude session to read here yet"
	})
	// One on another agent never will have.
	h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t3", "window": "w1"})
	h.wait("the strip to say why", "strip/say", func(p map[string]any) bool {
		return p["tab"] == "t3" && p["text"] == "Only Claude sessions have a record"
	})
	if h.count("tab/decorate", func(p map[string]any) bool { return p["tab"] == "t2" && p["slot"] == "strip" }) != 0 {
		t.Fatal("a tab without a Claude showed the refreshing line")
	}
}

// Whoever asked for a summary is told when there won't be one: the window has
// said it's coming.
func TestAnAskedSummaryThatFailsSaysSo(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	settings, _ := fakeClaude(t, "")
	t.Setenv("FAKE_EXIT", "1")
	t.Setenv("FAKE_STDERR", "Not logged in")
	t.Setenv("HOME", home)
	kept := filepath.Join(home, ".claude", "projects", "-work")
	os.MkdirAll(kept, 0o755)
	b, _ := os.ReadFile(transcript(t))
	os.WriteFile(filepath.Join(kept, "sess-1.jsonl"), b, 0o644)
	os.WriteFile(filepath.Join(kept, "sess-2.jsonl"), []byte(`{"type":"assistant","message":{}}`+"\n"), 0o644)
	h := startHostWith(t, settings,
		fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project, Session: "sess-1"},
		fakeTab{ID: "t2", Name: "not asked yet", Cwd: project, Project: project, Session: "sess-2"})
	h.wait("the picker's rows", "list/set", nil)
	for tab, want := range map[string]string{
		"t1": "The summary wasn't written: claude failed: Not logged in",
		"t2": "Nothing to summarise yet: this session hasn't been asked anything",
	} {
		h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": tab, "window": "w1"})
		h.wait("the strip to say why", "strip/say", func(p map[string]any) bool { return p["tab"] == tab && p["text"] == want })
	}
}

func TestShutdownDuringRun(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, "")
	// A claude that takes a while, and says which process it is.
	slow := filepath.Join(logs, "slow-claude")
	os.WriteFile(slow, []byte("#!/bin/sh\necho $$ > \""+logs+"/pid.tmp\"\nmv \""+logs+"/pid.tmp\" \""+logs+"/pid\"\nexec sleep 30\n"), 0o755)
	settings["claude"] = slow
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)
	h.stop("t1", project, "")
	var pid int
	eventually(t, "claude to start", func() bool {
		b, err := os.ReadFile(filepath.Join(logs, "pid"))
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	})
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	start := time.Now()
	h.shutdown()
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("shutting down waited %v on the run", d)
	}
	// Ended with the built-in, not left running.
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatal("claude went on running after shutdown")
	}
}

// A turn's run ending just as a refresh is asked for doesn't leave the
// refresh's line in the strip once the refresh is done.
func TestRefreshLineClearsWhenTurnEndsMeanwhile(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Turn", "mark": "done"}))
	t.Setenv("FAKE_SLEEP", "0.3")
	h := startHostWith(t, settings, fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("t1", project, "")
	eventually(t, "the turn's run to start", func() bool { _, err := os.Stat(filepath.Join(logs, "env")); return err == nil })
	t.Setenv("FAKE_SLEEP", "")
	t.Setenv("FAKE_REPLY", dossier(t, map[string]any{"title": "Refreshed", "mark": "review"}))
	// The turn's run ends, and is done with, after the line is shown and
	// before the refresh's run is queued.
	beforeRefresh = func() {
		h.rowDetail("the turn's record", "Turn")
		time.Sleep(100 * time.Millisecond)
	}
	t.Cleanup(func() { beforeRefresh = nil })
	h.notify("command/run", map[string]any{"command": "notes.refresh", "tab": "t1", "window": "w1"})

	h.rowDetail("the refresh's record", "Refreshed")
	eventually(t, "the line to clear", func() bool {
		text, _, ok := h.decorated("t1", "strip")
		return ok && text == ""
	})
	time.Sleep(100 * time.Millisecond)
	if text, _, _ := h.decorated("t1", "strip"); text != "" {
		t.Fatalf("the strip still says %q", text)
	}
}

// Asks keep their answer card with the record off: the setting covers
// ordinary Claude tabs only.
func TestRecordOffStillAnswersAsks(t *testing.T) {
	project := t.TempDir()
	settings, logs := fakeClaude(t, dossier(t, map[string]any{"title": "Sign-in spec", "question": "Q", "answer": "Yes: it merged", "mark": "done"}))
	settings["record"] = false
	data := dataDir(t)
	storeIn(t, data, asks.Ask{Tab: "a1", Session: "s1", Question: "Q", AskedAt: 1, Open: true})
	h := startHostIn(t, data, settings,
		fakeTab{ID: "a1", Name: "Q", Cwd: project, Project: project, Kind: "claude", Mine: true, State: "done"},
		fakeTab{ID: "t1", Name: "one", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	n := h.count("tab/get", nil)
	h.stop("t1", project, "")
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(logs, "argv")); err == nil {
		t.Fatal("claude ran for an ordinary tab with the record off")
	}
	// Nor is InOut asked about a tab that isn't an Ask.
	if got := h.count("tab/get", nil); got != n {
		t.Fatalf("an ordinary tab's turn made %d tab/get calls", got-n)
	}

	h.stop("a1", project, "")
	eventually(t, "the Ask's answer in the strip", func() bool {
		text, _, _ := h.decorated("a1", "strip")
		return text == "Yes: it merged"
	})
	argv, _ := os.ReadFile(filepath.Join(logs, "argv"))
	if !strings.Contains(string(argv), `"answer"`) {
		t.Errorf("claude wasn't given the Ask's schema: %q", argv)
	}
	b, err := os.ReadFile(filepath.Join(notesDir(project), noteOf(h, 0)+".claude.json"))
	if err != nil || !strings.Contains(string(b), "Yes: it merged") {
		t.Fatalf("the answer card %s (%v)", b, err)
	}
}
