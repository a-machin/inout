package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeExe(t *testing.T, path, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// noSystemClaude keeps the machine's own claude out of findClaudeBinary.
func noSystemClaude(t *testing.T) {
	t.Helper()
	old := systemClaudeDirs
	systemClaudeDirs = []string{t.TempDir()}
	t.Cleanup(func() { systemClaudeDirs = old })
}

func TestFindClaudeBinary(t *testing.T) {
	noSystemClaude(t)
	home := t.TempDir()
	onPath := t.TempDir()
	get := func(path string) func(string) string { return envOf(map[string]string{"PATH": path}) }

	if _, err := findClaudeBinary(get(t.TempDir()), home); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("nowhere: got %v", err)
	}
	// A file that isn't executable is skipped.
	os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755)
	os.WriteFile(filepath.Join(home, ".local", "bin", "claude"), []byte("x"), 0o644)
	if _, err := findClaudeBinary(get(t.TempDir()), home); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("non-executable: got %v", err)
	}
	os.Remove(filepath.Join(home, ".local", "bin", "claude"))
	writeExe(t, filepath.Join(home, ".local", "bin", "claude"), "#!/bin/sh\n")
	got, err := findClaudeBinary(get(t.TempDir()), home)
	if err != nil || got != filepath.Join(home, ".local", "bin", "claude") {
		t.Errorf("home fallback: got %q, %v", got, err)
	}
	writeExe(t, filepath.Join(onPath, "claude"), "#!/bin/sh\n")
	got, err = findClaudeBinary(get(onPath), home)
	if err != nil || got != filepath.Join(onPath, "claude") {
		t.Errorf("on PATH: got %q, %v", got, err)
	}
}

func TestPathAdvice(t *testing.T) {
	for _, c := range []struct {
		path, shell string
		needed      bool
		rc          string
	}{
		{"/usr/bin:/home/a/.local/bin", "/bin/zsh", false, ""},
		{"/usr/bin:/home/a/.local/bin/", "/bin/zsh", false, ""},
		{"/usr/bin:$HOME/.local/bin", "/bin/zsh", false, ""},
		{"/usr/bin:~/.local/bin", "/bin/zsh", false, ""},
		{"/usr/bin", "/bin/zsh", true, "/home/a/.zshrc"},
		{"/usr/bin", "/bin/bash", true, "/home/a/.bashrc"},
		{"/usr/bin", "/bin/fish", true, "/home/a/.profile"},
	} {
		needed, rc, line := pathAdvice(c.path, "/home/a", c.shell)
		if needed != c.needed || rc != c.rc || (needed && line != `export PATH="$HOME/.local/bin:$PATH"`) {
			t.Errorf("%s %s: got %v %q %q", c.path, c.shell, needed, rc, line)
		}
	}
}

// setupRig is a temp HOME with the fake claude from newClaudeSetup.
type setupRig struct {
	*claudeSetup
	home string
	env  setupEnv
	asks []string
}

func newSetupRig(t *testing.T) *setupRig {
	t.Helper()
	noSystemClaude(t)
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("INOUT_TAB_ID", "")
	s := newClaudeSetup(t, nil)
	r := &setupRig{claudeSetup: s, home: filepath.Join(s.dir, "home")}
	os.MkdirAll(r.home, 0o755)
	bin := filepath.Join(s.dir, "bin")
	getenv := envOf(map[string]string{
		"CLAUDE_SETTINGS_FILE": s.settings,
		"HOME":                 r.home,
		"PATH":                 bin + ":/usr/bin:/bin",
		"SHELL":                "/bin/bash",
	})
	r.env = setupEnv{
		getenv:    getenv,
		home:      r.home,
		goos:      "linux",
		exe:       testInout,
		stateDir:  t.TempDir(),
		ask:       func(q string) bool { r.asks = append(r.asks, q); return true },
		fcList:    func() (string, error) { return "DejaVu Sans\n", nil },
		osRelease: "ID=bazzite\n",
		exists:    func(string) bool { return false },
		lookPath:  func(string) (string, error) { return "/usr/bin/x", nil },
	}
	return r
}

func (r *setupRig) run(t *testing.T) (string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := runSetup(r.env, &out, &errOut)
	if errOut.Len() > 0 {
		t.Logf("stderr: %s", errOut.String())
	}
	return out.String(), code
}

