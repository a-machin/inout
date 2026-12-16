package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// An app.json from when tabs could be folded still loads, and the next save
// leaves that key out.
func TestAppStateWithOldFoldsLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	if err := os.WriteFile(path, []byte(`{"notesSeen":5,"folded":["1b1"],"col1Folded":["repo:/src/inout"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(newFake(), Options{Settings: testSettings(t), AppState: path})
	if m.reads.Seen != 5 || !m.col1Folded["repo:/src/inout"] {
		t.Fatalf("seen %d, column 1 folds %v", m.reads.Seen, m.col1Folded)
	}
	m.rememberState()
	if got := loadAppState(path); got.NotesSeen != 5 || !slices.Equal(got.Col1Folded, []string{"repo:/src/inout"}) {
		t.Errorf("saved %+v", got)
	}
}
