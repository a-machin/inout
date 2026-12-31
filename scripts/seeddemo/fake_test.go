package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
)

func TestScenarioParse(t *testing.T) {
	got, err := parseScenario("demo:working:Edit pane/text.go:38")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "working" || got.Tool != "Edit pane/text.go" || got.Context != 38 {
		t.Fatalf("got %+v", got)
	}
	// A tool may be left out, and the text after the first line is what A typed.
	got, err = parseScenario("demo:done::12\nmake the box take vim keys\nplease")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "done" || got.Tool != "" || got.Context != 12 || got.Prompt != "make the box take vim keys\nplease" {
		t.Fatalf("got %+v", got)
	}
	// A flag's text can hold colons: only the first and last split it.
	got, err = parseScenario("demo:flagged:see: the tag:5")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "flagged" || got.Tool != "see: the tag" || got.Context != 5 {
		t.Fatalf("got %+v", got)
	}
	for _, bad := range []string{"", "hello", "demo:", "demo:working", "demo:working:Edit a.go",
		"demo:sleeping:Edit a.go:3", "demo:working:Edit a.go:lots", "demo:working:Edit a.go:101", "demo:working:Edit a.go:-1",
		"xdemo:working::3"} {
		if _, err := parseScenario(bad); err == nil {
			t.Errorf("%q parsed, want an error", bad)
		}
	}
}

func TestEventJSON(t *testing.T) {
	f := fakeSession{Tab: "t1", Session: "demo-t1", Transcript: "/tmp/x/demo-t1.jsonl", Cwd: "/tmp/repo", Model: fakeModel}
	b, err := json.Marshal(f.preTool("Edit pane/text.go"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := claude.ParseEvent(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	// ParseEvent keeps only a file's base name, so "Edit pane/text.go"
	// arrives as Edit text.go: the server shows Tool "Edit text.go".
	if e.Name != "PreToolUse" || e.ToolName != "Edit" || e.ToolSummary != "text.go" || e.SessionID != "demo-t1" ||
		e.TranscriptPath != "/tmp/x/demo-t1.jsonl" || e.Cwd != "/tmp/repo" {
		t.Fatalf("got %+v from %s", e, b)
	}
	b, _ = json.Marshal(f.preTool("Bash make test"))
	if e, _ = claude.ParseEvent(bytes.NewReader(b)); e.ToolName != "Bash" || e.ToolSummary != "make" { // the program alone, as the rest can have a password in it
		t.Fatalf("got %+v from %s", e, b)
	}
	b, _ = json.Marshal(f.notify("wants to run make test"))
	if e, _ = claude.ParseEvent(bytes.NewReader(b)); e.Name != "Notification" || e.NotificationType != "permission_prompt" ||
		e.Message != "wants to run make test" {
		t.Fatalf("got %+v from %s", e, b)
	}
	b, _ = json.Marshal(f.sessionStart())
	if e, _ = claude.ParseEvent(bytes.NewReader(b)); e.Name != "SessionStart" || e.Model != fakeModel || e.Source != "startup" {
		t.Fatalf("got %+v from %s", e, b)
	}
}

func TestTranscriptGivesContext(t *testing.T) {
	path := t.TempDir() + "/demo.jsonl"
	if err := writeTranscript(path, 38); err != nil {
		t.Fatal(err)
	}
	c, ok := claude.ReadContext(claude.NewReader(""), path, fakeModel, nil)
	if !ok || c.Used*100/c.Window != 38 {
		t.Fatalf("got %+v %v, want 38%%", c, ok)
	}
}
