package cli

import (
	"strings"
	"testing"
)

func TestHoldersSaysWhichProgramHoldsEachTab(t *testing.T) {
	ps := strings.Join([]string{
		"  12 /b/inout hold --id aa --cols 80 --rows 24 --cwd /x y --server-socket /c/inout.sock -- claude --name=T",
		" 345 /my state/bin/inout-hold-0a1b hold --id bb --cols 80 --rows 24 --cwd / --server-socket /c/inout.sock -- zsh",
		"  46 /b/inout hold --id cc --cols 80 --rows 24 --cwd / --server-socket /other/inout.sock -- zsh",
		"  47 /b/inout server",
		"  48 claude tell me what inout hold --id does",
	}, "\n")
	var b strings.Builder
	printHolders(&b, ps, "/c/inout.sock")
	want := "TAB  PROCESS  HELD BY\naa   12       inout itself\nbb   345      the small holder, inout-hold-0a1b\n"
	if b.String() != want {
		t.Fatalf("got\n%s", b.String())
	}
}
