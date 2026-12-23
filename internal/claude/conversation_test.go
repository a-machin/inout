package claude_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
)

// put writes a file under root, made-up as everything in these tests is.
func put(t testing.TB, body string, path ...string) string {
	t.Helper()
	p := filepath.Join(path...)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// read is every entry from cursor on, without Raw, which is only good inside.
func read(t testing.TB, path string, cursor conversation.Cursor, want conversation.Want) ([]conversation.Entry, conversation.Cursor) {
	t.Helper()
	var out []conversation.Entry
	next, err := claude.NewReader("").Read(path, cursor, want, func(e *conversation.Entry) bool {
		c := *e
		c.Raw = nil
		out = append(out, c)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, next
}

func readBack(t testing.TB, path string, limit int64, want conversation.Want) ([]conversation.Entry, bool) {
	t.Helper()
	var out []conversation.Entry
	cut, err := claude.NewReader("").ReadBack(path, limit, want, func(e *conversation.Entry) bool {
		c := *e
		c.Raw = nil
		out = append(out, c)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, cut
}

func one(t *testing.T, line string) conversation.Entry {
	t.Helper()
	got, _ := read(t, put(t, line+"\n", t.TempDir(), "s.jsonl"), 0, conversation.Everything)
	if len(got) != 1 {
		t.Fatalf("%d entries from %s", len(got), line)
	}
	return got[0]
}

// Every message is given whole, with where it came from on it.
func TestOrigins(t *testing.T) {
	said := func(text string) string {
		return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":%q}}`, text)
	}
	flagged := func(flags string) string {
		return `{"type":"user",` + flags + `,"message":{"role":"user","content":"words"}}`
	}
	for _, c := range []struct {
		name, line string
		origin     conversation.Origin
		guessed    bool
		typed      string
	}{
		{"typed", said("fix it"), conversation.Person, false, "fix it"},
		{"typed with a reminder in it", said("look<system-reminder>x</system-reminder> "), conversation.Person, false, "look"},
		{"typed after an editor's note", said("<ide_opened_file>a</ide_opened_file>\nhello"), conversation.Person, false, "hello"},
		{"pasted", said("<pasted_content>x</pasted_content>"), conversation.Person, false, "<pasted_content>x</pasted_content>"},
		{"a tag of the person's own", said("<my_widget> is broken"), conversation.Person, false, "<my_widget> is broken"},
		{"only a reminder", said("<system-reminder>x</system-reminder>"), conversation.Injected, true, ""},
		{"only an editor's note", said("<ide_selection>x"), conversation.Injected, true, ""},
		{"a tag we don't know", said("<some-tag>x</some-tag>"), conversation.Injected, true, ""},
		{"a caveat", said("Caveat: the messages below"), conversation.Injected, true, ""},
		{"run with !", said("<bash-input>ls</bash-input>"), conversation.Command, true, ""},
		{"a slash command", said("<command-name>/clear</command-name>"), conversation.Command, true, ""},
		{"what ! printed", said("<bash-stdout>a</bash-stdout><bash-stderr></bash-stderr>"), conversation.CommandOutput, true, ""},
		{"what a slash command printed", said("<local-command-stdout>a</local-command-stdout>"), conversation.CommandOutput, true, ""},
		{"a slash command's caveat", said("<local-command-caveat>a</local-command-caveat>"), conversation.Injected, true, ""},
		{"a task's notice, by its text", said("  <task-notification>x"), conversation.TaskNotice, true, ""},
		{"a teammate, by its text", said("<teammate-message id=\"x\">y"), conversation.Session, true, ""},
		{"a summary, by its text", said("This session is being continued from a previous conversation that ran out"), conversation.Summary, true, ""},
		{"InOut's", said("You are `1B1 Sign-in`. Read the brief"), conversation.InOut, true, ""},
		{"an unknown tag that isn't quite one", said("<bash-5.2$ prints this, why?"), conversation.Person, false, "<bash-5.2$ prints this, why?"},
		{"words like an interruption's", said("[Request interrupted, why?"), conversation.Person, false, "[Request interrupted, why?"},
		{"a flagged reply", `{"type":"assistant","isMeta":true,"message":{"content":"x"}}`, conversation.Injected, false, ""},
		{"queued, with both origins", `{"type":"attachment","origin":{"kind":"peer"},"attachment":{"type":"queued_command","prompt":"x","origin":{"kind":"human"}}}`, conversation.Session, false, ""},
		{"a skill's", flagged(`"isMeta":true`), conversation.Injected, false, ""},
		{"a flag written oddly", flagged(`"isMeta":"yes"`), conversation.Injected, false, ""},
		{"a flag that's off", flagged(`"isMeta":false,"isSynthetic":null`), conversation.Person, false, "words"},
		{"made up by Claude Code", flagged(`"isSynthetic":true`), conversation.Program, false, ""},
		{"a summary", flagged(`"isCompactSummary":true`), conversation.Summary, false, ""},
		{"a skill's and a summary", flagged(`"isMeta":true,"isCompactSummary":true`), conversation.Injected, false, ""},
		{"another session", flagged(`"isMeta":true,"origin":{"kind":"peer"}`), conversation.Session, false, ""},
		{"another session, written oddly", flagged(`"origin":"peer"`), conversation.Session, false, ""},
		{"a task's notice", flagged(`"origin":{"kind":"task-notification"}`), conversation.TaskNotice, false, ""},
		{"what a subagent was asked", flagged(`"isSidechain":true`), conversation.Agent, false, ""},
		{"beside a result", `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a"},{"type":"text","text":"x"}]}}`, conversation.Injected, true, ""},
		{"a reply", `{"type":"assistant","message":{"model":"m","content":[{"type":"text","text":"done"}]}}`, conversation.Agent, false, ""},
		{"a reply as plain text", `{"type":"assistant","message":{"content":"done"}}`, conversation.Agent, false, ""},
		{"an API error", `{"type":"assistant","message":{"model":"<synthetic>","content":[{"type":"text","text":"API Error"}]}}`, conversation.Program, false, ""},
		{"queued", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"and this","commandMode":"prompt"}}`, conversation.Person, false, "and this"},
		{"queued in blocks", `{"type":"attachment","attachment":{"type":"queued_command","prompt":[{"type":"text","text":"and this"}]}}`, conversation.Person, false, "and this"},
		{"queued with !", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"ls","commandMode":"bash"}}`, conversation.Command, false, ""},
		{"a queued notice", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"x","commandMode":"task-notification"}}`, conversation.TaskNotice, false, ""},
		{"queued by another session", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"x","origin":{"kind":"peer"}}}`, conversation.Session, false, ""},
		{"queued by Claude Code", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"x","isMeta":true}}`, conversation.Injected, false, ""},
		{"added by a hook", `{"type":"attachment","attachment":{"type":"hook_additional_context","content":["a","b"]}}`, conversation.HookText, false, ""},
		{"a local command", `{"type":"system","subtype":"local_command","content":"<command-name>/model</command-name>"}`, conversation.Command, true, ""},
		{"a notice of Claude Code's", `{"type":"system","subtype":"informational","content":"note"}`, conversation.Program, false, ""},
	} {
		e := one(t, c.line)
		i := slices.IndexFunc(e.Parts, func(p conversation.Part) bool { return p.Kind == conversation.Message })
		if i < 0 {
			t.Errorf("%s: no message in %+v", c.name, e)
			continue
		}
		if p := e.Parts[i]; p.Origin != c.origin || p.Guessed != c.guessed || e.Typed != c.typed || p.Text == "" {
			t.Errorf("%s: %+v, typed %q", c.name, p, e.Typed)
		}
		if queued := strings.HasPrefix(c.name, "queued") || c.name == "a queued notice"; e.Queued != queued {
			t.Errorf("%s: queued %v", c.name, e.Queued)
		}
	}
}

// A record that says where it came from says so on every part, words or not.
func TestOriginOfPartsWithNoText(t *testing.T) {
	for line, want := range map[string]conversation.Origin{
		`{"type":"user","isMeta":true,"message":{"content":[{"type":"image"}]}}`:                                  conversation.Injected,
		`{"type":"user","origin":{"kind":"peer"},"message":{"content":[{"type":"image"}]}}`:                       conversation.Session,
		`{"type":"user","isMeta":true,"message":{"content":[{"type":"tool_result"}]}}`:                            conversation.Injected,
		`{"type":"assistant","isMeta":true,"message":{"content":[{"type":"tool_use","name":"Bash","input":{}}]}}`: conversation.Injected,
		`{"type":"user","message":{"content":[{"type":"image"}]}}`:                                                "",
		`{"type":"user","message":{"content":[{"type":"tool_result"}]}}`:                                          "",
	} {
		if p := one(t, line).Parts[0]; p.Origin != want || p.Guessed {
			t.Errorf("%s: %+v", line, p)
		}
	}
}

func TestCommandsThePersonRan(t *testing.T) {
	for line, want := range map[string][]string{
		`{"type":"user","message":{"content":"<bash-input>ls\n-l</bash-input> <bash-input>pwd</bash-input>"}}`: {"ls\n-l", "pwd"},
		`{"type":"system","subtype":"local_command","content":"<bash-input>ls</bash-input>"}`:                  {"ls"},
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"make","commandMode":"bash"}}`:    {"make"},
		`{"type":"user","message":{"content":"what is <bash-input>ls</bash-input>?"}}`:                         nil,
		`{"type":"user","isMeta":true,"message":{"content":"<bash-input>ls</bash-input>"}}`:                    nil,
		`{"type":"assistant","message":{"content":"<bash-input>ls</bash-input>"}}`:                             nil,
	} {
		if got := one(t, line).Parts[0].Commands; !slices.Equal(got, want) {
			t.Errorf("%s: %q", line, got)
		}
	}
}

