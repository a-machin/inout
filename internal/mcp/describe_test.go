package mcp

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every parameter of every tool says what it is.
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
			if strings.TrimSpace(p.Description) == "" {
				t.Errorf("%s doesn't say what %s is", tool.Name, name)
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
