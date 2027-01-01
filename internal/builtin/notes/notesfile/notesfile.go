// Package notesfile is a tab's notes on disk, in the folder paths.Notes gives
// for its repo: <id>.md, with Claude's record of the
// session beside it as <id>.claude.json and <id>.claude.md, and which of the
// record's folds are open as <id>.claude.folds.json.
//
// A note may be open in nvim while something is added to it, so adding only
// ever appends, in one O_APPEND write: nvim's autoread picks the new lines
// up, and nothing A typed and saved is written over.
package notesfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/unseen"
)

// tailSize is how much of a note's end is read to see how it ends.
const tailSize = 64 << 10

// noteLine is a line AddLine wrote: "- 15:04 ".
var noteLine = regexp.MustCompile(`^- \d\d:\d\d `)

// noteID is the shape of a note's id, YYYYMMDD-xxxx, as InOut and the
// floatterm make them and as a tab takes them.
var noteID = regexp.MustCompile(`^[0-9]{8}-[a-z0-9]{4}$`)

// heading is a note's title line: "# " and the title.
var heading = regexp.MustCompile(`^#[\t ]+(.*)$`)

// AddLine adds "- 15:04 <text>" to the end of the note at path, after a
// blank line unless the note is empty, already ends in one, or ends in
// another such line, so lines added one after another make one list.
func AddLine(path, text string, now time.Time) error {
	text = unseen.TypedLine(text)
	last, size, err := lastLine(path)
	if err != nil {
		return err
	}
	var b strings.Builder
	if size > 0 && !strings.HasSuffix(last, "\n") {
		b.WriteString("\n")
	}
	line := strings.TrimSuffix(last, "\n")
	if size > 0 && strings.TrimSpace(line) != "" && !noteLine.MatchString(line) {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "- %s %s\n", now.Format("15:04"), text)
	return appendText(path, b.String())
}

// AddBlock adds text to the end of the note at path as a fenced block
// under "### 15:04 · <source>", after a blank line unless the note is
// empty or already ends in one. The fence is longer than any run of
// backticks in text, so text can't close it early.
func AddBlock(path, source, text string, now time.Time) error {
	last, size, err := lastLine(path)
	if err != nil {
		return err
	}
	var b strings.Builder
	if size > 0 {
		if !strings.HasSuffix(last, "\n") {
			b.WriteString("\n")
		}
		if strings.TrimSpace(last) != "" {
			b.WriteString("\n")
		}
	}
	title := now.Format("15:04")
	if source = strings.Join(strings.Fields(source), " "); source != "" {
		title += " · " + source
	}
	fence := strings.Repeat("`", max(3, longestRun(text, '`')+1))
	fmt.Fprintf(&b, "### %s\n%s\n%s\n%s\n", title, fence, strings.TrimRight(text, "\r\n"), fence)
	return appendText(path, b.String())
}

// longestRun is the longest run of c in s.
func longestRun(s string, c byte) int {
	longest, run := 0, 0
	for i := range len(s) {
		if s[i] == c {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return longest
}

// lastLine is the note's last line, with its newline if it has one, and
// the note's size. A note that isn't there is empty.
func lastLine(path string) (string, int64, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	size := info.Size()
	from := max(0, size-tailSize)
	tail := make([]byte, size-from)
	if _, err := f.ReadAt(tail, from); err != nil && err != io.EOF {
		return "", 0, err
	}
	end := bytes.TrimSuffix(tail, []byte("\n"))
	start := bytes.LastIndexByte(end, '\n') + 1
	return string(tail[start:]), size, nil
}

// appendText adds text to the end of path in one write, making the file if
// it isn't there.
func appendText(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// HasContent says whether the note at path has more in it than its
// heading: more than one line that isn't blank, or one that isn't a "# "
// heading.
func HasContent(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	written := 0
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		written++
		if written > 1 || !heading.MatchString(line) {
			return true
		}
	}
	return false
}

// Note is one note in the picker: its id, its title (its first "# "
// heading, else its id), when it last changed, and from Claude's record of
// it, Claude's title, the summary's first line and the hashtags.
type Note struct {
	ID, Title   string
	Changed     time.Time
	ClaudeTitle string
	Summary     string
	Tags        []string
}

// List is every note in dir with something in it, or with a record of
// Claude's, newest first. A note is <id>.md with an id of InOut's shape,
// YYYYMMDD-xxxx, so another markdown file in the folder isn't one. A folder
// that isn't there has none.
func List(dir string) ([]Note, error) { return new(Lister).List(dir) }

// Lister gives what List does, and reads a note again only once one of its
// files has changed. It isn't safe to use from two goroutines at once.
type Lister struct {
	kept  map[string]keptNote // by the note's path
	reads int                 // how many notes it has read, for tests
}

// keptNote is a note as it was read, with its files' stamps then. shown is
// whether it had anything to list.
type keptNote struct {
	files [3]stamp
	note  Note
	shown bool
}

// stamp is a file's size and when it changed, zero for one that isn't there.
type stamp struct {
	size    int64
	changed time.Time
}

func stampOf(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{info.Size(), info.ModTime()}
}

// List is List, for a caller that asks again and again.
func (l *Lister) List(dir string) ([]Note, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		entries, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	if l.kept == nil {
		l.kept = map[string]keptNote{}
	}
	there := map[string]bool{}
	var notes []Note
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".md") || !noteID.MatchString(strings.TrimSuffix(name, ".md")) {
			continue
		}
		path := filepath.Join(dir, name)
		there[path] = true
		// Looked at before the read, so a change during it is seen next time.
		files := [3]stamp{stampOf(path), stampOf(ClaudeJSON(path)), stampOf(ClaudeMD(path))}
		k, ok := l.kept[path]
		if !ok || k.files != files {
			info, err := e.Info()
			if err != nil {
				continue // gone since the folder was read
			}
			k = keptNote{files: files, shown: HasContent(path) || hasRecord(path)}
			l.reads++
			if k.shown {
				k.note = Note{ID: strings.TrimSuffix(name, ".md"), Changed: info.ModTime()}
				k.note.Title = title(path, k.note.ID)
				k.note.ClaudeTitle, k.note.Summary, k.note.Tags = claudePart(ClaudeJSON(path))
			}
			l.kept[path] = k
		}
		if k.shown {
			notes = append(notes, k.note)
		}
	}
	for path := range l.kept {
		if filepath.Dir(path) == dir && !there[path] {
			delete(l.kept, path)
		}
	}
	slices.SortStableFunc(notes, func(a, b Note) int { return b.Changed.Compare(a.Changed) })
	return notes, nil
}

