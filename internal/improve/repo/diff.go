package repo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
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
	// CloserLook marks a change that can make something run on this machine.
	CloserLook bool `json:"closerLook,omitempty"`
	// Blocked is why the file's changes can't be applied, when they can't.
	Blocked string `json:"blocked,omitempty"`
	// Executable marks an added file that can be run once it's accepted. On a
	// file that is there already, that is a change of its own.
	Executable bool   `json:"executable,omitempty"`
	Hunks      []Hunk `json:"hunks"`

	was, now entry // before and after; the zero entry is no file

	accepted []improve.Part // accepted in changes that aren't in Hunks any more
}

// Hunk is one change that can be accepted or rejected.
type Hunk struct {
	Hunk   int    `json:"hunk"` // from 1 within its file
	ID     string `json:"id"`   // from the change's content, so it stays when numbers move
	Header string `json:"header"`
	Text   string `json:"text"` // the header and lines, as git prints them
	// Whole marks a change with no lines to show: a binary or empty file, or
	// a file's permissions. Its Header says what it is and it has no Text.
	Whole   bool   `json:"whole,omitempty"`
	Verdict string `json:"verdict,omitempty"`
	// RejectedBefore marks a change with no verdict on lines where the user
	// rejected one before.
	RejectedBefore bool `json:"rejectedBefore,omitempty"`

	kind kind
	raw  []byte // the hunk's part of the patch, when it is lines
}

// kind is what a change is to.
type kind int

const (
	someLines   kind = iota // some of the file's lines
	allContent              // the whole file: its content, or whether it is there
	permissions             // whether it can be run
)

// diffArgs fix everything that changes how git splits and numbers changes.
var diffArgs = []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--full-index",
	"--diff-algorithm=histogram", "--indent-heuristic", "--unified=3", "--inter-hunk-context=0",
	"--src-prefix=a/", "--dst-prefix=b/", "--no-relative", "--ignore-submodules=none"}

// Patch is a run's changes as git prints them, less what is hidden.
func (r *Repo) Patch(ctx context.Context, id string) ([]byte, error) {
	base, head, err := r.ends(ctx, id)
	if err != nil {
		return nil, err
	}
	was, now, err := r.views(ctx, base, head)
	if err != nil {
		return nil, err
	}
	return r.git(ctx, append(slices.Clone(diffArgs), was.tree, now.tree, "--")...)
}

