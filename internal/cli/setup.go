package cli

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/clipboard"
	"github.com/AaronMachin/inout/internal/desktop"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setups"
	"github.com/AaronMachin/inout/internal/update"
	"github.com/AaronMachin/inout/internal/version"
)

// pathLine is what setup adds to a shell's rc file when ~/.local/bin isn't
// on PATH.
const pathLine = `export PATH="$HOME/.local/bin:$PATH"`

// pathAdvice says whether ~/.local/bin (under home) is missing from path
// and, if so, the rc file for shell and the line to add to it. A literal
// $HOME or ~ in an entry counts as home, and trailing slashes don't matter.
func pathAdvice(path, home, shell string) (needed bool, rcFile, line string) {
	want := filepath.Join(home, ".local", "bin")
	for _, dir := range filepath.SplitList(path) {
		for _, prefix := range []string{"$HOME", "~"} {
			if dir == prefix || strings.HasPrefix(dir, prefix+"/") {
				dir = home + strings.TrimPrefix(dir, prefix)
				break
			}
		}
		if dir != "" && filepath.Clean(dir) == want {
			return false, "", ""
		}
	}
	rc := ".profile"
	switch filepath.Base(shell) {
	case "zsh":
		rc = ".zshrc"
	case "bash":
		rc = ".bashrc"
	}
	return true, filepath.Join(home, rc), pathLine
}

// setupEnv is everything runSetup reads from the machine, so tests can
// stand in for it.
type setupEnv struct {
	getenv   func(string) string
	home     string
	goos     string
	exe      string // this binary, as Claude Code's settings should name it
	stateDir string
	// tabIcons is the tabIcons setting. Only "emoji" needs a colour emoji
	// font, so any other value skips the emoji step.
	tabIcons string
	// ask puts a yes or no question to A. Nil when there is no terminal to
	// ask on: setup then only says what it would do.
	ask func(string) bool
	// fcList is `fc-list : family`'s output. Nil skips the emoji font checks.
	fcList func() (string, error)
	// fcCache rebuilds the font cache. Nil skips the rebuild.
	fcCache   func() error
	osRelease string // the text of /etc/os-release
	exists    func(string) bool
	lookPath  func(string) (string, error)
	// goDirs is the folders scripts/build finds go in when it isn't on PATH.
	goDirs []string
	// fresh is whether InOut has no settings.json here yet.
	fresh bool
	// agents is the folder of the person's own agents, "" for none, and agent
	// the agent setting.
	agents, agent string
}

func (e setupEnv) has(path string) bool {
	if e.exists != nil {
		return e.exists(path)
	}
	_, err := os.Stat(path)
	return err == nil
}

// missingTools is what the updater needs and can't find.
func (e setupEnv) missingTools() (missing []string) {
	for _, tool := range []string{"go", "git"} {
		inDirs := tool == "go" && slices.ContainsFunc(e.goDirs, func(dir string) bool { return e.has(filepath.Join(dir, "go")) })
		if _, err := e.lookPath(tool); err != nil && !inDirs {
			missing = append(missing, tool)
		}
	}
	return missing
}

