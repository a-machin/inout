package term

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// startHolder runs a holder in this process on a short temp socket and kills
// its program when the test ends. It returns the socket path.
func startHolder(t *testing.T, cols, rows int, argv ...string) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "state")) // the holder looks there for what it gives Claude
	o := holder.Options{
		ID: "t1", Argv: argv, Cwd: dir, Cols: cols, Rows: rows,
		Env:    []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + dir, "PS1=$ "},
		Socket: filepath.Join(dir, "h.sock"), ServerSocket: filepath.Join(dir, "s.sock"),
		ExitFile: filepath.Join(dir, "h.exit"),
	}
	finished := make(chan struct{})
	go func() { holder.Run(o); close(finished) }()
	deadline := time.Now().Add(busy)
	for {
		if _, err := os.Stat(o.Socket); err == nil {
			break
		}
		select {
		case <-finished:
			t.Fatal("holder stopped before its socket appeared")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("holder socket did not appear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Cleanup(func() {
		if c, err := holder.Dial(o.Socket); err == nil {
			syscall.Kill(-c.Hello().PID, syscall.SIGKILL)
			c.Close()
		}
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("holder did not stop")
		}
	})
	return o.Socket
}

// attach dials the holder at socket and attaches a Term to it, as when its
// program has just been started.
func attach(t *testing.T, socket string, cols, rows int, m store.Modes) (*Term, *holder.Conn) {
	t.Helper()
	c, err := holder.Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return Attach(c, cols, rows, 1000, m, true), c
}

// reattach is attach to a program that was already running.
func reattach(t *testing.T, socket string, cols, rows int, m store.Modes) (*Term, *holder.Conn) {
	t.Helper()
	c, err := holder.Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return Attach(c, cols, rows, 1000, m, false), c
}

// wrapRing is a command whose output is more than the holder's 8 MB ring, so
// what came before it isn't in the replay. NULs, as they draw nothing: 9 MB of
// text takes the emulator most of ten seconds with -race.
const wrapRing = "head -c 9437184 /dev/zero"

// busy is how long a busy Mac may take over something that is a moment's
// work. Nothing here puts itself right later, so waiting this long hides
// nothing.
const busy = 30 * time.Second

// waitFor waits on Changed until ok is true or the timeout passes.
func waitFor(t *testing.T, tm *Term, timeout time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.After(timeout)
	for !ok() {
		select {
		case <-tm.Changed():
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			lines, _, _ := tm.Screen()
			t.Fatalf("timed out waiting for %s; screen:\n%s", what, ansi.Strip(strings.Join(lines, "\n")))
		}
	}
}

func screenText(tm *Term) string {
	lines, _, _ := tm.Screen()
	return ansi.Strip(strings.Join(lines, "\n"))
}

func screenHas(tm *Term, s string) func() bool {
	return func() bool { return strings.Contains(screenText(tm), s) }
}

func typeText(tm *Term, s string) {
	for _, r := range s {
		tm.SendKey(uv.Key{Code: r, Text: string(r)})
	}
}

func TestEchoReachesScreen(t *testing.T) {
	sock := startHolder(t, 80, 24, "/bin/sh")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	typeText(tm, "echo hi")
	tm.SendKey(uv.Key{Code: uv.KeyEnter})
	waitFor(t, tm, busy, "a line reading hi", func() bool {
		lines, _, _ := tm.Screen()
		for _, l := range lines {
			if strings.TrimSpace(ansi.Strip(l)) == "hi" {
				return true
			}
		}
		return false
	})
}

func TestKittyQueryAndShiftEnter(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[?u'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "the kitty query reply", screenHas(tm, "^[[?0u"))

	sock = startHolder(t, 80, 24, "sh", "-c", `printf '\033[>1u'; exec cat -v`)
	tm, _ = attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "the pushed flags", func() bool { return len(tm.Modes().Kitty) == 1 })
	tm.SendKey(uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift})
	waitFor(t, tm, busy, "Shift+Enter as CSI u", screenHas(tm, "^[[13;2u"))
}

