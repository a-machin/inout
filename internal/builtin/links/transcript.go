package links

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/linkscan"
)

// transcripts reads the links in sessions' conversations. Each is read on
// from where the last read stopped, and its links are kept, so a long one is
// read once.
type transcripts struct {
	reader   conversation.Reader
	files    map[string]*transcriptFile // by path
	lastRead int64                      // how much the last links call read, for tests
	// paths remembers where each session's conversation was found, and
	// missed when one was last searched for and not found, so neither
	// search runs on every open.
	paths  map[string]string
	missed map[string]time.Time
	now    func() time.Time
}

// searchAgain is how long a session whose conversation wasn't found goes
// before it's searched for again.
const searchAgain = time.Minute

// transcriptFile is what's been read of one conversation.
type transcriptFile struct {
	next  conversation.Cursor // where the next read starts
	links map[string]entry    // by id, each seen at the latest record that had it
	order []string            // ids, in the order they first appeared
}

// path is session's conversation, or "" when there's none. It looks where
// it was found last time, then among those of sessions started in cwd (the
// tab's directory, where Claude usually started), and only then through all
// of them, which with a few hundred folders can take seconds.
func (t *transcripts) path(session, cwd string) string {
	if session == "" {
		return ""
	}
	if path := t.paths[session]; path != "" {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	if cwd != "" {
		if found, _, _ := t.reader.List(conversation.Query{IDs: []string{session}, Cwd: cwd}); len(found) > 0 {
			t.remember(session, found[0].Path)
			return found[0].Path
		}
	}
	now := time.Now
	if t.now != nil {
		now = t.now
	}
	if at, ok := t.missed[session]; ok && now().Sub(at) < searchAgain {
		return ""
	}
	if found, err := t.reader.Find(session, ""); err == nil {
		t.remember(session, found.Path)
		return found.Path
	}
	if t.missed == nil {
		t.missed = map[string]time.Time{}
	}
	t.missed[session] = now()
	return ""
}

// remember notes where session's conversation is.
func (t *transcripts) remember(session, path string) {
	if t.paths == nil {
		t.paths = map[string]string{}
	}
	t.paths[session] = path
	delete(t.missed, session)
}

// links are the links in session's conversation, in the order they first
// appeared, each seen at the latest record that had it. nil when the
// session has none. cwd is the tab's directory, "" for none.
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
	t.lastRead = tf.read(t.reader, path)
	out := make([]entry, 0, len(tf.order))
	for _, id := range tf.order {
		out = append(out, tf.links[id])
	}
	return out
}

// read reads what was added to the conversation at path since the last read,
// and says how much that was. One that was written again is read again from
// the start. A last record that isn't finished is left for next time.
func (tf *transcriptFile) read(r conversation.Reader, path string) int64 {
	want := conversation.Messages | conversation.Calls | conversation.Results
	add := func(e *conversation.Entry) bool { tf.add(e); return true }
	from := tf.next
	next, err := r.Read(path, from, want, add)
	if errors.Is(err, conversation.ErrRewritten) {
		*tf = transcriptFile{links: map[string]entry{}}
		from = 0
		next, _ = r.Read(path, from, want, add)
	}
	tf.next = next
	return int64(next - from)
}

// add takes the links in one record. What the agent and the user say is read
// for files as well as URLs; tool input and output only for URLs, as a
// grep's output is full of paths nobody asked for. A record that doesn't say
// when it was still counts, seen at the zero time.
func (tf *transcriptFile) add(e *conversation.Entry) {
	if e.Provisional || e.Queued || e.Role == conversation.RoleSystem {
		return
	}
	for _, p := range e.Parts {
		switch p.Kind {
		case conversation.Message, conversation.Interruption:
			tf.found(findAll(p.Text), e.Time)
		case conversation.ToolCall:
			if !bytes.Contains(p.Call.Input, []byte("http")) {
				continue
			}
			var input any
			if json.Unmarshal(p.Call.Input, &input) != nil {
				continue
			}
			for _, s := range stringsIn(input) {
				tf.found(findURLs(s), e.Time)
			}
		case conversation.ToolResult:
			tf.found(findURLs(p.Result.Text), e.Time)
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
