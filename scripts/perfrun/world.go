package main

import (
	"bufio"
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

	"github.com/AaronMachin/inout/internal/testprocs"
)

// world is one throwaway InOut: its own home, state, settings and socket,
// all in dir, which it is started from too.
type world struct {
	dir    string
	env    []string
	window *window
	opens  int // windows opened

	answers chan string // to ask

	ctl      net.Listener
	mu       sync.Mutex
	standins map[int]net.Conn
	came     time.Time // when the last of them did
	errs     []string
	hookTime atomic.Int64 // microseconds of processor time
	hooks    atomic.Int64
}

const settingsFile = `{"motion": "on", "notify": false, "shell": "/bin/sh", "improvements": {"enabled": false}, "plugins": {"notes": {"record": false}}}`

func newWorld(dir, inout, standin string) (*world, error) {
	w := &world{dir: dir, standins: map[int]net.Conn{}, answers: make(chan string, 1)}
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
			w.standins[n], w.came = c, time.Now()
			w.mu.Unlock()
			for in.Scan() {
				if a, ok := strings.CutPrefix(in.Text(), "answer "); ok {
					w.answers <- a
				} else if us, ok := strings.CutPrefix(in.Text(), "hook "); ok {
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

// ask has tab n's program make a call to the server, as an agent in it would.
func (w *world) ask(n int, op string, args map[string]any) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if err := w.tell(n, op+" "+string(b)); err != nil {
		return err
	}
	select {
	case a := <-w.answers:
		var failed struct{ Error string }
		if json.Unmarshal([]byte(a), &failed) == nil && failed.Error != "" {
			return fmt.Errorf("%s: %s", op, failed.Error)
		}
		return nil
	case <-time.After(40 * time.Second):
		return fmt.Errorf("%s: no answer", op)
	}
}

func wait(what string, most time.Duration, ok func() bool) error {
	for end := time.Now().Add(most); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			return fmt.Errorf("waited %v for %s", most, what)
		}
	}
	return nil
}

// atTop is how many tabs are at the top level. The rest are in projects, ten
// to each, the first its main agent.
const atTop, inProject = 10, 10

// waits is whether tab n waits on the user throughout, as a third of a long
// day's do. The ones gone through and typed in don't.
func waits(n int) bool { return n >= atTop && n%3 == 1 }

// fill opens n tabs besides the harness. A list has the newest first, so they
// are numbered down to 1, which is then at the top.
func (w *world) fill(n int) error {
	if err := wait("the harness", 30*time.Second, func() bool { return w.running() > 0 }); err != nil {
		return err
	}
	home, main := filepath.Join(w.dir, "h"), 0
	for left := n; left > 0; left-- {
		prompt, name := fmt.Sprintf("perf:%d", left), fmt.Sprintf("Perf %03d", left)
		var err error
		switch {
		case left <= atTop:
			err = w.ask(0, "new-tab", map[string]any{"kind": "claude", "cwd": home, "prompt": prompt, "name": name})
		case main == 0 || (left-atTop)%inProject == 0:
			err = w.ask(0, "project-create", map[string]any{"name": fmt.Sprintf("Project %d", (left-atTop+inProject-1)/inProject),
				"shape": "single", "role": "builder", "prompt": prompt, "cwd": home, "new": true})
			main = left
			if err == nil {
				err = wait("a main agent", 30*time.Second, func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.standins[main] != nil })
			}
		default:
			err = w.ask(main, "start-session", map[string]any{"role": "builder", "prompt": prompt, "title": name, "cwd": home})
		}
		if err != nil {
			return fmt.Errorf("opening tab %d: %w", left, err)
		}
	}
	if err := wait("every tab's program", 2*time.Minute, func() bool { return w.running() == n+1 }); err != nil {
		return err
	}
	return w.askAgain(n)
}

// askAgain has the tabs that wait on the user ask. A new window opens on the
// one waiting longest, and typing in it answers it. So that it's always the
// same one, the first asks before the others, whose times are in seconds.
func (w *world) askAgain(n int) error {
	ask := func(from, to int) error {
		was, asked := w.hooks.Load(), int64(0)
		for i := from; i <= to; i++ {
			if waits(i) {
				if err := w.tell(i, "waiting"); err != nil {
					return err
				}
				asked += 2
			}
		}
		return wait("every question to be asked", time.Minute, func() bool { return w.hooks.Load() >= was+asked })
	}
	if err := ask(atTop, atTop); err != nil {
		return err
	}
	time.Sleep(1100 * time.Millisecond)
	return ask(atTop+1, n)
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
	// Typed as someone impatient would, until one shows. Each window has a
	// letter of its own: the last one's are still on the tab's screen.
	k := string(rune(firstKey + manyKeys + w.opens))
	w.opens++
	seen := make(chan time.Time, 1)
	v.mu.Lock()
	v.seen, v.want = seen, func() bool { return strings.Contains(v.text(), k) }
	v.mu.Unlock()
	// After a reboot a tab waits its turn: Claudes come back 1.5 s apart. What
	// is typed for it is kept, up to a limit, so there's no hurry by then.
	apart := 50 * time.Millisecond
	for time.Since(v.started) < 6*time.Minute {
		if time.Since(v.started) > 5*time.Second {
			apart = time.Second
		}
		v.pty.WriteString(k)
		select {
		case at := <-seen:
			return first, at.Sub(v.started), nil
		case <-v.gone:
			return first, 0, fmt.Errorf("the window ended:\n%s", v.screen())
		case <-time.After(apart):
		}
	}
	return first, 0, fmt.Errorf("no key showed within 6 minutes of opening; on screen:\n%s", v.screen())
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

// stopServer has the server go and leave the tabs running, as an install does.
func (w *world) stopServer() error {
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
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	return wait("the server to go", 30*time.Second, func() bool { return server() == 0 })
}

// end stops everything in the world. What this misses, testprocs' sweeper
// gets when the run ends.
func (w *world) end() {
	w.closeWindow()
	w.ctl.Close()
	stopAll(w.dir)
	os.RemoveAll(w.dir)
}

// toJSON is v as a JSON file.
func toJSON(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return append(b, '\n')
}
