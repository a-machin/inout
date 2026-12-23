package testprocs

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// outside are the programs that reach what belongs to whoever runs the
// tests: their clipboard, notifications, browser and Claude. A test that
// means to run one puts its own first on PATH.
var outside = []string{"pbcopy", "pbpaste", "wl-copy", "wl-paste", "xclip", "xsel", "osascript", "notify-send", "open", "xdg-open", "claude"}

// keepIn has the run, and all it starts, use a home of its own in dir, and
// stand-ins for outside, which note that they were run and fail.
func keepIn(dir string) error {
	// Go finds its caches from the home folder: a test that builds
	// something would fetch and build everything again.
	if out, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE", "GOPATH").Output(); err == nil {
		was := map[string]string{}
		if json.Unmarshal(out, &was) == nil {
			for k, v := range was {
				os.Setenv(k, v)
			}
		}
	}
	home, bin := filepath.Join(dir, "home"), filepath.Join(dir, "outside")
	for _, d := range []string{home, bin} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	// Without one, zsh asks a new user what to put in it.
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0o600); err != nil {
		return err
	}
	script := "#!/bin/sh\necho \"${0##*/} $*\" >> '" + reachedFile(dir) + "'\nexit 1\n"
	for _, name := range outside {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			return err
		}
	}
	os.Setenv("HOME", home)
	os.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	os.Setenv("DBUS_SESSION_BUS_ADDRESS", "disabled:") // notifications on Linux
	// With none of these InOut's folders, and Claude's, are in the home folder.
	for _, k := range []string{"INOUT_STATE_DIR", "INOUT_CONFIG_DIR", "INOUT_SOCKET", "INOUT_TAB_ID", "INOUT_DECISIONS_DIR",
		"INOUT_INSTRUCTIONS_HOME", "FLOATTERM_TAB_ID", "CLAUDE_CONFIG_DIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
		os.Unsetenv(k)
	}
	return nil
}

func reachedFile(dir string) string { return filepath.Join(dir, "reached") }

// reached is what keepIn's stand-ins were run with, a line for each time.
func reached(dir string) []string {
	b, err := os.ReadFile(reachedFile(dir))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// sayReached fails a run whose tests reached outside.
func sayReached(dir string, code int) int {
	lines := reached(dir)
	if len(lines) == 0 {
		return code
	}
	fmt.Printf("FAIL: these tests reach outside themselves: without testprocs' stand-ins they would have run, on the machine of whoever runs them:\n  %s\n",
		strings.Join(lines, "\n  "))
	return max(code, 1)
}
