package roles

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// A shipped role that changes gets a line in shipped.txt and keeps the old
// ones, or a copy of it nobody touched would be taken for the user's own.
func TestEveryShippedRoleIsListed(t *testing.T) {
	files, err := fs.Glob(builtins, "builtin/*.md")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		data, _ := builtins.ReadFile(f)
		name := strings.TrimSuffix(filepath.Base(f), ".md")
		if !Shipped(name, data) {
			t.Errorf("add this line to internal/roles/shipped.txt, and leave the others:\n%s", shippedLine(name, data))
		}
		if Shipped(name, append(data, "One more rule.\n"...)) {
			t.Errorf("%s with a change is taken for InOut's own", name)
		}
	}
}
