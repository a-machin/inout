package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"log"
	"math/rand/v2"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// This file is the way InOut's mod in a Claude listens for deliveries without a
// process of its own: it holds open one HTTP request,
//
//	GET /deliveries?tab=<tab>&session=<session>
//
// on streamSocket, and reads a line of JSON for each thing said. The first is
// {"watching":true}, then {"id","plugin","text"} for each delivery, and last
// {"end":<why>}, one of the ends below. A stream that stops without one is InOut
// going away. It's a watcher that claims, like `inout deliveries watch --claims`,
// which the mod runs instead when it can't have a stream.
const (
	endRenew      = "renew"       // open another now
	endReplaced   = "replaced"    // a newer watcher has the tab: open no other
	endNotCurrent = "not current" // the session isn't the one in the tab: try again later
	endRefused    = "refused"     // it can't have a stream
)

// Claude Code ends a stream after ten minutes or 4 MB, whatever is on its way, so
// each is ended here first. They end at different times, or every session that was
// open as InOut started would open its next at the same moment, for good.
var (
	streamFor     = 8 * time.Minute
	streamSpread  = time.Minute
	streamMost    = 2 << 20
	streamPlace   = 10 * time.Second // how long the place of one told to renew is kept
	streamRequest = 5 * time.Second  // how long a request may take to come
	streamWrite   = 5 * time.Second
	streamLeft    = 10 * time.Millisecond  // to find out whether a request was given up on
	streamAgain   = 200 * time.Millisecond // after a connection couldn't be taken
)

// streamSocket is where streams are opened, beside the server's own socket.
func streamSocket(socket string) string { return socket + ".http" }

// listenForStreams opens the socket streams come to. Without one, sessions run
// `inout deliveries watch`.
func (s *Server) listenForStreams(socket string) net.Listener {
	ln, err := listen(streamSocket(socket))
	if err == nil {
		err = os.Chmod(streamSocket(socket), 0o600)
	}
	if err != nil {
		log.Printf("server: Claude sessions can't stream what's sent to them, so each runs a process for it: %v", err)
		if ln != nil {
			ln.Close()
		}
		return nil
	}
	s.wg.Add(1)
	go s.acceptStreams(ln)
	return ln
}

func (s *Server) acceptStreams(ln net.Listener) {
	defer s.wg.Done()
	for {
		conn, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // too many files open, say, which passes
			select {
			case <-time.After(streamAgain):
				continue
			case <-s.done:
				return
			}
		}
		if !s.begin() {
			conn.Close()
			return
		}
		s.mu.Lock()
		s.nextID++
		order := s.nextID
		s.mu.Unlock()
		go func() { defer s.wg.Done(); s.serveStream(conn, order) }()
	}
}

// stream is one request for deliveries. What it's sent is queued, as feed sends
// it with every watcher's lock held and Claude Code may be slow to read.
type stream struct {
	mu    sync.Mutex
	lines [][]byte
	size  int    // of all it has been sent
	ended string // which end it has been given: nothing is queued after that
	wake  chan struct{}
}

// serveStream answers the one request made on conn, for as long as it's open.
// order is when it came (see watcher).
func (s *Server) serveStream(conn net.Conn, order int) {
	defer conn.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-s.done:
			conn.Close()
		case <-stop:
		}
	}()
	conn.SetReadDeadline(time.Now().Add(streamRequest))
	in := bufio.NewReaderSize(conn, 4<<10)
	caller, session, ok := readRequest(in)
	if !ok {
		writeTo(conn, []byte("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
		return
	}
	conn.SetReadDeadline(time.Time{})
	if err := writeTo(conn, []byte("HTTP/1.1 200 OK\r\nContent-Type: application/x-ndjson\r\nCache-Control: no-store\r\nConnection: close\r\n\r\n")); err != nil {
		return
	}
	st := &stream{wake: make(chan struct{}, 1)}
	if err := s.streamsTo(conn, caller); err != nil {
		st.end(endRefused, err.Error())
		st.writeAll(conn)
		return
	}
	tab, err := s.watchedTab(caller, session)
	if err != nil {
		st.closeWith(protocol.Message{Type: protocol.TypeError, Text: err.Error()})
		st.writeAll(conn)
		return
	}
	// One the mod gave up on while it was on its way here is left alone: the
	// mod has another watcher by now, which this would put out.
	conn.SetReadDeadline(time.Now().Add(streamLeft))
	if _, err := in.Peek(1); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		return
	}
	conn.SetReadDeadline(time.Time{})
	st.write(map[string]any{"watching": true})
	w := &watcher{caller: caller, session: session, claims: true, order: order, c: st}
	s.register(tab, w)
	renew := time.AfterFunc(streamFor+rand.N(streamSpread), func() { st.end(endRenew, "") })
	defer renew.Stop()

	gone := make(chan struct{})
	go func() { // nothing more is asked on it, so this ends when it closes
		defer close(gone)
		for {
			if _, err := in.ReadByte(); err != nil {
				return
			}
		}
	}()
	for open := true; open; {
		select {
		case <-gone:
			s.unwatch(tab, w)
			return
		case <-st.wake:
			var err error
			if open, err = st.writeAll(conn); err != nil { // its mod opens another
				s.unwatch(tab, w)
				return
			}
		}
	}
	if st.end("", "") != endRenew {
		s.unwatch(tab, w)
		return
	}
	// Its place is kept for the next: given up now, a hook in between would
	// take what is meant to go in as a prompt.
	time.AfterFunc(streamPlace, func() {
		if s.begin() {
			defer s.wg.Done()
			s.unwatch(tab, w)
		}
	})
}

