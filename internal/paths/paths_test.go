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
		Roles():             "/tmp/c/roles",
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
		StepsSaid():         "/tmp/s/steps-said.json",
		Closed():            "/tmp/s/closed.json",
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

func writeState(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMoveOldReposFileMovesColoursFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	writeState(t, dir, map[string]string{"projects.json": `{"/x/repo": "#7dcfff"}`})
	if err := MoveOldReposFile(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(ReposFile())
	if err != nil || string(data) != `{"/x/repo": "#7dcfff"}` {
		t.Fatalf("repos.json = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "projects.json")); !os.IsNotExist(err) {
		t.Fatalf("projects.json is still there (stat err %v)", err)
	}
}

// The projects store has a name of its own: moving the old colours file
// leaves it alone, and a projects.json that isn't colours stays put.
func TestMoveOldReposFileLeavesProjectsStore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	store := `[{"id":"ab-642","name":"AB-642","created":1}]`
	writeState(t, dir, map[string]string{"projects.json": `{"/x": "#fff"}`, "work.json": store})
	if err := MoveOldReposFile(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(ProjectsFile()); err != nil || string(data) != store {
		t.Fatalf("the projects store is %q, %v", data, err)
	}
	if data, err := os.ReadFile(ReposFile()); err != nil || string(data) != `{"/x": "#fff"}` {
		t.Fatalf("repos.json is %q, %v", data, err)
	}

	other := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", other)
	writeState(t, other, map[string]string{"projects.json": "[]"})
	if err := MoveOldReposFile(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ReposFile()); !os.IsNotExist(err) {
		t.Fatalf("a projects.json that isn't colours was moved (stat err %v)", err)
	}
}

func TestMoveOldReposFileNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	writeState(t, dir, map[string]string{"projects.json": `{"/x": "#fff"}`, "repos.json": "r"})
	if err := MoveOldReposFile(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(ReposFile())
	if string(data) != "r" {
		t.Fatalf("repos.json overwritten: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "projects.json")); err != nil {
		t.Fatalf("projects.json should stay when repos.json exists: %v", err)
	}
}

func TestMoveOldReposFileNothingThere(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	if err := MoveOldReposFile(); err != nil {
		t.Fatal(err)
	}
}

func TestMoveOldReposFileReportsRenameError(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	writeState(t, dir, map[string]string{"projects.json": `{"/x": "#fff"}`})
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	if err := MoveOldReposFile(); err == nil {
		t.Fatal("expected the rename error")
	}
}

func TestProjectPaths(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", "/tmp/s")
	if ProjectsFile() != "/tmp/s/work.json" || Projects() != "/tmp/s/projects" || ProjectDir("a") != "/tmp/s/projects/a" {
		t.Errorf("%q %q %q", ProjectsFile(), Projects(), ProjectDir("a"))
	}
}

// Notes go in InOut's own folder, a repo's own folder for each, and in the
// repo only when they already do. The notes plugin finds the same folder.
func TestNotes(t *testing.T) {
	at, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(at, "state")
	t.Setenv("INOUT_STATE_DIR", state)
	one, two, old, link := filepath.Join(at, "a", "till"), filepath.Join(at, "b", "till"), filepath.Join(at, "old"), filepath.Join(at, "link")
	inOld := filepath.Join(old, ".nvim", "fterm", "notes")
	for _, dir := range []string{one, two, inOld} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(one, link); err != nil {
		t.Fatal(err)
	}
	if got := Notes(old); got != inOld {
		t.Errorf("a repo with notes in it: %s", got)
	}
	if got := Notes(one); filepath.Dir(got) != filepath.Join(state, "tab-notes") || got == Notes(two) || got != Notes(link) {
		t.Errorf("%s, %s and by a link %s", got, Notes(two), Notes(link))
	}
	for _, repo := range []string{one, two, old, link} {
		if got := NotesFrom(PluginData("notes"), repo); got != Notes(repo) {
			t.Errorf("the plugin looks in %s, not %s", got, Notes(repo))
		}
	}

	// Once a repo's notes are here they stay, whatever turns up in the repo.
	here := Notes(one)
	for _, dir := range []string{here, filepath.Join(one, ".nvim", "fterm", "notes")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got := Notes(one); got != here {
		t.Errorf("moved from %s to %s", here, got)
	}
	// Notes in a repo stay there while that folder is away.
	for _, repo := range []string{old, one} {
		if err := KeepNotes(repo); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(filepath.Join(old, ".nvim"), filepath.Join(at, "away")); err != nil {
		t.Fatal(err)
	}
	if got, plugin := Notes(old), NotesFrom(PluginData("notes"), old); got != inOld || plugin != inOld {
		t.Errorf("with its folder away: %s, and the plugin %s", got, plugin)
	}
	if got := Notes(one); got != here {
		t.Errorf("one with its notes here moved to %s", got)
	}
	// A repo on a disk that isn't there may have notes, so none start here.
	gone := filepath.Join(at, "gone")
	if got := Notes(gone); got != filepath.Join(gone, ".nvim", "fterm", "notes") {
		t.Errorf("a repo that isn't there: %s", got)
	}
}
