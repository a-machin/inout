// Package improve holds what the parts of the weekly improvements share: the
// shape of a run's run.json, and reading and writing it.
package improve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/paths"
)

// The states of a run.
const (
	Digesting = "digesting"
	Analysing = "analysing"
	Ready     = "ready"
	Applied   = "applied"
	Discarded = "discarded"
	Failed    = "failed"
)

// StoppedByLow is the Error of a run InOut started that ended because token
// use became low. Nothing went wrong, so it's said to have stopped, though its
// State is Failed, which every InOut can read.
const StoppedByLow = "token use was set to low"

// EndedAs is how a run that's Failed is said to have ended, given its Error.
func EndedAs(why string) string {
	if why == StoppedByLow {
		return "stopped"
	}
	return "failed"
}

// The verdicts on a change.
const (
	Accepted = "accepted"
	Rejected = "rejected"
)

// Run is a run's run.json.
type Run struct {
	ID       string     `json:"id"`
	State    string     `json:"state"`
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	Base     string     `json:"base,omitempty"` // the commit on main the run's branch started from
	Head     string     `json:"head,omitempty"` // the last commit on the run's branch
	Session  Session    `json:"session,omitzero"`
	Verdicts []Verdict  `json:"verdicts,omitempty"`
	ByHand   bool       `json:"byHand,omitempty"` // the user started it, so low token use doesn't end it
	Error    string     `json:"error,omitempty"`  // only when State is Failed
}

// Session is where the run's Claude session is.
type Session struct {
	Tab     string `json:"tab,omitempty"`
	Project string `json:"project,omitempty"`
	Key     string `json:"key,omitempty"`
}

// Verdict is what the user said about one change of a run.
type Verdict struct {
	Path    string `json:"path"`
	Hunk    int    `json:"hunk"`
	Verdict string `json:"verdict"`
	// ID is the change's own id, made from its content, so the verdict stays
	// with it when a later commit on the branch renumbers the file's changes.
	ID string `json:"id,omitempty"`
	// Parts are the change's edits, by the lines they are on in the file as
	// the run found it, so they are known again when a later commit makes the
	// change part of another. A run.json from before them has none.
	Parts []Part `json:"parts,omitempty"`
}

// Part is one edit in a change: Count lines from line From become Text. With
// Count 0, Text is added below line From.
type Part struct {
	From  int    `json:"from"`
	Count int    `json:"count"`
	Text  string `json:"text,omitempty"`
}

var idPattern = regexp.MustCompile(`^\d{4}-W\d{2}(-\d+)?$`)

// ValidID is whether id is a run's id: an ISO week such as 2026-W52, or
// 2026-W52-2 for the week's second run.
func ValidID(id string) bool { return idPattern.MatchString(id) }

func runFile(id string) string { return filepath.Join(paths.ImprovementRun(id), "run.json") }

// ReadRun reads a run's run.json. The error is os.ErrNotExist's kind when
// the run has none.
func ReadRun(id string) (Run, error) {
	if !ValidID(id) {
		return Run{}, fmt.Errorf("%q isn't a run id such as 2026-W52", id)
	}
	data, err := os.ReadFile(runFile(id))
	if err != nil {
		return Run{}, err
	}
	var r Run
	if err := json.Unmarshal(data, &r); err != nil {
		return Run{}, fmt.Errorf("%s: %w", runFile(id), err)
	}
	return r, nil
}

// UpdateRun changes a run's run.json, making it when it isn't there. It holds
// a lock from the read to the write, so changes from two programs both land.
// When change returns an error, nothing is written.
func UpdateRun(ctx context.Context, id string, change func(*Run) error) error {
	if !ValidID(id) {
		return fmt.Errorf("%q isn't a run id such as 2026-W52", id)
	}
	unlock, err := Lock(ctx, filepath.Join(paths.Improvements(), "run.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	r, err := ReadRun(id)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r.ID = id
	if err := change(&r); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(paths.ImprovementRun(id), 0o700); err != nil {
		return err
	}
	return claudewire.WriteFileAtomically(runFile(id), append(data, '\n'), 0o600)
}

// Lock takes file as a lock, making it and its folder if needed, and waits
// for whoever has it until ctx ends. It is let go if the program dies.
func Lock(ctx context.Context, file string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fmt.Errorf("locking %s: %w", file, err)
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("waiting for %s: %w", file, ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
}
