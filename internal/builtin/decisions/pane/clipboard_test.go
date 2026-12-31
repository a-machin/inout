package pane

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/images"
)

var posixPath = regexp.MustCompile(`POSIX file "([^"]+)"`)

// fakeClipboard replaces runClipboard for a test and returns the commands run.
func fakeClipboard(t *testing.T, goosName string, fn func(name string, args ...string) ([]byte, error)) *[]string {
	t.Helper()
	oldRun, oldGoos := runClipboard, goos
	var calls []string
	runClipboard = func(name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return fn(name, args...)
	}
	goos = goosName
	t.Cleanup(func() { runClipboard, goos = oldRun, oldGoos })
	return &calls
}

func readNow(t *testing.T, data string) clipboardRead {
	t.Helper()
	msg := readClipboard("box", data, time.Now())()
	got, ok := msg.(clipboardRead)
	if !ok {
		t.Fatalf("got %T, want clipboardRead", msg)
	}
	return got
}

func TestClipboardImageOnMac(t *testing.T) {
	data := t.TempDir()
	fakeClipboard(t, "darwin", func(name string, args ...string) ([]byte, error) {
		if name != "osascript" {
			t.Fatalf("unexpected command %s", name)
		}
		for _, a := range args {
			if m := posixPath.FindStringSubmatch(a); m != nil {
				return nil, os.WriteFile(m[1], []byte("png"), 0o600)
			}
		}
		return nil, nil
	})
	got := readNow(t, data)
	if got.Err != nil || got.Box != "box" || got.Text != "" {
		t.Fatalf("got %+v", got)
	}
	if filepath.Dir(got.Image) != images.Dir(data) || filepath.Ext(got.Image) != ".png" {
		t.Fatalf("image %q not a png in %s", got.Image, images.Dir(data))
	}
	if b, _ := os.ReadFile(got.Image); string(b) != "png" {
		t.Fatalf("file holds %q", b)
	}
}

func TestClipboardTextWhenNoImage(t *testing.T) {
	data := t.TempDir()
	fakeClipboard(t, "darwin", func(name string, args ...string) ([]byte, error) {
		if name == "pbpaste" {
			return []byte("hi"), nil
		}
		return nil, errors.New("no png")
	})
	got := readNow(t, data)
	if got.Text != "hi" || got.Image != "" || got.Err != nil {
		t.Fatalf("got %+v", got)
	}
	if files, _ := os.ReadDir(images.Dir(data)); len(files) != 0 {
		t.Fatalf("left %d files behind", len(files))
	}
}

func TestClipboardEmpty(t *testing.T) {
	data := t.TempDir()
	fakeClipboard(t, "darwin", func(string, ...string) ([]byte, error) { return nil, errors.New("no") })
	got := readNow(t, data)
	if got != (clipboardRead{Box: "box"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestClipboardEmptyImageFileIsNoImage(t *testing.T) {
	data := t.TempDir()
	fakeClipboard(t, "darwin", func(name string, args ...string) ([]byte, error) {
		if name == "pbpaste" {
			return []byte("words"), nil
		}
		for _, a := range args {
			if m := posixPath.FindStringSubmatch(a); m != nil {
				return nil, os.WriteFile(m[1], nil, 0o600)
			}
		}
		return nil, nil
	})
	got := readNow(t, data)
	if got.Text != "words" || got.Image != "" {
		t.Fatalf("got %+v", got)
	}
	if files, _ := os.ReadDir(images.Dir(data)); len(files) != 0 {
		t.Fatalf("left %d files behind", len(files))
	}
}

func TestClipboardImageOnLinux(t *testing.T) {
	data := t.TempDir()
	calls := fakeClipboard(t, "linux", func(name string, args ...string) ([]byte, error) {
		if name == "wl-paste" {
			return nil, errors.New("not installed")
		}
		return []byte("pngbytes"), nil
	})
	got := readNow(t, data)
	if got.Image == "" || got.Err != nil {
		t.Fatalf("got %+v (calls %v)", got, *calls)
	}
	if b, _ := os.ReadFile(got.Image); string(b) != "pngbytes" {
		t.Fatalf("file holds %q", b)
	}
}

func TestClipboardImagesFolderCannotBeMade(t *testing.T) {
	data := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(data, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fakeClipboard(t, "darwin", func(string, ...string) ([]byte, error) { return nil, nil })
	got := readNow(t, data)
	if got.Err == nil || got.Image != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestClipboardMacPathIsEscapedAndFileIsPrivate(t *testing.T) {
	data := filepath.Join(t.TempDir(), `we"ird\dir`)
	var script string
	fakeClipboard(t, "darwin", func(name string, args ...string) ([]byte, error) {
		for _, a := range args {
			if i := strings.Index(a, `POSIX file "`); i >= 0 {
				script = a
				// Undo the AppleScript escaping to find the real path.
				rest := a[i+len(`POSIX file "`):]
				lit := rest[:strings.Index(rest, `" with write`)]
				real := strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(lit)
				return nil, os.WriteFile(real, []byte("png"), 0o644)
			}
		}
		return nil, nil
	})
	got := readNow(t, data)
	if got.Image == "" {
		t.Fatalf("got %+v", got)
	}
	want := `POSIX file "` + filepath.Join(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(images.Dir(data)), filepath.Base(got.Image)) + `"`
	if !strings.Contains(script, want) {
		t.Fatalf("script %q lacks escaped %q", script, want)
	}
	fi, err := os.Stat(got.Image)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v", fi, err)
	}
}

// With no data folder an image on the clipboard is an error, and nothing is
// written to ./images.
func TestClipboardImageWithNoDataFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	fakeClipboard(t, "darwin", func(string, ...string) ([]byte, error) { return nil, nil })
	got := readNow(t, "")
	if got.Err == nil || got.Image != "" {
		t.Fatalf("got %+v", got)
	}
	if _, err := os.Stat("images"); err == nil {
		t.Fatal("./images was made")
	}
}
