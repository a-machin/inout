package settings

import (
	"path/filepath"
	"slices"
	"strconv"
)

// lineEditors are the editors known to take +<line> before a file to open
// it at that line. Others (helix, VS Code) would take it as a file name, so
// they open the file without a line.
var lineEditors = []string{"vi", "vim", "nvim", "view", "less", "nano", "emacs", "emacsclient", "micro", "kak"}

// AtLine is a copy of program, the view or edit setting's, with the argument
// that opens a file at line when it takes one. The file goes after it. Line 0
// is none.
func AtLine(program []string, line int) []string {
	argv := slices.Clone(program)
	if line > 0 && len(argv) > 0 && slices.Contains(lineEditors, filepath.Base(argv[0])) {
		argv = append(argv, "+"+strconv.Itoa(line))
	}
	return argv
}
