package mcp

import "testing"

// forum_post and forum_read send the project Claude names, and leave it out
// when none is given, so the server uses the tab's own.
func TestForumToolsSendTheProjectNamed(t *testing.T) {
	f := startFake(t)
	f.answers["forum-post"] = "p3"
	f.answers["forum-read"] = []map[string]any{}
	cs := connect(t, "tab1")
	for _, tc := range []struct {
		tool string
		args map[string]any
		op   string
		sent string
	}{
		{"forum_post", map[string]any{"kind": "status", "text": "Bar is full width.", "affects": []string{"main"}, "project": "inout-redesign-implementation"},
			"forum-post", `{"kind":"status","text":"Bar is full width.","affects":["main"],"project":"inout-redesign-implementation"}`},
		{"forum_post", map[string]any{"kind": "note", "text": "Own."}, "forum-post", `{"kind":"note","text":"Own."}`},
		{"forum_post", map[string]any{"kind": "status", "text": "1B: merged.", "summary": "Emails are in.", "needsUser": true}, "forum-post",
			`{"kind":"status","text":"1B: merged.","summary":"Emails are in.","needsUser":true}`},
		{"forum_read", map[string]any{"id": "p7"}, "forum-read", `{"id":"p7"}`},
		{"forum_read", map[string]any{"before": "p249"}, "forum-read", `{"before":"p249"}`},
		{"forum_read", map[string]any{"project": "Redesign", "since": "p2"}, "forum-read", `{"since":"p2","project":"Redesign"}`},
	} {
		before := len(f.got())
		if _, isErr := callTool(t, cs, tc.tool, tc.args); isErr {
			t.Errorf("%s failed", tc.tool)
		}
		calls := f.got()
		if len(calls) != before+1 || calls[before].Op != tc.op || string(calls[before].Args) != tc.sent {
			t.Errorf("%s: the server got %+v, want %s %s", tc.tool, calls[before:], tc.op, tc.sent)
		}
	}
}
