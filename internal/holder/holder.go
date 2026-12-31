package holder

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/AaronMachin/inout/internal/claudeplugin"
	"github.com/AaronMachin/inout/internal/draftedit"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/version"
)

// ringSize is how much recent output a holder keeps for replay.
const ringSize = 8 << 20

// sendTimeout is how long one write to a server may take before the holder
// drops that server. What it missed is in the ring for the next replay.
var sendTimeout = 10 * time.Second

// Options says what a holder runs and where it listens.
type Options struct {
	ID   string
	Argv []string
	Cwd  string
	// RealCwd has the program started only when Cwd is still a folder with no
	// link in its path (see enterReal).
	RealCwd bool
	// SizeAgain has the program told its size once more, a moment after it's
	// changed. Many a program reads its size as it starts and only listens for
	// changes a little later, so it misses one made in between.
	SizeAgain    bool
	Env          []string // base environment; programEnv's rules are applied on top
	Cols, Rows   int
	Socket       string // where this holder listens
	ServerSocket string // the server's socket, given to the program as INOUT_SOCKET
	ExitFile     string
	// Carried is the state file a holder that swapped itself for a newer
	// build left (see reexec.go): when set, the holder carries on with
	// that holder's program, pty and socket instead of starting anything.
	Carried string
	// Inout is the inout this holder swaps itself for on a reload, and that
	// the program's editor script runs: not this program, for a small holder.
	Inout string
}

// sizeAgainAfter is how long after the last change that is. Swapped by tests.
var sizeAgainAfter = 500 * time.Millisecond

// RealCwdEnv, when set, is Options.RealCwd, and SizeAgainEnv Options.SizeAgain.
const (
	RealCwdEnv   = "INOUT_HOLDER_REAL_CWD"
	SizeAgainEnv = "INOUT_HOLDER_SIZE_AGAIN"
)

// enterReal makes dir this process's folder, and fails unless it's then in the
// folder that path names with no link followed: another can have been put
// there since the user agreed to a program running in it. What this process
// starts is in the folder looked at, whatever the path becomes.
func enterReal(dir string) error {
	if err := os.Chdir(dir); err != nil {
		return err
	}
	if in, err := RealPath("."); err != nil || in != dir {
		return fmt.Errorf("%s isn't the folder it was", dir)
	}
	return nil
}

type holder struct {
	ptmx  *os.File
	pid   int
	inout string    // see Options.Inout
	hello HelloInfo // sent on attach, with Wrapped filled in then
	ln    *net.UnixListener
	input *inputQueue // what waits to be written to the pty

	// readMu is held while the pump reads the pty and stores what it read,
	// so a swap to a newer build (which holds it) never loses output read
	// but not yet in the ring.
	readMu sync.Mutex

	mu      sync.Mutex
	ring    *Ring
	widths  []Width // At counts every byte ever written to the ring
	client  *client
	exited  bool
	closing bool   // a hangup was sent: the program is on its way out
	newest  uint64 // seq of the newest connection that has attached

	// first is closed once a server has connected to a holder that was just
	// started; nil for one carried over from an older build.
	first     chan struct{}
	firstOnce sync.Once

	done     chan struct{} // closed once the program has exited and been reaped
	killOnce sync.Once     // one SIGKILL timer, however many Close frames arrive

	sizeAgain *time.Timer // tells the program its size again; nil when it isn't to be. Under mu.

	cwds cwdCache
}

type client struct {
	conn net.Conn
	wmu  sync.Mutex // keeps the replay ahead of live output
	// saying is an InputLost about to be sent, which covers all lost so far.
	saying atomic.Bool
}

// send writes one frame, giving up after sendTimeout.
func (c *client) send(t byte, p []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.write(t, p)
}

// write is send without the lock, for callers that already hold wmu.
func (c *client) write(t byte, p []byte) error {
	c.conn.SetWriteDeadline(time.Now().Add(sendTimeout))
	return WriteFrame(c.conn, t, p)
}

