package repo

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/settings"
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
	reworded     = "you accepted an earlier version of this, which is in your file: reject this one, or edit the file yourself"
	justChanged  = "the file changed on disk just now"
	behindLink   = "it is in a folder that is a symlink"
	alreadyIn    = "it was accepted before"
	rejectedHere = "you rejected a change to these lines before, so it has to be accepted by its number"
)

// Plan is what Apply would accept, reject and skip for c now, with the head it
// is for, and changes nothing.
func (r *Repo) Plan(ctx context.Context, id string, c Choice) (a Applied, head string, err error) {
	d, err := r.Diff(ctx, id)
	if err != nil {
		return Applied{}, "", err
	}
	if c.Head != "" && c.Head != d.Head {
		return Applied{}, "", ErrMoved
	}
	run, err := improve.ReadRun(id)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Applied{}, "", err
	}
	if err := applicable(run); err != nil {
		return Applied{}, "", err
	}
	accept, err := d.choose(c, &a)
	if err != nil {
		return Applied{}, "", err
	}
	for _, f := range d.Files {
		for _, n := range accept[f.Path] {
			a.Accepted = append(a.Accepted, Pick{f.Path, n})
		}
	}
	return a, d.Head, nil
}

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
		err = r.write(ctx, &d, accept, &a)
		if err != nil && len(a.Accepted) == 0 {
			return Applied{}, err
		}
	}
	// Files may have changed, so what was decided is saved whatever happens.
	failed, ctx := err, context.WithoutCancel(ctx)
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
		run.Base, run.Head = d.Base, d.Head
		if applicable(*run) == nil {
			run.State = a.State
		}
		a.State = run.State // someone may have discarded the run just now
		run.Verdicts = d.verdicts(run.Verdicts)
		return nil
	})
	if err != nil {
		err = fmt.Errorf("saving the verdicts: %w", err)
	}
	return a, errors.Join(failed, err)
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
			case h.RejectedBefore && !named:
				a.Skipped = append(a.Skipped, SkippedPick{p, rejectedHere})
			default:
				accept[f.Path] = append(accept[f.Path], h.Hunk)
			}
		}
	}
	return accept, nil
}

// settled is whether every change that can be applied has a verdict, as is so
// when there are none.
func (d *Diff) settled() bool {
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			if f.Blocked == "" && h.Verdict == "" {
				return false
			}
		}
	}
	return true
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
// old ones on changes the branch no longer proposes, less what has been
// accepted since.
func (d *Diff) verdicts(old []improve.Verdict) []improve.Verdict {
	var out []improve.Verdict
	for _, v := range old {
		if d.verdictOn(v) != nil {
			continue
		}
		if v, left := d.answeredSince(v); left {
			out = append(out, v)
		}
	}
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			if h.Verdict != "" {
				out = append(out, improve.Verdict{Path: f.Path, Hunk: h.Hunk, Verdict: h.Verdict, ID: h.ID, Parts: h.parts()})
			}
		}
	}
	return out
}

