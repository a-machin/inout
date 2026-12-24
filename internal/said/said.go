// Package said keeps what A and Claude said in InOut's sessions, for the
// palette to search. It's one text file with a message a line, read on from
// each transcript as that grows, and never held in memory between searches.
// One file, as opening a file can take milliseconds on a Mac with security
// software, and a search would open hundreds.
package said

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// maxMessage is the most of one message kept, in bytes: a pasted log can
	// be megabytes.
	maxMessage = 64 << 10
	// lineLength is about how many characters of a message a hit shows, and
	// leadLength how many of them come before the match.
	lineLength = 200
	leadLength = 50
	// minText is the fewest letters searched for in what was said.
	minText = 3
	// stretch is how long Update works before it rests.
	stretch = 50 * time.Millisecond
	// chunk is how much of the text a search reads at a time.
	chunk = 1 << 20
)

// state is index.json: the text file, how much of it goes with this state, and
// how far each conversation has been read.
type state struct {
	Text  string           `json:"text"`
	Size  int64            `json:"size"`
	Next  int              `json:"next"`            // the next conversation's number
	Stale bool             `json:"stale,omitempty"` // the text has something that's nobody's, to rewrite without
	Convs map[string]place `json:"convs"`
}

// place is how far a conversation has been read: its number in the text, the
// file, and where the next read starts.
type place struct {
	N    int                 `json:"n"`
	Path string              `json:"path"`
	Read conversation.Cursor `json:"read"`
	Last int64               `json:"last"` // when something was last said in it, unix seconds
}

// Index is the text and what's in it, in dir.
type Index struct {
	dir    string
	reader conversation.Reader
	rest   int   // how long Update rests, in times what it worked
	read   int64 // how much of the conversations was read, for tests

	updating sync.Mutex // one Update at a time
	mu       sync.Mutex // guards what's below, never held over reading
	st       state
	loaded   bool
	unsaved  bool // st has changed since index.json was written
}

// Open is the index in dir of the conversations reader reads. It reads nothing
// yet.
func Open(dir string, reader conversation.Reader) *Index {
	return &Index{dir: dir, reader: reader, rest: 1}
}

