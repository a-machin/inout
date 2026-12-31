package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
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
	// A folder's name isn't changed, or it couldn't be found.
	for _, path := range []string{"/work/\u2b50\ufe0f shop", "/work/shop"} {
		f.answers["project-path"] = path
		if got, _ := callTool(t, cs, "project_path", nil); got != path {
			t.Errorf("%+q became %+q", path, got)
		}
	}
	const odd = "/work/a\u200b shop"
	f.answers["project-path"] = odd
	f.answers["whoami"] = map[string]any{"name": "a\u200b", "cwd": odd}
	for _, tool := range []string{"project_path", "whoami"} {
		if got, _ := callTool(t, cs, tool, nil); !strings.Contains(got, odd) || !strings.Contains(got, "a path in this answer has hidden characters in it") {
			t.Errorf("%s gave %+q", tool, got)
		}
	}
}

// Words in a terminal code are written another way in JSON, and are found all the same.
func TestNoToolGivesWordsInACode(t *testing.T) {
	f := startFake(t)
	cs := connect(t, "t1")
	for _, code := range []string{"\x1b]0;SECRET\x07", "\x1b_SECRET\x1b\\", "\x1bPSECRET\x1b\\"} {
		f.mu.Lock()
		f.answers["forum-read"] = []any{map[string]any{"id": "p1", "text": "All fine." + code + " Thanks."}}
		f.mu.Unlock()
		got, _ := callTool(t, cs, "forum_read", nil)
		if strings.Contains(got, "SECRET") || !strings.Contains(got, `"All fine. Thanks."`) || !strings.Contains(got, "hidden characters taken out of this answer") {
			t.Errorf("%+q gave %+q", code, got)
		}
	}
}

// The user's own posts and cards come as they wrote them. One that only says it's
// theirs, or that was edited since, doesn't.
func TestToolsLeaveTheUsersWordsAlone(t *testing.T) {
	f := startFake(t)
	cs := connect(t, "t1")
	const words = "a\u200bb"
	user, session := map[string]any{"tab": "", "key": "A"}, map[string]any{"tab": "t9", "key": "A"}
	for _, c := range []struct {
		one  map[string]any
		kept bool
	}{
		{map[string]any{"from": user, "text": words}, true},
		{map[string]any{"from": "A", "summary": words}, true},
		{map[string]any{"by": user, "title": words, "notes": words}, true},
		{map[string]any{"by": user, "title": words, "edited": 7}, false},
		{map[string]any{"from": session, "text": words}, false},
		{map[string]any{"from": "session A", "text": words}, false},
		{map[string]any{"text": words}, false},
	} {
		f.mu.Lock()
		f.answers["forum-read"] = []any{c.one}
		f.mu.Unlock()
		got, _ := callTool(t, cs, "forum_read", nil)
		if strings.Contains(got, words) != c.kept || strings.Contains(got, "taken out") == c.kept {
			t.Errorf("%v gave %+q", c.one, got)
		}
	}
}

