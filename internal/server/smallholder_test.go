package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
)

// A small holder that doesn't run costs nobody a tab: inout holds it, and its
// program is started once.
func TestASmallHolderThatDoesntRun(t *testing.T) {
	dir := setup(t)
	bad := filepath.Join(dir, "bad")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\necho tried >>"+dir+"/tried\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	was := smallHolder
	smallHolder = func(string, string) string { return bad }
	t.Cleanup(func() { smallHolder = was })
	if err := SpawnHolder("small", []string{"sh", "-c", "echo ran >>" + dir + "/ran; exec cat"}, dir, 80, 24); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"tried", "ran"} {
		eventually(t, busy, file+" once", func() bool {
			b, _ := os.ReadFile(filepath.Join(dir, file))
			return strings.Count(string(b), "\n") == 1
		})
	}
	if !exists(paths.HolderSocket("small")) {
		t.Fatal("no holder is there")
	}
}

// INOUT_BIN can be another build, whose own holder is the one to use.
func TestAnotherBuildsHolderIsItsOwn(t *testing.T) {
	if got := smallHolder("/other/inout", "/this/inout"); got != "" {
		t.Fatalf("it would start %s", got)
	}
}
