// Command standin plays Claude in each tab of scripts/perf's throwaway
// InOut. Run as claude, it prints a screenful of numbered lines, shows what
// is typed, and does what the driver tells it over a socket: print, or fire
// the hooks Claude Code would. Waiting costs it nothing.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/charmbracelet/x/term"
)

type standin struct {
	mu   sync.Mutex // the terminal, and line
	line int
	n    int
	ctl  net.Conn
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "plugin":
			fmt.Println("[]")
			return
		case "mcp":
			return
		case "--version", "-v":
			fmt.Println("0.0.0 (scripts/perf's stand-in)")
			return
		}
	}
	dir, tab := os.Getenv("PERF_DIR"), os.Getenv("INOUT_TAB_ID")
	if dir == "" || tab == "" {
		fmt.Fprintln(os.Stderr, "This claude is scripts/perf's stand-in: it only runs in its throwaway InOut.")
		os.Exit(1)
	}
	s := &standin{n: number(dir, tab, os.Args)}
	if old, err := term.MakeRaw(os.Stdin.Fd()); err == nil {
		defer term.Restore(os.Stdin.Fd(), old)
	}
	for range 400 {
		s.next()
	}
	s.write("> ")
	var err error
	if s.ctl, err = net.Dial("unix", filepath.Join(dir, "ctl")); err != nil {
		s.write("can't reach the driver: " + err.Error())
		os.Exit(1)
	}
	fmt.Fprintf(s.ctl, "%d\n", s.n)
	go s.obey()
	in := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(in)
		if err != nil {
			return
		}
		if in[0] >= ' ' && in[0] != 0x7f { // typed text, not an escape sequence
			s.write(string(in[:n]))
		}
	}
}

// number is which tab this is: from the prompt perf:N, kept in a file by tab
// id as a resumed Claude is given no prompt. The harness is 0.
func number(dir, tab string, args []string) int {
	file := filepath.Join(dir, "n-"+tab)
	for _, a := range args {
		if s, ok := strings.CutPrefix(a, "perf:"); ok {
			os.WriteFile(file, []byte(s), 0o600)
			n, _ := strconv.Atoi(s)
			return n
		}
	}
	b, _ := os.ReadFile(file)
	n, _ := strconv.Atoi(string(b))
	return n
}

func (s *standin) write(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	io.WriteString(os.Stdout, text)
}

// next prints the next numbered line. The driver knows a tab by its number
// and how far back it is by the line's.
func (s *standin) next() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.line++
	fmt.Fprintf(os.Stdout, "\r\n§%03d§%06d§ \x1b[38;5;%dmsome words\x1b[m in a line with \x1b[1mbold\x1b[m ones and a few more", s.n, s.line, 100+s.line%50)
}

// obey does what the driver says, a word or two to a line.
func (s *standin) obey() {
	words := make(chan string)
	go func() {
		in := bufio.NewScanner(s.ctl)
		for in.Scan() {
			words <- in.Text()
		}
		os.Exit(0) // the driver has gone
	}()
	hooks := make(chan string, 16)
	go func() {
		for name := range hooks {
			s.hook(name)
		}
	}()
	hooks <- "SessionStart"
	var print, tools <-chan time.Time
	every, i, inTool := 1, 0, false
	for {
		select {
		case w := <-words:
			if op, args, ok := strings.Cut(w, " "); ok {
				s.call(op, args)
				continue
			}
			switch w {
			case "working":
				hooks <- "UserPromptSubmit"
			case "waiting":
				hooks <- "UserPromptSubmit"
				hooks <- "Notification"
			case "done":
				hooks <- "Stop"
			case "stream": // as a Claude writing: 30 updates a second, a line at every fourth
				print, every = time.Tick(time.Second/30), 4
			case "flat": // 200 lines a second, more often than the server passes on
				print, every = time.Tick(time.Second/200), 1
			case "tools": // a tool call every two seconds
				tools = time.Tick(time.Second)
			case "quiet":
				print, tools = nil, nil
			}
		case <-print:
			if i++; i%every == 0 {
				s.next()
			} else {
				s.write(" word")
			}
		case <-tools:
			name := "PreToolUse"
			if inTool {
				name = "PostToolUse"
			}
			inTool = !inTool
			select {
			case hooks <- name:
			default: // the Mac is too slow to keep up
			}
		}
	}
}

// call asks the server for something as this tab, which it only takes from
// the tab's own program, and tells the driver the answer.
func (s *standin) call(op, args string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out json.RawMessage
	if err := client.Call(ctx, op, os.Getenv("INOUT_TAB_ID"), json.RawMessage(args), &out); err != nil {
		out, _ = json.Marshal(map[string]string{"error": err.Error()})
	}
	fmt.Fprintf(s.ctl, "answer %s\n", out)
}

// hook runs `inout hook` as Claude Code does, and tells the driver the
// processor time it took.
func (s *standin) hook(name string) {
	cwd, _ := os.Getwd()
	event := map[string]any{"hook_event_name": name, "session_id": "perf-" + os.Getenv("INOUT_TAB_ID"), "cwd": cwd}
	switch name {
	case "SessionStart":
		event["source"], event["model"] = "startup", "claude-opus-4-5"
	case "UserPromptSubmit":
		event["prompt"] = "carry on"
	case "Notification":
		event["notification_type"], event["message"] = "permission_prompt", "Claude needs your permission to use Bash"
	case "PreToolUse", "PostToolUse":
		event["tool_name"], event["tool_input"] = "Bash", map[string]string{"command": "make test"}
	}
	in, _ := json.Marshal(event)
	cmd := exec.Command(os.Getenv("PERF_INOUT"), "hook")
	cmd.Stdin = bytes.NewReader(in)
	err := cmd.Run()
	if cmd.ProcessState == nil {
		fmt.Fprintf(s.ctl, "error %s: %v\n", name, err)
		return
	}
	fmt.Fprintf(s.ctl, "hook %d\n", (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Microseconds())
	if err != nil {
		fmt.Fprintf(s.ctl, "error %s: %v\n", name, err)
	}
}
