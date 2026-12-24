package repo

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/paths"
)

// defaultList is the list a new repo starts with.
const defaultList = `# The files InOut keeps the history of. Edit this list to change it.
#
# One path a line, relative to your home folder.
#   *   any one name, or part of one
#   **  everything below, only at the end of a line
#   !   leaves out what matches
#
# Files that look like secrets (*.env, *token*, *secret*, *credential*,
# telegram*), hook scripts, transcripts and symlinks stay out whatever is
# written here. "inout improve commit" names what it leaves out.
#
# Taking a line out stops new commits of those files. The files themselves
# and their history stay.

.claude/CLAUDE.md
.claude/settings.json
.claude/skills/**
!.claude/skills/synced/**
.claude/projects/*/memory/**
.config/inout/roles/**
.config/inout/settings.json
`

// list is which files are tracked.
type list struct {
	include []include
	exclude [][]string
}

// include is one line of the list: a path whose names may hold *, and
// whether it is everything below that path rather than the path itself.
type include struct {
	names []string
	below bool
}

func listFile() string { return filepath.Join(paths.Instructions(), "track") }

// readList reads the repo's list, or the default one when it has none.
func readList() (list, error) {
	data, err := os.ReadFile(listFile())
	if os.IsNotExist(err) {
		return parseList(defaultList)
	}
	if err != nil {
		return list{}, err
	}
	l, err := parseList(string(data))
	if err != nil {
		return list{}, fmt.Errorf("%s: %w", listFile(), err)
	}
	return l, nil
}

func parseList(text string) (list, error) {
	var l list
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		bad := func(why string) (list, error) {
			return list{}, fmt.Errorf("line %d, %q: %s", i+1, line, why)
		}
		pattern, out := strings.CutPrefix(line, "!")
		names := strings.Split(strings.TrimSuffix(pattern, "/"), "/")
		for _, n := range names {
			if n == "" || n == "." || n == ".." {
				return bad("give a path relative to the home folder, with no . or .. in it")
			}
			if _, err := path.Match(n, ""); err != nil {
				return bad("the pattern isn't complete")
			}
		}
		if out {
			l.exclude = append(l.exclude, names)
			continue
		}
		in := include{names: names}
		if last := len(names) - 1; names[last] == "**" {
			in.names, in.below = names[:last], true
		}
		if slices.Contains(in.names, "**") {
			return bad("** only works at the end of a line")
		}
		if len(in.names) == 0 || strings.ContainsAny(in.names[0], "*?[") {
			return bad("start with a folder's name, or the whole home folder would be read")
		}
		l.include = append(l.include, in)
	}
	return l, nil
}

// matches is whether the file at names is one this line covers.
func (in include) matches(names []string) bool {
	if len(names) < len(in.names) || in.below == (len(names) == len(in.names)) {
		return false
	}
	return matchNames(in.names, names[:len(in.names)])
}

// matchNames is whether each name fits its pattern. ** fits any number of
// names, none included.
func matchNames(pattern, names []string) bool {
	if len(pattern) == 0 {
		return len(names) == 0
	}
	if pattern[0] == "**" {
		for i := range len(names) + 1 {
			if matchNames(pattern[1:], names[i:]) {
				return true
			}
		}
		return false
	}
	if len(names) == 0 {
		return false
	}
	ok, _ := path.Match(pattern[0], names[0])
	return ok && matchNames(pattern[1:], names[1:])
}

// Why a path stays out.
const (
	notListed   = "it isn't on the list of tracked files"
	leftOut     = "the list leaves it out"
	junk        = "it is never worth tracking"
	hookScript  = "hook scripts are never tracked"
	transcript  = "transcripts are never tracked"
	looksSecret = "its name looks like a secret"
	gitFolder   = "it is git's own folder"
)

var (
	junkNames   = []string{".ds_store", "node_modules"}
	secretNames = []string{"*.env", "*token*", "*secret*", "*credential*", "telegram*"}
)

// refuses is why the file or folder at rel stays out, or "" when it may be
// tracked. It goes by name alone.
func (l list) refuses(rel string) string {
	names := strings.Split(rel, "/")
	lower := strings.Split(strings.ToLower(rel), "/")
	switch {
	case slices.Contains(lower, ".git"), slices.Contains(lower, "instructions.git"), slices.Contains(lower, "hide-key"):
		return gitFolder
	case matchNames([]string{".claude", "hooks", "**"}, lower):
		return hookScript
	case matchNames([]string{".claude", "projects", "**", "*.jsonl"}, lower):
		return transcript
	}
	for _, n := range lower {
		if slices.Contains(junkNames, n) {
			return junk
		}
	}
	listed := false
	for _, in := range l.include {
		if !in.matches(names) {
			continue
		}
		listed = true
		// A listed folder's own name doesn't count: a project folder is named
		// after its repo, and one called token-service would lose its memory.
		from := len(in.names)
		if !in.below {
			from--
		}
		for _, n := range lower[from:] {
			for _, secret := range secretNames {
				if ok, _ := path.Match(secret, n); ok {
					return looksSecret
				}
			}
		}
	}
	if !listed {
		return notListed
	}
	for _, out := range l.exclude {
		// What is below a folder left out is left out with it.
		for i := range names {
			if matchNames(out, names[:i+1]) {
				return leftOut
			}
		}
	}
	return ""
}
