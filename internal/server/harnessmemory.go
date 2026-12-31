package server

// This file tidies a memory.md, the harness's or a repo's, before the agent
// that keeps it starts: a "For
// now" entry that is over moves to memory-ended.md, and one that doesn't say
// when it ends is given an end.

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	memoryForNow = "## For now"
	memoryDay    = "2006-01-02"
	// memoryDays is how long an entry that doesn't say when it ends is kept.
	memoryDays = 14
)

// memoryUntil is the end of an entry: "(until 2026-12-31)" or "(until
// project some-id is archived)", at the end of a line.
var memoryUntil = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile("\\(until (?:(\\d{4}-\\d{2}-\\d{2})|project `?([^\\s`]+)`? is archived)\\)\\.?\\s*$")
})

// memoryHeading is a heading that ends the "For now" section.
var memoryHeading = regexp.MustCompile(`^##?\s`)

// tidyMemoryIn tidies memory.md in dir. The ended entries are saved
// before they are taken out of memory.md, so a failure in between can
// leave one in both files but never in neither.
func tidyMemoryIn(dir string, now time.Time, archived func(id string) bool) error {
	path := filepath.Join(dir, "memory.md")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	memory, ended := tidyMemory(string(b), now, archived)
	if ended != "" {
		if err := addEnded(filepath.Join(dir, "memory-ended.md"), ended, now); err != nil {
			return err
		}
	}
	if memory == string(b) {
		return nil
	}
	return store.WriteFile(path, []byte(memory))
}

// addEnded adds entries to the end of the file at path, under now's day.
func addEnded(path, entries string, now time.Time) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(b)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	heading := "## Ended " + now.Format(memoryDay) + "\n"
	if i := strings.LastIndex("\n"+text, "\n## "); i < 0 || !strings.HasPrefix(text[i:], heading) {
		if text != "" {
			text += "\n"
		}
		text += heading
	}
	return store.WriteFile(path, []byte(text+entries))
}

// tidyMemory is memory, the text of a memory.md, without the "For now"
// entries that are over at now, and those entries. An entry with no end
// that can be read is given one. archived is whether the project with an id
// is archived, or isn't a project at all.
func tidyMemory(memory string, now time.Time, archived func(id string) bool) (kept, ended string) {
	var keep, end strings.Builder
	lines := strings.SplitAfter(memory, "\n")
	forNow := false
	for i := 0; i < len(lines); {
		line := lines[i]
		if memoryHeading.MatchString(line) {
			forNow = strings.TrimSpace(line) == memoryForNow
		}
		if !forNow || !strings.HasPrefix(line, "- ") {
			keep.WriteString(line)
			i++
			continue
		}
		n := entryLines(lines[i:])
		entry := lines[i : i+n]
		i += n
		over, found := memoryOver(entry, now, archived)
		switch {
		case over:
			end.WriteString(strings.Join(entry, ""))
			if !strings.HasSuffix(entry[n-1], "\n") {
				end.WriteString("\n")
			}
		case found:
			keep.WriteString(strings.Join(entry, ""))
		default:
			text := strings.TrimRight(line, " \t\r\n")
			newline := line[len(strings.TrimRight(line, "\r\n")):]
			keep.WriteString(text + " (until " + now.AddDate(0, 0, memoryDays).Format(memoryDay) + ")" + newline)
			keep.WriteString(strings.Join(entry[1:], ""))
		}
	}
	return keep.String(), end.String()
}

// entryLines is how many of lines the entry starting at the first one
// takes: that line and the indented ones under it, with any blank lines
// between them.
func entryLines(lines []string) int {
	n := 1
	for i := 1; i < len(lines); i++ {
		switch {
		case strings.TrimSpace(lines[i]) == "":
		case strings.HasPrefix(lines[i], " ") || strings.HasPrefix(lines[i], "\t"):
			n = i + 1
		default:
			return n
		}
	}
	return n
}

// memoryOver is whether entry is over at now, and whether it says when it
// ends: on its own line or, failing that, its last one. The day it names is
// its last, in now's time zone.
func memoryOver(entry []string, now time.Time, archived func(id string) bool) (over, found bool) {
	for _, line := range []string{entry[0], entry[len(entry)-1]} {
		m := memoryUntil().FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if m[2] != "" {
			return archived(m[2]), true
		}
		if _, err := time.Parse(memoryDay, m[1]); err == nil {
			return now.Format(memoryDay) > m[1], true
		}
	}
	return false, false
}

// projectOver is whether the project with id is archived. One that never was
// counts, as it never will be archived. One missing from the list but with
// its folder still there doesn't: the list was lost (see loadProjects). With
// no list open to ask, none is.
func (s *Server) projectOver(id string) bool {
	if s.work == nil {
		return false
	}
	p, ok := s.work.Get(id)
	if ok {
		return p.Archived
	}
	_, err := os.Stat(paths.ProjectDir(id))
	return errors.Is(err, os.ErrNotExist)
}
