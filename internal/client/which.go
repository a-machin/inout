package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/paths"
)

// ErrTwoInOuts is why a call wasn't made: its environment has INOUT_SOCKET from
// one InOut's tab, and the folders of another. A script in a tab that starts an
// InOut of its own has both when it sets HOME and leaves INOUT_SOCKET, and what
// it means for its own would be done in the tab's.
var ErrTwoInOuts = errors.New("this points at two InOuts at once, so nothing was done")

// byTab is set in a program that only speaks for the tab it's in.
var byTab bool

// GoByTab has this program's calls go to the InOut whose tab it's in, whatever
// HOME is. It's for what Claude's hooks run: they say what the Claude in that
// tab does, and a Claude with a home of its own, as for a second account, is
// still in the tab. They have nowhere to show a refusal either.
func GoByTab() { byTab = true }

// OneInOut is ErrTwoInOuts, saying which is which, when a server answers at
// INOUT_SOCKET and the folders this would use are another's. A command that
// changes those folders before it makes a call asks this first.
func OneInOut(ctx context.Context) error {
	nc, err := dial(ctx)
	if err == nil {
		nc.Close()
	}
	if errors.Is(err, ErrTwoInOuts) {
		return err
	}
	return nil
}

// ForAnother is whether calls would be refused as ErrTwoInOuts, for a program that
// makes none itself. It needs no server.
func ForAnother() bool { return oneInOut() != nil }

// StateNote is the file a server notes its state folder in, beside its socket.
func StateNote(socket string) string { return socket + ".lock" }

// oneInOut is ErrTwoInOuts, saying which is which, when INOUT_SOCKET is one
// InOut's and the folders this would use are another's. A folder that isn't
// known, as there's no home or the server is from before it noted its own, is
// taken as the same.
func oneInOut() error {
	socket := os.Getenv("INOUT_SOCKET")
	if socket == "" || byTab {
		return nil
	}
	if from := setBy("INOUT_CONFIG_DIR"); from != "" && !sameFolder(filepath.Dir(socket), paths.ConfigDir()) {
		return twoInOuts(filepath.Dir(socket), from, paths.ConfigDir())
	}
	note, err := os.ReadFile(StateNote(socket))
	its := strings.TrimSpace(string(note))
	if from := setBy("INOUT_STATE_DIR"); err == nil && its != "" && from != "" && !sameFolder(its, paths.StateDir()) {
		return twoInOuts(its, from, paths.StateDir())
	}
	return nil
}

// setBy is what sets the folder that name can: name itself, or HOME, or "" when
// neither is set.
func setBy(name string) string {
	if os.Getenv(name) != "" {
		return name
	}
	if home, err := os.UserHomeDir(); err != nil || home == "" {
		return ""
	}
	return "HOME"
}

func twoInOuts(its, from, other string) error {
	return fmt.Errorf("%w. INOUT_SOCKET is the InOut whose tab this runs in, with its folder at %s. %s is for another, at %s. "+
		"For that one, clear INOUT_SOCKET and INOUT_TAB_ID first. For the tab's own, put %s back as it was, or set INOUT_CONFIG_DIR and INOUT_STATE_DIR to its folders", ErrTwoInOuts, its, from, other, from)
}

// sameFolder is whether a and b are one folder, by name or through a link.
func sameFolder(a, b string) bool {
	if abs, err := filepath.Abs(b); err == nil {
		b = abs
	}
	if filepath.Clean(a) == b {
		return true
	}
	was, err := os.Stat(a)
	if err != nil {
		return false
	}
	is, err := os.Stat(b)
	return err == nil && os.SameFile(was, is)
}
