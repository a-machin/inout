package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/improve"
)

// Pick names a change by its file and its number there.
type Pick struct {
	Path string `json:"path"`
	Hunk int    `json:"hunk"`
}

func (p Pick) String() string { return fmt.Sprintf("%s:%d", p.Path, p.Hunk) }

// Choice is what the user decided about a run's changes.
type Choice struct {
	All    bool     // accept every change with no verdict yet
	Files  []string // accept every change with no verdict yet in these
	Accept []Pick
	Reject []Pick
	// Head is the last commit of the branch when the user saw the changes.
	// With it set, a branch that has moved since is ErrMoved.
	Head string
}

// Applied is what an Apply did.
type Applied struct {
	Commit   string        `json:"commit,omitempty"` // "" when no file was changed
	Accepted []Pick        `json:"accepted"`
	Rejected []Pick        `json:"rejected"`
	Skipped  []SkippedPick `json:"skipped"`
	State    string        `json:"state"` // the run's state now
}

// SkippedPick is a change that was to be accepted and couldn't be.
type SkippedPick struct {
	Pick
	Reason string `json:"reason"`
}

var (
	// ErrMoved is an Apply whose Head isn't the branch's any more.
	ErrMoved = errors.New("the run has changed since you read it, so its changes may have new numbers")
	// ErrChoice is an Apply asked for something that makes no sense.
	ErrChoice = errors.New("can't do that")
)

const (
	noLongerFits = "it no longer fits, as the file has changed since the run started"
	justChanged  = "the file changed on disk just now"
	behindLink   = "it is in a folder that is a symlink"
	alreadyIn    = "it was accepted before"
)

// Apply writes the changes c accepts to the real files and commits them as
// one commit, after committing any hand edits. A change that no longer fits
// is skipped, and says so in what comes back. It records the verdicts in the
// run's run.json. An error before anything was written leaves everything as
// it was.
func (r *Repo) Apply(ctx context.Context, id string, c Choice) (Applied, error) {
	unlock, err := r.lock(ctx)
	if err != nil {
		return Applied{}, err
	}
	defer unlock()
	d, err := r.Diff(ctx, id)
	if err != nil {
		return Applied{}, err
	}
	if c.Head != "" && c.Head != d.Head {
		return Applied{}, ErrMoved
	}
	run, err := improve.ReadRun(id)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Applied{}, err
	}
	if err := applicable(run); err != nil {
		return Applied{}, err
	}
	a := Applied{Accepted: []Pick{}, Rejected: []Pick{}, Skipped: []SkippedPick{}}
	accept, err := d.choose(c, &a)
	if err != nil {
		return Applied{}, err
	}
	if len(accept) > 0 {
		if err := r.write(ctx, &d, accept, &a); err != nil {
			return Applied{}, err
		}
	}
	for _, p := range a.Accepted {
		d.at(p).Verdict = improve.Accepted
	}
	for _, p := range a.Rejected {
		d.at(p).Verdict = improve.Rejected
	}
	a.State = improve.Ready
	if d.settled() {
		a.State = improve.Applied
	}
	err = improve.UpdateRun(ctx, id, func(run *improve.Run) error {
		run.Base, run.Head, run.State = d.Base, d.Head, a.State
		run.Verdicts = d.verdicts(run.Verdicts)
		return nil
	})
	if err != nil && a.Commit != "" {
		err = fmt.Errorf("the changes are in, but the verdicts couldn't be saved: %w", err)
	}
	return a, err
}

// applicable is an error when a run's changes aren't there to be decided. A
// run with no run.json is.
func applicable(run improve.Run) error {
	switch run.State {
	case improve.Digesting, improve.Analysing:
		return errors.New("the run isn't finished yet")
	case improve.Discarded, improve.Failed:
		return fmt.Errorf("the run is %s, so there is nothing to apply", run.State)
	}
	return nil
}

// at is the change p names, or nil.
func (d *Diff) at(p Pick) *Hunk {
	return d.verdictOn(improve.Verdict{Path: p.Path, Hunk: p.Hunk})
}

