package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
)

type showingServer struct{ *fakeServer }

func (showingServer) ShowsOnly() string { return "it only shows things" }

// A window that only shows things writes no setting, and says why.
func TestAWindowThatOnlyShowsSavesNothing(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.settle()
	w.m.showsOnly = showsOnly(showingServer{w.srv})
	before, err := os.ReadFile(w.path)
	if err != nil {
		t.Fatal(err)
	}
	layout := w.m.set.Layout
	w.does(keys.ChangeLayout)
	w.settle()
	if now, _ := os.ReadFile(w.path); string(now) != string(before) {
		t.Errorf("saved %s", now)
	}
	if !strings.Contains(w.m.notice, "it only shows things") {
		t.Errorf("it says %q", w.m.notice)
	}
	state := filepath.Join(t.TempDir(), "app.json")
	w.m.appStatePath, w.m.saver.path = state, state
	w.m.saveRecent()
	w.m.saver.save() // now, not in a moment
	if _, err := os.Stat(state); err == nil {
		t.Error("what it remembers is saved as the user's")
	}
	if w.m.set.Layout != layout {
		t.Error("the window has it changed all the same")
	}
}
