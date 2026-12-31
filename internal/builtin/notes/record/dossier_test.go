package record

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestNormalise(t *testing.T) {
	var d Dossier
	raw := `{
		"summary": "  Shared shopping lists for the app.\n  Tests next.  ",
		"now": "",
		"hashtags": ["#a b", "##auth", "  ", "c\n d"],
		"tasks": [
			{"name": "Schema", "state": "done"},
			{"name": "Tests\n  and fixtures", "state": "in_progress", "detail": " writing the e2e "},
			{"name": "Docs", "state": "someday"},
			{"name": "   ", "state": "done"}
		],
		"links": [
			{"title": "AB-440", "url": "https://jira.test/browse/AB-440", "note": "Created"},
			{"title": "Repeat", "url": "https://jira.test/browse/AB-440", "note": ""},
			{"title": "Local", "url": "file:///tmp/x", "note": ""},
			{"title": "", "url": " http://wiki.test/page ", "note": "Read"}
		],
		"decisions": ["- Use one list", "", "* No copies\n  on the phone"],
		"details": null,
		"for_you": "Sign in for me",
		"mark": "review"
	}`
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	d.Normalise()

	want := Dossier{
		Title:    "Shared shopping lists for the app.",
		Summary:  "Shared shopping lists for the app.\n  Tests next.",
		Now:      "Tests and fixtures",
		Hashtags: []string{"#a-b", "#auth", "#c-d"},
		Tasks: []Task{
			{Name: "Schema", State: "done"},
			{Name: "Tests and fixtures", State: "in_progress", Detail: "writing the e2e"},
			{Name: "Docs", State: "pending"},
		},
		Links: []Link{
			{Title: "AB-440", URL: "https://jira.test/browse/AB-440", Note: "Created"},
			{Title: "http://wiki.test/page", URL: "http://wiki.test/page", Note: "Read"},
		},
		Decisions: []string{"Use one list", "No copies on the phone"},
		Details:   []string{},
		ForYou:    "Sign in for me",
		Mark:      "review",
	}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("normalised:\n%#v\nwant:\n%#v", d, want)
	}
}

func TestNormaliseKeepsTitleAndNow(t *testing.T) {
	d := Dossier{Title: " AB-1 · A thing ", Summary: "Other", Now: " Testing ", Tasks: []Task{{Name: "Build", State: "in_progress"}}}
	d.Normalise()
	if d.Title != "AB-1 · A thing" || d.Now != "Testing" {
		t.Errorf("title %q, now %q", d.Title, d.Now)
	}
}

func TestNormaliseHashtagsUpToTen(t *testing.T) {
	d := Dossier{Hashtags: strings.Split("a b c d e f g h i j k l", " ")}
	d.Normalise()
	if len(d.Hashtags) != 10 || d.Hashtags[9] != "#j" {
		t.Errorf("hashtags %v", d.Hashtags)
	}
}

func TestAskCardNormalise(t *testing.T) {
	c := AskCard{Title: " Spec ", Question: "where\n is it?", Answer: " Here: docs ", FollowUps: []string{"- one", "", "two", "three"}, Now: " ", ForYou: "", Mark: "done"}
	c.Normalise()
	want := AskCard{Title: "Spec", Question: "where is it?", Answer: "Here: docs", FollowUps: []string{"one", "two"}, Mark: "done"}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("normalised:\n%#v\nwant:\n%#v", c, want)
	}
}

func TestDossierText(t *testing.T) {
	d := Dossier{
		Title:    "AB-440 · Shared shopping lists",
		Summary:  "Shared shopping lists for the app.\nTests next.",
		Now:      "Task 2: tests",
		Hashtags: []string{"auth", "lists"},
		Tasks: []Task{
			{Name: "Schema", State: "done"},
			{Name: "Tests", State: "in_progress", Detail: "writing the e2e"},
			{Name: "Docs", State: "pending"},
			{Name: "Deploy", State: "blocked", Detail: "waiting on CI"},
		},
		Links: []Link{
			{Title: "AB-440 · this session's ticket", URL: "https://jira.test/browse/AB-440", Note: "In development"},
			{Title: "PR #231", URL: "https://github.test/pr/231"},
		},
		Decisions: []string{"Use one list: no copies"},
		Details:   []string{"Branch ab-440"},
		ForYou:    "Sign in",
		Mark:      "review",
	}
	want := `AB-440 · Shared shopping lists
Shared shopping lists for the app.
Tests next.
Now: Task 2: tests
#auth #lists

Links
- AB-440 · this session's ticket (In development): https://jira.test/browse/AB-440
- PR #231: https://github.test/pr/231

Plan (37% done)
- [done] Schema
- [in progress] Tests: writing the e2e
- [pending] Docs
- [blocked] Deploy: waiting on CI

Decisions
- Use one list: no copies

Details
- Branch ab-440`
	if got := d.Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
	if d.Hashtags[0] != "auth" {
		t.Error("Text changed the dossier it was called on")
	}
	if got := (Dossier{}).Text(); got != "" {
		t.Errorf("empty dossier's text %q", got)
	}
	if got := (Dossier{Decisions: []string{"one"}}).Text(); got != "Decisions\n- one" {
		t.Errorf("decisions only: %q", got)
	}
}

func TestAskCardText(t *testing.T) {
	c := AskCard{Title: "Search spec", Question: "where is the spec?", Answer: "Here: docs/x.md", FollowUps: []string{"who wrote it?", "is it merged?"}, Now: "Answered"}
	want := `Search spec
Question: where is the spec?
Answer: Here: docs/x.md
Now: Answered

Ask next
- who wrote it?
- is it merged?`
	if got := c.Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
}

func TestProgress(t *testing.T) {
	cases := []struct {
		states               []string
		percent, done, total int
	}{
		{nil, 0, 0, 0},
		{[]string{"done", "in_progress", "pending"}, 50, 1, 3},
		{[]string{"done", "done", "in_progress"}, 83, 2, 3},
		{[]string{"done", "blocked", "pending"}, 33, 1, 3},
		{[]string{"in_progress"}, 50, 0, 1},
		{[]string{"done", "done"}, 100, 2, 2},
	}
	for _, c := range cases {
		var d Dossier
		for _, s := range c.states {
			d.Tasks = append(d.Tasks, Task{Name: s, State: s})
		}
		p, done, total := d.Progress()
		if p != c.percent || done != c.done || total != c.total {
			t.Errorf("%v: got %d%% %d/%d, want %d%% %d/%d", c.states, p, done, total, c.percent, c.done, c.total)
		}
	}
}

func TestPromptsAndSchemas(t *testing.T) {
	if !strings.HasPrefix(DossierInstructions, "You keep a short dossier for a developer") || !strings.HasSuffix(DossierInstructions, "No emoji. Write in the developer's language and spelling.") {
		t.Error("dossier instructions don't start and end as they should")
	}
	if !strings.HasPrefix(AskInstructions, "You keep a short answer card for a developer") || !strings.HasSuffix(AskInstructions, "No emoji. Write in the developer's language and spelling.") {
		t.Error("Ask instructions don't start and end as they should")
	}
	for name, schema := range map[string]json.RawMessage{"dossier": DossierSchema, "ask": AskSchema} {
		var v struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		if err := json.Unmarshal(schema, &v); err != nil {
			t.Fatalf("%s schema: %v", name, err)
		}
		if len(v.Required) != len(v.Properties) {
			t.Errorf("%s schema: %d required of %d properties", name, len(v.Required), len(v.Properties))
		}
	}
}
