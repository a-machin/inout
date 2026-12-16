package record

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Kind is which record a run writes: a tab's dossier or an Ask's answer card.
type Kind int

const (
	KindDossier Kind = iota
	KindAsk
)

// Job is one update of a tab's record: the tab, the note the record sits beside,
// the session's transcript, the folder claude runs in, the model (haiku or
// sonnet) and the claude program.
type Job struct {
	Kind       Kind
	Tab        string
	NotePath   string
	Transcript string
	Cwd        string
	Model      string
	Claude     string
}

// Timeout is how long claude has before it's killed, as the floatterm's limit.
var Timeout = 2 * time.Minute

// ErrNoTurn is Run's error for a transcript with no prompt of A's in it: there's
// nothing to update the record from, which isn't a failure.
var ErrNoTurn = errors.New("no turn in the transcript")

// killWait is how long a killed claude's output is waited for, in case something
// it started still holds it open.
const killWait = time.Second

var models = map[string]bool{"haiku": true, "sonnet": true}

// Run asks claude for the job's record updated from the latest turn, as the
// floatterm did: the current record and the turn on stdin, redacted, and the
// reply in the dossier's or the Ask's schema. It returns a *Dossier or an
// *AskCard, normalised, and writes nothing. claude is killed at Timeout, or when
// ctx ends.
func Run(ctx context.Context, j Job) (any, error) {
	began := time.Now()
	turn, ok, err := ReadTurn(j.Transcript)
	if err != nil {
		return nil, fmt.Errorf("reading the transcript: %w", err)
	}
	if !ok {
		return nil, ErrNoTurn
	}

	prompt, instructions, schema, head := "Update the dossier from the turn below.", DossierInstructions, DossierSchema, "Current dossier:\n"
	if j.Kind == KindAsk {
		prompt, instructions, schema, head = "Update the answer card from the turn below.", AskInstructions, AskSchema, "Current card:\n"
	}
	// Anything unreadable is no record yet, as the floatterm's read_notes.
	current, _ := os.ReadFile(claudeMD(j.NotePath))
	record := trim(string(current))
	if record == "" {
		record = "(empty)"
	}
	input := Redact(head + record + "\n\nLatest turn:\n" + turn)

	model := j.Model
	if !models[model] {
		model = "haiku"
	}
	program := j.Claude
	if program == "" {
		program = "claude"
	}

	limited, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(limited, program,
		"-p", prompt,
		"--model", model,
		"--system-prompt", instructions,
		"--tools", "",
		"--safe-mode",
		"--no-session-persistence",
		"--output-format", "json",
		"--json-schema", string(schema),
	)
	cmd.Dir = j.Cwd
	// Emptied, so the run never reaches InOut or the floatterm.
	cmd.Env = append(os.Environ(), "INOUT_TAB_ID=", "INOUT_SOCKET=", "FLOATTERM_TAB_ID=")
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Its own process group, so a kill takes anything it started with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killWait

	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, errors.New("claude was stopped")
	}
	if limited.Err() != nil {
		return nil, fmt.Errorf("claude took longer than %v", Timeout)
	}
	var exit *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exit) {
		return nil, fmt.Errorf("couldn't start claude: %w", runErr)
	}
	v, err := parse(j.Kind, runErr != nil, stdout.Bytes(), stderr.Bytes())
	if err != nil {
		return nil, err
	}
	// Set here, not by claude: whatever its reply says for these is replaced.
	session := strings.TrimSuffix(filepath.Base(j.Transcript), ".jsonl")
	switch r := v.(type) {
	case *Dossier:
		r.Session, r.At = session, began.Unix()
	case *AskCard:
		r.Session, r.At = session, began.Unix()
	}
	return v, nil
}

// output is the part of claude's --output-format json that's used.
type output struct {
	IsError    bool            `json:"is_error"`
	Result     json.RawMessage `json:"result"`
	Structured json.RawMessage `json:"structured_output"`
}

// parse is the record in claude's output: its structured_output, or the JSON in
// its result when a reply somehow came back without one. A failed exit, an
// is_error reply or a result that isn't a string is an error, as the floatterm's.
func parse(kind Kind, failed bool, stdout, stderr []byte) (any, error) {
	var out output
	decoded := json.Unmarshal(stdout, &out) == nil
	var result string
	isString := decoded && json.Unmarshal(out.Result, &result) == nil && bytes.HasPrefix(bytes.TrimSpace(out.Result), []byte(`"`))
	if failed || !decoded || out.IsError || !isString {
		reason := trim(string(stderr))
		if reason == "" && isString {
			reason = trim(result)
		}
		if reason == "" {
			reason = trim(string(stdout))
		}
		if reason == "" {
			return nil, errors.New("claude failed")
		}
		return nil, fmt.Errorf("claude failed: %s", cut(reason, 200))
	}

	data := out.Structured
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		data = []byte(withoutFence(result))
	}
	var v interface {
		Normalise()
		Text() string
	}
	if kind == KindAsk {
		v = &AskCard{}
	} else {
		v = &Dossier{}
	}
	if err := json.Unmarshal(data, v); err != nil {
		return nil, fmt.Errorf("claude's reply isn't a record: %w", err)
	}
	v.Normalise()
	// Written, an empty reply would wipe the record: the floatterm skipped it too.
	if v.Text() == "" {
		return nil, errors.New("claude's reply is an empty record")
	}
	return v, nil
}

var (
	fenceStart = regexp.MustCompile("^```[A-Za-z0-9]*\n")
	fenceEnd   = regexp.MustCompile("\n```$")
)

// withoutFence is Claude's answer without a code fence round it, as the
// floatterm's sheet_from.
func withoutFence(answer string) string {
	answer = fenceStart.ReplaceAllString(trim(answer), "")
	return trim(fenceEnd.ReplaceAllString(answer, ""))
}

// claudeJSON and claudeMD are the record's files beside the note at notePath
// (notesfile's ClaudeJSON and ClaudeMD; notesfile imports this package).
func claudeJSON(notePath string) string { return strings.TrimSuffix(notePath, ".md") + ".claude.json" }
func claudeMD(notePath string) string   { return strings.TrimSuffix(notePath, ".md") + ".claude.md" }

// Write puts v, a *Dossier or *AskCard from Run, beside the note at notePath:
// the data in .claude.json and its text in .claude.md, which Claude in the tab
// can read. Each goes through a temporary file and a rename, so nothing ever
// reads half a record.
func Write(notePath string, v any) error {
	var text string
	switch r := v.(type) {
	case *Dossier:
		text = r.Text()
	case *AskCard:
		text = r.Text()
	default:
		return fmt.Errorf("can't write a %T as a record", v)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := writeAtomically(claudeJSON(notePath), append(data, '\n')); err != nil {
		return err
	}
	return writeAtomically(claudeMD(notePath), []byte(text+"\n"))
}

// writeAtomically writes data to path through .<name>.<pid>.tmp beside it. A
// failed write leaves the old file and no temporary one.
func writeAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", filepath.Base(path), os.Getpid()))
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		os.Remove(temp)
		return err
	}
	return nil
}