func TestLegacyWhenNoFlags(t *testing.T) {
	sock := startHolder(t, 80, 24, "cat", "-v")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	tm.SendKey(uv.Key{Code: 'n', Mod: uv.ModCtrl})
	waitFor(t, tm, busy, "Ctrl+N as ^N", screenHas(tm, "^N"))
}

func TestModesSurviveReattach(t *testing.T) {
	// 9 MB of output is more than the holder's 8 MB ring, so the push
	// and the mouse modes are gone from the replay by the time we attach again.
	script := `printf '\033[>1u\033[?1002h\033[?1006h'; ` + wrapRing + `; echo; echo DO''NE; exec cat -v`
	sock := startHolder(t, 80, 24, "sh", "-c", script)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 60*time.Second, "the end of the output", screenHas(tm, "DONE"))
	saved := tm.Modes()
	if len(saved.Kitty) != 1 || saved.Kitty[0] != 1 {
		t.Fatalf("saved kitty stack = %v, want [1]", saved.Kitty)
	}
	tm.Detach()
	select {
	case <-tm.Detached():
		t.Fatal("Detached closed after a deliberate Detach, as if the holder had died")
	default:
	}

	tm2, c2 := reattach(t, sock, 80, 24, saved)
	if !ringWrapped(c2) {
		t.Fatal("the holder says its ring has not wrapped after 9 MB")
	}
	waitFor(t, tm2, 60*time.Second, "the replay", screenHas(tm2, "DONE"))
	tm2.SendKey(uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift})
	waitFor(t, tm2, busy, "Shift+Enter as CSI u after reattaching", screenHas(tm2, "^[[13;2u"))
	if !tm2.WantsMouse() {
		t.Fatal("WantsMouse() = false after reattaching")
	}
	tm2.Mouse(protocol.MouseEvent{X: 2, Y: 1, Button: int(uv.MouseLeft), Kind: protocol.MousePress})
	waitFor(t, tm2, busy, "a press after reattaching", screenHas(tm2, "^[[<0;3;2M"))
}

// With the whole output still in the ring, the replay sets the kitty flags
// itself, so the saved ones must not be pushed again on top.
func TestModesNotDoubledWhenRingHasNotWrapped(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[>1u'; read x; printf '\033[<u'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "the pushed flags", func() bool { return len(tm.Modes().Kitty) == 1 })
	saved := tm.Modes()
	tm.Detach()

	tm2, c2 := reattach(t, sock, 80, 24, saved)
	if ringWrapped(c2) {
		t.Fatal("the holder says its ring has wrapped after a few bytes")
	}
	waitFor(t, tm2, busy, "the replayed push", func() bool { return len(tm2.Modes().Kitty) > 0 })
	if k := tm2.Modes().Kitty; len(k) != 1 {
		t.Fatalf("kitty stack after reattaching = %v, want one entry", k)
	}
	typeText(tm2, "go")
	tm2.SendKey(uv.Key{Code: uv.KeyEnter})
	waitFor(t, tm2, busy, "the program's single pop to turn the flags off", func() bool {
		return len(tm2.Modes().Kitty) == 0
	})
}

// Once the ring has wrapped the saved flags are restored, but a push that is
// still in the replay must not be stacked on top of them.
func TestModesNotDoubledWhenPushIsInWrappedReplay(t *testing.T) {
	script := wrapRing + `; printf '\033[>1u'; echo; echo DO''NE; read x; printf '\033[<u'; exec cat -v`
	sock := startHolder(t, 80, 24, "sh", "-c", script)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 60*time.Second, "the end of the output", screenHas(tm, "DONE"))
	saved := tm.Modes()
	if len(saved.Kitty) != 1 {
		t.Fatalf("saved kitty stack = %v, want one entry", saved.Kitty)
	}
	tm.Detach()

	tm2, c2 := reattach(t, sock, 80, 24, saved)
	if !ringWrapped(c2) {
		t.Fatal("the holder says its ring has not wrapped after 9 MB")
	}
	waitFor(t, tm2, 60*time.Second, "the replay", screenHas(tm2, "DONE"))
	if k := tm2.Modes().Kitty; len(k) != 1 {
		t.Fatalf("kitty stack after reattaching = %v, want one entry", k)
	}
	typeText(tm2, "go")
	tm2.SendKey(uv.Key{Code: uv.KeyEnter})
	waitFor(t, tm2, busy, "the program's single pop to turn the flags off", func() bool {
		return len(tm2.Modes().Kitty) == 0
	})
}

func TestHistoryFillsOnScroll(t *testing.T) {
	// The program stays running: a holder whose program has exited removes
	// its socket, which a bare seq can do before the test dials it.
	sock := startHolder(t, 40, 10, "sh", "-c", "seq 1 200; exec sleep 60")
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, busy, "200 lines", screenHas(tm, "200"))
	if n := tm.HistoryLen(); n < 180 {
		t.Fatalf("HistoryLen() = %d, want at least 180", n)
	}
	if first := ansi.Strip(tm.History(0, 1)[0]); !strings.Contains(first, "1") {
		t.Fatalf("History(0,1)[0] = %q, want it to contain 1", first)
	}
}

