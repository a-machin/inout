// Package run is what the built-ins' programs share for running the edit
// program in a floating space tab: which program it is, replacing the
// process with it, and waiting for a key after a failure.
package run

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// Exec replaces this process with argv, found on $PATH.
func Exec(argv []string) error {
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return fmt.Errorf("%s isn't installed", argv[0])
	}
	return syscall.Exec(bin, argv, os.Environ())
}

// Editor is the edit setting's program and arguments, else $EDITOR's, else
// vi. A settings file that can't be read gives the default.
func Editor() []string {
	s, _ := settings.Load(paths.Settings())
	if len(s.Edit) > 0 {
		return slices.Clone(s.Edit)
	}
	if e := strings.Fields(os.Getenv("EDITOR")); len(e) > 0 {
		return e
	}
	return []string{"vi"}
}

// WaitForKey reads one key: in raw mode on a terminal, so any key will do
// rather than only Enter.
func WaitForKey(in io.Reader) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
		if old, err := term.MakeRaw(f.Fd()); err == nil {
			defer term.Restore(f.Fd(), old)
		}
	}
	in.Read(make([]byte, 1))
}
