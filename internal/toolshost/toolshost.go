// Package toolshost is `inout shared-tools`: one program that runs the InOut tools
// of every session, so each session has only a small program of its own
// (internal/toolrelay). InOut's server starts it, and it ends when that does.
//
// It reaches nothing by itself. The server passes it each session: the connection
// to that session's small program, and a line to the server made for that session.
// It makes a call by sending the server one end of a new pair of sockets down the
// session's line, and the server knows whose call it is by the line it came down.
package toolshost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/fdpass"
	"github.com/AaronMachin/inout/internal/mcp"
	"github.com/AaronMachin/inout/internal/toolrelay"
	"github.com/AaronMachin/inout/internal/version"
)

// lostWait is before it takes another after one it had no room for, as the next may find
// none either. writeWait is how long a small program may leave what it's sent unread, and
// lineWait how long the server may take to have a call.
const (
	lostWait  = 50 * time.Millisecond
	writeWait = 30 * time.Second
	lineWait  = 10 * time.Second
)

// Main runs it for the server that started it, which is on the other end of its
// standard input.
func Main() error {
	log.SetFlags(0) // the server's log has the time
	// By default Go lets what has been finished with grow to as much again before
	// it's cleared.
	debug.SetGCPercent(20)
	in, err := net.FileConn(os.Stdin)
	control, ok := in.(*net.UnixConn)
	if err != nil || !ok {
		return errors.New("InOut's server starts this")
	}
	return Serve(control)
}

// Serve says which build it is, then runs the sessions that come over control
// until that closes.
func Serve(control *net.UnixConn) error {
	defer control.Close()
	if _, err := io.WriteString(control, version.Version+"\n"); err != nil {
		return err
	}
	for {
		got, err := fdpass.Receive(control, 2)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if errors.Is(err, fdpass.ErrLost) { // that session has its own tools, and the others go on
			badOnes.add(time.Now(), "unknown", fmt.Errorf("being given a session: %w", err))
			time.Sleep(lostWait)
			continue
		}
		if err != nil {
			return fmt.Errorf("being given a session: %w", err)
		}
		if len(got) == 0 { // the server asks whether it's still answering
			control.SetWriteDeadline(time.Now().Add(lineWait))
			if _, err := control.Write([]byte{0}); err != nil {
				return err
			}
			continue
		}
		line, ok := got[len(got)-1].(*net.UnixConn)
		if !ok || len(got) != 2 {
			for _, c := range got {
				c.Close()
			}
			badOnes.add(time.Now(), "unknown", errors.New("being given a session: it had no line"))
			continue
		}
		go serve(got[0], line)
	}
}

// serve runs one session's tools until its small program or the server ends it.
func serve(small net.Conn, line *net.UnixConn) {
	defer small.Close()
	defer line.Close()
	in := bufio.NewReader(line)
	raw, err := in.ReadBytes('\n')
	var s toolrelay.Session
	if err == nil {
		err = json.Unmarshal(raw, &s)
	}
	if err == nil {
		_, err = line.Write([]byte{0}) // it has both now
	}
	if err != nil {
		log.Printf("tools: being told of a session: %v", err)
		return
	}
	c := &calls{line: line}
	go func() {
		c.acknowledged(in)
		small.Close() // the server has let go of it
	}()
	key := make([]byte, toolrelay.KeyLen) // the server tells the small program to say it
	small.SetReadDeadline(time.Now().Add(writeWait))
	if _, err := io.ReadFull(small, key); err != nil {
		return
	}
	small.SetReadDeadline(time.Time{})
	c.key = string(key)
	env := func(k string) string {
		switch {
		case k == "INOUT_OFFER_WAIT":
			return s.OfferWait
		case k == toolrelay.AgainEnv && s.Again:
			return "1"
		}
		return ""
	}
	via := mcp.Via{Folder: s.Folder, Reachable: func(context.Context) bool { return true },
		Call: func(ctx context.Context, op, tab string, args, out any) error {
			return client.CallOver(ctx, c.dial, op, tab, args, out)
		}}
	if err := mcp.Host(context.Background(), s.Tab, env, via, &patient{Conn: small}); err != nil {
		badOnes.add(time.Now(), s.Tab, err)
	}
}

// badOnes is the sessions that ended with an error, which the log has a line on at most
// once a minute: something that keeps sending what can't be read would fill it.
var badOnes = badEnds{say: func(line string) { log.Print(line) }}

type badEnds struct {
	say func(string)

	mu   sync.Mutex
	last time.Time // when a line was last logged
	more int       // how many there have been since
}

func (b *badEnds) add(now time.Time, tab string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if now.Sub(b.last) < time.Minute {
		b.more++
		return
	}
	line := fmt.Sprintf("tools: tab %s: %v", tab, err)
	if b.more > 0 {
		line += fmt.Sprintf(" (and %d more like it since the last line)", b.more)
	}
	b.last, b.more = now, 0
	b.say(line)
}

// patient gives up on a small program that has stopped reading. While one hasn't read
// what it's sent, nothing more is read from it, or what it asks would pile up here with
// the answers. mostRead at a time is, as many small messages can come at once.
type patient struct {
	net.Conn
	writing sync.Mutex
}

const mostRead = 16 << 10

func (p *patient) Read(b []byte) (int, error) {
	p.writing.Lock()
	p.writing.Unlock()
	return p.Conn.Read(b[:min(len(b), mostRead)])
}

func (p *patient) Write(b []byte) (int, error) {
	p.writing.Lock()
	defer p.writing.Unlock()
	p.SetWriteDeadline(time.Now().Add(writeWait))
	n, err := p.Conn.Write(b)
	if err != nil {
		p.Conn.Close()
	}
	return n, err
}

// calls makes a session's calls, each a connection of its own.
type calls struct {
	key string // the session's, for a call made for no request

	mu    sync.Mutex
	line  *net.UnixConn
	sent  []net.Conn // the server's end of each, until it says it has it
	ended bool
}

// dial is a connection to the server. The key of the request it's for goes first: not
// the one this session is thought to have, as that would be right in a mix-up too.
func (c *calls) dial(ctx context.Context) (net.Conn, error) {
	mine, its, err := fdpass.Pair()
	if err != nil {
		return nil, err
	}
	key, ok := mcp.KeyOf(ctx)
	if !ok {
		key = c.key
	}
	if len(key) != toolrelay.KeyLen {
		key = strings.Repeat("-", toolrelay.KeyLen) // no session's
	}
	if _, err := io.WriteString(mine, key); err != nil {
		mine.Close()
		its.Close()
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	err = net.ErrClosed
	if !c.ended {
		c.line.SetWriteDeadline(time.Now().Add(lineWait))
		err = fdpass.Send(c.line, its)
	}
	if err != nil {
		mine.Close()
		its.Close()
		return nil, err
	}
	c.sent = append(c.sent, its)
	return mine, nil
}

// acknowledged closes this program's copy of each connection it sent once the server
// says it has it, one byte for each, until the line ends.
func (c *calls) acknowledged(in *bufio.Reader) {
	for {
		_, err := in.ReadByte()
		c.mu.Lock()
		if err != nil {
			for _, its := range c.sent {
				its.Close()
			}
			c.sent, c.ended = nil, true
			c.mu.Unlock()
			return
		}
		if len(c.sent) > 0 {
			c.sent[0].Close()
			c.sent = c.sent[1:]
		}
		c.mu.Unlock()
	}
}
