package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
)

var hashSuffix = onuse.Pattern(`-[0-9a-f]{8}$`)

// RepoName is a repository's name from its store folder: the folder less its
// eight-character hash. It is the name decisions_get's repo argument takes.
func RepoName(folder string) string { return hashSuffix().ReplaceAllString(folder, "") }

// RepoKey is a folder name for a repository, from its git common directory
// (absolute): the repository's folder name plus eight hex characters of a
// hash of the path. It gives the same answer as the mod, so both sides open the same folder.
func RepoKey(commonDir string) string {
	trimmed := strings.TrimRight(commonDir, "/")
	parent := trimmed
	if strings.HasSuffix(trimmed, "/.git") {
		parent = trimmed[:len(trimmed)-len("/.git")]
	}
	name := parent
	if i := strings.LastIndex(parent, "/"); i >= 0 {
		name = parent[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		case r > 0xFFFF:
			// The mod's regular expression works on UTF-16 units, so a
			// character outside the basic plane is two of them.
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	sum := sha256.Sum256([]byte(trimmed))

	return b.String() + "-" + hex.EncodeToString(sum[:4])
}

// Root is the folder all decisions live under: INOUT_DECISIONS_DIR when it is
// set to an absolute path, else ~/.claude/decisions. A throwaway InOut points both InOut and this
// plugin at its own folder so neither touches the person's real store.
func Root(home string) string {
	if d := os.Getenv("INOUT_DECISIONS_DIR"); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(home, ".claude", "decisions")
}

// Dir is the folder this repository's decisions live in, shared by all its
// worktrees: ~/.claude/decisions/<key>, with the key from git's common
// directory, or from the working folder when it isn't in a repository.
func Dir(home, cwd string) (string, error) {
	if home == "" {
		return "", fmt.Errorf("no home folder to keep decisions under")
	}
	key := cwd
	cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	cmd.Dir = cwd
	if out, err := cmd.Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			key = s
		}
	}

	return filepath.Join(Root(home), RepoKey(key)), nil
}
