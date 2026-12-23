package testprocs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// outside are the programs that reach what belongs to whoever runs the
// tests: their clipboard, notifications, browser, Claude and editor. A test that
// means to run one puts its own first on PATH.
var outside = []string{"pbcopy", "pbpaste", "wl-copy", "wl-paste", "xclip", "xsel", "osascript", "notify-send", "open", "xdg-open", "claude", "nvim", "vim", "vi", "nano"}

// keepIn has the run, and all it starts, use a home of its own in dir, and
// stand-ins for outside, which note that they were run and fail.
func keepIn(dir string) error {
	// Go finds its caches from the home folder: a test that builds
	// something would fetch and build everything again.
	if out, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE", "GOPATH", "GOENV").Output(); err == nil {
		was := map[string]string{}
		if err := json.Unmarshal(out, &was); err != nil {
			return err
		}
		for k, v := range was {
			os.Setenv(k, v)
		}
	}
	home, bin := filepath.Join(dir, "home"), filepath.Join(dir, "outside")
	for _, d := range []string{home, bin} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	// macOS has a login shell put the system's folders first on PATH, so the
	// stand-ins go back in front. With no .zshrc, zsh asks a new user what to
	// put in it.
	front := []byte("PATH='" + bin + "':\"$PATH\"\n")
	for name, text := range map[string][]byte{".zshrc": nil, ".zprofile": front, ".profile": front, ".bash_profile": front} {
		if err := os.WriteFile(filepath.Join(home, name), text, 0o600); err != nil {
			return err
		}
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
	for _, kv := range os.Environ() { // a tab's own: its session, its Claude's plugins and settings
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "CLAUDE") || strings.HasPrefix(k, "FLOATTERM_") {
			os.Unsetenv(k)
		}
	}
	for _, k := range []string{"VISUAL", "EDITOR", "GIT_EDITOR", "INOUT_EDITOR", "NVIM", "ZDOTDIR", "INOUT_STATE_DIR", "INOUT_CONFIG_DIR", "INOUT_SOCKET", "INOUT_TAB_ID", "INOUT_DECISIONS_DIR",
		"INOUT_INSTRUCTIONS_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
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
	return lines(b)
}

func lines(b []byte) []string {
	if b = bytes.TrimSpace(b); len(b) == 0 {
		return nil
	}
	return strings.Split(string(b), "\n")
}

// sayReached fails a run whose tests reached outside.
func sayReached(lines []string, code int) int {
	if len(lines) == 0 {
		return code
	}
	fmt.Printf("FAIL: these tests reach outside themselves: without testprocs' stand-ins they would have run, on the machine of whoever runs them:\n  %s\n",
		strings.Join(lines, "\n  "))
	return max(code, 1)
}