// choose works out which changes c accepts, keyed by file. The rejected ones,
// and those that can't be accepted, go in a.
func (d *Diff) choose(c Choice, a *Applied) (map[string][]int, error) {
	bad := func(format string, args ...any) (map[string][]int, error) {
		return nil, fmt.Errorf("%w: %s", ErrChoice, fmt.Sprintf(format, args...))
	}
	if !c.All && len(c.Files)+len(c.Accept)+len(c.Reject) == 0 {
		return bad("say which changes to accept or reject")
	}
	for _, p := range slices.Concat(c.Accept, c.Reject) {
		if d.at(p) == nil {
			return bad("there is no change %s", p)
		}
	}
	for _, name := range c.Files {
		if !slices.ContainsFunc(d.Files, func(f DiffFile) bool { return f.Path == name }) {
			return bad("the run doesn't change %s", name)
		}
	}
	for _, p := range c.Reject {
		switch {
		case slices.Contains(c.Accept, p):
			return bad("%s is both accepted and rejected", p)
		case d.at(p).Verdict == improve.Accepted:
			return bad("%s was accepted before, so it is in the file already", p)
		}
		if !slices.Contains(a.Rejected, p) {
			a.Rejected = append(a.Rejected, p)
		}
	}
	accept := map[string][]int{}
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			p := Pick{f.Path, h.Hunk}
			named := slices.Contains(c.Accept, p)
			left := h.Verdict == "" && !slices.Contains(c.Reject, p)
			switch {
			case !named && !(left && (c.All || slices.Contains(c.Files, f.Path))):
			case f.Blocked != "":
				a.Skipped = append(a.Skipped, SkippedPick{p, f.Blocked})
			case h.Verdict == improve.Accepted:
				a.Skipped = append(a.Skipped, SkippedPick{p, alreadyIn})
			default:
				accept[f.Path] = append(accept[f.Path], h.Hunk)
			}
		}
	}
	return accept, nil
}

// settled is whether every change that can be applied has a verdict.
func (d *Diff) settled() bool {
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			if f.Blocked == "" && h.Verdict == "" {
				return false
			}
		}
	}
	return d.total() > 0
}

// total is how many changes can be applied.
func (d *Diff) total() int {
	n := 0
	for _, f := range d.Files {
		if f.Blocked == "" {
			n += len(f.Hunks)
		}
	}
	return n
}

// verdicts is every verdict on d's changes, by their numbers now, after the
// old ones on changes the branch no longer proposes.
func (d *Diff) verdicts(old []improve.Verdict) []improve.Verdict {
	var out []improve.Verdict
	for _, v := range old {
		if d.verdictOn(v) == nil {
			out = append(out, v)
		}
	}
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			if h.Verdict != "" {
				out = append(out, improve.Verdict{Path: f.Path, Hunk: h.Hunk, Verdict: h.Verdict, ID: h.ID})
			}
		}
	}
	return out
}

// write puts the accepted changes in the real files and commits them. It
// works them out against the last commit first, away from the files, so a
// change that doesn't fit never leaves a file half changed.
func (r *Repo) write(ctx context.Context, d *Diff, accept map[string][]int, a *Applied) error {
	if _, err := r.commit(ctx); err != nil {
		return err
	}
	parent, err := r.tip(ctx, mainRef)
	if err != nil {
		return err
	}
	index, done, err := r.scratchIndex(ctx, parent)
	if err != nil {
		return err
	}
	defer done()
	fits := map[string][]int{}
	for _, f := range d.Files {
		hunks := accept[f.Path]
		// From the bottom up, so one that goes in doesn't move the next.
		for _, n := range slices.Backward(hunks) {
			err := r.try(ctx, index, f, n)
			var exit *exec.ExitError
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case errors.As(err, &exit):
				a.Skipped = append(a.Skipped, SkippedPick{Pick{f.Path, n}, noLongerFits})
			case err != nil:
				return err
			default:
				fits[f.Path] = append(fits[f.Path], n)
			}
		}
	}
	out, err := r.run(ctx, command{env: []string{index}}, "write-tree")
	if err != nil {
		return err
	}
	was, err := r.tree(ctx, parent)
	if err != nil {
		return err
	}
	now, err := r.tree(ctx, strings.TrimSpace(string(out)))
	if err != nil {
		return err
	}
	// Everything that can fail in git has been done before the first write.
	want := map[string]*file{}
	for p := range fits {
		if e, ok := now[p]; ok {
			data, err := r.git(ctx, "cat-file", "blob", e.blob)
			if err != nil {
				return err
			}
			want[p] = &file{e.mode, data}
		} else {
			want[p] = nil
		}
	}
	written := map[string]*file{}
	for _, f := range d.Files {
		hunks, ok := fits[f.Path]
		if !ok {
			continue
		}
		why := r.put(f.Path, was[f.Path], want[f.Path])
		slices.Sort(hunks)
		for _, n := range hunks {
			if why != "" {
				a.Skipped = append(a.Skipped, SkippedPick{Pick{f.Path, n}, why})
			} else {
				a.Accepted = append(a.Accepted, Pick{f.Path, n})
			}
		}
		if why == "" {
			written[f.Path] = want[f.Path]
		}
	}
	if len(written) == 0 {
		return nil
	}
	message := fmt.Sprintf("Weekly improvements %s: accepted %d of %d", d.ID, len(a.Accepted), d.total())
	a.Commit, err = r.commitFiles(ctx, parent, written, message)
	if err != nil {
		// The next Commit picks the files up as a hand edit.
		return fmt.Errorf("the changes are in the files, but committing them failed: %w", err)
	}
	return nil
}

