package server

// This file gives a session its InOut tools. Its Claude starts a small program
// (internal/toolrelay), which only passes on what each says, and the tools run in
// one program for every session (internal/toolshost), which this server starts and
// gives each session's connection to. A tool's call comes back down a line made for
// that session, and counts as coming from the small program, which is what every
// check of who is calling looks at, again for each call. So the program that runs
// the tools is never asked, or believed, on whose call one is. Were it to mix two
// sessions up, a key that comes with each request, and goes back with its answer, has
// both ends refuse (toolrelay's key.go).

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net"
	"slices"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/fdpass"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/toolrelay"
)

// toolsArgs is what the small program says of itself. Sessions keep an older
// build's small program across an install, so what's here can be added to but
// never changed.
type toolsArgs struct {
	Folder    string `json:"folder"`    // where Claude started it
	OfferWait string `json:"offerWait"` // its INOUT_OFFER_WAIT
	Again     bool   `json:"again"`     // its Claude has had its opening answer, from a connection before
}

// toolsAnswer tells it which run of the server this is, so it knows a restart from
// the shared program ending.
type toolsAnswer struct {
	Run string `json:"run"`
	Key string `json:"key"` // see toolrelay's key.go; the shared program isn't told it
}

// tools answers m, then takes the calls of the caller's tools until its connection
// closes.
func (c *client) tools(m protocol.Message) {
	c.mu.Lock()
	c.watching = true
	c.mu.Unlock()
	c.srv.isSession(c)
	reply := protocol.Message{Type: protocol.TypeReply, ID: m.ID}
	var a toolsArgs
	pid := peerPID(c.conn)
	from := toolCaller{conn: c.conn, pid: pid, started: startedAt(pid), key: rand.Text()}
	err := json.Unmarshal(m.Args, &a)
	switch {
	case err != nil:
	case c.srv.toolsStopped.Load(): // looked at once it's in sessions, so stopTools misses none
		err = errStopping
	case m.Caller == "" || a.Folder == "":
		err = errors.New("tools needs a tab and a folder")
	case c.srv.tabs.Get(m.Caller) == nil && !c.srv.tabs.isReturning(m.Caller):
		err = errors.New("no open tab has the id " + m.Caller)
	case from.started == 0:
		err = errors.New("InOut can't see which program this came from")
	default:
		err = c.srv.notItsTab(m, c.conn)
	}
	var line *net.UnixConn
	var by *sharedProgram
	if err == nil && !c.srv.shared.enter(m.Caller) {
		err = errNoShare
	} else if err == nil {
		defer c.srv.shared.leave(m.Caller)
		line, by, err = c.srv.shared.take(c.conn, toolrelay.Session{Tab: m.Caller, Folder: a.Folder, OfferWait: a.OfferWait, Again: a.Again})
	}
	if err != nil {
		reply.Error = err.Error()
	} else {
		defer hangUp(c.conn)
		defer line.Close()
		c.srv.toolKeys.Store(from.key, c.conn)
		defer c.srv.toolKeys.Delete(from.key)
		reply.Data, _ = json.Marshal(toolsAnswer{Run: c.srv.thisRun, Key: from.key})
	}
	c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	if sent := c.enc.Send(reply); sent == nil && err == nil {
		c.srv.callsDown(line, from, func() { by.mixedUp(m.Caller) })
	}
}

// isSession takes c out of the connections that can be windows, where it would be
// counted as one, and gone through at every change to a tab, for as long as the
// session lasts.
func (s *Server) isSession(c *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.clients, c)
	s.sessions[c] = true
}

// stopTools ends every session's tools, and the program that runs them, before
// anything else goes as InOut stops. A call under way isn't answered, so the small
// program says it may have been done, and none is answered by a server that has let
// go of its tabs.
func (s *Server) stopTools() {
	s.toolsStopped.Store(true)
	s.hangUpSessions()
	s.shared.end()
}

// shareToolsChanged is the user having turned shareTools on or off. Off, each session
// is hung up as well, and its small program is told to have its own when it's back.
func (s *Server) shareToolsChanged(on bool) {
	s.shared.changed(on)
	if !on {
		s.hangUpSessions()
	}
}

