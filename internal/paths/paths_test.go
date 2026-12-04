package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathsHonourEnv(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", "/tmp/c")
	t.Setenv("INOUT_STATE_DIR", "/tmp/s")
	want := map[string]string{
		ConfigDir():         "/tmp/c",
		StateDir():          "/tmp/s",
		Socket():            "/tmp/c/inout.sock",
		Settings():          "/tmp/c/settings.json",
		Tabs():              "/tmp/s/tabs.json",
		ServerLog():         "/tmp/s/server.log",
		AppLog():            "/tmp/s/app.log",
		HolderSocket("ab"):  filepath.Join("/tmp/s/holders", "ab.sock"),
		HolderExit("ab"):    filepath.Join("/tmp/s/holders", "ab.exit"),
		HolderLog("ab"):     filepath.Join("/tmp/s/holders", "ab.log"),
		Plugins():           "/tmp/s/plugins",
		PluginDir("tally"):  "/tmp/s/plugins/tally",
		PluginData("tally"): "/tmp/s/plugin-data/tally",
		PluginLog("tally"):  "/tmp/s/plugin-tally.log",
		PluginsFile():       "/tmp/c/plugins.json",
		PluginsLock():       "/tmp/c/plugins.lock",
		Notifications():     "/tmp/s/notifications.json",
	}
	for got, exp := range want {
		if got != exp {
			t.Errorf("got %q want %q", got, exp)
		}
	}
}

func TestPathsDefaults(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", "")
	t.Setenv("INOUT_STATE_DIR", "")
	t.Setenv("HOME", "/home/x")
	if ConfigDir() != "/home/x/.config/inout" {
		t.Errorf("config %q", ConfigDir())
	}
	if StateDir() != "/home/x/.local/share/inout" {
		t.Errorf("state %q", StateDir())
	}
}

func TestReposFileMovesOldProjectsFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	old := filepath.Join(dir, "projects.json")
	if err := os.WriteFile(old, []byte(`{"/x/repo": "#7dcfff"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ReposFile()
	if got != filepath.Join(dir, "repos.json") {
		t.Fatalf("ReposFile() = %q", got)
	}
	data, err := os.ReadFile(got)
	if err != nil || string(data) != `{"/x/repo": "#7dcfff"}` {
		t.Fatalf("repos.json = %q, %v", data, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("projects.json is still there (stat err %v)", err)
	}
}

func TestReposFileKeepsExistingReposFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	for name, body := range map[string]string{"projects.json": "p", "repos.json": "r"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(ReposFile())
	if string(data) != "r" {
		t.Fatalf("repos.json overwritten: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "projects.json")); err != nil {
		t.Fatalf("projects.json should stay when repos.json exists: %v", err)
	}
}
