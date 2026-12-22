package run

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/repo"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// Ready is a session's last step: it checks run id's work and marks the run
// ready to review, or applied when no change is left to answer. It gives how
// many changes there are to answer. The error says what to put right.
func Ready(ctx context.Context, id string, now time.Time) (int, error) {
	run, err := improve.ReadRun(id)
	if errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("there is no run %s", id)
	}
	if err != nil {
		return 0, err
	}
	if err := canFinish(run); err != nil {
		return 0, err
	}
	dir := paths.ImprovementRun(id)
	if err := committed(ctx, filepath.Join(dir, "tree")); err != nil {
		return 0, err
	}
	d, err := repo.Open().Diff(ctx, id)
	if err != nil {
		return 0, err
	}
	refused, err := repo.Open().Refused(ctx, id)
	if err != nil {
		return 0, err
	}
	if len(refused) > 0 {
		tree := filepath.Join(dir, "tree")
		why := fmt.Sprintf("these can't be changed by a run, and mustn't stay in its commits. Run git -C %s reset --soft %s, delete each from tree/ "+
			"(or put it back, if it was there when the run started), then git add -A and commit the rest again:", tree, d.Base)
		for _, f := range refused {
			why += "\n" + f.Path + ": " + f.Reason
		}
		return 0, errors.New(why)
	}
	summary, err := os.ReadFile(filepath.Join(dir, "summary.md"))
	if errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("write %s first", filepath.Join(dir, "summary.md"))
	}
	if err != nil {
		return 0, err
	}
	if err := checkSummary(string(summary), d); err != nil {
		return 0, err
	}
	n := 0
	err = improve.UpdateRun(ctx, id, func(run *improve.Run) error {
		// Looked at again under the lock: it may have been discarded since.
		if err := canFinish(*run); err != nil {
			return err
		}
		// By the verdicts as they are now: the last may just have been given.
		n = left(d, run.Verdicts)
		run.State = improve.Ready
		if n == 0 {
			run.State = improve.Applied
		}
		run.Finished, run.Head, run.Error = &now, d.Head, ""
		return nil
	})
	return n, err
}

// left is how many of d's changes are still to be answered, going by d and by
// verdicts, which can be newer. One that can't be applied has no answer to
// give, as in repo.
func left(d repo.Diff, verdicts []improve.Verdict) int {
	n := 0
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			if f.Blocked == "" && h.Verdict == "" && !slices.ContainsFunc(verdicts, func(v improve.Verdict) bool { return v.Path == f.Path && v.ID == h.ID }) {
				n++
			}
		}
	}
	return n
}

// canFinish is why run can't be made ready, if it can't. One that failed can:
// its session finished late. But not once another has taken its place, as
// that one is what the user is shown.
func canFinish(run improve.Run) error {
	switch run.State {
	case improve.Failed:
		if l, err := readLast(); err == nil && l.Current.ID != "" && l.Current.ID != run.ID {
			return fmt.Errorf("run %s failed and run %s has taken its place, so there's nothing left to do", run.ID, l.Current.ID)
		}
	case improve.Discarded:
		return fmt.Errorf("run %s was discarded, so there's nothing left to do", run.ID)
	case improve.Digesting:
		return fmt.Errorf("run %s is still reading the week's transcripts", run.ID)
	}
	return nil
}

// committed refuses a run's folder with changes that aren't committed.
func committed(ctx context.Context, tree string) error {
	cmd := exec.CommandContext(ctx, "git", "-C", tree, "status", "--porcelain")
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C")
	var errOut strings.Builder
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git status in %s: %w: %s", tree, err, strings.TrimSpace(errOut.String()))
	}
	if len(out) > 0 {
		return fmt.Errorf("commit these first, with git add -A then git commit, in %s:\n%s", tree, strings.TrimRight(string(out), "\n"))
	}
	return nil
}

// changeLine is a line of summary.md's Changes section, which the
// Improvements tab shows under its change.
var changeLine = regexp.MustCompile("^- (`.+` hunk \\d+): \\S")

// checkSummary refuses a summary.md that wouldn't read right beside d.
func checkSummary(text string, d repo.Diff) error {
	sections := map[string][]string{}
	head := ""
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if title, ok := strings.CutPrefix(line, "## "); ok {
			head = strings.TrimSpace(title)
			sections[head] = []string{}
		} else if strings.HasPrefix(line, "- ") {
			sections[head] = append(sections[head], line)
		}
	}
	if n := len(sections["Highlights"]); n == 0 || n > 5 {
		return fmt.Errorf("summary.md needs a \"## Highlights\" section of one to five \"- \" lines (it has %d)", n)
	}
	if sections["Changes"] == nil {
		return errors.New("summary.md needs a \"## Changes\" section, empty if there are none")
	}
	given := map[string]bool{}
	for _, line := range sections["Changes"] {
		m := changeLine.FindStringSubmatch(line)
		if m == nil {
			return fmt.Errorf("summary.md: write this line of Changes as - `<path>` hunk <n>: <reason>\n%s", line)
		}
		given[m[1]] = true
	}
	var wrong []string
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			name := fmt.Sprintf("`%s` hunk %d", f.Path, h.Hunk)
			if !given[name] {
				wrong = append(wrong, "no reason for "+name)
			}
			delete(given, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		wrong = append(wrong, "no such change as "+name)
	}
	if len(wrong) > 0 {
		return fmt.Errorf("bring summary.md's Changes in line with inout improve diff %s:\n%s", d.ID, strings.Join(wrong, "\n"))
	}
	return nil
}

type counts struct{ files, changes, accepted, rejected int }

// count goes by the diff, whose verdicts follow their changes when a later
// commit renumbers them.
func count(d repo.Diff) counts {
	c := counts{files: len(d.Files)}
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			c.changes++
			switch h.Verdict {
			case improve.Accepted:
				c.accepted++
			case improve.Rejected:
				c.rejected++
			}
		}
	}
	return c
}

// Status is the newest run, and when the next is due.
type Status struct {
	ID       string     `json:"id,omitempty"` // "" when there has been none
	State    string     `json:"state,omitempty"`
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	Error    string     `json:"error,omitempty"`
	Files    int        `json:"files"`
	Changes  int        `json:"changes"`
	Accepted int        `json:"accepted"`
	Rejected int        `json:"rejected"`
	Next     *time.Time `json:"next,omitempty"` // absent when the weekly run is off
}

// ReadStatus reads the newest run's status.
func ReadStatus(ctx context.Context, now time.Time, set settings.Improvements) (Status, error) {
	var s Status
	if set.Enabled {
		l, _ := readLast()
		next := l.next(now, set)
		s.Next = &next
	}
	run, err := newest(now)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return Status{}, err
	}
	d, err := repo.Open().Diff(ctx, run.ID)
	if err != nil {
		return Status{}, err
	}
	c := count(d)
	s.ID, s.State, s.Started, s.Finished, s.Error = run.ID, run.State, run.Started, run.Finished, run.Error
	s.Files, s.Changes, s.Accepted, s.Rejected = c.files, c.changes, c.accepted, c.rejected
	return s, nil
}
