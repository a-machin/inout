// Package term keeps one tab's terminal on the server: an emulator rebuilt
// from what the tab's holder replays, kept up to date with its live output,
// and the way keys, pastes and the mouse reach the program.
package term

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/kitty"
	"github.com/AaronMachin/inout/internal/past"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
)

// infoTimeout is how long Info waits for the holder to answer.
const infoTimeout = time.Second

// infoMaxAge is how long an answer from the holder is reused: a little under
// the server's 2 s refresh of a tab in use, so each refresh gets a fresh answer.
const infoMaxAge = 1800 * time.Millisecond

// infoGiveUp is how long a request goes unanswered before Info asks again.
// Until then a slow holder isn't sent more requests to fall behind on.
const infoGiveUp = 10 * time.Second

// Plain is one row of text without styles.
type Plain struct {
	Text    string
	Wrapped bool // the row continues on the next one
}

// Term is one tab's terminal on the server.
type Term struct {
	mu     sync.Mutex // guards emu, modes, signal and what past.go has
	emu    *vt.Emulator
	modes  modeState
	signal signal

	// What the screen showed (see past.go), guarded by mu too. lines is the
	// screen as last read, nil once it has changed since.
	past    *past.Tab
	lines   []string
	drawnAt time.Time // when the screen last changed
	unkept  bool      // and it hasn't been kept since
	keptOr  time.Time // when it first changed after the last one kept

	// replaying is set while the replay of a program that was already running
	// is applied. It is only changed with mu held, so a handler that emu.Write
	// calls can go by it. What the emulator sends meanwhile is dropped.
	replaying atomic.Bool

	conn *holder.Conn

	changed   chan struct{}
	exited    chan int
	inputLost chan struct{}
	detached  chan struct{}
	detaching atomic.Bool   // Detach was called, so the connection ending isn't the holder dying
	done      chan struct{} // closed when readFrames returns

	infoMu    sync.Mutex
	info      holderInfo
	infoTime  time.Time     // when the newest answer came, zero before the first
	infoAsked time.Time     // when the last request went, zero before the first
	infoAge   time.Time     // what the newest answer is aged from (see keepInfo)
	infoNew   chan struct{} // closed, and replaced, when an answer comes

	reexecMu     sync.Mutex
	reexecAnswer chan error // where a ReexecFailed goes, while a Reexec waits
}

type holderInfo struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

// Attach builds the tab's terminal from what the holder on c sends: the
// replay, then live output. Bytes the emulator sends back to the program
// (key presses, query replies) go to the holder as Input.
//
// When the holder's ring has not wrapped, the replay is the program's whole
// output and sets every mode itself, so m is not used. When it has wrapped
// (or the holder doesn't say), the replay may have lost the sequences that
// set them: the alternate screen and mouse modes from m go in before the
// replay, and the kitty stack is overwritten with m's snapshot after it,
// so a push that is still in the replay isn't stacked on top of the saved one.
//
// The screen is built at the pty's size when the holder says what it is, and
// at cols by rows otherwise: the replay was drawn for the pty's size, and a
// window that then shows the tab at that size sends the program no resize,
// so it never redraws.
//
// The replay holds the questions the program has asked its terminal (what it
// is, where the cursor is) as well as what it drew. With justStarted, for a
// program started a moment ago, nobody has answered them yet, so they are.
// Otherwise they had their answers when they were asked, and are left alone:
// an answer now would reach the program as if it had been typed. One asked
// while nothing was attached goes unanswered too, as it looks the same.
func Attach(c *holder.Conn, cols, rows, scrollback int, m store.Modes, justStarted bool) *Term {
	if h := c.Hello(); h.Cols > 0 && h.Rows > 0 {
		cols, rows = h.Cols, h.Rows
	}
	wrapped := c.Hello().Wrapped == nil || *c.Hello().Wrapped
	var kittyAfterReplay []int
	if wrapped {
		kittyAfterReplay = m.Kitty
		if kittyAfterReplay == nil {
			kittyAfterReplay = []int{}
		}
		m.Kitty = nil
	} else {
		m = store.Modes{}
	}
	t := newTerm(cols, rows, scrollback, m, func(p []byte) { c.Send(holder.Input, p) })
	t.conn = c
	go t.readFrames(kittyAfterReplay, justStarted)
	return t
}

