package repo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/improve"
)

// Diff is what a run proposes: its changes from the commit it started from
// to the last commit on its branch.
type Diff struct {
	ID    string     `json:"id"`
	Base  string     `json:"base"`
	Head  string     `json:"head"`
	Files []DiffFile `json:"files"`
}

// DiffFile is one file a run changes. A renamed file is a deleted one and an
// added one.
type DiffFile struct {
	Path   string `json:"path"`
	Status string `json:"status"` // added, modified or deleted
	// CloserLook marks a file whose settings change what Claude may do.
	CloserLook bool `json:"closerLook,omitempty"`
	// Blocked is why the file's changes can't be applied, when they can't.
	Blocked string `json:"blocked,omitempty"`
	Hunks   []Hunk `json:"hunks"`

	mode string // the file's mode after the change
	head []byte // the patch's lines before the first hunk
}

// Hunk is one change that can be accepted or rejected.
type Hunk struct {
	Hunk   int    `json:"hunk"` // from 1 within its file
	ID     string `json:"id"`   // from the change's content, so it stays when numbers move
	Header string `json:"header"`
	Text   string `json:"text"` // the header and lines, as git prints them
	// Whole marks a change git can't split (binary, empty or permissions
	// only). Its Header says what it is and it has no Text.
	Whole   bool   `json:"whole,omitempty"`
	Verdict string `json:"verdict,omitempty"`

	raw []byte // the hunk's part of the patch
}

// claudeSettings is Claude Code's own settings: permissions and hooks.
const claudeSettings = ".claude/settings.json"

// diffArgs fix everything that changes how git splits and numbers changes.
var diffArgs = []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--full-index",
	"--diff-algorithm=histogram", "--indent-heuristic", "--unified=3", "--inter-hunk-context=0",
	"--src-prefix=a/", "--dst-prefix=b/", "--no-relative", "--ignore-submodules=none"}

// Patch is a run's changes as git prints them.
func (r *Repo) Patch(ctx context.Context, id string) ([]byte, error) {
	base, head, err := r.ends(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.git(ctx, append(diffArgs, base, head, "--")...)
}

// Diff is a run's changes, numbered, with the verdicts given so far.
func (r *Repo) Diff(ctx context.Context, id string) (Diff, error) {
	base, head, err := r.ends(ctx, id)
	if err != nil {
		return Diff{}, err
	}
	l, err := readList()
	if err != nil {
		return Diff{}, err
	}
	d := Diff{ID: id, Base: base, Head: head, Files: []DiffFile{}}
	// The names and statuses come from here, where any name is safe, and the
	// changes from the patch, which has the same files in the same order.
	raw, err := r.git(ctx, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", "--no-relative", "--ignore-submodules=none", base, head, "--")
	if err != nil {
		return Diff{}, err
	}
	fields := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		f, err := r.diffFile(ctx, l, strings.Fields(strings.TrimPrefix(fields[i], ":")), fields[i+1])
		if err != nil {
			return Diff{}, err
		}
		d.Files = append(d.Files, f)
	}
	patch, err := r.git(ctx, append(diffArgs, "--binary", base, head, "--")...)
	if err != nil {
		return Diff{}, err
	}
	parts := splitPatch(patch)
	if len(parts) != len(d.Files) {
		return Diff{}, fmt.Errorf("git's diff of %s has %d files where %d changed", id, len(parts), len(d.Files))
	}
	for i := range d.Files {
		d.Files[i].split(parts[i])
	}
	run, err := improve.ReadRun(id)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Diff{}, err
	}
	d.judge(run.Verdicts)
	return d, nil
}

