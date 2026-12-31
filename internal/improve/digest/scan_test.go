package digest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

var week = now.Add(-7 * 24 * time.Hour)

// events scans b by itself and gives its events of kind k.
func events(t *testing.T, b *transcript, k kind) []event {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, string(b.data()))
	got, err := scan(claude.NewReader(""), source{path: path, session: b.session, subagent: b.side}, week)
	if err != nil {
		t.Fatal(err)
	}
	var out []event
	for _, e := range got.events {
		if e.kind == k {
			out = append(out, e)
		}
	}
	return out
}

func labels(list []event) []string {
	var out []string
	for _, e := range list {
		out = append(out, e.label)
	}
	return out
}

func TestTheUsersWords(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout")
	b.types("first typed").
		add(user([]obj{{"type": "text", "text": "second typed"}, {"type": "image"}})).
		queued("third typed", "prompt").
		types("<system-reminder>zebedee</system-reminder>fourth typed").
		attachment(obj{"type": "queued_command", "prompt": []obj{{"type": "text", "text": "fifth typed"}}}).
		types("<ide_opened_file>The user opened the file /Users/zebedee/x.md in the IDE.</ide_opened_file>\nsixth typed").
		types("<pasted_content id=\"1\">zebedee</pasted_content>").
		types("why does <ide_selection> count as typed").
		types("<my_widget> is broken").
		// None of these are the user's.
		types("<ide_selection>The user selected zebedee</ide_selection>").
		types("<ide_selection>The user selected zebedee").
		types("<ide_opened_file>a</ide_opened_file>\n<ide_selection>The user selected zebedee").
		types("<system-reminder>a</system-reminder><ide_selection>The user selected zebedee").
		types("<some-tag>zebedee</some-tag>").
		add(with(user("meta"), "isMeta", true)).
		add(with(user("side"), "isSidechain", true)).
		add(with(user("synthetic"), "isSynthetic", true)).
		add(with(user("peer"), "origin", obj{"kind": "peer"})).
		add(with(user("task"), "origin", obj{"kind": "task-notification"})).
		add(with(user("odd meta"), "isMeta", "true")).
		add(with(user("odd origin"), "origin", "peer")).
		types("  <task-notification>x</task-notification>").
		types("<command-name>/clear</command-name>").
		types("<local-command-stdout>x</local-command-stdout>").
		types("You are `0D1 Weekly digest`. Read the brief").
		types("New forum post for you from main, status: x").
		types("The user sent you card b3 from the project board. It's now in doing.\n\nDon't use tabs").
		types("Read memory.md in this folder, then wait for the user.").
		types("<system-reminder>only this</system-reminder>").
		queued("x", "task-notification").
		attachment(obj{"type": "queued_command", "prompt": "peer", "commandMode": "prompt", "origin": obj{"kind": "peer"}}).
		attachment(obj{"type": "hook_additional_context", "content": "x"}).
		compacts().
		calls("Read", obj{"file_path": "/x"}).result("no, that's wrong", false).
		interrupted(false)
	var got []string
	for _, e := range events(t, b, typed) {
		got = append(got, e.text)
	}
	want := []string{"first typed", "second typed", "third typed", "fourth typed", "fifth typed", "sixth typed", "<pasted_content id=\"1\">zebedee</pasted_content>",
		"why does <ide_selection> count as typed", "<my_widget> is broken"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestCorrections(t *testing.T) {
	for text, want := range map[string]string{
		"no, this doesn't sound like me":                 "wording",
		"this is far too long, cut it down":              "too long",
		"why did you push that? I didn't ask you to":     "acted without asking",
		"I already told you to use tabs":                 "ignored an instruction",
		"what do you mean? this makes no sense":          "unclear",
		"that's not what I asked for":                    "not what was asked",
		"it still doesn't work":                          "doesn't work",
		"that's wrong, the file isn't there":             "wrong facts",
		"no":                                             "other",
		"no problem, carry on":                           "",
		"don't worry about that one":                     "",
		"great, now add the tests":                       "",
		"that isn't right":                               "wrong facts",
		"this isn't correct":                             "wrong facts",
		"it's broken":                                    "doesn't work",
		"not quite":                                      "other",
		"that's not it":                                  "other",
		"you've missed the second file":                  "other",
		"you've made that up":                            "wrong facts",
		"make it shorter":                                "too long",
		"this doesn't read like me":                      "wording",
		"this reads like AI wrote it":                    "wording",
		"this is confusing":                              "unclear",
		"who told you to push?":                          "acted without asking",
		"where did you get that from?":                   "wrong facts",
		"I meant the other file":                         "not what was asked",
		"hmm no, use tabs":                               "other",
		"that's true, go with option 2":                  "",
		"this is what I wanted, thanks":                  "",
		"thanks so much, that works":                     "",
		"looks good. don't push yet":                     "",
		"please don't forget the changelog":              "",
		"why is there a second table?":                   "",
		"stop here for today, thanks":                    "",
		"not sure, what do you think?":                   "",
		"now commit it":                                  "",
		"no, " + strings.Repeat("a long new brief ", 60): "",
	} {
		b := newTranscript(t, "s", "/work/inout").types("do it").says("done").types(text)
		got := labels(events(t, b, correction))
		if want == "" && len(got) != 0 || want != "" && !slices.Equal(got, []string{want}) {
			t.Errorf("%.60q: got %q, want %q", text, got, want)
		}
	}
	// A second message before a reply can still push back on the last one.
	if got := events(t, newTranscript(t, "s", "/w").types("do it").says("ok").types("hmm").types("no, use tabs"), correction); len(got) != 1 {
		t.Errorf("a second message: %v", got)
	}
	// A reply Claude Code made up isn't Claude's.
	b := newTranscript(t, "s", "/w").add(obj{"type": "assistant", "message": obj{"model": "<synthetic>", "content": "API error"}}).types("no, use tabs")
	if got := events(t, b, correction); len(got) != 0 {
		t.Errorf("after a synthetic reply: %v", got)
	}
	// Nothing to push back on yet.
	if got := events(t, newTranscript(t, "s", "/w").types("no, don't use tabs"), correction); len(got) != 0 {
		t.Errorf("a first message counts as a correction: %v", got)
	}
}

func TestInterruptions(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout").types("do it").
		says("let me").interrupted(false).
		bash("make test").interrupted(true).
		calls("Edit", obj{}).rejected().interrupted(true).
		calls("Write", obj{}).result(rejectedText+" Correction to the text above: this call was stopped while running, not refused before it ran.", true).interrupted(true)
	b.calls("Edit", obj{}).rejected().interrupted(true).types("try the other one").interrupted(false)
	want := []string{"writing a reply", "Bash (make test)", "Write", "starting"}
	if got := labels(events(t, b, interruption)); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := labels(events(t, b, rejection)); !slices.Equal(got, []string{"Edit", "Edit"}) {
		t.Fatalf("rejections %q", got)
	}
}

func TestRejections(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout").
		bash("git push").result("The user doesn't want to proceed with this tool use. The tool use was rejected (eg. x). To tell you how to proceed, the user said:\nask zebedee", true).
		calls("mcp__inout__new_tab", obj{}).result("The user doesn't want to take this action right now. STOP", true).
		calls("Read", obj{}).result("a file that says The user doesn't want to proceed", false)
	want := []string{"Bash (git push)", "mcp__inout__new_tab"}
	if got := labels(events(t, b, rejection)); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := events(t, b, toolError); len(got) != 0 {
		t.Fatalf("rejections counted as errors: %v", got)
	}
}

func TestToolErrors(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout")
	for _, c := range []struct{ tool, text string }{
		{"Edit", "<tool_use_error>File has not been read yet. Read it first before writing to it.</tool_use_error>"},
		{"Edit", "<tool_use_error>File has been modified since read, either by the user or by a linter.</tool_use_error>"},
		{"Edit", "<tool_use_error>String to replace not found in file.\nString: zebedee</tool_use_error>"},
		{"Edit", "<tool_use_error>Found 3 matches of the string to replace, but replace_all is false.</tool_use_error>"},
		{"Read", "<tool_use_error>File does not exist. Did you mean zebedee.md?</tool_use_error>"},
		{"Read", "File content (30000 tokens) exceeds maximum allowed tokens (25000)."},
		{"Read", "<tool_use_error>InputValidationError: Read failed due to the following issue</tool_use_error>"},
		{"WebFetch", "Permission for this action has been denied. Reason: zebedee"},
		{"WebFetch", "PreToolUse:WebFetch hook error: zebedee"},
		{"WebFetch", "Request timed out after 30s"},
		{"WebFetch", "zebedee exploded"},
		{"Read", "<tool_use_error>Cancelled: parallel tool call Bash(x) errored</tool_use_error>"},
	} {
		b.calls(c.tool, obj{}).result(c.text, true)
	}
	b.bash("make test").result("Exit code 2\nzebedee", true)
	b.bash("zebedee").result("Exit code 127\ncommand not found: zebedee", true)
	b.bash("make test").result("Exit code 1\nupload too large, pre-commit hook error", true)
	b.bash("make test").result("Exit code 143\nCommand timed out after 2m", true)
	b.bash("make test").result("fine", false)
	want := []string{
		"Edit: file not read first", "Edit: file changed since it was read", "Edit: text to replace not found", "Edit: text to replace not unique",
		"Read: no such file", "Read: too large", "Read: bad input", "WebFetch: refused by the permission rules", "WebFetch: stopped by a hook",
		"WebFetch: timed out", "WebFetch: other error",
		"Bash (make test): command failed", "Bash: command not found",
		"Bash (make test): command failed", "Bash (make test): timed out",
	}
	if got := labels(events(t, b, toolError)); !slices.Equal(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestHookErrors(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout").
		hookError("hook_blocking_error", "PreToolUse:Bash", "bash /Users/zebedee/.claude/hooks/check-tests.sh").
		hookError("hook_non_blocking_error", "Stop", "/opt/zebedee.py --x").
		hookError("hook_blocking_error", "zebedee quill", "").
		hookError("hook_success", "Stop", "").
		hookError("hook_blocking_error", "ZebedeeQuill", "/h/Will-Green.sh").
		hookError("hook_blocking_error", "PreToolUse:ip-10-20-30-40", "bash /x/zebedee.sh target.py")
	want := []string{"PreToolUse:Bash blocked (check-tests.sh)", "Stop failed", "a hook blocked", "a hook blocked", "PreToolUse:[tool] blocked"}
	if got := labels(events(t, b, hookError)); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCommands(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout").
		bash("cd /zebedee && make test && git push").
		types("<bash-input>make lint</bash-input><bash-stdout>zebedee</bash-stdout><bash-stderr></bash-stderr>").
		add(obj{"type": "system", "subtype": "local_command", "content": "<bash-input>git status</bash-input>"}).
		queued("make build", "bash").
		// Only a message that starts with one is a command.
		add(user([]obj{{"type": "text", "text": "fix it"}, {"type": "text", "text": "<bash-input>git diff</bash-input>"}}))
	if got := labels(events(t, b, command)); !slices.Equal(got, []string{"make test", "git push"}) {
		t.Fatalf("Claude's %q", got)
	}
	if got := labels(events(t, b, ownCommand)); !slices.Equal(got, []string{"make lint", "git status", "make build"}) {
		t.Fatalf("the user's %q", got)
	}
}

func TestCompactions(t *testing.T) {
	if got := events(t, newTranscript(t, "s", "/w").compacts().compacts(), compaction); len(got) != 2 {
		t.Fatalf("%d compactions", len(got))
	}
}

func TestSubagents(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout")
	b.side = true
	b.types("a helper's prompt").says("ok").types("no, that's wrong").
		calls("Edit", obj{}).interrupted(true).
		calls("Edit", obj{}).rejected().interrupted(true).
		compacts().
		bash("make test").result("Exit code 1", true)
	for k, want := range map[kind]int{typed: 0, correction: 0, interruption: 0, rejection: 1, toolError: 1, command: 1, compaction: 0} {
		if got := events(t, b, k); len(got) != want {
			t.Errorf("kind %d: %v, want %d", k, got, want)
		}
	}
}

func TestSince(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout")
	b.at = week.Add(-time.Hour)
	b.types("old").says("old").compacts()
	b.calls("Edit", obj{})
	b.at = now.Add(-time.Hour)
	b.result("zebedee exploded", true).types("no, that's wrong")
	if got := events(t, b, typed); len(got) != 1 || got[0].text != "no, that's wrong" {
		t.Fatalf("typed %v", got)
	}
	if got := events(t, b, compaction); len(got) != 0 {
		t.Fatalf("an old compaction counts: %v", got)
	}
	// What came before the week still says what this week's records are about.
	if got := labels(events(t, b, toolError)); !slices.Equal(got, []string{"Edit: other error"}) {
		t.Fatalf("errors %q", got)
	}
	if got := events(t, b, correction); len(got) != 1 {
		t.Fatalf("corrections %v", got)
	}
}

func TestBrokenLines(t *testing.T) {
	b := newTranscript(t, "s", "/work/inout").types("one")
	body := string(b.data()) + "{\"type\":\"user\",\n[1,2]\n\n"
	b = newTranscript(t, "s2", "/work/inout").types("two")
	// A field of a type we don't expect doesn't lose the record.
	b.add(with(user("three"), "origin", "odd"))
	body += string(b.data()) + `{"type":"user","message":{"content":"half writ`
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, body)
	got, err := scan(claude.NewReader(""), source{path: path, session: "s"}, week)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.events) != 3 || got.badLines != 2 {
		t.Fatalf("%d events, %d bad lines", len(got.events), got.badLines)
	}
}

func TestFindFiles(t *testing.T) {
	root := t.TempDir()
	newTranscript(t, "main1", "/work/inout").types("x").save(root, "")
	newTranscript(t, "sub1", "/work/inout").types("x").save(root, "main1")
	old := newTranscript(t, "old", "/work/inout").types("x").save(root, "")
	if err := os.Chtimes(old, week.Add(-time.Hour), week.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "-work-inout", "main1", "tool-results", "a.txt"), "zebedee")
	writeFile(t, filepath.Join(root, "-work-inout", "memory", "MEMORY.md"), "zebedee")
	writeFile(t, filepath.Join(t.TempDir(), "elsewhere.jsonl"), "")
	if err := os.Symlink(old, filepath.Join(root, "-work-inout", "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	got, err := findFiles(claude.NewReader(root), root, week)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got.files {
		names = append(names, filepath.Base(f.path)+" "+f.session)
		if f.subagent != strings.HasPrefix(filepath.Base(f.path), "agent-") {
			t.Errorf("%s: subagent %v", f.path, f.subagent)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"agent-sub1.jsonl main1", "main1.jsonl main1"}) {
		t.Fatalf("files %q", names)
	}
	if got.toolResults["main1"] != 1 {
		t.Fatalf("tool results %v", got.toolResults)
	}
	link := filepath.Join(t.TempDir(), "projects")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if got, err := findFiles(claude.NewReader(link), link, week); err != nil || len(got.files) != 2 {
		t.Fatalf("through a link: %v %v", got, err)
	}
	// One project's folder that is a link to another's isn't counted again.
	if err := os.Symlink(filepath.Join(root, "-work-inout"), filepath.Join(root, "-moved")); err != nil {
		t.Fatal(err)
	}
	if got, err := findFiles(claude.NewReader(root), root, week); err != nil || len(got.files) != 2 || got.toolResults["main1"] != 1 {
		t.Fatalf("with a linked project: %v %v", got, err)
	}
	none := filepath.Join(root, "none")
	if got, err := findFiles(claude.NewReader(none), none, week); err != nil || len(got.files) != 0 {
		t.Fatalf("a missing folder: %v %v", got, err)
	}
}