// newTerm makes a Term whose program input goes to send, with no holder.
func newTerm(cols, rows, scrollback int, m store.Modes, send func([]byte)) *Term {
	t := &Term{
		emu:       vt.NewEmulator(cols, rows),
		modes:     modeState{mouse: map[int]bool{}},
		past:      pastScreens.Tab(),
		changed:   make(chan struct{}, 1),
		exited:    make(chan int, 1),
		inputLost: make(chan struct{}, 1),
		detached:  make(chan struct{}),
		done:      make(chan struct{}),
		infoNew:   make(chan struct{}),
	}
	if scrollback > 0 {
		t.emu.SetScrollbackSize(scrollback)
	}
	go t.pumpInput(send)
	registerModeHandlers(t.emu, &t.modes)
	t.registerSignalHandlers(t.emu)
	registerThemeHandlers(t.emu, &t.modes)
	t.mu.Lock()
	t.modes.restore(t.emu, m)
	t.mu.Unlock()
	return t
}

// pumpInput forwards what the emulator writes to its input pipe. It runs
// without the lock, so handlers that reply while emu.Write holds it can't
// deadlock. What comes out during a replay is dropped (see applySaved).
func (t *Term) pumpInput(send func([]byte)) {
	buf := make([]byte, 32<<10)
	for {
		n, err := t.emu.Read(buf)
		if n > 0 && !t.replaying.Load() {
			send(append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			return
		}
	}
}

// readFrames applies what the holder sends. kittyAfterReplay, when not nil,
// replaces the kitty stack once the replay (the first Output) is applied.
// justStarted is Attach's.
func (t *Term) readFrames(kittyAfterReplay []int, justStarted bool) {
	defer close(t.done)
	gotExit := false
	replayed := false
	widths := t.conn.Hello().Widths
	for f := range t.conn.Frames() {
		switch f.Type {
		case holder.Output:
			if replayed {
				t.output(f.Payload)
				break
			}
			replayed = true
			var then func()
			if kittyAfterReplay != nil {
				then = func() { t.modes.restoreKitty(kittyAfterReplay) }
			}
			if justStarted {
				t.apply(f.Payload, widths, then)
			} else {
				t.applySaved(f.Payload, widths, then)
			}
		case holder.Info:
			t.keepInfo(f.Payload)
		case holder.ReexecFailed:
			var e struct {
				Error string `json:"error"`
			}
			json.Unmarshal(f.Payload, &e)
			if e.Error == "" {
				e.Error = "the holder couldn't swap itself"
			}
			t.reexecMu.Lock()
			if t.reexecAnswer != nil {
				t.reexecAnswer <- errors.New(e.Error)
				t.reexecAnswer = nil
			}
			t.reexecMu.Unlock()
		case holder.InputLost:
			select {
			case t.inputLost <- struct{}{}:
			default: // said, and not heard yet
			}
		case holder.Exit:
			var e struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(f.Payload, &e); err != nil {
				log.Printf("term: holder sent an exit code that isn't JSON (%v); reporting -1", err)
				e.Code = -1
			}
			gotExit = true
			select {
			case t.exited <- e.Code:
			default: // a second Exit; the first one stands
			}
		}
	}
	if !gotExit && !t.detaching.Load() {
		close(t.detached)
	}
	t.closeEmulator()
}

// output applies program output, then signals Changed. The first output is
// the holder's replay, whose ring may have cut a character in two at its
// start; x/vt's parser drops the leftover continuation bytes rather than
// drawing them, so the rest of the row stays where it was.
func (t *Term) output(p []byte) { t.apply(p, nil, nil) }

// apply is output, wrapped at the widths it was drawn for when they're given
// (see write), with then (if not nil) run under the same lock straight after
// the output is written.
func (t *Term) apply(p []byte, widths []holder.Width, then func()) {
	t.mu.Lock()
	t.write(p, widths, then)
	t.mu.Unlock()
	t.signalChanged()
}

// applySaved is apply for output from before, whose questions aren't to be
// answered. Keys, pastes, focus and the mouse are sent with the lock held, so
// none can come out of the emulator while this has it: all that does is
// answers. The first inputSent keeps what was sent just before from being
// dropped, and the second keeps the last answer from getting through.
func (t *Term) applySaved(p []byte, widths []holder.Width, then func()) {
	t.mu.Lock()
	t.inputSent()
	t.replaying.Store(true)
	t.write(p, widths, then)
	t.inputSent()
	t.replaying.Store(false)
	t.mu.Unlock()
	t.signalChanged()
}

// inputSent waits until pumpInput has dealt with everything the emulator has
// written to its input pipe. A write returns once its bytes are read, which is
// before pumpInput has done anything with them. An empty one is only taken by
// the read after that, and sends nothing.
func (t *Term) inputSent() { t.emu.InputPipe().Write(nil) }

// write is for apply and applySaved, with t.mu held.
//
// A shell draws its prompt again when its width changes, first going up the
// rows the last one took at the width it had then. So each part of a replay
// wraps at its own width, or it would go up too far, over the last of the
// output. The screen isn't resized for it, as that cuts the ends of lines. A width
// greater than the screen's wraps at the screen's edge: that takes more rows
// than the shell knew of, which leaves an old prompt behind but hides nothing.
func (t *Term) write(p []byte, widths []holder.Width, then func()) {
	now := time.Now()
	t.keepDue(now)
	var done int64
	for _, w := range widths {
		at := min(max(w.At, done), int64(len(p)))
		t.emu.Write(p[done:at])
		t.emu.SetWrap(w.Cols)
		done = at
	}
	t.emu.Write(p[done:])
	t.emu.SetWrap(0)
	t.drew(now)
	if then != nil {
		then()
	}
}

func (t *Term) signalChanged() {
	select {
	case t.changed <- struct{}{}:
	default:
	}
}

func (t *Term) closeEmulator() {
	t.past.Close()
	t.emu.Close()
}

// Changed is signalled after output is applied. It has one slot, so a
// reader that falls behind sees one signal for many updates.
func (t *Term) Changed() <-chan struct{} { return t.changed }

// Exited delivers the program's exit code once the holder reports it.
func (t *Term) Exited() <-chan int { return t.exited }

// InputLost says that something typed was dropped, as the program isn't
// reading and too much waits for it already.
func (t *Term) InputLost() <-chan struct{} { return t.inputLost }

// Detached is closed when the holder connection drops without an exit code
// and without Detach being called, which means the holder died.
func (t *Term) Detached() <-chan struct{} { return t.detached }

// SendKey sends k to the program, kitty-encoded when the program asked for
// that and the encoder handles the key, otherwise the legacy way.
func (t *Term) SendKey(k uv.Key) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sendKey(k)
}

