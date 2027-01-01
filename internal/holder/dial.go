package holder

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// HelloInfo is what a holder says when a server connects.
type HelloInfo struct {
	Version int       `json:"version"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
	// Wrapped is true when the replay that follows is not the program's whole
	// output: the ring has dropped its oldest bytes. Nil means the holder
	// didn't say, which a server must treat as wrapped.
	Wrapped *bool `json:"wrapped,omitempty"`
	// Cols and Rows are the pty's size when the server connected, so the
	// server can rebuild the screen at the size the program drew for. Zero
	// means the holder didn't say.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
	// Widths is how wide the pty was as the output in the replay was read, in
	// order. A program that goes back up over what it drew counts rows at the
	// width it had then. What comes before the first isn't known, and a
	// holder from before this sends none.
	Widths []Width `json:"widths,omitempty"`
	// Build is the holder's inout build (its version string). A holder
	// from before reloading existed sends none, and can't swap itself for
	// a newer build: Reexec means nothing to it.
	Build string `json:"build,omitempty"`
	// Drafts says the program is a claude whose editor is InOut's script, so
	// what's typed in its box can be read (see draftedit).
	Drafts bool `json:"drafts,omitempty"`
	// StartedBy is the inout build that started the program, which stays the
	// same when the holder swaps itself for a newer one: what the program
	// started, such as Claude's inout mcp, is that build's. None from a build
	// that didn't keep it.
	StartedBy string `json:"startedBy,omitempty"`
}

// Width says the pty was Cols wide from byte At of the output on.
type Width struct {
	At   int64 `json:"at"`
	Cols int   `json:"cols"`
}

// Frame is one message from the holder.
type Frame struct {
	Type    byte
	Payload []byte
}

// Conn is the server side of a connection to a holder.
type Conn struct {
	conn   net.Conn
	hello  HelloInfo
	frames chan Frame
	done   chan struct{}
	wmu    sync.Mutex
	once   sync.Once
}

// ErrOtherVersion is a holder that speaks a version of the protocol this build
// doesn't know, so it can't be spoken to however long it's given.
var ErrOtherVersion = errors.New("the holder speaks another version of the protocol")

// Dial connects to the holder at socket and reads its Hello, for which it has 5
// seconds.
func Dial(socket string) (*Conn, error) {
	nc, err := net.Dial("unix", socket)
	if err != nil {
		return nil, err
	}
	nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	return greeted(nc)
}

// Wait is Dial for a holder that's slow: it gives it as long as it takes, until
// stop is closed. It waits on the one connection, as each that a stuck holder
// hasn't taken stays in its queue, and macOS refuses more once that's full, as
// it does when nothing listens. The connection ends when the holder does.
func Wait(socket string, stop <-chan struct{}) (*Conn, error) {
	nc, err := net.Dial("unix", socket)
	if err != nil {
		return nil, err
	}
	over := make(chan struct{})
	defer close(over)
	go func() {
		select {
		case <-stop:
			nc.SetReadDeadline(time.Unix(1, 0)) // ends the wait
		case <-over:
		}
	}()
	return greeted(nc)
}

// greeted is the connection nc once its holder has said Hello. It closes nc when
// that goes wrong.
func greeted(nc net.Conn) (*Conn, error) {
	t, p, err := ReadFrame(nc)
	if err == nil && t != Hello {
		err = fmt.Errorf("holder sent frame type %d before Hello", t)
	}
	c := &Conn{conn: nc, frames: make(chan Frame, 16), done: make(chan struct{})}
	if err == nil {
		err = json.Unmarshal(p, &c.hello)
	}
	if err == nil && c.hello.Version != WireVersion {
		err = fmt.Errorf("%w: %d, and this build knows %d", ErrOtherVersion, c.hello.Version, WireVersion)
	}
	if err != nil {
		nc.Close()
		return nil, err
	}
	nc.SetReadDeadline(time.Time{})
	go c.read()
	return c, nil
}

func (c *Conn) read() {
	defer close(c.frames)
	for {
		t, p, err := ReadFrame(c.conn)
		if err != nil {
			return
		}
		select {
		case c.frames <- Frame{t, p}:
		case <-c.done:
			return
		}
	}
}

func (c *Conn) Hello() HelloInfo { return c.hello }

// Frames delivers frames after Hello; it closes when the connection ends.
func (c *Conn) Frames() <-chan Frame { return c.frames }

func (c *Conn) Send(t byte, p []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return WriteFrame(c.conn, t, p)
}

func (c *Conn) Close() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
	})
}
