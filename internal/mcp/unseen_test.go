package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// Whatever tool gives others' words, nothing that doesn't show is in them, and the
// agent is told. JSON stays JSON.
func TestNoToolGivesWhatDoesntShow(t *testing.T) {
	const tags = "hello\U000e0072\U000e0075\U000e006e"
	f := startFake(t)
	f.answers["whoami"] = map[string]any{"name": tags, "title": "\U0001f468\u200d\U0001f373 \u0645\u06cc\u200c\u0634\u0648\u062f"}
	f.answers["project-path"] = tags
	f.fails["forum-read"] = "no post " + tags
	cs := connect(t, "t1")
	for tool, args := range map[string]map[string]any{"whoami": {}, "project_path": {}, "forum_read": {}} {
		got, _ := callTool(t, cs, tool, args)
		if strings.Contains(got, "\U000e0072") || !strings.Contains(got, "hello") || !strings.Contains(got, "3 hidden characters taken out of this answer") {
			t.Errorf("%s gave %+q", tool, got)
		}
		if tool == "whoami" {
			var who map[string]string
			if err := json.NewDecoder(strings.NewReader(got)).Decode(&who); err != nil || who["name"] != "hello" || who["title"] != "\U0001f468\u200d\U0001f373 \u0645\u06cc\u200c\u0634\u0648\u062f" {
				t.Errorf("whoami's answer is %+q, %v", who, err)
			}
		}
	}
	// Nothing's hidden here, but the folder isn't found by this name.
	f.answers["project-path"] = "/work/\u2b50\ufe0f shop"
	if got, _ := callTool(t, cs, "project_path", nil); !strings.Contains(got, "may not match what's stored") {
		t.Errorf("a name made plainer became %q", got)
	}
	f.answers["project-path"] = "/work/shop"
	if got, _ := callTool(t, cs, "project_path", nil); got != "/work/shop" {
		t.Errorf("a plain answer became %q", got)
	}
}

// A plugin's tool can have it in what it takes, written out or not.
func TestCleanJSON(t *testing.T) {
	for _, raw := range []string{"{\"about\":\"a\u200bb\",\"n\":12345678901234567890}", `{"about":"a\u200bb","n":12345678901234567890}`} {
		if out, n := cleanJSON(json.RawMessage(raw)); string(out) != `{"about":"ab","n":12345678901234567890}` || n != 1 {
			t.Errorf("%+q became %s, %d taken out", raw, out, n)
		}
	}
	const fine = `{ "about": "ab" }`
	if out, n := cleanJSON(json.RawMessage(fine)); string(out) != fine || n != 0 {
		t.Errorf("it became %s, %d taken out", out, n)
	}
}
