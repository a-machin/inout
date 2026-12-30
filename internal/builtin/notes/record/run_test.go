package record

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/spend"
)

// fake is a job whose claude is testdata/fakeclaude.sh, with its note in a temp
// folder. reply is what the fake prints. The fake's records land in the returned
// folder.
func fake(t *testing.T, kind Kind, reply string) (Job, string) {
	t.Helper()
	script, err := filepath.Abs("testdata/fakeclaude.sh")
	if err != nil {
		t.Fatal(err)
	}
	transcript, err := filepath.Abs("testdata/latest.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	logs := t.TempDir()
	notes := t.TempDir()
	t.Setenv("FAKE_DIR", logs)
	t.Setenv("FAKE_REPLY", reply)
	t.Setenv("FAKE_EXIT", "")
	t.Setenv("FAKE_SLEEP", "")
	t.Setenv("FAKE_STDERR", "")
	p, err := spend.New(spend.High).Asked(context.Background(), spend.Records)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Done)
	return Job{
		Permit:     p,
		Kind:       kind,
		Tab:        "7",
		NotePath:   filepath.Join(notes, "20261205-abcd.md"),
		Reader:     claude.NewReader(""),
		Transcript: transcript,
		Cwd:        notes,
		Model:      "sonnet",
		Claude:     script,
	}, logs
}

