package repo

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// maxSize is the biggest file tracked. Instruction files are text a person
// or a Claude wrote; anything over this is something else.
const maxSize = 1 << 20

// Skipped is a file or folder that stayed out of a commit, and why.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// file is a tracked file as it is on disk, or as it is kept: with what is
// hidden in it blanked.
type file struct {
	mode string // git's: 100644 or 100755
	data []byte
}

// found is what a walk of the listed paths came to.
type found struct {
	key     []byte // see hideKey
	files   map[string]file
	skipped map[string]string // path to reason
	// kept are the skipped paths that are still there but couldn't be read
	// this time, so what was last committed for them stands.
	kept []string
	// hidden are the values blanked in files, longest first, less the short
	// ones: see Scrub.
	hidden []string
}

// keeps is whether rel is at or below a path in kept.
func (f *found) keeps(rel string) bool {
	return slices.ContainsFunc(f.kept, func(k string) bool { return rel == k || strings.HasPrefix(rel, k+"/") })
}

func (f *found) skippedList() []Skipped {
	var out []Skipped
	for p, why := range f.skipped {
		out = append(out, Skipped{p, why})
	}
	slices.SortFunc(out, func(a, b Skipped) int { return strings.Compare(a.Path, b.Path) })
	return out
}

func (f *found) skip(rel, why string) { f.skipped[rel] = why }

func (f *found) keep(rel, why string) {
	f.skip(rel, why)
	f.kept = append(f.kept, rel)
}

const (
	symlink    = "it is a symlink"
	tooBig     = "it is over 1 MiB"
	notRegular = "it isn't a regular file"
	unreadable = "it can't be read"
	aFolder    = "it is a folder: end its line in the list with /**"
)

// walk reads the files l lists under home. It opens only the folders the
// list names, never the rest of home. key is the one for what is hidden.
func walk(home string, l list, key []byte) *found {
	f := &found{key: key, files: map[string]file{}, skipped: map[string]string{}}
	for _, in := range l.include {
		f.descend(home, l, "", in.names, in.below)
	}
	return f
}

// descend follows names down from the folder at rel to what a line lists.
func (f *found) descend(home string, l list, rel string, names []string, below bool) {
	if len(names) == 0 {
		if below {
			f.below(home, l, rel)
		} else {
			f.one(home, l, rel)
		}
		return
	}
	next := []string{names[0]}
	if strings.ContainsAny(names[0], "*?[\\") {
		next = nil
		entries, err := os.ReadDir(filepath.Join(home, rel))
		if err != nil {
			f.failed(rel, err)
			return
		}
		for _, e := range entries {
			if ok, _ := path.Match(names[0], e.Name()); ok {
				next = append(next, e.Name())
			}
		}
	}
	for _, n := range next {
		at := path.Join(rel, n)
		info, err := os.Lstat(filepath.Join(home, at))
		switch {
		case err != nil:
			f.failed(at, err)
		case info.Mode()&fs.ModeSymlink != 0:
			// Worth a word unless it plainly leads somewhere without what the
			// line lists. A broken one may lead to a disk that isn't there now.
			full, rest := filepath.Join(home, at), path.Join(names[1:]...)
			if strings.ContainsAny(rest, "*?[\\") || !exists(full) || exists(filepath.Join(full, rest)) {
				f.keep(at, symlink)
			}
		case info.IsDir() || len(names) == 1 && !below:
			f.descend(home, l, at, names[1:], below)
		}
	}
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// failed notes a path that couldn't be read. One that isn't there is no
// failure.
func (f *found) failed(rel string, err error) {
	if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
		f.keep(rel, unreadable)
	}
}

// below reads every file below the folder at rel.
func (f *found) below(home string, l list, rel string) {
	entries, err := os.ReadDir(filepath.Join(home, rel))
	if err != nil {
		f.failed(rel, err)
		return
	}
	// The folder a line names can be one that is never tracked itself.
	if why := l.refuses(rel); why == hookScript || why == gitFolder {
		f.skip(rel, why)
		return
	}
	for _, e := range entries {
		at := path.Join(rel, e.Name())
		if !e.IsDir() {
			f.one(home, l, at)
			continue
		}
		switch why := l.refuses(at); why {
		case "":
			f.below(home, l, at)
		case leftOut, junk:
		default:
			f.skip(at, why)
		}
	}
}

// one reads the file at rel.
func (f *found) one(home string, l list, rel string) {
	switch why := l.refuses(rel); why {
	case "":
	case leftOut, junk:
		return
	default:
		f.skip(rel, why)
		return
	}
	full := filepath.Join(home, rel)
	info, err := os.Lstat(full)
	switch {
	case err != nil:
		f.failed(rel, err)
		return
	case info.Mode()&fs.ModeSymlink != 0:
		f.keep(rel, symlink)
		return
	case info.IsDir():
		f.skip(rel, aFolder)
		return
	case !info.Mode().IsRegular():
		f.keep(rel, notRegular)
		return
	}
	got, ok, err := readFile(full)
	switch {
	case err != nil:
		f.failed(rel, err)
	case !ok:
		f.keep(rel, tooBig)
	default:
		b, why := hide(rel, f.key, got.data)
		if why != "" {
			f.keep(rel, why)
			return
		}
		f.files[rel] = file{got.mode, b.data}
		f.hid(b)
	}
}

// hid notes the values blanked in a file.
func (f *found) hid(b blanked) {
	for _, raw := range b.real {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			s = string(raw)
		}
		// In "Bearer abc123" the secret is the second word. A path is in too
		// much else, and is no secret.
		for i, part := range append([]string{s}, strings.Fields(s)...) {
			if len(part) >= shortest && !strings.HasPrefix(part, "/") && !strings.HasPrefix(part, "~") && (i == 0 || strings.ContainsAny(part, "0123456789")) {
				f.hidden = append(f.hidden, part)
			}
		}
	}
	// One value can be the start of another.
	slices.SortFunc(f.hidden, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
}

// readFile reads a file that isn't a symlink. ok is false when it is too big
// to track.
func readFile(full string) (got file, ok bool, err error) {
	in, err := os.OpenFile(full, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return file{}, false, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return file{}, false, err
	}
	data, err := io.ReadAll(io.LimitReader(in, maxSize+1))
	if err != nil || len(data) > maxSize {
		return file{}, false, err
	}
	mode := "100644"
	if info.Mode()&0o100 != 0 {
		mode = "100755"
	}
	return file{mode, data}, true, nil
}
