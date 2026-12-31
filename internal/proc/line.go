package proc

import "golang.org/x/sys/unix"

// Terminal is the file of pid's terminal, "" for none.
func Terminal(pid int) string {
	path, _ := terminalOf(pid)
	return path
}

// WaitsForLine reports whether pid's terminal hands over what is typed a whole
// line at a time, as it does for a password or a typed yes or no. A shell at its
// prompt, vim and less take each key as it comes. ok is false when that can't be
// told. The terminal says, whichever of its programs pid is.
func WaitsForLine(pid int) (waits, ok bool) {
	path, is := terminalOf(pid)
	if path == "" {
		return false, false
	}
	// Without NOCTTY it could become this program's own terminal.
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return false, false
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || !is(&st) {
		return false, false
	}
	t, err := unix.IoctlGetTermios(fd, readTermios)
	if err != nil {
		return false, false
	}
	return t.Lflag&unix.ICANON != 0, true
}
