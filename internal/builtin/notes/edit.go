package notes

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"

	inout "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// askWait is how long the edit program waits for InOut to give it the
// notes file.
const askWait = 5 * time.Second

// askAgain is how long the edit program waits before asking again.
const askAgain = 100 * time.Millisecond

// execProgram replaces this process with argv. Swapped by tests.
var execProgram = func(argv []string) error {
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return fmt.Errorf("%s isn't installed", argv[0])
	}
	return syscall.Exec(bin, argv, os.Environ())
}

// editProgram is `inout builtin notes edit`, the ✎ Notes tab's program: it
// asks InOut for its tab's notes file, as `inout notes-path` does, and
// becomes the edit program on it, so the tab is nvim and closes when nvim
// quits. The edit setting gives the program; left empty, $EDITOR, then vi.
func editProgram(_ []string, stdin io.Reader, stdout, _ io.Writer) int {
	path, err := notesFile()
	if err == nil {
		err = execProgram(append(editor(), path))
	}
	if err != nil {
		// One line, then a key, so the float doesn't flash up and vanish.
		fmt.Fprintf(stdout, "Couldn't open the notes: %v. Press any key to close.\n", err)
		waitForKey(stdin)
		return 1
	}
	return 0
}

// notesFile is the notes file of the tab this program runs in (a space
// tab's notes are its tab's).
func notesFile() (string, error) {
	tab := os.Getenv("INOUT_TAB_ID")
	if tab == "" {
		return "", fmt.Errorf("this isn't an InOut tab")
	}
	ctx, cancel := context.WithTimeout(context.Background(), askWait)
	defer cancel()
	// The program can start before InOut has finished adding its tab, when
	// InOut answers "no such tab": so then it asks again until askWait is
	// up. Anything else is said straight away.
	for {
		var path string
		err := inout.Call(ctx, "notes-path", tab, nil, &path)
		if err == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("InOut didn't answer")
		}
		if err.Error() != "no such tab" {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", err
		case <-time.After(askAgain):
		}
	}
}

// editor is the edit setting's program and arguments, else $EDITOR's, else
// vi. A settings file that can't be read gives the default.
func editor() []string {
	s, _ := settings.Load(paths.Settings())
	if len(s.Edit) > 0 {
		return slices.Clone(s.Edit)
	}
	if e := strings.Fields(os.Getenv("EDITOR")); len(e) > 0 {
		return e
	}
	return []string{"vi"}
}

// waitForKey reads one key: in raw mode on a terminal, so any key will do
// rather than only Enter.
func waitForKey(in io.Reader) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
		if old, err := term.MakeRaw(f.Fd()); err == nil {
			defer term.Restore(f.Fd(), old)
		}
	}
	in.Read(make([]byte, 1))
}
