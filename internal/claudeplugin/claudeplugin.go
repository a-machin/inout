// Package claudeplugin is the Claude Code mod InOut ships. The server writes
// it to the state folder at start and every tab's Claude loads it from there.
package claudeplugin

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/paths"
)

//go:embed all:plugin
var embedded embed.FS

// Dir is where Install puts the mod, and what each tab's CLAUDE_CODE_PLUGIN_DIRS
// names. It's named after what the mod says, so a build with another mod has a
// folder of its own: an open Claude loads its mod again when the files change, and
// a message the old copy was about to give it would be lost. The folders of earlier
// builds stay, as a Claude or a shell that's open may be using one.
func Dir() string { return filepath.Join(paths.StateDir(), dirName+"-"+digest()) }

// dirName is the whole name builds before 30 December 2026 gave it.
const dirName = "claude-plugin"

// Ours reports whether dir is where some build puts its mod.
func Ours(dir string) bool {
	name := filepath.Base(dir)
	return filepath.Dir(dir) == filepath.Clean(paths.StateDir()) && (name == dirName || strings.HasPrefix(name, dirName+"-"))
}

// digest is short for what is in this build's mod.
var digest = sync.OnceValue(func() string {
	h := sha256.New()
	fs.WalkDir(embedded, "plugin", func(p string, d fs.DirEntry, err error) error {
		if rel := strings.TrimPrefix(p, "plugin/"); err == nil && !d.IsDir() && shipped(rel) {
			data, _ := embedded.ReadFile(p)
			fmt.Fprintf(h, "%s %d\n%s", rel, len(data), data)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
})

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
// rewritten, and anything else in dir is removed. A dir that has it whole is left
// as it is, with what Claude Code has put there. Several may be at it at once: the
// server, and each tab that starts.
func Install(dir string) error {
	if Current(dir) {
		return nil
	}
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
			if errors.Is(err, fs.ErrNotExist) {
				return nil // another has put it in place, or removed it
			}
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if !want[rel] && !strings.HasPrefix(rel, newFile) { // one may be another Install's
			stale = append(stale, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range stale {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return removeEmptyDirs(dir)
}

// newFile starts the name of a file replace hasn't put in place yet.
const newFile = ".new-"

// replace puts data at dst whole or not at all, by way of a file in dir.
func replace(dir, dst string, data []byte) error {
	f, err := os.CreateTemp(dir, newFile)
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
