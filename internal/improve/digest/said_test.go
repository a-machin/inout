package digest

import "testing"

func TestSaid(t *testing.T) {
	for _, c := range []struct {
		name, line, want string
		claude           bool
	}{
		{"typed", `{"type":"user","timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":"move the certificate"}}`, "move the certificate", false},
		{"typed in blocks, with a reminder", `{"type":"user","message":{"content":[{"type":"text","text":"look<system-reminder>secret</system-reminder>"}]}}`, "look", false},
		{"Claude", `{"type":"assistant","message":{"model":"m","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"It has to be in us-east-1."},{"type":"tool_use","name":"Bash","input":{"command":"ls"}}]}}`, "It has to be in us-east-1.", true},
		{"typed while Claude worked", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"and the docs"}}`, "and the docs", false},
		{"a tool's output", `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"x","content":"certificate"}]}}`, "", false},
		{"only a tool call", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{}}]}}`, "", false},
		{"a skill's text", `{"type":"user","isMeta":true,"message":{"content":"certificate"}}`, "", false},
		{"a compaction summary", `{"type":"user","isCompactSummary":true,"message":{"content":"certificate"}}`, "", false},
		{"a subagent", `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"certificate"}]}}`, "", false},
		{"another session", `{"type":"user","origin":{"kind":"peer"},"message":{"content":"certificate"}}`, "", false},
		{"Claude Code's own", `{"type":"assistant","message":{"model":"<synthetic>","content":[{"type":"text","text":"API error"}]}}`, "", false},
		{"an interruption", `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, "", false},
		{"not JSON", `{"type":"user"`, "", false},
	} {
		m, ok := Said([]byte(c.line))
		if ok != (c.want != "") || m.Text != c.want || m.Claude != c.claude {
			t.Errorf("%s: %+v %v", c.name, m, ok)
		}
	}
	m, _ := Said([]byte(`{"type":"user","timestamp":"2026-12-09T10:00:00Z","message":{"content":"hi"}}`))
	if m.At.Unix() != 1796810400 {
		t.Errorf("at %d", m.At.Unix())
	}
}