func (s *Server) hangUpSessions() {
	s.mu.Lock()
	sessions := slices.Collect(maps.Keys(s.sessions))
	s.mu.Unlock()
	for _, c := range sessions {
		hangUp(c.conn)
	}
}

// hangUp ends a connection that another program may have a copy of.
func hangUp(conn net.Conn) {
	if c, ok := conn.(*net.UnixConn); ok {
		c.CloseRead()
		c.CloseWrite()
	}
	conn.Close()
}

// toolCaller is the small program on the other end of conn.
type toolCaller struct {
	conn    net.Conn
	pid     int
	started int64
	key     string // what each of its calls comes with
}

// callsDown takes the calls of from's tools, each a connection sent down line, until
// that closes. One without from's key isn't done, and ends it. mixedUp is told when that
// key is another session's, which is hung up too, so that both get new ones: any other
// is only what this session sent by itself, which is to end no other's tools.
func (s *Server) callsDown(line *net.UnixConn, from toolCaller, mixedUp func()) {
	defer line.Close()
	for {
		got, err := fdpass.Receive(line, 1)
		if err != nil || len(got) != 1 {
			return
		}
		line.SetWriteDeadline(time.Now().Add(time.Second))
		if _, err := line.Write([]byte{0}); err != nil { // it can close its copy
			got[0].Close()
			return
		}
		if key := keyOfCall(got[0]); from.key == "" || subtle.ConstantTimeCompare(key, []byte(from.key)) != 1 {
			its, others := s.toolKeys.Load(string(key))
			if others {
				hangUp(its.(net.Conn))
				log.Print("server: a call came down one session's line with another's key, so it wasn't done")
				mixedUp()
			}
			refuseCall(got[0], others)
			return
		}
		if !s.takeCall(got[0], from) {
			return
		}
	}
}

// keyOfCall is the key of the request that the call on conn is for. The shared program
// writes it before it sends conn, so it's there to read.
func keyOfCall(conn net.Conn) []byte {
	key := make([]byte, toolrelay.KeyLen)
	conn.SetReadDeadline(time.Now().Add(time.Second))
	defer conn.SetReadDeadline(time.Time{})
	io.ReadFull(conn, key) // one that's cut short is no session's
	return key
}

// refuseCall answers the call on conn, and reads what there is of it so the answer isn't
// lost to a reset. That one isn't done, but a tool can make several, and those before it
// may have been.
func refuseCall(conn net.Conn, mixedUp bool) {
	why := "This didn't come with this session's key. It may or may not have been done, so check before doing it again."
	if mixedUp {
		why = "InOut's tools mixed this session up with another, and are being started again. This may or may not have been done, so check before doing it again."
	}
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	protocol.NewEncoder(conn).Send(protocol.Message{Type: protocol.TypeReply, Error: why})
	go func() { defer conn.Close(); bufio.NewReader(conn).ReadBytes('\n') }()
}

// takeCall serves a connection as one from the program from is, and reports whether
// it did. It's refused once that has ended, when its process id could be another
// program's.
func (s *Server) takeCall(conn net.Conn, from toolCaller) bool {
	if s.toolsStopped.Load() || !stillRuns(from.pid, from.started) {
		conn.Close()
		return false
	}
	return s.addClient(asProgram{Conn: conn, of: from.conn, pid: from.pid, started: from.started})
}

// asProgram is a connection whose other end counts as the program on the other end
// of the socket of (see proc.Peer).
type asProgram struct {
	net.Conn
	of      net.Conn
	pid     int
	started int64
}

// gone is whether that program has ended. On Linux its socket goes on naming it, when
// its process id could be another's.
func (a asProgram) gone() bool { return a.pid != 0 && !stillRuns(a.pid, a.started) }

func (a asProgram) SyscallConn() (syscall.RawConn, error) {
	c, ok := a.of.(syscall.Conn)
	if !ok {
		return nil, errors.New("not a socket")
	}
	return c.SyscallConn()
}
