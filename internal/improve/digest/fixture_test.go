package digest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// now is when every fixture's week ends.
var now = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

// transcript builds a made-up transcript, one record at a time, a minute
// apart from an hour before now unless at is moved.
type transcript struct {
	t       testing.TB
	session string
	cwd     string
	side    bool
	at      time.Time
	n       int
	lines   []string
}

type obj = map[string]any

func newTranscript(t testing.TB, session, cwd string) *transcript {
	return &transcript{t: t, session: session, cwd: cwd, at: now.Add(-time.Hour)}
}

func (b *transcript) add(rec obj) *transcript {
	b.n++
	b.at = b.at.Add(time.Second)
	for k, v := range (obj{
		"uuid": fmt.Sprintf("%s-%d", b.session, b.n), "sessionId": b.session, "cwd": b.cwd, "gitBranch": "main",
		"isSidechain": b.side, "timestamp": b.at.Format("2006-01-02T15:04:05.000Z"),
	}) {
		if _, set := rec[k]; !set {
			rec[k] = v
		}
	}
	line, err := json.Marshal(rec)
	if err != nil {
		b.t.Fatal(err)
	}
	b.lines = append(b.lines, string(line))
	return b
}

func user(content any) obj {
	return obj{"type": "user", "message": obj{"role": "user", "content": content}}
}

func with(rec obj, key string, value any) obj { rec[key] = value; return rec }

// types is the user typing a message.
func (b *transcript) types(text string) *transcript { return b.add(user(text)) }

// says is Claude replying.
func (b *transcript) says(text string) *transcript {
	return b.add(obj{"type": "assistant", "message": obj{"role": "assistant", "model": "claude-x", "content": []obj{{"type": "thinking", "thinking": "hm"}, {"type": "text", "text": text}}}})
}

func (b *transcript) lastTool() string { return fmt.Sprintf("tool-%s-%d", b.session, b.n) }

// calls is Claude calling a tool.
func (b *transcript) calls(name string, input obj) *transcript {
	id := fmt.Sprintf("tool-%s-%d", b.session, b.n+1)
	return b.add(obj{"type": "assistant", "message": obj{"role": "assistant", "content": []obj{{"type": "tool_use", "id": id, "name": name, "input": input}}}})
}

func (b *transcript) bash(command string) *transcript {
	return b.calls("Bash", obj{"command": command})
}

// result is what the last call gave back.
func (b *transcript) result(text string, failed bool) *transcript {
	return b.add(user([]obj{{"type": "tool_result", "tool_use_id": b.lastTool(), "content": text, "is_error": failed}}))
}

const rejectedText = "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). STOP what you are doing and wait for the user to tell you how to proceed."

func (b *transcript) rejected() *transcript { return b.result(rejectedText, true) }

func (b *transcript) interrupted(forTool bool) *transcript {
	text := "[Request interrupted by user]"
	if forTool {
		text = "[Request interrupted by user for tool use]"
	}
	return b.add(user([]obj{{"type": "text", "text": text}}))
}

func (b *transcript) attachment(a obj) *transcript {
	return b.add(obj{"type": "attachment", "attachment": a})
}

func (b *transcript) queued(text, mode string) *transcript {
	return b.attachment(obj{"type": "queued_command", "prompt": text, "commandMode": mode})
}

func (b *transcript) hookError(kind, hook, command string) *transcript {
	return b.attachment(obj{"type": kind, "hookName": hook, "toolUseID": "x", "hookEvent": "PreToolUse", "command": command,
		"blockingError": obj{"blockingError": "zebedee says no", "command": command}, "stderr": "zebedee broke it"})
}

func (b *transcript) compacts() *transcript {
	b.add(obj{"type": "system", "subtype": "compact_boundary", "content": "Conversation compacted"})
	return b.add(with(user("This session is being continued. No, zebedee said that's wrong."), "isCompactSummary", true))
}

func (b *transcript) data() []byte { return []byte(strings.Join(b.lines, "\n") + "\n") }

// save writes the transcript where Claude Code would keep it under root, or
// as a subagent of session parent when that is given.
func (b *transcript) save(root, parent string) string {
	dir := filepath.Join(root, strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, b.cwd))
	path := filepath.Join(dir, b.session+".jsonl")
	if parent != "" {
		path = filepath.Join(dir, parent, "subagents", "agent-"+b.session+".jsonl")
	}
	writeFile(b.t, path, string(b.data()))
	return path
}

func writeFile(t testing.TB, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	// Fixture files are touched when the fixture's week ends.
	if err := os.Chtimes(path, now, now); err != nil {
		t.Fatal(err)
	}
}
