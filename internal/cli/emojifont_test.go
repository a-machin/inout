package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestColourEmojiFont(t *testing.T) {
	for _, c := range []struct {
		out  string
		want bool
	}{
		{"Noto Color Emoji\nDejaVu Sans\n", true},
		{"noto COLOR emoji\n", true},
		{"Noto Emoji\n", false},
	} {
		got, err := colourEmojiFont(func() (string, error) { return c.out, nil })
		if err != nil || got != c.want {
			t.Errorf("%q: got %v, %v, want %v", c.out, got, err, c.want)
		}
	}
	boom := errors.New("no fc-list")
	if _, err := colourEmojiFont(func() (string, error) { return "", boom }); !errors.Is(err, boom) {
		t.Errorf("got %v, want the error", err)
	}
}

func TestWriteEmojiFontConf(t *testing.T) {
	cfg := t.TempDir()
	path, err := writeEmojiFontConf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(cfg, "fontconfig", "conf.d", "60-inout-color-emoji.conf"); path != want {
		t.Errorf("path %s, want %s", path, want)
	}
	b, _ := os.ReadFile(path)
	for _, want := range []string{"<rejectfont>", "Symbola", "Noto Emoji", "Noto Color Emoji", "inout setup --undo-emoji-font"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the file lacks %q", want)
		}
	}
	if err := removeEmojiFontConf(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file is still there")
	}
	if err := removeEmojiFontConf(cfg); err != nil {
		t.Errorf("removing a missing file: %v", err)
	}
}

func TestWriteEmojiFontConfLeavesTheFloattermsAlone(t *testing.T) {
	cfg := t.TempDir()
	dir := filepath.Join(cfg, "fontconfig", "conf.d")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "60-floatterm-color-emoji.conf"), []byte("x"), 0o644)
	if _, err := writeEmojiFontConf(cfg); !errors.Is(err, errFloattermFontConf) {
		t.Fatalf("got %v, want errFloattermFontConf", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "60-inout-color-emoji.conf")); err == nil {
		t.Error("wrote a file anyway")
	}
}

func TestEmojiFontInstallHint(t *testing.T) {
	for _, c := range []struct{ osr, want string }{
		{"NAME=\"Bazzite\"\nID=bazzite\nID_LIKE=\"fedora\"\n", "rpm-ostree install google-noto-color-emoji-fonts"},
		{"ID=fedora\nVARIANT_ID=silverblue\n", "rpm-ostree install"},
		{"ID=fedora\nVARIANT_ID=\"foo-atomic\"\n", "rpm-ostree install"},
		{"ID=fedora\n", "sudo dnf install google-noto-color-emoji-fonts"},
		{"ID=ubuntu\nID_LIKE=debian\n", "sudo apt install fonts-noto-color-emoji"},
		{"ID=debian\n", "apt"},
		{"ID=arch\n", "install Noto Color Emoji"},
	} {
		if got := emojiFontInstallHint("", c.osr); !strings.Contains(got, c.want) {
			t.Errorf("%q: got %q, want %q in it", c.osr, got, c.want)
		}
	}
	if got := emojiFontInstallHint("toolbox", "ID=fedora\n"); !strings.Contains(got, "inside toolbox") {
		t.Errorf("got %q", got)
	}
}