// runSetup is the steps of `inout setup`, in order. Each checks first and
// changes only what's wrong, with a line for each change, then a summary.
// It returns 1 when there is no agent to run.
func runSetup(e setupEnv, stdout, stderr io.Writer) int {
	say := func(format string, a ...any) { fmt.Fprintf(stdout, format+"\n", a...) }
	changes := 0
	exit := 0

	if sb := desktop.Sandbox(e.getenv, e.has); sb != "" {
		say("InOut is running inside %s: keeping tabs alive after the terminal closes and notifications may not work here.", sb)
	}

	// 1 and 2: Claude Code, its hooks and the MCP server, or another agent.
	inout := e.exe
	if inout == "" {
		inout = inoutPath()
	}
	noAgent := false
	claude, claudeErr := findClaudeBinary(e.getenv, e.home)
	if claudeErr != nil {
		// Its settings are left alone: its hooks go in once it's here.
		if noAgent = !setupOther(e, say); noAgent {
			exit = 1
		}
	} else {
		stops := claudewire.KnowsStops(claude, claudeWait)
		hooks, err := updateClaudeSettings(claudeSettingsPath(e.getenv, e.home), `"`+inout+`" hook`, false, stops)
		if err != nil {
			fmt.Fprintln(stderr, "inout setup:", err)
			exit = 1
		}
		for _, l := range hooks {
			say("%s", l)
			changes++
		}
		changed, err := registerMCP(claude, inout, false, stdout)
		if err != nil {
			fmt.Fprintln(stderr, "inout setup:", err)
			exit = 1
		}
		if changed {
			changes++
		}
	}

	// 3: PATH.
	if needed, rc, line := pathAdvice(e.getenv("PATH"), e.home, e.getenv("SHELL")); needed {
		have, _ := os.ReadFile(rc)
		switch {
		case strings.Contains(string(have), line):
			say("~/.local/bin is on its way: %s already has the PATH line. Open a new terminal to pick it up.", tilde(rc, e.home))
		case e.ask == nil:
			say("~/.local/bin isn't on PATH. Add this to %s: %s", tilde(rc, e.home), line)
		case e.ask(fmt.Sprintf("~/.local/bin isn't on PATH. Add %s to %s?", line, tilde(rc, e.home))):
			if err := appendLine(rc, line); err != nil {
				fmt.Fprintln(stderr, "inout setup:", err)
				exit = 1
			} else {
				say("Added the PATH line to %s. Open a new terminal to pick it up.", tilde(rc, e.home))
				changes++
			}
		default:
			say("Left ~/.local/bin off PATH. To add it, put this in %s: %s", tilde(rc, e.home), line)
		}
	}

	// 4: updates.
	if ok, why := update.Eligible(e.goos, version.Version, version.Source, e.stateDir, e.exe, e.home); ok {
		clone := filepath.Join(e.stateDir, "source")
		if url := cloneOrigin(clone); url != "" {
			say("Updates: on, from %s (origin %s)", tilde(clone, e.home), url)
		} else {
			say("Updates: on, from %s", tilde(clone, e.home))
		}
		if e.lookPath != nil {
			if missing := e.missingTools(); len(missing) > 0 {
				say("The updater needs go and git, and can't find %s.", strings.Join(missing, ", "))
			}
		}
	} else {
		say("Updates: off, %s", why)
	}

	if e.goos == "linux" {
		// 5: emoji, only when tabIcons is "emoji".
		if e.fcList != nil && e.tabIcons == "emoji" {
			changes += setupEmoji(e, say, stderr)
		}
		// 6: copying.
		if way := clipboard.Way(e.goos, e.getenv, e.lookPath); len(way) > 0 {
			say("Copying: through %s.", way[0])
		} else {
			say("Copying: through the terminal (OSC 52), which only works if the terminal allows it. Installing wl-clipboard (on Wayland) or xclip (on X11) makes it reliable.")
		}
	}

	if changes == 0 && noAgent {
		say("Everything else was already set up.")
	} else if changes == 0 {
		say("Everything was already set up.")
	} else if changes == 1 {
		say("Setup made 1 change.")
	} else {
		say("Setup made %d changes.", changes)
	}
	if e.fresh {
		say("To bring your settings, themes, agents and roles from another computer, save them there with inout config save, then run inout config load here.")
	}
	return exit
}

// setupOther is steps 1 and 2 without Claude Code: which other agents InOut
// can start here. It changes nothing, and reports whether there are any.
func setupOther(e setupEnv, say func(string, ...any)) bool {
	found, problems := e.others()
	for _, err := range problems {
		say("An agent's file can't be used: %v", err)
	}
	if len(found) == 0 {
		say("Couldn't find Claude Code or another agent InOut can start. Shells and other programs work in its tabs without one.")
		say("To install Claude Code: %s", claudeInstallCommand)
		say("To install Codex, with Node.js on this computer: %s", codexInstallCommand)
		say("Then run inout setup again.")
		return false
	}
	var names []string
	isDefault, claude, codex := false, false, false
	for _, a := range found {
		names = append(names, a.Name)
		isDefault = isDefault || a.ID == cmp.Or(e.agent, agent.Default)
		codex = codex || a.ID == "codex"
		claude = claude || a.ID == agent.Default // the person's own claude.json
	}
	list := names[len(names)-1]
	if rest := names[:len(names)-1]; len(rest) > 0 {
		list = strings.Join(rest, ", ") + " and " + list
	}
	say("Found %s. To start a session on one, choose \"New session, pick the agent\" in InOut's palette.", list)
	if !isDefault {
		say("To have new sessions run %s unless you pick another, set \"Agent for new sessions\" to %s in InOut's settings.", found[0].Name, found[0].ID)
	}
	if codex {
		say("After this computer restarts, a Codex tab comes back as a shell unless you've added a hook. To have it carry on its conversation, see \"Letting InOut know the conversation\" in InOut's docs/agents.md.")
	}
	if !claude {
		say("The harness and projects' main agents, the sessions that look after your work, only run on Claude Code. If you install it one day, run inout setup again to connect it.")
	}
	return true
}

