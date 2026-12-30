package main

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// How much is kept: the oldest go first.
const (
	keepFor  = 30 * 24 * time.Hour
	keepRuns = 1000
	keepSize = 10 << 20 // bytes
)

// record is one run of go test.
type record struct {
	At      int64  `json:"at"` // unix seconds, when it ended
	Commit  string `json:"commit"`
	Clean   bool   `json:"clean,omitempty"` // nothing was uncommitted
	Branch  string `json:"branch,omitempty"`
	Session string `json:"session,omitempty"` // the InOut tab, or the worktree
	// Flags are those that can change whether a test passes (testFlags), nil in a
	// run kept before they were.
	Flags    []string          `json:"flags"`
	Packages map[string]result `json:"packages"`
}

// result is a package's tests in a run. Skipped ones aren't in it.
type result struct {
	Pass []string            `json:"pass,omitempty"`
	Fail map[string][]string `json:"fail,omitempty"` // with the subtests that failed
}

func (r *result) fail(test string, parts []string) {
	if r.Fail == nil {
		r.Fail = map[string][]string{}
	}
	r.Fail[test] = parts
}

func (r result) empty() bool { return len(r.Pass)+len(r.Fail) == 0 }

// failure is a test that failed.
type failure struct {
	pkg, test string
	parts     []string
}

func (r record) failures() []failure {
	var out []failure
	for _, p := range slices.Sorted(maps.Keys(r.Packages)) {
		fails := r.Packages[p].Fail
		for _, test := range slices.Sorted(maps.Keys(fails)) {
			out = append(out, failure{p, test, fails[test]})
		}
	}
	return out
}

// storeDir is where the runs are, one file each, for the repo whose git folder
// is common.
func storeDir(common string) string { return filepath.Join(common, "inout-tests") }

const recordEnd = ".json.gz"

// save writes r in a file of its own, so runs that end together don't meet, and
// removes what is too old or too much.
func save(dir string, r record, now time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when it went well
	z := gzip.NewWriter(f)
	if err := errors.Join(json.NewEncoder(z).Encode(r), z.Close(), f.Close()); err != nil {
		return err
	}
	name := fmt.Sprintf("%019d-%d%s", now.UnixNano(), os.Getpid(), recordEnd)
	if err := os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	prune(dir, now)
	return nil
}

// saved is the store's files, newest first.
func saved(dir string) []fs.DirEntry {
	entries, _ := os.ReadDir(dir) // in order of name, which starts with the time
	entries = slices.DeleteFunc(entries, func(e fs.DirEntry) bool { return !strings.HasSuffix(e.Name(), recordEnd) })
	slices.Reverse(entries)
	return entries
}

func prune(dir string, now time.Time) {
	var size int64
	for i, e := range saved(dir) {
		at, _, _ := strings.Cut(e.Name(), "-")
		nanos, err := strconv.ParseInt(at, 10, 64)
		if err != nil {
			continue // not one of ours
		}
		if info, err := e.Info(); err == nil {
			size += info.Size()
		}
		if i >= keepRuns || size > keepSize || now.Sub(time.Unix(0, nanos)) > keepFor {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	// What a run that was killed left half written.
	left, _ := filepath.Glob(filepath.Join(dir, ".new-*"))
	for _, path := range left {
		if info, err := os.Stat(path); err == nil && now.Sub(info.ModTime()) > time.Hour {
			os.Remove(path)
		}
	}
}

// atOnce is how many files load reads at a time. Opening one can take two
// milliseconds on a Mac, which is two seconds for them all one by one.
const atOnce = 16

// load is every run kept, newest first. One that can't be read is left out.
func load(dir string) []record {
	files := saved(dir)
	runs := make([]*record, len(files))
	var wg sync.WaitGroup
	for n := range atOnce {
		wg.Go(func() {
			for i := n; i < len(files); i += atOnce {
				if r, err := read(filepath.Join(dir, files[i].Name())); err == nil {
					runs[i] = &r
				}
			}
		})
	}
	wg.Wait()
	var out []record
	for _, r := range runs {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out
}

func read(path string) (r record, err error) {
	f, err := os.Open(path)
	if err != nil {
		return r, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return r, err
	}
	err = json.NewDecoder(z).Decode(&r)
	return r, err
}
