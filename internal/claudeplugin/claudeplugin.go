// Package claudeplugin is the Claude Code mod InOut ships. The server writes
// it to the state folder at start and every tab's Claude loads it from there.
package claudeplugin

import (
	"embed"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/paths"
)

//go:embed all:plugin
var embedded embed.FS

// Dir is where Install puts the mod, and what each tab's CLAUDE_CODE_PLUGIN_DIRS names.
func Dir() string { return filepath.Join(paths.StateDir(), "claude-plugin") }

// shipped says whether a file (slash-separated, relative to the mod folder)
// is one Claude Code needs at run time. Tests, installed packages, generated
// types and the TypeScript config sit in the same folder for development and
// stay out of the install.
func shipped(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if part == "node_modules" {
			return false
		}
	}
	if strings.HasPrefix(rel, ".claude-plugin/types/") {
		return false
	}
	base := path.Base(rel)
	if base == "tsconfig.json" {
		return false
	}
	return !strings.HasSuffix(base, ".test.ts") && !strings.HasSuffix(base, ".test.tsx")
}

// Installed reports whether dir holds a whole mod, of whichever build. Install
// writes watch.ts last.
func Installed(dir string) bool {
	for _, f := range []string{".claude-plugin/plugin.json", "hooks/register.tsx", "hooks/watch.ts"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			return false
		}
	}
	return true
}

// Current reports whether dir holds this build's mod.
func Current(dir string) bool {
	same := true
	err := fs.WalkDir(embedded, "plugin", func(p string, d fs.DirEntry, err error) error {
		rel := strings.TrimPrefix(p, "plugin/")
		if err != nil || d.IsDir() || !shipped(rel) {
			return err
		}
		want, err := embedded.ReadFile(p)
		have, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		same = same && string(have) == string(want)
		return err
	})
	return same && err == nil
}

// Install makes dir hold exactly the shipped mod: files that differ are
// rewritten, and anything else in dir is removed.
func Install(dir string) error {
	want := map[string]bool{}
	err := fs.WalkDir(embedded, "plugin", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, "plugin/")
		if !shipped(rel) {
			return nil
		}
		want[filepath.FromSlash(rel)] = true
		data, err := embedded.ReadFile(p)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if have, err := os.ReadFile(dst); err == nil && string(have) == string(data) {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return replace(dir, dst, data)
	})
	if err != nil {
		return err
	}
	var stale []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if !want[rel] {
			stale = append(stale, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range stale {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	return removeEmptyDirs(dir)
}

// replace puts data at dst whole or not at all, by way of a file in dir, which the
// next Install removes if this one is killed.
func replace(dir, dst string, data []byte) error {
	f, err := os.CreateTemp(dir, ".new-")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), dst)
}

// removeEmptyDirs removes folders under root with nothing in them.
func removeEmptyDirs(root string) error {
	var dirs []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Remove(dirs[i]) // fails, harmlessly, when not empty
	}
	return nil
}
