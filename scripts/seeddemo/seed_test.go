package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"testing"
)

// The example has two projects for one ticket. Without new,
// project-create takes the second for the first and refuses it, and the
// seeding stops there, before the forum posts.
func TestEveryExampleProjectIsMadeNew(t *testing.T) {
	socket, srv := serveSocket(t, map[string]any{"project-create": map[string]string{"project": "p", "tab": "t1"}})
	t.Setenv("INOUT_SOCKET", socket)
	t.Setenv("INOUT_CONFIG_DIR", filepath.Dir(socket)) // the same InOut, or calls to it are refused
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	go (&fake{out: io.Discard, dir: filepath.Join(state, "demo"), s: fakeSession{Tab: "h"}}).listen()
	s := &seeder{root: t.TempDir(), decisions: t.TempDir(), harness: "h", out: io.Discard, keys: map[string]string{}}
	if _, err := s.project(demoProject{Name: "T-1/T-2 tickets", Shape: "single"}); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	var args struct {
		New bool `json:"new"`
	}
	if len(srv.calls) != 1 || json.Unmarshal(srv.calls[0].Args, &args) != nil || !args.New {
		t.Fatalf("the server got %+v", srv.calls)
	}
}