// EntersLine reports whether k is what a shell enters its line with, by what the
// program would be sent for it as its modes are now.
func (t *Term) EntersLine(k uv.Key) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	k.Mod &^= uv.ModCapsLock | uv.ModNumLock
	seq, ok := kitty.Encode(k, t.modes.kitty.Current())
	if !ok {
		seq = t.emu.KeySequence(uv.KeyPressEvent(k))
	}
	return seq == "\r" || seq == "\n"
}

func (t *Term) sendKey(k uv.Key) {
	// Kitty terminals add caps lock and num lock to the modifiers of any key
	// they send as an escape code, and the disambiguate flag the window always
	// asks for sends ctrl+c that way. The encoders match exact modifiers, so
	// ctrl+c with caps lock on would send nothing. Text still carries the case.
	k.Mod &^= uv.ModCapsLock | uv.ModNumLock
	if seq, ok := kitty.Encode(k, t.modes.kitty.Current()); ok {
		t.emu.SendText(seq)
		return
	}
	t.emu.SendKey(uv.KeyPressEvent(k))
}

// Paste sends text as a paste, bracketed if the program asked for that.
func (t *Term) Paste(text string) {
	text = Pasteable(text)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.Paste(text)
}

// Pasteable is text without the codes that start and end a paste, as other
// terminals have it: after one, the rest would reach the program as keys.
func Pasteable(text string) string {
	if !strings.Contains(text, "~") {
		return text
	}
	out := make([]byte, 0, len(text))
	for i := range len(text) {
		out = append(out, text[i])
		if text[i] == '~' { // looked at in what's kept, as taking one out can make another
			out = out[:len(out)-pasteCode(out)]
		}
	}
	return string(out)
}

