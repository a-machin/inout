package oneshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/spend"
)

// A program that can't be started is said by the setting that names it, and
// its name, which could be a password in the wrong box, is nowhere.
func TestAProgramsNameIsNeverSaid(t *testing.T) {
	const key = "made-up-key-4821"
	dir := t.TempDir()
	shut := filepath.Join(dir, key)
	if err := os.WriteFile(shut, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	odd := filepath.Join(dir, key+"-odd")
	if err := os.WriteFile(odd, []byte("not a program"), 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := spend.New(spend.High).Asked(context.Background(), spend.Records)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Done()
	for _, c := range []struct{ program, cwd, want string }{
		{key, dir, "there's no such program"},
		{"/" + key + "/claude", dir, "there's no such program"},
		{shut, dir, "it isn't allowed to run"},
		{odd, dir, "couldn't be started"},
		{odd, filepath.Join(dir, "gone"), "the folder it was to work in isn't there"},
	} {
		_, err := Run(Ask{Permit: p, Claude: c.program, From: NotesSetting, Cwd: c.cwd, Timeout: 5 * time.Second})
		if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), c.want) ||
			!strings.HasPrefix(err.Error(), `The program in the notes plugin's "claude" setting couldn't be started: `) {
			t.Errorf("%s in %s: %v", c.program, c.cwd, err)
		}
	}
}

// What a call used is counted from claude's own answer, which has more in it
// than is read: this one has the shape of a real one.
func TestWhatACallUsedIsCounted(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	dir := t.TempDir()
	program := filepath.Join(dir, "claude")
	answer := `{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"","structured_output":{"title":"Kitchen timer"},` +
		`"usage":{"input_tokens":2,"cache_creation_input_tokens":4048,"cache_read_input_tokens":649,"output_tokens":4,` +
		`"output_tokens_details":{"thinking_tokens":0},"server_tool_use":{"web_search_requests":0},"service_tier":"standard",` +
		`"cache_creation":{"ephemeral_1h_input_tokens":4048,"ephemeral_5m_input_tokens":0},` +
		`"iterations":[{"input_tokens":2,"output_tokens":4,"type":"message"}],"fallback_credit":null}}`
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncat >/dev/null\necho '"+answer+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := spend.New(spend.High).Asked(context.Background(), spend.Records)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Done()
	if got, err := Run(Ask{Permit: p, Claude: program, Model: "haiku", Cwd: dir, Timeout: 20 * time.Second}); err != nil || string(got) != `{"title":"Kitchen timer"}` {
		t.Fatalf("got %s, %v", got, err)
	}
	b, err := os.ReadFile(paths.TokenUse())
	if want := `"use":"records","asked":true,"model":"haiku","in":2,"out":4,"cacheRead":649,"cacheWrite":4048}`; err != nil || !strings.HasSuffix(strings.TrimSpace(string(b)), want) {
		t.Errorf("counted %s, %v, want it to end %s", b, err, want)
	}
}
