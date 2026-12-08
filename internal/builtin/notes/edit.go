package notes

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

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
// quits. It runs in the folder of the tab the notes belong to. The edit
// setting gives the program; left empty, $EDITOR, then vi.
func editProgram(_ []string, stdin io.Reader, stdout, _ io.Writer) int {
	path, err := notesFile()
	if err == nil {
		// In the tab's folder, as its floating terminal is, rather than
		// InOut's folder for the built-in. A folder that's gone leaves it
		// where it is.
		if dir := os.Getenv("INOUT_SPACE_DIR"); dir != "" {
			_ = os.Chdir(dir)
		}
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
func notesFile() (string, error) { return notesfile.Find(os.Getenv("INOUT_TAB_ID")) }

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