// write puts the accepted changes in the real files and commits them. It
// works each file out in full first, so a change that doesn't fit never
// leaves one half changed. After an error, a.Accepted is what is in the
// files all the same.
func (r *Repo) write(ctx context.Context, d *Diff, accept map[string][]int, a *Applied) error {
	if _, err := r.commit(ctx); err != nil {
		return err
	}
	parent, err := r.tip(ctx, mainRef)
	if err != nil {
		return err
	}
	current, err := r.tree(ctx, parent)
	if err != nil {
		return err
	}
	type change struct {
		path  string
		hunks []int
		want  *file
	}
	var changes []change
	for _, f := range d.Files {
		if len(accept[f.Path]) == 0 {
			continue
		}
		want, fits, err := r.merge(ctx, f, accept[f.Path], current[f.Path])
		if err != nil {
			return err
		}
		for _, n := range accept[f.Path] {
			if !slices.Contains(fits, n) {
				why := noLongerFits
				if _, ok := f.acceptedIn(f.Hunks[n-1]); !ok {
					why = reworded
				}
				a.Skipped = append(a.Skipped, SkippedPick{Pick{f.Path, n}, why})
			}
		}
		if len(fits) > 0 {
			changes = append(changes, change{f.Path, fits, want})
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// From the first write on, stopping would leave the files and the repo
	// saying different things.
	ctx = context.WithoutCancel(ctx)
	l, err := readList()
	if err != nil {
		return err
	}
	key, err := r.hideKey()
	if err != nil {
		return err
	}
	// Files that go are first: on a Mac's disk skills/foo has to go before
	// skills/Foo can be made.
	slices.SortStableFunc(changes, func(a, b change) int {
		return cmp.Compare(btoi(a.want != nil), btoi(b.want != nil))
	})
	written := map[string]*file{}
	for _, c := range changes {
		kept, why := r.put(key, c.path, current[c.path], c.want)
		for _, n := range c.hunks {
			if why != "" {
				a.Skipped = append(a.Skipped, SkippedPick{Pick{c.path, n}, why})
			} else {
				a.Accepted = append(a.Accepted, Pick{c.path, n})
			}
		}
		if why != "" {
			continue
		}
		written[c.path] = kept
		if c.want == nil {
			r.clearFolders(l, c.path)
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

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// merge works out what the file f should hold with the changes numbered in
// accept, starting from what it holds now. fits are the ones that went in. A
// nil file is one that should go.
//
// Where a change goes is worked out from what else has changed in the file
// since the run started, never by searching for lines like it: settings.json
// has the same few lines many times over.
func (r *Repo) merge(ctx context.Context, f DiffFile, accept []int, now entry) (want *file, fits []int, err error) {
	blob := func(e entry) ([]byte, error) {
		if e == (entry{}) {
			return nil, nil
		}
		return r.git(ctx, "cat-file", "blob", e.blob)
	}
	data, err := blob(now)
	if err != nil {
		return nil, nil, err
	}
	want = &file{now.mode, data}
	if f.Status != "modified" {
		// Made or removed as one, and only if nobody has touched it since.
		if now != f.was && !f.addsTo(data) {
			return nil, nil, nil
		}
		if f.now == (entry{}) {
			return nil, accept, nil
		}
		data, err := blob(f.now)
		return &file{f.now.mode, data}, accept, err
	}
	if now == (entry{}) {
		return nil, nil, nil
	}
	var since []span
	if now.blob != f.was.blob && f.Hunks[accept[0]-1].kind == someLines {
		if since, err = r.since(ctx, f.was.blob, now.blob); err != nil {
			return nil, nil, err
		}
	}
	lines := splitLines(data)
	// From the bottom up, so a change that goes in doesn't move the next.
	for _, n := range slices.Backward(accept) {
		h := f.Hunks[n-1]
		switch h.kind {
		case permissions:
			if now.mode != f.was.mode {
				continue
			}
			want.mode = f.now.mode
		case allContent:
			if now.blob != f.was.blob {
				continue
			}
			if want.data, err = blob(f.now); err != nil {
				return nil, nil, err
			}
			lines = splitLines(want.data)
		case someLines:
			from, count := h.was()
			at, ok := place(from, count, since)
			before, after := h.sides()
			if in, fits := f.acceptedIn(h); !fits {
				continue
			} else if len(in) > 0 {
				at, ok = placeOver(from, count, since, in)
				before = withParts(before, from, in)
			}
			if !ok || at+len(before) > len(lines) || !slices.Equal(lines[at:at+len(before)], before) {
				continue
			}
			below := lines[at+len(before):]
			if len(below) > 0 && len(after) > 0 && !strings.HasSuffix(after[len(after)-1], "\n") {
				continue // it was to end the file, and there is more below it now
			}
			lines = slices.Concat(lines[:at], after, below)
		}
		fits = append(fits, n)
	}
	want.data = []byte(strings.Join(lines, ""))
	slices.Sort(fits)
	return want, fits, nil
}

// addsTo is whether f is a new file that was accepted before as data, and the
// run has only added to it since.
func (f DiffFile) addsTo(data []byte) bool {
	if f.Status != "added" || len(f.Hunks) != 1 {
		return false
	}
	in, ok := f.acceptedIn(f.Hunks[0])
	return ok && len(in) == 1 && in[0].Text == string(data)
}

// splitLines cuts data into lines, each with its line ending.
func splitLines(data []byte) []string {
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// sides is the change's lines before and after, those around it included.
func (h Hunk) sides() (before, after []string) {
	_, body, _ := bytes.Cut(h.raw, []byte("\n"))
	last := byte(' ')
	for _, line := range splitLines(body) {
		text := line[1:]
		switch line[0] {
		case ' ':
			before, after = append(before, text), append(after, text)
		case '-':
			before = append(before, text)
		case '+':
			after = append(after, text)
		case '\\': // the line above has no line ending
			if last != '+' {
				before[len(before)-1] = strings.TrimSuffix(before[len(before)-1], "\n")
			}
			if last != '-' {
				after[len(after)-1] = strings.TrimSuffix(after[len(after)-1], "\n")
			}
		}
		last = line[0]
	}
	return before, after
}

// span is a stretch of lines that changed: count of them from line from, now
// after of them. With count 0 they were added below line from.
type span struct{ from, count, after int }

// since is what has changed between two versions of a file.
func (r *Repo) since(ctx context.Context, was, now string) ([]span, error) {
	out, err := r.git(ctx, append(slices.Clone(diffArgs), "--unified=0", "--text", was, now, "--")...)
	if err != nil {
		return nil, err
	}
	var spans []span
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "@@ ") {
			from, count, _, after := ranges(line)
			spans = append(spans, span{from, count, after})
		}
	}
	return spans, nil
}

// place is where the count lines from line from are now, counting from 0,
// given what has changed since. ok is false when any of them has.
func place(from, count int, since []span) (at int, ok bool) {
	if count == 0 { // into an empty file
		return 0, len(since) == 0
	}
	at = from - 1
	for _, s := range since {
		first, last := s.from, s.from+s.count-1
		if s.count == 0 {
			first, last = s.from+1, s.from
		}
		switch {
		case last < from:
			at += s.after - s.count
		case first >= from+count:
		default:
			return 0, false
		}
	}
	return at, true
}

// clearFolders removes the folders left empty when the file at rel went, up
// to the one the list names.
func (r *Repo) clearFolders(l list, rel string) {
	names := strings.Split(rel, "/")
	top := len(names)
	for _, in := range l.include {
		if in.matches(names) && in.below {
			top = min(top, len(in.names))
		}
	}
	for n := len(names) - 1; n > top; n-- {
		if os.Remove(filepath.Join(r.home, filepath.Join(names[:n]...))) != nil {
			return
		}
	}
}

// put writes want to the file at rel (or removes it, when want is nil), as
// long as it still holds what was committed as was. Hidden values are blanks
// in want and was, and are written as they are in the file now. It returns
// what the file holds as it is to be committed, or why it wasn't written.
func (r *Repo) put(key []byte, rel string, was entry, want *file) (kept *file, why string) {
	names := strings.Split(rel, "/")
	at := r.home
	for _, n := range names[:len(names)-1] {
		at = filepath.Join(at, n)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return nil, err.Error()
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, behindLink
		}
	}
	full := filepath.Join(r.home, filepath.FromSlash(rel))
	if strings.EqualFold(rel, inoutSettings) { // a Mac's disk takes any case
		// InOut saves its settings under this lock. Without it, a token saved
		// between the read and the write here would be lost for good.
		if dir, err := os.Open(filepath.Dir(full)); err == nil {
			defer dir.Close()
			if err := settings.Lock(dir); err != nil {
				return nil, err.Error()
			}
		}
	}
	perm := fs.FileMode(0o644)
	var on blanked // what is there now
	info, err := os.Lstat(full)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if was != (entry{}) {
			return nil, justChanged
		}
	case err != nil:
		return nil, err.Error()
	default:
		got, ok, err := readFile(full)
		if err != nil || !ok {
			return nil, justChanged
		}
		if on, why = hide(rel, key, got.data); why != "" {
			return nil, why
		}
		if was != (entry{got.mode, blobID(on.data)}) {
			return nil, justChanged
		}
		perm = info.Mode().Perm()
	}
	if want == nil {
		if len(on.made) > 0 {
			return nil, changesHidden
		}
		if err := os.Remove(full); err != nil {
			return nil, err.Error()
		}
		return nil, ""
	}
	data, keep, why := on.restore(rel, key, want.data)
	if why != "" {
		return nil, why
	}
	if want.mode == "100755" {
		perm |= perm & 0o444 >> 2 // whoever may read it may run it
	} else {
		perm &^= 0o111
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return nil, err.Error()
	}
	if err := claudewire.WriteFileAtomically(full, data, perm); err != nil {
		return nil, err.Error()
	}
	return &file{want.mode, keep}, ""
}
