package server

// This file runs a session's InOut tools for the small program its Claude
// started (internal/toolrelay), which only passes on what each says. Each tool
// still makes a call as `inout mcp` would, by a connection of its own inside the
// server that has the small program at its other end. So every check of who is
// calling is the one every other call goes through, made again for each call.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"syscall"
	"time"

	appclient "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/mcp"
	"github.com/AaronMachin/inout/internal/protocol"
)

// toolsArgs is what the small program says of itself. Sessions keep an older
// build's small program across an install, so what's here can be added to but
// never changed.
type toolsArgs struct {
	Folder    string `json:"folder"`    // where Claude started it
	OfferWait string `json:"offerWait"` // its INOUT_OFFER_WAIT
}

// tools answers m, then runs the caller's tools over what's left of the
// connection until it closes.
func (c *client) tools(m protocol.Message) {
	c.mu.Lock()
	c.watching, c.hasTools = true, true // no window's messages come down it from here
	c.mu.Unlock()
	reply := protocol.Message{Type: protocol.TypeReply, ID: m.ID}
	var a toolsArgs
	pid := peerPID(c.conn)
	from := toolCaller{conn: c.conn, pid: pid, started: startedAt(pid)}
	err := json.Unmarshal(m.Args, &a)
	switch {
	case err != nil:
	case c.srv.toolsStopped.Load(): // looked at once hasTools is set, so stopTools misses none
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
	if err != nil {
		reply.Error = err.Error()
	}
	c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	if sent := c.enc.Send(reply); sent != nil || err != nil {
		return
	}
	dial := func(context.Context) (net.Conn, error) { return c.srv.dialAs(from) }
	env := func(k string) string {
		if k == "INOUT_OFFER_WAIT" {
			return a.OfferWait
		}
		return ""
	}
	via := mcp.Via{Folder: a.Folder, Reachable: func(context.Context) bool { return true },
		Call: func(ctx context.Context, op, tab string, args, out any) error {
			return appclient.CallOver(ctx, dial, op, tab, args, out)
		}}
	if err := mcp.Host(context.Background(), m.Caller, env, via, toolsConn{c.conn}); err != nil {
		log.Printf("server: tab %s's tools: %v", m.Caller, err)
	}
}

// stopTools ends every session's tools, before anything else goes as InOut stops. A
// call under way isn't answered, so the small program says it may have been done,
// and none is answered by a server that has let go of its tabs.
func (s *Server) stopTools() {
	s.toolsStopped.Store(true)
	for _, c := range s.clientsNow() {
		c.mu.Lock()
		has := c.hasTools
		c.mu.Unlock()
		if has {
			c.conn.Close()
		}
	}
}

// toolsConn gives up on a small program that has stopped reading.
type toolsConn struct{ net.Conn }

func (c toolsConn) Write(p []byte) (int, error) {
	c.SetWriteDeadline(time.Now().Add(toolsWriteWait))
	return c.Conn.Write(p)
}

var toolsWriteWait = 30 * time.Second // tests shorten it

// toolCaller is the small program on the other end of conn.
type toolCaller struct {
	conn    net.Conn
	pid     int
	started int64
}

var errToolsGone = errors.New("the program that asked has ended")

// dialAs is a connection to this server from inside it, which counts as coming
// from the program from is. It's refused once that has ended, when its process id
// could be another program's.
func (s *Server) dialAs(from toolCaller) (net.Conn, error) {
	if s.toolsStopped.Load() {
		return nil, errStopping
	}
	if startedAt(from.pid) != from.started {
		return nil, errToolsGone
	}
	mine, its := net.Pipe()
	if !s.addClient(asProgram{Conn: its, of: from.conn}) {
		mine.Close()
		return nil, errStopping
	}
	return mine, nil
}

// asProgram is one end of a pipe whose other end counts as the program on the
// other end of the socket of (see proc.Peer).
type asProgram struct {
	net.Conn
	of net.Conn
}

func (a asProgram) SyscallConn() (syscall.RawConn, error) {
	c, ok := a.of.(syscall.Conn)
	if !ok {
		return nil, errors.New("not a socket")
	}
	return c.SyscallConn()
}
