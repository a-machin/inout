package links

import (
	"bufio"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
)

// transcripts reads the links in Claude Code's session transcripts,
// <root>/<folder>/<session>.jsonl. Each file is read on from where the
// last read stopped, and its links are kept, so a long transcript is read
// once.
type transcripts struct {
	root     string                     // ~/.claude/projects; tests use a temp dir
	files    map[string]*transcriptFile // by path
	lastRead int64                      // bytes the last links call read, for tests
}

// transcriptFile is what's been read of one transcript.
type transcriptFile struct {
	offset int64            // where the next read starts: just after the last whole line
	links  map[string]entry // by id, each seen at the latest line that had it
	order  []string         // ids, in the order they first appeared
}

// claudeProjects is where Claude Code keeps its transcripts, or "" when
// there's no home folder.
func claudeProjects() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

// path is session's transcript, or "" when there's none.
func (t *transcripts) path(session string) string {
	if t.root == "" || session == "" || session != filepath.Base(session) || strings.ContainsAny(session, `*?[\`) || strings.HasPrefix(session, ".") {
		return ""
	}
	found, _ := filepath.Glob(filepath.Join(t.root, "*", session+".jsonl"))
	for _, path := range found {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// links are the links in session's transcript, in the order they first
// appeared, each seen at the latest line that had it. nil when the
// session has no transcript.
func (t *transcripts) links(session string) []entry {
	t.lastRead = 0
	path := t.path(session)
	if path == "" {
		return nil
	}
	if t.files == nil {
		t.files = map[string]*transcriptFile{}
	}
	tf := t.files[path]
	if tf == nil {
		tf = &transcriptFile{links: map[string]entry{}}
		t.files[path] = tf
	}
	t.lastRead = tf.read(path)
	out := make([]entry, 0, len(tf.order))
	for _, id := range tf.order {
		out = append(out, tf.links[id])
	}
	return out
}

// read reads the whole lines added to path since the last read, and says
// how many bytes it read. A file that shrank was rewritten, so it's read
// again from the start. A last line with no newline yet is left for next
// time.
func (tf *transcriptFile) read(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0
	}
	if info.Size() < tf.offset {
		*tf = transcriptFile{links: map[string]entry{}}
	}
	if _, err := f.Seek(tf.offset, io.SeekStart); err != nil {
		return 0
	}
	counted := &countingReader{r: f}
	r := bufio.NewReaderSize(counted, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			// io.EOF with a partial line, or a read error: either way
			// the line is read again next time.
			break
		}
		tf.offset += int64(len(line))
		tf.add(line)
	}
	return counted.n
}

// transcriptLine is the part of a transcript line read for links.
type transcriptLine struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// block is one block of a message's content.
type block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Input   json.RawMessage `json:"input"`   // tool_use
	Content json.RawMessage `json:"content"` // tool_result: a string or blocks
}

// add takes the links in one line. What Claude and the user say is read
// for files as well as URLs; tool input and output only for URLs, as a
// grep's output is full of paths nobody asked for.
func (tf *transcriptFile) add(raw []byte) {
	var l transcriptLine
	if json.Unmarshal(raw, &l) != nil || (l.Type != "assistant" && l.Type != "user") {
		return
	}
	var text string
	if json.Unmarshal(l.Message.Content, &text) == nil {
		tf.found(linkscan.Find(text), l.Timestamp)
		return
	}
	var blocks []block
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			tf.found(linkscan.Find(b.Text), l.Timestamp)
		case "tool_use":
			var input any
			json.Unmarshal(b.Input, &input)
			for _, s := range stringsIn(input) {
				tf.found(linkscan.FindURLs(s), l.Timestamp)
			}
		case "tool_result":
			tf.found(linkscan.FindURLs(resultText(b.Content)), l.Timestamp)
		}
	}
}

// found keeps links seen at when, the later time when one is seen again.
func (tf *transcriptFile) found(links []linkscan.Link, when time.Time) {
	for _, l := range links {
		e := entry{Text: l.Text, Kind: l.Kind, Line: l.Line, Seen: when}
		was, ok := tf.links[e.id()]
		if !ok {
			tf.order = append(tf.order, e.id())
		} else if !when.After(was.Seen) {
			continue
		}
		tf.links[e.id()] = e
	}
}

// resultText is a tool result's text: the string itself, or its text
// blocks one after another.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []block
	json.Unmarshal(raw, &blocks)
	var b strings.Builder
	for _, x := range blocks {
		if x.Type == "text" {
			b.WriteString(x.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// stringsIn is every string in a decoded JSON value.
func stringsIn(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, x := range v {
			out = append(out, stringsIn(x)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, k := range slices.Sorted(maps.Keys(v)) {
			out = append(out, stringsIn(v[k])...)
		}
		return out
	}
	return nil
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	return n, err
}
