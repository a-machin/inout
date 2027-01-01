package notesfile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var at = time.Date(2026, 12, 5, 9, 7, 0, 0, time.Local)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Lines added one after another make one list, under a blank line after
// the heading.
func TestAddLineJoinsList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "20261205-abcd.md")
	write(t, path, "# Deploys\n")
	if err := AddLine(path, "first", at); err != nil {
		t.Fatal(err)
	}
	if err := AddLine(path, "second\nline", at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	want := "# Deploys\n\n- 09:07 first\n- 09:10 second line\n"
	if got := read(t, path); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestAddLineBlankLineBefore(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ name, before, want string }{
		{"empty", "", "- 09:07 x\n"},
		{"missing", "\x00", "- 09:07 x\n"},
		{"after text", "# T\n\nsome text\n", "# T\n\nsome text\n\n- 09:07 x\n"},
		{"no newline at the end", "some text", "some text\n\n- 09:07 x\n"},
		{"after a blank line", "some text\n\n", "some text\n\n- 09:07 x\n"},
		{"after a note line", "# T\n\n- 08:00 earlier\n", "# T\n\n- 08:00 earlier\n- 09:07 x\n"},
		{"after a note line with no newline", "- 08:00 earlier", "- 08:00 earlier\n- 09:07 x\n"},
		{"after a plain bullet", "- a bullet\n", "- a bullet\n\n- 09:07 x\n"},
	} {
		path := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "-")+".md")
		if c.before != "\x00" {
			write(t, path, c.before)
		}
		if err := AddLine(path, "x", at); err != nil {
			t.Fatal(err)
		}
		if got := read(t, path); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAddBlockFence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.md")
	write(t, path, "# T\n")
	if err := AddBlock(path, "go test", "ok  inout\n", at); err != nil {
		t.Fatal(err)
	}
	// Four backticks in the text need a fence of five.
	if err := AddBlock(path, "nvim", "a ```` b", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	want := "# T\n\n### 09:07 · go test\n```\nok  inout\n```\n\n### 09:08 · nvim\n`````\na ```` b\n`````\n"
	if got := read(t, path); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// After a blank line, no second one.
	path = filepath.Join(t.TempDir(), "m.md")
	write(t, path, "# T\n\n")
	AddBlock(path, "zsh", "ls", at)
	if got := read(t, path); got != "# T\n\n### 09:07 · zsh\n```\nls\n```\n" {
		t.Fatalf("after a blank line: %q", got)
	}
}

// Something A typed and saved in nvim between two adds is kept: the file
// is only ever appended to, never written whole.
func TestAddKeepsConcurrentEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.md")
	write(t, path, "# T\n")
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	before, _ := os.Stat(path)
	if err := AddLine(path, "one", at); err != nil {
		t.Fatal(err)
	}
	// nvim saving: it writes its own lines into the same file.
	f.Seek(0, 2)
	f.WriteString("typed in nvim\n")
	if err := AddBlock(path, "zsh", "ls", at); err != nil {
		t.Fatal(err)
	}
	if err := AddLine(path, "two", at); err != nil {
		t.Fatal(err)
	}
	want := "# T\n\n- 09:07 one\ntyped in nvim\n\n### 09:07 · zsh\n```\nls\n```\n\n- 09:07 two\n"
	if got := read(t, path); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	after, _ := os.Stat(path)
	if !os.SameFile(before, after) {
		t.Fatal("the file was replaced rather than appended to")
	}
}

func TestHasContent(t *testing.T) {
	dir := t.TempDir()
	for text, want := range map[string]bool{
		"":                      false,
		"# Deploys\n":           false,
		"\n# Deploys\n\n  \n":   false,
		"# Deploys\nmore\n":     true,
		"just a line\n":         true,
		"## a sub-heading\n":    true,
		"# One\n# Two\n":        true,
		"- 09:07 a line only\n": true,
	} {
		path := filepath.Join(dir, "n.md")
		write(t, path, text)
		if got := HasContent(path); got != want {
			t.Errorf("HasContent(%q) = %v", text, got)
		}
	}
	if HasContent(filepath.Join(dir, "missing.md")) {
		t.Error("a missing file has content")
	}
}

// note writes a note and sets when it changed.
func note(t *testing.T, dir, id, text string, changed time.Time) {
	t.Helper()
	path := filepath.Join(dir, id+".md")
	write(t, path, text)
	if err := os.Chtimes(path, changed, changed); err != nil {
		t.Fatal(err)
	}
}

