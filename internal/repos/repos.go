// Package repos works out which repo a folder belongs to and gives
// each repo a colour that stays the same.
package repos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
)

// RootTimeout is how long Root waits for git before deciding a folder is
// not in a repository (a stalled mount, a lock git is stuck on). Its callers
// mostly ask once, so a project would go without its repo. It stays under the
// server's repoLimit.
// A variable so tests on a busy Mac can wait longer.
var RootTimeout = 2*time.Second + starting.Stall

// Root is the git root of dir, the main checkout's root for a worktree, or
// "" when dir is not in a repository. A folder outside git is not a repo.
// answered is false when git could not say (it timed out or is not
// installed), so the "" is a guess that is worth asking again later.
func Root(dir string) (root string, answered bool) {
	if dir == "" {
		return "", true
	}
	defer perflog.Ran("git")() // here, as askGit may never end
	type said struct {
		root     string
		answered bool
	}
	got, run, limit := make(chan said, 1), output, RootTimeout
	go func() {
		root, answered := askGit(dir, limit, run)
		got <- said{root, answered}
	}()
	late := time.NewTimer(limit + 2*pipeWait)
	defer late.Stop()
	select {
	case s := <-got:
		return s.root, s.answered
	case <-late.C:
		// Left frozen it would hold everything this program has open.
		starting.EndFrozen(limit * 3 / 4)
		return "", false // git never started: its own time limit begins once it has
	}
}

// pipeWait is how long git's output is read for once git has ended. Another
// program starting at the same moment can hold the pipe open, for ever if it
// never finishes starting.
const pipeWait = 500 * time.Millisecond

// output runs git, or is a test's.
var output = (*exec.Cmd).Output

// askGit is Root's question to git, run with output and stopped after limit.
func askGit(dir string, limit time.Duration, output func(*exec.Cmd) ([]byte, error)) (root string, answered bool) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	cmd.WaitDelay = pipeWait
	out, err := output(cmd)
	if errors.Is(err, exec.ErrWaitDelay) && strings.HasSuffix(string(out), "\n") {
		err = nil // that's all git said, with the pipe still held
	}
	if err != nil {
		var exit *exec.ExitError
		// git ran and said no (exit 128): not a repository. Anything else is no answer.
		return "", errors.As(err, &exit) && exit.ExitCode() > 0 && ctx.Err() == nil
	}
	common := strings.TrimSpace(string(out))
	if filepath.Base(common) != ".git" {
		// A bare repository or a layout we don't know: no checkout to name.
		return "", true
	}
	return filepath.Dir(common), true
}

// Colours is each repo's colour, saved at a path as {"<root>": "#7dcfff"}.
// It is safe for concurrent use, but only one process should write the file.
type Colours struct {
	path   string
	mu     sync.Mutex
	by     map[string]string
	saveMu sync.Mutex // one write of the file at a time
}

// Load reads the colours at path. A missing or unreadable file gives none.
func Load(path string) *Colours {
	c := &Colours{path: path, by: map[string]string{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("repos: reading %s: %v", path, err)
		}
		return c
	}
	if err := json.Unmarshal(data, &c.by); err != nil || c.by == nil {
		log.Printf("repos: %s is not usable (%v); starting again", path, err)
		c.by = map[string]string{}
	}
	return c
}

// Roots is every repo root that has a colour, sorted.
func (c *Colours) Roots() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Sorted(maps.Keys(c.by))
}

// For is root's colour. A repo without one takes the first of
// theme.RepoColours no repo has, and keeps it; once all are used the
// colours repeat in order. picked is true when root took its colour just
// now: For never writes the file, so the caller saves with Save.
func (c *Colours) For(root string) (colour string, picked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if col, ok := c.by[root]; ok {
		return col, false
	}
	used := map[string]bool{}
	for _, col := range c.by {
		used[col] = true
	}
	col := ""
	for _, p := range theme.RepoColours {
		if !used[p] {
			col = p
			break
		}
	}
	if col == "" {
		col = theme.RepoColours[len(c.by)%len(theme.RepoColours)]
	}
	c.by[root] = col
	return col, true
}

// Save writes the colours to the file as one step (see store.WriteFile).
// Writes are taken one at a time, and each writes the colours as they are
// when it starts, so the last to finish has every colour picked before it.
func (c *Colours) Save() error {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	c.mu.Lock()
	data, err := json.MarshalIndent(c.by, "", "  ")
	c.mu.Unlock()
	if err == nil {
		err = os.MkdirAll(filepath.Dir(c.path), 0o700)
	}
	if err == nil {
		err = store.WriteFile(c.path, data)
	}
	if err != nil {
		return fmt.Errorf("saving %s: %w", c.path, err)
	}
	return nil
}
