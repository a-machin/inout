package testprocs

import (
	"os"
	"path/filepath"
	"strings"
)

// FakeClaudeArgvEnv names the environment variable holding the file the fake
// claude writes its arguments to.
const FakeClaudeArgvEnv = "INOUT_FAKE_CLAUDE_ARGV"

// FakeClaude writes a program called claude into dir and returns dir, for
// the front of PATH. It writes its arguments, each ended by a NUL, to the
// file named in $INOUT_FAKE_CLAUDE_ARGV (whole, by a rename, so a reader
// never sees half of them), then sleeps for a minute.
func FakeClaude(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	script := "#!/bin/sh\nf=\"$" + FakeClaudeArgvEnv + "\"\n" +
		"for a in \"$@\"; do printf '%s\\0' \"$a\"; done > \"$f.tmp\"\nmv \"$f.tmp\" \"$f\"\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// ReadFakeClaudeArgv is the arguments the fake claude wrote to file, without
// the program's own name. It reports false until the file is there.
func ReadFakeClaudeArgv(file string) ([]string, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, false
	}
	if len(b) == 0 {
		return []string{}, true
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00"), true
}

// QuietClaude writes a program called claude into dir and returns dir, for
// the front of PATH for a whole test binary, so no test starts the real
// one: a server opens the harness, a Claude tab, when it starts. It answers
// `claude plugin ...` with nothing and otherwise sleeps for ten minutes.
func QuietClaude(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	script := "#!/bin/sh\n[ \"$1\" = plugin ] && exit 0\nexec sleep 600\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil {
		return "", err
	}
	return dir, nil
}
