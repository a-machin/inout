package plugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// JSON-RPC error codes. The first five are the standard ones; the rest are
// InOut's own.
const (
	CodeParse          = -32700
	CodeInvalidRequest = -32600
	CodeNoMethod       = -32601
	CodeBadParams      = -32602
	CodeInternal       = -32603
	CodeNotPermitted   = -32001
	CodeNoSuchThing    = -32002
	CodeRefused        = -32003
	CodeTimedOut       = -32004
	CodeNotReady       = -32005
)

// SlowCall is how long a plugin's call may take, its wait behind the plugin's
// other calls included, before it is logged. One still running after five times
// that is logged too, as it may never return. A plugin that says InOut didn't
// answer, with neither line in its log, most likely wasn't reading its
// answers. A variable so tests can shorten it.
var SlowCall = time.Second

// Error is a JSON-RPC error. A handler returns one to choose the code its
// answer carries.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// Handlers is what a Peer calls for what the other side sends it.
type Handlers struct {
	// Request answers one request. A plain error answers CodeInternal.
	Request func(method string, params json.RawMessage) (any, error)
	// Notification takes one notification.
	Notification func(method string, params json.RawMessage)
	// Logf is told about lines and answers that were dropped.
	Logf func(format string, args ...any)
	// Answer, when set, sends the peer's answers to what it was asked,
	// instead of send. It may wait for room: it runs on the worker.
	Answer func(line []byte) error
	// Refuse, when set, is asked about each request and notification as it
	// is read, in line order with answers. A non-nil error refuses it: a
	// request gets that error back, a notification is dropped.
	Refuse func(method string) *Error
}

// Peer is one end of a JSON-RPC 2.0 conversation over lines.
type Peer struct {
	send func(line []byte) error
	h    Handlers

	mu      sync.Mutex
	nextID  int64
	waiting map[int64]chan reply
	order   []int64
	closed  error
	done    chan struct{}

	// Incoming requests and notifications wait here for the worker, so the
	// reader never blocks on a handler. At most qlimit wait: past that the
	// reader waits for room, so a plugin that writes faster than its calls
	// are served is slowed down rather than held in memory without end.
	qmu    sync.Mutex
	qcond  *sync.Cond
	queue  []message
	qlimit int
	qclose bool

	slow time.Duration // SlowCall as it was made, so a test can change it for the next
}

