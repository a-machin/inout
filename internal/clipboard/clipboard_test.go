package clipboard

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestWay(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	found := func(names ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, f := range names {
				if f == n {
					return "/usr/bin/" + n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	tests := []struct {
		name   string
		goos   string
		getenv func(string) string
		look   func(string) (string, error)
		want   []string
	}{
		{"darwin", "darwin", env(), found(), []string{"pbcopy"}},
		{"wayland", "linux", env("WAYLAND_DISPLAY", "wayland-0"), found("wl-copy"), []string{"wl-copy"}},
		{"wayland without wl-copy falls to xclip", "linux", env("WAYLAND_DISPLAY", "wayland-0", "DISPLAY", ":0"), found("xclip"), []string{"xclip", "-selection", "clipboard"}},
		{"only xsel", "linux", env("DISPLAY", ":0"), found("xsel"), []string{"xsel", "--clipboard", "--input"}},
		{"no display", "linux", env(), found("wl-copy", "xclip", "xsel"), nil},
		{"wayland with only xclip and no DISPLAY", "linux", env("WAYLAND_DISPLAY", "wayland-0"), found("xclip"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Way(tt.goos, tt.getenv, tt.look); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Way = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCopyDoesNotWaitForAForkedTool(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "got")
	script := "#!/bin/sh\ncat > " + out + "\nsleep 30 &\n"
	if err := os.WriteFile(filepath.Join(dir, "wl-copy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", "")
	start := time.Now()
	if err := Copy("hello"); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("Copy took %v", time.Since(start))
	}
	if b, _ := os.ReadFile(out); string(b) != "hello" {
		t.Errorf("tool got %q", b)
	}
}

func TestCopyWithNoToolIsErrNoTool(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", ":0")
	if err := Copy("x"); !errors.Is(err, ErrNoTool) {
		t.Errorf("err = %v, want ErrNoTool", err)
	}
}

func TestPasteWay(t *testing.T) {
	has := func(names ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, h := range names {
				if h == n {
					return n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	env := func(name string) func(string) string {
		return func(k string) string {
			if k == name {
				return ":0"
			}
			return ""
		}
	}
	for _, c := range []struct {
		goos, display string
		look          func(string) (string, error)
		want          string
	}{
		{"darwin", "", has(), "pbpaste"},
		{"linux", "WAYLAND_DISPLAY", has("wl-paste", "xclip"), "wl-paste"},
		{"linux", "DISPLAY", has("xclip"), "xclip"},
		{"linux", "DISPLAY", has("xsel"), "xsel"},
		{"linux", "", has("xclip"), ""},
	} {
		got := ""
		if way := PasteWay(c.goos, env(c.display), c.look); way != nil {
			got = way[0]
		}
		if got != c.want {
			t.Errorf("%s with %s: %q, want %q", c.goos, c.display, got, c.want)
		}
	}
}

// macOS can hold a program for about 3 seconds before any of it runs. What was
// copied still gets there, and what's there is still read.
func TestAToolHeldAsItStarts(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "got")
	for name, does := range map[string]string{"pbcopy": "cat > " + out, "wl-copy": "cat > " + out, "pbpaste": "printf there", "wl-paste": "printf there"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nsleep 3.2\n"+does+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if err := Copy("hello"); err != nil {
		t.Errorf("Copy: %v", err)
	}
	if b, _ := os.ReadFile(out); string(b) != "hello" {
		t.Errorf("the tool got %q", b)
	}
	if got, err := Paste(); got != "there" || err != nil {
		t.Errorf("Paste gave %q, %v", got, err)
	}
}
