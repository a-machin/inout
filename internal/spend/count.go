package spend

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// This file counts InOut's own model calls: numbers, and never a word of what
// was asked or answered, nor which tab or project it was for.

const (
	dayLayout = "2006-01-02"
	// daysKept is how many days of calls Trim leaves.
	daysKept = 35
	// daysMeant is how many days back PerDay looks.
	daysMeant = 7
)

// Tokens is what one call used, as the agent reported it.
type Tokens struct {
	In         int `json:"in"`
	Out        int `json:"out"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
}

// Sum is all of them together.
func (t Tokens) Sum() int { return t.In + t.Out + t.CacheRead + t.CacheWrite }

// Call is one line of the count.
type Call struct {
	Day   string `json:"day"`
	Use   Use    `json:"use"`
	Asked bool   `json:"asked,omitempty"` // by the user, so low doesn't stop it
	Model string `json:"model"`
	Tokens
}

// add puts c at the end of file, in one write so that two programs' lines
// never mix.
func add(file string, c Call) error {
	if file == "" || c.Sum() == 0 {
		return nil
	}
	line, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// Mean is what InOut's own calls come to in a day.
type Mean struct {
	Calls, Tokens int
	Days          int // how many it's the mean of, 0 when there's nothing to go on
}

// PerDay is what low would have saved a day: the mean of the full days before
// now, of the last seven, that have a call InOut made by itself. Its tokens
// leave out text read again from the cache, which costs a tenth as much.
func PerDay(file string, now time.Time) (Mean, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Mean{}, nil
	}
	if err != nil {
		return Mean{}, err
	}
	first, today := now.AddDate(0, 0, -daysMeant).Format(dayLayout), now.Format(dayLayout)
	// The first day counted may have begun part way through it.
	began := ""
	for c := range calls(data) {
		if began == "" || c.Day < began {
			began = c.Day
		}
	}
	var m Mean
	seen := map[string]bool{}
	for c := range calls(data) {
		if c.Asked || c.Day < first || c.Day >= today || c.Day == began {
			continue
		}
		seen[c.Day] = true
		m.Calls++
		m.Tokens += c.In + c.Out + c.CacheWrite
	}
	if m.Days = len(seen); m.Days > 0 {
		half := m.Days / 2
		m.Calls, m.Tokens = (m.Calls+half)/m.Days, (m.Tokens+half)/m.Days
	}
	return m, nil
}

// calls is each line of data that can be read.
func calls(data []byte) func(yield func(Call) bool) {
	return func(yield func(Call) bool) {
		lines := bufio.NewScanner(bytes.NewReader(data))
		for lines.Scan() {
			var c Call
			if json.Unmarshal(lines.Bytes(), &c) == nil && c.Day != "" && !yield(c) {
				return
			}
		}
	}
}

// Trim takes the calls older than daysKept out of file. Only the server calls
// it, as it starts, before anything that could be adding to it.
func Trim(file string, now time.Time) error {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	oldest := now.AddDate(0, 0, -daysKept).Format(dayLayout)
	var keep bytes.Buffer
	dropped := false
	for c := range calls(data) {
		if c.Day < oldest {
			dropped = true
			continue
		}
		line, err := json.Marshal(c)
		if err != nil {
			return err
		}
		keep.Write(append(line, '\n'))
	}
	if !dropped {
		return nil
	}
	temp := file + ".tmp"
	if err := os.WriteFile(temp, keep.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(temp, file)
}