func TestListNewestFirst(t *testing.T) {
	dir := t.TempDir()
	note(t, dir, "20261201-aaaa", "# Oldest\n\nsomething\n", at.Add(-3*time.Hour))
	note(t, dir, "20261203-bbbb", "# Newest\n\nsomething\n", at)
	note(t, dir, "20261202-cccc", "no heading\n", at.Add(-time.Hour))
	note(t, dir, "20261204-dddd", "# Only a heading\n", at.Add(time.Hour))
	// Only a heading, but Claude has a record of it.
	note(t, dir, "20261204-eeee", "# Recorded\n", at.Add(-2*time.Hour))
	write(t, filepath.Join(dir, "20261204-eeee.claude.json"),
		`{"title":"  Fix the deploy ","summary":"Deploys fail on main.\nSecond line.","hashtags":["deploy","#ci"],"now":"x"}`)
	write(t, filepath.Join(dir, "20261204-eeee.claude.md"), "Fix the deploy\n")
	write(t, filepath.Join(dir, "notes.txt"), "not a note")
	// Only InOut's and the floatterm's ids: a note picked has to be one a
	// tab can take.
	write(t, filepath.Join(dir, "scratch.md"), "# Scratch\n\ntext\n")

	notes, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range notes {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []string{"20261203-bbbb", "20261202-cccc", "20261204-eeee", "20261201-aaaa"}) {
		t.Fatalf("ids %v", ids)
	}
	if notes[0].Title != "Newest" || !notes[0].Changed.Equal(at) {
		t.Errorf("first %+v", notes[0])
	}
	if notes[1].Title != "20261202-cccc" {
		t.Errorf("a note with no heading is titled %q, want its id", notes[1].Title)
	}
	r := notes[2]
	if r.ClaudeTitle != "Fix the deploy" || r.Summary != "Deploys fail on main." || !slices.Equal(r.Tags, []string{"#deploy", "#ci"}) {
		t.Errorf("Claude's part %+v", r)
	}
	if notes[0].ClaudeTitle != "" || notes[0].Tags != nil {
		t.Errorf("a note with no record %+v", notes[0])
	}

	if notes, err := List(filepath.Join(dir, "nothing-here")); err != nil || len(notes) != 0 {
		t.Fatalf("a missing folder: %v, %v", notes, err)
	}
}

// .claude.json files the floatterm wrote, some in older shapes or with a
// field of another type, never hide a note: a field that doesn't fit is
// left out, and one that can't be read at all leaves Claude's part empty.
func TestListForgivesOldRecord(t *testing.T) {
	dir := t.TempDir()
	note(t, dir, "20261201-aaaa", "# Old shape\n", at)
	write(t, filepath.Join(dir, "20261201-aaaa.claude.json"),
		`{"title":"Old","summary":42,"hashtags":"#one #two","prs":[{"url":"https://x"}],"tasks":"none"}`)
	note(t, dir, "20261201-bbbb", "# Broken\n", at.Add(-time.Minute))
	write(t, filepath.Join(dir, "20261201-bbbb.claude.json"), `{"title": "half writ`)
	note(t, dir, "20261201-cccc", "# Mixed tags\n", at.Add(-2*time.Minute))
	write(t, filepath.Join(dir, "20261201-cccc.claude.json"), `{"title":7,"summary":"S","hashtags":["ok",3,null,"fine"]}`)
	note(t, dir, "20261201-dddd", "# Unreadable\n", at.Add(-3*time.Minute))
	write(t, filepath.Join(dir, "20261201-dddd.claude.json"), `{"title":"Hidden"}`)
	os.Chmod(filepath.Join(dir, "20261201-dddd.claude.json"), 0) // can't be read

	notes, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 4 {
		t.Fatalf("notes %+v", notes)
	}
	if n := notes[0]; n.ClaudeTitle != "Old" || n.Summary != "" || len(n.Tags) != 0 {
		t.Errorf("old shape %+v", n)
	}
	if n := notes[1]; n.Title != "Broken" || n.ClaudeTitle != "" {
		t.Errorf("broken %+v", n)
	}
	if n := notes[2]; n.ClaudeTitle != "" || n.Summary != "S" || !slices.Equal(n.Tags, []string{"#ok", "#fine"}) {
		t.Errorf("mixed %+v", n)
	}
	if n := notes[3]; n.Title != "Unreadable" {
		t.Errorf("unreadable %+v", n)
	}
}

func TestDelete(t *testing.T) {
	dir := t.TempDir()
	id := "20261205-abcd"
	path := filepath.Join(dir, id+".md")
	for _, p := range []string{path, ClaudeJSON(path), ClaudeMD(path), Folds(path), filepath.Join(dir, "20261205-efgh.md")} {
		write(t, p, "x\n")
	}
	if ClaudeJSON(path) != filepath.Join(dir, id+".claude.json") || ClaudeMD(path) != filepath.Join(dir, id+".claude.md") ||
		Folds(path) != filepath.Join(dir, id+".claude.folds.json") {
		t.Fatalf("sibling paths %s %s %s", ClaudeJSON(path), ClaudeMD(path), Folds(path))
	}
	if err := Delete(dir, id); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || left[0].Name() != "20261205-efgh.md" {
		t.Fatalf("left %v", left)
	}
	// Some already gone is fine.
	write(t, path, "x\n")
	if err := Delete(dir, id); err != nil {
		t.Fatal(err)
	}
	if err := Delete(dir, "../escape"); err == nil {
		t.Fatal("deleted outside the folder")
	}
}

// The mark Claude last gave a note's tab, from .claude.json files of any age:
// one that's broken, missing, or holds the mark as another type has none.
func TestMarkForgives(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "20261205-abcd.md")
	if got := Mark(note); got != "" {
		t.Fatalf("no record gives %q", got)
	}
	for text, want := range map[string]string{
		`{"title":"T","mark":" review "}`:          "review",
		`{"title":["old shape"],"mark":"blocked"}`: "blocked",
		`{"mark":3}`:                             "",
		`{"mark":{"word":"done"}}`:               "",
		`[1,2]`:                                  "",
		`{"title":"half`:                         "",
		"":                                       "",
		`{"tasks":"not a list","mark":"parked"}`: "parked",
	} {
		write(t, ClaudeJSON(note), text)
		if got := Mark(note); got != want {
			t.Errorf("%q gives %q, want %q", text, got, want)
		}
	}
}

func TestAddLineKeepsWhatWasTyped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "20261205-abcd.md")
	const typed = "10\u00a0000 kr  \u05d0\u200f(1)"
	if err := AddLine(path, typed, at); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "- 09:07 "+typed+"\n" {
		t.Errorf("got %+q", got)
	}
}
