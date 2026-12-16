package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// guard refuses to go on unless every folder seed-demo writes to is a
// throwaway's: INOUT_STATE_DIR, INOUT_CONFIG_DIR and INOUT_DECISIONS_DIR
// set to full paths, INOUT_SOCKET empty (it is set inside A's own tabs),
// and none of them in or above A's real folders under home.
func guard(getenv func(string) string, home string) error {
	if s := getenv("INOUT_SOCKET"); s != "" {
		return fmt.Errorf("INOUT_SOCKET is set (%s), so this would talk to the InOut it points at: run seed-demo outside InOut, or with INOUT_SOCKET= in front", s)
	}
	real := map[string]string{
		"INOUT_STATE_DIR":     filepath.Join(home, ".local", "share", "inout"),
		"INOUT_CONFIG_DIR":    filepath.Join(home, ".config", "inout"),
		"INOUT_DECISIONS_DIR": filepath.Join(home, ".claude"),
	}
	for _, name := range []string{"INOUT_STATE_DIR", "INOUT_CONFIG_DIR", "INOUT_DECISIONS_DIR"} {
		dir := getenv(name)
		switch {
		case dir == "":
			return fmt.Errorf("%s isn't set: seed-demo only fills a throwaway InOut, so give it the throwaway's folders", name)
		case !filepath.IsAbs(dir):
			return fmt.Errorf("%s is %s: give a full path", name, dir)
		}
		// A link to one of A's folders counts as that folder.
		looks := []string{filepath.Clean(dir)}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			looks = append(looks, resolved)
		}
		for _, d := range looks {
			if inside(d, real[name]) {
				return fmt.Errorf("%s is %s, which is in %s, A's own: seed-demo only fills a throwaway", name, dir, real[name])
			}
			if inside(home, d) {
				return fmt.Errorf("%s is %s, which holds the home folder: give the throwaway's own folder", name, dir)
			}
		}
	}
	return nil
}

// foldCase says file names that differ only in case are the same file, as
// they are on a Mac's (and Windows') usual disks.
var foldCase = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

// inside reports whether path is dir or inside it, by name or because one
// of path's folders that exists is dir under another spelling (a different
// case, say). Both are clean.
func inside(path, dir string) bool {
	return within(path, dir) || sameAncestor(path, dir)
}

// within reports whether path is dir or inside it by name, ignoring case
// where file names do. Both are clean.
func within(path, dir string) bool {
	if path == dir || strings.HasPrefix(path, dir+string(filepath.Separator)) {
		return true
	}
	if !foldCase {
		return false
	}
	p := strings.Split(path, string(filepath.Separator))
	d := strings.Split(dir, string(filepath.Separator))
	if len(p) < len(d) {
		return false
	}
	for i := range d {
		if !strings.EqualFold(p[i], d[i]) {
			return false
		}
	}
	return true
}

// sameAncestor reports whether path, or a folder above it, is the same
// file as dir. Folders that don't exist are skipped.
func sameAncestor(path, dir string) bool {
	want, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for a := path; ; a = filepath.Dir(a) {
		if fi, err := os.Stat(a); err == nil && os.SameFile(fi, want) {
			return true
		}
		if filepath.Dir(a) == a {
			return false
		}
	}
}