func TestEntryFields(t *testing.T) {
	e := one(t, `{"type":"user","uuid":"u1","sessionId":"s","cwd":"/work","gitBranch":"main","timestamp":"2026-12-18T01:02:03.5Z","message":{"content":"hi"}}`)
	if e.ID != "u1" || e.Conversation != "s" || e.Cwd != "/work" || e.Branch != "main" || e.Role != conversation.RoleUser || !e.Time.Equal(time.Date(2026, 12, 18, 1, 2, 3, 5e8, time.UTC)) {
		t.Errorf("%+v", e)
	}
	e = one(t, `{"type":"assistant","timestamp":12,"message":{"model":"m","content":[],"usage":{"input_tokens":1,"cache_creation_input_tokens":20,"cache_read_input_tokens":300,"output_tokens":4000}}}`)
	if e.Role != conversation.RoleAgent || !e.Time.IsZero() || e.Model != "m" || e.Usage == nil || *e.Usage != (conversation.Usage{Context: 321}) {
		t.Errorf("%+v %+v", e, e.Usage)
	}
	// A record with nothing said in it still has its time and folder.
	e = one(t, `{"type":"mode","cwd":"/work","timestamp":"2026-12-18T01:02:03Z"}`)
	if e.Cwd != "/work" || e.Time.IsZero() || len(e.Parts) != 0 || e.Role != conversation.RoleSystem {
		t.Errorf("%+v", e)
	}
	e = one(t, `{"type":"user","message":{"content":[{"type":"image","source":{}},7,{"type":"text","text":"a"}]}}`)
	if len(e.Parts) != 3 || e.Parts[0].Other != "image" || e.Parts[1].Kind != conversation.Other || e.Typed != "a" {
		t.Errorf("%+v", e.Parts)
	}
}

