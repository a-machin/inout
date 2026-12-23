package work

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A forum that has grown is read from where it was left, and one that was
// changed any other way is read again from the start.
func TestForumReadsOnlyWhatWasAdded(t *testing.T) {
	dir := t.TempDir()
	f, err := OpenForum(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	texts := func() string {
		t.Helper()
		posts, err := f.Read("", "")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range posts {
			out = append(out, p.Text)
		}
		return strings.Join(out, " ")
	}
	for _, s := range []string{"one", "two"} {
		if _, err := f.Post(Post{Kind: "note", Text: s}, now); err != nil {
			t.Fatal(err)
		}
	}
	if got := texts(); got != "one two" {
		t.Fatal(got)
	}
	whole := f.wholeReads
	if _, err := f.Post(Post{Kind: "note", Text: "three", Summary: "s", NeedsUser: true}, now); err != nil {
		t.Fatal(err)
	}
	if got := texts(); got != "one two three" || f.wholeReads != whole {
		t.Fatalf("%q, with %d reads of the whole file", got, f.wholeReads-whole)
	}
	if posts, _ := f.Read("p2", ""); len(posts) != 1 || posts[0].Summary != "s" || !posts[0].NeedsUser {
		t.Fatalf("the new fields didn't come back: %+v", posts)
	}

	path := filepath.Join(dir, "forum.jsonl")
	add := func(s string) {
		t.Helper()
		file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	// Half a line another process is still writing isn't lost.
	add(`{"id":"p4","kind":"note",`)
	if got := texts(); got != "one two three" {
		t.Fatal(got)
	}
	add(`"text":"four"}` + "\n")
	if got := texts(); got != "one two three four" {
		t.Fatal(got)
	}
	// A whole post with no newline after it yet shows, once, along with the
	// ones before it.
	add(`{"id":"p5","kind":"note","text":"five"}` + "\n" + `{"id":"p6","kind":"note","text":"six"}`)
	for range 2 {
		if got := texts(); got != "one two three four five six" {
			t.Fatal(got)
		}
	}
	add("\n")
	if got := texts(); got != "one two three four five six" {
		t.Fatal(got)
	}
	// Edited by hand, and as long as it was.
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"two"`, `"TWO"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, now, now); err != nil {
		t.Fatal(err)
	}
	if got := texts(); got != "one TWO three four five six" {
		t.Fatal(got)
	}
	// Edited by hand, and longer than it was.
	data, _ = os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"six"`, `"six, put right"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := texts(); got != "one TWO three four five six, put right" {
		t.Fatal(got)
	}
}