type reply struct {
	result json.RawMessage
	err    error
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`

	refused *Error    // set by Handlers.Refuse when it was read
	at      time.Time // when it was read
}

// NewPeer makes a peer. send is given one JSON object with its newline.
// Close must be called when done: the worker goroutine only exits on Close.
func NewPeer(send func(line []byte) error, h Handlers) *Peer {
	p := &Peer{
		send:    send,
		h:       h,
		waiting: map[int64]chan reply{},
		done:    make(chan struct{}),
		qlimit:  max(QueueLimit, 1),
		slow:    SlowCall,
	}
	p.qcond = sync.NewCond(&p.qmu)
	go p.work()
	return p
}

func (p *Peer) logf(format string, args ...any) {
	if p.h.Logf != nil {
		p.h.Logf(format, args...)
	}
}

// Serve reads lines until EOF or Close. It returns nil for both.
func (p *Peer) Serve(r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, tooLong, err := readLine(br)
		select {
		case <-p.done:
			return nil
		default:
		}
		if tooLong {
			p.logf("plugin line over %d bytes skipped", protocol.MaxLine)
		} else if len(bytes.TrimSpace(line)) > 0 {
			p.handleLine(line)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

// readLine returns one line without its newline. A line over MaxLine is read
// to its newline and dropped (tooLong).
func readLine(br *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		chunk, e := br.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > protocol.MaxLine {
				tooLong = true
				line = nil
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(e, bufio.ErrBufferFull) {
			continue
		}
		if e != nil {
			// A last line with no newline still counts.
			return bytes.TrimRight(line, "\r\n"), tooLong, e
		}
		return bytes.TrimRight(line, "\r\n"), tooLong, nil
	}
}

func (p *Peer) handleLine(line []byte) {
	if bytes.HasPrefix(bytes.TrimLeft(line, " \t"), []byte("[")) {
		// Sent as any other line, never through Answer: the reader mustn't
		// wait for room.
		p.respondVia(p.send, nil, nil, &Error{CodeInvalidRequest, "batches are not supported"})
		return
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		p.logf("plugin line is not JSON: %v", err)
		return
	}
	if m.JSONRPC != "2.0" {
		p.logf("plugin line is not JSON-RPC 2.0")
		return
	}
	switch {
	case m.Method != "":
		if p.h.Refuse != nil {
			m.refused = p.h.Refuse(m.Method)
		}
		m.at = time.Now()
		p.qmu.Lock()
		for len(p.queue) >= p.qlimit && !p.qclose {
			p.qcond.Wait()
		}
		if !p.qclose {
			p.queue = append(p.queue, m)
		}
		p.qmu.Unlock()
		p.qcond.Broadcast()
	case len(m.ID) > 0 && (m.Result != nil || m.Error != nil):
		p.answer(m)
	default:
		p.logf("plugin line is neither a request nor an answer")
	}
}

func (p *Peer) answer(m message) {
	var id int64
	if err := json.Unmarshal(m.ID, &id); err != nil {
		p.logf("answer with id %s dropped: not one of ours", m.ID)
		return
	}
	p.mu.Lock()
	ch, ok := p.waiting[id]
	if ok {
		delete(p.waiting, id)
		p.dropOrder(id)
	}
	p.mu.Unlock()
	if !ok {
		p.logf("answer to call %d dropped: nobody is waiting", id)
		return
	}
	if m.Error != nil {
		ch <- reply{err: m.Error}
		return
	}
	ch <- reply{result: m.Result}
}

func (p *Peer) dropOrder(id int64) {
	for i, o := range p.order {
		if o == id {
			p.order = append(p.order[:i], p.order[i+1:]...)
			return
		}
	}
}

// work handles requests and notifications one at a time, in arrival order.
func (p *Peer) work() {
	for {
		p.qmu.Lock()
		for len(p.queue) == 0 && !p.qclose {
			p.qcond.Wait()
		}
		if p.qclose {
			p.qmu.Unlock()
			return
		}
		m := p.queue[0]
		p.queue = p.queue[1:]
		p.qmu.Unlock()
		p.qcond.Broadcast() // the reader may be waiting for room
		p.dispatch(m)
	}
}

func (p *Peer) dispatch(m message) {
	if m.refused != nil {
		if len(m.ID) == 0 {
			p.logf("plugin notification %s dropped: %s", m.Method, m.refused.Message)
			return
		}
		p.respond(m.ID, nil, m.refused)
		return
	}
	if len(m.ID) == 0 {
		if p.h.Notification != nil {
			p.h.Notification(m.Method, m.Params)
		}
		return
	}
	if p.h.Request == nil {
		p.respond(m.ID, nil, &Error{CodeNoMethod, "no such method: " + m.Method})
		return
	}
	began := time.Now()
	running := time.AfterFunc(5*p.slow, func() {
		p.logf("%s is still running after %v", m.Method, time.Since(began).Round(time.Millisecond))
	})
	res, err := p.h.Request(m.Method, m.Params)
	running.Stop()
	if time.Since(m.at) >= p.slow {
		p.logf("%s took %v, after waiting %v behind other calls", m.Method, time.Since(began).Round(time.Millisecond), began.Sub(m.at).Round(time.Millisecond))
	}
	p.respond(m.ID, res, err)
}

// respond answers a request, through Handlers.Answer when it is set.
func (p *Peer) respond(id json.RawMessage, res any, err error) {
	send := p.send
	if p.h.Answer != nil {
		send = p.h.Answer
	}
	p.respondVia(send, id, res, err)
}

func (p *Peer) respondVia(send func([]byte) error, id json.RawMessage, res any, err error) {
	out := map[string]any{"jsonrpc": "2.0"}
	if len(id) == 0 {
		out["id"] = nil
	} else {
		out["id"] = id
	}
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			e = &Error{CodeInternal, err.Error()}
		}
		out["error"] = e
	} else {
		out["result"] = res
	}
	b, merr := json.Marshal(out)
	if merr != nil {
		b, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": out["id"],
			"error": &Error{CodeInternal, "answer could not be encoded: " + merr.Error()}})
	}
	if serr := send(append(b, '\n')); serr != nil {
		p.logf("answer not sent: %v", serr)
	}
}

// Call sends a request and waits for its answer.
func (p *Peer) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return p.CallID(ctx, method, params, nil)
}

// CallID is Call that tells onSent the id it assigned, before the request is
// sent, so the caller can record which call owns the id before any answer
// can arrive. onSent runs on the calling goroutine and must not call the peer.
func (p *Peer) CallID(ctx context.Context, method string, params any, onSent func(id int64)) (json.RawMessage, error) {
	wait, err := p.Begin(method, params, onSent)
	if err != nil {
		return nil, err
	}
	return wait(ctx)
}

// Begin sends a request and returns at once with a wait that gives its
// answer, so a caller can send it in order with other messages and wait
// elsewhere. onSent is as for CallID. wait must be called once: it is what
// forgets the request when ctx ends first.
func (p *Peer) Begin(method string, params any, onSent func(id int64)) (wait func(ctx context.Context) (json.RawMessage, error), err error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("encode params: %w", err)
	}
	if params == nil {
		body = nil
	}
	ch := make(chan reply, 1)
	p.mu.Lock()
	if p.closed != nil {
		why := p.closed
		p.mu.Unlock()
		return nil, why
	}
	p.nextID++
	id := p.nextID
	p.waiting[id] = ch
	p.order = append(p.order, id)
	p.mu.Unlock()

	if onSent != nil {
		onSent(id)
	}
	line, err := json.Marshal(message{JSONRPC: "2.0", ID: json.RawMessage(fmt.Sprint(id)), Method: method, Params: body})
	if err == nil {
		err = p.send(append(line, '\n'))
	}
	if err != nil {
		p.forget(id)
		return nil, err
	}
	return func(ctx context.Context) (json.RawMessage, error) {
		select {
		case r := <-ch:
			return r.result, r.err
		case <-ctx.Done():
			p.forget(id)
			select { // an answer that landed as we gave up still counts
			case r := <-ch:
				return r.result, r.err
			default:
			}
			return nil, &Error{CodeTimedOut, method + ": " + ctx.Err().Error()}
		}
	}, nil
}

func (p *Peer) forget(id int64) {
	p.mu.Lock()
	delete(p.waiting, id)
	p.dropOrder(id)
	p.mu.Unlock()
}

// Notify sends a notification.
func (p *Peer) Notify(method string, params any) error {
	p.mu.Lock()
	why := p.closed
	p.mu.Unlock()
	if why != nil {
		return why
	}
	m := message{JSONRPC: "2.0", Method: method}
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("encode params: %w", err)
		}
		m.Params = b
	}
	line, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return p.send(append(line, '\n'))
}

// Close fails every waiting Call with why and stops the peer.
func (p *Peer) Close(why error) {
	if why == nil {
		why = errors.New("peer closed")
	}
	p.mu.Lock()
	if p.closed != nil {
		p.mu.Unlock()
		return
	}
	p.closed = why
	waiting := p.waiting
	p.waiting = map[int64]chan reply{}
	p.order = nil
	close(p.done)
	p.mu.Unlock()
	for _, ch := range waiting {
		ch <- reply{err: why}
	}
	p.qmu.Lock()
	p.qclose = true
	p.queue = nil
	p.qmu.Unlock()
	p.qcond.Broadcast()
}

// Pending lists the ids of this peer's own calls still unanswered, oldest first.
func (p *Peer) Pending() []int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int64(nil), p.order...)
}
