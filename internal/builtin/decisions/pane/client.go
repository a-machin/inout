package pane

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// later is tea.Tick. A variable so a test can tell a wait from a call to InOut.
var later = tea.Tick

// timeNow is the clock rows measure ages against.
var timeNow = time.Now

const (
	// retryWait is how long the pane waits before trying serve's socket
	// again.
	retryWait = time.Second
	// callWait is how long the pane waits for InOut to answer a call.
	callWait = 3 * time.Second
	// writeWait is how long an action may take to reach serve.
	writeWait = time.Second
)

// gotoTab asks InOut to take the window to tab id, as `inout goto` does.
// Only run after if the jump succeeded.
func gotoTab(cfg Config, id string, after tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		err := callInOut(cfg, "goto", map[string]string{"id": id})
		if err == nil && after != nil {
			return after()
		}
		return done{Err: err, InOut: true}
	}
}

// escUnused tells InOut the esc the user just pressed had nothing to close here, so
// it closes the float this tab is in.
func escUnused(cfg Config) tea.Cmd {
	return func() tea.Msg { return done{Err: callInOut(cfg, "esc-unused", nil), InOut: true} }
}

// callInOut makes the call op from this tab, with args unless they're nil:
// one line on INOUT_SOCKET, one line back. InOut has no plugin method for
// these, so the program makes the call itself, as the tally pane does.
func callInOut(cfg Config, op string, args any) error { return askInOut(cfg, op, args, nil) }

// askInOut is callInOut with what InOut answers put in answer, unless nil.
func askInOut(cfg Config, op string, args, answer any) error {
	if cfg.Socket == "" || cfg.Tab == "" {
		return errors.New("not running in an InOut tab")
	}
	c, err := net.DialTimeout("unix", cfg.Socket, callWait)
	if err != nil {
		return errors.New("InOut didn't answer")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(callWait))
	call := map[string]any{"type": "call", "op": op, "caller": cfg.Tab}
	if args != nil {
		call["args"] = args
	}
	b, err := json.Marshal(call)
	if err != nil {
		return err
	}
	if _, err := c.Write(append(b, '\n')); err != nil {
		return errors.New("InOut didn't answer")
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return errors.New("InOut didn't answer")
	}
	var reply struct {
		Type, Error string
		Data        json.RawMessage
	}
	if json.Unmarshal(line, &reply) != nil || reply.Type != "reply" {
		return errors.New("InOut gave an answer this didn't understand")
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	if answer != nil && json.Unmarshal(reply.Data, answer) != nil {
		return errors.New("InOut gave an answer this didn't understand")
	}
	return nil
}

// AskInOut makes the call op as tab over InOut's socket, with what InOut
// answers put in answer.
func AskInOut(socket, tab, op string, answer any) error {
	return askInOut(Config{Socket: socket, Tab: tab}, op, nil, answer)
}

// conn is the pane's connection to serve, while there is one, and the tab
// it last showed.
type conn struct {
	mu  sync.Mutex
	c   net.Conn
	tab string
}

func (k *conn) set(c net.Conn) {
	k.mu.Lock()
	k.c = c
	k.mu.Unlock()
}

// send writes one action to serve.
func (k *conn) send(a Action) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.c == nil {
		return errors.New("decisions serve isn't running")
	}
	k.c.SetWriteDeadline(time.Now().Add(writeWait))
	if _, err := k.c.Write(append(b, '\n')); err != nil {
		return errors.New("decisions serve didn't take that")
	}
	return nil
}

// Run is `decisions pane`.
func Run(getenv func(string) string, strip bool) error {
	k := &conn{}
	data := getenv("INOUT_PLUGIN_DATA")
	cfg := Config{Socket: getenv("INOUT_SOCKET"), Tab: getenv("INOUT_TAB_ID"), Theme: ThemeFrom(getenv), Act: k.send, Data: data, Strip: strip, Settings: getenv("INOUT_SETTINGS")}
	m := New(cfg)
	if !strip {
		m.cfg.Place = placeFile(data, cfg.Tab)
		before := getenv("INOUT_PANEL_BEFORE")
		if p := takePlace(data, before, m.cfg.Place, timeNow()); p != nil || before != "" {
			m = m.startedAgain(p)
		}
	}
	p := newProgram(m)
	sock := filepath.Join(data, Socket)
	window := getenv("INOUT_PANEL_WINDOW")
	go keepConnected(sock, func() Hello {
		k.mu.Lock()
		defer k.mu.Unlock()
		h := Hello{Window: window, Tab: k.tab, Socket: cfg.Socket}
		if strip {
			h.Mode, h.Settings = "strip", cfg.Settings
		}
		return h
	}, k, p.Send)
	go followTheme(cfg, p.Send, waitAgain)
	_, err := p.Run()
	return err
}

// keepConnected says who this is (hello, asked again on each connection),
// then passes each snapshot serve sends to send, trying again every second
// while serve can't be reached.
func keepConnected(sock string, hello func() Hello, k *conn, send func(tea.Msg)) {
	for {
		c, err := net.Dial("unix", sock)
		if err == nil {
			line, _ := json.Marshal(hello())
			if _, err := c.Write(append(line, '\n')); err == nil {
				k.set(c)
				sc := bufio.NewScanner(c)
				sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
				for sc.Scan() {
					var s Snapshot
					if json.Unmarshal(sc.Bytes(), &s) == nil {
						if s.Tab.ID != "" {
							k.mu.Lock()
							k.tab = s.Tab.ID
							k.mu.Unlock()
						}
						send(s)
					}
				}
				k.set(nil)
			}
			c.Close()
		}
		send(Disconnected{})
		time.Sleep(retryWait)
	}
}