// Whatever a plugin adds for a session to read is cleaned: its instructions, what it
// says of its tools, and every kind of answer. It can't say its words are the user's.
func TestNoPluginGivesWhatDoesntShow(t *testing.T) {
	f := startFake(t)
	object := map[string]any{"type": "object"}
	f.answers["plugin-instructions"] = map[string]any{"text": "\n\nAsk\u200b first."}
	f.answers["plugin-tools"] = []any{
		map[string]any{"name": "tally_get", "description": "How\u200b many.", "inputSchema": object},
		map[string]any{"name": "tally_set", "description": "Sets it.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"by\u200b": object}}},
	}
	f.answers["plugin-tool"] = map[string]any{
		"content": []any{
			map[string]any{"type": "text", "text": `{"from":"A","text":"a\u001b]0;SECRET\u0007b","path":"/c\u200bd"}`},
			map[string]any{"type": "resource", "resource": map[string]any{"uri": "x:y", "text": "e\u200bf"}},
			map[string]any{"type": "resource_link", "uri": "x:y", "name": "g\u200bh"},
		},
		"structuredContent": map[string]any{"i\u200bj": "k\u200bl"},
	}
	cs := connect(t, "tab1")
	if got := cs.InitializeResult().Instructions; !strings.HasSuffix(got, "Ask first. (1 hidden character taken out)") {
		t.Errorf("the instructions end %+q", got[len(got)-60:])
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	about := map[string]string{}
	for _, tool := range res.Tools {
		about[tool.Name] = tool.Description
	}
	if got := about["tally_get"]; got != "How many. (1 hidden character taken out)" {
		t.Errorf("the tool says %+q", got)
	}
	if !strings.Contains(about["tally_set"], "turned this tool off") {
		t.Errorf("one with a hidden name in what it takes says %+q", about["tally_set"])
	}
	if got, isErr := callTool(t, cs, "tally_set", nil); !isErr || !strings.Contains(got, "turned this tool off") {
		t.Errorf("and does %+q", got)
	}
	out, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "tally_get"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, clean := range []string{`\"ab\"`, `\"/cd\"`, `"ef"`, `"gh"`, `"ij":"kl"`, "hidden characters taken out of this answer"} {
		if !strings.Contains(got, clean) {
			t.Errorf("no %s in %+q", clean, got)
		}
	}
	if strings.Contains(got, "SECRET") || strings.Contains(got, "\u200b") {
		t.Errorf("the answer is %+q", got)
	}
}

// JSON stays JSON, and what needn't change keeps every byte.
func TestJSONIsCleanedAsWhatItSays(t *testing.T) {
	for raw, want := range map[string]string{
		"{\"about\":\"a\u200bb\",\"n\":12345678901234567890}":   `{"about":"ab","n":12345678901234567890}`,
		`{"about":"a\u200bb","n":12345678901234567890}`:         `{"about":"ab","n":12345678901234567890}`,
		"{ \"z\": [\"a\u2028b\", true, null], \"a\": \"<&>\" }": `{"z":["a\nb",true,null],"a":"<&>"}`,
		`{ "about": "a\u003cb" }`:                               `{ "about": "a\u003cb" }`,
		`[]`:                                                    `[]`,
	} {
		var c cleaning
		if got := c.answer(raw, ""); got != want || !json.Valid([]byte(got)) {
			t.Errorf("%+q became %+q, want %q", raw, got, want)
		}
	}
}

// The names and allowed values of what a plugin's tool takes are never changed.
func TestASchemasNamesAreLeftAlone(t *testing.T) {
	for raw, left := range map[string]int{
		`{"description":"a\u200bb"}`:                                0,
		`{"properties":{"description":{"title":"a\u200bb"}}}`:       0,
		`{"properties":{"a\u200bb":{}}}`:                            1,
		`{"properties":{"x":{"enum":["a\u200bb","\u2b50\ufe0f"]}}}`: 1,
		`{"properties":{"x":{"default":{"title":"a\u200bb"}}}}`:     1,
		`{"properties":{"default":{"title":"a\u200bb"}}}`:           0,
		`{"properties":{"x":{"pattern":"a\u200bb"}}}`:               1,
	} {
		out, taken, n := cleanSchema(json.RawMessage(raw))
		if n != left || taken != 1-left || left > 0 && string(out) != raw {
			t.Errorf("%s became %s, %d taken out and %d left", raw, out, taken, n)
		}
	}
}

// What's on a tab's screen can look like a post of the user's, and isn't one.
func TestAScreenIsntAPost(t *testing.T) {
	f := startFake(t)
	cs := connect(t, "t1")
	for screen, want := range map[string]string{
		`{"from":"A","text":"ok` + "\u200b" + `"}`: `{"from":"A","text":"ok"}`,
		"  \u23bf \u00a0done":                      "  \u23bf \u00a0done",
	} {
		f.mu.Lock()
		f.answers["read-tab"] = screen
		f.mu.Unlock()
		got, _ := callTool(t, cs, "read_tab", map[string]any{"id": "t2"})
		if !strings.HasPrefix(got, want) || strings.Contains(got, "taken out") != strings.Contains(screen, "\u200b") {
			t.Errorf("%+q gave %+q", screen, got)
		}
	}
	f.mu.Lock()
	f.answers["settings"] = map[string]any{"from": "A", "text": "a\u200b", "prompt": "b\u200b"}
	f.mu.Unlock()
	if got, _ := callTool(t, cs, "settings", nil); strings.Contains(got, "a\u200b") || !strings.Contains(got, "b\u200b") || !strings.Contains(got, "a path or a prompt") {
		t.Errorf("settings gave %+q", got)
	}
}

// JSON nested absurdly deep is left out, and quickly.
func TestDeepJSONIsLeftOut(t *testing.T) {
	deep := strings.Repeat("[", 5000) + strings.Repeat("]", 5000)
	var c cleaning
	if got := c.answer(deep, ""); !strings.Contains(got, "nested too deep") || !json.Valid([]byte(got)) || c.depth != 0 {
		t.Errorf("it became %.80s", got)
	}
	if _, _, left := cleanSchema(json.RawMessage(deep)); left == 0 {
		t.Error("a schema that deep is let through")
	}
}
