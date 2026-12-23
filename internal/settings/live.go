package settings

import (
	"os"
	"sync"
	"time"
)

// Live is the settings in the file at path as they are each time it's
// called, for a program that isn't told when they change: the forum, the
// board, notes. Each call looks at the file's time and size, and reads it only when one has
// changed. A file that can't be read leaves them as they were.
func Live(path string) func() Settings {
	var (
		mu    sync.Mutex
		known bool
		at    time.Time
		size  int64
		set   Settings
	)
	return func() Settings {
		mu.Lock()
		defer mu.Unlock()
		var now time.Time
		var bytes int64
		if fi, err := os.Stat(path); err == nil {
			now, bytes = fi.ModTime(), fi.Size()
		}
		switch {
		case !known:
			set, _ = Load(path) // the defaults when it can't be read
		case !now.Equal(at) || bytes != size:
			set, _ = Reload(path, set) // as it was when it can't
		}
		known, at, size = true, now, bytes
		return set
	}
}
