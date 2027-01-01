package main

import (
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
	"github.com/creack/pty"

	"github.com/AaronMachin/inout/internal/theme"
)

// A recording is what a real InOut window showed, as the web page plays it: the
// characters in each row and the theme's name for each colour, so the page can
// draw them in any of InOut's themes. Only rows that changed are kept.
type recording struct {
	Cols   int            `json:"cols"`
	Rows   int            `json:"rows"`
	Marks  map[string]int `json:"marks"` // milliseconds from the start
	Frames []frame        `json:"frames"`
}

type frame struct {
	At   int             `json:"at"`
	Rows map[int][]piece `json:"rows"`
}

// piece is some text, its colour, the colour behind it and how it's drawn: b
// for bold, d dim, i the other way round, u underlined.
type piece [4]string

// named gives the theme's names for its colours. Where two names have one
// colour the first here has it.
func named() map[string]string {
	out := map[string]string{}
	colours := theme.Names(theme.Default())
	for name, hex := range theme.All(theme.Default()) {
		colours[name] = hex
	}
	for _, name := range []string{"background", "text", "muted", "accent", "needsYou", "working", "done", "error", "surface", "raised", "border", "selected", "bar", "button", "keyCap", "waits", "open", "came", "gone", "hover", "hoverRow", "highlight", "pluginAccent", "running", "plan"} {
		if hex := colours[name]; hex != "" && out[hex] == "" {
			out[hex] = name
		}
	}
	return out
}

func rowOf(emu *vt.Emulator, y, cols int, names map[string]string) []piece {
	var out []piece
	of := func(c color.Color) string {
		if c == nil {
			return ""
		}
		r, g, b, _ := c.RGBA()
		hex := fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
		if n := names[hex]; n != "" {
			return n
		}
		return hex
	}
	for x := 0; x < cols; x++ {
		r := piece{" "}
		if c := emu.CellAt(x, y); c != nil {
			if c.Width == 0 && c.Content == "" {
				continue // the second half of a wide one
			}
			if c.Content != "" {
				r[0] = c.Content
			}
			r[1], r[2] = of(c.Style.Fg), of(c.Style.Bg)
			for _, a := range []struct {
				bit  uint8
				name string
			}{{uv.AttrBold, "b"}, {uv.AttrFaint, "d"}, {uv.AttrReverse, "i"}} {
				if c.Style.Attrs&a.bit != 0 {
					r[3] += a.name
				}
			}
			if c.Style.Underline != 0 {
				r[3] += "u"
			}
		}
		if n := len(out); n > 0 && out[n-1][1] == r[1] && out[n-1][2] == r[2] && out[n-1][3] == r[3] {
			out[n-1][0] += r[0]
			continue
		}
		out = append(out, r)
	}
	return out
}

// record plays one of the page's scenes in a real window of cols by rows, and
// writes what it showed to w.
func record(name string, cols, rows int, w io.Writer) error {
	sc, err := pageScene(name)
	if err != nil {
		return err
	}
	cmd := exec.Command("inout")
	cmd.Env = append(os.Environ(), "TERM=xterm-ghostty", "COLORTERM=truecolor")
	cmd.Dir = os.Getenv("HOME")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return err
	}
	defer tty.Close()
	var mu sync.Mutex
	emu := vt.NewEmulator(cols, rows)
	go func() { // what a terminal answers when it's asked about itself
		b := make([]byte, 1024)
		for {
			n, err := emu.Read(b)
			if err != nil {
				return
			}
			tty.Write(b[:n])
		}
	}()
	go func() {
		b := make([]byte, 1<<16)
		for {
			n, err := tty.Read(b)
			if err != nil {
				return
			}
			mu.Lock()
			if strings.Contains(string(b[:n]), "\x1b[?2026$p") {
				io.WriteString(tty, "\x1b[?2026;2$y")
			}
			emu.Write(b[:n])
			mu.Unlock()
		}
	}()
	send := func(keys string) { io.WriteString(tty, keys) }
	if _, err := fill(kitchen); err != nil {
		return err
	}
	send(ctrlAltP)
	time.Sleep(sec)
	send(sc.Start)
	time.Sleep(2 * sec)
	send(enter)
	time.Sleep(sec)
	send(ctrlShiftS) // its main agent
	wait := 65 * sec // as stage does, for what popped up to go
	if os.Getenv("QUICK") != "" {
		wait = 8 * sec
	}
	time.Sleep(wait)

	names := named()
	rec := recording{Cols: cols, Rows: rows, Marks: map[string]int{}}
	was := make([]string, rows)
	start := time.Now()
	next := 0
	for time.Since(start) < sc.Length {
		for next < len(sc.Steps) && time.Since(start) >= sc.Steps[next].At {
			s := sc.Steps[next]
			if s.Caption != "" {
				rec.Marks[s.Caption] = int(time.Since(start).Milliseconds())
			}
			if s.Keys != "" {
				send(s.Keys)
			}
			next++
		}
		f := frame{At: int(time.Since(start).Milliseconds()), Rows: map[int][]piece{}}
		mu.Lock()
		for y := range rows {
			r := rowOf(emu, y, cols, names)
			b, _ := json.Marshal(r)
			if string(b) != was[y] {
				was[y], f.Rows[y] = string(b), r
			}
		}
		mu.Unlock()
		if len(f.Rows) > 0 {
			rec.Frames = append(rec.Frames, f)
		}
		time.Sleep(40 * time.Millisecond)
	}
	return json.NewEncoder(w).Encode(rec)
}
