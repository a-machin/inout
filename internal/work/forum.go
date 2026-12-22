package work

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"slices"
	"strings"
	"sync"
	"time"
)

// From says who wrote a post. A's own posts have Key "A" and no Tab.
// Lines written before the fields had tags spell them Tab, Key and Title;
// the decoder matches names whatever their case, so those still read.
type From struct {
	Tab   string `json:"tab"`
	Key   string `json:"key"`
	Title string `json:"title"`
	// Home is the project the author is in, only on a post made in another
	// project's forum ("no project" for a tab at the top level). Empty for a
	// post from inside the project.
	Home string `json:"home,omitempty"`
}

// Name is who wrote a post as the forum, the hook and a wake prompt say
// it: "A" only for A's own post (key A and no tab), otherwise the key and
// title, and "(from <project>)" after it for a post from another project. A session whose key and title come out as A anyway is called
// "session A", so it never reads as A; a post with neither is "someone".
func (f From) Name() string {
	if f.Key == "A" && f.Tab == "" {
		return "A"
	}
	name := strings.TrimSpace(f.Key + " " + f.Title)
	switch {
	case name == "":
		name = "someone"
	case strings.EqualFold(name, "A"):
		name = "session " + name
	}
	if f.Home != "" {
		name += " (from " + f.Home + ")"
	}
	return name
}

// Post is one message in a project's forum.
type Post struct {
	ID      string   `json:"id"` // "p1", "p2", ... per project
	At      int64    `json:"at"`
	From    From     `json:"from"`
	Kind    string   `json:"kind"` // decision contract status question challenge note
	Text    string   `json:"text"`
	Affects []string `json:"affects,omitempty"` // "1B", "1B1", "main", "all"
	ReplyTo string   `json:"replyTo,omitempty"`
}

var postKinds = map[string]bool{
	"decision": true, "contract": true, "status": true,
	"question": true, "challenge": true, "note": true,
}

// Forum is a project's posts, one JSON post per line in forum.jsonl. It is
// safe for concurrent use, but only one process should write the file.
type Forum struct {
	path string
	mu   sync.Mutex
	next int
	// posts is what the file held when it had this size and time, so a read
	// of a file that hasn't changed needn't decode it again. They are never
	// changed: Read gives copies.
	posts []Post
	size  int64
	mod   time.Time
}

// OpenForum opens the forum in projectDir, which need not have a file yet.
// Ids continue from the last post in the file.
func OpenForum(projectDir string) (*Forum, error) {
	f := &Forum{path: filepath.Join(projectDir, "forum.jsonl"), next: 1}
	posts, err := f.readAll()
	if err != nil {
		return nil, err
	}
	for _, p := range posts {
		if n, err := strconv.Atoi(strings.TrimPrefix(p.ID, "p")); err == nil && n >= f.next {
			f.next = n + 1
		}
	}
	return f, nil
}

// Post appends p, giving it the next id and now as its time. An unknown
// kind is refused and nothing is written.
func (f *Forum) Post(p Post, now time.Time) (Post, error) {
	if !postKinds[p.Kind] {
		return Post{}, fmt.Errorf("unknown post kind %q", p.Kind)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p.ID = "p" + strconv.Itoa(f.next)
	p.At = now.Unix()
	line, err := json.Marshal(p)
	if err != nil {
		return Post{}, err
	}
	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return Post{}, err
	}
	// A crash mid-append can leave a last line with no newline; start afresh.
	if end, err := endsWithoutNewline(file); err != nil {
		file.Close()
		return Post{}, err
	} else if end {
		line = append([]byte{'\n'}, line...)
	}
	if _, err := file.Write(append(line, '\n')); err != nil {
		file.Close()
		return Post{}, err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return Post{}, err
	}
	if err := file.Close(); err != nil {
		return Post{}, err
	}
	f.next++
	return p, nil
}

// Read returns the posts after the post with id since ("" is from the
// start), keeping only those whose Affects contains affecting ("" keeps all).
func (f *Forum) Read(since string, affecting string) ([]Post, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	posts, err := f.readAll()
	if err != nil {
		return nil, err
	}
	if since != "" {
		for i, p := range posts {
			if p.ID == since {
				posts = posts[i+1:]
				break
			}
		}
	}
	var out []Post
	for _, p := range posts {
		if affecting == "" || contains(p.Affects, affecting) {
			p.Affects = slices.Clone(p.Affects) // the kept posts stay as read
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *Forum) readAll() ([]Post, error) {
	// Looked at before the read, so a line added between the two is only
	// read once more than it need be, and never missed.
	info, err := os.Stat(f.path)
	if os.IsNotExist(err) {
		f.posts = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if f.posts != nil && info.Size() == f.size && info.ModTime().Equal(f.mod) {
		return f.posts, nil
	}
	data, err := os.ReadFile(f.path)
	if os.IsNotExist(err) {
		f.posts = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var posts []Post
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, len(data)+1)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var p Post
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil {
			log.Printf("work: skipping unreadable line in %s: %v", f.path, err)
			continue
		}
		posts = append(posts, p)
	}
	if err := sc.Err(); err != nil {
		return posts, err
	}
	f.posts, f.size, f.mod = posts, info.Size(), info.ModTime()
	return posts, nil
}

// endsWithoutNewline is true when file has content and its last byte is not
// a newline.
func endsWithoutNewline(file *os.File) (bool, error) {
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return false, err
	}
	last := make([]byte, 1)
	if _, err := file.ReadAt(last, info.Size()-1); err != nil {
		return false, err
	}
	return last[0] != '\n', nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Names reports whether affects names the session with key. A workstream
// such as "1B" names "1B2" only when newestOnWorkstream (the caller says
// whether it is the newest open session there); a session such as "1B1"
// names only itself; "main" names the main agent (key "main"). "all" names
// nobody: it wakes no one, and the hook delivers it.
func Names(affects []string, key string, newestOnWorkstream bool) bool {
	for _, a := range affects {
		switch {
		case a == "all" || a == "":
		case a == key:
			return true
		case newestOnWorkstream && isWorkstream(a) && isSessionOf(key, a):
			return true
		}
	}
	return false
}

// isWorkstream is true for a name ending in a letter, such as "1B"; a name
// ending in a digit, such as "1B1", is one session.
func isWorkstream(a string) bool {
	c := a[len(a)-1]
	return c < '0' || c > '9'
}

// isSessionOf is true when key is workstream followed by digits.
func isSessionOf(key, workstream string) bool {
	rest, ok := strings.CutPrefix(key, workstream)
	if !ok || rest == "" {
		return false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ReadFrom is the forum_read call that gives post id and those after it:
// `forum_read since p16` for p17, and `forum_read` for the first post. The
// tool can't read one post by its id.
func ReadFrom(id string) string {
	if n, err := strconv.Atoi(strings.TrimPrefix(id, "p")); err == nil && n > 1 && strings.HasPrefix(id, "p") {
		return "forum_read since p" + strconv.Itoa(n-1)
	}
	return "forum_read"
}
