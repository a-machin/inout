package server

// This file is notifications that go to their session when they're clicked. The
// Mac's own way to show one (macNotify) has nothing behind a click, so it's
// terminal-notifier that shows these, for a user who has it and turned them on.
// macOS drops what a program it hasn't been told to allow shows, and doesn't say
// so, which is why it's off until then and turning it on shows one to try.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// note is a notification about tab, "" for none in particular.
type note struct{ title, text, sound, tab string }

const (
	clickTry     = "Notifications now look like this. Click this one: it should bring InOut to the front."
	clickMissing = "Clicking a notification can't go to its session yet, as terminal-notifier isn't on this computer."
)

// notifierPlaces are where Homebrew puts terminal-notifier, as a server that
// something else started may not have them on its PATH.
var notifierPlaces = []string{"/opt/homebrew/bin/terminal-notifier", "/usr/local/bin/terminal-notifier"}

// notifier is terminal-notifier's path, "" with none.
func notifier() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	if path, err := exec.LookPath("terminal-notifier"); err == nil {
		return path
	}
	for _, path := range notifierPlaces {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// macClickable is the clickable a server starts with. It shows n in its own
// goroutine, as macNotify does.
var macClickable = func(n note) bool {
	path := notifier()
	exe, err := os.Executable()
	if path == "" || err != nil {
		return false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), notifyWait)
		defer cancel()
		defer perflog.Ran("terminal-notifier")()
		cmd := exec.CommandContext(ctx, path, clickArgs(n, exe, paths.Socket())...)
		cmd.Stdin = strings.NewReader(n.text)
		if out, err := cmd.CombinedOutput(); err != nil {
			log.Printf("server: couldn't show a notification to click: %v: %s", err, strings.TrimSpace(string(out)))
			macNotify(n.title, n.text, n.sound)
		}
	}()
	return true
}

// clickArgs is what terminal-notifier is given to show n. The text goes on its
// input, as there it's never read as an option or a list. One about a tab takes
// the place of the last one about it. exe is this InOut and socket its server's.
func clickArgs(n note, exe, socket string) []string {
	args := []string{"-title", n.title, "-group", "inout-" + n.tab,
		"-execute", "INOUT_SOCKET=" + proc.Quote(socket) + " " + proc.Join([]string{exe, "notification-clicked", n.tab})}
	if n.sound != "" {
		args = append(args, "-sound", n.sound)
	}
	return args
}

// tryClick shows one to click, as the user has just turned them on, or says why
// there can't be any. It shows whatever else is off, as they asked for it.
func (s *Server) tryClick(set settings.Settings) {
	sound := set.Notifications.Sound
	if sound == "off" {
		sound = ""
	}
	if !s.clickable(note{notifyTitle, clickTry, sound, ""}) {
		s.notify(notifyTitle, clickMissing, sound)
	}
}

// paneURL is the address Warp gives a pane, whichever of its builds it is, and
// bundleID an app's.
var (
	paneURL  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\Awarp[a-z]*://session/[0-9a-fA-F]{32}\z`) })
	bundleID = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9-]*(\.[A-Za-z0-9-]+)+\z`) })
)

// frontOf is what a window's hello said of its terminal, without anything that
// isn't what it should be: a click opens it.
func frontOf(said *protocol.Front) protocol.Front {
	var at protocol.Front
	if said != nil && paneURL().MatchString(said.URL) {
		at.URL = said.URL
	}
	if said != nil && bundleID().MatchString(said.App) {
		at.App = said.App
	}
	return at
}

// notificationClicked takes the window last used to the tab a notification was
// about, if it's still open, and answers with how to bring that window up.
func (s *Server) notificationClicked(_ string, raw json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	w := s.lastUsed()
	if w == nil {
		return nil, errors.New("no InOut window is open")
	}
	if s.tabs.Get(a.ID) != nil {
		if err := s.goTo(a.ID); err != nil {
			log.Printf("server: going to a notification's tab: %v", err)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.front, nil
}
