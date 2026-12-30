package server

import (
	"sync"
	"testing"
	"time"
)

// TestStuckNotesHoldUpNoOtherProject: alpha's notes editor is held up as it
// starts. Beta's notes open meanwhile, and another ask for alpha's waits for
// the one that's starting rather than starting a second.
func TestStuckNotesHoldUpNoOtherProject(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	stuck, goOn := make(chan struct{}), make(chan struct{})
	letGo := sync.OnceFunc(func() { close(goOn) })
	t.Cleanup(func() { letGo(); addLaunched.Store(nil) })
	var once sync.Once
	launchedHook(func(id string) {
		ts.mu.Lock()
		alpha := ts.pending[id].ProjectID == "alpha"
		ts.mu.Unlock()
		if alpha {
			once.Do(func() { close(stuck) })
			<-goOn
		}
	})
	type answer struct {
		id  string
		err error
	}
	ask := func(project string) <-chan answer {
		got := make(chan answer, 1)
		go func() {
			id, err := srv.ensureNotesTab(project)
			got <- answer{id, err}
		}()
		return got
	}
	first := ask("alpha")
	select {
	case <-stuck:
	case <-time.After(10 * time.Second):
		t.Fatal("alpha's notes never started")
	}
	second := ask("alpha")
	select {
	case beta := <-ask("beta"):
		if beta.err != nil || ts.Get(beta.id) == nil {
			t.Fatalf("beta's notes: %+v", beta)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("beta's notes waited for alpha's")
	}
	select {
	case a := <-second:
		t.Fatalf("the second ask for alpha's was answered %+v before they had started", a)
	default:
	}
	letGo()
	a, b := <-first, <-second
	if a.err != nil || b.err != nil || a.id != b.id {
		t.Fatalf("alpha's notes: %+v and %+v, want the same tab", a, b)
	}
	if ids := notesTabs(ts); len(ids) != 2 {
		t.Fatalf("notes tabs %v, want one for each project", ids)
	}
}

// TestTwoProjectsGiveUpOnOneEditor: both wait for an editor that may have
// either's notes and won't end. One ask gives up on it for them all, so the
// other, which looked before that, has to look again before it's refused.
func TestTwoProjectsGiveUpOnOneEditor(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	stuck := openedNotes(t, srv, "").Record.ID
	ts.notesEnd = 0 // so the wait is 3 seconds
	ts.mu.Lock()
	ts.extraNotes = map[string]extraNotes{stuck: {project: anyProject, any: true}}
	ts.mu.Unlock()
	stopProcess(t, holderOf(t, ts.Get(stuck)))
	got := make(chan error, 2)
	for _, project := range []string{"alpha", "beta"} {
		go func() {
			_, err := srv.ensureNotesTab(project)
			got <- err
		}()
	}
	for range 2 {
		if err := <-got; err != nil {
			t.Errorf("refused, though it was given up on: %v", err)
		}
	}
}