func TestPlainLinesWrapped(t *testing.T) {
	sock := startHolder(t, 40, 10, "sh", "-c", `printf '%090d\n' 0; exec cat`)
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, busy, "the long line", func() bool {
		_, cur, _ := tm.Screen()
		return cur.Y >= 3
	})
	got := tm.PlainLines(tm.HistoryLen(), 3)
	want := []bool{true, true, false}
	for i, w := range want {
		if got[i].Wrapped != w {
			t.Fatalf("row %d Wrapped = %v, want %v (rows %+v)", i, got[i].Wrapped, w, got)
		}
	}
	if got[2].Text != strings.Repeat("0", 10) {
		t.Fatalf("row 2 = %q, want ten zeros", got[2].Text)
	}
}

func TestWideCharacterWrapsWhole(t *testing.T) {
	sock := startHolder(t, 40, 10, "sh", "-c", `printf '%039d\360\237\230\200z\n' 0; exec cat`)
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, busy, "the emoji", screenHas(tm, "z"))
	rows := tm.PlainLines(tm.HistoryLen(), 2)
	if rows[0].Text != strings.Repeat("0", 39) {
		t.Fatalf("row 0 = %q, want 39 zeros", rows[0].Text)
	}
	if rows[1].Text != "😀z" {
		t.Fatalf("row 1 = %q, want the emoji whole at its start", rows[1].Text)
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if c := tm.emu.CellAt(0, 1); c == nil || c.Content != "😀" || c.Width != 2 {
		t.Fatalf("cell (0,1) = %+v, want the emoji two cells wide", c)
	}
	if c := tm.emu.CellAt(2, 1); c == nil || c.Content != "z" {
		t.Fatalf("cell (2,1) = %+v, want z straight after the emoji", c)
	}
}