// programEnv drops what the program must not inherit, then sets the terminal
// type and which tab and server the program belongs to.
func programEnv(base []string, id, serverSocket string) []string {
	out := make([]string, 0, len(base)+5)
	pluginDirs := claudeplugin.Dir()
	for _, kv := range base {
		switch k, v, _ := strings.Cut(kv, "="); k {
		case "CLAUDE_CODE_PLUGIN_DIRS":
			// Kept, with InOut's mod added once at the end, in place of any
			// other build's: a Claude with two would be given everything twice.
			dirs := slices.DeleteFunc(filepath.SplitList(v), claudeplugin.Ours)
			pluginDirs = strings.Join(append(dirs, pluginDirs), string(os.PathListSeparator))
			continue
		case "TERM", "COLORTERM", "FLOATTERM_TAB_ID", "NVIM", "INOUT_TAB_ID", "INOUT_SOCKET":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "TERM=xterm-256color", "COLORTERM=truecolor",
		"INOUT_TAB_ID="+id, "INOUT_SOCKET="+serverSocket,
		"CLAUDE_CODE_PLUGIN_DIRS="+pluginDirs)
}

// Run starts the program in a pty, serves it on o.Socket and returns once the
// program has exited and its exit code is in o.ExitFile.
func Run(o Options) error {
	if o.Carried != "" {
		return resume(o)
	}
	if len(o.Argv) == 0 {
		return errors.New("no program to run")
	}
	if o.Cols <= 0 || o.Rows <= 0 {
		o.Cols, o.Rows = 80, 24
	}
	// A socket that answers belongs to a live holder; replacing it would orphan that tab.
	if nc, err := net.DialTimeout("unix", o.Socket, time.Second); err == nil {
		nc.Close()
		return fmt.Errorf("a holder is already serving %s", o.Socket)
	}
	os.Remove(o.Socket)
	ln, err := net.Listen("unix", o.Socket)
	if err != nil {
		return err
	}
	defer os.Remove(o.Socket)
	defer ln.Close()

	// The server has put it there, unless that's another build with another mod.
	if err := claudeplugin.Install(claudeplugin.Dir()); err != nil {
		fmt.Fprintf(os.Stderr, "inout hold: couldn't write InOut's Claude mod to %s: %v\n", claudeplugin.Dir(), err)
	}
	cmd := exec.Command(o.Argv[0], o.Argv[1:]...)
	cmd.Dir = o.Cwd
	env, drafts := draftedit.Env(programEnv(o.Env, o.ID, o.ServerSocket), o.Argv, o.Inout)
	cmd.Env = env
	if o.RealCwd {
		if err := enterReal(o.Cwd); err != nil {
			writeExitFile(o.ExitFile, []byte(`{"code":126}`))
			return err
		}
		cmd.Dir, cmd.Env = "", append(env, "PWD="+o.Cwd) // the holder's own folder now
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(o.Cols), Rows: uint16(o.Rows)})
	if err != nil {
		writeExitFile(o.ExitFile, []byte(`{"code":127}`)) // as a shell reports a program it can't run
		return err
	}
	defer ptmx.Close()
	h := &holder{ptmx: ptmx, pid: cmd.Process.Pid, ring: NewRing(ringSize), done: make(chan struct{}),
		ln: ln.(*net.UnixListener), input: newInputQueue(), inout: o.Inout, first: make(chan struct{})}
	if o.SizeAgain {
		h.sizeAgain = time.AfterFunc(sizeAgainAfter, h.tellSize)
		h.sizeAgain.Stop() // there's been no change yet
	}
	h.noteWidth(o.Cols)
	h.hello = HelloInfo{Version: WireVersion, PID: h.pid, Started: time.Now().Truncate(time.Second), Build: version.Version, Drafts: drafts, StartedBy: version.Version}
	return h.run(o, func() int {
		cmd.Wait()
		return exitCode(cmd.ProcessState)
	})
}

// firstWait is how long a holder whose program ended before any server had
// connected waits for the one that started it, which looks every 20 ms or, on a
// busy Mac, a good deal later. Swapped by tests.
var firstWait = 2 * time.Second

