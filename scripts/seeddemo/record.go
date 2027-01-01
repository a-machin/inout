package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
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
	Cols  int            `json:"cols"`
	Rows  int            `json:"rows"`
	Marks map[string]int `json:"marks"` // milliseconds from the start
	// Styles is each way text is drawn: its colour, the colour behind it, and b
	// for bold, d dim, i the other way round and u underlined.
	Styles [][3]string `json:"styles"`
	Frames []frame     `json:"frames"`

	known map[[3]string]int
}

// frame is the rows that changed, each as text and its style's number by turns.
type frame struct {
	At   int           `json:"at"`
	Rows map[int][]any `json:"rows"`
}

// piece is some text and how it's drawn.
type piece [4]string

// pack is row as a recording keeps it.
func (r *recording) pack(row []piece) []any {
	out := []any{}
	for _, p := range row {
		style := [3]string{p[1], p[2], p[3]}
		n, ok := r.known[style]
		if !ok {
			n = len(r.Styles)
			r.known[style], r.Styles = n, append(r.Styles, style)
		}
		out = append(out, p[0], n)
	}
	return out
}

// write puts rec in file as a script the page can load from a folder as well
// as a site, under the file's name.
func (r *recording) write(file string) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "(window.SCREENS ||= {})[%q] = ", strings.TrimSuffix(filepath.Base(file), ".js"))
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return err
	}
	return os.WriteFile(file, b.Bytes(), 0o644)
}

// lists is how wide the projects and the sessions are beside a session.
const lists = 66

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
	for name, hex := range theme.Repos(theme.Default()) {
		if out[hex] == "" {
			out[hex] = name
		}
	}
	// Behind a box the window is dimmed, as internal/app's Dim does it: 30% of
	// the way to black, or to white in a light theme.
	for hex, name := range maps.Clone(out) {
		var c [3]int
		fmt.Sscanf(hex, "#%02x%02x%02x", &c[0], &c[1], &c[2])
		for i := range c {
			c[i] = int(float64(c[i])*.7 + .5)
		}
		if hex := fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]); out[hex] == "" || strings.HasPrefix(out[hex], "dim ") && "dim "+name < out[hex] {
			out[hex] = "dim " + name
		}
	}
	return out
}

// rowOf is the cells of row y up to cols.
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
// writes what it showed to file. A window wide enough for the lists has those
// alone written too, beside it as lists-<scene>.js, for a phone's page.
func record(name string, cols, rows int, file string) error {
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
	in := kitchen
	if sc.In != nil {
		in = *sc.In
	}
	if _, err := fill(in); err != nil {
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
	rec := &recording{Cols: cols, Rows: rows, Marks: map[string]int{}, known: map[[3]string]int{}}
	side := &recording{Cols: lists, Rows: rows, Marks: rec.Marks, known: map[[3]string]int{}}
	// take keeps the rows of the first so many columns that aren't as they were.
	take := func(r *recording, was []string, at int) {
		f := frame{At: at, Rows: map[int][]any{}}
		for y := range rows {
			row := rowOf(emu, y, r.Cols, names)
			b, _ := json.Marshal(row)
			if string(b) != was[y] {
				was[y], f.Rows[y] = string(b), r.pack(row)
			}
		}
		if len(f.Rows) > 0 {
			r.Frames = append(r.Frames, f)
		}
	}
	was, sideWas := make([]string, rows), make([]string, rows)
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
		now := int(time.Since(start).Milliseconds())
		mu.Lock()
		take(rec, was, now)
		if cols > lists {
			take(side, sideWas, now)
		}
		mu.Unlock()
		time.Sleep(40 * time.Millisecond)
	}
	if _, asks := rec.Marks["asked"]; cols > lists && asks {
		if err := side.write(filepath.Join(filepath.Dir(file), "lists-"+name+".js")); err != nil {
			return err
		}
	}
	return rec.write(file)
}
