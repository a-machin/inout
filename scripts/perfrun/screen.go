package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/vt"
	"github.com/creack/pty"
)

const cols, rows = 220, 60

// A terminal that draws in one go is asked for with these: each drawing the
// window sends is between a drawStart and its end.
const (
	drawStart = "\x1b[?2026h"
	drawEnd   = "\x1b[?2026l"
	drawAsk   = "\x1b[?2026$p"
	drawYes   = "\x1b[?2026;2$y"
)

// window is the real InOut window in a pseudo-terminal, and the terminal it
// draws on. A time ends when the last bytes of a drawing are read, which is
// when a terminal shows it.
type window struct {
	cmd     *exec.Cmd
	pty     *os.File
	started time.Time
	gone    chan struct{}

	mu       sync.Mutex // everything below
	emu      *vt.Emulator
	tail     []byte // the end of what was read last, for a sequence cut in two
	want     func() bool
	seen     chan time.Time
	painted  time.Time // when something first showed
	drawings int
	bytes    int
}

func openWindow(bin string, env []string, dir string) (*window, error) {
	w := &window{cmd: exec.Command(bin), emu: vt.NewEmulator(cols, rows), gone: make(chan struct{})}
	w.cmd.Env, w.cmd.Dir = env, dir
	w.started = time.Now()
	var err error
	if w.pty, err = pty.StartWithSize(w.cmd, &pty.Winsize{Cols: cols, Rows: rows}); err != nil {
		return nil, err
	}
	go func() { // what a terminal answers when it's asked about itself
		b := make([]byte, 1024)
		for {
			n, err := w.emu.Read(b)
			if err != nil {
				return
			}
			w.pty.Write(b[:n])
		}
	}()
	go w.read()
	return w, nil
}

func (w *window) read() {
	defer close(w.gone)
	b := make([]byte, 1<<16)
	for {
		n, err := w.pty.Read(b)
		at := time.Now()
		if err != nil {
			w.cmd.Wait()
			return
		}
		w.mu.Lock()
		w.bytes += n
		if w.count(b[:n], drawAsk) > 0 {
			w.pty.WriteString(drawYes)
		}
		// A drawing at a time, so what is looked for is looked for as each ends.
		for _, part := range drawings(w.tail, b[:n]) {
			w.drawings += w.count(part, drawStart)
			ended := w.count(part, drawEnd) > 0
			w.tail = append(w.tail, part...)
			w.tail = append(w.tail[:0], w.tail[max(0, len(w.tail)-16):]...)
			w.emu.Write(part)
			if w.painted.IsZero() && w.anything() {
				w.painted = at
			}
			// Before the first whole drawing there is no end to wait for.
			if w.want != nil && (ended || w.drawings == 0) && w.want() {
				w.seen <- at
				w.want = nil
			}
		}
		w.mu.Unlock()
	}
}

// drawings is b cut after each drawing's end, the first of which may have
// begun in tail, what was read before it.
func drawings(tail, b []byte) [][]byte {
	var parts [][]byte
	for k := len(drawEnd) - 1; k > 0; k-- {
		if rest := []byte(drawEnd[k:]); bytes.HasSuffix(tail, []byte(drawEnd[:k])) && bytes.HasPrefix(b, rest) {
			parts, b = append(parts, b[:len(rest)]), b[len(rest):]
			break
		}
	}
	return append(parts, bytes.SplitAfter(b, []byte(drawEnd))...)
}

// count is how many of seq end in b, the last of which may have begun in
// what was read before it.
func (w *window) count(b []byte, seq string) int {
	return endingIn(w.tail, b, seq)
}

func endingIn(tail, b []byte, seq string) int {
	if keep := len(seq) - 1; len(tail) > keep {
		tail = tail[len(tail)-keep:]
	}
	return bytes.Count(append(bytes.Clone(tail), b...), []byte(seq))
}

func (w *window) anything() bool {
	for y := range rows {
		if strings.TrimSpace(w.row(y, 0)) != "" {
			return true
		}
	}
	return false
}

// row is the text of row y from column x on.
func (w *window) row(y, x int) string {
	var b strings.Builder
	for ; x < cols; x++ {
		if c := w.emu.CellAt(x, y); c == nil || c.Content == "" {
			b.WriteByte(' ')
		} else {
			b.WriteString(c.Content)
		}
	}
	return b.String()
}

func (w *window) text() string {
	var b strings.Builder
	for y := range rows {
		b.WriteString(w.row(y, 0) + "\n")
	}
	return b.String()
}

// screen is the text on screen now.
func (w *window) screen() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text()
}

var errSlow = errors.New("it never showed")

// do sends keys and gives how long the window took to draw what want looks
// for, which must not be there already.
func (w *window) do(keys string, want func() bool) (time.Duration, error) {
	w.mu.Lock()
	if want() {
		w.mu.Unlock()
		return 0, errors.New("it was on screen before the keys were sent")
	}
	seen := make(chan time.Time, 1)
	w.want, w.seen = want, seen
	w.mu.Unlock()
	at := time.Now()
	if _, err := w.pty.WriteString(keys); err != nil {
		return 0, err
	}
	select {
	case then := <-seen:
		return then.Sub(at), nil
	case <-w.gone:
		return 0, errors.New("the window ended")
	case <-time.After(10 * time.Second):
		w.mu.Lock()
		w.want = nil
		w.mu.Unlock()
		return 0, errSlow
	}
}

// until waits for ok, which is asked with the screen held still.
func (w *window) until(what string, wait time.Duration, ok func() bool) error {
	for end := time.Now().Add(wait); ; time.Sleep(20 * time.Millisecond) {
		w.mu.Lock()
		yes := ok()
		w.mu.Unlock()
		if yes {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("waited %v for %s; on screen:\n%s", wait, what, w.screen())
		}
	}
}

// marker is what a stand-in's lines start with: its number and the line's.
var marker = regexp.MustCompile(`§(\d{3})§(\d{6})§`)

// showing is which stand-in is on screen in the middle rows, and the number
// of the first line of it seen there, or -1.
func (w *window) showing() (tab, line int) {
	for y := 20; y < 50; y++ {
		if m := marker.FindStringSubmatch(w.row(y, 0)); m != nil {
			tab, _ = strconv.Atoi(m[1])
			line, _ = strconv.Atoi(m[2])
			return tab, line
		}
	}
	return -1, -1
}

// find is where text is in the columns on the left, or -1.
func (w *window) find(text string) (x, y int) {
	for y := range rows {
		var line strings.Builder
		at := map[int]int{} // byte in line to column
		for x := range 80 {
			at[line.Len()] = x
			if c := w.emu.CellAt(x, y); c == nil || c.Content == "" {
				line.WriteByte(' ')
			} else {
				line.WriteString(c.Content)
			}
		}
		if i := strings.Index(line.String(), text); i >= 0 {
			return at[i], y
		}
	}
	return -1, -1
}

// letter is one from the i-th on that isn't on screen.
func (w *window) letter(i int) (string, error) {
	t := w.screen()
	for j := range manyKeys {
		if k := string(rune(firstKey + (i+j)%manyKeys)); !strings.Contains(t, k) {
			return k, nil
		}
	}
	return "", errors.New("every letter is on screen already")
}

func (w *window) background(x, y int) string {
	c := w.emu.CellAt(x, y)
	if c == nil {
		return ""
	}
	return fmt.Sprint(c.Style.Bg)
}

func (w *window) close() {
	w.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-w.gone:
	case <-time.After(3 * time.Second):
		w.cmd.Process.Kill()
		<-w.gone
	}
	w.pty.Close()
	w.emu.Close()
}