// pasteCode is how many bytes at the end of b, up to its "~", are a code that
// starts or ends a paste, 0 for none.
func pasteCode(b []byte) int {
	at := len(b) - 1
	for at > 0 && strings.IndexByte("0123456789;:", b[at-1]) >= 0 {
		at--
	}
	first, _, _ := strings.Cut(strings.ReplaceAll(string(b[at:len(b)-1]), ":", ";"), ";")
	if first = strings.TrimLeft(first, "0"); first != "200" && first != "201" {
		return 0
	}
	before := b[:at]
	switch r, size := utf8.DecodeLastRune(before); {
	case bytes.HasSuffix(before, []byte("\x1b[")):
		at -= 2
	case r == '\u009b', r == utf8.RuneError && size == 1 && before[at-1] == 0x9b: // the same in one character, and in one byte
		at -= size
	default:
		return 0
	}
	return len(b) - at
}

// Focus tells the program it was shown (in) or hidden (out): ESC [ I or
// ESC [ O, and only when it turned on focus events (DECSET 1004). x/vt checks
// the mode, so a program that didn't ask gets nothing.
func (t *Term) Focus(in bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if in {
		t.emu.Focus()
	} else {
		t.emu.Blur()
	}
}

// ThemeTurned tells the program that the theme is now a light one, or a dark
// one, if it asked to be told.
func (t *Term) ThemeTurned() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.modes.theme {
		io.WriteString(t.emu.InputPipe(), lightOrDark())
	}
}

// Resize resizes the emulator and the program's pty.
func (t *Term) Resize(cols, rows int) {
	t.mu.Lock()
	now := time.Now()
	t.keepDue(now)
	t.emu.Resize(cols, rows)
	t.drew(now)
	t.mu.Unlock()
	if t.conn != nil {
		p, _ := json.Marshal(struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}{cols, rows})
		t.conn.Send(holder.Resize, p)
	}
}

// Wheel passes one wheel notch at cell (x, y) to the program: as a mouse
// report if it tracks the mouse, as lines arrow keys if it is on the alternate
// screen, and not at all otherwise (the app scrolls its own view).
func (t *Term) Wheel(up bool, x, y int, mod uv.KeyMod, lines int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.modes.tracksMouse():
		button := uv.MouseWheelDown
		if up {
			button = uv.MouseWheelUp
		}
		t.emu.SendMouse(uv.MouseWheelEvent{X: x, Y: y, Button: button, Mod: mod})
	case t.modes.alt:
		code := uv.KeyDown
		if up {
			code = uv.KeyUp
		}
		for range lines {
			t.sendKey(uv.Key{Code: code})
		}
	}
}

// WantsWheel reports whether Wheel would send the program anything.
func (t *Term) WantsWheel() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.modes.tracksMouse() || t.modes.alt
}

