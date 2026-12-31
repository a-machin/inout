// Package oneshot asks a small Claude one question: no tools, nothing saved
// and its answer in a JSON schema. Session records and improving a prompt
// both use it.
package oneshot

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/spend"
)

// Ask is one question. Model is haiku or sonnet, anything else being haiku;
// Claude is the claude program, "" for the one on PATH; Input goes on its
// stdin and Cwd is the folder it runs in. From is where Claude was named, for
// saying it can't be started.
type Ask struct {
	Claude  string
	From    string
	Model   string
	Prompt  string
	System  string
	Schema  []byte
	Input   string
	Cwd     string
	Timeout time.Duration
	// Permit is leave to spend the tokens, from the spend.Gate of whoever
	// asks: Start for InOut's own idea, Asked for the user's. Run refuses
	// without one, and stops when it ends.
	Permit *spend.Permit
}

// NotesSetting is the setting that session records and improving a prompt take
// their claude program from.
const NotesSetting = `in the notes plugin's "claude" setting`

// killWait is how long a killed claude's output is waited for, in case something
// it started still holds it open.
const killWait = time.Second

var models = map[string]bool{"haiku": true, "sonnet": true}

// Run gives claude the ask and returns its answer's JSON: its
// structured_output, or its result without a code fence when a reply somehow
// came back without one. claude is killed at the timeout, or when the ask's
// Permit ends: the error is spend.ErrLow when that's because token use became
// low. What it used is counted.
func Run(a Ask) ([]byte, error) {
	if a.Permit == nil {
		return nil, errors.New("a model call needs leave to spend tokens: ask a spend.Gate for a Permit, with Start or Asked")
	}
	ctx := a.Permit.Context()
	if errors.Is(context.Cause(ctx), spend.ErrLow) {
		return nil, spend.ErrLow
	}
	model := a.Model
	if !models[model] {
		model = "haiku"
	}
	program := a.Claude
	if program == "" {
		program = "claude"
	}
	limited, cancel := context.WithTimeout(ctx, a.Timeout)
	defer cancel()
	cmd := exec.CommandContext(limited, program,
		"-p", a.Prompt,
		"--model", model,
		"--system-prompt", a.System,
		"--tools", "",
		"--safe-mode",
		"--no-session-persistence",
		"--output-format", "json",
		"--json-schema", string(a.Schema),
	)
	cmd.Dir = a.Cwd
	// Emptied, so the run never reaches InOut or the floatterm.
	cmd.Env = append(os.Environ(), "INOUT_TAB_ID=", "INOUT_SOCKET=", "FLOATTERM_TAB_ID=")
	cmd.Stdin = strings.NewReader(a.Input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Its own process group, so a kill takes anything it started with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killWait

	err := cmd.Run()
	Count(a.Permit, model, stdout.Bytes())
	if errors.Is(context.Cause(ctx), spend.ErrLow) {
		return nil, spend.ErrLow
	}
	if ctx.Err() != nil {
		return nil, errors.New("claude was stopped")
	}
	if limited.Err() != nil {
		return nil, fmt.Errorf("claude took longer than %v", a.Timeout)
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return nil, notStarted(a, err)
	}
	return Answer(err != nil, stdout.Bytes(), stderr.Bytes())
}

// notStarted says why the program couldn't be started, and which setting names
// it, but never its name: that's a text from the settings, which could be a
// password put in the wrong box.
func notStarted(a Ask, err error) error {
	which := "claude"
	if a.Claude != "" {
		which = "The program " + cmp.Or(a.From, "InOut was given for claude")
	}
	why := "it couldn't be run"
	var errno syscall.Errno
	st, dirErr := os.Stat(a.Cwd)
	switch {
	case a.Cwd != "" && (dirErr != nil || !st.IsDir()):
		why = "the folder it was to work in isn't there"
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		why = "there's no such program"
	case errors.Is(err, fs.ErrPermission):
		why = "it isn't allowed to run"
	case errors.As(err, &errno):
		why = errno.Error() // the reason alone
	}
	return fmt.Errorf("%s couldn't be started: %s", which, why)
}

// Count adds what a call used, as claude reported it in stdout, its
// --output-format json. One that said nothing
// of it isn't counted, and a count that can't be kept is no reason to lose the
// answer.
func Count(p *spend.Permit, model string, stdout []byte) {
	var said struct {
		Usage struct {
			In         int `json:"input_tokens"`
			Out        int `json:"output_tokens"`
			CacheRead  int `json:"cache_read_input_tokens"`
			CacheWrite int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(stdout, &said) != nil {
		return
	}
	u := said.Usage
	if err := p.Count(model, spend.Tokens{In: u.In, Out: u.Out, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}); err != nil {
		log.Printf("oneshot: counting a call's tokens: %v", err)
	}
}

// output is the part of claude's --output-format json that's used.
type output struct {
	IsError    bool            `json:"is_error"`
	Result     json.RawMessage `json:"result"`
	Structured json.RawMessage `json:"structured_output"`
}

// Failed is claude's own account of why it has no answer: its stderr, or
// what it printed. It's whole and as claude wrote it.
type Failed struct{ Reason string }

func (f *Failed) Error() string {
	if f.Reason == "" {
		return "claude failed"
	}
	return "claude failed: " + f.Reason
}

// Answer is the JSON in claude's output, or its text when it was asked for no
// schema. A failed exit, an is_error reply or
// a result that isn't a string is a *Failed.
func Answer(failed bool, stdout, stderr []byte) ([]byte, error) {
	var out output
	decoded := json.Unmarshal(stdout, &out) == nil
	var result string
	isString := decoded && json.Unmarshal(out.Result, &result) == nil && bytes.HasPrefix(bytes.TrimSpace(out.Result), []byte(`"`))
	if failed || !decoded || out.IsError || !isString {
		for _, reason := range []string{string(stderr), result, string(stdout)} {
			if reason = strings.TrimSpace(reason); reason != "" {
				return nil, &Failed{Reason: reason}
			}
		}
		return nil, &Failed{}
	}
	if bytes.HasPrefix(bytes.TrimSpace(out.Structured), []byte("{")) {
		return out.Structured, nil
	}
	return []byte(withoutFence(result)), nil
}

var (
	fenceStart = regexp.MustCompile("^```[A-Za-z0-9]*\n")
	fenceEnd   = regexp.MustCompile("\n```$")
)

// withoutFence is claude's answer without a code fence round it.
func withoutFence(answer string) string {
	answer = fenceStart.ReplaceAllString(strings.TrimSpace(answer), "")
	return strings.TrimSpace(fenceEnd.ReplaceAllString(answer, ""))
}