// try applies the file's change number n to the scratch index.
func (r *Repo) try(ctx context.Context, index string, f DiffFile, n int) error {
	apply := func(more ...string) error {
		args := append([]string{"apply", "--cached", "--whitespace=nowarn", "--no-ignore-whitespace"}, more...)
		_, err := r.run(ctx, command{in: f.patch(n), env: []string{index}}, append(args, "-")...)
		return err
	}
	err := apply()
	// git wants a change in a file's first or last lines to still be at the
	// very top or end, so a line added above it by hand would rule it out.
	// --unidiff-zero lifts that and nothing else: the lines around the change
	// must still match. One line is too little to know the place by.
	if _, count, _, _ := f.Hunks[n-1].lines(); err != nil && count > 1 && ctx.Err() == nil {
		err = apply("--unidiff-zero")
	}
	return err
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// lines reads a hunk's header: its first line and count before and after.
func (h Hunk) lines() (from, count, to, after int) {
	m := hunkHeader.FindStringSubmatch(h.Header)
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

// patch is a patch of the file's change number n alone. git looks for a
// hunk's lines nearest to where its header says they go in the new file, so
// that is set to where they are with only the changes accepted before.
func (f DiffFile) patch(n int) []byte {
	h := f.Hunks[n-1]
	if h.Whole {
		return h.raw
	}
	raw := h.raw
	from, count, _, after := h.lines()
	if count > 0 && after > 0 {
		to := from
		for _, above := range f.Hunks[:n-1] {
			if above.Verdict == improve.Accepted {
				_, was, _, is := above.lines()
				to += is - was
			}
		}
		_, body, _ := bytes.Cut(h.raw, []byte("\n"))
		raw = append(fmt.Appendf(nil, "@@ -%d,%d +%d,%d @@\n", from, count, max(to, 1), after), body...)
	}
	return slices.Concat(f.head, raw)
}

// put writes want to the file at rel (or removes it, when want is nil), as
// long as it still holds what was committed as was. It returns why it
// didn't, or "".
func (r *Repo) put(rel string, was entry, want *file) string {
	names := strings.Split(rel, "/")
	at := r.home
	for _, n := range names[:len(names)-1] {
		at = filepath.Join(at, n)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return err.Error()
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return behindLink
		}
	}
	full := filepath.Join(r.home, filepath.FromSlash(rel))
	perm := fs.FileMode(0o644)
	info, err := os.Lstat(full)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if was != (entry{}) {
			return justChanged
		}
	case err != nil:
		return err.Error()
	default:
		got, ok, err := readFile(full)
		if err != nil || !ok || was != (entry{got.mode, blobID(got.data)}) {
			return justChanged
		}
		perm = info.Mode().Perm()
	}
	if want == nil {
		if err := os.Remove(full); err != nil {
			return err.Error()
		}
		return ""
	}
	if want.mode == "100755" {
		perm |= perm & 0o444 >> 2 // whoever may read it may run it
	} else {
		perm &^= 0o111
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err.Error()
	}
	if err := claudewire.WriteFileAtomically(full, want.data, perm); err != nil {
		return err.Error()
	}
	return ""
}