// WantsMouse reports whether the program tracks the mouse, so Mouse would
// send it presses.
func (t *Term) WantsMouse() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.modes.tracksMouse()
}

// Mouse passes a press, motion or release to the program while it tracks
// the mouse, and motion only as its mode asks: 1000 takes none, 1002 only
// with a button held, 1003 all of it. x/vt knows whether to report but not
// which motion, and its reports without the SGR encoding (1006) are wrong
// for releases and for cells past column 95, so those are written here. A cell
// off the screen is taken as the nearest on it, but for motion with no button,
// which goes past the last column and row: that's how a program hears that the
// pointer has left it.
func (t *Term) Mouse(e protocol.MouseEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.modes.tracksMouse() {
		return
	}
	// A window sends cells on the screen, but one below 0 would be a control
	// byte in the old encoding: typed, not clicked.
	x, y := max(min(e.X, t.emu.Width()-1), 0), max(min(e.Y, t.emu.Height()-1), 0)
	if e.Kind == protocol.MouseMotion && e.Button == 0 && (x != e.X || y != e.Y) {
		x, y = t.emu.Width(), t.emu.Height()
	}
	m := uv.Mouse{X: x, Y: y, Button: uv.MouseButton(e.Button), Mod: uv.KeyMod(e.Mod)}
	var ev uv.MouseEvent
	switch e.Kind {
	case protocol.MousePress:
		ev = uv.MouseClickEvent(m)
	case protocol.MouseRelease:
		ev = uv.MouseReleaseEvent(m)
	case protocol.MouseMotion:
		if !t.modes.mouse[1003] && (!t.modes.mouse[1002] || m.Button == uv.MouseNone) {
			return
		}
		ev = uv.MouseMotionEvent(m)
	default:
		return
	}
	if t.modes.mouse[1006] {
		t.emu.SendMouse(ev)
		return
	}
	t.emu.SendText(oldMouseReport(e.Kind, m))
}

// oldMouseMax is the furthest cell a report without the SGR encoding can
// name: each of its numbers is one byte, the cell counted from 33.
const oldMouseMax = 255 - 33

// oldMouseReport is m as a program that tracks the mouse without the SGR
// encoding gets it. A release doesn't say which button. A cell past
// oldMouseMax can't be said, so it is "", but for a release, which a
// program must not miss: it goes at the furthest cell.
func oldMouseReport(kind string, m uv.Mouse) string {
	if kind == protocol.MouseRelease {
		m.Button, m.X, m.Y = uv.MouseNone, min(m.X, oldMouseMax), min(m.Y, oldMouseMax)
	}
	if m.X > oldMouseMax || m.Y > oldMouseMax {
		return ""
	}
	b := ansi.EncodeMouseButton(m.Button, kind == protocol.MouseMotion,
		m.Mod.Contains(uv.ModShift), m.Mod.Contains(uv.ModAlt), m.Mod.Contains(uv.ModCtrl))
	return "\x1b[M" + string([]byte{b + 32, byte(m.X + 33), byte(m.Y + 33)})
}

// View is the screen and where it sits among the tab's lines, all read at
// one moment. A line's number is Dropped plus its index from the oldest
// line held, so the screen's first row is line Dropped+History.
type View struct {
	Lines        []string
	Cursor       uv.Position
	CursorHidden bool
	WantsWheel   bool
	WantsMouse   bool
	WantsMotion  bool // with no button held too
	History      int  // lines of history held above the screen
	Dropped      int  // lines that have left the top of the history
}

// View reads the screen, the cursor, the mouse modes and the history's
// length under one lock, so they agree with each other.
func (t *Term) View() View {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines, cursor, hidden := t.screen()
	sb := t.emu.Scrollback()
	return View{Lines: lines, Cursor: cursor, CursorHidden: hidden,
		WantsWheel: t.modes.tracksMouse() || t.modes.alt, WantsMouse: t.modes.tracksMouse(), WantsMotion: t.modes.mouse[1003], History: sb.Len(), Dropped: sb.Dropped()}
}