func TestWheelAltScreenSendsArrows(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[?1049h'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "the alternate screen", tm.WantsWheel)
	if !tm.Modes().AltScreen {
		t.Fatal("Modes().AltScreen = false on the alternate screen")
	}
	tm.Wheel(true, 1, 1, 0, 3)
	waitFor(t, tm, busy, "three Up arrows", screenHas(tm, "^[[A^[[A^[[A"))
}

func TestWheelMouseTrackingSendsWheel(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[?1000h\033[?1006h'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "mouse tracking", tm.WantsWheel)
	if m := tm.Modes().Mouse; len(m) != 2 || m[0] != 1000 || m[1] != 1006 {
		t.Fatalf("Modes().Mouse = %v, want [1000 1006]", m)
	}
	tm.Wheel(false, 4, 2, 0, 3)
	waitFor(t, tm, busy, "an SGR wheel-down report", screenHas(tm, "^[[<65;5;3M"))
}

func TestWheelMainScreenNotWanted(t *testing.T) {
	sock := startHolder(t, 80, 24, "/bin/sh")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "the prompt", screenHas(tm, "$"))
	if tm.WantsWheel() {
		t.Fatal("WantsWheel() = true for a plain shell")
	}
}

func TestExitCode(t *testing.T) {
	// The program exits only once the test has attached: a holder whose
	// program has exited removes its socket.
	sock := startHolder(t, 80, 24, "sh", "-c", "while [ ! -e go ]; do sleep 0.02; done; exit 3")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	if err := os.WriteFile(filepath.Join(filepath.Dir(sock), "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-tm.Exited():
		if code != 3 {
			t.Fatalf("exit code = %d, want 3", code)
		}
	case <-tm.Detached():
		t.Fatal("Detached before Exit")
	case <-time.After(5 * time.Second):
		t.Fatal("no Exit")
	}
}

func TestInfo(t *testing.T) {
	sock := startHolder(t, 80, 24, "/bin/sh")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "the prompt", screenHas(tm, "$"))
	// A busy machine can still make the first answer miss the 1 s wait; it
	// is kept when it comes, so ask again.
	var pid int
	var name, cwd string
	for deadline := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(deadline); {
		pid, name, cwd = tm.Info()
	}
	if pid <= 0 || name != "sh" || cwd == "" {
		t.Fatalf("Info() = %d, %q, %q; want the shell's pid, sh and its folder", pid, name, cwd)
	}
}

// slowHolder listens on a short temp socket as a holder whose Info answers
// take delay. It returns the socket path.
func slowHolder(t *testing.T, delay time.Duration) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		var wmu sync.Mutex
		send := func(typ byte, p []byte) {
			wmu.Lock()
			defer wmu.Unlock()
			holder.WriteFrame(nc, typ, p)
		}
		send(holder.Hello, []byte(`{"version":1,"pid":41,"started":"2026-12-03T10:00:00Z","wrapped":false}`))
		send(holder.Output, nil)
		for {
			typ, _, err := holder.ReadFrame(nc)
			if err != nil {
				return
			}
			if typ == holder.InfoRequest {
				go func() {
					time.Sleep(delay)
					send(holder.Info, []byte(`{"pid":42,"name":"sleep","cwd":"/tmp"}`))
				}()
			}
		}
	}()
	return sock
}

// An answer that comes after Info stopped waiting is still kept, so a holder
// slower than the timeout is never stuck reporting nothing.
func TestInfoKeepsAnAnswerThatCameLate(t *testing.T) {
	sock := slowHolder(t, infoTimeout+500*time.Millisecond)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	if pid, _, _ := tm.Info(); pid != 0 {
		t.Fatalf("Info() pid %d before any answer came, want 0", pid)
	}
	time.Sleep(time.Second)
	if pid, name, cwd := tm.Info(); pid != 42 || name != "sleep" || cwd != "/tmp" {
		t.Fatalf("Info() = %d, %q, %q after the late answer came; want 42, sleep, /tmp", pid, name, cwd)
	}
}

func ringWrapped(c *holder.Conn) bool {
	w := c.Hello().Wrapped
	return w == nil || *w
}

