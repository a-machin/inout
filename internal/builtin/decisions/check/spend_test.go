package check

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/spend"
)

// leave is leave from g for one check.
func leave(t *testing.T, g *spend.Gate) *spend.Permit {
	t.Helper()
	p, err := g.Start(context.Background(), spend.DecisionChecks)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Done)
	return p
}

// sayingClaude puts a claude on PATH that prints out and does nothing else.
func sayingClaude(t *testing.T, out string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "out"), []byte(out), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\ncat \""+dir+"/out\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

// A check's answer is read from claude's JSON, and what it used is counted with
// InOut's other calls.
func TestWhatACheckUsedIsCounted(t *testing.T) {
	sayingClaude(t, `{"type":"result","is_error":false,"result":"easy-to-undo\n","usage":{"input_tokens":11,"output_tokens":22}}`)
	g := spend.New(spend.High)
	g.Log = filepath.Join(t.TempDir(), "token-use.jsonl")
	out, err := Claude{}.Run(t.Context(), leave(t, g), "the prompt")
	if err != nil || strings.TrimSpace(out) != "easy-to-undo" {
		t.Errorf("answer %q, %v", out, err)
	}
	b, _ := os.ReadFile(g.Log)
	for _, want := range []string{`"use":"decision-checks"`, `"model":"haiku"`, `"in":11`, `"out":22`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in the count %q", want, b)
		}
	}
}

func TestAnAnswerThatIsAnErrorIsNoAnswer(t *testing.T) {
	sayingClaude(t, `{"is_error":true,"result":"OK"}`)
	if out, err := (Claude{}).Run(t.Context(), leave(t, spend.New(spend.High)), "p"); err == nil || out != "" {
		t.Errorf("answer %q, %v", out, err)
	}
}

func TestNoCheckRunsWithoutLeave(t *testing.T) {
	sayingClaude(t, `{"result":"OK"}`)
	if out, err := (Claude{}).Run(t.Context(), nil, "p"); err == nil || out != "" {
		t.Errorf("answer %q, %v", out, err)
	}
}

// One the user asks for is counted as asked, so low doesn't stop it.
func TestACheckTheUserAsksForIsAsked(t *testing.T) {
	r := newRig(t)
	r.c.SetLow(true)
	r.addClarity("Where the config file lives", "s")
	r.clarity("d1")
	r.runner.clarityOut = "OK"
	r.c.Once(r.st.Dir(), "d1", func(string) {})
	r.c.Wait()
	if n := len(r.prompts()); n != 1 {
		t.Errorf("%d prompts", n)
	}
}