// CursorLine is the cursor row's line number, numbered as HistoryPage names
// lines: Dropped plus the history's length, then the screen's rows.
func (t *Term) CursorLine() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	sb := t.emu.Scrollback()
	return sb.Dropped() + sb.Len() + t.emu.CursorPosition().Y
}

// Dropped is how many lines have left the top of the history.
func (t *Term) Dropped() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.Scrollback().Dropped()
}

// Screen returns one styled string per row, the cursor position and whether
// the program has hidden the cursor.
func (t *Term) Screen() (lines []string, cursor uv.Position, cursorHidden bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.screen()
}

func (t *Term) screen() (lines []string, cursor uv.Position, cursorHidden bool) {
	return slices.Clone(t.rendered()), t.emu.CursorPosition(), t.emu.CursorHidden()
}

// SolidLines is the screen's rows as unstyled text, with what is drawn faint
// left out: a prompt box's hint of what to type isn't anything typed.
func (t *Term) SolidLines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, t.emu.Height())
	line := make(uv.Line, t.emu.Width()) // each row's in turn, as its text is copied out
	for y := range out {
		t.readLine(line, y)
		for x := range line {
			if line[x].Style.Attrs&uv.AttrFaint != 0 {
				line[x] = uv.Cell{Content: " ", Width: 1}
			}
		}
		out[y] = line.String()
	}
	return out
}

// History returns up to count styled lines of scrollback starting at from,
// where 0 is the oldest.
func (t *Term) History(from, count int) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	sb := t.emu.Scrollback()
	var out []string
	var line uv.Line
	for i := max(from, 0); i < from+count && i < sb.Len(); i++ {
		line = sb.AppendLine(line[:0], i)
		out = append(out, line.Render())
	}
	return out
}

// HistoryLen is how many lines of scrollback there are.
func (t *Term) HistoryLen() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.ScrollbackLen()
}

// PlainLines returns up to count rows of unstyled text starting at from,
// counting through the scrollback (oldest first) and then the screen.
func (t *Term) PlainLines(from, count int) []Plain {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.plainLines(from, count)
}

// LinkTarget is an OSC 8 hyperlink URL and the row it was last seen on, in
// the numbering PlainLines uses (the scrollback oldest first, then the screen).
type LinkTarget struct {
	URL string
	Row int
}

// LinkTargets returns the OSC 8 hyperlink URLs held in the scrollback and on
// the screen, each once at its last appearance, ordered by that appearance
// (oldest first). The scrollback keeps each cell's link, so history is
// covered as well as the screen.
func (t *Term) LinkTargets() []LinkTarget {
	t.mu.Lock()
	defer t.mu.Unlock()
	var seen []LinkTarget
	row := 0
	add := func(line uv.Line) {
		prev := ""
		for i := range line {
			u := line[i].Link.URL
			if u != "" && u != prev {
				seen = append(seen, LinkTarget{u, row})
			}
			if u != "" || !line[i].IsZero() {
				prev = u
			}
		}
		row++
	}
	sb := t.emu.Scrollback()
	var line uv.Line
	for i := 0; i < sb.Len(); i++ {
		line = sb.AppendLine(line[:0], i)
		add(line)
	}
	for y := 0; y < t.emu.Height(); y++ {
		add(t.screenLine(y))
	}
	last := make(map[string]int, len(seen))
	for i, l := range seen {
		last[l.URL] = i
	}
	var out []LinkTarget
	for i, l := range seen {
		if last[l.URL] == i {
			out = append(out, l)
		}
	}
	return out
}

// Page is rows read by line number (see View).
type Page struct {
	From    int // the first row's line number, after clamping to what is held
	Dropped int
	// Held is the history lines held, for styled rows, or those plus the
	// screen's rows, for plain ones.
	Held   int
	Styled []string
	Plain  []Plain
}

