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
)

// lightWait is how long a program asked for the computer's setting has.
const lightWait = 2 * time.Second

// Light reports whether the computer is set to light rather than dark. ok is
// false when it can't say.
func Light() (light, ok bool) {
	run := func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), lightWait)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.WaitDelay = lightWait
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
	return linuxLight(bus, run)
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

// linuxLight asks the settings portal, then GNOME's gsettings. No preference is
// light, which is what GNOME says when it's set to light.
func linuxLight(b Bus, run func(name string, args ...string) (string, error)) (light, ok bool) {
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
	if err != nil {
		return false, false
	}
	return !strings.Contains(out, "prefer-dark"), true
}
