package term

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
)

func use(t *testing.T, id string) {
	t.Helper()
	r, err := theme.Load("", id)
	if err != nil {
		t.Fatal(err)
	}
	was := theme.Current()
	t.Cleanup(func() { theme.Use(was) })
	theme.Use(r.Theme)
}

// A program that asks its terminal's colours is told the theme's, as it is
// when it asks, or the ones it set itself.
func TestAskingForTheColours(t *testing.T) {
	use(t, "dark")
	tm, r := detached(t, 80, 24, store.Modes{})
	ask := func() { r.reset(); tm.output([]byte("\x1b]10;?\x07\x1b]11;?\x07\x1b]12;?\x07\x1b[?996n")) }
	ask()
	r.waitFor(t, "\x1b[?997;1n")
	r.waitFor(t, "\x1b]11;rgb:0000/0000/0000\x07") // the terminal's own shows, and it's taken as black
	r.waitFor(t, "\x1b]10;rgb:ffff/ffff/ffff\x07")

	use(t, "solarized-light")
	ask()
	r.waitFor(t, "\x1b[?997;2n")
	r.waitFor(t, "\x1b]11;rgb:fdfd/f6f6/e3e3\x07")

	tm.output([]byte("\x1b]11;#102030\x07"))
	ask()
	r.waitFor(t, "\x1b]11;rgb:1010/2020/3030\x07")
	tm.output([]byte("\x1b]111\x07"))
	ask()
	r.waitFor(t, "\x1b]11;rgb:fdfd/f6f6/e3e3\x07")
}

// Only a program that asked for it is told of a turn, also after a restart
// whose replay has lost that it asked.
func TestToldOfATurn(t *testing.T) {
	use(t, "light")
	quiet, q := detached(t, 80, 24, store.Modes{})
	quiet.ThemeTurned()
	quiet.output([]byte("\x1b[?2031$p"))
	q.waitFor(t, "\x1b[?2031;2$y")
	if got := q.text(); strings.Contains(got, "997") {
		t.Errorf("told %q without asking", got)
	}

	asked, _ := detached(t, 80, 24, store.Modes{})
	asked.output([]byte("\x1b[?2031h"))
	back, r := detached(t, 80, 24, asked.Modes())
	back.ThemeTurned()
	r.waitFor(t, "\x1b[?997;2n")
	back.output([]byte("\x1b[?2031$p"))
	r.waitFor(t, "\x1b[?2031;1$y")
	back.output([]byte("\x1bc"))
	if back.Modes().ThemeNews {
		t.Error("a reset leaves it on")
	}
}

func (r *recorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.got)
}

func (r *recorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = nil
}
