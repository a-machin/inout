package textbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// press builds the press for a key name such as "super+left" or "shift+enter".
func press(name string) tea.KeyPressMsg {
	mods := tea.KeyMod(0)
	parts := strings.Split(name, "+")
	base := parts[len(parts)-1]
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "ctrl":
			mods |= tea.ModCtrl
		case "alt":
			mods |= tea.ModAlt
		case "shift":
			mods |= tea.ModShift
		case "super":
			mods |= tea.ModSuper
		case "meta":
			mods |= tea.ModMeta
		}
	}
	codes := map[string]rune{
		"left": tea.KeyLeft, "right": tea.KeyRight, "up": tea.KeyUp, "down": tea.KeyDown,
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
		"backspace": tea.KeyBackspace,
	}
	if c, ok := codes[base]; ok {
		return tea.KeyPressMsg{Code: c, Mod: mods}
	}
	r := []rune(base)[0]
	return tea.KeyPressMsg{Code: r, Mod: mods}
}

func typeText(b *Box, s string) {
	for _, r := range s {
		b.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestTypesAndEditsLikeClaudesPrompt(t *testing.T) {
	b := New(Opts{})
	typeText(b, "hello world")
	b.Update(press("super+left"))
	typeText(b, "X")
	if got := b.Value(); got != "Xhello world" {
		t.Fatalf("after super+left: %q", got)
	}
	b.Update(press("super+right"))
	b.Update(press("alt+backspace"))
	if got := b.Value(); got != "Xhello " {
		t.Fatalf("after alt+backspace: %q", got)
	}
	b.Update(press("super+backspace"))
	if got := b.Value(); got != "" {
		t.Fatalf("after super+backspace: %q", got)
	}
}

func TestEnterAndEscAreTheCallers(t *testing.T) {
	for _, single := range []bool{false, true} {
		b := New(Opts{SingleLine: single})
		typeText(b, "abc")
		for _, k := range []string{"enter", "esc"} {
			if took, _ := b.Update(press(k)); took {
				t.Errorf("single=%v %s: took", single, k)
			}
			if b.Value() != "abc" {
				t.Errorf("single=%v %s changed value to %q", single, k, b.Value())
			}
		}
	}
}

func TestMultiLineNewLines(t *testing.T) {
	for _, k := range []string{"shift+enter", "alt+enter", "ctrl+j"} {
		b := New(Opts{})
		took, _ := b.Update(press(k))
		if !took || b.Value() != "\n" {
			t.Errorf("multi %s: took=%v value=%q", k, took, b.Value())
		}
		s := New(Opts{SingleLine: true})
		took, _ = s.Update(press(k))
		if took || strings.Contains(s.Value(), "\n") {
			t.Errorf("single %s: took=%v value=%q", k, took, s.Value())
		}
	}
}

func TestSingleLineLeavesListKeys(t *testing.T) {
	for _, k := range []string{"tab", "shift+tab", "up", "down", "ctrl+j", "ctrl+k", "ctrl+n", "ctrl+p"} {
		b := New(Opts{SingleLine: true})
		typeText(b, "ab")
		if took, _ := b.Update(press(k)); took {
			t.Errorf("%s: took", k)
		}
		if b.Value() != "ab" {
			t.Errorf("%s changed value to %q", k, b.Value())
		}
	}
}

func TestImagePaste(t *testing.T) {
	src := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(src, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	b := New(Opts{ImageDir: dir})
	b.Update(tea.PasteMsg{Content: src})
	if b.Value() != "[Image #1]" {
		t.Fatalf("value %q", b.Value())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("want one copied file, got %d", len(entries))
	}
	copied := filepath.Join(dir, entries[0].Name())
	if got, want := b.SendText(), "[Image #1: "+copied+"]"; got != want {
		t.Fatalf("SendText %q, want %q", got, want)
	}

	plain := New(Opts{})
	plain.Update(tea.PasteMsg{Content: src})
	if plain.Value() != src {
		t.Fatalf("without ImageDir want the path as text, got %q", plain.Value())
	}
}

func TestPasteTextKeepsNewLines(t *testing.T) {
	b := New(Opts{})
	b.Update(tea.PasteMsg{Content: "a\r\nb"})
	if b.Value() != "a\nb" {
		t.Fatalf("value %q", b.Value())
	}
}

func TestViewPromptAndPlaceholder(t *testing.T) {
	b := New(Opts{Prompt: "/ ", Placeholder: "filter"})
	v := ansi.Strip(b.View(20))
	if !strings.Contains(v, "/ ") || !strings.Contains(v, "filter") {
		t.Fatalf("view %q", v)
	}
	if b.Lines(20) != 1 {
		t.Fatalf("Lines %d", b.Lines(20))
	}

	m := New(Opts{MaxLines: 3})
	typeText(m, "a")
	m.Update(press("shift+enter"))
	typeText(m, "b")
	m.Update(press("shift+enter"))
	typeText(m, "c")
	if m.Lines(20) != 3 {
		t.Fatalf("Lines %d, want 3", m.Lines(20))
	}
	m.Update(press("shift+enter"))
	typeText(m, "d")
	if m.Lines(20) != 3 {
		t.Fatalf("Lines %d, want capped at 3", m.Lines(20))
	}
}

func TestResetAndSetValue(t *testing.T) {
	b := New(Opts{})
	b.SetValue("hi")
	if b.Value() != "hi" {
		t.Fatal(b.Value())
	}
	b.Reset()
	if b.Value() != "" || b.SendText() != "" {
		t.Fatalf("not reset: %q", b.Value())
	}
}

func TestDefaultMaxLinesIsFive(t *testing.T) {
	b := New(Opts{})
	typeText(b, "1")
	for _, s := range []string{"2", "3", "4", "5", "6", "7"} {
		b.Update(press("shift+enter"))
		typeText(b, s)
	}
	if got := b.Lines(20); got != 5 {
		t.Fatalf("Lines %d, want 5", got)
	}
}

func TestCursorShowsWhenEmptyAndFocused(t *testing.T) {
	b := New(Opts{Prompt: "/ ", Placeholder: "filter"})
	if v := ansi.Strip(b.View(20)); !strings.Contains(v, "/ ▏") || !strings.Contains(v, "filter") {
		t.Fatalf("focused empty view %q", v)
	}
	b.Blur()
	if v := b.View(20); strings.Contains(v, "▏") {
		t.Fatalf("blurred view has a cursor: %q", v)
	}
	b.Focus()
	typeText(b, "ab")
	if v := ansi.Strip(b.View(20)); !strings.Contains(v, "/ ab▏") {
		t.Fatalf("typed view %q", v)
	}
}

// A click puts the cursor at the character drawn there, the cursor's own
// cell and wide characters counted.
func TestClickPutsTheCursor(t *testing.T) {
	for _, c := range []struct {
		text string
		x    int
		want string
	}{
		{"dash", 0, "Xdash"}, // on the prompt
		{"dash", 2, "Xdash"}, {"dash", 4, "daXsh"}, {"dash", 40, "dashX"},
		{"日本語", 4, "日X本語"}, {"", 5, "X"},
	} {
		b := New(Opts{SingleLine: true, Prompt: "/ "})
		typeText(b, c.text)
		b.View(20)
		b.Click(c.x)
		typeText(b, "X")
		if got := b.Value(); got != c.want {
			t.Errorf("%q clicked at %d then X: %q, want %q", c.text, c.x, got, c.want)
		}
	}
	// With the cursor at the start every character is drawn a cell on.
	b := New(Opts{SingleLine: true, Prompt: "/ "})
	typeText(b, "dash")
	b.Update(press("super+left"))
	b.View(20)
	b.Click(4) // "/ ▏dash": the a
	typeText(b, "X")
	if got := b.Value(); got != "dXash" {
		t.Errorf("clicked past the cursor: %q", got)
	}
}

func TestLongPasteKeepsItsEnd(t *testing.T) {
	b := New(Opts{})
	b.Lines(40)
	b.Update(tea.PasteMsg{Content: strings.Repeat("line\n", 5000) + "END"})
	if v := b.Value(); !strings.HasSuffix(v, "END") || strings.Count(v, "\n") != 5000 {
		t.Fatalf("kept %d line breaks of 5000, ends %q", strings.Count(v, "\n"), v[max(len(v)-10, 0):])
	}
}

// A click on any row puts the cursor there.
func TestClickAt(t *testing.T) {
	b := New(Opts{MaxLines: 5})
	b.SetValue("alpha\nbeta\ngamma")
	b.View(40)
	b.ClickAt(2, 1)
	b.Update(tea.PasteMsg{Content: "X"})
	b.View(40)
	b.ClickAt(0, 9)
	b.Update(tea.PasteMsg{Content: "Y"})
	if got := b.Value(); got != "alpha\nbeXta\nYgamma" {
		t.Errorf("got %q", got)
	}
	if b.AtTop() || !b.AtBottom() {
		t.Error("the last row isn't the bottom")
	}
	if b.ToStart(); !b.AtTop() || b.AtBottom() {
		t.Error("the start isn't the top")
	}
}