// Wide and combined characters near the last column keep every later cell
// where it belongs, on screen and once scrolled into history.
func TestWideAndCombiningCharactersStayAligned(t *testing.T) {
	// Row A: 39 zeros then 中, which doesn't fit and wraps whole.
	// Row B: 38 zeros then e + U+0301 (one cell) then z in the last column.
	script := `printf '%039d\344\270\255a\n' 0; printf '%038de\314\201z\n' 0; seq 1 20; exec cat`
	sock := startHolder(t, 40, 10, "sh", "-c", script)
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, busy, "the numbers", screenHas(tm, "20"))
	if tm.HistoryLen() < 4 {
		t.Fatalf("HistoryLen() = %d, want the test rows scrolled into history", tm.HistoryLen())
	}
	rows := tm.PlainLines(0, 3)
	want := []Plain{
		{Text: strings.Repeat("0", 39), Wrapped: false}, // the last column is left blank
		{Text: "中a"},
		{Text: strings.Repeat("0", 38) + "e\u0301z", Wrapped: true},
	}
	for i, w := range want {
		if rows[i].Text != w.Text || rows[i].Wrapped != w.Wrapped {
			t.Fatalf("history row %d = %+v, want %+v", i, rows[i], w)
		}
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	sb := tm.emu.Scrollback()
	if c := sb.CellAt(0, 1); c == nil || c.Content != "中" || c.Width != 2 {
		t.Fatalf("history cell (0,1) = %+v, want 中 two cells wide", c)
	}
	if c := sb.CellAt(2, 1); c == nil || c.Content != "a" {
		t.Fatalf("history cell (2,1) = %+v, want a straight after 中", c)
	}
	if c := sb.CellAt(38, 2); c == nil || c.Content != "e\u0301" || c.Width != 1 {
		t.Fatalf("history cell (38,2) = %+v, want e with its accent in one cell", c)
	}
	if c := sb.CellAt(39, 2); c == nil || c.Content != "z" {
		t.Fatalf("history cell (39,2) = %+v, want z in the last column", c)
	}
}

// Line numbers stay put once the history is full: 1500 lines through a
// 1000-line history drop the oldest, and View and HistoryPage say so.
func TestHistoryPageByLineNumber(t *testing.T) {
	sock := startHolder(t, 40, 10, "sh", "-c", "seq 1 1500; exec sleep 60") // stays running, as above
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, 5*time.Second, "1500 lines", screenHas(tm, "1500"))
	v := tm.View()
	if v.History != 1000 || v.Dropped < 400 {
		t.Fatalf("View: history %d, dropped %d", v.History, v.Dropped)
	}
	// seq prints line n on line number n-1.
	p := tm.HistoryPage(1199, 2, false)
	if p.From != 1199 || len(p.Styled) != 2 || ansi.Strip(p.Styled[0]) != "1200" {
		t.Fatalf("styled page from %d: %q", p.From, p.Styled)
	}
	p = tm.HistoryPage(1199, 1, true)
	if p.Plain[0].Text != "1200" || p.Held != 1010 {
		t.Fatalf("plain page: %+v", p)
	}
	// Lines that have dropped off aren't there: a page that starts among
	// them gives only the rows from the oldest one held.
	if p := tm.HistoryPage(0, 1, true); p.From != v.Dropped || len(p.Plain) != 0 {
		t.Fatalf("a dropped line: %+v", p)
	}
	if p := tm.HistoryPage(v.Dropped-1, 2, true); p.From != v.Dropped || len(p.Plain) != 1 || p.Plain[0].Text != strconv.Itoa(v.Dropped+1) {
		t.Fatalf("a page across the oldest line: %+v", p)
	}
	if first := strings.TrimSpace(ansi.Strip(v.Lines[0])); first != strconv.Itoa(v.Dropped+v.History+1) {
		t.Fatalf("screen row 0 %q is not line %d", first, v.Dropped+v.History)
	}
	// The cursor is on the row after 1500, numbered as HistoryPage numbers it.
	if got := tm.CursorLine(); got != 1500 {
		t.Fatalf("cursor line %d, want 1500", got)
	}
	if p := tm.HistoryPage(1499, 1, true); p.Plain[0].Text != "1500" {
		t.Fatalf("the line before the cursor: %+v", p)
	}
}

// A request that could not be sent is not an unanswered one: the next Info
// must not sit out the timeout waiting for it.
func TestInfoAfterFailedSend(t *testing.T) {
	sock := slowHolder(t, time.Second)
	tm, c := attach(t, sock, 80, 24, store.Modes{})
	c.Close()
	start := time.Now()
	for i := 0; i < 5; i++ {
		if pid, _, _ := tm.Info(); pid != 0 {
			t.Fatalf("Info() pid %d with no answer ever held, want 0", pid)
		}
	}
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Fatalf("five Info() calls on a closed connection took %v, want under 100ms", took)
	}
}

