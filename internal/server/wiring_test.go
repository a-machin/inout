package server

import (
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// With INOUT_STATE_DIR (or INOUT_CONFIG_DIR) set, the repair is never run, so
// a trial run can't touch the real Claude settings.
func TestRepairNeverRunsWithATrialDir(t *testing.T) {
	srv, _, _, _, _ := notifyServer(t, false)
	for _, key := range []string{"INOUT_STATE_DIR", "INOUT_CONFIG_DIR"} {
		var calls atomic.Int32
		repair := func(string, func(string) string, string) (bool, error) { calls.Add(1); return true, nil }
		srv.repairClaudeWiring(repair, "/x/inout", envOf(map[string]string{key: "/tmp/trial"}))
		time.Sleep(100 * time.Millisecond)
		if calls.Load() != 0 {
			t.Errorf("%s set: repair ran", key)
		}
	}
}

// A repair that moved something is recorded and toasted, with the home folder
// as ~, even when no window was connected to see it at the time.
func TestRepairRecordsAMove(t *testing.T) {
	srv, _, _, _, _ := notifyServer(t, false)
	home := t.TempDir()
	t.Setenv("HOME", home)
	old := windowWait
	windowWait = 50 * time.Millisecond
	t.Cleanup(func() { windowWait = old })

	exe := filepath.Join(home, ".local", "bin", "inout")
	var gotExe string
	repair := func(e string, _ func(string) string, h string) (bool, error) { gotExe = e; return true, nil }
	srv.repairClaudeWiring(repair, exe, envOf(nil))
	deadline := time.Now().Add(3 * time.Second)
	for len(srv.history.list()) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	list := srv.history.list()
	if len(list) != 1 {
		t.Fatalf("history has %d entries", len(list))
	}
	n := list[0]
	if n.Kind != protocol.NotifyInOut || n.Plugin != "InOut" || n.Text != "Moved Claude Code's InOut hooks to ~/.local/bin/inout" || gotExe != exe {
		t.Errorf("entry %+v, exe %q", n, gotExe)
	}
}

// A repair that changed nothing says nothing.
func TestRepairThatMovedNothingIsQuiet(t *testing.T) {
	srv, _, _, _, _ := notifyServer(t, false)
	t.Setenv("HOME", t.TempDir())
	var done atomic.Bool
	repair := func(string, func(string) string, string) (bool, error) { done.Store(true); return false, nil }
	srv.repairClaudeWiring(repair, "/x/inout", envOf(nil))
	deadline := time.Now().Add(3 * time.Second)
	for !done.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(srv.history.list()); n != 0 {
		t.Errorf("history has %d entries", n)
	}
}

// What a restore said before the server was made is toasted as InOut's, in
// the order it was said, once windowWait has passed with no window.
func TestRestoreNewsIsToastedInOrder(t *testing.T) {
	setup(t)
	old := windowWait
	windowWait = 50 * time.Millisecond
	t.Cleanup(func() { windowWait = old })
	ts := newTabs(t)
	ts.tellRestore("Reopening 2 Claude tabs, one every 1.5 s")
	ts.tellRestore("Reopened 2 tabs")
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	deadline := time.Now().Add(3 * time.Second)
	for len(srv.history.list()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	var got []string
	for _, n := range srv.history.list() {
		if n.Kind != protocol.NotifyInOut || n.Plugin != "InOut" {
			t.Errorf("entry %+v", n)
		}
		got = append(got, n.Text)
	}
	// The history is newest first.
	if want := []string{"Reopened 2 tabs", "Reopening 2 Claude tabs, one every 1.5 s"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("history %q, want %q", got, want)
	}
}
