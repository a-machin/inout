package draftedit

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func value(env []string, k string) string {
	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, k+"=") })
	if i < 0 {
		return ""
	}
	return strings.TrimPrefix(env[i], k+"=")
}

func TestEnvStandsInForTheEditor(t *testing.T) {
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	claude := []string{"claude", "--resume", "x"}
	in := func(name string) string { return filepath.Join(state, "editor", name) }
	for _, c := range []struct {
		base         []string
		visual, real string
	}{
		{[]string{"VISUAL=/opt/bin/code --wait", "EDITOR=vi"}, in("code") + " --wait", "/opt/bin/code"},
		{[]string{"EDITOR=nvim"}, in("nvim"), "nvim"},
		// InOut started inside one of its own tabs.
		{[]string{"VISUAL=/other/editor/nvim -f", "INOUT_EDITOR=/bin/nvim"}, in("nvim") + " -f", "/bin/nvim"},
	} {
		got, ok := Env(c.base, claude, "/bin/inout")
		if !ok || value(got, "VISUAL") != c.visual || value(got, EditorEnv) != c.real {
			t.Errorf("%q: %q, %v", c.base, got, ok)
		}
	}

	// With none set, what Claude would have picked.
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	os.WriteFile(filepath.Join(bin, "vi"), []byte("#!/bin/sh\n"), 0o755)
	if got, _ := Env(nil, claude, "/bin/inout"); value(got, "VISUAL") != in("vi") || value(got, EditorEnv) != "vi" {
		t.Errorf("only vi: %q", got)
	}
	os.WriteFile(filepath.Join(bin, "code"), []byte("#!/bin/sh\n"), 0o755)
	if got, _ := Env(nil, claude, "/bin/inout"); value(got, "VISUAL") != in("code")+" -w" || value(got, EditorEnv) != "code" {
		t.Errorf("with code: %q", got)
	}
}

func TestEnvLeavesTheRestAlone(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	for name, c := range map[string]struct{ base, argv []string }{
		"a shell":         {[]string{"VISUAL=nvim", "A=1"}, []string{"zsh"}},
		"a quoted editor": {[]string{"VISUAL='/a b/ed' -w", "A=1"}, []string{"claude"}},
	} {
		got, ok := Env(c.base, c.argv, "/bin/inout")
		if ok || value(got, "VISUAL") != value(c.base, "VISUAL") || value(got, "A") != "1" || value(got, EditorEnv) != "" {
			t.Errorf("%s: %q, %v", name, got, ok)
		}
	}
	// A shell in a Claude's tab's environment gets the user's editor back.
	got, _ := Env([]string{"VISUAL=/s/editor/code -w", "INOUT_EDITOR=code"}, []string{"zsh"}, "/bin/inout")
	if value(got, "VISUAL") != "code -w" || value(got, EditorEnv) != "" {
		t.Errorf("a shell: %q", got)
	}
}

// With InOut gone from where it was, the script still opens the editor.
func TestScriptWithoutInOut(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	real := filepath.Join(dir, "ed")
	os.WriteFile(real, []byte("#!/bin/sh\necho \"edited $*\"\n"), 0o755)
	env, ok := Env([]string{"VISUAL=" + real, "PATH=/bin:/usr/bin"}, []string{"claude"}, filepath.Join(dir, "it's gone"))
	if !ok {
		t.Fatal("not set up")
	}
	cmd := exec.Command(value(env, "VISUAL"), "+1", "a file")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "edited +1 a file\n" {
		t.Fatalf("%q, %v", out, err)
	}
}