// HistoryPage returns up to count styled history rows from line number
// first, or plain rows through the history and then the screen.
func (t *Term) HistoryPage(first, count int, plain bool) Page {
	t.mu.Lock()
	defer t.mu.Unlock()
	sb := t.emu.Scrollback()
	p := Page{Dropped: sb.Dropped(), Held: sb.Len()}
	if plain {
		p.Held += t.emu.Height()
	}
	from := min(max(first-p.Dropped, 0), p.Held)
	if end := first + count - p.Dropped; end > from {
		if plain {
			p.Plain = t.plainLines(from, end-from)
		} else {
			var line uv.Line
			for i := from; i < end && i < sb.Len(); i++ {
				line = sb.AppendLine(line[:0], i)
				p.Styled = append(p.Styled, line.Render())
			}
		}
	}
	p.From = p.Dropped + from
	return p
}

func (t *Term) plainLines(from, count int) []Plain {
	sb := t.emu.Scrollback()
	width, history := t.emu.Width(), sb.Len()
	total := history + t.emu.Height()
	var out []Plain
	var held uv.Line
	for i := max(from, 0); i < from+count && i < total; i++ {
		if i < history {
			held = sb.AppendLine(held[:0], i)
			// The pane may have been another width then.
			out = append(out, Plain{Text: held.String(), Wrapped: sb.Full(i)})
			continue
		}
		line := t.screenLine(i - history)
		out = append(out, Plain{Text: line.String(), Wrapped: continues(line, width)})
	}
	return out
}

func (t *Term) screenLine(y int) uv.Line {
	line := make(uv.Line, t.emu.Width())
	t.readLine(line, y)
	return line
}

// readLine puts row y of the screen in line, in place of what's in it.
func (t *Term) readLine(line uv.Line, y int) {
	clear(line)
	for x := range line {
		if c := t.emu.CellAt(x, y); c != nil {
			line[x] = *c
		}
	}
}

// continues reports whether a row on the screen runs on into the next. uv.Line has no wrap
// marker, so a row counts as wrapped when its last column holds something:
// a non-blank character, or the second half of a wide one.
func continues(l uv.Line, width int) bool {
	for i := len(l) - 1; i >= 0; i-- {
		c := &l[i]
		if c.IsZero() {
			continue // the right half of a wide character, or a trimmed cell
		}
		if c.Content == "" || c.Content == " " {
			return false
		}
		return i+max(c.Width, 1) >= width
	}
	return false
}

// AskAgain has the next Info ask the holder, however new the last answer is,
// for one that goes by where the program is this moment.
func (t *Term) AskAgain() {
	t.infoMu.Lock()
	t.infoAge = time.Time{}
	t.infoMu.Unlock()
}

// Info is the foreground process's pid, name and folder, from the holder's
// newest answer. An answer is reused for infoMaxAge; when it is older, Info
// asks again and waits up to infoTimeout for the answer. An answer that comes
// after that is still kept, for the next call, so a holder that is slow to
// answer is late rather than never heard.
func (t *Term) Info() (pid int, name, cwd string) {
	t.infoMu.Lock()
	if t.conn == nil || (!t.infoTime.IsZero() && time.Since(t.infoAge) < infoMaxAge) {
		defer t.infoMu.Unlock()
		return t.info.PID, t.info.Name, t.info.Cwd
	}
	prevAsked := t.infoAsked
	waiting := prevAsked.After(t.infoTime) && time.Since(prevAsked) < infoGiveUp
	asked := prevAsked
	if !waiting {
		asked = time.Now()
		t.infoAsked = asked
	}
	answered := t.infoNew
	t.infoMu.Unlock()
	if !waiting && t.conn.Send(holder.InfoRequest, nil) != nil {
		// Nothing went out, so nothing is owed an answer: put the mark back
		// (unless another call has asked since) and return what is held.
		t.infoMu.Lock()
		defer t.infoMu.Unlock()
		if t.infoAsked.Equal(asked) {
			t.infoAsked = prevAsked
		}
		return t.info.PID, t.info.Name, t.info.Cwd
	}
	select {
	case <-answered:
	case <-time.After(infoTimeout):
	}
	t.infoMu.Lock()
	defer t.infoMu.Unlock()
	return t.info.PID, t.info.Name, t.info.Cwd
}

