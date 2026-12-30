package mcp

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// saysItself is the parameters whose name is all there is to say.
var saysItself = map[string]bool{
	"board_update.title": true, "forum_post.text": true, "harness_history.query": true, "new_tab.name": true, "offer_file.path": true,
	"open_side_view.path": true, "open_side_view.text": true, "open_side_view.title": true, "project_create.ticket": true,
	"send_to_tab.text": true, "start_session.prompt": true,
}

// Every parameter of every tool says what it is, or has a name that does.
func TestEveryParameterIsDescribed(t *testing.T) {
	res, err := connect(t, "tab1").ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, tool := range res.Tools {
		data, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
		for name, p := range schema.Properties {
			seen++
			if (strings.TrimSpace(p.Description) == "") != saysItself[tool.Name+"."+name] {
				t.Errorf("%s says %q of %s: is saysItself right?", tool.Name, p.Description, name)
			}
		}
	}
	if seen == 0 {
		t.Error("found no parameters")
	}
}

// list_tabs names every state a tab can have: Claude's, and any the server
// puts in its place. Both are read from the source, so a new one fails here.
func TestListTabsNamesEveryState(t *testing.T) {
	res, err := connect(t, "tab1").ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	says := ""
	for _, tool := range res.Tools {
		if tool.Name == "list_tabs" {
			says = tool.Description
		}
	}
	for file, state := range map[string]string{
		"../claude/state.go": `(?m)^\t\w+ +State = "(\w+)"`,
		"../server/calls.go": `l\.State = "(\w+)"`,
	} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found := regexp.MustCompile(state).FindAllStringSubmatch(string(src), -1)
		if len(found) == 0 {
			t.Errorf("found no states in %s", file)
		}
		for _, m := range found {
			if !regexp.MustCompile(`\b` + m[1] + `\b`).MatchString(says) {
				t.Errorf("list_tabs doesn't name the state %s", m[1])
			}
		}
	}
}

// What InOut doesn't refuse or warn of, an agent only knows from the tool.
func TestWhatNothingElseSays(t *testing.T) {
	res, err := connect(t, "tab1").ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	says := map[string]string{}
	for _, tool := range res.Tools {
		data, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		says[tool.Name] = string(data)
	}
	for tool, words := range map[string][]string{
		"board_add":     {"at most 200 characters", "at most 2,000 characters"},
		"board_update":  {"replaces the old notes: include what should stay"},
		"close_tab":     {"read it first"},
		"forum_post":    {"always give this", "so they aren't woken"},
		"goto_tab":      {"only when they ask"},
		"loose_ends":    {"Each call replaces the list"},
		"project_grow":  {"only once the user has said yes"},
		"send_to_tab":   {"without it the text waits there unsent"},
		"session_notes": {"Each call replaces the list"},
		"start_session": {"a new branch of this tab's repo"},
	} {
		for _, w := range words {
			if !strings.Contains(says[tool], w) {
				t.Errorf("%s doesn't say %q", tool, w)
			}
		}
	}
}
