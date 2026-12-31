package pane

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/builtin/decisions/images"
)

// clipboardRead is what ctrl+v found on the clipboard for a box: Image is the
// path of a PNG saved into the images folder, else Text. Err is only for
// something the user should hear about, such as the images folder not being made.
// An empty clipboard is no error. Decision is the decision the box is on, as
// pendingKey names it, set by the answering view, whose boxes have the same
// names on every decision.
type clipboardRead struct {
	Box      string
	Decision string
	Image    string
	Text     string
	Err      error
}

// runClipboard runs a command and returns its output. Tests replace it so
// they never touch the real clipboard.
var runClipboard = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).Output()
}

// goos picks the platform branch; tests set it.
var goos = runtime.GOOS

// readClipboard looks for an image on the clipboard and saves it as a new PNG
// in the images folder under data, the way Claude Code does, and falls back to
// the clipboard's text.
func readClipboard(box, data string, now time.Time) tea.Cmd {
	return func() tea.Msg {
		res := clipboardRead{Box: box}
		path, err := clipboardImage(data, now)
		if err != nil {
			res.Err = err
			return res
		}
		if path != "" {
			res.Image = path
			return res
		}
		res.Text = clipboardText()
		return res
	}
}

// appleScriptQuote escapes a path for a double-quoted AppleScript string.
var appleScriptQuote = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// clipboardImage saves the clipboard's image and returns its path, or "" when
// there is none. A file left empty by a failed attempt is removed.
func clipboardImage(data string, now time.Time) (string, error) {
	switch goos {
	case "darwin":
		if _, err := runClipboard("osascript", "-e", "the clipboard as «class PNGf»"); err != nil {
			return "", nil
		}
		path, err := images.NewPath(data, now)
		if err != nil {
			return "", err
		}
		_, err = runClipboard("osascript",
			"-e", "set png_data to (the clipboard as «class PNGf»)",
			"-e", `set fp to open for access POSIX file "`+appleScriptQuote.Replace(path)+`" with write permission`,
			"-e", "write png_data to fp",
			"-e", "close access fp")
		path = keepIfNotEmpty(path, err)
		if path != "" {
			os.Chmod(path, 0o600)
		}
		return path, nil
	case "linux":
		var out []byte
		for _, c := range [][]string{
			{"wl-paste", "--type", "image/png"},
			{"xclip", "-selection", "clipboard", "-t", "image/png", "-o"},
		} {
			b, err := runClipboard(c[0], c[1:]...)
			if err == nil && len(b) > 0 {
				out = b
				break
			}
		}
		if out == nil {
			return "", nil
		}
		path, err := images.NewPath(data, now)
		if err != nil {
			return "", err
		}
		return keepIfNotEmpty(path, os.WriteFile(path, out, 0o600)), nil
	}
	return "", nil
}

// keepIfNotEmpty returns path if the attempt worked and left a file with
// something in it, otherwise it removes what was left and returns "".
func keepIfNotEmpty(path string, attemptErr error) string {
	if attemptErr == nil {
		if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
			return path
		}
	}
	os.Remove(path)
	return ""
}

func clipboardText() string {
	var cmds [][]string
	switch goos {
	case "darwin":
		cmds = [][]string{{"pbpaste"}}
	case "linux":
		cmds = [][]string{{"wl-paste", "--no-newline"}, {"xclip", "-selection", "clipboard", "-o"}}
	}
	for _, c := range cmds {
		if b, err := runClipboard(c[0], c[1:]...); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	return ""
}
