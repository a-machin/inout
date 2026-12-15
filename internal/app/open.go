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
)

// openTarget hands target (a web address or a path) to the system to open,
// without waiting for it; show opens the folder it's in instead. A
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
	cmd := exec.Command(name, append(args, target)...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// documents are the kinds of file a link opens; any other is shown in its
// folder.
var documents = map[string]bool{
	".md": true, ".txt": true, ".log": true, ".pdf": true, ".csv": true, ".json": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
}

// openLink opens l, or says in the bottom bar why it can't.
func (m *Model) openLink(l sessionLink) tea.Cmd {
	target, show := l.Path, false
	if target == "" {
		u, err := url.Parse(l.URL)
		switch {
		case err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "":
			m.openNow(l, u.String(), false)
			return nil
		case err == nil && u.Scheme == "file" && filepath.IsAbs(u.Path):
			target = u.Path
		case filepath.IsAbs(l.URL):
			target = l.URL
		}
	}
	if !filepath.IsAbs(target) {
		m.notice = "Can't open " + l.Label + ": not a web address or a path"
		return nil
	}
	// A link to a file is judged and opened as the file it leads to: one
	// named plan.md may lead to a script.
	target, err := filepath.EvalSymlinks(target)
	if err != nil {
		m.notice = "Can't open " + l.Label + ": it isn't there any more"
		return nil
	}
	info, err := os.Stat(target)
	switch {
	case err != nil:
		m.notice = "Can't open " + l.Label + ": it isn't there any more"
		return nil
	case info.IsDir():
		// A folder with Contents in it is an app or another bundle.
		_, err := os.Stat(filepath.Join(target, "Contents"))
		show = err == nil
	default:
		show = !info.Mode().IsRegular() || !documents[strings.ToLower(filepath.Ext(target))]
	}
	m.openNow(l, target, show)
	return nil
}

// openNow opens target for l, saying so when the system can't.
func (m *Model) openNow(l sessionLink, target string, show bool) {
	if err := openTarget(target, show); err != nil {
		m.notice = "Can't open " + l.Label + ": " + err.Error()
	}
}
