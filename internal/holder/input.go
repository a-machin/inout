package holder

import (
	"bytes"
	"log"
	"slices"
	"strconv"
	"sync"
	"time"
)

// inputRoom is how many bytes may wait for a program that isn't reading, and
// moveRoom how many may wait for a move of the pointer to join them: old moves
// are no use to anyone, and what's typed after them would wait longer.
const (
	inputRoom = 16 << 20
	moveRoom  = 64 << 10
)

// inputQueue is what waits to be written to the program, over any number of
// servers' connections, so it goes in the order it came.
type inputQueue struct {
	mu     sync.Mutex
	more   sync.Cond
	frames [][]byte
	now    []byte // the one being written
	size   int    // bytes in frames and now
	losing bool   // something typed was dropped, and there isn't room again yet
	paused bool   // a swap is going, which would cut what's being written in half
	closed bool
}

func newInputQueue() *inputQueue {
	q := &inputQueue{}
	q.more.L = &q.mu
	return q
}

// add has p wait its turn. With no room left the moves waiting go first. Then
// what's typed is dropped, up to where there's plenty of room again, as an
// enter that came without its text would run something else. lost is whether p
// is typing that was dropped.
func (q *inputQueue) add(p []byte) (lost bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	q.losing = q.losing && q.size > inputRoom/2
	if isMove(p) {
		if q.losing || q.size+len(p) > moveRoom {
			return false
		}
	} else if q.losing {
		return true
	}
	if q.size+len(p) > inputRoom {
		q.dropMoves()
	}
	if q.size+len(p) > inputRoom {
		log.Print("holder: the program is not reading input, and what's typed is now dropped")
		q.losing = true
		return true
	}
	q.frames = append(q.frames, p)
	q.size += len(p)
	q.more.Signal()
	return false
}

func (q *inputQueue) dropMoves() {
	kept := q.frames[:0]
	for _, p := range q.frames {
		if isMove(p) {
			q.size -= len(p)
		} else {
			kept = append(kept, p)
		}
	}
	clear(q.frames[len(kept):])
	q.frames = kept
}

// next waits for something to write, nil once the queue is closed. done is
// called with it when it's written: until then it still waits.
func (q *inputQueue) next() []byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	for (len(q.frames) == 0 || q.paused) && !q.closed {
		q.more.Wait()
	}
	if q.closed {
		return nil
	}
	p := q.frames[0]
	q.frames[0] = nil
	q.frames = q.frames[1:]
	q.now = p
	return p
}

func (q *inputQueue) done(p []byte) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.size -= len(p)
	q.now = nil
}

func (q *inputQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.more.Broadcast()
}

// pause waits up to d for the program to be given everything typed, and
// reports whether it was. If so, next gives out nothing more until resume.
// Moves of the pointer may still wait, but not one it may have been given the
// start of.
func (q *inputQueue) pause(d time.Duration) bool {
	for deadline := time.Now().Add(d); ; time.Sleep(5 * time.Millisecond) {
		q.mu.Lock()
		waits := q.now != nil || slices.ContainsFunc(q.frames, func(p []byte) bool { return !isMove(p) })
		q.paused = !waits
		q.mu.Unlock()
		if !waits || time.Now().After(deadline) {
			return !waits
		}
	}
}

// resume has next go on after pause, as the swap didn't happen.
func (q *inputQueue) resume() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.paused = false
	q.more.Broadcast()
}

// isMove reports whether p is one mouse report, of a move with or without a
// button held. A server sends each on its own.
func isMove(p []byte) bool {
	const move, wheel = 32, 64
	b := 0
	if rest, ok := bytes.CutPrefix(p, []byte("\x1b[<")); ok {
		button, at, _ := bytes.Cut(rest, []byte(";"))
		if i := bytes.IndexByte(at, 'M'); i < 0 || i != len(at)-1 {
			return false
		}
		b, _ = strconv.Atoi(string(button))
	} else if len(p) == 6 && bytes.HasPrefix(p, []byte("\x1b[M")) {
		b = int(p[3]) - 32
	}
	return b&move != 0 && b&wheel == 0
}
