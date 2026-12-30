package client

import (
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

// StateNote is the file a server notes its state folder in, beside its socket.
func StateNote(socket string) string { return socket + ".lock" }

// oneInOut is ErrTwoInOuts, saying which is which, when INOUT_SOCKET is one
// InOut's and the folders this would use are another's. A folder that isn't
// known, as there's no home or the server is from before it noted its own, is
// taken as the same.
func oneInOut() error {
	socket := os.Getenv("INOUT_SOCKET")
	if socket == "" {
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
		"For that one, clear INOUT_SOCKET and INOUT_TAB_ID first. For the tab's own, put %s back as it was", ErrTwoInOuts, its, from, other, from)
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
