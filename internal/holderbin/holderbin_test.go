package holderbin

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/AaronMachin/inout/internal/version"
)

// carry has this build carry script as its small holder.
func carry(t *testing.T, script string) {
	t.Helper()
	was := carried
	carried, what = fstest.MapFS{inHere: {Data: []byte(script)}}, sync.OnceValue(readWhat)
	installed.Store(nil)
	t.Cleanup(func() { carried, what = was, sync.OnceValue(readWhat); installed.Store(nil) })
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
	if err := Install(); err != nil || Installed() != "" {
		t.Fatalf("%v, path %q", err, Installed())
	}
	if _, err := os.Stat(dir()); !os.IsNotExist(err) {
		t.Fatalf("it made its folder: %v", err)
	}
}

func TestInstall(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	carry(t, says(version.Version))
	if Installed() != "" {
		t.Fatal("it's there before it's been tried")
	}
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	first := Installed()
	if first == "" {
		t.Fatal("it isn't there")
	}
	if info, err := os.Stat(first); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("%v, %v", info.Mode(), err)
	}

	// Another build has a file of its own, and the old one goes.
	carry(t, says(version.Version)+"# newer\n")
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if got := names(t); Installed() == first || len(got) != 1 || got[0] != filepath.Base(Installed()) {
		t.Fatalf("%q, at %s", got, Installed())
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
		if err := Install(); err == nil || Installed() != "" || len(names(t)) != 0 {
			t.Errorf("%s: %v, at %q with %q", name, err, Installed(), names(t))
		}
	}
}

// A power cut can leave a file of the right length with something else in it.
func TestADamagedFileIsWrittenAgain(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	carry(t, says(version.Version))
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	p := Installed()
	if Usable() != p || !InPlace() {
		t.Fatalf("a good one isn't used: %q", Usable())
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("x", len(says(version.Version)))), 0o700); err != nil {
		t.Fatal(err)
	}
	if Usable() != "" || InPlace() {
		t.Fatal("a damaged file is used")
	}
	if err := Install(); err != nil || Usable() != p {
		t.Fatalf("%v, at %q", err, Usable())
	}
	Discard(p)
	if Installed() != "" || Usable() != "" {
		t.Fatal("it's used after it was discarded")
	}
}

// A server waits 5 s for a tab being reloaded, so looking for the small holder
// then doesn't run it.
func TestLookingForItDoesntRunIt(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	ran := filepath.Join(t.TempDir(), "ran")
	carry(t, "#!/bin/sh\necho x >>"+ran+"\necho "+version.Version+"\n")
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ran); err != nil {
		t.Fatalf("it wasn't tried before it was put in place: %v", err)
	}
	if Usable() == "" || !InPlace() {
		t.Fatal("it isn't there")
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Fatalf("it was run: %v", err)
	}
}
