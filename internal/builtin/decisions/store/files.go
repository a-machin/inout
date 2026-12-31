package store

import (
	"io/fs"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Opening a file or a folder can cost milliseconds: on a Mac with some
// security software, every open is looked at first, about 3ms each and more when the
// machine is busy, where asking for its size and time costs microseconds.
// With a thousand decisions that made a refresh take seconds. So what was
// read is kept, and each use asks the disk whether it is still the same:
// only what changed is opened again, and a change shows at the very next
// read.

// justWritten is how new a change must be for another to fall in the same
// moment, as the disk keeps time, and so go unseen. What changed that lately
// is read again next time.
const justWritten = 50 * time.Millisecond

// fileCache keeps the bytes of files and the listings of folders. Safe to
// use from more than one goroutine.
type fileCache struct {
	opens atomic.Int64 // how many files and folders were opened
	mu    sync.Mutex   // guards the maps, never held while reading the disk
	files map[string]keptFile
	dirs  map[string]keptDir
	now   func() time.Time // a field so a test needn't be quick
}

type keptFile struct {
	info fs.FileInfo
	data []byte
}

type keptDir struct {
	info    fs.FileInfo
	entries []os.DirEntry
}

func newFileCache() *fileCache {
	return &fileCache{files: map[string]keptFile{}, dirs: map[string]keptDir{}, now: time.Now}
}

// unchanged is whether two looks at a path saw the same file or folder. A
// file replaced by a rename is another file, whatever its size and time.
func unchanged(a, b fs.FileInfo) bool {
	return a.Size() == b.Size() && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}

// settled is whether what was seen at now is old enough to keep.
func settled(info fs.FileInfo, now time.Time) bool {
	return now.Sub(info.ModTime()) > justWritten
}

// ReadFile is os.ReadFile.
func (c *fileCache) ReadFile(path string) ([]byte, error) {
	// Looked at before it is read, so a change while reading is seen as
	// one next time.
	now := c.now()
	info, err := os.Stat(path)
	c.mu.Lock()
	kept, ok := c.files[path]
	if ok && (err != nil || !unchanged(kept.info, info)) {
		delete(c.files, path)
		ok = false
	}
	c.mu.Unlock()
	if ok {
		return slices.Clone(kept.data), nil
	}
	if err != nil {
		return nil, err
	}
	c.opens.Add(1)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if settled(info, now) {
		c.mu.Lock()
		c.files[path] = keptFile{info: info, data: slices.Clone(data)}
		c.mu.Unlock()
	}
	return data, nil
}

// ReadDir is os.ReadDir. Each entry's Info is asked of the disk when it is
// called, or was when the folder was listed: ask with os.Lstat for a file
// that may have been written in place since.
func (c *fileCache) ReadDir(dir string) ([]os.DirEntry, error) {
	now := c.now()
	info, err := os.Stat(dir)
	c.mu.Lock()
	kept, ok := c.dirs[dir]
	if ok && (err != nil || !unchanged(kept.info, info)) {
		delete(c.dirs, dir)
		ok = false
	}
	c.mu.Unlock()
	if ok {
		return slices.Clone(kept.entries), nil
	}
	if err != nil {
		return nil, err
	}
	c.opens.Add(1)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if settled(info, now) {
		c.mu.Lock()
		c.dirs[dir] = keptDir{info: info, entries: slices.Clone(entries)}
		c.mu.Unlock()
	}
	return entries, nil
}

var kept = newFileCache()

// ReadFile is os.ReadFile, opening the file only when it changed since it
// was last read.
func ReadFile(path string) ([]byte, error) { return kept.ReadFile(path) }

// ReadDir is os.ReadDir, opening the folder only when something in it was
// added, removed or replaced since it was last listed.
func ReadDir(dir string) ([]os.DirEntry, error) { return kept.ReadDir(dir) }

// Opens is how many files and folders ReadFile and ReadDir have opened in
// this process, so a test can say a refresh opens only what changed.
func Opens() int64 { return kept.opens.Load() }
