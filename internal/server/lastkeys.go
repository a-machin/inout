package server

import (
	"log"
	"time"
)

// A server that restarts takes the last keys its windows have sent before it
// lets go of the tabs they're for: nothing else would pass them on.

// lastKeysWait is how long a restarting server waits for its windows to stop
// sending. A window closes its end as soon as it sees the server's, so it's
// only this long for one that's stuck or from an older build.
const lastKeysWait = time.Second

// lastQueuesWait is the least time what's queued for the tabs has to be
// passed on, when the windows took all of lastKeysWait.
const lastQueuesWait = 200 * time.Millisecond

// lastWriteWait is how long the last key passed to a tab has to be on its way
// to the tab's program. A Term hands it to a goroutine that writes it, and
// doesn't say when that's done.
const lastWriteWait = 20 * time.Millisecond

// takeLastKeys has every window see the server's end of its connection
// close, reads what each had sent until it closes its own, and waits for
// that to reach the tabs. The windows stay the server's clients until close
// drops them. Only a connection that has shown something is a window: a
// call, a watcher and the one inout restart asks on have no keys to give,
// and the last of these takes its end as the server having let go of its
// tabs.
func (s *Server) takeLastKeys() {
	deadline := time.Now().Add(lastKeysWait)
	timeout := time.NewTimer(lastKeysWait)
	defer timeout.Stop()
	var leaving []*client
	for _, c := range s.clientsNow() {
		if c.stopSending() {
			leaving = append(leaving, c)
		}
	}
	late := false
	for _, c := range leaving {
		if late {
			break
		}
		select {
		case <-c.ended:
		case <-timeout.C:
			log.Printf("server: a window didn't close its end within %v", lastKeysWait)
			late = true
		}
	}
	s.passOnQueued(max(time.Until(deadline), lastQueuesWait))
}

// passOnQueued waits up to within for everything queued for every tab so far
// to have been passed on.
func (s *Server) passOnQueued(within time.Duration) {
	s.mu.Lock()
	inputs := make([]*tabInput, 0, len(s.inputs))
	for _, in := range s.inputs {
		inputs = append(inputs, in)
	}
	s.mu.Unlock()
	if len(inputs) == 0 {
		return
	}
	giveUp := make(chan struct{})
	timer := time.AfterFunc(within, func() { close(giveUp) })
	defer timer.Stop()
	// Each on its own, so a stuck tab with a full queue holds up no other.
	done := make(chan struct{}, len(inputs))
	for _, in := range inputs {
		go func() {
			defer func() { done <- struct{}{} }()
			passed := make(chan struct{})
			select {
			case in.ops <- func(*tabInput) { close(passed) }:
			case <-in.stop:
				return
			case <-giveUp:
				return
			}
			select {
			case <-passed:
			case <-in.stop:
			case <-giveUp:
			}
		}()
	}
	for range inputs {
		<-done
	}
	time.Sleep(lastWriteWait)
}

// stopSending ends what the server sends the client, which sees its
// connection end, while what it sends is still read. It reports false,
// having done nothing, for one that isn't a window or can't be told.
func (c *client) stopSending() bool {
	conn, ok := c.conn.(interface{ CloseWrite() error })
	c.mu.Lock()
	if !ok || !c.shown || c.closed {
		c.mu.Unlock()
		return false
	}
	c.leaving = true // before its writer can fail
	c.mu.Unlock()
	return conn.CloseWrite() == nil
}

// isLeaving is whether stopSending has been called.
func (c *client) isLeaving() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.leaving
}
