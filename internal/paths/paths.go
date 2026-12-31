// Package paths resolves where InOut keeps its settings, socket and state.
package paths

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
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
	return folder("INOUT_CONFIG_DIR", ".config", "inout")
}

// StateDir is INOUT_STATE_DIR, or ~/.local/share/inout.
func StateDir() string {
	return folder("INOUT_STATE_DIR", ".local", "share", "inout")
}

func Socket() string   { return filepath.Join(ConfigDir(), "inout.sock") }
func Settings() string { return filepath.Join(ConfigDir(), "settings.json") }

// Roles is the folder of role files, one <name>.md each, beside
// settings.json so a dotfiles repo can carry them.
func Roles() string { return filepath.Join(ConfigDir(), "roles") }

// Agents is the folder of the person's own agents, one JSON file each. A file
// there names a program to run, so it's never a folder of a repo or project.
func Agents() string { return filepath.Join(ConfigDir(), "agents") }

// Harness is the harness's own folder, its working folder.
func Harness() string { return filepath.Join(StateDir(), "harness") }

// ReposFile is each git root's colour. It used to be projects.json;
// MoveOldReposFile renames that file at server start.
func ReposFile() string { return filepath.Join(StateDir(), "repos.json") }

// oldReposFile is where builds from before projects keep each git root's
// colour, and where they still look for it.
func oldReposFile() string { return filepath.Join(StateDir(), "projects.json") }

// BoardsFile is what the server remembers for the boards: the lanes A has
// folded, and the repo each project was last known to be in.
func BoardsFile() string { return filepath.Join(StateDir(), "boards.json") }

// ProjectsFile is the store of projects (pieces of work). It isn't named
// projects.json, so an older build, which writes repo colours there, never
// writes over it.
func ProjectsFile() string { return filepath.Join(StateDir(), "work.json") }

// Projects is the folder holding one folder per project.
func Projects() string { return filepath.Join(StateDir(), "projects") }

// ProjectDir is a project's own folder.
func ProjectDir(id string) string { return filepath.Join(Projects(), id) }

// CommandsKnown is the saved commands of a project as the user last wrote or
// used each. It isn't in the project's folder, which its sessions write in.
func CommandsKnown(id string) string { return filepath.Join(StateDir(), "commands-known", id+".json") }

// ProjectSettings is a project's own settings, with only what differs from
// Settings.
func ProjectSettings(id string) string { return filepath.Join(ProjectDir(id), "settings.json") }

// MoveOldReposFile renames projects.json to repos.json when repos.json is
// not there yet and projects.json is the old colours file (a JSON object of
// repo root to colour). Anything else in projects.json is left alone. Call
// it before anything opens repos.json.
func MoveOldReposFile() error {
	repos := ReposFile()
	if _, err := os.Stat(repos); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	old := oldReposFile()
	data, err := os.ReadFile(old)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return nil
	}
	return os.Rename(old, repos)
}

func Tabs() string { return filepath.Join(StateDir(), "tabs.json") }

// Notifications is the history of toasts and notes from every tab.
func Notifications() string { return filepath.Join(StateDir(), "notifications.json") }

// StepsSaid is how much each project and session decided when the Decisions plugin
// last said, so a step that has gone up since is noticed after a restart too.
func StepsSaid() string { return filepath.Join(StateDir(), "steps-said.json") }

// Telling is there while the notification that something (kind) has stopped
// every session is on its way.
func Telling(kind string) string { return filepath.Join(StateDir(), "telling-"+kind) }

// Closed is the recently closed tabs, newest first, for reopening.
func Closed() string { return filepath.Join(StateDir(), "closed.json") }

// PluginCalls is when each plugin began calling for the user on each tab.
func PluginCalls() string { return filepath.Join(StateDir(), "plugin-calls.json") }

// TabRecord is the permanent record of tabs: a line for each that opened,
// changed or closed.
func TabRecord() string { return filepath.Join(StateDir(), "tab-record.jsonl") }

// Search is the folder with what was said in InOut's sessions, for the
// palette to search.
func Search() string { return filepath.Join(StateDir(), "search") }

// MainAgentActs is the log of what main agents did to tabs they didn't open,
// and what any session did with inout act, a JSON object to a line.
func MainAgentActs() string { return filepath.Join(StateDir(), "main-agent-acts.jsonl") }

// SettingChanges is the list of the last changes to settings, one JSON object
// a line, for undoing them.
func SettingChanges() string { return filepath.Join(StateDir(), "setting-changes.jsonl") }

// Notes is the folder with the notes files of the tabs in repo, a git repo's
// main checkout or a folder outside git. It's in InOut's own folder, so
// nothing is written in anyone's repo. InOut used to write them in the repo
// itself, and a repo that has that folder keeps using it. One that has its
// folder here keeps that, so notes don't go from view if the other turns up.
func Notes(repo string) string { return notesIn(StateDir(), repo) }

