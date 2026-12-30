package claudewire

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// aThrowaway makes this program a throwaway's, by its own path or, with
// byEnv, only by the state folder it's given.
func aThrowaway(t *testing.T, byEnv bool) (dir, exe string) {
	t.Helper()
	dir = t.TempDir()
	for _, d := range []string{"b", "h", "s"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ThrowawayMark), []byte(dir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exe = filepath.Join(dir, "b", "inout")
	t.Setenv("INOUT_CONFIG_DIR", "")
	t.Setenv("INOUT_STATE_DIR", "")
	if byEnv {
		t.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "s"))
		return dir, exe
	}
	was := executable
	executable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { executable = was })
	return dir, exe
}

// TestAThrowawayLeavesTheUsersClaudeAlone: a made-up user's settings and MCP
// server, which a throwaway run with their home would otherwise take over.
func TestAThrowawayLeavesTheUsersClaudeAlone(t *testing.T) {
	for _, byEnv := range []bool{false, true} {
		for name, write := range map[string]func(r *rig, exe string) error{
			"repair": func(r *rig, exe string) error { _, err := Repair(exe, r.env, r.home); return err },
			"hooks in": func(r *rig, exe string) error {
				_, err := UpdateSettings(r.settings, `"`+exe+`" hook`, false, true)
				return err
			},
			"hooks out": func(r *rig, exe string) error {
				_, err := UpdateSettings(r.settings, `"`+exe+`" hook`, true, true)
				return err
			},
			"server in": func(r *rig, exe string) error {
				_, err := RegisterMCP(filepath.Join(r.home, "bin", "claude"), exe, false, io.Discard, DefaultWait)
				return err
			},
			"server out": func(r *rig, exe string) error {
				_, err := RegisterMCP(filepath.Join(r.home, "bin", "claude"), exe, true, io.Discard, DefaultWait)
				return err
			},
		} {
			_, exe := aThrowaway(t, byEnv)
			before := hooksJSON(`"/gone/inout" hook`)
			r := newRig(t, before, "/gone/inout")
			t.Setenv("HOME", r.home)
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			if err := write(r, exe); err == nil {
				t.Errorf("%s, by env %v: not refused", name, byEnv)
			}
			if b, _ := os.ReadFile(r.settings); string(b) != before {
				t.Errorf("%s, by env %v: the settings changed", name, byEnv)
			}
			if b, err := os.ReadFile(r.log); err == nil {
				t.Errorf("%s, by env %v: claude was told %s", name, byEnv, b)
			}
		}
	}
}

func TestAThrowawaySetsUpClaudeInItsOwnHome(t *testing.T) {
	dir, exe := aThrowaway(t, false)
	own := filepath.Join(dir, "h", ".claude", "settings.json")
	if lines, err := UpdateSettings(own, `"`+exe+`" hook`, false, true); err != nil || len(lines) == 0 {
		t.Fatalf("its own settings: %q, %v", lines, err)
	}
	r := newRig(t, "{}", "")
	t.Setenv("HOME", filepath.Join(dir, "h"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if changed, err := RegisterMCP(filepath.Join(r.home, "bin", "claude"), exe, false, io.Discard, DefaultWait); err != nil || !changed {
		t.Fatalf("its own server: %v, %v", changed, err)
	}
	// A link from its home to the user's own folder leads outside it.
	link := filepath.Join(dir, "h", "linked")
	if err := os.Symlink(r.home, link); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateSettings(filepath.Join(link, "settings.json"), `"`+exe+`" hook`, false, true); err == nil {
		t.Error("the user's settings were changed through a link")
	}
}
