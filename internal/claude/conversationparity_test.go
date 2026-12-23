package claude_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/activity"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/improve/digest"
	"github.com/AaronMachin/inout/internal/linkscan"
)

// These tests show that the shared reader gives each of today's nine readers
// what it gets now. Each has a small stand-in here, written on the shared
// reader. Where today's can be called from here, both read the same made-up
// conversations and have to agree. The rest (links, digest, harness_history
// and sleep) are private to their packages, so their stand-ins are held to what
// those packages' own tests expect.

func said(line []byte) int {
	if _, ok := digest.Said(line); ok {
		return 1
	}
	return 0
}

// made is a made-up conversation of n steps, of every kind of record the
// readers treat differently, in an order picked by r.
func made(r *rand.Rand, session string, n int) string {
	var b strings.Builder
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	id := 0
	add := func(rec string) {
		id++
		at = at.Add(time.Second)
		common := fmt.Sprintf(`,"uuid":"%s-%d","sessionId":%q,"cwd":"/work/app","gitBranch":"branch-%d","timestamp":%q}`,
			session, id, session, id/20, at.Format("2006-01-02T15:04:05.000Z"))
		b.WriteString(strings.TrimSuffix(rec, "}") + common + "\n")
	}
	user := func(content string) string {
		return `{"type":"user","message":{"role":"user","content":` + content + `}}`
	}
	flagged := func(flags string) string {
		return `{"type":"user",` + flags + `,"message":{"role":"user","content":"not typed"}}`
	}
	agent := func(blocks string) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"model":"m-%d","role":"assistant","content":[%s],"usage":{"input_tokens":%d,"cache_read_input_tokens":7}}}`, id%3, blocks, id)
	}
	plain := []string{
		user(`"fix the sign-in page"`),
		user(`[{"type":"text","text":"look at this"},{"type":"image","source":{}},{"type":"text","text":"and this"}]`),
		user(`"  spaced  "`),
		user(`"look<system-reminder>quoted \"type\":\"tool_result\"</system-reminder>"`),
		user(`"<bash-input>make test</bash-input>"`),
		user(`"<bash-stdout>ok</bash-stdout><bash-stderr></bash-stderr>"`),
		user(`"<command-name>/clear</command-name>"`),
		user(`"<command-message>x</command-message>"`),
		user(`"<local-command-stdout>x</local-command-stdout>"`),
		user(`"<system-reminder>x</system-reminder>"`),
		user(`"<task-notification>x"`),
		user(`"<teammate-message id=\"a\">x"`),
		user(`"<some-tag>x"`),
		user(`"<pasted_content>x</pasted_content>"`),
		user("\"You are `1B1 Sign-in`. Read the brief\""),
		user(`"New forum post for you from main, status: x"`),
		user(`"This session is being continued from a previous conversation"`),
		user(`[{"type":"text","text":"[Request interrupted by user]"}]`),
		flagged(`"isMeta":true`), flagged(`"isSynthetic":true`), flagged(`"isCompactSummary":true`), flagged(`"isSidechain":true`),
		flagged(`"origin":{"kind":"peer"}`), flagged(`"origin":{"kind":"task-notification"}`), flagged(`"origin":{"kind":"human"}`),
		agent(`{"type":"thinking","thinking":"hm"},{"type":"text","text":"It's the cookie, see https://example.com/a"}`),
		agent(`{"type":"thinking","thinking":"hm"}`),
		`{"type":"assistant","isSidechain":true,"message":{"model":"m","content":[{"type":"text","text":"a helper's"}],"usage":{"input_tokens":1}}}`,
		`{"type":"assistant","message":{"model":"<synthetic>","content":[{"type":"text","text":"API Error"}]}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"and the docs","commandMode":"prompt"}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"make lint","commandMode":"bash"}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"x","commandMode":"task-notification"}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"x","origin":{"kind":"peer"}}}`,
		`{"type":"attachment","attachment":{"type":"hook_additional_context","content":["from a hook"]}}`,
		`{"type":"attachment","attachment":{"type":"hook_blocking_error","hookName":"PreToolUse:Bash","command":"a.sh"}}`,
		`{"type":"system","subtype":"compact_boundary","content":"Conversation compacted"}`,
		`{"type":"system","subtype":"local_command","content":"<command-name>/model</command-name>"}`,
		`{"type":"system","subtype":"informational","content":"See https://skipped.example/system"}`,
		`{"type":"mode","mode":"normal"}`,
	}
	calls := []string{
		`"Bash","input":{"command":"go test ./...","description":"tests"}`,
		`"Read","input":{"file_path":"/work/app/a.go"}`,
		`"Grep","input":{"pattern":"x","path":"/nowhere"}`,
		`"Edit","input":{"file_path":"/work/app/a.go","old_string":"a\nb","new_string":""}`,
		`"Edit","input":{"file_path":"/work/app/a.go","new_string":"no old text"}`,
		`"Write","input":{"file_path":"/work/app/new.go","content":"package new\n"}`,
		`"MultiEdit","input":{"file_path":"/work/app/b.go","edits":[{"old_string":"one","new_string":"two"},{"old_string":"three","new_string":"four"}]}`,
		`"WebFetch","input":{"url":"https://example.com/doc?a=1&b=2","prompt":"sum it up","n":12345678901234567890}`,
		`"ScheduleWakeup","input":{"delaySeconds":60}`,
	}
	results := []string{
		`"content":"ok  example.com/a\n"`,
		`"is_error":false,"content":[{"type":"text","text":"part one"},{"type":"text","text":"part two"}]`,
		`"is_error":true,"content":"Exit code 1\nboom"`,
		`"is_error":true,"content":"The user doesn't want to proceed with this tool use. The tool use was rejected."`,
	}
	for range n {
		if r.IntN(3) > 0 {
			add(plain[r.IntN(len(plain))])
			continue
		}
		call, result := fmt.Sprintf("call-%d", id), results[r.IntN(len(results))]
		add(agent(`{"type":"text","text":"Trying."},{"type":"tool_use","id":"` + call + `","name":` + calls[r.IntN(len(calls))] + `}`))
		if r.IntN(8) == 0 {
			continue // still running, or lost
		}
		beside := ""
		if r.IntN(4) == 0 {
			beside = `,{"type":"text","text":"beside a result"}`
		}
		add(user(`[{"tool_use_id":"` + call + `","type":"tool_result",` + result + `}` + beside + `]`))
	}
	return b.String()
}

// conversations are the made-up conversations the comparisons read: whole ones
// of many sizes, and ones whose last line is half written or has no end yet.
func conversations(t *testing.T, each func(body string)) {
	t.Helper()
	for seed := range uint64(30) {
		r := rand.New(rand.NewPCG(seed, 7))
		body := made(r, "s", 1+r.IntN(60))
		each(body)
		each(strings.TrimSuffix(body, "\n"))
		each(body[:len(body)-1-r.IntN(60)])
	}
}

// 1 and 2: the timeline (activity.Read) and Changes (activity.ReadEdits).

const timelineBytes, timelineEvents = 8 << 20, 200

func timeline(t *testing.T, r conversation.Reader, src conversation.Source, session string, textMax int, editsOnly bool) activity.Result {
	t.Helper()
	var out activity.Result
	failed := map[string]conversation.Status{}
	sub := src.Parent != ""
	cut, err := r.ReadBack(src.Path, timelineBytes, conversation.Everything, func(e *conversation.Entry) bool {
		if e.Bad || e.Provisional {
			out.Partial = true
			return true
		}
		if e.Conversation != session || e.Subagent && !sub || e.Queued || e.Role == conversation.RoleSystem {
			return true
		}
		if e.Has(conversation.ToolResult) {
			for _, p := range e.Parts {
				if p.Kind == conversation.ToolResult && p.Result.CallID != "" {
					failed[p.Result.CallID] = p.Result.Status
				}
			}
			return true
		}
		for _, p := range slices.Backward(e.Parts) {
			ev := activity.Event{At: e.Time, Sub: sub}
			var events []activity.Event
			switch p.Kind {
			case conversation.Message:
				text := strings.TrimSpace(p.Text)
				if editsOnly || text == "" || !shownOnTimeline(p, text) {
					continue
				}
				ev.Label, ev.Detail = "Reply", clipped(text, 2048)
				if e.Role == conversation.RoleUser {
					ev.Label = "Prompt"
				}
			case conversation.ToolCall:
				ev.Label, ev.Path = clipped(p.Call.Name, 2048), clipped(p.Call.Path, 2048)
				status, found := failed[p.Call.ID]
				delete(failed, p.Call.ID)
				switch {
				case !found:
					ev.Detail = "No result recorded"
				case status != conversation.OK:
					ev.Detail = "Failed"
				default:
					ev.Detail = "Completed"
					for _, c := range slices.Backward(p.Call.Edits) {
						one := ev
						one.Edited, one.Written = true, c.Whole
						one.Before, one.After = clipped(c.Before, textMax), clipped(c.After, textMax)
						one.Clipped = one.Before != record.Redact(c.Before) || one.After != record.Redact(c.After)
						events = append(events, one)
					}
				}
				if editsOnly && len(events) == 0 {
					continue
				}
			default:
				continue
			}
			if len(events) == 0 {
				events = []activity.Event{ev}
			}
			for _, ev := range events {
				if len(out.Events) == timelineEvents {
					out.Partial = true
					return false
				}
				out.Events = append(out.Events, ev)
			}
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	out.Partial = out.Partial || cut
	return out
}

// shownOnTimeline is what the timeline shows as said today. It shows a ! command, what
// one printed, a tag it doesn't know and InOut's own messages as prompts, which
// the origin would let it stop doing. A message that starts with a reminder is
// left out whole, though the person can have typed the rest.
func shownOnTimeline(p conversation.Part, text string) bool {
	switch p.Origin {
	case conversation.Session, conversation.TaskNotice, conversation.Summary, conversation.Program:
		return false
	case conversation.Injected:
		return p.Guessed && !strings.HasPrefix(text, "<system-reminder>")
	case conversation.Command, conversation.CommandOutput, conversation.Person:
		for _, start := range []string{"<command-name>", "<local-command-", "<system-reminder>"} {
			if strings.HasPrefix(text, start) {
				return false
			}
		}
	}
	return true
}

func clipped(s string, n int) string {
	if s = record.Redact(s); len(s) <= n {
		return s
	}
	for !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func TestTimelineAndChangesGetWhatTheyGetToday(t *testing.T) {
	root := t.TempDir()
	r := claude.NewReader(root)
	edits := 0
	compare := func(name string, got, want activity.Result) {
		t.Helper()
		if got.Partial != want.Partial || len(got.Events) != len(want.Events) {
			t.Fatalf("%s: %d events, partial %v; today %d, %v", name, len(got.Events), got.Partial, len(want.Events), want.Partial)
		}
		for i := range want.Events {
			if got.Events[i] != want.Events[i] {
				t.Fatalf("%s: event %d is\n%+v\ntoday\n%+v", name, i, got.Events[i], want.Events[i])
			}
		}
	}
	check := func(body string) {
		put(t, body, root, "-work", "s.jsonl")
		src, err := r.Find("s", "")
		if err != nil {
			t.Fatal(err)
		}
		today, err := activity.Read(t.Context(), root, "s")
		if err != nil {
			t.Fatal(err)
		}
		compare("timeline", timeline(t, r, src, "s", 2048, false), today)

		if today, err = activity.ReadEdits(t.Context(), root, "s"); err != nil {
			t.Fatal(err)
		}
		// The subagents' beside the session's own, newest first.
		got := timeline(t, r, src, "s", 16<<10, true)
		subs, _, err := r.Subagents(src.Path)
		if err != nil || len(subs) != 1 {
			t.Fatal(subs, err)
		}
		for _, sub := range subs {
			theirs := timeline(t, r, sub, "s", 16<<10, true)
			got.Events, got.Partial = append(got.Events, theirs.Events...), got.Partial || theirs.Partial
		}
		slices.SortStableFunc(got.Events, func(a, b activity.Event) int { return b.At.Compare(a.At) })
		if len(got.Events) > timelineEvents {
			got.Events, got.Partial = got.Events[:timelineEvents], true
		}
		compare("changes", got, today)
		edits += len(got.Events)
	}
	put(t, strings.ReplaceAll(made(rand.New(rand.NewPCG(3, 3)), "s", 80), `{"type"`, `{"isSidechain":true,"type"`), root, "-work", "s", "subagents", "agent-1.jsonl")
	conversations(t, check)
	check(made(rand.New(rand.NewPCG(4, 4)), "s", 3000)) // more than either shows
	check(strings.ReplaceAll(made(rand.New(rand.NewPCG(5, 5)), "s", 60), "package new", strings.Repeat("界", 9000)))
	check("malformed\n" + made(rand.New(rand.NewPCG(6, 6)), "other", 60) + made(rand.New(rand.NewPCG(6, 6)), "s", 60))
	if edits < 200 {
		t.Fatalf("only %d edits compared", edits)
	}
}

// 3: palette history search (digest.Said, through internal/said).

func TestSearchGetsWhatItGetsToday(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	n := 0
	conversations(t, func(body string) {
		put(t, body, path)
		var today, got []digest.Message
		end, _, err := claude.ReadLines(path, 0, func(line []byte) bool {
			if m, ok := digest.Said(line); ok {
				today = append(today, m)
			}
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
		next, err := claude.NewReader("").Read(path, 0, conversation.Messages, func(e *conversation.Entry) bool {
			m := digest.Message{At: e.Time, Text: e.Typed}
			if e.Role == conversation.RoleAgent && e.Parts[0].Origin == conversation.Agent {
				m.Claude, m.Text = true, strings.TrimSpace(e.Words())
			}
			if m.Text != "" && !e.Subagent && !e.Provisional {
				got = append(got, m)
			}
			return true
		})
		if err != nil || int64(next) != end || !reflect.DeepEqual(got, today) {
			t.Fatalf("read to %d, today %d, %v\ngot   %+v\ntoday %+v", next, end, err, got, today)
		}
		n += len(got)
	})
	if n < 200 {
		t.Fatalf("only %d messages compared", n)
	}
}

// 4: the weekly digest (digest's scan).

// signs are what the digest counts, as "kind: detail". It works the detail out
// further (which command, what sort of error) from the same words.
func signs(t *testing.T, path string, subagent bool) (out []string, bad int) {
	t.Helper()
	tools := map[string]string{}
	doing, rejected := "", false
	add := func(kind, detail string) { out = append(out, kind+": "+detail) }
	_, err := claude.NewReader("").Read(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if e.Bad {
			if !e.Provisional {
				bad++
			}
			return true
		}
		side := subagent || e.Subagent
		if e.Queued && side {
			return true
		}
		if e.Role == conversation.RoleAgent && e.Model != "<synthetic>" {
			rejected = false
		}
		for _, p := range e.Parts {
			switch p.Kind {
			case conversation.Message:
				if p.Origin == conversation.Agent && e.Role == conversation.RoleAgent {
					doing = "writing a reply"
				}
				if !side && !e.Has(conversation.ToolResult) || e.Role == conversation.RoleSystem {
					for _, c := range p.Commands {
						add("own command", c)
					}
				}
			case conversation.Interruption:
				if !side && !rejected && (p.Guessed || p.Origin != conversation.Injected && p.Origin != conversation.Summary) {
					add("interruption", cmp.Or(doing, "starting"))
				}
			case conversation.ToolCall:
				doing = p.Call.Name
				tools[p.Call.ID] = doing
				if p.Call.Kind == conversation.Shell {
					add("command", p.Call.Command)
				}
			case conversation.ToolResult:
				switch p.Result.Status {
				case conversation.Rejected:
					rejected = true
					add("rejection", tools[p.Result.CallID])
				case conversation.Failed:
					add("error", tools[p.Result.CallID]+", "+p.Result.Text)
				}
			case conversation.Compaction:
				if !side {
					add("compaction", "")
				}
			case conversation.HookError:
				add("hook", fmt.Sprintf("%s %s %v", p.Hook.Name, p.Hook.Command, p.Hook.Blocked))
			}
		}
		if e.Typed != "" && !side {
			add("typed", e.Typed)
			rejected, doing = false, ""
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, bad
}

func TestDigestGetsWhatItGetsToday(t *testing.T) {
	const refused = "The user doesn't want to proceed with this tool use. The tool use was rejected."
	user := func(text string) string {
		b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": text}})
		return string(b)
	}
	call := func(id, name, input string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}]}}`
	}
	result := func(id, text string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","is_error":true,"content":"` + text + `"}]}}`
	}
	const interrupted = "[Request interrupted by user for tool use]"
	// In the shapes of digest's own scan_test.go.
	body := strings.Join([]string{
		user("first typed"),
		user("<system-reminder>a</system-reminder>second typed"),
		user("<ide_selection>The user selected a"),
		user("You are `0D1 Weekly digest`. Read the brief"),
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"third typed"}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"x","commandMode":"task-notification"}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"make lint","commandMode":"bash"}}`,
		user("<bash-input>make test</bash-input>"),
		`{"type":"system","subtype":"local_command","content":"<bash-input>git status</bash-input>"}`,
		call("a", "Bash", `{"command":"go build"}`),
		result("a", "Exit code 2"),
		user(interrupted),
		call("b", "Edit", `{}`),
		result("b", refused),
		user(interrupted), // part of turning the call down
		call("c", "Write", `{}`),
		result("c", refused+" This call was stopped while running."),
		user(interrupted),
		`{"type":"assistant","message":{"model":"<synthetic>","content":"API Error"}}`,
		`{"type":"system","subtype":"compact_boundary"}`,
		`{"type":"user","isCompactSummary":true,"message":{"content":"This session is being continued. No, that's wrong."}}`,
		`{"type":"attachment","attachment":{"type":"hook_blocking_error","hookName":"PreToolUse:Bash","blockingError":{"command":"guard.sh"}}}`,
		"malformed",
		user("half a li")[:30],
	}, "\n")
	path := put(t, body, t.TempDir(), "s.jsonl")
	got, bad := signs(t, path, false)
	want := []string{
		"typed: first typed", "typed: second typed", "typed: third typed",
		"own command: make lint", "own command: make test", "own command: git status",
		"command: go build", "error: Bash, Exit code 2", "interruption: Bash",
		"rejection: Edit", "interruption: Write", "compaction: ", "hook: PreToolUse:Bash guard.sh true",
	}
	if !slices.Equal(got, want) || bad != 1 {
		t.Fatalf("%d bad\ngot  %q\nwant %q", bad, got, want)
	}
	got, _ = signs(t, path, true)
	want = []string{"own command: git status", "command: go build", "error: Bash, Exit code 2", "rejection: Edit", "hook: PreToolUse:Bash guard.sh true"}
	if !slices.Equal(got, want) {
		t.Fatalf("a subagent's\ngot  %q\nwant %q", got, want)
	}
}

// 5: links.

func linksIn(t *testing.T, path string) []string {
	t.Helper()
	var out []string
	found := func(e *conversation.Entry, links []linkscan.Link) {
		for _, l := range links {
			out = append(out, fmt.Sprintf("%s:%d %s", l.Text, l.Line, e.Time.Format(time.DateTime)))
		}
	}
	_, err := claude.NewReader("").Read(path, 0, conversation.Messages|conversation.Calls|conversation.Results, func(e *conversation.Entry) bool {
		if e.Queued || e.Role == conversation.RoleSystem || e.Provisional {
			return true
		}
		for _, p := range e.Parts {
			switch p.Kind {
			case conversation.Message, conversation.Interruption:
				found(e, linkscan.Find(p.Text))
			case conversation.ToolCall:
				var input any
				json.Unmarshal(p.Call.Input, &input)
				for _, s := range stringsIn(input) {
					found(e, linkscan.FindURLs(s))
				}
			case conversation.ToolResult:
				found(e, linkscan.FindURLs(p.Result.Text))
			}
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func stringsIn(v any) []string {
	var out []string
	switch v := v.(type) {
	case string:
		out = []string{v}
	case []any:
		for _, x := range v {
			out = append(out, stringsIn(x)...)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			out = append(out, stringsIn(v[k])...)
		}
	}
	return out
}

func TestLinksGetWhatTheyGetToday(t *testing.T) {
	// The lines of links' own testdata/transcript.jsonl and transcript_test.go.
	body := `{"type":"summary","summary":"See https://skipped.example/summary","leafUuid":"a"}
{"type":"assistant","timestamp":"2026-12-15T10:00:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Opened https://github.com/o/r/pull/5 and changed internal/x.go:3."},{"type":"tool_use","id":"x","name":"Bash","input":{"command":"grep -n foo internal/y.go","also":["https://example.com/in"]}}]}}
{"type":"user","timestamp":"2026-12-15T10:01:00.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"internal/y.go:1:foo https://example.com/a\n"}]}}
{"type":"system","timestamp":"2026-12-15T10:01:30.000Z","content":"https://skipped.example/system"}
{"type":"attachment","attachment":{"type":"queued_command","prompt":"https://skipped.example/queued"}}
{"type":"user","timestamp":"2026-12-15T10:02:00.000Z","message":{"role":"user","content":"Here it is: https://claude.ai/artifact/abc123"}}
{"type":"user","isMeta":true,"timestamp":12,"message":{"content":"a skill's https://example.com/skill"}}
{"type":"assistant","isSidechain":true,"timestamp":"yesterday","message":{"content":"https://example.com/sub"}}
{"type":"assistant","message":{"content":"https://skipped.example/unfinished"}}`
	got := linksIn(t, put(t, body, t.TempDir(), "s.jsonl"))
	const zero = "0001-01-01 00:00:00"
	want := []string{
		"https://github.com/o/r/pull/5:0 2026-12-15 10:00:00", "internal/x.go:3 2026-12-15 10:00:00", "https://example.com/in:0 2026-12-15 10:00:00",
		"https://example.com/a:0 2026-12-15 10:01:00", "https://claude.ai/artifact/abc123:0 2026-12-15 10:02:00",
		"https://example.com/skill:0 " + zero, "https://example.com/sub:0 " + zero,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// 6: Claude's record and Ask cards (record.ReadTurn).

func turn(t *testing.T, path string) (string, bool) {
	t.Helper()
	var after []conversation.Entry
	prompt, branch, found := "", "", false
	_, err := claude.NewReader("").ReadBack(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if e.Bad || e.Queued || e.Role == conversation.RoleSystem {
			return true
		}
		branch = cmp.Or(branch, e.Branch)
		if prompt, found = asPrompt(e); found {
			return false
		}
		after = append(after, *e)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		return "", false
	}
	var lines []string
	tools := map[string]string{}
	edited := map[string]string{"Edit": "Edited", "MultiEdit": "Edited", "Write": "Wrote", "NotebookEdit": "Edited"}
	quiet := []string{"Read", "Grep", "Glob", "LS", "TodoWrite", "ToolSearch"}
	for _, e := range slices.Backward(after) {
		if e.Subagent {
			continue
		}
		for _, p := range e.Parts {
			switch {
			case p.Kind == conversation.Message && e.Role == conversation.RoleAgent && strings.TrimSpace(p.Text) != "":
				lines = append(lines, "Claude: "+strings.TrimSpace(record.Redact(p.Text)))
			case p.Kind == conversation.ToolCall:
				tools[p.Call.ID] = p.Call.Name
				switch name := p.Call.Name; {
				case p.Call.Kind == conversation.Shell:
					lines = append(lines, "$ "+short(p.Call.Command, 400))
				case edited[name] != "":
					lines = append(lines, edited[name]+" "+cmp.Or(p.Call.Path, "?"))
				case !slices.Contains(quiet, name):
					lines = append(lines, "Tool "+name+": "+short(sorted(t, p.Call.Input), 200))
				}
			case p.Kind == conversation.ToolResult:
				name, known := tools[p.Result.CallID]
				failed, text := p.Result.Status != conversation.OK, strings.TrimSpace(p.Result.Text)
				switch {
				case name == "Bash" && failed:
					lines = append(lines, "  -> failed: "+text)
				case name == "Bash":
					lines = append(lines, "  -> ok: "+text)
				case failed:
					if !known {
						name = "tool"
					}
					lines = append(lines, "  -> "+name+" failed: "+text)
				case known && edited[name] == "" && !slices.Contains(quiet, name):
					lines = append(lines, "  -> "+short(text, 200))
				}
			}
		}
	}
	head := "User: " + short(strings.TrimSpace(prompt), record.MaxPrompt)
	if branch != "" {
		head = "Branch: " + branch + "\n" + head
	}
	body := strings.Join(lines, "\n")
	if len(head)+len(body) > record.MaxTurn {
		body = "(earlier part of the turn left out)\n…" + body[len(body)-(record.MaxTurn-len(head)):]
	}
	return head + "\n" + body, true
}

// asPrompt is what the record takes for a prompt today: also a slash command, a
// compaction's summary and a teammate's message, which the origin would let it
// pass over.
func asPrompt(e *conversation.Entry) (string, bool) {
	if e.Role != conversation.RoleUser || e.Subagent || e.Has(conversation.ToolResult) || len(e.Parts) == 0 {
		return "", false
	}
	for _, p := range e.Parts {
		if p.Kind == conversation.Other {
			continue
		}
		if p.Origin == conversation.TaskNotice || !p.Guessed && (p.Origin == conversation.Session || p.Origin == conversation.Injected) || p.Kind == conversation.Interruption {
			return "", false
		}
		break // it looks at how the whole message starts
	}
	return e.Words(), true
}

func short(s string, n int) string {
	if s = record.Redact(s); len(s) <= n {
		return s
	}
	return s[:n] + " …"
}

// sorted is a call's input as the record shows it.
func sorted(t *testing.T, input json.RawMessage) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func TestRecordGetsWhatItGetsToday(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	n := 0
	check := func(body string) {
		put(t, body, path)
		today, ok, err := record.ReadTurn(path)
		if err != nil {
			t.Fatal(err)
		}
		got, found := turn(t, path)
		if found != ok || got != today {
			t.Fatalf("got %v\n%s\ntoday %v\n%s", found, got, ok, today)
		}
		if ok {
			n++
		}
	}
	conversations(t, check)
	// A turn longer than the 4 MB read first, and longer than is kept.
	reply := `{"type":"assistant","message":{"content":[{"type":"text","text":"` + strings.Repeat("f", 1000) + `"}]}}` + "\n"
	check(`{"type":"user","message":{"content":"early prompt"}}` + "\n" + strings.Repeat(reply, 5<<10))
	if n < 60 {
		t.Fatalf("only %d turns compared", n)
	}
}

// 7: context % (claude.ReadContext).

func TestContextGetsWhatItGetsToday(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	windows := map[string]int{"m-0": 100, "m-1": 101, "m-2": 102}
	n := 0
	check := func(body string) {
		put(t, body, path)
		today, ok := claude.ReadContext(path, "", windows)
		var got claude.Context
		found := false
		if _, err := claude.NewReader("").ReadBack(path, 4<<20, conversation.Usages, func(e *conversation.Entry) bool {
			if e.Subagent {
				return true
			}
			got, found = claude.Context{Used: e.Usage.Context, Window: windows[e.Model]}, true
			return false
		}); err != nil {
			t.Fatal(err)
		}
		if found != ok || got != today {
			t.Fatalf("got %+v %v, today %+v %v", got, found, today, ok)
		}
		if ok {
			n++
		}
	}
	conversations(t, check)
	check(`{"type":"assistant","message":{"model":"m-1","usage":{"input_tokens":1}}}` + "\n" +
		strings.Repeat(`{"type":"user","message":{"content":"`+strings.Repeat("y", 1000)+`"}}`+"\n", 5000)) // beyond the 4 MB
	if n < 60 {
		t.Fatalf("only %d compared", n)
	}
}

// 8: harness_history.

func TestHarnessHistoryGetsWhatItGetsToday(t *testing.T) {
	root := t.TempDir()
	put(t, `{"type":"mode","mode":"normal"}
{"type":"mode","timestamp":"2026-12-01T09:00:00Z"}
{"type":"user","timestamp":"2026-12-02T09:00:00Z","message":{"content":"What's happening with AB-616?"}}
{"type":"assistant","timestamp":"2026-12-02T09:00:05Z","message":{"content":[{"type":"thinking","thinking":"ab-616 is in the thinking"},{"type":"text","text":"Nothing yet.\n  AB-616 has two sessions waiting."}]}}
{"type":"user","timestamp":"2026-12-02T09:01:00Z","message":{"content":[{"type":"tool_result","content":"AB-616 tool output"},{"type":"text","text":"ab-616 beside it"}]}}
{"type":"attachment","attachment":{"type":"queued_command","prompt":"ab-616 queued"}}
{"type":"user","isMeta":true,"message":{"content":"ab-616 in a skill"}}
{"type":"assistant","message":{"content":"ab-616, not ended"}}`, root, "-work-harness", "old.jsonl")
	r := claude.NewReader(root)
	list, _, err := r.List(conversation.Query{Cwd: "/work/harness"})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	var got []string
	date := ""
	if _, err := r.Read(list[0].Path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if date == "" && !e.Time.IsZero() {
			date = e.Time.Format(time.DateOnly)
		}
		who := map[conversation.Role]string{conversation.RoleUser: "A", conversation.RoleAgent: "harness"}[e.Role]
		if who == "" || e.Queued {
			return true
		}
		for _, l := range strings.Split(e.Words(), "\n") {
			if l = strings.TrimSpace(l); strings.Contains(strings.ToLower(l), "ab-616") {
				got = append(got, date+" "+who+": "+l)
			}
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"2026-12-01 A: What's happening with AB-616?",
		"2026-12-01 harness: AB-616 has two sessions waiting.",
		"2026-12-01 A: ab-616 beside it",
		"2026-12-01 A: ab-616 in a skill",
		"2026-12-01 harness: ab-616, not ended",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// 9: whether an idle session may sleep.

func TestSleepGetsWhatItGetsToday(t *testing.T) {
	line := func(tool string) string {
		return `{"type":"assistant","message":{"content":[{"type":"text","text":"x"},{"type":"tool_use","name":"` + tool + `","input":{}}]}}`
	}
	root := t.TempDir()
	r := claude.NewReader(root)
	for i, c := range []struct {
		name, main, sub, nested string
		want                    bool
	}{
		{"none", line("Bash") + "\n", line("Read") + "\n", "", false},
		{"the name in what was said", `{"type":"user","message":{"content":"\"tool_use\" ScheduleWakeup"}}` + "\n", "", "", false},
		{"a timer", line("Bash") + "\n" + line("ScheduleWakeup") + "\n", "", "", true},
		{"a watch, in a last line with no end", line("mcp__x__watch"), "", "", true},
		{"a subagent's", "", line("Monitor") + "\n", "", true},
		{"a workflow's agent's", "", "", line("CronCreate") + "\n", true},
	} {
		s := fmt.Sprintf("s%d", i)
		path := put(t, c.main, root, "-work", s+".jsonl")
		put(t, c.sub, root, "-work", s, "subagents", "agent-1.jsonl")
		put(t, c.nested, root, "-work", s, "subagents", "workflows", "wf_1", "agent-2.jsonl")
		subs, unread, err := r.Subagents(path)
		if err != nil || unread != 0 {
			t.Fatal(unread, err)
		}
		timers := false
		for _, src := range append(subs, conversation.Source{Path: path}) {
			if _, err := r.Read(src.Path, 0, conversation.Calls, func(e *conversation.Entry) bool {
				timers = timers || slices.ContainsFunc(e.Parts, func(p conversation.Part) bool { return p.Call.Kind == conversation.Timer })
				return !timers
			}); err != nil {
				t.Fatal(err)
			}
		}
		if timers != c.want {
			t.Errorf("%s: %v", c.name, timers)
		}
	}
}
