package holderbin

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/AaronMachin/inout/internal/version"
)

// carry has this build carry script as its small holder.
func carry(t *testing.T, script string) {
	t.Helper()
	was := carried
	carried, what = fstest.MapFS{inHere: {Data: []byte(script)}}, sync.OnceValues(readWhat)
	t.Cleanup(func() { carried, what = was, sync.OnceValues(readWhat) })
}

func says(what string) string { return "#!/bin/sh\necho " + what + "\n" }

func names(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(dir())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestAPlainBuildHasNone(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	if err := Install(context.Background()); err != nil || Path() != "" {
		t.Fatalf("%v, path %q", err, Path())
	}
	if _, err := os.Stat(dir()); !os.IsNotExist(err) {
		t.Fatalf("it made its folder: %v", err)
	}
}

func TestInstall(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	carry(t, says(version.Version))
	if Path() != "" {
		t.Fatal("it's there before it's been tried")
	}
	if err := Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := Path()
	if first == "" {
		t.Fatal("it isn't there")
	}
	if info, err := os.Stat(first); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("%v, %v", info.Mode(), err)
	}

	// Another build has a file of its own, and the old one goes.
	carry(t, says(version.Version)+"# newer\n")
	if err := Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := names(t); Path() == first || len(got) != 1 || got[0] != filepath.Base(Path()) {
		t.Fatalf("%q, at %s", got, Path())
	}
}

// One that doesn't start, or is another build's, is never used.
func TestOneThatFailsItsTryIsntUsed(t *testing.T) {
	for name, script := range map[string]string{
		"damaged":       "not a program",
		"fails":         "#!/bin/sh\necho " + version.Version + "\nexit 1\n",
		"another build": says("v0.0.1"),
	} {
		t.Setenv("INOUT_STATE_DIR", t.TempDir())
		carry(t, script)
		if err := Install(context.Background()); err == nil || Path() != "" || len(names(t)) != 0 {
			t.Errorf("%s: %v, at %q with %q", name, err, Path(), names(t))
		}
	}
}

func TestADamagedFileIsWrittenAgain(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	carry(t, says(version.Version))
	if err := Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	p := Path()
	if err := os.WriteFile(p, []byte("cut sh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if Path() != "" {
		t.Fatal("a file cut short is used")
	}
	if err := Install(context.Background()); err != nil || Path() != p {
		t.Fatalf("%v, at %q", err, Path())
	}
}