// others is the agents whose program is here, and what's wrong with the
// files of any that can't be used.
func (e setupEnv) others() (found []agent.Option, problems []error) {
	if e.lookPath == nil {
		return nil, nil
	}
	library := agent.Open(e.agents)
	list, problems := library.Agents()
	for _, a := range list {
		d, _, err := library.Get(a.ID)
		if err != nil {
			continue // the file changed a moment ago
		}
		var try agent.Launch
		if d.Can(agent.PicksSession) {
			try.Session = "a-session"
		}
		cmd, err := agent.Choice{Agent: d}.Command(try)
		if err != nil {
			continue
		}
		if _, err := e.lookPath(cmd.Argv[0]); err == nil {
			found = append(found, a)
		}
	}
	return found, problems
}

// setupEmoji is step 5. It returns how many changes it made.
func setupEmoji(e setupEnv, say func(string, ...any), stderr io.Writer) int {
	have, err := colourEmojiFont(e.fcList)
	if err != nil {
		say("Couldn't check for a colour emoji font (is fontconfig installed?): %v", err)
		return 0
	}
	if !have {
		say("No colour emoji font found, so tabs' emoji may not draw. Install one: %s. Or pick shapes for icons in Settings.", emojiFontInstallHint(desktop.Sandbox(e.getenv, e.has), e.osRelease))
		return 0
	}
	configHome := e.getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(e.home, ".config")
	}
	dir := emojiConfDir(configHome)
	if e.has(filepath.Join(dir, floattermConfName)) {
		say("Emoji font: %v, so nothing was written.", errFloattermFontConf)
		return 0
	}
	if e.has(filepath.Join(dir, emojiConfName)) {
		return 0
	}
	conf := tilde(filepath.Join(dir, emojiConfName), e.home)
	if e.ask == nil {
		say("Emoji font: could write %s, so emoji come from Noto Color Emoji.", conf)
		return 0
	}
	if !e.ask("Write " + conf + " so emoji come from Noto Color Emoji?") {
		say("Left the emoji font settings alone.")
		return 0
	}
	if _, err := writeEmojiFontConf(configHome); err != nil {
		fmt.Fprintln(stderr, "inout setup:", err)
		return 0
	}
	say("Wrote %s.", conf)
	if e.fcCache != nil {
		if err := e.fcCache(); err != nil {
			say("Couldn't rebuild the font cache: %v. Run fc-cache -f yourself.", err)
		}
	}
	say("Quit your terminal app completely (not just the window) and open it again to see the change.")
	return 1
}

// removeTheRest says how to remove what --uninstall leaves: InOut itself, and
// the folders with what the user has made in it. Nothing here deletes those.
func removeTheRest(exe, home, goos string) string {
	font := ""
	if goos == "linux" {
		font = " If setup wrote an emoji font file for you, run inout setup --undo-emoji-font too."
	}
	config, state := tilde(paths.ConfigDir(), home), tilde(paths.StateDir(), home)
	exe = tilde(exe, home)
	return fmt.Sprintf(`
InOut itself is still installed. To remove it too:
1. Copy out what you want to keep. Step 3 deletes everything in these two folders.
   %[1]s: your settings, themes, agents and roles.
   %[2]s: your projects with their forums and boards (projects), your notes (notes), your sessions' notes (tab-notes), the harness's memory (harness), pins (pins), what plugins keep (plugin-data) and the history of your instruction files (instructions.git).
   These stay where they are: notes in a repo's .nvim/fterm/notes, worktrees made for sessions, and decisions in ~/.claude/decisions.
2. In InOut, choose %[3]q in the palette. It ends everything running in your tabs.%[5]s
3. Delete %[4]s, %[4]s.old, %[1]s and %[2]s.
4. If setup added ~/.local/bin to your shell's PATH and nothing else uses it, take that line out.
`, config, state, keys.QuitAll.Label(), exe, font)
}

