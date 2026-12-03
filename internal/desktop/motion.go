package desktop

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ReduceMotion reports whether the desktop's Reduce motion setting is on. It
// asks the settings portal first, then GNOME's gsettings (through run), then
// KDE's kdeglobals under home. When none can answer it returns false. A nil b
// skips the portal.
func ReduceMotion(b Bus, run func(name string, args ...string) (string, error), home string) bool {
	if b != nil {
		reply, err := b.Call("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop",
			"org.freedesktop.portal.Settings.ReadOne", "org.freedesktop.appearance", "reduced-motion")
		if err == nil && len(reply) > 0 {
			if v, ok := reply[0].(uint32); ok {
				return v == 1
			}
		}
	}
	if run != nil {
		out, err := run("gsettings", "get", "org.gnome.desktop.interface", "enable-animations")
		if err == nil {
			switch strings.TrimSpace(out) {
			case "false":
				return true
			case "true":
				return false
			}
		}
	}
	return kdeAnimationsOff(filepath.Join(home, ".config", "kdeglobals"))
}

// kdeAnimationsOff reads AnimationDurationFactor from the [KDE] group; 0
// means animations are off.
func kdeAnimationsOff(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	inKDE := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inKDE = line == "[KDE]"
			continue
		}
		if !inKDE {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "AnimationDurationFactor" {
			n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			return err == nil && n == 0
		}
	}
	return false
}
