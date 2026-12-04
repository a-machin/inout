package proc

import "strings"

// Quote is arg as a POSIX shell reads it back as one word: unchanged when it
// is only letters, digits and characters the shell leaves alone (go, -race,
// ./..., a=b), otherwise in single quotes, where each ' inside closes the
// quotes, adds \' and opens them again.
func Quote(arg string) string {
	if arg != "" && strings.IndexFunc(arg, func(r rune) bool { return !plain(r) }) < 0 {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// plain reports whether r means only itself to a POSIX shell, wherever it
// is in a word.
func plain(r rune) bool {
	switch {
	case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', '0' <= r && r <= '9':
		return true
	}
	return strings.ContainsRune("-_./=:,+@%", r)
}

// Join is args as a command line a POSIX shell runs as the same args: each
// one quoted as it needs (see Quote), with spaces between.
func Join(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = Quote(a)
	}
	return strings.Join(quoted, " ")
}