// Kitty terminals add caps lock and num lock to the modifiers of keys they
// send as escape codes (ctrl+c under the disambiguate flag the window always
// asks for). They must not stop the key reaching the program: ctrl+c, enter
// and backspace still arrive as themselves.
func TestLockModifiersDoNotLoseKeys(t *testing.T) {
	for _, lock := range []struct {
		name string
		mod  uv.KeyMod
	}{{"caps lock", uv.ModCapsLock}, {"num lock", uv.ModNumLock}} {
		for _, c := range []struct {
			name string
			key  uv.Key
			want string
		}{
			{"ctrl+c", uv.Key{Code: 'c', Mod: uv.ModCtrl}, "^C"},
			{"enter", uv.Key{Code: uv.KeyEnter}, "^M"},
			{"backspace", uv.Key{Code: uv.KeyBackspace}, "^?"},
			{"upper-case letter", uv.Key{Code: 'a', ShiftedCode: 'A', Text: "A"}, "A"},
		} {
			t.Run(lock.name+" "+c.name, func(t *testing.T) {
				sock := startHolder(t, 80, 24, "sh", "-c", `stty raw -echo; printf 'ready\n'; exec cat -v`)
				tm, _ := attach(t, sock, 80, 24, store.Modes{})
				waitFor(t, tm, busy, "the shell to be ready", screenHas(tm, "ready"))
				k := c.key
				k.Mod |= lock.mod
				tm.SendKey(k)
				waitFor(t, tm, busy, c.name+" as "+c.want, screenHas(tm, c.want))
			})
		}
	}
}

// A kitty-mode tab gets the key without the lock bits, so ctrl+c is not
// reported as ctrl+caps_lock+c.
func TestLockModifiersDroppedForKittyTabs(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `stty raw -echo; printf '\033[>1u'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, busy, "the pushed flags", func() bool { return len(tm.Modes().Kitty) == 1 })
	tm.SendKey(uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift | uv.ModCapsLock | uv.ModNumLock})
	waitFor(t, tm, busy, "Shift+Enter as CSI u without lock bits", screenHas(tm, "^[[13;2u"))
}

func TestLinkTargets(t *testing.T) {
	sock := startHolder(t, 40, 10, "sh", "-c",
		`printf '\033]8;;https://a.b/c\033\\label\033]8;;\033\\\n\033]8;;https://d.e/f\033\\two\033]8;;\033\\ \033]8;;https://a.b/c\033\\again\033]8;;\033\\\n'; seq 1 30; exec sleep 60`)
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, busy, "the output", screenHas(tm, "30"))
	if tm.HistoryLen() == 0 {
		t.Fatal("the links should have scrolled into history")
	}
	got := tm.LinkTargets()
	want := []LinkTarget{{"https://d.e/f", 1}, {"https://a.b/c", 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("LinkTargets() = %+v, want %+v (each once, at its last appearance)", got, want)
	}
}

// Rows that scrolled away in a narrow pane are copied as the lines they were:
// a long one isn't joined to the next, and a wrapped one still is.
func TestHistoryRowsOfANarrowedPaneAreTheirOwnLines(t *testing.T) {
	tm := newTerm(20, 3, 100, store.Modes{}, func([]byte) {})
	defer tm.emu.Close()
	tm.emu.WriteString("ab        long tail\r\n" + strings.Repeat("w", 25))
	tm.emu.Resize(6, 3)
	tm.emu.WriteString("\r\n\r\n\r\n\r\n")
	want := []Plain{{Text: "ab        long tail"}, {Text: strings.Repeat("w", 20), Wrapped: true}, {Text: "wwwww"}}
	for i, got := range tm.PlainLines(0, 3) {
		if got != want[i] {
			t.Errorf("row %d: %+v, want %+v", i, got, want[i])
		}
	}
}