// run serves the program until wait (which reaps it) returns, then writes
// the exit file and tells the connected server. The caller closes the pty
// and the listener and removes the socket once it returns.
func (h *holder) run(o Options, wait func() int) error {
	drained := make(chan struct{})
	go h.pump(drained)
	go h.writeInput()
	defer h.input.close()
	go h.accept(h.ln)

	code := wait()
	close(h.done) // the program is reaped and its pid free for reuse: no SIGKILL from here
	// Let the last output reach the ring, unless something else still holds the pty open.
	select {
	case <-drained:
	case <-time.After(2 * time.Second):
	}
	result, _ := json.Marshal(struct {
		Code int `json:"code"`
		PID  int `json:"pid"` // for what it left running, when the server never had it from the hello
	}{code, h.pid})
	// The exit file comes first, so a server that gets Exit can clean it up.
	werr := writeExitFile(o.ExitFile, result)
	if h.first != nil {
		// A program that ends at once is over before the server that started
		// it connects, which then has what it printed and how it ended.
		select {
		case <-h.first:
		case <-time.After(firstWait):
		}
	}

	h.mu.Lock()
	h.exited = true
	c := h.client
	h.client = nil
	h.mu.Unlock()
	if c != nil {
		c.send(Exit, result)
		c.conn.Close()
	}
	return werr
}

