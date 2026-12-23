package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// world is one throwaway InOut: its own home, state, settings and socket,
// all in dir, which it is started from too.
type world struct {
	dir    string
	env    []string
	window *window
	made   int // tabs, not counting the harness

	ctl      net.Listener
	mu       sync.Mutex
	standins map[int]net.Conn
	errs     []string
	hookTime atomic.Int64 // microseconds of processor time
	hooks    atomic.Int64
}

const settingsFile = `{"motion": "on", "notify": false, "shell": "/bin/sh", "improvements": {"enabled": false}, "plugins": {"notes": {"record": false}}}`

func newWorld(dir, inout, standin string) (*world, error) {
	w := &world{dir: dir, standins: map[int]net.Conn{}}
	for _, d := range []string{"b", "c", "s", "h", "r"} { // short: a socket's path has 104 bytes
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	for from, to := range map[string]string{inout: "b/inout", standin: "b/claude"} {
		if err := copyFile(from, filepath.Join(dir, to)); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "c/settings.json"), []byte(settingsFile), 0o600); err != nil {
		return nil, err
	}
	w.env = environ(dir)
	// client.Call reads these.
	os.Setenv("INOUT_CONFIG_DIR", filepath.Join(dir, "c"))
	os.Unsetenv("INOUT_SOCKET")
	var err error
	if w.ctl, err = net.Listen("unix", filepath.Join(dir, "ctl")); err != nil {
		return nil, err
	}
	go w.listen()
	return w, nil
}

// environ is what the throwaway runs with: nothing of the InOut or the Claude
// this may be running in.
func environ(dir string) []string {
	return []string{
		"HOME=" + dir + "/h", "INOUT_STATE_DIR=" + dir + "/s", "INOUT_CONFIG_DIR=" + dir + "/c",
		"PATH=" + dir + "/b:/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR=" + dir,
		"PERF_DIR=" + dir, "PERF_INOUT=" + dir + "/b/inout",
		"TERM=xterm-kitty", "COLORTERM=truecolor", "LANG=en_GB.UTF-8", "SHELL=/bin/sh", "USER=perf",
		"GIT_CONFIG_NOSYSTEM=1",
	}
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// listen takes each stand-in as it starts, and what it says of its hooks.
func (w *world) listen() {
	for {
		c, err := w.ctl.Accept()
		if err != nil {
			return
		}
		go func() {
			in := bufio.NewScanner(c)
			if !in.Scan() {
				return
			}
			n, _ := strconv.Atoi(in.Text())
			w.mu.Lock()
			w.standins[n] = c
			w.mu.Unlock()
			for in.Scan() {
				if us, ok := strings.CutPrefix(in.Text(), "hook "); ok {
					n, _ := strconv.ParseInt(us, 10, 64)
					w.hookTime.Add(n)
					w.hooks.Add(1)
				} else {
					w.mu.Lock()
					w.errs = append(w.errs, in.Text())
					w.mu.Unlock()
				}
			}
			w.mu.Lock()
			if w.standins[n] == c {
				delete(w.standins, n)
			}
			w.mu.Unlock()
		}()
	}
}

func (w *world) running() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.standins)
}

func (w *world) tell(n int, words ...string) error {
	w.mu.Lock()
	c := w.standins[n]
	w.mu.Unlock()
	if c == nil {
		return fmt.Errorf("tab %d's program isn't running", n)
	}
	_, err := fmt.Fprintln(c, strings.Join(words, "\n"))
	return err
}

func wait(what string, most time.Duration, ok func() bool) error {
	for end := time.Now().Add(most); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			return fmt.Errorf("waited %v for %s", most, what)
		}
	}
	return nil
}

// tabs is the server's own list, asked for as a window does.
func (w *world) tabs() ([]protocol.TabInfo, error) {
	c, err := w.hello()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	dec := protocol.NewDecoder(c)
	for {
		m, err := dec.Next()
		if err != nil {
			return nil, err
		}
		if m.Type == protocol.TypeTabs {
			return m.Tabs, nil
		}
	}
}

func (w *world) hello() (net.Conn, error) {
	c, err := net.DialTimeout("unix", filepath.Join(w.dir, "c/inout.sock"), 5*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(20 * time.Second))
	return c, protocol.NewEncoder(c).Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
}

