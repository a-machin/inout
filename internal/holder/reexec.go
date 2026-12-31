package holder

// This file swaps a running holder for the inout binary now installed,
// keeping the tab's program running: the holder keeps its pty and socket
// open across an exec of the new binary, which picks them up from a state
// file and carries on. The program is never signalled.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/AaronMachin/inout/internal/version"
)

// CarryEnv names the state file a swapping holder leaves for the build
// that takes over. `inout hold` reads it, and removes it from its
// environment.
const CarryEnv = "INOUT_HOLDER_CARRIED"

// carried is what a holder hands to the build that replaces it.
type carried struct {
	PTY       int       `json:"pty"`      // the pty master's fd
	Listener  int       `json:"listener"` // the socket's listening fd
	PID       int       `json:"pid"`      // the program, still this process's child
	Started   time.Time `json:"started"`
	Written   int64     `json:"written"` // bytes the ring has ever taken, for Wrapped
	Ring      []byte    `json:"ring"`
	Drafts    bool      `json:"drafts,omitempty"`
	StartedBy string    `json:"startedBy,omitempty"`
	Widths    []Width   `json:"widths,omitempty"` // At as in the holder's
	SizeAgain bool      `json:"sizeAgain,omitempty"`
}

// canResume checks that the binary at path can take over a running holder,
// and execImage replaces this process with it. Variables so tests can stand
// in for them.
var (
	canResume = probeResume
	execImage = syscall.Exec
)

// probeResume asks the binary whether it knows how to carry on a holder.
// An older inout doesn't know the flag and exits with an error, and
// exec'ing it would end the tab's program, so it is never exec'd. macOS can hold
// a newly installed one for seconds before it runs. The server waits 15 s for
// the whole swap (reexecWait).
func probeResume(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "hold", "--can-resume").CombinedOutput()
	if err != nil {
		return fmt.Errorf("the installed inout (%s) can't take over a running tab: %v %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// reexec swaps this holder for the inout binary installed now, as c asks. What
// c sends meanwhile is lost, so a server holds the tab's input. It only
// returns when the swap didn't happen, with why; the holder then carries on
// exactly as before. Output reads stop while it runs (readMu), so nothing
// read from the pty is lost, and no new connection attaches (mu).
func (h *holder) reexec(c *client) error {
	bin := h.inout
	if bin == "" {
		return errors.New("it wasn't told which inout started it")
	}
	if err := canResume(bin); err != nil {
		return err
	}
	if !h.input.pause(time.Second) {
		return errors.New("its program hasn't read what was typed yet, and that would be lost")
	}
	defer h.input.resume()
	h.readMu.Lock()
	defer h.readMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.done:
		return errors.New("the program has exited")
	default:
	}
	if h.client != c {
		return errors.New("another server has connected, which may have sent it something since")
	}
	if h.exited || h.closing {
		return errors.New("the program is being closed")
	}
	lnFD, err := rawFD(h.ln)
	if err != nil {
		return err
	}
	ptyFD := int(h.ptmx.Fd())
	st := carried{PTY: ptyFD, Listener: lnFD, PID: h.pid, Started: h.hello.Started,
		Written: h.ring.written, Ring: h.ring.Bytes(), Drafts: h.hello.Drafts, StartedBy: h.hello.StartedBy, Widths: h.widths, SizeAgain: h.sizeAgain != nil}
	path, err := writeCarried(filepath.Dir(h.socketPath()), st)
	if err != nil {
		return err
	}
	defer os.Remove(path) // still here only if the exec failed
	for _, fd := range []int{ptyFD, lnFD} {
		if _, err := unix.FcntlInt(uintptr(fd), unix.F_SETFD, 0); err != nil {
			unix.CloseOnExec(ptyFD)
			unix.CloseOnExec(lnFD)
			return fmt.Errorf("keeping fd %d open across the swap: %w", fd, err)
		}
	}
	defer unix.CloseOnExec(ptyFD)
	defer unix.CloseOnExec(lnFD)
	env := []string{CarryEnv + "=" + path}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, CarryEnv+"=") {
			env = append(env, kv)
		}
	}
	log.Printf("holder: swapping for %s", bin)
	err = execImage(bin, append([]string{bin}, os.Args[1:]...), env)
	return fmt.Errorf("couldn't start %s: %w", bin, err)
}

