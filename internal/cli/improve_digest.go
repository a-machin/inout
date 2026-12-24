package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/improve/digest"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/settings"
)

var improveDigestFlags = []flagDoc{
	{"--since", "<time>", "How far back to go: days (7d) or hours (36h). 7d if not given"},
	{"--out", "<file>", "Write it to this file instead of printing it"},
	{"--no-excerpts", "", "Leave out every quote: counts and labels only (as when improvements.excerpts is off, the default)"},
}

var improveDigestUsage = usage{
	what: "Turns the week's Claude transcripts into one short markdown file: corrections, interruptions, rejected calls, errors " +
		"and repeated work, counted. When improvements.excerpts is on, it has a few redacted lines of what you typed too. It runs on this machine, uses no AI and sends nothing anywhere.",
	forms:    []string{"inout improve digest " + synopsis(improveDigestFlags)},
	flags:    improveDigestFlags,
	examples: []string{"inout improve digest --out digest.md", "inout improve digest --since 14d --no-excerpts"},
}

// maxSince is the furthest back a digest goes, so a slip in --since can't
// overflow the date.
const maxSince = 3650 * 24 * time.Hour

// sinceDuration reads --since: a number of days (7d) or a Go duration (36h).
func sinceDuration(s string) (time.Duration, bool) {
	var d time.Duration
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n > int(maxSince/(24*time.Hour)) {
			return 0, false
		}
		d = time.Duration(n) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil {
			return 0, false
		}
	}
	return d, d > 0 && d <= maxSince
}

// improveDigest is `inout improve digest`: the week's transcripts under
// ~/.claude/projects as one short redacted markdown file, on stdout or in
// --out. It returns 1 when it can't read or write, 2 for a usage mistake.
func improveDigest(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "improve digest"
	fail := failer(name, stderr)
	given, rest, err := improveArgs(args, improveDigestFlags)
	if err == nil && len(rest) > 0 {
		err = fmt.Errorf("takes no arguments but its flags, not %s", rest[0])
	}
	since, out := 7*24*time.Hour, ""
	for _, value := range given["--since"] {
		var ok bool
		if since, ok = sinceDuration(value); !ok && err == nil {
			err = fmt.Errorf("--since takes days (7d) or hours (36h), not %q", value)
		}
	}
	for _, value := range given["--out"] {
		if out = value; out == "" && err == nil {
			err = errors.New("--out needs <file>")
		}
	}
	if err != nil {
		return refuse(stderr, name, err.Error(), improveDigestUsage)
	}
	quote := len(given["--no-excerpts"]) == 0
	// A settings file that can't be read may be one that switches quotes off.
	if s, err := settings.Load(paths.Settings()); err != nil || !s.Improvements.Excerpts {
		quote = false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err.Error())
	}
	now := time.Now()
	d, err := digest.Build(ctx, digest.Options{
		Reader:   readers.Claude(home),
		Outputs:  filepath.Join(home, ".claude", "projects"),
		Since:    now.Add(-since),
		Now:      now,
		Excerpts: quote,
		Skip:     paths.Improvements(),
	})
	if err != nil {
		return fail(err.Error())
	}
	if out == "" {
		_, err = stdout.Write(d.Markdown())
	} else {
		err = writeWhole(out, d.Markdown())
	}
	if err != nil {
		return fail(err.Error())
	}
	return 0
}

// writeWhole writes data to path through a file beside it, making the
// folder, so nobody reads half of it. Only the user can read it.
func writeWhole(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Already mode 0600, and a name of its own.
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
