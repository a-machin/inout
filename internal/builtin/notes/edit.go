package notes

import (
	"fmt"
	"io"
	"os"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/run"
)

// execProgram replaces this process with argv. Swapped by tests.
var execProgram = run.Exec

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
		err = execProgram(append(run.Editor(), path))
	}
	if err != nil {
		// One line, then a key, so the float doesn't flash up and vanish.
		fmt.Fprintf(stdout, "Couldn't open the notes: %v. Press any key to close.\n", err)
		run.WaitForKey(stdin)
		return 1
	}
	return 0
}

// notesFile is the notes file of the tab this program runs in (a space
// tab's notes are its tab's).
func notesFile() (string, error) { return notesfile.Find(os.Getenv("INOUT_TAB_ID")) }
