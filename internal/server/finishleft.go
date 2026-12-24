package server

// This file keeps the last message of a session that was asked to finish up,
// as a file a new agent can carry on from. InOut writes it, not the session:
// writing outside its repo could stop it on a permission prompt.

import (
	"cmp"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// leftDir is where the sessions of project leave theirs: its own folder, which
// project_path gives, or InOut's for one at the top level.
func leftDir(project string) string {
	if project == "" {
		return filepath.Join(paths.StateDir(), "handovers")
	}
	return filepath.Join(paths.ProjectDir(project), "handovers")
}

// leftTitle is what tab r is called there: its key, unless its name starts with
// it, and its name.
func leftTitle(r store.TabRecord) string {
	name := claude.OneLine(r.Name)
	if r.Key != "" && name != r.Key && !strings.HasPrefix(name, r.Key+" ") {
		name = strings.TrimSpace(r.Key + " " + name)
	}
	return cmp.Or(cleanSecrets(name), "Session")
}

// leftFile is the file of tab r: its key and name, and enough of its id that
// two of one name are apart. Leaving again replaces it.
func leftFile(r store.TabRecord) string {
	name := strings.Join(strings.FieldsFunc(strings.ToLower(leftTitle(r)), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c)
	}), "-")
	if cut := []rune(name); len(cut) > 40 {
		name = strings.TrimRight(string(cut[:40]), "-")
	}
	return filepath.Join(leftDir(r.ProjectID), cmp.Or(name, "session")+"-"+r.ID[:min(len(r.ID), 6)]+".md")
}

// keepLeft writes said, the last message of the Claude in r, to its file. cwd
// is the folder it was in.
func keepLeft(r store.TabRecord, cwd, said string, now time.Time) {
	if said = strings.TrimSpace(said); said == "" {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", leftTitle(r))
	fmt.Fprintf(&b, "Where this session was when it was asked to finish up and stop, in its own words, on %s.\n\n", now.Format("2 January 2006 at 15:04"))
	fmt.Fprintf(&b, "- Folder: %s\n", cwd)
	if id := currentSession(r); id != "" {
		fmt.Fprintf(&b, "- Its conversation: Claude session %s\n", id)
	}
	fmt.Fprintf(&b, "\n%s\n", cleanSecrets(said))
	file := leftFile(r)
	err := os.MkdirAll(filepath.Dir(file), 0o700)
	if err == nil {
		err = store.WriteFile(file, []byte(b.String()))
	}
	if err != nil {
		log.Printf("server: can't keep where a session got to: %v", err)
	}
}
