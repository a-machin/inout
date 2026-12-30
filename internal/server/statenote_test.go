package server

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
)

// TestServerNotesItsStateFolder: a command in a tab finds from it that
// INOUT_STATE_DIR is another InOut's (internal/client/which.go).
func TestServerNotesItsStateFolder(t *testing.T) {
	setup(t)
	note := paths.Socket() + ".lock"
	if err := os.WriteFile(note, []byte(strings.Repeat("a longer one from before ", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockServer(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if b, err := os.ReadFile(note); err != nil || strings.TrimSpace(string(b)) != paths.StateDir() {
		t.Fatalf("noted %q (%v), want %s", b, err, paths.StateDir())
	}
}
