package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// countsFile is where the counts live, in the plugin's data folder.
const countsFile = "counts.json"

// counts is each tab's turn count, kept in counts.json so it survives the
// server restarting. It is not safe for concurrent use: the caller locks.
type counts struct {
	path string
	byID map[string]int
}

// loadCounts reads dir's counts.json. A missing file, or one that isn't what
// this wrote, gives no counts.
func loadCounts(dir string) *counts {
	c := &counts{path: filepath.Join(dir, countsFile), byID: map[string]int{}}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return c
	}
	var m map[string]int
	if json.Unmarshal(data, &m) == nil && m != nil {
		c.byID = m
	}
	return c
}

func (c *counts) get(tab string) int { return c.byID[tab] }

// add counts one more turn for tab and returns its new count.
func (c *counts) add(tab string) int {
	c.byID[tab]++
	return c.byID[tab]
}

func (c *counts) reset(tab string)  { c.byID[tab] = 0 }
func (c *counts) forget(tab string) { delete(c.byID, tab) }

// save writes the counts through a temporary file, so a crash half way
// leaves the old file.
func (c *counts) save() error {
	data, err := json.Marshal(c.byID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}