func TestInterruptions(t *testing.T) {
	e := one(t, `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"},{"type":"text","text":"use tabs"}]}}`)
	if e.Parts[0].Kind != conversation.Interruption || e.Parts[0].Origin != conversation.Program || e.Parts[1].Kind != conversation.Message || e.Typed != "use tabs" {
		t.Errorf("%+v", e)
	}
	if e = one(t, `{"type":"assistant","message":{"content":"[Request interrupted by user]"}}`); e.Has(conversation.Interruption) {
		t.Error("Claude quoting one counts")
	}
}

func TestCalls(t *testing.T) {
	call := func(name, input string) *conversation.Call {
		t.Helper()
		e := one(t, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"c1","name":"`+name+`","input":`+input+`}]}}`)
		if len(e.Parts) != 1 || e.Parts[0].Kind != conversation.ToolCall {
			t.Fatalf("%+v", e)
		}
		c := e.Parts[0].Call
		if c.ID != "c1" || c.Name != name || string(c.Input) != input {
			t.Fatalf("%+v", c)
		}
		return c
	}
	if c := call("Bash", `{"command":"go test"}`); c.Kind != conversation.Shell || c.Command != "go test" {
		t.Errorf("%+v", c)
	}
	if c := call("Read", `{"file_path":"a.go"}`); c.Kind != conversation.ReadFile || c.Path != "a.go" || c.Edits != nil {
		t.Errorf("%+v", c)
	}
	if c := call("NotebookEdit", `{"notebook_path":"a.ipynb"}`); c.Kind != conversation.EditFile || c.Path != "a.ipynb" {
		t.Errorf("%+v", c)
	}
	for name, input := range map[string]string{
		"Edit":      `{"file_path":"a.go","old_string":"a","new_string":""}`,
		"Write":     `{"file_path":"a.go","content":"b"}`,
		"MultiEdit": `{"file_path":"a.go","edits":[{"old_string":"a","new_string":"b"},{"old_string":"no new"},{"old_string":"c","new_string":"d"}]}`,
	} {
		want := map[string][]conversation.Edit{
			"Edit":      {{Path: "a.go", Before: "a"}},
			"Write":     {{Path: "a.go", After: "b", Whole: true}},
			"MultiEdit": {{Path: "a.go", Before: "a", After: "b"}, {Path: "a.go", Before: "c", After: "d"}},
		}[name]
		if c := call(name, input); c.Kind != conversation.EditFile || !reflect.DeepEqual(c.Edits, want) {
			t.Errorf("%s: %+v", name, c)
		}
	}
	// One that says too little to be an edit isn't given as one.
	if c := call("Edit", `{"file_path":"a.go","new_string":"b"}`); c.Edits != nil {
		t.Errorf("%+v", c)
	}
	for _, name := range []string{"ScheduleWakeup", "CronCreate", "Monitor", "mcp__x__watch"} {
		if c := call(name, `{}`); c.Kind != conversation.Timer {
			t.Errorf("%s: %+v", name, c)
		}
	}
	// Input of a kind we don't expect is still a call.
	if c := call("mcp__x__y", `{"file_path":7,"command":["a"],"edits":"x"}`); c.Kind != conversation.OtherCall || c.Path != "" || c.Command != "" {
		t.Errorf("%+v", c)
	}
}

func TestResults(t *testing.T) {
	const refused = "The user doesn't want to proceed with this tool use. The tool use was rejected."
	for _, c := range []struct {
		block  string
		status conversation.Status
		text   string
	}{
		{`"content":"fine"`, conversation.OK, "fine"},
		{`"content":[{"type":"text","text":"a"},{"type":"image"},{"type":"text","text":"b"}]`, conversation.OK, "a\nb"},
		{`"is_error":true,"content":"Exit code 1"`, conversation.Failed, "Exit code 1"},
		{`"is_error":true`, conversation.Failed, ""},
		{`"is_error":true,"content":"` + refused + `"`, conversation.Rejected, refused},
		{`"is_error":true,"content":"The user doesn't want to take this action right now."`, conversation.Rejected, "The user doesn't want to take this action right now."},
		{`"is_error":true,"content":"` + refused + ` It was stopped while running."`, conversation.Stopped, refused + " It was stopped while running."},
		{`"content":"` + refused + `"`, conversation.OK, refused},
	} {
		e := one(t, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c1",`+c.block+`}]}}`)
		if got := *e.Parts[0].Result; got != (conversation.Result{CallID: "c1", Status: c.status, Text: c.text}) {
			t.Errorf("%s: %+v", c.block, got)
		}
	}
}