// readRequest reads the request at in and gives the tab and session it's for.
func readRequest(in *bufio.Reader) (tab, session string, ok bool) {
	line, err := in.ReadSlice('\n')
	if err != nil {
		return "", "", false
	}
	parts := strings.Fields(string(line))
	for len(strings.TrimSpace(string(line))) > 0 { // its headers say nothing it needs
		if line, err = in.ReadSlice('\n'); err != nil {
			return "", "", false
		}
	}
	if len(parts) != 3 || parts[0] != "GET" {
		return "", "", false
	}
	u, err := url.ParseRequestURI(parts[1])
	if err != nil || u.Path != "/deliveries" {
		return "", "", false
	}
	q := u.Query()
	return q.Get("tab"), q.Get("session"), true
}

// send writes a delivery. It's what feed sends to any watcher.
func (st *stream) send(m protocol.Message) {
	if m.Type == typeDelivery {
		st.write(m.Data)
	}
}

// closeWith ends the stream as m, an error a watcher is closed with, says.
func (st *stream) closeWith(m protocol.Message) {
	switch {
	case m.Text == watchReplaced:
		st.end(endReplaced, "")
	case strings.HasPrefix(m.Text, watchNotCurrent):
		st.end(endNotCurrent, "")
	default:
		st.end(endRefused, m.Text)
	}
}

// write queues v as a line. One that would take the stream past what Claude Code
// reads of it ends it instead: v is then sent on the next.
func (st *stream) write(v any) {
	line, err := json.Marshal(v)
	if err != nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case st.ended != "":
	case st.size > 0 && st.size+len(line) > streamMost:
		st.endLocked(endRenew, "")
	default:
		st.queueLocked(line)
	}
}

// end ends the stream with end, saying why, unless it has ended or end is "", and
// gives the end it has.
func (st *stream) end(end, why string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ended == "" && end != "" {
		st.endLocked(end, why)
	}
	return st.ended
}

func (st *stream) endLocked(end, why string) {
	line, _ := json.Marshal(struct {
		End string `json:"end"`
		Why string `json:"why,omitempty"`
	}{end, why})
	st.queueLocked(line)
	st.ended = end
}

func (st *stream) queueLocked(line []byte) {
	st.lines = append(st.lines, append(line, '\n'))
	st.size += len(line) + 1
	select {
	case st.wake <- struct{}{}:
	default:
	}
}

// writeAll writes what is queued to conn. open says more may come.
func (st *stream) writeAll(conn net.Conn) (open bool, err error) {
	for {
		st.mu.Lock()
		lines := st.lines
		st.lines = nil
		open = st.ended == ""
		st.mu.Unlock()
		if len(lines) == 0 {
			return open, nil
		}
		for _, line := range lines {
			if err := writeTo(conn, line); err != nil {
				return false, err
			}
		}
	}
}

func writeTo(conn net.Conn, b []byte) error {
	conn.SetWriteDeadline(time.Now().Add(streamWrite))
	_, err := conn.Write(b)
	return err
}

// streamsTo is why what is on the other end of conn can't have tab's deliveries,
// nil when it can: the same check as for a call.
func (s *Server) streamsTo(conn net.Conn, tab string) error {
	if s.mayStream != nil {
		return s.mayStream(conn, tab)
	}
	return s.notItsTab(protocol.Message{Op: "deliveries-watch", Caller: tab}, conn)
}
