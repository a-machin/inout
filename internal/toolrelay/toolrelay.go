// Package toolrelay is the small program Claude's InOut tools run as in a tab
// (`inout-hold tools`). It passes what Claude says on to one program that runs every
// session's tools (internal/toolshost), and passes back the answers. It asks InOut's
// server, which checks which tab it's in and hands its connection to that program. `inout mcp` becomes it, and where
// it can't do the job goes on as the whole program instead.
//
// The connection to the server is cut when InOut restarts. Claude isn't told: the
// program connects again and says Claude's opening messages again. A call that was
// cut off is answered with an error and never sent again, as it may have been done.
package toolrelay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// WholeEnv, set, has `inout mcp` run the tools itself.
const WholeEnv = "INOUT_TOOLS_WHOLE"

const (
	dialWait = time.Second
	// openWait is how long it has for Claude's opening message, for which it asks
	// the plugins for their tools.
	openWait = 10 * time.Second
	// bigLine is a message long enough for its memory to be given back at once.
	bigLine = 64 << 10
)

// A cut connection is tried again after firstAgain, then twice as long each time up to
// lastAgain. Tests shorten the first.
var firstAgain = 200 * time.Millisecond

const lastAgain = 30 * time.Second

// AnswerWait is how long the server has to take the connection, which waits for a
// tab that's coming back and for the shared program to start. Claude gives its MCP
// servers 30 s.
const AnswerWait = 20 * time.Second

// MaxMessage is the most one message of Claude's may be, as every session's go to
// one program. The most a tool takes is open_side_view's 256 KB of text, which JSON
// can make six times as long.
const MaxMessage = 4 << 20

// What Claude is told.
const (
	noServer = "InOut isn't running." // as the tools say themselves
	cantRun  = "InOut's tools keep ending as they start in this session, so nothing was done."
	tooLong  = "That's over 4 MB, which is the most InOut's tools take at once, so nothing was done."
	cutOff   = "The connection to InOut was cut during this call, as when InOut restarts, so it may or may not have been done. Check before doing it again."
)

// NoShare is an InOut whose one program for every session's tools can't be started,
// or keeps ending. Sessions keep an older build's small program across an install,
// so these words never change.
const NoShare = "InOut's shared tools program isn't running, so this session runs its own"

// Session is what the server tells that program of a session. It's here as this
// package is small, and the server needs nothing else of the program's. It never has the
// session's key (key.go), which that program is only to have from the session.
type Session struct {
	Tab       string `json:"tab"`
	Folder    string `json:"folder"`    // where its Claude started the small program
	OfferWait string `json:"offerWait"` // its INOUT_OFFER_WAIT
}

// crashes is how many times that program may end with a message of this session's
// under way before the session has a whole one of its own, as it may be the cause.
const crashes = 2

// wholeTries is how many whole programs are started one after another with no answer
// from any. After that one is only started when Claude asks for something.
const wholeTries = 5

// errOlder is an InOut that doesn't run the tools for a program like this one.
var errOlder = errors.New("this InOut doesn't know the call")

var errNoShare = errors.New(NoShare)

// Options is what a relay needs.
type Options struct {
	In  io.Reader
	Out io.Writer
	Env func(string) string
	// Folder is where Claude started the program, which may be deleted since.
	Folder string
	// Whole starts the whole `inout mcp`, for an older InOut that a running
	// session finds itself with.
	Whole func() (io.ReadWriteCloser, error)
}

// message is what the relay reads of one, whichever way it's going.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		RequestID json.RawMessage `json:"requestId"`
	} `json:"params"`
}

// pending is a request of Claude's with no answer yet.
type pending struct {
	call  bool   // a tool's, which may do something, so is never sent twice
	keyed bool   // its answer has this session's key (key.go)
	again []byte // one to send on the next connection, nil for the others
}

type relay struct {
	o Options

	outMu sync.Mutex // one message to Claude at a time

	connecting sync.Mutex // held to make a connection, before mu

	mu      sync.Mutex
	server  io.ReadWriteCloser  // nil while there's none
	refused string              // why the server last wouldn't have it, "" for none there
	opening [][]byte            // Claude's initialize, and that it has the answer
	openID  string              // the initialize's id
	opened  bool                // Claude has had its answer
	waiting map[string]*pending // by id
	again   bool                // something is trying to connect again
	run     string              // which run of InOut's the last connection was to
	midway  bool                // that was cut with something of Claude's under way
	crashed int                 // times it was, by the shared program ending
	wholes  int                 // whole programs started since one last answered
}