// fill opens tabs until there are n besides the harness. The list has the
// newest first, so they are numbered down to 1, which is then at the top.
func (w *world) fill(n int) error {
	var harness string
	if err := wait("the harness", 30*time.Second, func() bool {
		tabs, _ := w.tabs()
		for _, t := range tabs {
			if t.Role == "harness" {
				harness = t.ID
			}
		}
		return harness != "" && w.running() > 0
	}); err != nil {
		return err
	}
	for ; w.made < n; w.made++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := client.Call(ctx, "new-tab", harness, map[string]any{"kind": "claude", "cwd": filepath.Join(w.dir, "h"),
			"prompt": fmt.Sprintf("perf:%d", n-w.made), "name": fmt.Sprintf("Perf %03d", n-w.made)}, nil)
		cancel()
		if err != nil {
			return err
		}
	}
	return wait("every tab's program", 2*time.Minute, func() bool { return w.running() == n+1 })
}

// open opens a window, and gives when something first showed and when a key
// was first echoed, both from its start.
func (w *world) open(env []string) (first, echoed time.Duration, err error) {
	w.window, err = openWindow(filepath.Join(w.dir, "b/inout"), env, w.dir)
	if err != nil {
		return 0, 0, err
	}
	v := w.window
	if err := v.until("something to show", time.Minute, func() bool { return !v.painted.IsZero() }); err != nil {
		return 0, 0, err
	}
	first = v.painted.Sub(v.started)
	// Typed as someone impatient would, until one shows.
	keys := []rune{}
	seen := make(chan time.Time, 1)
	v.mu.Lock()
	v.seen, v.want = seen, func() bool {
		t := v.text()
		for _, k := range keys {
			if strings.ContainsRune(t, k) {
				return true
			}
		}
		return false
	}
	v.mu.Unlock()
	for i := range 600 {
		v.mu.Lock()
		k := rune(firstKey + 400 + i%200)
		keys = append(keys, k)
		v.mu.Unlock()
		v.pty.WriteString(string(k))
		select {
		case at := <-seen:
			return first, at.Sub(v.started), nil
		case <-v.gone:
			return first, 0, fmt.Errorf("the window ended:\n%s", v.screen())
		case <-time.After(50 * time.Millisecond):
		}
	}
	return first, 0, fmt.Errorf("no key showed within 30 s of opening; on screen:\n%s", v.screen())
}

// clear puts the harness's float away, which a new window opens with.
func (w *world) clear() error {
	v := w.window
	time.Sleep(time.Second)
	isHarness := func() bool { tab, _ := v.showing(); return tab == 0 }
	v.mu.Lock()
	up := isHarness()
	v.mu.Unlock()
	if up {
		v.pty.WriteString("\x1b[32;5u") // ctrl+space
	}
	return v.until("a session", 10*time.Second, func() bool { tab, _ := v.showing(); return tab > 0 })
}

func (w *world) closeWindow() {
	if w.window != nil {
		w.window.close()
		w.window = nil
	}
}

// restartServer has the server go and leave the tabs running, as an install
// does.
func (w *world) restartServer() error {
	return w.endServer(func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) })
}

// shutdown closes everything, as quitting InOut does. The tabs come back
// when it's next started.
func (w *world) shutdown() error {
	return w.endServer(func(int) error {
		c, err := w.hello()
		if err != nil {
			return err
		}
		defer c.Close()
		if err := protocol.NewEncoder(c).Send(protocol.Message{Type: protocol.TypeShutdown}); err != nil {
			return err
		}
		io.Copy(io.Discard, c)
		return nil
	})
}

func (w *world) endServer(how func(pid int) error) error {
	server := func() int {
		for _, p := range testprocs.Matching(func(c string) bool { return strings.TrimPrefix(c, "/private") == w.dir+"/b/inout server" }) {
			return p.PID
		}
		return 0
	}
	pid := server()
	if pid == 0 {
		return fmt.Errorf("the server isn't running")
	}
	if err := how(pid); err != nil {
		return err
	}
	return wait("the server to go", 30*time.Second, func() bool { return server() == 0 })
}

// end stops everything in the world. What this misses, testprocs' sweeper
// gets when the run ends.
func (w *world) end() {
	w.closeWindow()
	w.shutdown()
	w.ctl.Close()
	testprocs.KillContaining(w.dir)
	os.RemoveAll(w.dir)
}

// toJSON is v as a JSON file.
func toJSON(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return append(b, '\n')
}