// exitCode is the program's exit status, or 128+signal if a signal ended it.
func exitCode(ps *os.ProcessState) int {
	if ps == nil {
		return -1
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}

func writeExitFile(path string, data []byte) error {
	if path == "" {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// pump drains the pty whether or not a server is connected, so the program
// never blocks on a full pty. A server that reads slowly slows the program,
// and one that stops reading for sendTimeout is dropped. It waits for the
// pty to have something before taking readMu, so a swap is never held up by
// a quiet program, and what it reads is in the ring before readMu goes.
func (h *holder) pump(done chan<- struct{}) {
	defer close(done)
	fd := int(h.ptmx.Fd())
	buf := make([]byte, 32<<10)
	for {
		waitReadable(fd)
		h.readMu.Lock()
		n, err := h.ptmx.Read(buf)
		var c *client
		if n > 0 {
			h.mu.Lock()
			h.ring.Write(buf[:n])
			c = h.client
			h.mu.Unlock()
		}
		h.readMu.Unlock()
		if c != nil && c.send(Output, buf[:n]) != nil {
			h.drop(c)
		}
		if err != nil {
			return
		}
	}
}

// waitReadable blocks until fd has something to read (or has hung up).
// Should select fail it returns at once, and the read that follows blocks
// as it always did.
func waitReadable(fd int) {
	if fd < 0 || fd >= 1024 {
		// Past what select's set holds. Not reachable in a holder, whose
		// fds are single digits; if it were, the pump would hold readMu
		// across a blocking read and a swap would wait for output.
		return
	}
	var set unix.FdSet
	for {
		set.Zero()
		set.Set(fd)
		if _, err := unix.Select(fd+1, &set, nil, nil, nil); err != unix.EINTR {
			return
		}
	}
}

// beforeAttach lets tests delay one connection's attach. Nil outside tests.
var beforeAttach func(seq uint64)

func (h *holder) accept(ln net.Listener) {
	var seq uint64
	for {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		seq++
		go h.attach(nc, seq)
	}
}

// attach makes nc the one connected server, replacing any other, unless a
// connection accepted after it has already attached: then nc is closed.
func (h *holder) attach(nc net.Conn, seq uint64) {
	if beforeAttach != nil {
		beforeAttach(seq)
	}
	c := &client{conn: nc}
	h.mu.Lock()
	if h.exited || seq < h.newest {
		h.mu.Unlock()
		nc.Close()
		return
	}
	h.newest = seq
	old := h.client
	h.client = c
	if h.first != nil {
		h.firstOnce.Do(func() { close(h.first) })
	}
	replay := h.ring.Bytes()
	hello := h.hello
	wrapped := h.ring.Wrapped()
	hello.Wrapped = &wrapped
	hello.Widths = h.replayWidths()
	if sz, err := pty.GetsizeFull(h.ptmx); err == nil {
		hello.Cols, hello.Rows = int(sz.Cols), int(sz.Rows)
		if n := len(hello.Widths); n > 0 {
			hello.Widths[n-1].Cols = hello.Cols // the program can have changed it, as stty does
		}
	}
	c.wmu.Lock()
	h.mu.Unlock()
	if old != nil {
		old.conn.Close()
	}
	helloJSON, _ := json.Marshal(hello)
	err := c.write(Hello, helloJSON)
	if err == nil {
		err = c.write(Output, replay)
	}
	c.wmu.Unlock()
	handBack(len(replay))
	if err != nil {
		h.drop(c)
		return
	}
	go h.serve(c)
}

// handBackFrom is how much a copy of the output has to be for its memory to be
// given back at once: Go would otherwise keep it for as long as the tab runs,
// and each server that connects has a copy made.
const handBackFrom = 256 << 10

// freeMemory is debug.FreeOSMemory, counted by tests.
var freeMemory = debug.FreeOSMemory

// handBack gives macOS back what a copy of n bytes of output took, once it's
// finished with.
func handBack(n int) {
	if n >= handBackFrom {
		go freeMemory()
	}
}

func (h *holder) drop(c *client) {
	h.mu.Lock()
	if h.client == c {
		h.client = nil
	}
	h.mu.Unlock()
	c.conn.Close()
}

// writeInput gives the program what's sent to it.
func (h *holder) writeInput() {
	for p := h.input.next(); p != nil; p = h.input.next() {
		h.ptmx.Write(p)
		h.input.done(p)
	}
}

// serve handles what one server sends; unknown frame types are ignored.
// Input goes through a queue so a program that stops reading can't hold up
// Close, Resize or InfoRequest.
func (h *holder) serve(c *client) {
	defer h.drop(c)
	for {
		t, p, err := ReadFrame(c.conn)
		if err != nil {
			return
		}
		switch t {
		case Input:
			if len(p) > 0 && h.input.add(p) && c.saying.CompareAndSwap(false, true) {
				go func() {
					c.saying.Store(false) // one lost from here on is said again
					if c.send(InputLost, nil) != nil {
						h.drop(c)
					}
				}()
			}
		case Resize:
			var sz struct {
				Cols int `json:"cols"`
				Rows int `json:"rows"`
			}
			if json.Unmarshal(p, &sz) == nil && sz.Cols > 0 && sz.Rows > 0 {
				h.resize(sz.Cols, sz.Rows)
			}
		case InfoRequest:
			go func() {
				if c.send(Info, h.info()) != nil {
					h.drop(c)
				}
			}()
		case Close:
			h.hangup()
		case Reexec:
			// Only returns if the swap didn't happen: then this holder
			// carries on and says why.
			err := h.reexec(c)
			log.Printf("holder: not swapped for the installed build: %v", err)
			b, _ := json.Marshal(struct {
				Error string `json:"error"`
			}{err.Error()})
			if c.send(ReexecFailed, b) != nil {
				return
			}
		}
	}
}

// killAfter is how long a program has to exit after a hangup before the
// holder kills it.
const killAfter = 3 * time.Second

// hangup sends SIGHUP as a terminal hangup would: to the program's group, the
// program itself and the foreground process group. A program still running
// killAfter later gets SIGKILL, to its group and itself: it ignores SIGHUP,
// or (as bash 3.2 does when the hangup lands while it is still starting up)
// noted the signal and went back to waiting for input without acting on it.
// Once the program has exited the pty has no foreground group and the kernel
// says 0, which kill would take as the holder's own group: that is skipped.
// Once the program has been reaped (the holder is still draining its output)
// nothing is sent: its pid and group may belong to another process by then.
func (h *holder) hangup() {
	select {
	case <-h.done:
		return
	default:
	}
	h.mu.Lock()
	h.closing = true
	h.mu.Unlock()
	syscall.Kill(-h.pid, syscall.SIGHUP)
	syscall.Kill(h.pid, syscall.SIGHUP)
	if fg := h.foreground(); fg > 0 && fg != h.pid {
		syscall.Kill(-fg, syscall.SIGHUP)
	}
	h.killOnce.Do(func() {
		go func() {
			select {
			case <-h.done:
			case <-time.After(killAfter):
				syscall.Kill(-h.pid, syscall.SIGKILL)
				syscall.Kill(h.pid, syscall.SIGKILL)
			}
		}()
	})
}

// foreground is the pty's foreground process group, or 0 when there is none
// or the holder has exited.
//
// Run closes the pty once run has returned, and run marks the holder exited
// (under h.mu) before it returns. A Close, InfoRequest or Resize can still be
// being handled as the program exits, so anything that takes the pty's Fd()
// for an ioctl (here and in resize) does so only under h.mu and only while
// the holder hasn't exited: otherwise it could ask a closed, or reused, file
// descriptor. Read and Write on the pty need none of this: after a close
// os.File returns ErrClosed.
func (h *holder) foreground() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.exited {
		return 0
	}
	fg, err := unix.IoctlGetInt(int(h.ptmx.Fd()), unix.TIOCGPGRP)
	if err != nil {
		return 0
	}
	return fg
}

// resize sets the pty's size, unless the holder has exited.
func (h *holder) resize(cols, rows int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.exited && pty.Setsize(h.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}) == nil {
		h.noteWidth(cols)
		if h.sizeAgain != nil {
			h.sizeAgain.Reset(sizeAgainAfter)
		}
	}
}

// tellSize signals a change of size to what the pty shows, as setting the size
// it has already would not.
func (h *holder) tellSize() {
	if fg := h.foreground(); fg > 0 {
		syscall.Kill(-fg, syscall.SIGWINCH)
	}
}

// noteWidth notes that output from here on is for a pty cols wide, and forgets
// the widths of output the ring no longer has. Called with mu held, or before
// anything else has the holder.
func (h *holder) noteWidth(cols int) {
	if n := len(h.widths); n > 0 && h.widths[n-1].At == h.ring.written {
		h.widths = h.widths[:n-1] // nothing came out at that one
	}
	if n := len(h.widths); n > 0 && h.widths[n-1].Cols == cols {
		return
	}
	h.widths = append(h.widths, Width{h.ring.written, cols})
	start := h.ring.Start()
	for len(h.widths) > 1 && h.widths[1].At <= start {
		h.widths = h.widths[1:]
	}
}

// replayWidths is widths with At counted from the start of what the ring
// holds. Called with mu held.
func (h *holder) replayWidths() []Width {
	start := h.ring.Start()
	var out []Width
	for _, w := range h.widths {
		w.At = max(w.At-start, 0)
		if n := len(out); n > 0 && out[n-1].At == w.At {
			out = out[:n-1]
		}
		out = append(out, w)
	}
	return out
}

// info describes the pty's foreground process: its pid, command name and
// folder. The pid comes from the pty and the name and folder from the
// kernel, so it answers at once; see procinfo_darwin.go.
func (h *holder) info() []byte {
	pid := h.foreground()
	if pid <= 0 {
		pid = h.pid
	}
	var info struct {
		PID  int    `json:"pid"`
		Name string `json:"name"`
		Cwd  string `json:"cwd"`
	}
	info.PID = pid
	info.Name = strings.TrimPrefix(proc.Name(pid), "-")
	info.Cwd = h.cwds.of(pid)
	b, _ := json.Marshal(info)
	return b
}

// lsofEvery is how long a folder found by lsof is reused for the same pid.
const lsofEvery = 10 * time.Second

// cwdCache finds a process's folder. It asks the kernel, and only when that
// fails runs lsof, which takes about half a second and slows every other
// lsof running at the time: one at a time per holder, reused for lsofEvery.
type cwdCache struct {
	mu      sync.Mutex
	pid     int
	cwd     string
	at      time.Time
	running bool
}

// procCwd and lsofCwd are variables so tests can stand in for them.
var (
	procCwd = processCwd
	lsofCwd = lsofProcessCwd
)

// of is pid's folder, or "" when it isn't known yet. While lsof runs for
// another request, it answers with what it last found for pid.
func (cc *cwdCache) of(pid int) string {
	if cwd, err := procCwd(pid); err == nil {
		return cwd
	}
	cc.mu.Lock()
	known := ""
	if cc.pid == pid {
		known = cc.cwd
	}
	if cc.running || (cc.pid == pid && time.Since(cc.at) < lsofEvery) {
		cc.mu.Unlock()
		return known
	}
	cc.running = true
	cc.mu.Unlock()
	cwd := lsofCwd(pid)
	cc.mu.Lock()
	cc.pid, cc.cwd, cc.at, cc.running = pid, cwd, time.Now(), false
	cc.mu.Unlock()
	return cwd
}

func lsofProcessCwd(pid int) string {
	out, err := exec.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return ""
	}
	cwd := ""
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n") {
			cwd = line[1:]
		}
	}
	return cwd
}
