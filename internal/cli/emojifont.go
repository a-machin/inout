package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/claudewire"
)

// errFloattermFontConf is writeEmojiFontConf finding the floatterm's own
// file doing the same job.
var errFloattermFontConf = errors.New("the floatterm's 60-floatterm-color-emoji.conf already does this")

const (
	emojiConfName     = "60-inout-color-emoji.conf"
	floattermConfName = "60-floatterm-color-emoji.conf"
)

// emojiConfDir is the fontconfig folder under configHome that holds both files.
func emojiConfDir(configHome string) string {
	return filepath.Join(configHome, "fontconfig", "conf.d")
}

// emojiFontConf is what InOut writes: the same rules as the floatterm's
// fix-emoji-font.
const emojiFontConf = `<?xml version="1.0"?>
<!DOCTYPE fontconfig SYSTEM "fonts.dtd">
<!-- Written by inout setup: emoji in colour. inout setup --undo-emoji-font removes this file. -->
<fontconfig>
  <!-- Black-and-white emoji fonts left out, so emoji come from the colour one. -->
  <selectfont>
    <rejectfont>
      <pattern><patelt name="family"><string>Noto Emoji</string></patelt></pattern>
      <pattern><patelt name="family"><string>Symbola</string></patelt></pattern>
    </rejectfont>
  </selectfont>
  <!-- Noto Color Emoji after every font's own, for what that font hasn't got. -->
  <match target="pattern">
    <edit name="family" mode="append"><string>Noto Color Emoji</string></edit>
  </match>
</fontconfig>
`

// colourEmojiFont says whether fc-list : family output (from fcList) has a
// family containing "color emoji", in any case.
func colourEmojiFont(fcList func() (string, error)) (bool, error) {
	out, err := fcList()
	if err != nil {
		return false, err
	}
	return strings.Contains(strings.ToLower(out), "color emoji"), nil
}

// writeEmojiFontConf writes InOut's fontconfig file under configHome and
// returns its path. When the floatterm's file is already in the same
// folder it writes nothing and returns errFloattermFontConf.
func writeEmojiFontConf(configHome string) (string, error) {
	dir := emojiConfDir(configHome)
	if _, err := os.Stat(filepath.Join(dir, floattermConfName)); err == nil {
		return "", errFloattermFontConf
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, emojiConfName)
	return path, claudewire.WriteFileAtomically(path, []byte(emojiFontConf), 0o644)
}

// removeEmojiFontConf deletes InOut's fontconfig file. It is fine when it
// isn't there.
func removeEmojiFontConf(configHome string) error {
	err := os.Remove(filepath.Join(emojiConfDir(configHome), emojiConfName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// emojiFontInstallHint is how to get Noto Color Emoji on this system, from
// the text of /etc/os-release. sandbox is desktop.Sandbox's answer: inside
// one, the command is for the host.
func emojiFontInstallHint(sandbox string, osRelease string) string {
	vals := map[string]string{}
	for _, line := range strings.Split(osRelease, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			vals[strings.ToLower(k)] = strings.ToLower(strings.Trim(v, `"'`))
		}
	}
	family := vals["id"] + " " + vals["id_like"]
	variant := vals["variant_id"]
	var hint string
	switch {
	case vals["id"] == "bazzite" || strings.HasSuffix(variant, "-atomic") ||
		strings.Contains(variant, "silverblue") || strings.Contains(variant, "kinoite"):
		hint = "rpm-ostree install google-noto-color-emoji-fonts, then reboot"
	case strings.Contains(family, "fedora"):
		hint = "sudo dnf install google-noto-color-emoji-fonts"
	case strings.Contains(family, "debian") || strings.Contains(family, "ubuntu"):
		hint = "sudo apt install fonts-noto-color-emoji"
	default:
		hint = "install Noto Color Emoji"
	}
	if sandbox != "" {
		hint += " (on the host, not inside " + sandbox + ")"
	}
	return hint
}