// title is the note's first "# " heading, else id.
func title(path, id string) string {
	b, _ := os.ReadFile(path)
	for line := range strings.SplitSeq(string(b), "\n") {
		if m := heading.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			if t := strings.TrimSpace(m[1]); t != "" {
				return t
			}
		}
	}
	return id
}

// hasRecord says whether Claude has written a record of the note: its
// .claude.json or .claude.md has something in it, whether or not it can
// be read as a record.
func hasRecord(notePath string) bool {
	for _, p := range []string{ClaudeJSON(notePath), ClaudeMD(notePath)} {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return true
		}
	}
	return false
}

// claudePart is Claude's title, the summary's first line and the hashtags
// from a .claude.json. The floatterm wrote some in older shapes, so a field
// of another type is left out rather than losing the rest, and a file that
// can't be read gives nothing. The title is only one Claude wrote, never
// the summary standing in for it.
func claudePart(path string) (title, summary string, tags []string) {
	raw := recordFields(path)
	if raw == nil {
		return "", "", nil
	}
	var d record.Dossier
	json.Unmarshal(raw["title"], &d.Title)
	json.Unmarshal(raw["summary"], &d.Summary)
	var list []json.RawMessage
	json.Unmarshal(raw["hashtags"], &list)
	for _, item := range list {
		var tag string
		if json.Unmarshal(item, &tag) == nil {
			d.Hashtags = append(d.Hashtags, tag)
		}
	}
	wrote := strings.TrimSpace(d.Title) != ""
	d.Normalise()
	if wrote {
		title = d.Title
	}
	first, _, _ := strings.Cut(d.Summary, "\n")
	summary = strings.TrimSpace(first)
	if len(d.Hashtags) > 0 {
		tags = d.Hashtags
	}
	return title, summary, tags
}

// recordFields is a .claude.json's fields, each to be decoded on its own so
// one of another type doesn't lose the rest, or nil when the file can't be
// read as an object.
func recordFields(path string) map[string]json.RawMessage {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	return raw
}

// Mark is the label Claude last gave the tab of the note at notePath, from
// its record ("done", "review", "blocked", "parked" or "none"), or "" when
// the record has none or can't be read.
func Mark(notePath string) string {
	var mark string
	json.Unmarshal(recordFields(ClaudeJSON(notePath))["mark"], &mark)
	return strings.TrimSpace(mark)
}

// Delete deletes the note id in dir and Claude's files beside it. A file
// already gone is fine.
func Delete(dir, id string) error {
	if id == "" || id != filepath.Base(id) || strings.HasPrefix(id, ".") {
		return fmt.Errorf("%q isn't a note", id)
	}
	path := filepath.Join(dir, id+".md")
	var errs []error
	for _, p := range []string{path, ClaudeJSON(path), ClaudeMD(path), Folds(path)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// sibling is the file beside the note at notePath with suffix in place of
// ".md".
func sibling(notePath, suffix string) string {
	return strings.TrimSuffix(notePath, ".md") + suffix
}

// ClaudeJSON is the path of Claude's record of the note at notePath.
func ClaudeJSON(notePath string) string { return sibling(notePath, ".claude.json") }

// ClaudeMD is the path of Claude's record of the note as plain text.
func ClaudeMD(notePath string) string { return sibling(notePath, ".claude.md") }

// Folds is the path of which of the record's folds are open.
func Folds(notePath string) string { return sibling(notePath, ".claude.folds.json") }
