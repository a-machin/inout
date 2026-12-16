package links

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"
)

// maxLine is the longest line the host may send (protocol.MaxLine).
const maxLine = 16 << 20

// callWait is how long a call to the host waits for its answer.
const callWait = 5 * time.Second

// initialized is the notification handle is given, as if from InOut, once
// initialize has been answered and InOut will take calls.
// Its name has a space, so no method of InOut's can have it.
const initialized = "links initialized"

// codeNoMethod is JSON-RPC's "no such method".
const codeNoMethod = -32601

// message is one JSON-RPC line, whichever kind it is.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError is a JSON-RPC error object. It is also what a failed call to
// the host returns.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

func errNoMethod(method string) error {
	return &rpcError{Code: codeNoMethod, Message: "no method " + method}
}

// client is the built-in's end of the pipe to InOut. Answers go to the
// calls waiting for them. The host's requests are answered by answer on
// the reading loop, so it must not wait on the host. Notifications go to
// handle one after another, on a goroutine of their own, so handling one
// can call the host without holding up the reading.
type client struct {
	out    io.Writer
	answer func(method string, params json.RawMessage) (any, error)
	jobs   *queue

	wmu sync.Mutex

	mu      sync.Mutex
	closed  chan struct{} // closed when the input ends, so no call waits for an answer that can't come
	next    int64
	pending map[int64]chan message
}

func newClient(out io.Writer, handle func(method string, params json.RawMessage), answer func(method string, params json.RawMessage) (any, error)) *client {
	c := &client{out: out, answer: answer, jobs: newQueue(), closed: make(chan struct{}), pending: map[int64]chan message{}}
	go c.jobs.work(handle)
	return c
}

func (c *client) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.out.Write(append(b, '\n'))
	return err
}

// call sends a request and waits for its answer, decoding the result into
// result unless that is nil.
func (c *client) call(method string, params, result any) error {
	c.mu.Lock()
	c.next++
	id := c.next
	ch := make(chan message, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	if err := c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return m.Error
		}
		if result != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	case <-c.closed:
		return fmt.Errorf("%s: InOut has gone", method)
	case <-time.After(callWait):
		return fmt.Errorf("%s: InOut didn't answer", method)
	}
}

// notify sends a notification, which has no answer.
func (c *client) notify(method string, params any) {
	c.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// read reads lines until the input ends or shutdown has been answered:
// answers go to the calls waiting for them, requests to answer,
// notifications to the queue. A line that isn't JSON-RPC is skipped. The
// queue then finishes what it has (any call it makes failing straight
// away), and read returns after that.
func (c *client) read(in io.Reader) error {
	defer c.jobs.wait()
	defer c.jobs.close()
	defer close(c.closed)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for sc.Scan() {
		var m message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue
		}
		switch {
		case m.Method == "":
			var id int64
			if json.Unmarshal(m.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case len(m.ID) > 0:
			res, err := c.answer(m.Method, m.Params)
			if err != nil {
				e, ok := err.(*rpcError)
				if !ok {
					e = &rpcError{Code: -32603, Message: err.Error()}
				}
				c.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": e})
			} else {
				c.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res})
			}
			if m.Method == "shutdown" {
				return nil
			}
			if m.Method == "initialize" && err == nil {
				// InOut takes calls now, so the built-in can start.
				c.jobs.push(job{method: initialized})
			}
		default:
			c.jobs.push(job{m.Method, m.Params})
		}
	}
	return sc.Err()
}

// job is a notification waiting to be handled.
type job struct {
	method string
	params json.RawMessage
}

// queue hands notifications to a handler in the order they came, with no
// limit on how many wait, so the reading loop never waits on the handler.
type queue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	jobs   []job
	closed bool
	done   chan struct{}
}

func newQueue() *queue {
	q := &queue{done: make(chan struct{})}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue) push(j job) {
	q.mu.Lock()
	q.jobs = append(q.jobs, j)
	q.mu.Unlock()
	q.cond.Signal()
}

// waiting says whether a job waiting to be handled is one match says yes to.
func (q *queue) waiting(match func(job) bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.ContainsFunc(q.jobs, match)
}

func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.cond.Broadcast()
}

// wait waits for work to finish, once the queue is closed.
func (q *queue) wait() { <-q.done }

// work handles jobs until the queue is closed and empty.
func (q *queue) work(handle func(method string, params json.RawMessage)) {
	defer close(q.done)
	for {
		q.mu.Lock()
		for len(q.jobs) == 0 && !q.closed {
			q.cond.Wait()
		}
		if len(q.jobs) == 0 {
			q.mu.Unlock()
			return
		}
		j := q.jobs[0]
		q.jobs = q.jobs[1:]
		q.mu.Unlock()
		handle(j.method, j.params)
	}
}
