// Package paths resolves where InOut keeps its settings, socket and state.
package paths

import (
	"os"
	"path/filepath"
)

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

// ConfigDir is INOUT_CONFIG_DIR, or ~/.config/inout.
func ConfigDir() string {
	if d := os.Getenv("INOUT_CONFIG_DIR"); d != "" {
		return d
	}
	return filepath.Join(home(), ".config", "inout")
}

// StateDir is INOUT_STATE_DIR, or ~/.local/share/inout.
func StateDir() string {
	if d := os.Getenv("INOUT_STATE_DIR"); d != "" {
		return d
	}
	return filepath.Join(home(), ".local", "share", "inout")
}

func Socket() string   { return filepath.Join(ConfigDir(), "inout.sock") }
func Settings() string { return filepath.Join(ConfigDir(), "settings.json") }

// ReposFile is each git root's colour. It used to be projects.json: the
// first call renames that file if repos.json is not there yet.
func ReposFile() string {
	repos := filepath.Join(StateDir(), "repos.json")
	if _, err := os.Stat(repos); os.IsNotExist(err) {
		_ = os.Rename(filepath.Join(StateDir(), "projects.json"), repos)
	}
	return repos
}

func Tabs() string { return filepath.Join(StateDir(), "tabs.json") }

// Notifications is the history of toasts and notes from every tab.
func Notifications() string { return filepath.Join(StateDir(), "notifications.json") }

func ServerLog() string { return filepath.Join(StateDir(), "server.log") }
func AppLog() string    { return filepath.Join(StateDir(), "app.log") }

// UpdateState is what the updater remembers between runs; UpdateLog is
// where it writes what it did, build output included.
func UpdateState() string { return filepath.Join(StateDir(), "update.json") }
func UpdateLog() string   { return filepath.Join(StateDir(), "update.log") }

// AppState is what the app window remembers between runs, such as help docked.
func AppState() string { return filepath.Join(StateDir(), "app.json") }

func holders() string { return filepath.Join(StateDir(), "holders") }

func HolderSocket(id string) string { return filepath.Join(holders(), id+".sock") }
func HolderExit(id string) string   { return filepath.Join(holders(), id+".exit") }
func HolderLog(id string) string    { return filepath.Join(holders(), id+".log") }

// Plugins is the folder of installed plugins, one folder per id.
func Plugins() string { return filepath.Join(StateDir(), "plugins") }

// PluginDir is a plugin's folder: a link to a local folder, or a clone.
func PluginDir(id string) string { return filepath.Join(Plugins(), id) }

// PluginData is a plugin's own data folder, outside its code folder.
func PluginData(id string) string { return filepath.Join(StateDir(), "plugin-data", id) }

// PluginLog is a plugin's stderr plus the host's lines about it.
func PluginLog(id string) string { return filepath.Join(StateDir(), "plugin-"+id+".log") }

// PluginsFile is what is installed, with grants.
func PluginsFile() string { return filepath.Join(ConfigDir(), "plugins.json") }

// PluginsLock is the URL, tag and commit of each git install.
func PluginsLock() string { return filepath.Join(ConfigDir(), "plugins.lock") }

// RegularFile is file made absolute with symlinks resolved, when it is a
// file (not a folder or a device) that can be read.
func RegularFile(file string) (string, bool) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", false
	}
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return path, true
}