// keepInfo stores an answer from the holder, whenever it comes, and wakes
// any Info waiting for one. The answer is aged from when it was asked for,
// so one that took a while still leaves the next 2 s refresh asking again.
func (t *Term) keepInfo(p []byte) {
	var info holderInfo
	if json.Unmarshal(p, &info) != nil {
		return
	}
	t.infoMu.Lock()
	now := time.Now()
	t.info, t.infoTime, t.infoAge = info, now, now
	if !t.infoAsked.IsZero() {
		t.infoAge = t.infoAsked
	}
	close(t.infoNew)
	t.infoNew = make(chan struct{})
	t.infoMu.Unlock()
}

// ProgramPID is the pid of the program the holder started, or 0 when the
// Term has no holder.
func (t *Term) ProgramPID() int {
	if t.conn == nil {
		return 0
	}
	return t.conn.Hello().PID
}

// Build is the holder's inout build, "" when the holder is from before
// reloading (or the Term has no holder).
func (t *Term) Build() string {
	if t.conn == nil {
		return ""
	}
	return t.conn.Hello().Build
}

// StartedBy is the inout build that started the program, "" when that isn't
// known, as it was one from before it was kept.
func (t *Term) StartedBy() string {
	if t.conn == nil {
		return ""
	}
	return t.conn.Hello().StartedBy
}

// Drafts reports whether the program is a claude whose prompt box InOut can
// read (see draftedit).
func (t *Term) Drafts() bool { return t.conn != nil && t.conn.Hello().Drafts }

// HasHolder reports whether the Term is attached to a holder.
func (t *Term) HasHolder() bool { return t.conn != nil }

// Reexec asks the holder to swap itself for the inout binary installed now,
// keeping the program running, and waits up to within for the outcome. nil
// means the holder took it: the connection has closed, Detached is closed,
// and the holder is to be dialled again. An error means the holder carries
// on as it was. A holder with no Build doesn't know the request and is never
// sent it.
func (t *Term) Reexec(within time.Duration) error {
	if t.conn == nil {
		return errors.New("the tab has no holder")
	}
	if t.Build() == "" {
		return errors.New("the tab's holder is from before reloading, so it can't swap itself")
	}
	answer := make(chan error, 1)
	t.reexecMu.Lock()
	t.reexecAnswer = answer
	t.reexecMu.Unlock()
	defer func() {
		t.reexecMu.Lock()
		if t.reexecAnswer == answer {
			t.reexecAnswer = nil
		}
		t.reexecMu.Unlock()
	}()
	t.inputSent() // the holder drops what comes during the swap
	if err := t.conn.Send(holder.Reexec, nil); err != nil {
		return err
	}
	select {
	case err := <-answer:
		return err
	case <-t.done:
		select { // an answer read just before the connection closed
		case err := <-answer:
			return err
		default:
		}
		return nil
	case <-time.After(within):
		return fmt.Errorf("the holder didn't answer within %v", within)
	}
}

// Modes returns the modes to save with the tab's record.
func (t *Term) Modes() store.Modes {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.modes.snapshot()
}

// Detach drops the holder connection without hanging up, so the program
// keeps running and a later Attach can pick it up. Detached is not closed.
// It returns once the Term has stopped reading from the holder.
func (t *Term) Detach() {
	if t.conn == nil {
		return
	}
	t.detaching.Store(true)
	t.conn.Close()
	<-t.done
}

// Close asks the holder to hang up the program. The Term keeps running
// until the holder reports the exit.
func (t *Term) Close() {
	if t.conn != nil {
		t.conn.Send(holder.Close, nil)
	}
}
