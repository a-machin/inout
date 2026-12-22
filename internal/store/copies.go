package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// copiesKept is how long a dated copy is kept.
const copiesKept = 14 * 24 * time.Hour

// CopyAtStart copies the file at path into dir, named for the moment now,
// unless the newest copy there is the same, and deletes copies older than 14
// days, but never the newest two: after a long break the newest may be of a
// file that was damaged meanwhile. A path with no file is left alone.
func CopyAtStart(path, dir string, now time.Time) error {
	return copyDated(path, dir, "2006-01-02T150405.000", now)
}

// CopyDaily is CopyAtStart named for now's day, and does nothing when that
// day has its copy.
func CopyDaily(path, dir string, now time.Time) error {
	if _, err := os.Stat(copyName(path, dir, now.Format(time.DateOnly))); err == nil {
		return nil
	}
	return copyDated(path, dir, time.DateOnly, now)
}

// copyName is the copy of path in dir dated when: tabs-<when>.json for tabs.json.
func copyName(path, dir, when string) string {
	ext := filepath.Ext(path)
	return filepath.Join(dir, strings.TrimSuffix(filepath.Base(path), ext)+"-"+when+ext)
}

func copyDated(path, dir, layout string, now time.Time) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	copies, err := datedCopies(path, dir)
	if err != nil {
		return err
	}
	same := false
	if n := len(copies); n > 0 && layout != time.DateOnly {
		// A server that starts over and over doesn't fill the disk.
		last, err := os.ReadFile(copies[n-1].path)
		same = err == nil && bytes.Equal(last, b)
	}
	if !same {
		if err := WriteFile(copyName(path, dir, now.Format(layout)), b); err != nil {
			return err
		}
		if copies, err = datedCopies(path, dir); err != nil {
			return err
		}
	}
	var errs []error
	for i, c := range copies {
		if i < len(copies)-2 && now.Sub(c.at) > copiesKept {
			errs = append(errs, os.Remove(c.path))
		}
	}
	return errors.Join(errs...)
}

type datedCopy struct {
	path string
	at   time.Time // when it was written
}

// datedCopies is the copies of path in dir, oldest first.
func datedCopies(path, dir string) ([]datedCopy, error) {
	found, err := filepath.Glob(copyName(path, dir, "*"))
	if err != nil {
		return nil, err
	}
	var out []datedCopy
	for _, f := range found {
		if info, err := os.Stat(f); err == nil {
			out = append(out, datedCopy{f, info.ModTime()})
		}
	}
	slices.SortFunc(out, func(a, b datedCopy) int { return a.at.Compare(b.at) })
	return out, nil
}
