package links

import (
	"bufio"
	"bytes"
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
	// paths remembers where each session's transcript was found, and
	// missed when one was last searched for and not found, so neither
	// search runs on every open.
	paths  map[string]string
	missed map[string]time.Time
	glob   func(pattern string) ([]string, error) // filepath.Glob; tests count calls
	now    func() time.Time
}

// searchAgain is how long a session whose transcript wasn't found goes
// before it's searched for again.
const searchAgain = time.Minute

// claudeFolder is the folder under root Claude Code keeps the transcripts
// of sessions started in dir: dir with every character but a letter, a
// digit or - made a - ("/Users/a/.claude" is "-Users-a--claude").
func claudeFolder(dir string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, dir)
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

// path is session's transcript, or "" when there's none. It looks where
// it was found last time, then in the folder for cwd (the tab's
// directory, where Claude usually started), and only then through every
// project's folder, which with a few hundred of them can take seconds.
func (t *transcripts) path(session, cwd string) string {
	if t.root == "" || session == "" || session != filepath.Base(session) || strings.ContainsAny(session, `*?[\`) || strings.HasPrefix(session, ".") {
		return ""
	}
	regular := func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && info.Mode().IsRegular()
	}
	if path := t.paths[session]; path != "" && regular(path) {
		return path
	}
	if cwd != "" {
		// Claude names the folder after the real directory: /tmp/x on a
		// Mac is /private/tmp/x.
		dirs := []string{cwd}
		if real, err := filepath.EvalSymlinks(cwd); err == nil && real != cwd {
			dirs = append(dirs, real)
		}
		for _, dir := range dirs {
			if path := filepath.Join(t.root, claudeFolder(dir), session+".jsonl"); regular(path) {
				t.remember(session, path)
				return path
			}
		}
	}
	now := time.Now
	if t.now != nil {
		now = t.now
	}
	if at, ok := t.missed[session]; ok && now().Sub(at) < searchAgain {
		return ""
	}
	glob := filepath.Glob
	if t.glob != nil {
		glob = t.glob
	}
	found, _ := glob(filepath.Join(t.root, "*", session+".jsonl"))
	for _, path := range found {
		if regular(path) {
			t.remember(session, path)
			return path
		}
	}
	if t.missed == nil {
		t.missed = map[string]time.Time{}
	}
	t.missed[session] = now()
	return ""
}

// remember notes where session's transcript is.
func (t *transcripts) remember(session, path string) {
	if t.paths == nil {
		t.paths = map[string]string{}
	}
	t.paths[session] = path
	delete(t.missed, session)
}

// links are the links in session's transcript, in the order they first
// appeared, each seen at the latest line that had it. nil when the
// session has no transcript. cwd is the tab's directory, "" for none.
func (t *transcripts) links(session, cwd string) []entry {
	t.lastRead = 0
	path := t.path(session, cwd)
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

// transcriptLine is the part of a transcript line read for links. The
// content is decoded as any so each line, tool results and all, is
// decoded in one go rather than once per level.
type transcriptLine struct {
	Type      string          `json:"type"`
	Timestamp json.RawMessage `json:"timestamp"`
	Message   struct {
		Content any `json:"content"`
	} `json:"message"`
}

// add takes the links in one line. What Claude and the user say is read
// for files as well as URLs; tool input and output only for URLs, as a
// grep's output is full of paths nobody asked for. A line with a missing
// or unreadable timestamp still counts, seen at the zero time.
func (tf *transcriptFile) add(raw []byte) {
	// Only a line with a URL or a / in it can have a link.
	if !bytes.Contains(raw, []byte("http")) && !bytes.Contains(raw, []byte("/")) {
		return
	}
	var l transcriptLine
	if json.Unmarshal(raw, &l) != nil || (l.Type != "assistant" && l.Type != "user") {
		return
	}
	var when time.Time
	var ts string
	if json.Unmarshal(l.Timestamp, &ts) == nil {
		when, _ = time.Parse(time.RFC3339Nano, ts)
	}
	switch content := l.Message.Content.(type) {
	case string:
		tf.found(findAll(content), when)
	case []any:
		for _, b := range content {
			b, _ := b.(map[string]any)
			switch b["type"] {
			case "text":
				text, _ := b["text"].(string)
				tf.found(findAll(text), when)
			case "tool_use":
				for _, s := range stringsIn(b["input"]) {
					tf.found(findURLs(s), when)
				}
			case "tool_result":
				for _, s := range resultTexts(b["content"]) {
					tf.found(findURLs(s), when)
				}
			}
		}
	}
}

// findAll is linkscan.Find, skipping text that can't hold a link.
func findAll(s string) []linkscan.Link {
	if !strings.Contains(s, "/") {
		return nil
	}
	return linkscan.Find(s)
}

// findURLs is linkscan.FindURLs, skipping text with no URL.
func findURLs(s string) []linkscan.Link {
	if !strings.Contains(s, "http") {
		return nil
	}
	return linkscan.FindURLs(s)
}

// resultTexts is a tool result's text: the string itself, or the text of
// each of its text blocks.
func resultTexts(content any) []string {
	switch content := content.(type) {
	case string:
		return []string{content}
	case []any:
		var out []string
		for _, b := range content {
			if b, ok := b.(map[string]any); ok && b["type"] == "text" {
				if text, ok := b["text"].(string); ok {
					out = append(out, text)
				}
			}
		}
		return out
	}
	return nil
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
