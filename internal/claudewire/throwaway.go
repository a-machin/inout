package claudewire

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ThrowawayMark is a file scripts/throwaway puts in each throwaway InOut's
// folder, with the folder's own path in it.
const ThrowawayMark = ".inout-throwaway"

// executable is this program's path. A test makes it a throwaway's.
var executable = os.Executable

// KeptIn refuses a path outside the throwaway InOut this program belongs to,
// and is nil for any other InOut. A throwaway can be run with the user's own
// home, so that a real Claude is signed in, and its hooks in their settings
// would stop working once its folder is removed.
func KeptIn(path string) error {
	dir := throwaway()
	if dir == "" {
		return nil
	}
	if rel, err := filepath.Rel(dir, resolved(path)); err == nil && filepath.IsLocal(rel) {
		return nil
	}
	return fmt.Errorf("this is a throwaway InOut (%s) and %s is outside it, so nothing there was changed", dir, path)
}

// throwaway is the folder of the throwaway this program is from, or runs with
// the settings or state of, and "" when there is none.
func throwaway() string {
	exe, _ := executable()
	for _, p := range []string{exe, os.Getenv("INOUT_STATE_DIR"), os.Getenv("INOUT_CONFIG_DIR")} {
		if p == "" {
			continue
		}
		for dir := filepath.Dir(resolved(p)); ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, ThrowawayMark)); err == nil {
				return dir
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return ""
}

// resolved is path with the links in it followed, as far as it exists.
func resolved(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	for dir, rest := path, ""; ; dir, rest = filepath.Dir(dir), filepath.Join(filepath.Base(dir), rest) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		if dir == filepath.Dir(dir) {
			return path
		}
	}
}

// claudeHome is the folder claude keeps its MCP servers in.
func claudeHome() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); strings.TrimSpace(dir) != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return home
}
