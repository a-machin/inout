package improvements

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// highlightsMost is how many of the summary's highlights are shown.
const highlightsMost = 5

// Run is a run's run.json, as far as the tab reads it.
type Run struct {
	ID       string  `json:"id"`
	State    string  `json:"state"`
	Started  string  `json:"started"`
	Finished string  `json:"finished,omitempty"`
	Session  Session `json:"session"`
	Error    string  `json:"error,omitempty"`
}

// Session is where the session that made the run is.
type Session struct {
	Tab string `json:"tab"`
}

// done says the run has something to review.
func (r Run) done() bool { return r.State == "ready" || r.State == "applied" }

// Focus is focus.json: the change being looked at, which the session reads
// when it's asked about "this one".
type Focus struct {
	Path   string `json:"path"`
	Hunk   int    `json:"hunk"`
	Header string `json:"header"`
}

// Review is what the tab shows: the newest finished run, nil when there is
// none, with its diff and summary, and any newer run that's still going or
// failed.
type Review struct {
	Run          *Run
	Newer        *Run
	NewerChanges int // how many changes Newer has so far, -1 when that can't be told
	Diff         Diff
	Highlights   []string
	Why          map[Ref]string // the summary's reason for each change
	Broken       []string       // the runs left out as their run.json can't be read
}

// keep is the run the tab shows now, "" for none. stay keeps showing it while
// it can be reviewed, whatever is newer.
type keep struct {
	id   string
	stay bool
}

// readReview reads the runs in dir, for a tab showing now.
func readReview(dir string, im Improve, now keep) (Review, error) {
	var r Review
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return r, err
	}
	var newest, finished, kept *Run
	var newestAt, finishedAt time.Time
	for _, e := range entries {
		run, err := readRun(filepath.Join(dir, e.Name(), "run.json"))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errNotFolder) {
			continue // a run being made, or something else
		}
		if err != nil && now.stay && e.Name() == now.id {
			return r, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if err != nil {
			r.Broken = append(r.Broken, e.Name())
			continue
		}
		run.ID = e.Name()
		if now.stay && run.ID == now.id && run.done() {
			kept = &run
		}
		at, _ := time.Parse(time.RFC3339, run.Started) // zero, so the oldest, when it can't be read
		if newest == nil || at.After(newestAt) {
			newest, newestAt = &run, at
		}
		if run.done() && (finished == nil || at.After(finishedAt)) {
			finished, finishedAt = &run, at
		}
	}
	if kept != nil && kept.ID != finished.ID {
		r.Newer, r.NewerChanges = finished, -1
		finished = kept
	}
	r.Run = finished
	if newest != nil && !newest.done() && newest.State != "discarded" {
		r.Newer, r.NewerChanges = newest, -1
		if newest.State != "failed" {
			if d, err := im.Diff(newest.ID); err == nil {
				r.NewerChanges = len(changes(d))
			}
		}
	}
	if finished == nil {
		return r, nil
	}
	if r.Diff, err = im.Diff(finished.ID); err != nil {
		return r, err
	}
	b, err := os.ReadFile(filepath.Join(dir, finished.ID, "summary.md"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return r, err
	}
	r.Highlights, r.Why = parseSummary(string(b))
	return r, nil
}

// errNotFolder is an entry of the runs folder that isn't a run's folder.
var errNotFolder = errors.New("not a folder")

func readRun(path string) (Run, error) {
	var r Run
	if st, err := os.Stat(filepath.Dir(path)); err == nil && !st.IsDir() {
		return r, errNotFolder
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

// whyLine is a line of the summary's Changes: `path` hunk 2: the reason.
var whyLine = regexp.MustCompile("^`([^`]+)`,? hunk (\\d+): *(.+)$")

// parseSummary takes the highlights and the reason for each change out of a
// summary.md.
func parseSummary(s string) (highlights []string, why map[Ref]string) {
	sections := map[string][]string{}
	section := ""
	open := false // the last line was a bullet or carried one on
	for _, line := range strings.Split(s, "\n") {
		text := strings.TrimSpace(clean(line))
		bullet, isBullet := strings.CutPrefix(text, "- ")
		if !isBullet {
			bullet, isBullet = strings.CutPrefix(text, "* ")
		}
		items := sections[section]
		switch {
		case strings.HasPrefix(text, "#"):
			section = strings.ToLower(strings.TrimSpace(strings.TrimLeft(text, "#")))
			open = false
		case text == "":
			open = false
		case isBullet:
			sections[section] = append(items, strings.TrimSpace(bullet))
			open = true
		case open:
			items[len(items)-1] += " " + text
		}
	}
	highlights = sections["highlights"]
	if len(highlights) > highlightsMost {
		highlights = highlights[:highlightsMost]
	}
	why = map[Ref]string{}
	for _, item := range sections["changes"] {
		if m := whyLine.FindStringSubmatch(item); m != nil {
			n, _ := strconv.Atoi(m[2])
			why[Ref{m[1], n}] = m[3]
		}
	}
	return highlights, why
}

// change is one change of a diff with the file it's in.
type change struct {
	file *File
	hunk *Hunk
	// key tells it from every other change, and stays the same when the
	// session commits again and its number moves.
	key string
}

func (c change) ref() Ref { return Ref{c.file.Path, c.hunk.Hunk} }

// changes is every change of d in order. Changes with the same content in the
// same file have the same id, so the key also counts them.
func changes(d Diff) []change {
	var out []change
	seen := map[string]int{}
	for i := range d.Files {
		f := &d.Files[i]
		for j := range f.Hunks {
			h := &f.Hunks[j]
			id := f.Path + "\x00" + h.ID
			out = append(out, change{f, h, id + "\x00" + strconv.Itoa(seen[id])})
			seen[id]++
		}
	}
	return out
}

// writeFocus writes run id's focus.json, in one step so the session never
// reads half of it.
func writeFocus(dir, id string, f Focus) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	at := filepath.Join(dir, id)
	tmp, err := os.CreateTemp(at, ".focus-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(b, '\n'))
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(at, "focus.json"))
}

// visible is s with everything in it that a terminal wouldn't draw spelt out,
// but for tabs, which are spaces: text that's about to go into a file mustn't
// have words in it that don't show.
func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r < 0x20:
			b.WriteRune('␀' + r)
		case r == 0x7f:
			b.WriteRune('␡')
		case unicode.IsControl(r), unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// clean is s with escape sequences and control characters taken out and tabs
// as spaces, for a line that's only read.
func clean(s string) string {
	s = strings.ReplaceAll(ansi.Strip(s), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
