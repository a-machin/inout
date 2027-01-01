// Command inout is the InOut terminal: its app, server and per-tab holders.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/boardview"
	// The improvements, links and notes built-ins register themselves.
	_ "github.com/AaronMachin/inout/internal/builtin/decisions"
	_ "github.com/AaronMachin/inout/internal/builtin/improvements"
	_ "github.com/AaronMachin/inout/internal/builtin/links"
	_ "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/cli"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/forumview"
	"github.com/AaronMachin/inout/internal/holdcmd"
	"github.com/AaronMachin/inout/internal/holderbin"
	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/mcp"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/server"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/toolrelay"
	"github.com/AaronMachin/inout/internal/toolshost"
	"github.com/AaronMachin/inout/internal/version"
)

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "hook", "usage", "plugin-hook", "deliveries", "notification-clicked": // what Claude's hooks and InOut's mod in it run
		client.GoByTab()
	}
	var err error
	switch cmd {
	case "":
		err = runApp()
	case "help", "--help", "-h":
		rest := []string{}
		if cmd == "help" {
			rest = os.Args[2:]
		}
		os.Exit(cli.Help(rest, os.Stdout, os.Stderr))
	case "keys":
		if code, done := cli.NoArguments(cmd, os.Args[2:], os.Stdout, os.Stderr); done {
			os.Exit(code)
		}
		_, err = tea.NewProgram(app.NewKeyEcho()).Run()
	case "version":
		// --protocol is the socket protocol this build speaks, which a
		// server checks before swapping itself for a new build.
		if len(os.Args) > 2 && os.Args[2] == "--protocol" {
			fmt.Println(protocol.Version)
			break
		}
		if len(os.Args) == 3 && os.Args[2] == "--holders" {
			os.Exit(cli.Holders(os.Stdout, os.Stderr))
		}
		if code, done := cli.NoArguments(cmd, os.Args[2:], os.Stdout, os.Stderr); done {
			os.Exit(code)
		}
		fmt.Println(version.Version)
	case "restart":
		if code, done := cli.NoArguments(cmd, os.Args[2:], os.Stdout, os.Stderr); done {
			os.Exit(code)
		}
		os.Exit(cli.Restart(os.Stdout, os.Stderr, os.Getenv))
	case "server":
		err = serve()
	case "hold":
		err = holdcmd.Run(os.Args[2:])
	case "hook":
		os.Exit(cli.Hook(os.Stdin, os.Stdout, os.Getenv))
	case "usage":
		os.Exit(cli.Usage(os.Stdin, os.Getenv))
	case "edit-draft":
		os.Exit(cli.EditDraft(os.Args[2:], os.Stderr, os.Getenv))
	case "plugin-hook":
		os.Exit(cli.PluginHook(os.Stdin, os.Stdout, os.Getenv))
	case "look":
		os.Exit(cli.Look(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "report":
		os.Exit(cli.Report(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "wait":
		os.Exit(cli.Wait(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "dev":
		os.Exit(cli.Dev(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "commands":
		os.Exit(cli.Commands(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "goes":
		os.Exit(cli.Goes(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "tour":
		os.Exit(cli.Tour(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "offer":
		os.Exit(cli.Offer(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "tab":
		os.Exit(cli.Tab(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "act":
		os.Exit(cli.Act(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "settings":
		os.Exit(cli.Settings(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "goto":
		os.Exit(cli.Goto(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "notification-clicked":
		os.Exit(cli.NotificationClicked(os.Args[2:], os.Stderr))
	case "notes-path":
		os.Exit(cli.NotesPath(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "deliveries":
		os.Exit(cli.Deliveries(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "mcp":
		err = serveMCP()
	case "shared-tools":
		err = toolshost.Main()
	case "board":
		err = boardview.Run(os.Args[2:], os.Getenv)
	case "forum":
		err = forumview.Run(os.Args[2:], os.Getenv)
	case "plugin":
		os.Exit(cli.Plugin(os.Args[2:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
	case "builtin":
		os.Exit(cli.Builtin(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	case "setup", "install-claude":
		os.Exit(cli.Setup(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "config":
		os.Exit(cli.Config(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	case "project":
		os.Exit(cli.Project(os.Args[2:], os.Stdout, os.Stderr))
	case "improve":
		os.Exit(cli.Improve(os.Args[2:], os.Stdout, os.Stderr))
	case "update":
		os.Exit(cli.Update(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "perf":
		os.Exit(cli.Perf(os.Args[2:], os.Stdout, os.Stderr))
	default:
		os.Exit(cli.UnknownCommand(cmd, os.Stderr))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "inout:", err)
		os.Exit(1)
	}
}

// runApp runs the app window. Its log goes to a file: the window owns the terminal.
func runApp() error {
	made, err := machine.Started()
	if err != nil {
		made = time.Time{} // timed from here
	}
	opening := perflog.Open(made)
	opening.Step(perflog.StepFolder)
	if err := os.MkdirAll(paths.StateDir(), 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(paths.AppLog(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	log.SetOutput(logFile)
	// Before anything that can be slow, so that a slow start is in the log.
	defer perflog.Start(paths.Perf(), perflog.Window)()

	opening.Step(perflog.StepSettings)
	if err := settingslog.Settle(paths.SettingChanges()); err != nil {
		log.Printf("app: the list of changes to settings: %v", err)
	}
	s, err := settings.Load(paths.Settings())
	notice := ""
	if err != nil {
		log.Printf("app: %v; using the default settings", err)
		notice = "The settings file couldn't be read, so the defaults are in use. See " + paths.AppLog() + "."
	}
	connect := func(ctx context.Context, say app.Say) (app.Server, error) {
		c, err := client.ConnectSaying(ctx, say)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	quietly := func(ctx context.Context) (app.Server, error) { return connect(ctx, func(string, string) {}) }
	home, _ := os.UserHomeDir()
	opts := app.Options{Settings: s, Connect: quietly, Home: home, Notice: notice, AppState: paths.AppState(), SettingsFile: paths.Settings(), SettingsLog: paths.SettingChanges(), Computer: cli.ThisComputer()}
	// After an install, connecting waits for the old server to stop (up to
	// 10 s) and then for the new one to answer (up to 10 s, or 15 s when the
	// first one it starts gives up waiting for the old one).
	opening.Step(perflog.StepWindow)
	m := app.NewOpening(opts, func(ctx context.Context, say app.Say) (app.Server, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return connect(ctx, say)
	})
	m.Time(opening)
	opening.Step(perflog.StepTerminal)
	_, err = tea.NewProgram(m, tea.WithFilter(app.Filter), tea.WithOutput(m.Terminal(os.Stdout))).Run()
	m.Left()
	if m.Err() != nil {
		log.Printf("app: connecting: %v", m.Err())
		if errors.As(m.Err(), new(client.ErrNoWindow)) {
			return m.Err()
		}
		return fmt.Errorf("couldn't reach the InOut server: %w", m.Err())
	}
	return err
}

// serve runs the server until it is asked to restart or shut down. SIGINT
// and SIGTERM are a restart: the tabs' programs keep running.
func serve() error {
	s, err := settings.Load(paths.Settings())
	if err != nil {
		log.Printf("server: %v; using the default settings", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer perflog.Start(paths.Perf(), perflog.Server)()
	return server.Run(ctx, paths.Socket(), s, version.Version)
}

// becomeSmallTools turns this process into the small program that passes a tab's
// tool calls on to InOut's server, and otherwise returns: outside a tab, or in a
// build without one. That program becomes this one again when it can't do it.
func becomeSmallTools() {
	small := smallToolsDo()
	os.Unsetenv(toolrelay.WholeEnv)
	if !small {
		return
	}
	program, inout := holderbin.Usable(), ""
	if program != "" {
		inout, _ = os.Executable()
	}
	if inout == "" {
		return
	}
	os.Setenv(toolrelay.FromEnv, inout)
	syscall.Exec(program, []string{program, "tools"}, os.Environ())
	os.Unsetenv(toolrelay.FromEnv)
}

// smallToolsDo is whether the small program can have this session's tools: it's in a
// tab, it wasn't what started this one, and it isn't set up for another InOut, which
// the small one doesn't look at and the whole one refuses.
func smallToolsDo() bool {
	return os.Getenv(toolrelay.WholeEnv) == "" && os.Getenv("INOUT_TAB_ID") != "" && os.Getenv("FLOATTERM_TAB_ID") == "" && !client.ForAnother()
}

// serveMCP runs `inout mcp`, the MCP server Claude Code starts for a
// session, on stdin and stdout until Claude Code closes it.
func serveMCP() error {
	becomeSmallTools()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return mcp.Run(ctx, os.Getenv)
}
