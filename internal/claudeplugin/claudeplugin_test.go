package claudeplugin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallWritesThePlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "claude-plugin")
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".claude-plugin/plugin.json", "hooks/hooks.json", "hooks/register.tsx"} {
		want, err := embedded.ReadFile("plugin/" + f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil || string(got) != string(want) {
			t.Fatalf("%s: got %q (%v), want %q", f, got, err, want)
		}
	}
}

func TestInstallReplacesChangedFiles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "hooks", "hooks.json")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("old"), 0o644)
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	want, _ := embedded.ReadFile("plugin/hooks/hooks.json")
	if got, _ := os.ReadFile(p); string(got) != string(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A file is put in place whole: a server killed as it writes leaves no half of one.
func TestInstallNeverWritesInPlace(t *testing.T) {
	dir := t.TempDir()
	p, same := filepath.Join(dir, "hooks", "watch.ts"), filepath.Join(t.TempDir(), "same")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("old"), 0o644)
	if err := os.Link(p, same); err != nil {
		t.Skip(err)
	}
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(same); string(got) != "old" {
		t.Error("the old file was written over, not replaced")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".new-*")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
}

func TestInstallRemovesStaleFiles(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "hooks", "gone.tsx")
	os.MkdirAll(filepath.Dir(stale), 0o755)
	os.WriteFile(stale, []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "old-dir"), 0o755)
	os.WriteFile(filepath.Join(dir, "old-dir", "a"), []byte("x"), 0o644)
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{stale, filepath.Join(dir, "old-dir")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still there (%v)", p, err)
		}
	}
}

// The server and each tab that starts may all put it there at once.
func TestInstallsAtOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mod")
	errs := make(chan error)
	for range 16 {
		go func() { errs <- Install(dir) }()
	}
	for range 16 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if !Current(dir) {
		t.Error("it isn't there whole")
	}
}

// What Claude Code adds to the folder isn't taken away under it.
func TestInstallLeavesAWholeOneAlone(t *testing.T) {
	dir := t.TempDir()
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	types := filepath.Join(dir, ".claude-plugin", "types", "index.d.ts")
	os.MkdirAll(filepath.Dir(types), 0o755)
	os.WriteFile(types, []byte("x"), 0o644)
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(types); err != nil {
		t.Error(err)
	}
}

func TestShippedLeavesOutDevelopmentFiles(t *testing.T) {
	for p, want := range map[string]bool{
		".claude-plugin/plugin.json":      true,
		"hooks/hooks.json":                true,
		"hooks/register.tsx":              true,
		"hooks/send.ts":                   true,
		"hooks/send.test.ts":              false,
		"hooks/register.test.tsx":         false,
		"node_modules/x/index.js":         false,
		"hooks/node_modules/x/index.ts":   false,
		".claude-plugin/types/index.d.ts": false,
		"tsconfig.json":                   false,
		"hooks/tsconfig.json":             false,
	} {
		if got := shipped(p); got != want {
			t.Errorf("shipped(%q) = %v, want %v", p, got, want)
		}
	}
}