// socketPath is where the holder listens.
func (h *holder) socketPath() string { return h.ln.Addr().String() }

// rawFD is the listener's own fd: the one the new build is handed.
func rawFD(ln *net.UnixListener) (int, error) {
	rc, err := ln.SyscallConn()
	if err != nil {
		return -1, err
	}
	fd := -1
	if err := rc.Control(func(f uintptr) { fd = int(f) }); err != nil {
		return -1, err
	}
	return fd, nil
}

// writeCarried writes st to a new file in dir, readable only by A.
func writeCarried(dir string, st carried) (string, error) {
	b, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "carried-*.json")
	if err != nil {
		return "", err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// readCarried reads the state file and deletes it.
func readCarried(path string) (carried, error) {
	var st carried
	b, err := os.ReadFile(path)
	os.Remove(path)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("the state file %s isn't readable: %w", path, err)
	}
	if st.PTY < 0 || st.Listener < 0 || st.PID <= 0 {
		return st, fmt.Errorf("the state file %s names no program", path)
	}
	return st, nil
}

// resume carries on the holder that swapped itself for this build: same
// program, pty, socket, start time and output.
func resume(o Options) error {
	st, err := readCarried(o.Carried)
	if err != nil {
		return err
	}
	// The fds came through the exec open; nothing this holder starts later
	// may inherit them.
	unix.CloseOnExec(st.PTY)
	unix.CloseOnExec(st.Listener)
	ptmx := os.NewFile(uintptr(st.PTY), "/dev/ptmx")
	defer ptmx.Close()
	lnFile := os.NewFile(uintptr(st.Listener), o.Socket)
	ln, err := net.FileListener(lnFile) // a copy of the fd
	lnFile.Close()
	if err != nil {
		return fmt.Errorf("taking over the socket: %w", err)
	}
	defer os.Remove(o.Socket)
	defer ln.Close()
	ul, ok := ln.(*net.UnixListener)
	if !ok {
		return fmt.Errorf("fd %d isn't a Unix socket", st.Listener)
	}
	h := &holder{ptmx: ptmx, pid: st.PID, ring: NewRing(ringSize), done: make(chan struct{}), ln: ul, input: newInputQueue(), inout: o.Inout}
	h.ring.Write(st.Ring)
	carriedBytes := len(st.Ring)
	st.Ring = nil
	h.ring.written = max(st.Written, int64(carriedBytes))
	handBack(carriedBytes)
	h.widths = st.Widths
	if sz, err := pty.GetsizeFull(ptmx); err == nil {
		h.noteWidth(int(sz.Cols)) // a build from before widths were kept hands on none
	}
	if st.SizeAgain {
		h.sizeAgain = time.AfterFunc(sizeAgainAfter, h.tellSize) // one may have been due as the holder before it went
	}
	h.hello = HelloInfo{Version: WireVersion, PID: st.PID, Started: st.Started, Build: version.Version, Drafts: st.Drafts, StartedBy: st.StartedBy}
	log.Printf("holder: took over tab %s's program (pid %d) as build %s", o.ID, st.PID, version.Version)
	return h.run(o, func() int { return waitChild(st.PID) })
}

// waitChild reaps the program, which this process inherited as its child
// across the exec. Should it have been reaped just before the exec, its
// exit code is gone: -1.
func waitChild(pid int) int {
	for {
		var ws syscall.WaitStatus
		_, err := syscall.Wait4(pid, &ws, 0, nil)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			log.Printf("holder: waiting for the program (pid %d): %v", pid, err)
			return -1
		}
		if ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ws.ExitStatus()
	}
}
