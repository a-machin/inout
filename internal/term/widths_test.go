package term

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/store"
)

const longPrompt = "a-long-prompt-that-will-wrap-when-narrow:~/some/folder"

// A shell draws its prompt again when its window's width changes, going up as
// many rows as the last one took at the width it had then. A restart that
// wrapped it at another width would go up too far, over the last of the output.
func TestARestartKeepsTheLineAboveAPromptDrawnNarrow(t *testing.T) {
	const zsh = "\r\r\x1b[0m\x1b[27m\x1b[24m\x1b[J"
	type step struct {
		cols int
		draw string
	}
	for _, try := range []struct {
		name  string
		first string // the prompt as it was first drawn, 120 wide
		steps []step
		same  bool // whether the restart shows just what was there before it
	}{
		{"zsh", longPrompt + " % ", []step{
			{30, zsh + longPrompt + " % "},
			{120, "\r\r\x1b[A\x1b[0m\x1b[J" + longPrompt + " % "},
		}, true},
		{"zsh, a prompt of two lines", longPrompt + "\r\n% ", []step{
			{30, "\r\r\x1b[A\x1b[0m\x1b[J" + longPrompt + "\r\n% "},
			{120, "\r\r\x1b[A\x1b[A\x1b[0m\x1b[J" + longPrompt + "\r\n% "},
		}, true},
		{"bash", longPrompt + " $ ", []step{
			{30, "\r\x1b[K" + longPrompt[:31] + "\r" + longPrompt[30:] + " $ "},
			{120, "\r\x1b[K\x1b[A" + longPrompt + " $ "},
		}, true},
		{"zsh, dragged in and out", longPrompt + " % ", []step{
			{50, zsh + longPrompt + " % "},
			{30, "\r\r\x1b[A\x1b[J" + longPrompt + " % "},
			{20, "\r\r\x1b[A\x1b[J" + longPrompt + " % "},
			{60, "\r\r\x1b[A\x1b[A\x1b[J" + longPrompt + " % "},
			{120, "\r\r\x1b[J" + longPrompt + " % "},
		}, true},
		{"zsh, left narrow", longPrompt + " % ", []step{
			{30, zsh + longPrompt + " % "},
		}, false},
		{"zsh, left narrower than it began", longPrompt + " % ", []step{
			{30, zsh + longPrompt + " % "},
			{120, "\r\r\x1b[A\x1b[0m\x1b[J" + longPrompt + " % "},
			{70, zsh + longPrompt + " % "},
		}, true},
	} {
		t.Run(try.name, func(t *testing.T) {
			socket := startHolder(t, 120, 24, "sh", "-c", "stty raw -echo; echo ready; exec cat")
			tm, c := attach(t, socket, 120, 24, store.Modes{})
			waitFor(t, tm, busy, "the program", screenHas(tm, "ready"))
			draw := func(n int, s string) {
				mark := fmt.Sprintf("\x1b7\x1b[24;1Hdrawn %d\x1b8", n)
				c.Send(holder.Input, []byte(s+mark))
				waitFor(t, tm, busy, "the draw", screenHas(tm, fmt.Sprintf("drawn %d", n)))
			}
			draw(0, "\r\nline 298\r\nline 299\r\nline 300\r\n"+try.first)
			for i, s := range try.steps {
				tm.Resize(s.cols, 24)
				draw(i+1, s.draw)
			}
			before := screenText(tm)
			tm.Detach()

			cols := try.steps[len(try.steps)-1].cols
			again, _ := reattach(t, socket, cols, 24, store.Modes{})
			waitFor(t, again, busy, "the replay", screenHas(again, fmt.Sprintf("drawn %d", len(try.steps))))
			after := screenText(again)
			for _, line := range []string{"line 298", "line 299", "line 300"} {
				if !strings.Contains(after, line) {
					t.Errorf("%s has gone; screen:\n%s", line, after)
				}
			}
			if try.same && after != before {
				t.Errorf("the screen was\n%s\nand came back as\n%s", before, after)
			}
		})
	}
}

// What a narrow window cut off the ends of lines still comes back with a
// restart once it's wide again.
func TestARestartBringsBackTheEndsOfLinesANarrowWindowCut(t *testing.T) {
	socket := startHolder(t, 120, 24, "sh", "-c", "stty raw -echo; echo ready; exec cat")
	tm, c := attach(t, socket, 120, 24, store.Modes{})
	waitFor(t, tm, busy, "the program", screenHas(tm, "ready"))
	long := "a line that goes on well past thirty columns, to its end"
	c.Send(holder.Input, []byte("\r\n"+long+"\r\n"))
	waitFor(t, tm, busy, "the line", screenHas(tm, long))
	tm.Resize(30, 24)
	c.Send(holder.Input, []byte("narrow\r\n"))
	waitFor(t, tm, busy, "the narrow line", screenHas(tm, "narrow"))
	tm.Resize(120, 24)
	c.Send(holder.Input, []byte("wide\r\n"))
	waitFor(t, tm, busy, "the wide line", screenHas(tm, "wide"))
	tm.Detach()

	again, _ := reattach(t, socket, 120, 24, store.Modes{})
	waitFor(t, again, busy, "the replay", screenHas(again, "wide"))
	if !screenHas(again, long)() {
		t.Errorf("the line's end has gone; screen:\n%s", screenText(again))
	}
}