// views are the two commits as they may be shown.
func (r *Repo) views(ctx context.Context, base, head string) (was, now view, err error) {
	if was, err = r.view(ctx, base); err != nil {
		return view{}, view{}, err
	}
	key, err := r.hideKey()
	if err != nil {
		return view{}, view{}, err
	}
	// A run from before InOut hid values says nothing of a key.
	message, err := r.git(ctx, "log", "-1", "--format=%B", base, "--")
	if err != nil {
		return view{}, view{}, err
	}
	was.before = !strings.Contains(string(message), "hide-key: ")
	was.oldKey = !was.before && !strings.Contains(string(message), keyID(key))
	now, err = r.view(ctx, head)
	return was, now, err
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
	was, now, err := r.views(ctx, base, head)
	if err != nil {
		return Diff{}, err
	}
	d := Diff{ID: id, Base: base, Head: head, Files: []DiffFile{}}
	// The names and statuses come from here, where any name is safe, and the
	// changes from the patch, which has the same files in the same order.
	raw, err := r.git(ctx, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", "--no-relative", "--ignore-submodules=none", was.tree, now.tree, "--")
	if err != nil {
		return Diff{}, err
	}
	fields := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		f, err := r.diffFile(ctx, l, strings.Fields(strings.TrimPrefix(fields[i], ":")), fields[i+1])
		if err != nil {
			return Diff{}, err
		}
		if f.Blocked == "" {
			f.Blocked = was.hiddenChange(now, f.Path)
		}
		if f.CloserLook, err = r.closerLook(ctx, f); err != nil {
			return Diff{}, err
		}
		d.Files = append(d.Files, f)
	}
	patch, err := r.git(ctx, append(slices.Clone(diffArgs), was.tree, now.tree, "--")...)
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

// Refused is every file in a run's commits that can't be applied, and why,
// also one that a later commit takes out again: it is still in the branch.
func (r *Repo) Refused(ctx context.Context, id string) ([]Skipped, error) {
	base, head, err := r.ends(ctx, id)
	if err != nil {
		return nil, err
	}
	l, err := readList()
	if err != nil {
		return nil, err
	}
	commits, err := r.git(ctx, "rev-list", head, "^"+base)
	if err != nil {
		return nil, err
	}
	was, now, err := r.views(ctx, base, head)
	if err != nil {
		return nil, err
	}
	// The whole run comes last: it also has what the run deletes.
	why := map[string]string{}
	look := func(whole bool, args ...string) error {
		at := now
		if !whole {
			var err error
			if at, err = r.view(ctx, args[0]); err != nil {
				return err
			}
		}
		out, err := r.git(ctx, append([]string{"diff-tree", "-r", "-m", "-z", "--raw", "--no-renames", "--no-abbrev", "--no-commit-id"}, args...)...)
		if err != nil {
			return err
		}
		fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		for i := 0; i+1 < len(fields); i += 2 {
			f, err := r.diffFile(ctx, l, strings.Fields(strings.TrimPrefix(fields[i], ":")), fields[i+1])
			if err != nil {
				return err
			}
			if f.Blocked == "" && whole {
				f.Blocked = was.hiddenChange(now, f.Path)
			} else if f.Blocked == "" {
				f.Blocked = at.hiddenSet(was, f.Path)
			}
			if f.Blocked != "" && (whole || f.Status != "deleted") {
				why[f.Path] = f.Blocked
			}
		}
		return nil
	}
	for _, c := range strings.Fields(string(commits)) {
		if err := look(false, c); err != nil {
			return nil, err
		}
	}
	if err := look(true, base, head); err != nil {
		return nil, err
	}
	var out []Skipped
	for _, p := range slices.Sorted(maps.Keys(why)) {
		out = append(out, Skipped{p, why[p]})
	}
	return out, nil
}

// diffFile reads one line of git diff --raw: the modes and blobs before and
// after, and a status letter.
func (r *Repo) diffFile(ctx context.Context, l list, f []string, name string) (DiffFile, error) {
	if len(f) != 5 {
		return DiffFile{}, fmt.Errorf("git's list of changes has a line InOut can't read for %s", name)
	}
	file := DiffFile{Path: name, Status: "modified", Blocked: l.refuses(name),
		was: entry{f[0], f[2]}, now: entry{f[1], f[3]}}
	was, now := f[0], f[1]
	switch f[4] {
	case "A":
		file.Status, file.was, was = "added", entry{}, now
		file.Executable = now == "100755"
	case "D":
		file.Status, file.now, now = "deleted", entry{}, was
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
// with a space, +, - or a backslash, so the cut can't fall inside a file's
// content. A file whose type changes (into a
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
			f.Hunks = append(f.Hunks, Hunk{Header: strings.TrimRight(string(line), "\r\n")})
		}
		if n := len(f.Hunks); n > 0 {
			f.Hunks[n-1].raw = append(f.Hunks[n-1].raw, line...)
		}
	}
	for i := range f.Hunks {
		f.Hunks[i].Text = string(f.Hunks[i].raw)
	}
	whole := func(k kind, header string) { f.Hunks = append(f.Hunks, Hunk{Header: header, Whole: true, kind: k}) }
	if len(f.Hunks) == 0 && f.was.blob != f.now.blob {
		switch {
		case f.Status == "modified":
			whole(allContent, "Binary file changed")
		case f.was.blob == emptyBlob || f.now.blob == emptyBlob:
			whole(allContent, "Empty file "+f.Status)
		default:
			whole(allContent, "Binary file "+f.Status)
		}
	}
	// A file made or removed takes its permissions with it.
	if f.Status == "modified" && f.was.mode != f.now.mode {
		whole(permissions, "Permissions changed to "+f.now.mode)
	}
	for i := range f.Hunks {
		h := &f.Hunks[i]
		h.Hunk = i + 1
		// Where the change starts in the file as it was, and what it does.
		// Neither moves when another change comes or goes, unlike the
		// header's line numbers for the file as it will be.
		what := fmt.Sprint(f.was, f.now)
		if h.kind == someLines {
			from, _ := h.was()
			_, body, _ := bytes.Cut(h.raw, []byte("\n"))
			what = strconv.Itoa(from) + "\n" + string(body)
		} else if h.kind == permissions {
			what = f.now.mode
		}
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%s", f.Path, h.kind, what))
		h.ID = hex.EncodeToString(sum[:6])
	}
}

var emptyBlob = blobID(nil)

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// ranges reads a hunk's header: the first line and how many, before and
// after.
func ranges(header string) (from, count, to, after int) {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return 0, 0, 0, 0
	}
	n := func(s string) int {
		if s == "" {
			return 1
		}
		i, _ := strconv.Atoi(s)
		return i
	}
	return n(m[1]), n(m[2]), n(m[3]), n(m[4])
}

// was is the lines the change covers in the file as the run found it, those
// around the change included.
func (h Hunk) was() (from, count int) {
	from, count, _, _ = ranges(h.Header)
	return from, count
}

// judge puts each verdict on its change.
func (d *Diff) judge(verdicts []improve.Verdict) {
	for _, v := range verdicts {
		if h := d.verdictOn(v); h != nil {
			h.Verdict = v.Verdict
		}
	}
	d.judgeParts(verdicts)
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
