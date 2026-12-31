package decisions

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"
)

// maxLine is the longest line the host may send (protocol.MaxLine).
const maxLine = 16 << 20

// callWait is how long a call to the host waits for its answer.
const callWait = 5 * time.Second

// message is one JSON-RPC line, whichever kind it is.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError is a JSON-RPC error object. It is also what a failed call to the
// host returns.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

// peer is this plugin's end of the pipe to InOut: it writes lines, matches
// answers to the requests that wait for them, and hands everything else to
// the loop's handler.
type peer struct {
	out io.Writer

	wmu sync.Mutex

	mu      sync.Mutex
	closed  chan struct{} // closed when the input ends, so no call waits for an answer that cannot come
	next    int64
	pending map[int64]chan message
}

func newPeer(out io.Writer) *peer {
	return &peer{out: out, pending: map[int64]chan message{}, closed: make(chan struct{})}
}

func (p *peer) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.wmu.Lock()
	defer p.wmu.Unlock()
	_, err = p.out.Write(append(b, '\n'))
	return err
}

// call sends a request and waits for its answer, decoding the result into
// result unless that is nil.
func (p *peer) call(method string, params, result any) error {
	p.mu.Lock()
	p.next++
	id := p.next
	ch := make(chan message, 1)
	p.pending[id] = ch
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()
	err := p.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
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
	case <-p.closed:
		return fmt.Errorf("%s: InOut has gone", method)
	case <-time.After(callWait):
		return fmt.Errorf("%s: InOut didn't answer", method)
	}
}

// reply answers a request of the host's.
func (p *peer) reply(id json.RawMessage, result any) {
	p.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// replyError answers a request of the host's with an error.
func (p *peer) replyError(id json.RawMessage, code int, text string) {
	p.write(map[string]any{"jsonrpc": "2.0", "id": id, "error": rpcError{Code: code, Message: text}})
}

// read reads lines until the input ends, giving answers to waiting calls and
// everything else to handle. A line that isn't JSON-RPC is skipped.
func (p *peer) read(in io.Reader, handle func(message)) error {
	defer close(p.closed)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for sc.Scan() {
		var m message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue
		}
		if m.Method == "" {
			var id int64
			if json.Unmarshal(m.ID, &id) != nil {
				continue
			}
			p.mu.Lock()
			ch := p.pending[id]
			p.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		handle(m)
	}
	return sc.Err()
}
