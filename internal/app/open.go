package app

// This file opens a session's links outside InOut: a web address in the
// browser, a folder or a document with whatever the system opens it with.
// Links come from a session's record, which Claude writes, so only web
// addresses and paths that exist are opened, and a file that isn't a
// document (a script or an app would run) is shown in its folder instead.

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/perflog"
)

// openTarget hands target (a web address or a path) to the system to open,
// and waits for the opener, not for what it opens; show opens the folder it's in instead. A
// variable so tests never open anything.
var openTarget = func(target string, show bool) error {
	var args []string
	name := "open"
	switch {
	case runtime.GOOS != "darwin":
		name = "xdg-open"
		if show {
			target = filepath.Dir(target)
		}
	case show:
		args = []string{"-R"}
	}
	defer perflog.Ran("open")()
	return exec.Command(name, append(args, target)...).Run()
}

// documents are the kinds of file a link opens; any other is shown in its
// folder.
var documents = map[string]bool{
	".md": true, ".txt": true, ".log": true, ".pdf": true, ".csv": true, ".json": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
}

// linkOpenedMsg is what came of opening a link: what the bottom bar says,
// "" when it opened.
type linkOpenedMsg struct{ notice string }

// openLink opens l outside the window's own work, as a path on a drive
// that doesn't answer would hold it up, then says in the bottom bar when
// it couldn't.
func (m *Model) openLink(l sessionLink) tea.Cmd {
	return func() tea.Msg {
		why := tryLink(l)
		if why != "" {
			why = "Can't open " + l.Label + ": " + why
		}
		return linkOpenedMsg{notice: why}
	}
}

// linkOpened puts what came of opening a link in the bottom bar.
func (m *Model) linkOpened(msg linkOpenedMsg) {
	if msg.notice != "" {
		m.notice = msg.notice
	}
}

// tryLink opens l, or gives why it can't.
func tryLink(l sessionLink) string {
	target, show := l.Path, false
	if target == "" {
		u, err := url.Parse(l.URL)
		switch {
		case err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "":
			return tryTarget(u.String(), false)
		case err == nil && u.Scheme == "file" && filepath.IsAbs(u.Path):
			target = u.Path
		case filepath.IsAbs(l.URL):
			target = l.URL
		}
	}
	if !filepath.IsAbs(target) {
		return "not a web address or a path"
	}
	// A link to a file is judged and opened as the file it leads to: one
	// named plan.md may lead to a script.
	target, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "it isn't there any more"
	}
	info, err := os.Stat(target)
	switch {
	case err != nil:
		return "it isn't there any more"
	case info.IsDir():
		// A folder with Contents in it is an app or another bundle.
		_, err := os.Stat(filepath.Join(target, "Contents"))
		show = err == nil
	default:
		show = !info.Mode().IsRegular() || !documents[strings.ToLower(filepath.Ext(target))]
	}
	return tryTarget(target, show)
}

// tryTarget hands target to the system, or gives why it can't.
func tryTarget(target string, show bool) string {
	if err := openTarget(target, show); err != nil {
		return err.Error()
	}
	return ""
}