func TestEvents(t *testing.T) {
	if e := one(t, `{"type":"system","subtype":"compact_boundary","content":"Conversation compacted"}`); len(e.Parts) != 1 || e.Parts[0].Kind != conversation.Compaction {
		t.Errorf("%+v", e)
	}
	for line, want := range map[string]conversation.Hook{
		`{"type":"attachment","attachment":{"type":"hook_blocking_error","hookName":"PreToolUse:Bash","blockingError":{"command":"a.sh"}}}`: {Name: "PreToolUse:Bash", Command: "a.sh", Blocked: true},
		`{"type":"attachment","attachment":{"type":"hook_non_blocking_error","hookName":"Stop","command":"b.sh"}}`:                          {Name: "Stop", Command: "b.sh"},
	} {
		if e := one(t, line); len(e.Parts) != 1 || e.Parts[0].Kind != conversation.HookError || *e.Parts[0].Hook != want {
			t.Errorf("%+v", e)
		}
	}
}

// A record that can't be read is given as a bad one, with its bytes, and the
// rest are read.
func TestBadRecords(t *testing.T) {
	path := put(t, "malformed\n\n  \n7\n"+`{"type":"user","message":{"content":"a"}}`+"\n", t.TempDir(), "s.jsonl")
	var got []string
	_, err := claude.NewReader("").Read(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		got = append(got, fmt.Sprintf("%v %d %q", e.Bad, e.Offset, e.Raw))
		return true
	})
	want := []string{`true 0 "malformed"`, `true 14 "7"`, `false 16 "{\"type\":\"user\",\"message\":{\"content\":\"a\"}}"`}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%q, %v", got, err)
	}
}

