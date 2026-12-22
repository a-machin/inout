package improve

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

func TestUpdateRunKeepsWhatItDoesNotChange(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	ctx := context.Background()
	at := time.Date(2026, 12, 22, 9, 3, 0, 0, time.UTC)
	if err := UpdateRun(ctx, "2026-W52", func(r *Run) error {
		r.State, r.Started, r.Session.Key = Digesting, &at, "W52"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateRun(ctx, "2026-W52", func(r *Run) error { r.State = Ready; return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := ReadRun("2026-W52")
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "2026-W52" || r.State != Ready || r.Session.Key != "W52" || r.Started == nil || !r.Started.Equal(at) || r.Finished != nil {
		t.Errorf("read back %+v", r)
	}
}

func TestUpdateRunAtOnceLosesNothing(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			err := UpdateRun(context.Background(), "2026-W52", func(r *Run) error {
				r.Verdicts = append(r.Verdicts, Verdict{Path: fmt.Sprint(i), Hunk: 1, Verdict: Accepted})
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if r, err := ReadRun("2026-W52"); err != nil || len(r.Verdicts) != 20 {
		t.Errorf("%d verdicts, %v", len(r.Verdicts), err)
	}
}

func TestAFailedChangeWritesNothing(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	if err := UpdateRun(context.Background(), "2026-W52", func(*Run) error { return fmt.Errorf("no") }); err == nil {
		t.Fatal("no error")
	}
	if _, err := ReadRun("2026-W52"); !os.IsNotExist(err) {
		t.Errorf("run.json: %v", err)
	}
}

func TestOnlyARunIDNamesAFolder(t *testing.T) {
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	for _, id := range []string{"", "..", "../2026-W52", "2026-W5", "2026-W52/x", "2026-W52-", "2026-W52-2x", "--all"} {
		if ValidID(id) {
			t.Errorf("%q is a run id", id)
		}
		if err := UpdateRun(context.Background(), id, func(*Run) error { return nil }); err == nil {
			t.Errorf("UpdateRun took %q", id)
		}
		if _, err := ReadRun(id); err == nil {
			t.Errorf("ReadRun took %q", id)
		}
	}
	for _, id := range []string{"2026-W52", "2026-W01-2", "2026-W52-12"} {
		if !ValidID(id) {
			t.Errorf("%q isn't a run id", id)
		}
	}
	if got, want := paths.ImprovementRun("2026-W52"), filepath.Join(state, "improvements", "runs", "2026-W52"); got != want {
		t.Errorf("run folder %s, not %s", got, want)
	}
}

func TestLockGivesUpWithItsContext(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x", "lock")
	unlock, err := Lock(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := Lock(ctx, file); err == nil {
		t.Fatal("locked twice")
	}
	unlock()
	again, err := Lock(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	again()
}
