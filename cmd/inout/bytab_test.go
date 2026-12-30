package main

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
)

// asInOut has this test's program be inout itself.
const asInOut = "INOUT_TEST_AS_INOUT"

func TestMain(m *testing.M) {
	if os.Getenv(asInOut) != "" {
		os.Unsetenv(asInOut)
		main()
		return
	}
	os.Exit(m.Run())
}

// aPluginThatCarriesOn is in the InOut of home: it has Claude carry on at each
// stop, which plugin-hook tells the server of.
func aPluginThatCarriesOn(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".local/share/inout/plugins/till")
	for path, text := range map[string]string{
		filepath.Join(home, ".config/inout/plugins.json"): `{"till": {"source": "` + dir + `", "granted": ["claude.hooks"], "enabled": true}}`,
		filepath.Join(dir, plugin.ManifestFile): `schema = 1
id = "till"
name = "Till"
version = "0.1.0"
api = 1
permissions = ["claude.hooks"]
[run]
command = ["true"]
[[claudeHooks]]
event = "Stop"
command = ["./h.sh"]
`,
		filepath.Join(dir, "h.sh"): "#!/bin/sh\necho '{\"decision\":\"block\",\"reason\":\"count the till\"}'\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

// TestWhichCommandsGoByTheirTab: with HOME another InOut's than the tab's, what
// Claude's hooks and InOut's mod run still reach the tab's, and everything else
// sends it nothing.
func TestWhichCommandsGoByTheirTab(t *testing.T) {
	const prompt = `{"hook_event_name":"UserPromptSubmit","session_id":"s1","prompt":"hi","cwd":"/tmp"}`
	for name, c := range map[string]struct {
		args  []string
		stdin string
		goes  bool
	}{
		"hook":              {[]string{"hook"}, prompt, true},
		"usage":             {[]string{"usage"}, `{"session_id":"s1","rate_limits":{"five_hour":{"used_percentage":12,"resets_at":1900000000}}}`, true},
		"plugin-hook":       {[]string{"plugin-hook"}, `{"hook_event_name":"Stop","session_id":"s1"}`, true},
		"deliveries claim":  {[]string{"deliveries", "claim", "--session", "s1", "--plugin", "tally", "--token", "t", "d1"}, "", true},
		"tab new":           {[]string{"tab", "new", "--label", "Till"}, "", false},
		"look":              {[]string{"look", "stuck"}, "", false},
		"settings":          {[]string{"settings"}, "", false},
		"restart":           {[]string{"restart"}, "", false},
		"plugin off a name": {[]string{"plugin", "off", "tally"}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "io")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			ln, err := net.Listen("unix", filepath.Join(dir, "s"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ln.Close() })
			aPluginThatCarriesOn(t, filepath.Join(dir, "other"))
			sent := make(chan string, 10)
			go func() {
				for {
					nc, err := ln.Accept()
					if err != nil {
						return
					}
					nc.SetReadDeadline(time.Now().Add(10 * time.Second))
					b := make([]byte, 200)
					if n, _ := nc.Read(b); n > 0 {
						sent <- string(b[:n])
					}
					nc.Close()
				}
			}()
			// A hook only speaks for the Claude that ran it, so a shell by that
			// name runs each. The : keeps it there as the parent.
			sh, err := exec.LookPath("sh")
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(sh, append([]string{"-c", `"$0" "$@"; :`, os.Args[0]}, c.args...)...)
			cmd.Args[0] = "claude"
			cmd.Env = []string{asInOut + "=1", "PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(dir, "other"), "INOUT_TAB_ID=t1", "INOUT_SOCKET=" + filepath.Join(dir, "s")}
			cmd.Stdin = strings.NewReader(c.stdin)
			out, _ := cmd.CombinedOutput()
			select {
			case m := <-sent:
				if !c.goes {
					t.Fatalf("the tab's InOut was sent %q", m)
				}
			case <-time.After(300 * time.Millisecond):
				if c.goes {
					t.Fatalf("the tab's InOut was sent nothing:\n%s", out)
				}
			}
		})
	}
}