func TestRunSetupFresh(t *testing.T) {
	r := newSetupRig(t)
	out, code := r.run(t)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for _, want := range []string{
		"Added inout hook for SessionStart.",
		"Registered the inout MCP server.",
		"Updates: off, ",
		"rpm-ostree install google-noto-color-emoji-fonts",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	rc, _ := os.ReadFile(filepath.Join(r.home, ".bashrc"))
	if got := strings.Count(string(rc), `export PATH="$HOME/.local/bin:$PATH"`); got != 1 {
		t.Errorf(".bashrc has the line %d times:\n%s", got, rc)
	}
	if strings.Contains(out, "Everything was already set up") {
		t.Error("said nothing changed")
	}
}

func TestRunSetupTwiceChangesNothing(t *testing.T) {
	r := newSetupRig(t)
	r.run(t)
	out, code := r.run(t)
	if code != 0 || !strings.Contains(out, "Everything was already set up") {
		t.Errorf("exit %d\n%s", code, out)
	}
	rc, _ := os.ReadFile(filepath.Join(r.home, ".bashrc"))
	if got := strings.Count(string(rc), ".local/bin"); got != 1 {
		t.Errorf(".bashrc has the line %d times", got)
	}
	if len(r.asks) != 1 {
		t.Errorf("asked %d times: %v", len(r.asks), r.asks)
	}
}

func TestRunSetupWithoutAskOnlySaysSo(t *testing.T) {
	r := newSetupRig(t)
	r.env.ask = nil
	out, _ := r.run(t)
	if _, err := os.Stat(filepath.Join(r.home, ".bashrc")); err == nil {
		t.Error("wrote .bashrc with no one to ask")
	}
	if !strings.Contains(out, `Add this to ~/.bashrc: export PATH=`) {
		t.Errorf("output:\n%s", out)
	}
}

func TestRunSetupNoClaude(t *testing.T) {
	r := newSetupRig(t)
	empty := t.TempDir()
	r.env.getenv = envOf(map[string]string{
		"CLAUDE_SETTINGS_FILE": r.settings, "HOME": r.home, "PATH": empty, "SHELL": "/bin/bash",
	})
	out, code := r.run(t)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(out, "curl -fsSL https://claude.ai/install.sh | bash") {
		t.Errorf("no install command:\n%s", out)
	}
	if rc, _ := os.ReadFile(filepath.Join(r.home, ".bashrc")); !strings.Contains(string(rc), ".local/bin") {
		t.Error("skipped the PATH step")
	}
}

func TestRunSetupInSandbox(t *testing.T) {
	r := newSetupRig(t)
	r.env.exists = func(p string) bool { return p == "/.flatpak-info" }
	out, _ := r.run(t)
	if first := strings.SplitN(out, "\n", 2)[0]; !strings.Contains(first, "inside flatpak") {
		t.Errorf("first line: %q", first)
	}
}

func TestRunSetupWritesTheEmojiFontWhenAsked(t *testing.T) {
	r := newSetupRig(t)
	r.env.fcList = func() (string, error) { return "Noto Color Emoji\n", nil }
	cached := 0
	r.env.fcCache = func() error { cached++; return nil }
	r.env.exists = func(p string) bool { _, err := os.Stat(p); return err == nil }
	out, _ := r.run(t)
	conf := filepath.Join(r.home, ".config", "fontconfig", "conf.d", "60-inout-color-emoji.conf")
	if _, err := os.Stat(conf); err != nil {
		t.Fatalf("no font file:\n%s", out)
	}
	if cached != 1 || !strings.Contains(out, "Quit Warp completely") {
		t.Errorf("cache rebuilt %d times:\n%s", cached, out)
	}
	// Without ask it only says so.
	os.Remove(conf)
	r.env.ask = nil
	out, _ = r.run(t)
	if _, err := os.Stat(conf); err == nil || !strings.Contains(out, "could write") {
		t.Errorf("wrote with no ask, or said nothing:\n%s", out)
	}
}

func TestRunSetupNotOnMac(t *testing.T) {
	r := newSetupRig(t)
	r.env.goos = "darwin"
	r.env.fcList = func() (string, error) { t.Error("checked fonts on a Mac"); return "", nil }
	out, _ := r.run(t)
	if strings.Contains(out, "Copying") {
		t.Errorf("copying step on a Mac:\n%s", out)
	}
}
