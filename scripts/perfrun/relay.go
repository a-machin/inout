package main

import (
	"bufio"
	"io"
	"net"
	"regexp"
	"sync"
)

// relay sits between a window and the server and counts what passes, so
// InOut itself needs no counter.
type relay struct {
	ln net.Listener
	to string // the server's socket

	mu     sync.Mutex
	counts map[string]passed
}

// passed is how many messages of one type passed, and their size.
type passed struct{ count, bytes int }

func newRelay(at, to string) (*relay, error) {
	ln, err := net.Listen("unix", at)
	if err != nil {
		return nil, err
	}
	r := &relay{ln: ln, to: to, counts: map[string]passed{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go r.serve(c)
		}
	}()
	return r, nil
}

func (r *relay) serve(window net.Conn) {
	defer window.Close()
	server, err := net.Dial("unix", r.to)
	if err != nil {
		return
	}
	defer server.Close()
	go func() {
		io.Copy(server, window)
		server.Close()
	}()
	in := bufio.NewReaderSize(server, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 {
			kind := typeOf(line)
			r.mu.Lock()
			p := r.counts[kind]
			r.counts[kind] = passed{p.count + 1, p.bytes + len(line)}
			r.mu.Unlock()
			if _, err := window.Write(line); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

var firstType = regexp.MustCompile(`^\{"type":"([^"]*)"`)

// typeOf is a message's type, which InOut always writes first.
func typeOf(line []byte) string {
	if m := firstType.FindSubmatch(line[:min(len(line), 80)]); m != nil {
		return string(m[1])
	}
	return "unknown"
}

// take is what passed since the last take.
func (r *relay) take() map[string]passed {
	r.mu.Lock()
	defer r.mu.Unlock()
	was := r.counts
	r.counts = map[string]passed{}
	return was
}
