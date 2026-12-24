package record

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
)

func readTurn(t *testing.T, path string) (string, bool) {
	t.Helper()
	turn, ok, err := ReadTurn(claude.NewReader(""), path)
	if err != nil {
		t.Fatalf("ReadTurn(%s): %v", path, err)
	}
	return turn, ok
}

func TestReadTurnLatestPrompt(t *testing.T) {
	turn, ok := readTurn(t, "testdata/latest.jsonl")
	if !ok {
		t.Fatal("no turn found")
	}
	want := "User: Second question\nClaude: Looking\nClaude: Second answer"
	if turn != want {
		t.Errorf("turn:\n%s\nwant:\n%s", turn, want)
	}
}

func TestReadTurnFormats(t *testing.T) {
	turn, ok := readTurn(t, "testdata/format.jsonl")
	if !ok {
		t.Fatal("no turn found")
	}
	want := `Branch: fix-login-2
User: Run the tests and fix what fails
Claude: I'll run the tests.
$ go test ./...
  -> ok: ok  example.test/a
ok  example.test/b
$ go vet ./...
  -> failed: vet: a.go:3: x declared and not used
  -> Grep failed: No such directory
Edited /repo/a.go
Tool WebFetch: {"prompt":"summarise","url":"https://example.test/doc"}
  -> A page about logins
Claude: All fixed.`
	if turn != want {
		t.Errorf("turn:\n%s\nwant:\n%s", turn, want)
	}
}

func TestReadTurnPartialLastLine(t *testing.T) {
	turn, ok := readTurn(t, "testdata/partial.jsonl")
	if !ok {
		t.Fatal("no turn found")
	}
	if want := "User: Tidy the README\nClaude: Tidied."; turn != want {
		t.Errorf("turn %q, want %q", turn, want)
	}
}

func TestReadTurnNoPrompt(t *testing.T) {
	turn, ok := readTurn(t, "testdata/noprompt.jsonl")
	if ok || turn != "" {
		t.Errorf("got (%q, %v), want no turn", turn, ok)
	}
	if _, _, err := ReadTurn(claude.NewReader(""), filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Error("a missing transcript gave no error")
	}
}

// line is one transcript entry: a user prompt or an assistant reply.
func line(kind, text string) string {
	if kind == "user" {
		return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":%q}}`+"\n", text)
	}
	return fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`+"\n", text)
}

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadTurnCutsLong(t *testing.T) {
	var b strings.Builder
	b.WriteString(line("user", strings.Repeat("p", 3000)))
	for i := range 500 {
		b.WriteString(line("assistant", fmt.Sprintf("reply %03d %s", i, strings.Repeat("r", 100))))
	}
	turn, ok := readTurn(t, write(t, b.String()))
	if !ok {
		t.Fatal("no turn found")
	}
	head := "User: " + strings.Repeat("p", MaxPrompt) + " …"
	if !strings.HasPrefix(turn, head+"\n(earlier part of the turn left out)\n…") {
		t.Errorf("turn starts %q", turn[:min(len(turn), 80)])
	}
	if !strings.HasSuffix(turn, "Claude: reply 499 "+strings.Repeat("r", 100)) {
		t.Errorf("turn ends %q", turn[len(turn)-80:])
	}
	if strings.Contains(turn, "reply 000") {
		t.Error("the start of the turn wasn't left out")
	}
	marker := len("\n(earlier part of the turn left out)\n…")
	if got := len(turn) - marker; got != MaxTurn {
		t.Errorf("turn is %d bytes without the marker, want %d", got, MaxTurn)
	}
}

// filler is about 1 KB of assistant reply, as many times as fill 5 MB.
func filler(n int) string {
	one := line("assistant", strings.Repeat("f", 1000))
	return strings.Repeat(one, n)
}

func TestReadTurnTailOfBigFile(t *testing.T) {
	big := filler(5 << 10)

	// The prompt is in the last 4 MB: found there.
	turn, ok := readTurn(t, write(t, line("user", "old prompt")+big+line("user", "new prompt")+line("assistant", "done")))
	if !ok || turn != "User: new prompt\nClaude: done" {
		t.Errorf("tail: got (%q, %v)", turn, ok)
	}

	// The prompt is only before the last 4 MB: the whole file is read for it.
	turn, ok = readTurn(t, write(t, line("user", "early prompt")+big))
	if !ok || !strings.HasPrefix(turn, "User: early prompt\n(earlier part of the turn left out)") {
		t.Errorf("whole: got (%.60q, %v)", turn, ok)
	}
}

func TestLastQuestion(t *testing.T) {
	for name, tc := range map[string]struct{ text, want string }{
		"a question":              {line("user", "go") + line("assistant", "Done.\n\nShall I push it?"), "Shall I push it?"},
		"in bold":                 {line("user", "go") + line("assistant", "**Shall I push it?**"), "Shall I push it?"},
		"further up":              {line("user", "go") + line("assistant", "Shall I push it?\nI've left it for now."), ""},
		"none":                    {line("user", "go") + line("assistant", "Done."), ""},
		"an earlier reply's":      {line("user", "go") + line("assistant", "Which one?") + line("user", "the first") + line("assistant", "Done."), ""},
		"answered, no reply yet":  {line("user", "go") + line("assistant", "Which one?") + line("user", "the first"), ""},
		"the user's own question": {line("user", "is it done?"), ""},
	} {
		got, err := LastQuestion(claude.NewReader(""), write(t, tc.text))
		if err != nil || got != tc.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, tc.want)
		}
	}
	if _, err := LastQuestion(claude.NewReader(""), filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Error("a missing transcript gave no error")
	}
}