func TestHalfWrittenLine(t *testing.T) {
	const first, last = `{"type":"user","message":{"content":"a"}}` + "\n", `{"type":"user","message":{"content":"b"}}`
	path := put(t, first+last[:20], t.TempDir(), "s.jsonl")
	got, next := read(t, path, 0, conversation.Everything)
	if len(got) != 2 || !got[1].Bad || !got[1].Provisional || got[0].Provisional || int(next) != len(first) {
		t.Fatalf("half a line: %+v, %d", got, next)
	}
	if got, next := read(t, path, next, conversation.Messages); len(got) != 0 || int(next) != len(first) {
		t.Fatalf("half a line, wanting messages: %+v, %d", got, next)
	}
	// All of it but its line end: it can be used, and is given again later.
	put(t, first+last, path)
	if got, next = read(t, path, next, conversation.Messages); len(got) != 1 || got[0].Bad || !got[0].Provisional || got[0].Typed != "b" || int(next) != len(first) {
		t.Fatalf("no line end: %+v, %d", got, next)
	}
	if back, _ := readBack(t, path, 0, conversation.Messages); len(back) != 2 || !back[0].Provisional || back[1].Provisional {
		t.Fatalf("no line end, backwards: %+v", back)
	}
	put(t, first+last+"\n", path)
	if got, next = read(t, path, next, conversation.Messages); len(got) != 1 || got[0].Provisional || int(next) != len(first)+len(last)+1 {
		t.Fatalf("finished: %+v, %d", got, next)
	}
	if got, again := read(t, path, next, conversation.Everything); len(got) != 0 || again != next {
		t.Fatalf("nothing new: %+v, %d", got, again)
	}
}

// Whatever byte the file had got to at one read, reading on gives what
// reading it whole does.
func TestReadingOnMatchesReadingWhole(t *testing.T) {
	body := made(rand.New(rand.NewPCG(1, 1)), "s", 12)
	path := put(t, body, t.TempDir(), "s.jsonl")
	whole, end := read(t, path, 0, conversation.Everything)
	if int(end) != len(body) {
		t.Fatalf("read to %d of %d", end, len(body))
	}
	finished := func(list []conversation.Entry) []conversation.Entry {
		return slices.DeleteFunc(list, func(e conversation.Entry) bool { return e.Provisional })
	}
	for at := 0; at < len(body); at += 11 {
		put(t, body[:at], path)
		first, next := read(t, path, 0, conversation.Everything)
		put(t, body, path)
		rest, _ := read(t, path, next, conversation.Everything)
		if got := append(finished(first), rest...); !reflect.DeepEqual(got, whole) {
			t.Fatalf("stopped at byte %d: %d entries, want %d", at, len(got), len(whole))
		}
	}
	// And stopping on purpose, after each entry.
	var got []conversation.Entry
	for cursor, more := conversation.Cursor(0), true; more; {
		more = false
		next, err := claude.NewReader("").Read(path, cursor, conversation.Everything, func(e *conversation.Entry) bool {
			c := *e
			c.Raw, more = nil, true
			got = append(got, c)
			return false
		})
		if err != nil {
			t.Fatal(err)
		}
		cursor = next
	}
	if !reflect.DeepEqual(got, whole) {
		t.Fatalf("one at a time: %d entries, want %d", len(got), len(whole))
	}
}

// Asking for less gives what is left of everything once the rest is dropped,
// though most lines are then never decoded.
func TestWantingLess(t *testing.T) {
	path := put(t, made(rand.New(rand.NewPCG(2, 1)), "s", 600), t.TempDir(), "s.jsonl")
	for want := conversation.Messages; want < 1<<5; want++ {
		var expect []conversation.Entry
		all, _ := read(t, path, 0, conversation.Everything)
		for _, e := range all {
			if want.Keep(&e) {
				expect = append(expect, e)
			}
		}
		if len(expect) == 0 {
			t.Fatalf("want %b: nothing to compare", want)
		}
		if got, _ := read(t, path, 0, want); !reflect.DeepEqual(got, expect) {
			t.Fatalf("want %b: %d entries, want %d", want, len(got), len(expect))
		}
		slices.Reverse(expect)
		if got, _ := readBack(t, path, 0, want); !reflect.DeepEqual(got, expect) {
			t.Fatalf("want %b backwards: %d entries, want %d", want, len(got), len(expect))
		}
	}
}

