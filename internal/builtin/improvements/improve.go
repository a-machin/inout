package improvements

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// The verdicts a change can have.
const (
	accepted = "accepted"
	rejected = "rejected"
)

// diffWait is the longest reading a diff may take. An apply has no limit:
// stopping one part way could leave files written and nothing recorded.
var diffWait = 30 * time.Second

// movedExit is what `inout improve apply` exits with when the session has
// committed since the diff was read.
const movedExit = 3

// usageExit is what it exits with when it's called wrongly.
const usageExit = 2

// errMoved is an apply that wrote nothing because the session has committed
// since the diff it was picked from.
var errMoved = errors.New("the session has changed something since")

// Improve is the `inout improve` commands the tab uses.
type Improve interface {
	Diff(id string) (Diff, error)
	// Apply writes the accepted changes to the real files and records the
	// verdicts, in one call. It is errMoved when c.Head is out of date.
	Apply(id string, c Choice) (Applied, error)
}

// Diff is what `inout improve diff <id> --json` prints.
type Diff struct {
	ID    string `json:"id"`
	Base  string `json:"base"`
	Head  string `json:"head"`
	Files []File `json:"files"`
}

// File is one changed file. Blocked says why its changes can't be applied,
// "" when they can. Executable is a new file that can be run.
type File struct {
	Path       string `json:"path"`
	Status     string `json:"status"`
	CloserLook bool   `json:"closerLook,omitempty"`
	Blocked    string `json:"blocked,omitempty"`
	Executable bool   `json:"executable,omitempty"`
	Hunks      []Hunk `json:"hunks"`
}

// Hunk is one change. ID is made from its content, so it stays the same when
// its number moves. Whole is a change git can't split into lines: Header
// describes it and Text is empty. RejectedBefore is one with no verdict on
// lines where the user rejected a change before.
type Hunk struct {
	Hunk           int    `json:"hunk"`
	ID             string `json:"id"`
	Header         string `json:"header"`
	Text           string `json:"text"`
	Whole          bool   `json:"whole,omitempty"`
	Verdict        string `json:"verdict,omitempty"`
	RejectedBefore bool   `json:"rejectedBefore,omitempty"`
}

// unseen says the change is to content that isn't lines, so it can't be shown.
func (h *Hunk) unseen() bool { return h.Whole && strings.HasPrefix(h.Header, "Binary file") }

// Ref names a change by its number in a diff.
type Ref struct {
	Path string `json:"path"`
	Hunk int    `json:"hunk"`
}

// Choice is what to apply. Head is the diff's, as it was when picked.
type Choice struct {
	Head           string
	Accept, Reject []Ref
}

// Applied is what `inout improve apply --json` prints.
type Applied struct {
	Commit   string `json:"commit"`
	Accepted []Ref  `json:"accepted"`
	Rejected []Ref  `json:"rejected"`
	Skipped  []Skip `json:"skipped"`
	State    string `json:"state"`
}

// Skip is an accepted change that couldn't be applied, and why.
type Skip struct {
	Path   string `json:"path"`
	Hunk   int    `json:"hunk"`
	Reason string `json:"reason"`
}

// command is Improve as run by the inout program bin.
type command struct{ bin string }

func (c command) Diff(id string) (Diff, error) {
	ctx, cancel := context.WithTimeout(context.Background(), diffWait)
	defer cancel()
	var d Diff
	err := c.run(ctx, &d, "improve", "diff", id, "--json")
	return d, err
}

func (c command) Apply(id string, ch Choice) (Applied, error) {
	var a Applied
	err := c.run(context.Background(), &a, applyArgs(id, ch)...)
	return a, err
}

// applyArgs is the command line that applies ch.
func applyArgs(id string, ch Choice) []string {
	args := []string{"improve", "apply", id}
	if len(ch.Accept) > 0 {
		args = append(args, "--hunks", refs(ch.Accept))
	}
	if len(ch.Reject) > 0 {
		args = append(args, "--reject", refs(ch.Reject))
	}
	return append(args, "--head", ch.Head, "--json")
}

func refs(rs []Ref) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		parts[i] = fmt.Sprintf("%s:%d", r.Path, r.Hunk)
	}
	return strings.Join(parts, ",")
}

// run runs inout with args and decodes what it prints into out. A failure is
// what it wrote to stderr: an apply can fail after it has written files, and
// says so there.
func (c command) run(ctx context.Context, out any, args ...string) error {
	cmd := exec.CommandContext(ctx, c.bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Closing the tab hangs up everything in its process group. In one of its
	// own, an apply finishes what it's writing and records it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: args[1] == "apply"}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("inout improve took too long")
		}
		if exit := (*exec.ExitError)(nil); args[1] == "apply" && errors.As(err, &exit) && exit.ExitCode() == movedExit {
			return errMoved
		}
		var lines []string
		for _, l := range strings.Split(stderr.String(), "\n") {
			if l = strings.TrimSpace(clean(l)); l != "" {
				lines = append(lines, l)
			}
		}
		if exit := (*exec.ExitError)(nil); len(lines) > 1 && errors.As(err, &exit) && exit.ExitCode() == usageExit {
			lines = lines[:1] // the rest is how to use it
		}
		if len(lines) > 0 {
			return errors.New(strings.Join(lines, "; "))
		}
		return fmt.Errorf("inout improve %s: %w", args[1], err)
	}
	if err := json.Unmarshal(stdout.Bytes(), out); err != nil {
		return fmt.Errorf("inout improve %s printed something else: %w", args[1], err)
	}
	return nil
}
