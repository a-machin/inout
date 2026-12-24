// Command inout is the InOut terminal: its app, server and per-tab holders.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/boardview"
	// The improvements, links and notes built-ins register themselves.
	_ "github.com/AaronMachin/inout/internal/builtin/improvements"
	_ "github.com/AaronMachin/inout/internal/builtin/links"
	_ "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/cli"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/forumview"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/mcp"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/server"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/version"
)

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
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
		if code, done := cli.NoArguments(cmd, os.Args[2:], os.Stdout, os.Stderr); done {
			os.Exit(code)
		}
		fmt.Println(version.Version)
	case "restart":
		if code, done := cli.NoArguments(cmd, os.Args[2:], os.Stdout, os.Stderr); done {
			os.Exit(code)
		}
		err = restart()
	case "server":
		err = serve()
	case "hold":
		err = hold(os.Args[2:])
	case "hook":
		os.Exit(cli.Hook(os.Stdin, os.Stdout, os.Getenv))
	case "edit-draft":
		os.Exit(cli.EditDraft(os.Args[2:], os.Stderr, os.Getenv))
	case "plugin-hook":
		os.Exit(cli.PluginHook(os.Stdin, os.Stdout, os.Getenv))
	case "look":
		os.Exit(cli.Look(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "report":
		os.Exit(cli.Report(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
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
	case "notes-path":
		os.Exit(cli.NotesPath(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "deliveries":
		os.Exit(cli.Deliveries(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	case "mcp":
		err = serveMCP()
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
		return fmt.Errorf("couldn't reach the InOut server: %w", m.Err())
	}
	return err
}

// restart asks a running server to restart, so it is replaced by the build
// now installed. Without a running server there is nothing to do.
func restart() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	running, err := client.Restart(ctx)
	if err != nil {
		return err
	}
	if !running {
		fmt.Println("No server is running, so there is nothing to restart.")
	}
	return nil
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

// serveMCP runs `inout mcp`, the MCP server Claude Code starts for a
// session, on stdin and stdout until Claude Code closes it.
func serveMCP() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return mcp.Run(ctx, os.Getenv)
}

// hold runs one tab's holder. It detaches from whatever started it so the tab
// outlives the server.
func hold(args []string) error {
	fs := flag.NewFlagSet("hold", flag.ContinueOnError)
	id := fs.String("id", "", "tab id")
	cols := fs.Int("cols", 80, "columns")
	rows := fs.Int("rows", 24, "rows")
	cwd := fs.String("cwd", "", "working folder")
	serverSocket := fs.String("server-socket", paths.Socket(), "server socket, given to the program as INOUT_SOCKET")
	canResume := fs.Bool("can-resume", false, "say whether this build can take over a running holder, and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *canResume {
		return nil // it can: a build from before reloading doesn't know the flag
	}
	// Set when a holder swapped itself for this build: carry on its tab.
	carried := os.Getenv(holder.CarryEnv)
	os.Unsetenv(holder.CarryEnv)
	if *id == "" || fs.NArg() == 0 {
		return fmt.Errorf("hold needs --id and a program after --")
	}
	syscall.Setsid() // fails harmlessly if already a session leader
	// Catch SIGHUP rather than ignore it: an ignored signal stays ignored in the
	// program after exec, and Close relies on SIGHUP reaching it.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGHUP)
	socket := paths.HolderSocket(*id)
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	return holder.Run(holder.Options{
		ID: *id, Argv: fs.Args(), Cwd: *cwd, Env: os.Environ(),
		Cols: *cols, Rows: *rows,
		Socket: socket, ServerSocket: *serverSocket, ExitFile: paths.HolderExit(*id),
		Carried: carried,
	})
}
