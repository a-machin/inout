package links

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

// bigTranscript writes a transcript of about 20 MB to a temp Claude
// projects folder, shaped like a real one: every line carries the
// session's cwd, most of the bytes are large tool results (grep and file
// output full of paths), and a few hundred URLs are spread through it.
func bigTranscript(tb testing.TB) string {
	tb.Helper()
	root := tb.TempDir()
	dir := filepath.Join(root, "-Users-a-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tb.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "s1.jsonl"))
	if err != nil {
		tb.Fatal(err)
	}
	defer f.Close()
	var grep strings.Builder
	for i := range 600 {
		fmt.Fprintf(&grep, "internal/pkg%d/file%d.go:%d:\tif err := doSomething(ctx, \"value\"); err != nil {\n", i%37, i, i+1)
	}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	line := func(v any) {
		b, _ := json.Marshal(v)
		f.Write(append(b, '\n'))
	}
	size := 0
	for n := 0; size < 20<<20; n++ {
		at = at.Add(time.Second)
		common := map[string]any{"cwd": "/Users/a/repo", "sessionId": "s1", "uuid": fmt.Sprint(n), "timestamp": at.Format(time.RFC3339Nano)}
		text := "Running the tests now."
		if n%4 == 0 {
			text = fmt.Sprintf("Opened https://github.com/o/r/pull/%d and changed internal/x%d.go:3.", n, n)
		}
		result := grep.String()
		if n%3 == 0 {
			result += fmt.Sprintf("see https://example.com/build/%d\n", n)
		}
		a := map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": text},
			map[string]any{"type": "tool_use", "id": fmt.Sprint("t", n), "name": "Bash", "input": map[string]any{"command": "grep -rn err internal/"}},
		}}}
		u := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": fmt.Sprint("t", n), "content": result},
		}}}
		for k, v := range common {
			a[k], u[k] = v, v
		}
		line(a)
		line(u)
		size += len(result) + 600
	}
	return root
}

func BenchmarkTranscriptFirstRead(b *testing.B) {
	root := bigTranscript(b)
	info, _ := os.Stat(filepath.Join(root, "-Users-a-repo", "s1.jsonl"))
	b.SetBytes(info.Size())
	b.ResetTimer()
	for range b.N {
		tr := &transcripts{reader: claude.NewReader(root)}
		if len(tr.links("s1", "")) < 200 {
			b.Fatal("too few links")
		}
	}
}