func reply(t *testing.T, fields map[string]any) string {
	t.Helper()
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readLog(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRunArgvAndStdin(t *testing.T) {
	for _, kind := range []Kind{KindDossier, KindAsk} {
		j, logs := fake(t, kind, reply(t, map[string]any{"result": "", "structured_output": map[string]any{"title": "T"}}))
		os.WriteFile(strings.TrimSuffix(j.NotePath, ".md")+".claude.md", []byte("Old title\npassword=hunter2\n\n"), 0o644)
		t.Setenv("INOUT_TAB_ID", "3")
		t.Setenv("INOUT_SOCKET", "/tmp/inout.sock")
		t.Setenv("FLOATTERM_TAB_ID", "9")

		if _, err := Run(j); err != nil {
			t.Fatalf("kind %d: %v", kind, err)
		}

		prompt, instructions, schema, head := "Update the dossier from the turn below.", DossierInstructions, string(DossierSchema), "Current dossier:\n"
		if kind == KindAsk {
			prompt, instructions, schema, head = "Update the answer card from the turn below.", AskInstructions, string(AskSchema), "Current card:\n"
		}
		argv := strings.Split(strings.TrimSuffix(readLog(t, logs, "argv"), "\x00"), "\x00")
		want := []string{"-p", prompt, "--model", "sonnet", "--system-prompt", instructions, "--tools", "", "--safe-mode", "--no-session-persistence", "--output-format", "json", "--json-schema", schema}
		if !reflect.DeepEqual(argv, want) {
			t.Errorf("kind %d argv:\n%q\nwant:\n%q", kind, argv, want)
		}

		stdin := readLog(t, logs, "stdin")
		wantIn := head + "Old title\npassword=[redacted]\n\nLatest turn:\nUser: Second question\nClaude: Looking\nClaude: Second answer"
		if stdin != wantIn {
			t.Errorf("kind %d stdin:\n%s\nwant:\n%s", kind, stdin, wantIn)
		}

		cwd, _ := filepath.EvalSymlinks(j.Cwd)
		wantEnv := "INOUT_TAB_ID=[]\nINOUT_SOCKET=[]\nFLOATTERM_TAB_ID=[]\nPWD=[" + cwd + "]\n"
		if env := readLog(t, logs, "env"); env != wantEnv {
			t.Errorf("kind %d env:\n%s\nwant:\n%s", kind, env, wantEnv)
		}
	}
}

func TestRunEmptyRecordAndModel(t *testing.T) {
	j, logs := fake(t, KindDossier, reply(t, map[string]any{"result": "", "structured_output": map[string]any{"title": "T"}}))
	j.Model = "opus"
	if _, err := Run(j); err != nil {
		t.Fatal(err)
	}
	if stdin := readLog(t, logs, "stdin"); !strings.HasPrefix(stdin, "Current dossier:\n(empty)\n\nLatest turn:\n") {
		t.Errorf("stdin %q", stdin)
	}
	if argv := readLog(t, logs, "argv"); !strings.Contains(argv, "--model\x00haiku\x00") {
		t.Errorf("an unknown model isn't haiku: %q", argv)
	}
}

func TestRunNoTurn(t *testing.T) {
	j, logs := fake(t, KindDossier, "{}")
	j.Transcript, _ = filepath.Abs("testdata/noprompt.jsonl")
	if _, err := Run(j); err != ErrNoTurn {
		t.Errorf("err %v, want ErrNoTurn", err)
	}
	if _, err := os.Stat(filepath.Join(logs, "argv")); err == nil {
		t.Error("claude ran with no turn")
	}
}

// A session has no transcript until its first prompt.
func TestRunNoTranscriptYet(t *testing.T) {
	j, _ := fake(t, KindDossier, "{}")
	j.Transcript = filepath.Join(t.TempDir(), "new.jsonl")
	if _, err := Run(j); err != ErrNoTurn {
		t.Errorf("err %v, want ErrNoTurn", err)
	}
}

func TestRunStructuredOutput(t *testing.T) {
	j, _ := fake(t, KindDossier, reply(t, map[string]any{
		"result":            "ignored",
		"structured_output": map[string]any{"summary": "Sign-in.\nTests next.", "hashtags": []string{"auth"}, "tasks": []map[string]any{{"name": "Build", "state": "in_progress"}}, "mark": "review"},
	}))
	v, err := Run(j)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := v.(*Dossier)
	if !ok {
		t.Fatalf("got %T", v)
	}
	if d.Title != "Sign-in." || d.Now != "Build" || d.Hashtags[0] != "#auth" || d.Mark != "review" || d.Details == nil {
		t.Errorf("not normalised: %#v", d)
	}

	j, _ = fake(t, KindAsk, reply(t, map[string]any{"result": "", "structured_output": map[string]any{"question": "where\nis it?", "answer": "Here: docs", "follow_ups": []string{"a", "b", "c"}}}))
	v, err = Run(j)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := v.(*AskCard)
	if !ok {
		t.Fatalf("got %T", v)
	}
	if c.Question != "where is it?" || len(c.FollowUps) != 2 {
		t.Errorf("not normalised: %#v", c)
	}
}

func TestRunFallsBackToResult(t *testing.T) {
	for _, result := range []string{
		"```json\n{\"title\":\"From result\"}\n```",
		"  {\"title\":\"From result\"}\n",
	} {
		j, _ := fake(t, KindDossier, reply(t, map[string]any{"result": result}))
		v, err := Run(j)
		if err != nil {
			t.Fatalf("%q: %v", result, err)
		}
		if d := v.(*Dossier); d.Title != "From result" {
			t.Errorf("%q: title %q", result, d.Title)
		}
	}
}

func TestRunErrors(t *testing.T) {
	cases := []struct {
		name, reply, exit, stderr string
		want                      string
	}{
		{"exit 1", reply(t, map[string]any{"result": "{}"}), "1", "boom", "boom"},
		{"is_error", reply(t, map[string]any{"is_error": true, "result": "Credit balance is too low"}), "", "", "Credit balance is too low"},
		{"junk", "not json at all", "", "", "not json at all"},
		{"result not a string", reply(t, map[string]any{"result": 7, "structured_output": map[string]any{"title": "T"}}), "", "", ""},
		{"no record in result", reply(t, map[string]any{"result": "I updated it."}), "", "", ""},
		{"wrong shape", reply(t, map[string]any{"result": "", "structured_output": map[string]any{"title": 7}}), "", "", ""},
	}
	for _, c := range cases {
		j, _ := fake(t, KindDossier, c.reply)
		t.Setenv("FAKE_EXIT", c.exit)
		t.Setenv("FAKE_STDERR", c.stderr)
		v, err := Run(j)
		if err == nil {
			t.Errorf("%s: no error, got %#v", c.name, v)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q doesn't say %q", c.name, err, c.want)
		}
		if msg := strings.ToLower(err.Error()); strings.Contains(msg, "plugin") || strings.Contains(msg, "builtin") {
			t.Errorf("%s: error %q names a plugin", c.name, err)
		}
	}
}

// An empty reply would wipe the record, so it's an error and nothing is
// written, as the floatterm skipped an empty sheet.
func TestRunEmptyReply(t *testing.T) {
	for _, kind := range []Kind{KindDossier, KindAsk} {
		for name, r := range map[string]map[string]any{
			"structured_output {}": {"result": "", "structured_output": map[string]any{}},
			"fenced {} in result":  {"result": "```json\n{}\n```"},
		} {
			j, _ := fake(t, kind, reply(t, r))
			if v, err := Run(j); err == nil {
				t.Errorf("kind %d, %s: no error, got %#v", kind, name, v)
			}
		}
	}
}

func TestRunMissingClaude(t *testing.T) {
	j, _ := fake(t, KindDossier, "{}")
	j.Claude = filepath.Join(t.TempDir(), "no-such-claude")
	if _, err := Run(j); err == nil {
		t.Error("no error for a missing claude")
	}
}

// noFiles fails the test if anything but the files in keep is in dir.
func noFiles(t *testing.T, dir string, keep ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !contains(keep, e.Name()) {
			t.Errorf("%s was written", e.Name())
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestRunTimeout(t *testing.T) {
	j, _ := fake(t, KindDossier, reply(t, map[string]any{"result": "", "structured_output": map[string]any{"title": "T"}}))
	t.Setenv("FAKE_SLEEP", "10")
	old := Timeout
	Timeout = 200 * time.Millisecond
	t.Cleanup(func() { Timeout = old })

	start := time.Now()
	_, err := Run(j)
	if err == nil {
		t.Fatal("no error for a run past the time limit")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v to stop", took)
	}
	noFiles(t, filepath.Dir(j.NotePath))
}

func TestRunCancelled(t *testing.T) {
	j, _ := fake(t, KindDossier, reply(t, map[string]any{"result": "", "structured_output": map[string]any{"title": "T"}}))
	t.Setenv("FAKE_SLEEP", "10")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)

	start := time.Now()
	p, err := spend.New(spend.High).Asked(ctx, spend.Records)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Done()
	j.Permit = p
	_, err = Run(j)
	if err == nil {
		t.Fatal("no error for a cancelled run")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v to stop", took)
	}
	noFiles(t, filepath.Dir(j.NotePath))
}

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "20261205-abcd.md")
	os.WriteFile(note, []byte("# Mine\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "20261205-abcd.claude.json"), []byte(`{"title":"old"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "20261205-abcd.claude.md"), []byte("old\n"), 0o644)

	d := &Dossier{Title: "New", Summary: "S", Tasks: []Task{{Name: "Build", State: "done"}}}
	d.Normalise()
	if err := Write(note, d); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "20261205-abcd.claude.json"))
	want, _ := json.Marshal(d)
	if string(data) != string(want)+"\n" {
		t.Errorf(".claude.json %q, want %q", data, string(want)+"\n")
	}
	text, _ := os.ReadFile(filepath.Join(dir, "20261205-abcd.claude.md"))
	if string(text) != d.Text()+"\n" {
		t.Errorf(".claude.md %q, want %q", text, d.Text()+"\n")
	}
	if mine, _ := os.ReadFile(note); string(mine) != "# Mine\n" {
		t.Errorf("the note changed: %q", mine)
	}
	noFiles(t, dir, "20261205-abcd.md", "20261205-abcd.claude.json", "20261205-abcd.claude.md")

	c := &AskCard{Title: "Spec", Answer: "Here: docs"}
	if err := Write(note, c); err != nil {
		t.Fatal(err)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "20261205-abcd.claude.md")); string(text) != c.Text()+"\n" {
		t.Errorf("card .claude.md %q", text)
	}
}

func TestWriteFailureLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "20261205-abcd.md")
	// A folder where the record goes: the rename fails.
	os.MkdirAll(filepath.Join(dir, "20261205-abcd.claude.json", "inside"), 0o755)
	if err := Write(note, &Dossier{Title: "New"}); err == nil {
		t.Fatal("no error")
	}
	noFiles(t, dir, "20261205-abcd.claude.json")
}

func TestRunSaysItsSession(t *testing.T) {
	for _, kind := range []Kind{KindDossier, KindAsk} {
		j, _ := fake(t, kind, reply(t, map[string]any{"result": "", "structured_output": map[string]any{"title": "T", "summary": "S", "question": "q", "answer": "a"}}))
		dir := t.TempDir()
		data, err := os.ReadFile(j.Transcript)
		if err != nil {
			t.Fatal(err)
		}
		j.Transcript = filepath.Join(dir, "abc-123.jsonl")
		if err := os.WriteFile(j.Transcript, data, 0o644); err != nil {
			t.Fatal(err)
		}

		before := time.Now().Unix()
		v, err := Run(j)
		after := time.Now().Unix()
		if err != nil {
			t.Fatal(err)
		}
		var session string
		var at int64
		switch r := v.(type) {
		case *Dossier:
			session, at = r.Session, r.At
		case *AskCard:
			session, at = r.Session, r.At
		}
		if session != "abc-123" {
			t.Errorf("kind %d: Session %q, want abc-123", kind, session)
		}
		if at < before || at > after {
			t.Errorf("kind %d: At %d, want between %d and %d", kind, at, before, after)
		}
		if err := Write(j.NotePath, v); err != nil {
			t.Fatal(err)
		}
		js := readLog(t, filepath.Dir(j.NotePath), "20261205-abcd.claude.json")
		if !strings.Contains(js, `"session":"abc-123"`) {
			t.Errorf("kind %d: .claude.json %q lacks the session", kind, js)
		}
		md := readLog(t, filepath.Dir(j.NotePath), "20261205-abcd.claude.md")
		if strings.Contains(md, "abc-123") {
			t.Errorf("kind %d: .claude.md mentions the session: %q", kind, md)
		}
	}
}