func TestReadBack(t *testing.T) {
	var b strings.Builder
	var starts []int
	for i, size := range []int{10, 700_000, 5, 3_000_000, 90, 300_000, 1, 262_144, 40} {
		starts = append(starts, b.Len())
		fmt.Fprintf(&b, `{"type":"user","uuid":"%d","message":{"content":"%s"}}`+"\n", i, strings.Repeat("x", size))
	}
	path := put(t, b.String(), t.TempDir(), "s.jsonl")
	whole, _ := read(t, path, 0, conversation.Everything)
	slices.Reverse(whole)
	for _, limit := range []int64{0, int64(b.Len()), int64(b.Len()) + 1} {
		if got, cut := readBack(t, path, limit, conversation.Everything); cut || !reflect.DeepEqual(got, whole) {
			t.Fatalf("limit %d: %d entries, cut %v", limit, len(got), cut)
		}
	}
	for keep := 1; keep < len(starts); keep++ {
		// A limit that lands inside the record before the last keep of them.
		limit := int64(b.Len() - starts[len(starts)-keep] + 5)
		if got, cut := readBack(t, path, limit, conversation.Everything); !cut || !reflect.DeepEqual(got, whole[:keep]) {
			t.Fatalf("the last %d: %d entries, cut %v", keep, len(got), cut)
		}
	}
	n := 0
	if _, err := claude.NewReader("").ReadBack(path, 0, conversation.Everything, func(*conversation.Entry) bool { n++; return n < 2 }); err != nil || n != 2 {
		t.Fatalf("went on after being stopped: %d, %v", n, err)
	}
	if got, cut := readBack(t, put(t, "", t.TempDir(), "s.jsonl"), 100, conversation.Everything); len(got) != 0 || cut {
		t.Fatalf("an empty file: %+v", got)
	}
}

func TestRewrittenMissingAndOddFiles(t *testing.T) {
	r := claude.NewReader("")
	line := `{"type":"user","message":{"content":"a"}}` + "\n"
	path := put(t, line+line, t.TempDir(), "s.jsonl")
	_, next := read(t, path, 0, conversation.Everything)
	never := func(*conversation.Entry) bool { t.Error("gave an entry"); return true }
	put(t, line, path)
	if _, err := r.Read(path, next, conversation.Everything, never); !errors.Is(err, conversation.ErrRewritten) {
		t.Errorf("shorter: %v", err)
	}
	put(t, strings.Repeat("x", 300)+"\n", path)
	if _, err := r.Read(path, next, conversation.Everything, never); !errors.Is(err, conversation.ErrRewritten) {
		t.Errorf("longer, but another file: %v", err)
	}
	os.Remove(path)
	if _, err := r.Read(path, next, conversation.Everything, never); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("gone: %v", err)
	}
	if _, err := r.ReadBack(path, 0, conversation.Everything, never); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("gone, backwards: %v", err)
	}
	// Opening a pipe would wait for someone to write to it.
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(path, 0, conversation.Everything, never); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("a pipe: %v", err)
	}
	if _, err := r.ReadBack(path, 0, conversation.Everything, never); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("a pipe, backwards: %v", err)
	}
}

// A file replaced or cut short while it's read doesn't hold the reader up, or
// mix two files.
func TestFileChangedWhileReading(t *testing.T) {
	line := func(text string) string { return `{"type":"user","message":{"content":"` + text + `"}}` + "\n" }
	dir := t.TempDir()
	path := put(t, strings.Repeat(line("old"), 30_000), dir, "s.jsonl")
	n := 0
	next, err := claude.NewReader("").Read(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if n++; n == 1 {
			if err := os.Rename(put(t, line("new"), dir, "other"), path); err != nil {
				t.Fatal(err)
			}
		}
		return e.Typed == "old"
	})
	if err != nil || n != 30_000 || int(next) != 30_000*len(line("old")) {
		t.Fatalf("%d entries to %d, %v", n, next, err)
	}
	if _, err := claude.NewReader("").Read(path, next, conversation.Everything, func(*conversation.Entry) bool { return true }); !errors.Is(err, conversation.ErrRewritten) {
		t.Fatalf("the next read: %v", err)
	}
	put(t, strings.Repeat(line("old"), 30_000), path)
	if _, err := claude.NewReader("").ReadBack(path, 0, conversation.Everything, func(*conversation.Entry) bool {
		if err := os.Truncate(path, 10); err != nil {
			t.Fatal(err)
		}
		return true
	}); !errors.Is(err, conversation.ErrRewritten) {
		t.Fatalf("cut short, backwards: %v", err)
	}
}

