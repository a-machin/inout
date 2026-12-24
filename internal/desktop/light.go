package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
)

// lightWait is how long a program asked for the computer's setting has.
const lightWait = time.Second

// Light reports whether the computer is set to light rather than dark. ok is
// false when it can't say.
func Light() (light, ok bool) {
	run := func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), lightWait)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.WaitDelay = lightWait
		defer perflog.Ran("asking the desktop")()
		out, err := cmd.Output()
		return string(out), err
	}
	if runtime.GOOS == "darwin" {
		return macLight(run)
	}
	var bus Bus
	if conn, err := SessionBus(); err == nil {
		defer conn.Close()
		bus = conn
	}
	return linuxLight(bus, run, strings.Contains(strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP")), "GNOME"))
}

// LightFiles are the files the setting is kept in, one of which changes when
// it does: macOS's own, or GNOME's and KDE's.
func LightFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	if runtime.GOOS == "darwin" {
		return []string{filepath.Join(home, "Library", "Preferences", ".GlobalPreferences.plist")}
	}
	config, err := os.UserConfigDir()
	if err != nil {
		config = filepath.Join(home, ".config")
	}
	return []string{filepath.Join(config, "dconf", "user"), filepath.Join(config, "kdeglobals")}
}

// macLight reads macOS's setting, which is only there while it's dark: defaults
// ends with 1 when it isn't.
func macLight(run func(name string, args ...string) (string, error)) (light, ok bool) {
	out, err := run("defaults", "read", "-g", "AppleInterfaceStyle")
	var ended *exec.ExitError
	switch {
	case err == nil:
		return strings.TrimSpace(out) != "Dark", true
	case errors.As(err, &ended) && ended.ExitCode() == 1:
		return true, true
	}
	return false, false
}

// linuxLight asks the settings portal, then gsettings. No preference is light
// from the portal and on GNOME, which say that when they're set to light.
// Elsewhere gsettings has it whatever the desktop is set to, so it says nothing.
func linuxLight(b Bus, run func(name string, args ...string) (string, error), gnome bool) (light, ok bool) {
	if b != nil {
		reply, err := b.Call("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop",
			"org.freedesktop.portal.Settings.ReadOne", "org.freedesktop.appearance", "color-scheme")
		if err == nil && len(reply) > 0 {
			if v, is := reply[0].(uint32); is {
				return v != 1, true
			}
		}
	}
	out, err := run("gsettings", "get", "org.gnome.desktop.interface", "color-scheme")
	switch {
	case err != nil:
		return false, false
	case strings.Contains(out, "prefer-dark"):
		return false, true
	case strings.Contains(out, "prefer-light"), gnome:
		return true, true
	}
	return false, false
}
