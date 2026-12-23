package claude_test

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
)

// These tests show that the shared reader gives the readers that haven't moved
// onto it what they get now. Each has a small stand-in here, written on the
// shared reader. Context % can be called from here, so both read the same
// made-up conversations and have to agree. Sleep is private to its package, so
// its stand-in is held to what that package's own tests expect. The features
// that have moved are in features_test.go.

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
		// A call whose input looks like a result, and records with a flag but no text.
		agent(`{"type":"text","text":"Writing the fixture."},{"type":"tool_use","id":"n","name":"mcp__x__y","input":{"blocks":[{"type":"tool_result","content":"z"}]}}`),
		`{"type":"user","isMeta":true,"message":{"content":[{"type":"image"}]}}`,
		`{"type":"user","origin":{"kind":"peer"},"message":{"content":[{"type":"image"}]}}`,
		`{"type":"user","message":{"content":[{"type":"image"}]}}`,
		`{"type":"assistant","isMeta":true,"message":{"content":[{"type":"text","text":"flagged reply"}]}}`,
		// The person's own words that look like something else.
		user(`"[Request interrupted, what does that mean?"`),
		user(`"<bash-5.2$ prints this, why?"`),
		user(`"<command-K> does nothing"`),
		user(`"<task-notification id=1>x"`),
		`{"type":"attachment","origin":{"kind":"peer"},"attachment":{"type":"queued_command","prompt":"x","origin":{"kind":"human"}}}`,
	}
	calls := []string{
		`"Bash","input":{"command":"go test ./...","description":"tests"}`,
		`"Read","input":{"file_path":"/work/app/a.go"}`,
		`"Grep","input":{"pattern":"x","path":"/nowhere"}`,
		`"Edit","input":{"file_path":"/work/app/a.go","old_string":"a\nb","new_string":""}`,
		`"Edit","input":{"file_path":"/work/app/a.go","new_string":"no old text"}`,
		`"Write","input":{"file_path":"/work/app/new.go","content":"package new\n"}`,
		`"Write","input":{"content":"nowhere"}`,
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
		flag := ""
		if r.IntN(10) == 0 {
			flag = `"isMeta":true,`
		}
		add(strings.Replace(user(`[{"tool_use_id":"`+call+`","type":"tool_result",`+result+`}`+beside+`]`), `{`, `{`+flag, 1))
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

// Context % (claude.ReadContext).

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

// Whether an idle session may sleep.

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