// Two ways to one folder give each conversation once.
func TestListGivesEachOnce(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "my-app"), 0o700); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(home, "my_app")
	if err := os.Symlink(filepath.Join(home, "my-app"), cwd); err != nil {
		t.Fatal(err)
	}
	folder := strings.NewReplacer("/", "-", "_", "-", ".", "-").Replace(cwd)
	put(t, "{}\n", root, folder, "s1.jsonl")
	if err := os.Symlink(filepath.Join(root, folder), filepath.Join(root, "-a-link")); err != nil {
		t.Fatal(err)
	}
	r := claude.NewReader(root)
	for _, q := range []conversation.Query{{}, {IDs: []string{"s1"}}, {Cwd: cwd}} {
		if got, _, err := r.List(q); err != nil || len(got) != 1 {
			t.Errorf("%+v: %q, %v", q, paths(root, got), err)
		}
	}
}

func paths(root string, list []conversation.Source) []string {
	var out []string
	for _, s := range list {
		rel, _ := filepath.Rel(root, s.Path)
		out = append(out, fmt.Sprintf("%s id=%s parent=%s", rel, s.ID, s.Parent))
	}
	slices.Sort(out)
	return out
}

func TestFinding(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	work := filepath.Join(t.TempDir(), "my.app v2")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(elsewhere, "link")
	if err := os.Symlink(work, link); err != nil {
		t.Fatal(err)
	}
	folder := strings.Map(func(r rune) rune {
		if strings.ContainsRune("/._ ", r) {
			return '-'
		}
		return r
	}, real)
	old := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	main := put(t, "{}\n", root, folder, "s1.jsonl")
	put(t, "", root, folder, "s1", "subagents", "agent-a.jsonl")
	put(t, "", root, folder, "s1", "subagents", "workflows", "wf_1", "agent-b.jsonl")
	put(t, "", root, folder, "s1", "subagents", "agent-a.meta.json")
	put(t, "", root, folder, "s1", "tool-results", "x.jsonl")
	os.Chtimes(put(t, "", root, "-other", "s2.jsonl"), old, old)
	put(t, "", root, "-other", "s2", "subagents", "agent-c.jsonl")
	put(t, "", root, "-other", "dir.jsonl", "x")
	put(t, "", root, "stray.jsonl")
	if err := os.Symlink(main, filepath.Join(root, "-other", "linked.jsonl")); err != nil {
		t.Fatal(err)
	}
	r := claude.NewReader(root)

	for _, cwd := range []string{"", work, link, "/nowhere"} {
		if s, err := r.Find("s1", cwd); err != nil || s.Path != main || s.ID != "s1" || s.Parent != "" || s.Size != 3 || s.Modified.IsZero() {
			t.Errorf("s1 from %q: %+v, %v", cwd, s, err)
		}
	}
	for _, id := range []string{"none", "dir", "linked"} {
		if _, err := r.Find(id, ""); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, id := range []string{"", ".", "..", "../-other/s2", "*", "s?", "[s]1", `a\b`, "a\x00", ".s1"} {
		if _, err := r.Find(id, ""); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if _, err := claude.NewReader(filepath.Join(root, "none")).Find("s1", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no projects folder: %v", err)
	}
	if _, err := claude.NewReader("").Find("s1", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no root: %v", err)
	}

	s1, s2 := folder+"/s1.jsonl id=s1 parent=", "-other/s2.jsonl id=s2 parent="
	a, b := folder+"/s1/subagents/agent-a.jsonl id=agent-a parent=s1", folder+"/s1/subagents/workflows/wf_1/agent-b.jsonl id=agent-b parent=s1"
	c := "-other/s2/subagents/agent-c.jsonl id=agent-c parent=s2"
	for name, q := range map[string]struct {
		query conversation.Query
		want  []string
	}{
		"all":                        {conversation.Query{}, []string{s1, s2}},
		"all, with subagents":        {conversation.Query{Subagents: true}, []string{s1, s2, a, b, c}},
		"by id":                      {conversation.Query{IDs: []string{"s2", "none", "*"}}, []string{s2}},
		"by id, with subagents":      {conversation.Query{IDs: []string{"s1"}, Subagents: true}, []string{s1, a, b}},
		"no ids":                     {conversation.Query{IDs: []string{}}, nil},
		"by folder":                  {conversation.Query{Cwd: link}, []string{s1}},
		"by a folder with none":      {conversation.Query{Cwd: "/nowhere"}, nil},
		"since, with an old session": {conversation.Query{Since: old.Add(time.Hour), Subagents: true}, []string{s1, a, b, c}},
	} {
		got, unread, err := r.List(q.query)
		slices.Sort(q.want)
		if err != nil || unread != 0 || !slices.Equal(paths(root, got), q.want) {
			t.Errorf("%s: %q, %d, %v", name, paths(root, got), unread, err)
		}
	}
	if got, unread, err := claude.NewReader(filepath.Join(root, "none")).List(conversation.Query{}); len(got) != 0 || unread != 0 || err != nil {
		t.Errorf("no projects folder: %v, %d, %v", got, unread, err)
	}
	got, unread, err := r.Subagents(main)
	if want := []string{a, b}; err != nil || unread != 0 || !slices.Equal(paths(root, got), want) {
		t.Errorf("subagents: %q, %d, %v", paths(root, got), unread, err)
	}
	if got, unread, err := r.Subagents(filepath.Join(root, "-other", "none.jsonl")); len(got) != 0 || unread != 0 || err != nil {
		t.Errorf("no subagents: %v, %d, %v", got, unread, err)
	}
}

// A subagent's file says so in where it is as well as in its records.
func TestSubagentEntriesAreMarked(t *testing.T) {
	root := t.TempDir()
	path := put(t, `{"type":"user","message":{"content":"do this"}}`+"\n", root, "-work", "s1", "subagents", "agent-a.jsonl")
	n := 0
	if _, err := claude.NewReader(root).Read(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		n++
		if !e.Subagent || e.Parts[0].Origin != conversation.Agent || e.Typed != "" {
			t.Errorf("%+v", e)
		}
		return true
	}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if e := one(t, `{"type":"assistant","isSidechain":true,"message":{"content":"x"}}`); !e.Subagent {
		t.Errorf("%+v", e)
	}
}

// BenchmarkReader is the shared reader and digest's Said over the same made-up
// file of about 50 MB, 2% of it said and the rest tool output.
//
//	scripts/test -run '^$' -bench Reader ./internal/claude
func BenchmarkReader(b *testing.B) {
	path := bigFile(b, 50<<20)
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	r := claude.NewReader("")
	for _, c := range []struct {
		name string
		want conversation.Want
	}{{"messages", conversation.Messages}, {"calls", conversation.Calls}, {"everything", conversation.Everything}} {
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(info.Size())
			b.ReportAllocs()
			for b.Loop() {
				n := 0
				if _, err := r.Read(path, 0, c.want, func(*conversation.Entry) bool { n++; return true }); err != nil || n == 0 {
					b.Fatal(n, err)
				}
			}
		})
	}
	b.Run("said", func(b *testing.B) {
		b.SetBytes(info.Size())
		b.ReportAllocs()
		for b.Loop() {
			n := 0
			if _, _, err := claude.ReadLines(path, 0, func(line []byte) bool { n += said(line); return true }); err != nil || n == 0 {
				b.Fatal(n, err)
			}
		}
	})
	b.Run("last usage", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := r.ReadBack(path, 4<<20, conversation.Usages, func(*conversation.Entry) bool { return false }); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func bigFile(b *testing.B, size int) string {
	output := strings.Repeat("ok  \tgithub.com/x/y\t0.4s \"cached\"\n", 900)
	var body bytes.Buffer
	for n := 0; body.Len() < size; n++ {
		at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Second).Format(time.RFC3339Nano)
		common := fmt.Sprintf(`"uuid":"u%d","sessionId":"s","cwd":"/work/app","gitBranch":"main","isSidechain":false,"timestamp":%q`, n, at)
		result := fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"tool_use_id":"t%d","type":"tool_result","content":%q}]},"toolUseResult":{"stdout":%q},%s}`+"\n", n, output, output, common)
		fmt.Fprintf(&body, `{"type":"user","message":{"role":"user","content":%q},%s}`+"\n", strings.Repeat("look at the page ", 6), common)
		body.WriteString(result)
		fmt.Fprintf(&body, `{"type":"assistant","message":{"model":"m","role":"assistant","content":[{"type":"text","text":%q}],"usage":{"input_tokens":9}},%s}`+"\n", strings.Repeat("the plan is to change it ", 24), common)
		fmt.Fprintf(&body, `{"type":"assistant","message":{"model":"m","role":"assistant","content":[{"type":"tool_use","id":"t%d","name":"Bash","input":{"command":"make test"}}],"usage":{"input_tokens":9}},%s}`+"\n", n, common)
		body.WriteString(result)
	}
	return put(b, body.String(), b.TempDir(), "s.jsonl")
}
