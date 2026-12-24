package term

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/store"
)

// The same with shells themselves, which draw their prompt again as they like.
func TestARestartKeepsTheLastLineOfARealShell(t *testing.T) {
	type size struct{ cols, rows int }
	for name, shell := range map[string][]string{
		"zsh":  {"/bin/zsh", "-f", "-i"},
		"bash": {"/bin/bash", "--norc", "--noprofile", "-i"},
	} {
		if _, err := os.Stat(shell[0]); err != nil {
			continue
		}
		for how, sizes := range map[string][]size{
			"narrow and wide":             {{30, 24}, {120, 24}},
			"narrow and short, then back": {{30, 12}, {120, 24}},
		} {
			t.Run(name+", "+how, func(t *testing.T) {
				argv := append([]string{"/usr/bin/env", "TERM=xterm-256color", "PS1=" + longPrompt + " "}, shell...)
				socket := startHolder(t, 120, 24, argv...)
				tm, c := attach(t, socket, 120, 24, store.Modes{})
				waitFor(t, tm, busy, "the prompt", screenHas(tm, longPrompt))
				c.Send(holder.Input, []byte("seq 300\r"))
				waitFor(t, tm, busy, "the prompt after the output", func() bool {
					s := screenText(tm)
					return strings.Contains(s, "\n300") && strings.Contains(s[strings.Index(s, "\n300"):], longPrompt)
				})
				for _, s := range sizes {
					tm.Resize(s.cols, s.rows)
					settle(tm)
				}
				before := settle(tm)
				tm.Detach()

				again, _ := reattach(t, socket, 120, 24, store.Modes{})
				waitFor(t, again, busy, "the prompt after the restart", screenHas(again, longPrompt))
				after := settle(again)
				for screen, text := range map[string]string{"before": before, "after": after} {
					if !slices.ContainsFunc(strings.Split(text, "\n"), func(l string) bool { return strings.TrimSpace(l) == "300" }) {
						t.Errorf("the last line isn't there %s the restart:\n%s", screen, text)
					}
				}
			})
		}
	}
}

// settle waits until the screen has stayed the same for a while, and gives it.
func settle(tm *Term) string {
	last, since := screenText(tm), time.Now()
	for time.Since(since) < 400*time.Millisecond {
		time.Sleep(50 * time.Millisecond)
		if now := screenText(tm); now != last {
			last, since = now, time.Now()
		}
	}
	return last
}
