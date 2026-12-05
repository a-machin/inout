package record

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSchedulerSettles(t *testing.T) {
	var mu sync.Mutex
	var ran []Job
	var at time.Time
	s := NewScheduler(150*time.Millisecond, func(j Job) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, j)
		at = time.Now()
		return nil
	})
	start := time.Now()
	s.Stop(Job{Tab: "1", Transcript: "a"})
	// Another turn while it settles is the same run, on the latest job.
	s.Stop(Job{Tab: "1", Transcript: "b"})
	s.Stop(Job{Tab: "2", Transcript: "c"})

	waitFor(t, "both runs", func() bool { mu.Lock(); defer mu.Unlock(); return len(ran) == 2 })
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(ran) != 2 {
		t.Fatalf("ran %d times: %v", len(ran), ran)
	}
	if at.Sub(start) < 150*time.Millisecond {
		t.Errorf("ran after %v, before the settle", at.Sub(start))
	}
	for _, j := range ran {
		if j.Tab == "1" && j.Transcript != "b" {
			t.Errorf("tab 1 ran on %q, want the latest job", j.Transcript)
		}
	}
}

func TestSchedulerOneMoreRun(t *testing.T) {
	release := make(chan struct{})
	var runs atomic.Int32
	var mu sync.Mutex
	var last string
	s := NewScheduler(10*time.Millisecond, func(j Job) error {
		if runs.Add(1) == 1 {
			<-release
		}
		mu.Lock()
		last = j.Transcript
		mu.Unlock()
		return nil
	})
	s.Stop(Job{Tab: "1", Transcript: "first"})
	waitFor(t, "the first run", func() bool { return runs.Load() == 1 })

	stopped := make(chan struct{})
	go func() {
		s.Stop(Job{Tab: "1", Transcript: "x"})
		s.Stop(Job{Tab: "1", Transcript: "y"})
		s.Stop(Job{Tab: "1", Transcript: "latest"})
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Stop blocked while a run was going")
	}
	close(release)

	waitFor(t, "the run after", func() bool { return runs.Load() == 2 })
	time.Sleep(200 * time.Millisecond)
	if n := runs.Load(); n != 2 {
		t.Errorf("ran %d times, want 2", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if last != "latest" {
		t.Errorf("the run after was on %q, want the latest job", last)
	}

	// Done and quiet: the next Stop settles and runs again.
	s.Stop(Job{Tab: "1", Transcript: "later"})
	waitFor(t, "a later run", func() bool { return runs.Load() == 3 })
}

func TestSchedulerForget(t *testing.T) {
	var runs atomic.Int32
	s := NewScheduler(100*time.Millisecond, func(Job) error { runs.Add(1); return nil })
	s.Stop(Job{Tab: "1"})
	s.Forget("1")
	time.Sleep(250 * time.Millisecond)
	if n := runs.Load(); n != 0 {
		t.Errorf("a forgotten tab ran %d times", n)
	}
}

// recordJob is a job for the fake claude that answers slowly, so the test can
// close the tab or move its note during the run.
func recordJob(t *testing.T) Job {
	t.Helper()
	j, _ := fake(t, KindDossier, reply(t, map[string]any{"result": "", "structured_output": map[string]any{"title": "T"}}))
	t.Setenv("FAKE_SLEEP", "0.3")
	return j
}

// scheduled runs j through a scheduler whose MayWrite is mayWrite, calling
// during once the run has started, and returns once the run is over.
func scheduled(t *testing.T, j Job, mayWrite func(Job) bool, during func()) {
	t.Helper()
	done := make(chan error, 1)
	started := make(chan struct{})
	var s *Scheduler
	s = NewScheduler(10*time.Millisecond, func(j Job) error {
		close(started)
		_, _, err := s.Update(context.Background(), j)
		done <- err
		return err
	})
	s.MayWrite = mayWrite
	s.Stop(j)
	<-started
	time.Sleep(50 * time.Millisecond)
	during()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the run didn't end")
	}
}

func TestSchedulerWrites(t *testing.T) {
	j := recordJob(t)
	scheduled(t, j, func(Job) bool { return true }, func() {})
	if _, err := os.Stat(filepath.Join(filepath.Dir(j.NotePath), "20261205-abcd.claude.json")); err != nil {
		t.Errorf("nothing written: %v", err)
	}
}

func TestSchedulerNoWriteAfterClose(t *testing.T) {
	j := recordJob(t)
	var open atomic.Bool
	open.Store(true)
	scheduled(t, j, func(Job) bool { return open.Load() }, func() { open.Store(false) })
	noFiles(t, filepath.Dir(j.NotePath))
}

func TestSchedulerNoWriteAfterNoteMoved(t *testing.T) {
	j := recordJob(t)
	var mu sync.Mutex
	note := j.NotePath
	mayWrite := func(j Job) bool { mu.Lock(); defer mu.Unlock(); return j.NotePath == note }
	scheduled(t, j, mayWrite, func() {
		mu.Lock()
		note = filepath.Join(filepath.Dir(j.NotePath), "20261205-other.md")
		mu.Unlock()
	})
	noFiles(t, filepath.Dir(j.NotePath))
}

func TestSchedulerNow(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var ran []string
	s := NewScheduler(time.Hour, func(j Job) error {
		mu.Lock()
		ran = append(ran, j.Transcript)
		n := len(ran)
		mu.Unlock()
		if n == 1 {
			<-release
		}
		return nil
	})
	// A turn settling for an hour: Now runs it straight away, on its job.
	s.Stop(Job{Tab: "1", Transcript: "turn"})
	if !s.Pending("1") {
		t.Fatal("a settling tab isn't pending")
	}
	s.Now(Job{Tab: "1", Transcript: "now"})
	waitFor(t, "the run", func() bool { mu.Lock(); defer mu.Unlock(); return len(ran) == 1 })
	if s.Pending("1") {
		t.Fatal("a tab running with nothing after it is pending")
	}
	// Now during a run gives one more run after it.
	s.Now(Job{Tab: "1", Transcript: "again"})
	if !s.Pending("1") {
		t.Fatal("a run asked for during one isn't pending")
	}
	close(release)
	waitFor(t, "the second run", func() bool { mu.Lock(); defer mu.Unlock(); return len(ran) == 2 })
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(ran) != 2 || ran[0] != "now" || ran[1] != "again" {
		t.Fatalf("ran %v", ran)
	}
	// A tab with nothing is run at once too.
	s.Now(Job{Tab: "2", Transcript: "fresh"})
	mu.Unlock()
	waitFor(t, "tab 2's run", func() bool { mu.Lock(); defer mu.Unlock(); return len(ran) == 3 })
	mu.Lock()
}