// loadLocked reads index.json the first time. One that's missing or doesn't
// read, or whose text has gone, is an empty index, so everything is read
// again. x.mu must be held.
func (x *Index) loadLocked() error {
	if x.loaded {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(x.dir, "index.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var st state
	if json.Unmarshal(b, &st) != nil || st.Convs == nil || filepath.Base(st.Text) != st.Text {
		st = state{}
	} else if info, err := os.Stat(filepath.Join(x.dir, st.Text)); err != nil || info.Size() < st.Size {
		st = state{}
	}
	if st.Convs == nil {
		st = state{Text: "said-0.txt", Convs: map[string]place{}}
	}
	x.st, x.loaded = st, true
	return nil
}

// Update reads what sessions' transcripts have gained since the last Update,
// and forgets every other session and those whose transcript has gone.
// changed is whether a search could now find something else. It rests as long
// as it works, so it never takes more than about half a core, and stops when
// ctx ends, to carry on from there the next time.
func (x *Index) Update(ctx context.Context, sessions []string) (changed bool, err error) {
	x.updating.Lock()
	defer x.updating.Unlock()
	x.mu.Lock()
	err = x.loadLocked()
	x.mu.Unlock()
	if err != nil {
		return false, err
	}
	var sources map[string]conversation.Source
	if len(sessions) > 0 {
		if sources, err = x.sources(sessions); err != nil {
			return false, err
		}
	}
	// Saved once at the end, as each save waits for the disk. Stopping before
	// it only means reading the same again: the text is cut back first.
	defer func() {
		if serr := x.save(); err == nil {
			err = serr
		}
	}()
	todo, gone := x.compare(sources)
	if gone {
		if err := x.rewrite(); err != nil {
			return false, err
		}
		changed = true
	}
	if len(todo) == 0 {
		return changed, nil
	}
	if err := os.MkdirAll(x.dir, 0o700); err != nil {
		return changed, err
	}
	f, err := os.OpenFile(filepath.Join(x.dir, x.st.Text), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return changed, err
	}
	defer f.Close()
	if err := f.Truncate(x.st.Size); err != nil {
		return changed, err
	}
	if _, err := f.Seek(x.st.Size, io.SeekStart); err != nil {
		return changed, err
	}
	p := &pace{ctx: ctx, rest: x.rest, since: time.Now()}
	var unread error // one that can't be read doesn't hold up the rest
	for _, s := range todo {
		more, rerr, err := x.catchUp(p, f, s)
		changed = changed || more
		if err != nil {
			return changed, err
		}
		unread = errors.Join(unread, rerr)
	}
	return changed, unread
}

// sources is the conversation of each of sessions that has one.
func (x *Index) sources(sessions []string) (map[string]conversation.Source, error) {
	list, _, err := x.reader.List(conversation.Query{IDs: sessions})
	if err != nil {
		return nil, err
	}
	out := map[string]conversation.Source{}
	for _, src := range list {
		// One kept in two folders is always read from the same one.
		if was, ok := out[src.ID]; !ok || filepath.Dir(src.Path) < filepath.Dir(was.Path) {
			out[src.ID] = src
		}
	}
	return out, nil
}

// compare puts the index in step with sources, the conversations there now:
// todo is those with something to read, and gone whether the text has something
// that's now nobody's.
func (x *Index) compare(sources map[string]conversation.Source) (todo []string, gone bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for s := range x.st.Convs {
		if _, ok := sources[s]; !ok {
			delete(x.st.Convs, s)
			x.st.Stale, x.unsaved = true, true
		}
	}
	for s, src := range sources {
		at, known := x.st.Convs[s]
		switch {
		case known && at.Path == src.Path && int64(at.Read) == src.Size:
			continue
		case known && at.Path == src.Path && int64(at.Read) < src.Size:
		default: // new, or written again from the start
			x.st.Stale = x.st.Stale || known
			x.startLocked(s, src.Path)
		}
		todo = append(todo, s)
	}
	slices.Sort(todo)
	return todo, x.st.Stale
}

// startLocked has session's conversation, at path, read from the start, under
// a number of its own. x.mu must be held.
func (x *Index) startLocked(session, path string) place {
	at := place{N: x.st.Next, Path: path}
	x.st.Convs[session] = at
	x.st.Next++
	x.unsaved = true
	return at
}

// rewrite writes the text again without what's nobody's, in a file of another
// name, so that index.json and the text it names always go together.
func (x *Index) rewrite() error {
	old := x.st.Text
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(old, "said-"), ".txt"))
	name := "said-" + strconv.Itoa(n+1) + ".txt"
	live := map[int]bool{}
	for _, at := range x.st.Convs {
		live[at.N] = true
	}
	f, err := os.OpenFile(filepath.Join(x.dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 64<<10)
	size := int64(0)
	err = eachLine(filepath.Join(x.dir, old), x.st.Size, func(line, _ []byte) {
		if n, _, ok := cutNumber(line); ok && live[int(n)] {
			w.Write(line)
			w.WriteByte('\n')
			size += int64(len(line)) + 1
		}
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err = errors.Join(err, w.Flush(), f.Close()); err != nil {
		os.Remove(filepath.Join(x.dir, name))
		return err
	}
	x.mu.Lock()
	x.st.Text, x.st.Size, x.st.Stale, x.unsaved = name, size, false, true
	x.mu.Unlock()
	return x.save()
}

// save writes index.json, if it has changed, and then deletes any text it
// doesn't name.
func (x *Index) save() error {
	x.mu.Lock()
	if !x.unsaved {
		x.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(x.st)
	text := x.st.Text
	x.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(x.dir, 0o700); err != nil {
		return err
	}
	if err := store.WriteFile(filepath.Join(x.dir, "index.json"), b); err != nil {
		return err
	}
	x.mu.Lock()
	x.unsaved = false
	x.mu.Unlock()
	files, err := filepath.Glob(filepath.Join(x.dir, "said-*.txt"))
	for _, f := range files {
		if filepath.Base(f) != text {
			err = errors.Join(err, os.Remove(f))
		}
	}
	return err
}

// catchUp adds what session's conversation has gained to the text, f. unread is
// why the conversation couldn't be read, and err why Update has to stop.
func (x *Index) catchUp(p *pace, f *os.File, session string) (changed bool, unread, err error) {
	x.mu.Lock()
	at := x.st.Convs[session]
	x.mu.Unlock()
	for {
		var text []byte
		more := false
		next, err := x.reader.Read(at.Path, at.Read, conversation.Messages, func(e *conversation.Entry) bool {
			if e.Provisional {
				return true // read once it's finished
			}
			if m, ok := messageIn(e); ok {
				text = appendMessage(text, at.N, m)
				if !m.at.IsZero() {
					at.Last = m.at.Unix()
				}
			}
			more = p.due()
			return !more
		})
		if errors.Is(err, fs.ErrNotExist) {
			return changed, nil, nil // the next Update forgets it
		}
		if errors.Is(err, conversation.ErrRewritten) && at.Read > 0 {
			// What it had goes the next time the text is written again.
			x.mu.Lock()
			at = x.startLocked(session, at.Path)
			x.st.Stale = true
			x.mu.Unlock()
			changed = true
			continue
		}
		if err != nil {
			return changed, err, nil
		}
		x.read += int64(next - at.Read)
		if next == at.Read {
			return changed, nil, nil // only a line still being written
		}
		if _, err := f.Write(text); err != nil {
			// What got in is cut off by the next Update.
			return changed, nil, err
		}
		at.Read = next
		x.mu.Lock()
		x.st.Convs[session] = at
		x.st.Size += int64(len(text))
		x.unsaved = true
		x.mu.Unlock()
		changed = changed || len(text) > 0
		if err := p.take(); err != nil {
			return changed, nil, err
		}
		if !more {
			return changed, nil, nil
		}
	}
}

// message is something said in a session, by A or by the agent. It is as
// written, so it needs redacting before it's kept.
type message struct {
	at    time.Time // zero when the record doesn't say
	agent bool
	text  string
}

// messageIn is what e says, and false when neither A nor the agent says
// anything in it: a subagent's, and what the agent's program or InOut put in.
func messageIn(e *conversation.Entry) (message, bool) {
	if e.Subagent {
		return message{}, false
	}
	m := message{at: e.Time, text: e.Typed}
	if e.Role == conversation.RoleAgent {
		if slices.ContainsFunc(e.Parts, func(p conversation.Part) bool { return p.Origin == conversation.Program }) {
			return message{}, false
		}
		m.agent, m.text = true, strings.TrimSpace(e.Words())
	}
	return m, m.text != ""
}

// appendMessage adds m, of conversation n, to text as a line: n, when it was
// said (unix seconds), a for A or c for Claude, and the words.
func appendMessage(text []byte, n int, m message) []byte {
	// Redacted before it's cut, so a secret cut part-way can't slip through.
	words := claude.OneLineWhole(record.Redact(m.text))
	if len(words) > maxMessage {
		words = strings.ToValidUTF8(words[:maxMessage], "")
	}
	if words == "" {
		return text
	}
	who := byte('a')
	if m.agent {
		who = 'c'
	}
	at := int64(0)
	if !m.at.IsZero() {
		at = m.at.Unix()
	}
	text = strconv.AppendInt(text, int64(n), 10)
	text = append(text, '\t')
	text = strconv.AppendInt(text, at, 10)
	text = append(text, '\t', who, '\t')
	text = append(text, words...)
	return append(text, '\n')
}

// cutNumber is the number line starts with and what's after its tab.
func cutNumber(line []byte) (n int64, rest []byte, ok bool) {
	head, rest, ok := bytes.Cut(line, []byte{'\t'})
	if !ok {
		return 0, nil, false
	}
	n, err := strconv.ParseInt(string(head), 10, 64)
	return n, rest, err == nil
}

// eachLine gives each whole line in the first size bytes of the file at path
// to f, without its newline, and the same in lower case. Both are only good
// until f returns.
func eachLine(path string, size int64, f func(line, low []byte)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	r := io.LimitReader(file, size)
	buf := make([]byte, chunk)
	low := make([]byte, chunk)
	have := 0
	for {
		n, err := io.ReadFull(r, buf[have:])
		have += n
		whole := bytes.LastIndexByte(buf[:have], '\n') + 1
		lower(low, buf[:whole])
		for at := 0; at < whole; {
			end := at + bytes.IndexByte(buf[at:whole], '\n')
			f(buf[at:end], low[at:end])
			at = end + 1
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if have = copy(buf, buf[whole:have]); have == len(buf) {
			have = 0 // no line of ours is as long as buf (see maxMessage)
		}
	}
}

// pace has Update rest as long as it works.
type pace struct {
	ctx   context.Context
	rest  int
	since time.Time
}

func (p *pace) due() bool { return time.Since(p.since) >= stretch }

// take rests, if it's time to, and gives ctx's error once it has ended.
func (p *pace) take() error {
	if p.due() {
		select {
		case <-p.ctx.Done():
		case <-time.After(time.Duration(p.rest) * time.Since(p.since)):
		}
		p.since = time.Now()
	}
	return p.ctx.Err()
}

// Query is what to look for: the words, and all of them as typed.
type Query struct {
	phrase string
	words  []string
}

// Words is text as a query.
func Words(text string) Query {
	words := strings.Fields(lowerText(text))
	return Query{phrase: strings.Join(words, " "), words: words}
}

// Empty reports whether there's nothing to look for.
func (q Query) Empty() bool { return len(q.words) == 0 }

// In reports whether every word is in about.
func (q Query) In(about string) bool {
	return len(q.without(about)) == 0
}

// without is the words that aren't in about.
func (q Query) without(about string) []string {
	about = lowerText(about)
	var out []string
	for _, w := range q.words {
		if !strings.Contains(about, w) {
			out = append(out, w)
		}
	}
	return out
}

// Hit is the message of a conversation that matched best.
type Hit struct {
	At     time.Time // zero when the transcript didn't say
	Claude bool      // Claude said it, not A
	Phrase bool      // it has the words as they were typed
	Line   string    // the part of it round the match
}

// Known is the conversations read so far that still had a transcript, and when
// something was last said in each (zero when nothing says).
func (x *Index) Known() map[string]time.Time {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]time.Time{}
	if x.loadLocked() != nil {
		return out
	}
	for s, at := range x.st.Convs {
		if at.Last > 0 {
			out[s] = time.Unix(at.Last, 0)
		} else {
			out[s] = time.Time{}
		}
	}
	return out
}

// Search looks for q in each conversation of about, which has its name and
// project: the newest message with the words as typed, else the newest with
// every word. A word in about needn't be in the message.
func (x *Index) Search(q Query, about map[string]string) (map[string]Hit, error) {
	for range 3 {
		hits, err := x.search(q, about)
		if !errors.Is(err, fs.ErrNotExist) {
			return hits, err
		}
		// Written again under another name since it was looked up, or
		// nothing has been read yet.
	}
	return map[string]Hit{}, nil
}

func (x *Index) search(q Query, about map[string]string) (map[string]Hit, error) {
	x.mu.Lock()
	if err := x.loadLocked(); err != nil {
		x.mu.Unlock()
		return nil, err
	}
	type want struct {
		session string
		need    [][]byte
	}
	wants := map[int]want{}
	for s, text := range about {
		at, ok := x.st.Convs[s]
		if !ok {
			continue
		}
		need := q.without(text)
		if len(need) == 0 {
			need = q.words
		}
		if len(strings.Join(need, "")) < minText {
			continue
		}
		w := want{session: s}
		for _, n := range need {
			w.need = append(w.need, []byte(n))
		}
		wants[at.N] = w
	}
	path, size := filepath.Join(x.dir, x.st.Text), x.st.Size
	x.mu.Unlock()
	hits := map[string]Hit{}
	if len(wants) == 0 {
		return hits, nil
	}
	phrase := []byte(q.phrase)
	err := eachLine(path, size, func(line, low []byte) {
		n, rest, ok := cutNumber(line)
		w, wanted := wants[int(n)]
		if !ok || !wanted {
			return
		}
		secs, rest, ok := cutNumber(rest)
		if !ok || len(rest) < 2 {
			return
		}
		words := rest[2:]
		lowWords := low[len(line)-len(words):]
		at := bytes.Index(lowWords, w.need[0])
		if at < 0 && len(w.need) == len(q.words) {
			return // the phrase has it too
		}
		whole := bytes.Index(lowWords, phrase)
		if whole >= 0 {
			at = whole
		} else if at < 0 || hits[w.session].Phrase {
			return
		}
		for _, n := range w.need[1:] {
			if whole < 0 && !bytes.Contains(lowWords, n) {
				return
			}
		}
		// A conversation's messages are in order, so the last to match is
		// the newest.
		hit := Hit{Claude: rest[0] == 'c', Phrase: whole >= 0, Line: around(string(words), at)}
		if secs > 0 {
			hit.At = time.Unix(secs, 0)
		}
		hits[w.session] = hit
	})
	return hits, err
}

// lowerText is lower for a string.
func lowerText(text string) string {
	out := make([]byte, len(text))
	lower(out, []byte(text))
	return string(out)
}

// lower puts text in out with its ASCII letters in lower case, so every byte
// stays where it was.
func lower(out, text []byte) {
	out = out[:len(text)]
	for i, c := range text {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
}

// around is the part of text round byte at, from the start of a word, with …
// for what's cut.
func around(text string, at int) string {
	from := at
	for n := 0; from > 0 && n < leadLength; n++ {
		_, size := utf8.DecodeLastRuneInString(text[:from])
		from -= size
	}
	if from > 0 {
		if sp := strings.IndexByte(text[from:at], ' '); sp >= 0 {
			from += sp + 1
		}
	}
	to := from
	for n := 0; to < len(text) && n < lineLength; n++ {
		_, size := utf8.DecodeRuneInString(text[to:])
		to += size
	}
	out := strings.TrimSpace(text[from:to])
	if from > 0 {
		out = "…" + out
	}
	if to < len(text) {
		out += "…"
	}
	return out
}

// Within is what q finds in session, the newest most of it, newest first, and
// how many messages match in all.
func (x *Index) Within(session string, q Query, most int) (hits []Hit, all int, err error) {
	for range 3 {
		hits, all, err = x.within(session, q, most)
		if !errors.Is(err, fs.ErrNotExist) {
			return hits, all, err
		}
		// As in Search.
	}
	return nil, 0, nil
}

func (x *Index) within(session string, q Query, most int) (hits []Hit, all int, err error) {
	x.mu.Lock()
	if err := x.loadLocked(); err != nil {
		x.mu.Unlock()
		return nil, 0, err
	}
	at, ok := x.st.Convs[session]
	path, size := filepath.Join(x.dir, x.st.Text), x.st.Size
	x.mu.Unlock()
	if !ok || !q.Enough() {
		return nil, 0, nil
	}
	err = eachLine(path, size, func(line, _ []byte) {
		n, rest, ok := cutNumber(line)
		if !ok || int(n) != at.N {
			return
		}
		secs, rest, ok := cutNumber(rest)
		if !ok || len(rest) < 2 {
			return
		}
		extract := q.Extract(string(rest[2:]))
		if extract == "" {
			return
		}
		all++
		hit := Hit{Claude: rest[0] == 'c', Line: extract}
		if secs > 0 {
			hit.At = time.Unix(secs, 0)
		}
		if hits = append(hits, hit); len(hits) > most {
			hits = hits[1:]
		}
	})
	slices.Reverse(hits) // a conversation's messages are in order
	return hits, all, err
}

// Enough reports whether q has the letters a search of what was said needs.
func (q Query) Enough() bool { return len(strings.Join(q.words, "")) >= minText }

// Extract is the part of text round the match, "" when text hasn't every word.
func (q Query) Extract(text string) string {
	if q.Empty() || !q.In(text) {
		return ""
	}
	low := lowerText(text)
	at := strings.Index(low, q.phrase)
	if at < 0 {
		at = strings.Index(low, q.words[0])
	}
	return around(text, at)
}
