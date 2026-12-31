package decisions

import (
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// serve keeps to the home folder it started with. A test's HOME is put back
// when the test ends, and a refresh still under way then read every one of
// the person's own decisions while the next test waited for it.
func TestServeKeepsTheHomeItStartedWith(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add(repo, choice("Before", "s1", nil))
	p, _ := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })

	other := t.TempDir()
	d := choice("Someone else's", "s1", nil)
	if err := store.Open(filepath.Join(other, ".claude", "decisions", repo)).Add(&d); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", other)
	r.add(repo, choice("After", "s1", nil))
	p.until("the decision added after HOME changed", func(s pane.Snapshot) bool {
		for _, title := range titles(s.Decisions) {
			if title == "Someone else's" {
				t.Fatal("serve read the other home folder")
			}
		}
		return len(s.Decisions) == 2
	})
}
