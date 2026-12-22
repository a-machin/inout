package server

import (
	"slices"
	"strings"
	"testing"
)

// A list of notes far too long is refused before it's looked through, which
// is done under the lock every tab shares.
func TestSessionNotesRefusesAHugeList(t *testing.T) {
	srv, _, id, _, _ := sessionNotesServer(t)
	_, fail := setNotes(t, srv, id, slices.Repeat([]string{"a"}, 101)...)
	if !strings.Contains(fail, "at most 5 notes") {
		t.Errorf("101 notes gave %q", fail)
	}
}
