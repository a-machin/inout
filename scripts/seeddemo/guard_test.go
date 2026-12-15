package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardRefuses(t *testing.T) {
	home := "/Users/someone"
	fine := map[string]string{
		"INOUT_STATE_DIR":     "/private/tmp/inout-redesign/0B/state",
		"INOUT_CONFIG_DIR":    "/private/tmp/inout-redesign/0B/config",
		"INOUT_DECISIONS_DIR": "/private/tmp/inout-redesign/0B/decisions",
	}
	with := func(k, v string) map[string]string {
		env := map[string]string{}
		for key, val := range fine {
			env[key] = val
		}
		env[k] = v
		return env
	}
	cases := []struct {
		name string
		env  map[string]string
		want string // part of the error, "" when it should pass
	}{
		{"all fine", fine, ""},
		{"no state dir", with("INOUT_STATE_DIR", ""), "INOUT_STATE_DIR"},
		{"no config dir", with("INOUT_CONFIG_DIR", ""), "INOUT_CONFIG_DIR"},
		{"no decisions dir", with("INOUT_DECISIONS_DIR", ""), "INOUT_DECISIONS_DIR"},
		{"socket set", with("INOUT_SOCKET", "/Users/someone/.config/inout/inout.sock"), "INOUT_SOCKET"},
		{"state is the real one", with("INOUT_STATE_DIR", home+"/.local/share/inout"), "INOUT_STATE_DIR"},
		{"state under the real one", with("INOUT_STATE_DIR", home+"/.local/share/inout/x"), "INOUT_STATE_DIR"},
		{"config under the real one", with("INOUT_CONFIG_DIR", home+"/.config/inout/sub"), "INOUT_CONFIG_DIR"},
		{"decisions under ~/.claude", with("INOUT_DECISIONS_DIR", home+"/.claude/decisions"), "INOUT_DECISIONS_DIR"},
		{"decisions is home", with("INOUT_DECISIONS_DIR", home), "INOUT_DECISIONS_DIR"},
		{"decisions above home", with("INOUT_DECISIONS_DIR", "/Users"), "INOUT_DECISIONS_DIR"},
		{"state not cleaned", with("INOUT_STATE_DIR", home+"/x/../.local/share/inout"), "INOUT_STATE_DIR"},
		{"a name that only starts the same is fine", with("INOUT_STATE_DIR", home+"/.local/share/inout-throwaway"), ""},
		{"relative state dir", with("INOUT_STATE_DIR", "state"), "INOUT_STATE_DIR"},
	}
	if foldCase {
		cases = append(cases, []struct {
			name string
			env  map[string]string
			want string
		}{
			{"decisions under ~/.Claude", with("INOUT_DECISIONS_DIR", home+"/.Claude/decisions"), "INOUT_DECISIONS_DIR"},
			{"state in another case", with("INOUT_STATE_DIR", home+"/.LOCAL/Share/InOut"), "INOUT_STATE_DIR"},
			{"decisions is home in another case", with("INOUT_DECISIONS_DIR", "/users/SOMEONE"), "INOUT_DECISIONS_DIR"},
		}...)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := guard(func(k string) string { return c.env[k] }, home)
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && err == nil:
				t.Fatalf("passed, want a refusal naming %s", c.want)
			case c.want != "" && !strings.Contains(err.Error(), c.want):
				t.Fatalf("refused with %q, want it to name %s", err, c.want)
			}
		})
	}
}

// A folder that exists and is A's under another spelling is refused by
// asking the disk, whatever the names look like.
func TestGuardRefusesTheSameFolderSpeltDifferently(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	upper := filepath.Join(home, ".CLAUDE")
	if _, err := os.Stat(upper); err != nil {
		t.Skip("this disk tells file names apart by case")
	}
	if !sameAncestor(filepath.Join(upper, "decisions"), filepath.Join(home, ".claude")) {
		t.Fatal("sameAncestor didn't find .CLAUDE is .claude")
	}
	env := map[string]string{
		"INOUT_STATE_DIR":     filepath.Join(t.TempDir(), "state"),
		"INOUT_CONFIG_DIR":    filepath.Join(t.TempDir(), "config"),
		"INOUT_DECISIONS_DIR": filepath.Join(upper, "decisions"),
	}
	err := guard(func(k string) string { return env[k] }, home)
	if err == nil || !strings.Contains(err.Error(), "INOUT_DECISIONS_DIR") {
		t.Fatalf("guard = %v, want a refusal naming INOUT_DECISIONS_DIR", err)
	}
}
