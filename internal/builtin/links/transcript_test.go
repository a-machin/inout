package links

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
)

// writeTranscript puts body in a temp Claude projects folder as session's
// transcript and returns the folder and the file.
func writeTranscript(t *testing.T, session, body string) (root, path string) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, "-Users-a-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, session+".jsonl")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, path
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func ids(es []entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.id())
	}
	return out
}

func line(ts, text string) string {
	return `{"type":"assistant","timestamp":"` + ts + `","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
}

func TestTranscriptLinks(t *testing.T) {
	sample, err := os.ReadFile("testdata/transcript.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	root, _ := writeTranscript(t, "s1", string(sample))
	tr := &transcripts{root: root}
	got := tr.links("s1")
	want := []string{"https://github.com/o/r/pull/5", "internal/x.go#3", "https://example.com/a", "https://claude.ai/artifact/abc123"}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("links %v, want %v", ids(got), want)
	}
	kinds := []linkscan.Kind{linkscan.PR, linkscan.File, linkscan.Web, linkscan.Artifact}
	times := []string{"2026-12-15T10:00:00Z", "2026-12-15T10:00:00Z", "2026-12-15T10:01:00Z", "2026-12-15T10:02:00Z"}
	for i, e := range got {
		want, _ := time.Parse(time.RFC3339, times[i])
		if e.Kind != kinds[i] || !e.Seen.Equal(want) {
			t.Errorf("link %d %+v, want kind %s seen %s", i, e, kinds[i], want)
		}
	}
	if tr.links("other") != nil || tr.links("../s1") != nil || tr.links("*") != nil {
		t.Error("links for a session with no transcript")
	}
}

func TestTranscriptLatestTimestampWins(t *testing.T) {
	root, _ := writeTranscript(t, "s1", line("2026-12-15T10:00:00Z", "https://a.example/x")+line("2026-12-15T11:00:00Z", "again https://a.example/x"))
	got := (&transcripts{root: root}).links("s1")
	if len(got) != 1 || got[0].Seen.Hour() != 11 {
		t.Fatalf("links %+v", got)
	}
}

func TestTranscriptReadsOnlyNewBytes(t *testing.T) {
	first := line("2026-12-15T10:00:00Z", "https://a.example/x")
	root, path := writeTranscript(t, "s1", first)
	tr := &transcripts{root: root}
	if got := ids(tr.links("s1")); !slices.Equal(got, []string{"https://a.example/x"}) {
		t.Fatalf("first read %v", got)
	}
	if tr.lastRead != int64(len(first)) {
		t.Fatalf("first read %d bytes, want %d", tr.lastRead, len(first))
	}
	more := line("2026-12-15T10:05:00Z", "https://b.example/y")
	appendTo(t, path, more)
	if got := ids(tr.links("s1")); !slices.Equal(got, []string{"https://a.example/x", "https://b.example/y"}) {
		t.Fatalf("second read %v", got)
	}
	if tr.lastRead != int64(len(more)) {
		t.Fatalf("second read %d bytes, want only the appended %d", tr.lastRead, len(more))
	}
}

func TestTranscriptPartialLine(t *testing.T) {
	full := line("2026-12-15T10:05:00Z", "https://b.example/y")
	root, path := writeTranscript(t, "s1", line("2026-12-15T10:00:00Z", "https://a.example/x")+full[:20])
	tr := &transcripts{root: root}
	if got := ids(tr.links("s1")); !slices.Equal(got, []string{"https://a.example/x"}) {
		t.Fatalf("with a partial line %v", got)
	}
	appendTo(t, path, full[20:])
	if got := ids(tr.links("s1")); !slices.Equal(got, []string{"https://a.example/x", "https://b.example/y"}) {
		t.Fatalf("once the line is finished %v", got)
	}
}

func TestTranscriptShrunkRestarts(t *testing.T) {
	root, path := writeTranscript(t, "s1", line("2026-12-15T10:00:00Z", "https://a.example/x")+line("2026-12-15T10:01:00Z", "https://b.example/y"))
	tr := &transcripts{root: root}
	tr.links("s1")
	if err := os.WriteFile(path, []byte(line("2026-12-15T12:00:00Z", "https://c.example/z")), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ids(tr.links("s1")); !slices.Equal(got, []string{"https://c.example/z"}) {
		t.Fatalf("after the file shrank %v", got)
	}
}

func TestTranscriptLongLine(t *testing.T) {
	long := make([]byte, 1<<20)
	for i := range long {
		long[i] = 'a'
	}
	root, _ := writeTranscript(t, "s1", line("2026-12-15T10:00:00Z", string(long)+" https://a.example/x"))
	if got := ids((&transcripts{root: root}).links("s1")); !slices.Equal(got, []string{"https://a.example/x"}) {
		t.Fatalf("links %v", got)
	}
}

func TestTranscriptLineWithoutTimestamp(t *testing.T) {
	body := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"https://none.example/a"}]}}` + "\n" +
		`{"type":"assistant","timestamp":"yesterday","message":{"role":"assistant","content":[{"type":"text","text":"https://bad.example/b"}]}}` + "\n" +
		`{"type":"assistant","timestamp":12,"message":{"role":"assistant","content":[{"type":"text","text":"https://number.example/c"}]}}` + "\n"
	root, _ := writeTranscript(t, "s1", body)
	got := (&transcripts{root: root}).links("s1")
	if want := []string{"https://none.example/a", "https://bad.example/b", "https://number.example/c"}; !slices.Equal(ids(got), want) {
		t.Fatalf("links %v, want %v", ids(got), want)
	}
	for _, e := range got {
		if !e.Seen.IsZero() {
			t.Errorf("%s seen at %s, want the zero time", e.Text, e.Seen)
		}
	}
}
