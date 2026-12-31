// Package holdcmd is `hold`, the command that runs one tab's holder, for both
// programs that have it: inout, and the small one made for it (cmd/inout-hold).
package holdcmd

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/holderbin"
	"github.com/AaronMachin/inout/internal/paths"
)

// Run runs one tab's holder. It detaches from whatever started it so the tab
// outlives the server.
func Run(args []string) error {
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
	if *id == "" || fs.NArg() == 0 {
		return fmt.Errorf("hold needs --id and a program after --")
	}
	becomeSmall(args)
	// Set when a holder swapped itself for this build: carry on its tab.
	carried := os.Getenv(holder.CarryEnv)
	os.Unsetenv(holder.CarryEnv)
	real := os.Getenv(holder.RealCwdEnv) != ""
	os.Unsetenv(holder.RealCwdEnv)
	sizeAgain := os.Getenv(holder.SizeAgainEnv) != ""
	os.Unsetenv(holder.SizeAgainEnv)
	inout := os.Getenv(holderbin.FromEnv)
	os.Unsetenv(holderbin.FromEnv)
	if inout == "" {
		inout, _ = os.Executable()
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
		ID: *id, Argv: fs.Args(), Cwd: *cwd, RealCwd: real, SizeAgain: sizeAgain, Env: os.Environ(),
		Cols: *cols, Rows: *rows,
		Socket: socket, ServerSocket: *serverSocket, ExitFile: paths.HolderExit(*id),
		Carried: carried, Inout: inout,
	})
}

// becomeSmall turns this process into the small holder, when this build has
// one that's whole, and otherwise returns. A server is waiting for this tab to
// answer, so it only looks. What a holder swapping itself left open for the
// next stays open, and the tab's program stays this process's child.
func becomeSmall(args []string) {
	small := holderbin.Usable()
	if small == "" {
		return
	}
	inout, err := os.Executable()
	if err != nil {
		return
	}
	os.Setenv(holderbin.FromEnv, inout)
	err = syscall.Exec(small, append([]string{small, "hold"}, args...), os.Environ())
	os.Unsetenv(holderbin.FromEnv)
	fmt.Fprintf(os.Stderr, "holder: %s didn't start, so inout holds the tab itself: %v\n", small, err)
}