// appendLine adds line to the end of the file at path, on a line of its
// own, creating the file if it isn't there.
func appendLine(path, line string) error {
	have, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	text := line + "\n"
	if len(have) > 0 && !strings.HasSuffix(string(have), "\n") {
		text = "\n" + text
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// tilde is path with home at its start written as ~.
func tilde(path, home string) string { return setups.Tilde(path, home) }

// cloneOrigin is the URL of origin in the git clone at dir, or "" when it
// can't be found.
func cloneOrigin(dir string) string {
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// stdinIsTerminal says whether there is someone to ask a question of. Swapped
// by the tests.
var stdinIsTerminal = func() bool { return term.IsTerminal(os.Stdin.Fd()) }

// askOnTerminal is a y/n question put on stdout and answered on stdin. Only
// y or yes counts as yes. Nil when stdin isn't a terminal.
func askOnTerminal(stdout io.Writer) func(string) bool {
	if !stdinIsTerminal() {
		return nil
	}
	in := bufio.NewReader(os.Stdin)
	return func(q string) bool {
		fmt.Fprintf(stdout, "%s [y/N] ", q)
		line, _ := in.ReadString('\n')
		line = strings.ToLower(strings.TrimSpace(line))
		return line == "y" || line == "yes"
	}
}

// realSetupEnv is the machine's own setupEnv.
func realSetupEnv(getenv func(string) string, stdout io.Writer) setupEnv {
	home, _ := os.UserHomeDir()
	if h := getenv("HOME"); h != "" {
		home = h
	}
	osRelease, _ := os.ReadFile("/etc/os-release")
	s, _ := settings.Load(paths.Settings()) // the defaults when it can't be read
	_, noSettings := os.Stat(paths.Settings())
	return setupEnv{
		getenv:    getenv,
		home:      home,
		goos:      runtime.GOOS,
		exe:       inoutPath(),
		stateDir:  paths.StateDir(),
		tabIcons:  s.TabIcons,
		ask:       askOnTerminal(stdout),
		osRelease: string(osRelease),
		lookPath:  exec.LookPath,
		goDirs:    []string{"/home/linuxbrew/.linuxbrew/bin", "/opt/homebrew/bin", "/usr/local/go/bin"},
		fresh:     os.IsNotExist(noSettings),
		agents:    paths.Agents(),
		agent:     s.Agent,
		fcList: func() (string, error) {
			out, err := exec.Command("fc-list", ":", "family").Output()
			return string(out), err
		},
		fcCache: func() error { return exec.Command("fc-cache", "-f").Run() },
	}
}

var setupFlags = []flagDoc{
	{"--uninstall", "", "Take InOut's hooks and MCP server out of Claude Code, and say how to remove the rest"},
	{"--undo-emoji-font", "", "Remove the font settings file setup wrote"},
}

var setupUsage = usage{
	what:     "Checks each part of InOut's setup and fixes what's wrong, saying what it changed: the Claude Code hooks and MCP server (without Claude Code, it says which other agents it found), PATH, updates, and on Linux the emoji font and copying. Safe to run again at any time, and worth it after moving inout. inout install-claude is another name for it.",
	forms:    []string{"inout setup " + synopsis(setupFlags)},
	flags:    setupFlags,
	examples: []string{"inout setup", "inout setup --uninstall"},
}

// Setup is `inout setup` (and `inout install-claude`).
func Setup(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	var uninstall, undoFont bool
	for _, a := range args {
		switch a {
		case "--uninstall":
			uninstall = true
		case "--undo-emoji-font":
			undoFont = true
		case "-h", "--help":
			return showHelp(stdout, setupUsage)
		default:
			return refuse(stderr, "setup", "don't know "+a, setupUsage)
		}
	}
	home, _ := os.UserHomeDir()
	if h := getenv("HOME"); h != "" {
		home = h
	}
	if err := claudewire.KeptIn(home); err != nil {
		fmt.Fprintln(stderr, "inout setup:", err)
		return 1
	}
	if uninstall {
		code := InstallClaude([]string{"--uninstall"}, stdout, stderr, getenv)
		fmt.Fprint(stdout, removeTheRest(inoutPath(), home, runtime.GOOS))
		return code
	}
	if undoFont {
		configHome := getenv("XDG_CONFIG_HOME")
		if configHome == "" {
			configHome = filepath.Join(home, ".config")
		}
		if err := removeEmojiFontConf(configHome); err != nil {
			fmt.Fprintln(stderr, "inout setup:", err)
			return 1
		}
		fmt.Fprintln(stdout, "Removed InOut's emoji font settings. Run fc-cache -f, then quit your terminal app completely and open it again.")
		return 0
	}
	return runSetup(realSetupEnv(getenv, stdout), stdout, stderr)
}
