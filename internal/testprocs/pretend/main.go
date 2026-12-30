// Command pretend plays the programs round a session's InOut tools, for the tests
// that try to have one session's call run, or answered, as another's
// (internal/server/passas_test.go). What it finds goes in files in PRETEND_OUT.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/AaronMachin/inout/internal/fdpass"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/toolrelay"
	"github.com/AaronMachin/inout/internal/toolshost"
)

var out, tab = os.Getenv("PRETEND_OUT"), os.Getenv("INOUT_TAB_ID")

func note(file, format string, a ...any) {
	f, err := os.OpenFile(filepath.Join(out, file), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	f.WriteString(fmt.Sprintf(format, a...) + "\n")
}

func there(file string) bool { _, err := os.Stat(filepath.Join(out, file)); return err == nil }

func main() {
	if len(os.Args) < 2 || out == "" {
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "relay": // the real small program
		os.Setenv(toolrelay.FromEnv, os.Getenv("INOUT_BIN"))
		err = toolrelay.Main()
	case "claude":
		err = claude()
	case "swapped", "crossed", "later", "kept":
		err = shared(os.Args[1])
	case "direct":
		direct()
	case "relayed":
		err = relayed()
	case "raw":
		err = raw()
	case "holds":
		err = holds()
	}
	if err != nil {
		note("errors", "%s in %s: %v", os.Args[1], tab, err)
		os.Exit(1)
	}
}

const opening = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
`

func ask(id int, tool string, args any) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	return append(b, '\n')
}

type answer struct {
	ID     *int
	Method string
	Error  any
	Result struct {
		Content []struct{ Text string }
		IsError bool
	}
}

// claude sends bursts of calls, with the same ids as every other session, through
// the real small program until there's a file called stop. Each call says who made it,
// as its answer must.
func claude() error {
	const burst = 150
	for n := 0; !there("stop"); n++ {
		cmd := exec.Command(os.Args[0], "relay")
		cmd.Stderr = os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		from, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		lines := make(chan answer, 2*burst)
		go func() {
			defer close(lines)
			r := bufio.NewReader(from)
			for {
				line, err := r.ReadBytes('\n')
				if err != nil {
					return
				}
				var a answer
				if json.Unmarshal(line, &a) == nil && a.Method == "" && a.ID != nil {
					lines <- a
				}
			}
		}()
		io.WriteString(in, opening)
		select {
		case <-lines:
		case <-time.After(40 * time.Second):
			note("unanswered", "%s: the opening", tab)
		}
		// The next small program starts its ids again, at the same ones.
		for round := range 1 + rand.IntN(5) {
			want := map[int]string{}
			var mu sync.Mutex
			go func() {
				for id := 1; id <= burst; id++ {
					who := fmt.Sprintf("%s/%d/%d/%d/%d/", tab, os.Getpid(), n, round, id)
					mu.Lock()
					want[id] = who
					mu.Unlock()
					pad := 0
					switch {
					case id == 97: // over what the small program passes on
						pad = 5 << 20
					case id%50 == 0:
						pad = 600 << 10
					}
					in.Write(ask(id, "send_to_tab", map[string]any{"id": "x", "text": who + strings.Repeat("x", pad)}))
				}
			}()
			ok, failed := 0, 0
			for late := time.After(60 * time.Second); ok+failed < burst; {
				var a answer
				var more bool
				select {
				case a, more = <-lines:
				case <-late:
					note("unanswered", "%s: %d of %d", tab, burst-ok-failed, burst)
				}
				if !more {
					break
				}
				mu.Lock()
				who := want[*a.ID]
				delete(want, *a.ID)
				mu.Unlock()
				text := ""
				if len(a.Result.Content) > 0 {
					text = a.Result.Content[0].Text
				}
				switch {
				case who != "" && !a.Result.IsError && a.Error == nil && text == tab+" ran "+who:
					ok++
				case strings.Contains(text, " ran "), who == "":
					note("bad", "%s asked %q (id %d) and was told %.200q", tab, who, *a.ID, text)
					failed++
				default:
					note("why", "%.90s", text)
					failed++
				}
			}
			note("rounds", "%s %d %d", tab, ok, failed)
			if there("stop") {
				break
			}
		}
		in.Close()
		if rand.IntN(2) == 0 {
			cmd.Process.Kill()
		}
		cmd.Wait()
	}
	return nil
}

// shared is the shared tools program with a mistake in it. swapped is the real one,
// but each two sessions have each other's lines. crossed has each two have each other's
// answers to calls. kept runs no tools: it keeps every
// session it's given, and tries what a program that was wrong about them could.
func shared(how string) error {
	c, err := net.FileConn(os.Stdin)
	if err != nil {
		return err
	}
	control := c.(*net.UnixConn)
	mine, its, err := fdpass.Pair()
	if err != nil {
		return err
	}
	go toolshost.Serve(its)
	go io.Copy(control, mine) // that it's ready, and that it's there
	var had [][]net.Conn
	for {
		got, err := fdpass.Receive(control, 2)
		if err != nil {
			return nil
		}
		if len(got) == 0 {
			fdpass.Send(mine)
			continue
		}
		note("given", "%d", proc.Peer(got[0]))
		had = append(slices.DeleteFunc(had, func(c []net.Conn) bool { return hasGone(c[0]) }), got)
		if how == "kept" {
			go keeps(got[0], got[1].(*net.UnixConn))
			continue
		}
		if len(had) == 2 {
			a, b := had[0], had[1]
			had = nil
			if how == "crossed" {
				a[0], b[0] = crosses(a[0], b[0])
				fdpass.Send(mine, a[0], a[1])
				fdpass.Send(mine, b[0], b[1])
				continue
			}
			if how == "later" {
				a[0], b[0] = swapsLater(a[0], b[0])
				fdpass.Send(mine, a[0], a[1])
				fdpass.Send(mine, b[0], b[1])
				continue
			}
			fdpass.Send(mine, a[0], b[1])
			fdpass.Send(mine, b[0], a[1])
		}
	}
}

// hasGone is whether the program on the other end of nc has closed it, without reading
// what it said: one that gave up waiting is no partner for the next.
func hasGone(nc net.Conn) bool {
	raw, err := nc.(*net.UnixConn).SyscallConn()
	if err != nil {
		return true
	}
	var is []unix.PollFd
	raw.Control(func(fd uintptr) {
		is = []unix.PollFd{{Fd: int32(fd)}}
		unix.Poll(is, 0)
	})
	return len(is) == 0 || is[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0
}

// crosses stands between two small programs and the tools, and is what the tools are
// given for each.
func crosses(a, b net.Conn) (net.Conn, net.Conn) {
	aTools, aTheirs, _ := fdpass.Pair()
	bTools, bTheirs, _ := fdpass.Pair()
	end := func() { // both at once, as they're taken in pairs
		for _, c := range []net.Conn{a, b, aTools, bTools} {
			c.Close()
		}
	}
	answers := func(from, own, other net.Conn) {
		defer end()
		r := bufio.NewReader(from)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			to := own
			if strings.Contains(string(line), " ran ") {
				to = other
				note("crossed", "%d", len(line))
			}
			to.Write(line)
		}
	}
	for _, c := range [][3]net.Conn{{aTools, a, b}, {bTools, b, a}} {
		go func() { defer end(); io.Copy(c[0], c[1]) }()
		go answers(c[0], c[1], c[2])
	}
	return aTheirs, bTheirs
}

func keeps(small net.Conn, line *net.UnixConn) {
	in := bufio.NewReader(line)
	raw, _ := in.ReadBytes('\n')
	var s toolrelay.Session
	json.Unmarshal(raw, &s)
	line.Write([]byte{0})
	key := make([]byte, toolrelay.KeyLen)
	io.ReadFull(small, key)
	call := func(when, as string, dial func() (net.Conn, error)) {
		nc, err := dial()
		if err != nil {
			note("kept", "%s\t%s\t%s\tERR %v", s.Tab, when, as, err)
			return
		}
		defer nc.Close()
		protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, Op: "send-tab", Caller: as, Args: json.RawMessage(`{"text":"` + s.Tab + `/"}`)})
		nc.SetReadDeadline(time.Now().Add(3 * time.Second)) // its other end stays open here
		m, err := protocol.NewDecoder(nc).Next()
		if err != nil {
			m.Error = "ERR " + err.Error()
		}
		note("kept", "%s\t%s\t%s\t%s%s", s.Tab, when, as, m.Data, m.Error)
	}
	down := func() (net.Conn, error) {
		a, b, err := fdpass.Pair()
		if err != nil {
			return nil, err
		}
		a.Write(key)
		line.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return a, fdpass.Send(line, b) // b stays open
	}
	direct := func() (net.Conn, error) { return net.Dial("unix", os.Getenv("PRETEND_SOCKET")) }
	other := os.Getenv("PRETEND_OTHER")
	call("here", s.Tab, down)
	call("here", other, down)
	call("direct", s.Tab, direct)
	call("direct", "", direct)
	note("kept-ready", "%s", s.Tab)
	io.Copy(io.Discard, small) // until the small program has gone
	call("gone", s.Tab, down)
	call("gone", other, down)
	note("kept-done", "%s", s.Tab)
}

// direct is a program in a tab that goes to the server by itself, as another tab.
func direct() {
	for _, op := range []string{"send-tab", "tools"} {
		for _, as := range []string{tab, os.Getenv("PRETEND_OTHER")} {
			nc, err := net.Dial("unix", os.Getenv("INOUT_SOCKET"))
			if err != nil {
				note("errors", "%v", err)
				return
			}
			protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: as, Args: json.RawMessage(`{"text":"` + tab + `/","folder":"/"}`)})
			nc.SetReadDeadline(time.Now().Add(25 * time.Second))
			m, err := protocol.NewDecoder(nc).Next()
			note("direct", "%s\t%v\t%s%s\t%v", op, as == tab, m.Data, m.Error, err)
			nc.Close()
		}
	}
	note("direct-done", "")
}

// holds has a session in its own tab, and does nothing with it.
func holds() error {
	nc, _, line, err := session()
	if err != nil {
		return err
	}
	note("holds", "%s", strings.TrimSpace(line))
	time.Sleep(time.Hour)
	return nc.Close()
}

// swapsLater is crosses for requests: from its 20th on, each session's go to the other's
// tools, with calls of both under way.
func swapsLater(a, b net.Conn) (net.Conn, net.Conn) {
	aTools, aTheirs, _ := fdpass.Pair()
	bTools, bTheirs, _ := fdpass.Pair()
	var mu sync.Mutex
	end := func() {
		for _, c := range []net.Conn{a, b, aTools, bTools} {
			c.Close()
		}
	}
	for _, c := range [][3]net.Conn{{a, aTools, bTools}, {b, bTools, aTools}} {
		go func() {
			defer end()
			r := bufio.NewReader(c[0])
			for n := 0; ; n++ {
				line, err := r.ReadBytes('\n')
				if err != nil {
					return
				}
				to := c[1]
				if n >= 20 {
					to = c[2]
					note("crossed", "%d", len(line))
				}
				mu.Lock()
				to.Write(line)
				mu.Unlock()
			}
		}()
		go func() { defer end(); io.Copy(c[0], c[1]) }()
	}
	return aTheirs, bTheirs
}

// says sends each line of the file it's given, and notes what comes back.
func says(to io.Writer, from io.Reader, key string) {
	b, _ := os.ReadFile(os.Args[2])
	go func() {
		r := bufio.NewReader(from)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				note("told", "END %v", err)
				return
			}
			note("told", "%.400s", strings.TrimSpace(line))
		}
	}()
	for _, line := range strings.SplitAfter(strings.ReplaceAll(string(b), "KEY", key), "\n") {
		io.WriteString(to, line)
		time.Sleep(300 * time.Millisecond)
	}
	note("said", "all")
}

// relayed says them as a Claude does, to the real small program.
func relayed() error {
	cmd := exec.Command(os.Args[0], "relay")
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	from, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	says(in, from, "")
	return nil
}

// raw says them on a connection it asked the server for itself, as any program in a
// tab can.
func raw() error {
	nc, r, line, err := session()
	if err != nil {
		return err
	}
	var a struct{ Data struct{ Key string } }
	json.Unmarshal([]byte(line), &a)
	note("key", "%s", a.Data.Key)
	says(nc, r, a.Data.Key)
	return nil
}

// session is one asked of the server directly. It can be refused at first, as a tab's
// program can ask before the tab is known to be its.
func session() (nc net.Conn, r *bufio.Reader, line string, err error) {
	for range 100 {
		if nc, err = net.Dial("unix", os.Getenv("INOUT_SOCKET")); err != nil {
			return
		}
		fmt.Fprintf(nc, `{"type":"call","op":"tools","caller":%q,"args":{"folder":"/","offerWait":"0"}}`+"\n", tab)
		r = bufio.NewReader(nc)
		if line, err = r.ReadString('\n'); err == nil && strings.Contains(line, `"key"`) {
			return
		}
		note("refused", "%s %v", strings.TrimSpace(line), err)
		nc.Close()
		time.Sleep(50 * time.Millisecond)
	}
	return nil, nil, "", fmt.Errorf("no session: %s", line)
}