// diffFile reads one line of git diff --raw: the modes and blobs before and
// after, and a status letter.
func (r *Repo) diffFile(ctx context.Context, l list, f []string, name string) (DiffFile, error) {
	if len(f) != 5 {
		return DiffFile{}, fmt.Errorf("git's list of changes has a line InOut can't read for %s", name)
	}
	file := DiffFile{Path: name, Status: "modified", CloserLook: name == claudeSettings, Blocked: l.refuses(name), mode: f[1]}
	was, now := f[0], f[1]
	switch f[4] {
	case "A":
		file.Status, was = "added", now
	case "D":
		file.Status, now = "deleted", was
	}
	regular := func(mode string) bool { return mode == "100644" || mode == "100755" }
	if file.Blocked == "" && (!regular(was) || !regular(now)) {
		file.Blocked = notRegular
	}
	if file.Blocked == "" && file.Status != "deleted" {
		size, err := r.git(ctx, "cat-file", "-s", f[3])
		if err != nil {
			return DiffFile{}, err
		}
		if n, err := strconv.Atoi(strings.TrimSpace(string(size))); err != nil || n > maxSize {
			file.Blocked = tooBig
		}
	}
	return file, nil
}

// splitPatch cuts a patch into its files. A line inside a hunk always starts
// with a space, + or -, and a binary one never with "diff --git", so the
// cut can't fall inside a file's content. A file whose type changes (into a
// symlink, say) is printed as a deletion and an addition, which are one here.
func splitPatch(patch []byte) [][]byte {
	const start = "diff --git "
	var parts [][]byte
	last := ""
	for _, line := range bytes.SplitAfter(patch, []byte("\n")) {
		switch {
		case len(line) == 0:
			continue
		case bytes.HasPrefix(line, []byte(start)) && string(line) != last:
			last = string(line)
			parts = append(parts, nil)
		}
		if len(parts) > 0 {
			parts[len(parts)-1] = append(parts[len(parts)-1], line...)
		}
	}
	return parts
}

// split cuts a file's part of the patch into its changes.
func (f *DiffFile) split(patch []byte) {
	f.Hunks = []Hunk{}
	for _, line := range bytes.SplitAfter(patch, []byte("\n")) {
		if bytes.HasPrefix(line, []byte("@@ ")) {
			header := strings.TrimRight(string(line), "\r\n")
			f.Hunks = append(f.Hunks, Hunk{Hunk: len(f.Hunks) + 1, Header: header})
		}
		if n := len(f.Hunks); n > 0 {
			f.Hunks[n-1].raw = append(f.Hunks[n-1].raw, line...)
		} else {
			f.head = append(f.head, line...)
		}
	}
	if len(f.Hunks) == 0 {
		f.Hunks = []Hunk{{Hunk: 1, Header: f.whole(), Whole: true, raw: f.head}}
	}
	seen := map[string]int{}
	for i := range f.Hunks {
		h := &f.Hunks[i]
		body := h.raw
		if !h.Whole {
			h.Text = string(h.raw)
			_, body, _ = bytes.Cut(h.raw, []byte("\n")) // the header's line numbers move
		}
		key := f.Path + "\x00" + string(body)
		seen[key]++
		sum := sha256.Sum256([]byte(key + "\x00" + strconv.Itoa(seen[key])))
		h.ID = hex.EncodeToString(sum[:6])
	}
}

// whole says what a change git can't split is.
func (f *DiffFile) whole() string {
	switch {
	case bytes.Contains(f.head, []byte("\nGIT binary patch\n")):
		if f.Status == "modified" {
			return "Binary file changed"
		}
		return "Binary file " + f.Status
	case f.Status == "modified":
		return "Permissions changed to " + f.mode
	}
	return "Empty file " + f.Status
}

// judge puts each verdict on its change.
func (d *Diff) judge(verdicts []improve.Verdict) {
	for _, v := range verdicts {
		if h := d.verdictOn(v); h != nil {
			h.Verdict = v.Verdict
		}
	}
}

// verdictOn is the change v is about: by its id when it has one, else by its
// number. It is nil when the branch no longer proposes that change.
func (d *Diff) verdictOn(v improve.Verdict) *Hunk {
	for i := range d.Files {
		if d.Files[i].Path != v.Path {
			continue
		}
		for j := range d.Files[i].Hunks {
			if h := &d.Files[i].Hunks[j]; v.ID == h.ID || v.ID == "" && v.Hunk == h.Hunk {
				return h
			}
		}
	}
	return nil
}