// NotesIn is Notes for the state folder state.
func NotesIn(state, repo string) string { return notesIn(state, repo) }

// NotesFrom is Notes for a built-in plugin's program, which isn't told
// INOUT_STATE_DIR, from the data folder it's given.
func NotesFrom(pluginData, repo string) string {
	return notesIn(stateFrom(pluginData), repo)
}

// notesInRepo ends the name of the file, beside where a repo's notes folder
// would be, that says its notes are in the repo.
const notesInRepo = ".in-repo"

// KeepNotes writes down that repo's notes are in the repo, when they are, so
// that they aren't started afresh elsewhere while that folder is away: with a
// branch that doesn't have it checked out, say.
func KeepNotes(repo string) error {
	own, inRepo := ownNotes(StateDir(), repo), filepath.Join(repo, ".nvim", "fterm", "notes")
	if Notes(repo) != inRepo {
		return nil
	}
	if info, err := os.Stat(inRepo); err != nil || !info.IsDir() {
		return nil
	}
	if _, err := os.Stat(own + notesInRepo); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(own), 0o700); err != nil {
		return err
	}
	return os.WriteFile(own+notesInRepo, []byte(inRepo+"\n"), 0o600)
}

// ownNotes is the folder for repo's notes in the state folder.
func ownNotes(state, repo string) string {
	if real, err := filepath.EvalSymlinks(repo); err == nil {
		repo = real // a repo reached by a link is the same repo
	}
	sum := sha256.Sum256([]byte(repo)) // two repos can have one name
	return filepath.Join(state, "tab-notes", filepath.Base(repo)+"-"+hex.EncodeToString(sum[:6]))
}

func notesIn(state, repo string) string {
	inRepo := filepath.Join(repo, ".nvim", "fterm", "notes")
	if state == "" {
		return inRepo
	}
	own := ownNotes(state, repo)
	if _, err := os.Stat(own + notesInRepo); err == nil {
		return inRepo
	}
	if _, err := os.Stat(own); err == nil {
		return own
	}
	if _, err := os.Stat(inRepo); !errors.Is(err, fs.ErrNotExist) {
		return inRepo
	}
	if _, err := os.Stat(repo); err != nil {
		return inRepo // on a disk that isn't there now, say, so it may have some
	}
	return own
}

// stateFrom is the state folder that has a plugin's data folder in it, or ""
// for a folder that isn't a plugin's.
func stateFrom(pluginData string) string {
	all := filepath.Dir(pluginData)
	if filepath.Base(all) != "plugin-data" {
		return ""
	}
	return filepath.Dir(all)
}

// TokenUse is the count of what InOut's own model calls used: numbers alone.
func TokenUse() string { return filepath.Join(StateDir(), "token-use.jsonl") }

// TokenUseFrom is TokenUse for a built-in plugin's program, which isn't told
// INOUT_STATE_DIR, from the data folder it's given. It's "" for a folder that
// isn't a plugin's.
func TokenUseFrom(pluginData string) string {
	state := stateFrom(pluginData)
	if state == "" {
		return ""
	}
	return filepath.Join(state, "token-use.jsonl")
}

// TabCopies is the folder with the dated copies of tabs.json.
func TabCopies() string { return filepath.Join(StateDir(), "tabs-copies") }

func ServerLog() string { return filepath.Join(StateDir(), "server.log") }
func AppLog() string    { return filepath.Join(StateDir(), "app.log") }

// Perf is the folder of the log of slow moments, which inout perf reads.
func Perf() string { return filepath.Join(StateDir(), "perf") }

// UpdateState is what the updater remembers between runs; UpdateLog is
// where it writes what it did, build output included.
func UpdateState() string { return filepath.Join(StateDir(), "update.json") }
func UpdateLog() string   { return filepath.Join(StateDir(), "update.log") }

// AppState is what the app window remembers between runs, such as what is folded.
func AppState() string { return filepath.Join(StateDir(), "app.json") }

// Zsh is the folder a zsh InOut starts reads its .zshenv from.
func Zsh() string { return filepath.Join(StateDir(), "zsh") }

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

// Instructions is the git folder that keeps the history of the user's
// instruction files. Its work tree is InstructionsHome.
func Instructions() string { return filepath.Join(StateDir(), "instructions.git") }

// InstructionsHome is the folder the instruction files live under:
// INOUT_INSTRUCTIONS_HOME, or the home folder.
func InstructionsHome() string {
	if d := os.Getenv("INOUT_INSTRUCTIONS_HOME"); d != "" {
		return d
	}
	return home()
}

// InstructionsLock is held by whatever is writing to Instructions.
func InstructionsLock() string { return filepath.Join(StateDir(), "instructions.lock") }

// Improvements is the folder of the weekly improvement runs.
func Improvements() string { return filepath.Join(StateDir(), "improvements") }

// ImprovementRun is one run's own folder.
func ImprovementRun(id string) string { return filepath.Join(Improvements(), "runs", id) }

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
