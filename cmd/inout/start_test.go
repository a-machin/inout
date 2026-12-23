package main

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// mostAtStart is the most memory one of our packages may set up before main,
// in bytes.
const mostAtStart = 128 << 10

// A holder runs for each tab and a hook at each thing a Claude does, and all
// of them set up every package of the program first. So what only some
// commands need, such as patterns, is made when it's first used.
func TestLittleIsSetUpAtStart(t *testing.T) {
	// This test's own program has the same packages in it.
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "GODEBUG=inittrace=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ours := regexp.MustCompile(`(?m)^init (github\.com/AaronMachin/inout/\S+) .* (\d+) bytes, (\d+) allocs$`).FindAllStringSubmatch(string(out), -1)
	if len(ours) == 0 || !strings.Contains(string(out), "inout/internal/server ") {
		t.Fatalf("no packages of ours in\n%s", out)
	}
	for _, m := range ours {
		if n, _ := strconv.Atoi(m[2]); n > mostAtStart {
			t.Errorf("%s sets up %d bytes in %s allocations before main, over %d", m[1], n, m[3], mostAtStart)
		}
	}
}