// Main is `inout-hold tools`. It returns only once Claude has gone, or when it has
// to be the whole program and can't.
func Main() error {
	inout := os.Getenv(FromEnv)
	os.Unsetenv(FromEnv)
	if inout == "" {
		return errors.New("inout mcp starts this")
	}
	folder, noFolder := os.Getwd()
	o := Options{In: os.Stdin, Out: os.Stdout, Env: os.Getenv, Folder: folder, Whole: func() (io.ReadWriteCloser, error) { return startWhole(inout) }}
	first, run, err := dial(o)
	if err = errors.Join(err, noFolder); err != nil {
		// Nothing has been read, so the whole program can start from here.
		os.Setenv(WholeEnv, "1")
		return syscall.Exec(inout, []string{inout, "mcp"}, os.Environ())
	}
	return Run(o, first, run)
}

// FromEnv names the inout that became this program.
const FromEnv = "INOUT_TOOLS_FROM"

// Run passes messages on until o.In ends, starting with the connection first, to
// InOut's run run.
func Run(o Options, first io.ReadWriteCloser, run string) error {
	r := &relay{o: o, server: first, run: run, waiting: map[string]*pending{}}
	go r.answers(first)
	in := bufio.NewReader(o.In)
	for {
		line, err := readLine(in)
		if len(line) > 0 {
			r.fromClaude(line)
		}
		if err != nil {
			r.mu.Lock()
			if r.server != nil {
				r.server.Close()
			}
			r.mu.Unlock()
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if len(line) > bigLine {
			debug.FreeOSMemory()
		}
	}
}

// readLine is the next line, with its end. One at the end of r may have none.
func readLine(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadBytes('\n')
	if len(bytes.TrimSpace(line)) == 0 {
		line = nil
	}
	return line, err
}

// fromClaude passes one message on, or answers it when there's no server.
func (r *relay) fromClaude(line []byte) {
	var m message
	json.Unmarshal(line, &m) // one it can't read is for the server to refuse
	if len(line) > MaxMessage {
		if m.Method != "" && len(m.ID) > 0 {
			r.say(failed(m.ID, m.Method == "tools/call", tooLong))
		}
		return
	}
	if m.Method != "initialize" && m.Method != "notifications/initialized" {
		r.connect() // unless there's one
	}
	request := m.Method != "" && len(m.ID) > 0
	r.mu.Lock()
	to, why := r.server, r.refused
	if request {
		p := &pending{call: m.Method == "tools/call", keyed: needsKey(m.Method)}
		if m.Method == "tools/list" {
			p.again = line // told no, the session would have no tools
		}
		r.waiting[string(m.ID)] = p
	}
	// The next connection is told the opening messages whatever comes of this one.
	opening := true
	switch m.Method {
	case "initialize":
		r.opening, r.openID, r.opened = [][]byte{line}, string(m.ID), false
	case "notifications/initialized":
		r.opening = append(r.opening, line)
	default:
		opening = false
	}
	if m.Method == "notifications/cancelled" {
		delete(r.waiting, string(m.Params.RequestID)) // it gets no answer
	}
	held := r.again && (opening || m.Method == "tools/list") // for the next connection
	if to == nil && request && !held {
		delete(r.waiting, string(m.ID))
	}
	r.mu.Unlock()
	if to == nil {
		if request && !held {
			r.say(offline(m, why))
		}
		return
	}
	if _, err := to.Write(WithKey(line, keyOf(to))); err != nil {
		r.cut(to)
	}
}

// answers passes what the server says to Claude, until the connection ends.
func (r *relay) answers(from io.ReadWriteCloser) {
	in := bufio.NewReader(from)
	for {
		line, err := readLine(in)
		if err != nil { // half a message is no message
			r.cut(from)
			return
		}
		if len(line) == 0 {
			continue
		}
		r.answered(from, line)
		if len(line) > bigLine {
			debug.FreeOSMemory()
		}
	}
}

// answered passes on one message from the server. An answer to what isn't waiting for
// one isn't: Claude has been told the call was cut off, or has cancelled it.
func (r *relay) answered(from io.ReadWriteCloser, line []byte) {
	var m message
	json.Unmarshal(line, &m)
	if m.Method == "" && len(m.ID) > 0 {
		id := string(m.ID)
		r.mu.Lock()
		p, waits := r.waiting[id]
		waits = waits && r.server == from
		if key := keyOf(from); waits && p.keyed && key != "" {
			own := false
			if line, own = withoutKey(line, key); !own {
				r.mu.Unlock()
				r.cut(from) // another session's: this one's may have been done
				return
			}
		}
		if waits {
			delete(r.waiting, id)
			r.opened = r.opened || id == r.openID
			r.wholes = 0
		}
		r.mu.Unlock()
		if !waits {
			return
		}
	}
	r.say(line)
}

// say gives Claude one message.
func (r *relay) say(line []byte) {
	r.outMu.Lock()
	defer r.outMu.Unlock()
	r.o.Out.Write(line)
}

// cut is the end of the connection server: what was waiting on it is answered with
// an error, and another connection is tried for.
func (r *relay) cut(server io.ReadWriteCloser) {
	server.Close()
	r.mu.Lock()
	if r.server != server {
		r.mu.Unlock()
		return
	}
	r.server, r.refused = nil, ""
	r.midway = len(r.waiting) > 0
	var say [][]byte
	for id, p := range r.waiting {
		if p.again != nil || id == r.openID && !r.opened {
			continue // the next connection answers it
		}
		delete(r.waiting, id)
		say = append(say, failed(json.RawMessage(id), p.call, cutOff))
	}
	start := !r.again
	r.again = true
	r.mu.Unlock()
	for _, line := range say {
		r.say(line)
	}
	if start {
		go r.connectAgain()
	}
}

func (r *relay) connectAgain() {
	for wait := firstAgain; ; wait = min(wait*2, lastAgain) {
		time.Sleep(wait)
		if r.gaveUp() {
			return
		}
		r.connect()
		r.mu.Lock()
		if r.server != nil {
			r.again = false
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
	}
}

// gaveUp is whether whole programs keep ending, so that no more is tried for until
// Claude asks for something. What is still waiting is told so.
func (r *relay) gaveUp() bool {
	r.mu.Lock()
	if r.wholes < wholeTries {
		r.mu.Unlock()
		return false
	}
	r.again, r.refused = false, cantRun
	var say [][]byte
	for id, p := range r.waiting {
		say = append(say, failed(json.RawMessage(id), p.call, cantRun))
	}
	clear(r.waiting)
	r.mu.Unlock()
	for _, line := range say {
		r.say(line)
	}
	return true
}

// connect makes a connection when there's none, and says Claude's opening messages
// on it before anything else can go.
func (r *relay) connect() {
	r.connecting.Lock()
	defer r.connecting.Unlock()
	r.mu.Lock()
	have := r.server != nil
	r.mu.Unlock()
	if have {
		return
	}
	server, err := r.dial()
	if err != nil {
		var no refusal
		errors.As(err, &no)
		r.mu.Lock()
		r.refused = string(no)
		r.mu.Unlock()
		return
	}
	in := &both{ReadWriteCloser: server, r: bufio.NewReader(server)}

	for said := 0; ; said++ {
		r.mu.Lock()
		if said == len(r.opening) {
			r.server, r.refused = in, ""
			var again [][]byte
			for _, p := range r.waiting {
				if p.again != nil {
					again = append(again, p.again)
				}
			}
			r.mu.Unlock()
			go r.answers(in)
			for _, line := range again {
				if _, err := in.Write(WithKey(line, keyOf(in))); err != nil {
					break // its reader finds it cut
				}
			}
			return
		}
		line, opened := r.opening[said], r.opened
		r.mu.Unlock()
		if _, err := server.Write(WithKey(line, keyOf(server))); err != nil {
			server.Close()
			return
		}
		if said > 0 {
			continue // it isn't answered
		}
		late := time.AfterFunc(openWait, func() { server.Close() })
		answer, err := r.openAnswer(in.r)
		late.Stop()
		own := true
		if key := keyOf(server); err == nil && key != "" {
			answer, own = withoutKey(answer, key)
		}
		if err != nil || !own {
			r.mu.Lock()
			r.midway = true
			r.mu.Unlock()
			server.Close()
			return
		}
		if !opened {
			r.mu.Lock()
			delete(r.waiting, r.openID)
			r.opened = true
			r.mu.Unlock()
			r.say(answer)
		}
	}
}

// dial is a connection to the server, or to a whole program of this session's own
// where that's what it needs.
func (r *relay) dial() (io.ReadWriteCloser, error) {
	r.mu.Lock()
	own := r.crashed >= crashes
	r.mu.Unlock()
	if own {
		return r.whole()
	}
	server, run, err := dial(r.o)
	if errors.Is(err, errOlder) || errors.Is(err, errNoShare) {
		return r.whole()
	}
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.midway && run == r.run { // else InOut restarted
		r.crashed++
	}
	r.run, r.midway = run, false
	own = r.crashed >= crashes
	r.mu.Unlock()
	if own {
		server.Close()
		return r.whole()
	}
	return server, nil
}

func (r *relay) whole() (io.ReadWriteCloser, error) {
	r.mu.Lock()
	r.wholes++
	r.mu.Unlock()
	return r.o.Whole()
}

// openAnswer is the server's answer to Claude's initialize.
func (r *relay) openAnswer(in *bufio.Reader) ([]byte, error) {
	for {
		line, err := readLine(in)
		if err != nil {
			return nil, err
		}
		var m message
		if json.Unmarshal(line, &m) == nil && m.Method == "" && len(m.ID) > 0 {
			return line, nil
		}
	}
}

// both is a connection some of which has been read already.
type both struct {
	io.ReadWriteCloser
	r *bufio.Reader
}

func (b *both) Read(p []byte) (int, error) { return b.r.Read(p) }

// refusal is why the server wouldn't run the tools for this program.
type refusal string

func (e refusal) Error() string { return string(e) }

// dial asks the server to run this tab's tools, over the connection it gives. run is
// which run of InOut's it is.
func dial(o Options) (server io.ReadWriteCloser, run string, err error) {
	socket := o.Env("INOUT_SOCKET")
	if socket == "" {
		socket = paths.Socket()
	}
	nc, err := net.DialTimeout("unix", socket, dialWait)
	if err != nil {
		return nil, "", err
	}
	ask, _ := json.Marshal(map[string]any{"type": "call", "op": "tools", "caller": o.Env("INOUT_TAB_ID"),
		"args": map[string]string{"folder": o.Folder, "offerWait": o.Env("INOUT_OFFER_WAIT")}})
	nc.SetDeadline(time.Now().Add(AnswerWait))
	var reply struct {
		Type, Error string
		Data        struct{ Run, Key string }
	}
	_, err = nc.Write(append(ask, '\n'))
	if err == nil {
		// Nothing follows the answer until Claude's opening message is sent.
		var line []byte
		if line, err = readLine(bufio.NewReader(nc)); err == nil {
			err = json.Unmarshal(line, &reply)
		}
	}
	switch {
	case err != nil:
	case strings.Contains(reply.Error, "doesn't know the call") || reply.Type != "reply":
		err = errOlder
	case reply.Error == NoShare:
		err = errNoShare
	case reply.Error != "":
		err = refusal(reply.Error)
	}
	if err == nil && reply.Data.Key != "" {
		_, err = io.WriteString(nc, reply.Data.Key) // for what the tools ask before Claude says anything
	}
	if err != nil {
		nc.Close()
		return nil, "", err
	}
	nc.SetDeadline(time.Time{})
	return &keyed{nc, reply.Data.Key}, reply.Data.Run, nil
}

// offline answers request m while there's no server, or while it won't have this
// program, for the reason why.
func offline(m message, why string) []byte {
	switch {
	case m.Method == "ping":
		return encode(m.ID, "result", struct{}{})
	case why != "":
		return failed(m.ID, m.Method == "tools/call", why)
	case m.Method == "tools/call":
		return encode(m.ID, "result", toolSays(noServer, false))
	}
	return failed(m.ID, false, noServer)
}

// failed answers request id with an error: a tool call's in the words Claude reads.
func failed(id json.RawMessage, call bool, why string) []byte {
	if call {
		return encode(id, "result", toolSays(why, true))
	}
	return encode(id, "error", map[string]any{"code": -32603, "message": why})
}

func toolSays(text string, isError bool) any {
	says := map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}}
	if isError {
		says["isError"] = true
	}
	return says
}

func encode(id json.RawMessage, key string, v any) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, key: v})
	return append(b, '\n')
}

// startWhole is the whole `inout mcp`, as if it were a connection.
func startWhole(inout string) (io.ReadWriteCloser, error) {
	cmd := exec.Command(inout, "mcp")
	cmd.Env = append(os.Environ(), WholeEnv+"=1")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &program{Reader: out, WriteCloser: in, cmd: cmd}, nil
}

type program struct {
	io.Reader
	io.WriteCloser
	cmd  *exec.Cmd
	once sync.Once
}

// Close ends its input, which ends it.
func (p *program) Close() error {
	err := p.WriteCloser.Close()
	p.once.Do(func() { go p.cmd.Wait() })
	return err
}
