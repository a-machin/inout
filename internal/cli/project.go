package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/projectfolder"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/setups"
	"github.com/AaronMachin/inout/internal/version"
)

// This file is `inout project export`: a project written out as a plain folder.

var (
	projectExportFlags = []flagDoc{{"--my-notes", "", "Take your own notes about the project too, not only the project's"}}

	projectExportUsage = usage{
		what:     "Writes a project to a new folder of plain files you can read without InOut: what it's for, its notes, forum, board, decisions and settings, its other markdown, and a page on where each session got to. It takes out what looks like a password and says where each was. Conversations aren't in it. The project stays as it is, and nothing is sent anywhere. With no folder it is ~/<project>-project.",
		forms:    []string{"inout project export <project> [<folder>] " + synopsis(projectExportFlags)},
		flags:    projectExportFlags,
		examples: []string{`inout project export "Recipe app"`, "inout project export recipe-app ~/Desktop/recipe --my-notes"},
	}
	projectUsage = usage{
		what:     "Writes a project to a plain folder you can read without InOut.",
		forms:    []string{"inout project export <project> [<folder>]"},
		examples: []string{`inout project export "Recipe app"`},
	}
)

// projectCmd is one run of inout project.
type projectCmd struct {
	out, err io.Writer
	home     string
	source   projectfolder.Source
}

// Project is `inout project`.
func Project(args []string, stdout, stderr io.Writer) int {
	home, _ := os.UserHomeDir()
	c := projectCmd{out: stdout, err: stderr, home: home, source: projectfolder.Source{
		State: paths.StateDir(), Decisions: decisionsFolder(home), OS: osWords(runtime.GOOS), Version: version.Version, Now: time.Now(),
		Branch: func(dir string) string { return gitSays(dir, "branch", "--show-current") },
		Remote: func(dir string) string { return gitSays(dir, "remote", "get-url", "origin") },
	}}
	return c.run(args)
}

func osWords(goos string) string {
	switch goos {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	}
	return goos
}

// decisionsFolder is where the decisions plugin keeps them.
func decisionsFolder(home string) string {
	if dir := os.Getenv("INOUT_DECISIONS_DIR"); dir != "" || home == "" {
		return dir
	}
	return filepath.Join(home, ".claude", "decisions")
}

// gitSays is what git answers in dir, "" when it doesn't.
func gitSays(dir string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (c projectCmd) run(args []string) int {
	which := projectUsage
	if len(args) > 0 {
		if u, ok := usages["project "+args[0]]; ok {
			which = u
		}
	}
	if hasHelp(args) {
		return showHelp(c.out, which)
	}
	if len(args) == 0 {
		return refuse(c.err, "project", "", which)
	}
	var words []string
	mine := false
	for i := 1; i < len(args); i++ {
		switch {
		case args[0] == "export" && args[i] == "--my-notes":
			mine = true
		case strings.HasPrefix(args[i], "-"):
			return refuse(c.err, "project "+args[0], "don't know "+args[i], which)
		default:
			words = append(words, args[i])
		}
	}
	switch {
	case args[0] == "export" && (len(words) == 1 || len(words) == 2):
		c.source.MyNotes = mine
		return c.export(words[0], append(words, "")[1])
	case which.what != projectUsage.what:
		return refuse(c.err, "project "+args[0], "", which)
	}
	return refuse(c.err, "project", "don't know "+args[0], which)
}

func (c projectCmd) export(project, to string) int {
	say := failer("project export", c.err)
	fail := func(why string) int { return say(setupfile.Shown(why)) } // a name can have escape codes in it
	g, err := c.source.Gather(project)
	if err != nil {
		return fail(err.Error() + ". Nothing was written")
	}
	if to == "" {
		to = filepath.Join(c.home, g.ID+"-project")
	}
	if to, err = filepath.Abs(setups.Path(to, c.home)); err != nil {
		return fail(err.Error() + ". Nothing was written")
	}
	place, err := projectfolder.Place(to, c.home, paths.StateDir(), paths.ConfigDir(), c.source.Decisions)
	switch {
	case errors.Is(err, projectfolder.ErrThere):
		return fail(tilde(to, c.home) + " has something in it already. Give a new folder. Nothing was written")
	case err != nil:
		return fail(tilde(to, c.home) + " won't do: " + err.Error() + ". Nothing was written")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if err := g.Write(ctx, place); err != nil {
		return fail(err.Error() + ". Nothing was written")
	}
	fmt.Fprint(c.out, g.Says(tilde(to, c.home)))
	return 0
}
