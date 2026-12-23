package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
)

func TestReadContext(t *testing.T) {
	cases := []struct {
		name, file, model string
		windows           map[string]int
		used, window      int
		ok                bool
	}{
		{"last main-chain message counts, a later sidechain one is skipped", "transcript_main.jsonl", "", nil, 12002, 200000, true},
		{"a half-written last line is skipped", "transcript_halfwritten.jsonl", "", nil, 12002, 200000, true},
		{"a [1m] model in the message gives 1M", "transcript_1m.jsonl", "", nil, 12002, 1000000, true},
		{"a [1m] session model gives 1M", "transcript_main.jsonl", "claude-opus-5[1m]", nil, 12002, 1000000, true},
		{"250k used with an unknown model gives 1M", "transcript_250k.jsonl", "", nil, 250005, 1000000, true},
		{"contextWindows overrides by message model", "transcript_main.jsonl", "", map[string]int{"claude-opus-5": 500000}, 12002, 500000, true},
		{"contextWindows overrides by session model", "transcript_main.jsonl", "other", map[string]int{"other": 300000}, 12002, 300000, true},
		{"the message's model beats the session's", "transcript_main.jsonl", "other", map[string]int{"other": 300000, "claude-opus-5": 400000}, 12002, 400000, true},
		{"a message without usage gives nothing", "transcript_nousage.jsonl", "", nil, 0, 0, false},
		{"an empty file gives nothing", "transcript_empty.jsonl", "", nil, 0, 0, false},
		{"a missing file gives nothing", "no-such.jsonl", "", nil, 0, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ReadContext(NewReader(""), filepath.Join("testdata", c.file), c.model, c.windows)
			if ok != c.ok || got.Used != c.used || got.Window != c.window {
				t.Fatalf("got %+v, %v; want used %d window %d ok %v", got, ok, c.used, c.window, c.ok)
			}
		})
	}
}

// sized is a reader whose conversations say how big the window is.
type sized struct{ conversation.Reader }

func (sized) ReadBack(_ string, _ int64, _ conversation.Want, entry func(*conversation.Entry) bool) (bool, error) {
	entry(&conversation.Entry{Model: "m", Usage: &conversation.Usage{Context: 10, Window: 400_000}})
	return false, nil
}

func TestReadContextTakesTheRecordedWindow(t *testing.T) {
	if got, ok := ReadContext(sized{}, "", "", nil); !ok || got != (Context{Used: 10, Window: 400_000}) {
		t.Fatalf("%+v %v", got, ok)
	}
	if got, _ := ReadContext(sized{}, "", "", map[string]int{"m": 5}); got.Window != 5 {
		t.Fatalf("a setting doesn't win: %+v", got)
	}
}

func TestReadContextOfHugeTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	filler := fmt.Sprintf(`{"type":"user","message":{"content":%q}}`+"\n", strings.Repeat("x", 100000))
	for written := 0; written < 50<<20; written += len(filler) {
		f.WriteString(filler)
	}
	f.WriteString(`{"type":"assistant","isSidechain":false,"message":{"model":"m","usage":{"input_tokens":1,"cache_creation_input_tokens":2,"cache_read_input_tokens":3}}}` + "\n")
	f.Close()
	start := time.Now()
	got, ok := ReadContext(NewReader(""), path, "", nil)
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Fatalf("took %v", took)
	}
	if !ok || got.Used != 6 {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestReadContextIgnoresMessagesBeyondTheTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.jsonl")
	line := `{"type":"assistant","isSidechain":false,"message":{"model":"m","usage":{"input_tokens":1,"cache_creation_input_tokens":2,"cache_read_input_tokens":3}}}` + "\n"
	body := line + strings.Repeat(`{"type":"user","message":{"content":"`+strings.Repeat("y", 1000)+`"}}`+"\n", 5000)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadContext(NewReader(""), path, "", nil); ok {
		t.Fatal("found a message outside the last 4 MB")
	}
}

func TestTranscriptExists(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", "-Users-a-work")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "sess-1.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(proj, "sess-dir.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		home, session string
		want          bool
	}{
		{home, "sess-1", true},
		{home, "sess-2", false},
		{home, "", false},
		{home, "*", false},
		{home, "../-Users-a-work/sess-1", false},
		{home, "sess-dir", false},
		{t.TempDir(), "sess-1", false},
		{"", "sess-1", false},
	}
	for _, c := range cases {
		if got := TranscriptExists(c.home, c.session); got != c.want {
			t.Errorf("TranscriptExists(%q, %q) = %v, want %v", c.home, c.session, got, c.want)
		}
	}
}
