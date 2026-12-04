package main

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// panelSocket is the socket serve listens on for panes, in the data folder.
const panelSocket = "panel.sock"

// writeWait is how long a pane may take to accept a line before serve gives
// up on it, so a stuck pane never holds the plugin.
const writeWait = time.Second

// paneTab is one tab in a snapshot.
type paneTab struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
}

// snapshotMsg is the one line serve sends a pane whenever something
// changes: every Claude tab with its count, and the tab A is on.
type snapshotMsg struct {
	Tabs    []paneTab `json:"tabs"`
	Focused string    `json:"focused"`
}

// panelHub is the panes connected to serve.
type panelHub struct {
	ln net.Listener

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

// listenPanel listens on dir's panel socket. Each connection is passed to
// onConnect, which gives it its first snapshot and adds it with add.
func listenPanel(dir string, onConnect func(net.Conn)) (*panelHub, error) {
	path := filepath.Join(dir, panelSocket)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	h := &panelHub{ln: ln, conns: map[net.Conn]struct{}{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			onConnect(c)
		}
	}()
	return h, nil
}

// add keeps c to send to, and forgets it when it closes.
func (h *panelHub) add(c net.Conn) {
	h.mu.Lock()
	h.conns[c] = struct{}{}
	h.mu.Unlock()
	go func() {
		io.Copy(io.Discard, c)
		h.drop(c)
	}()
}

func (h *panelHub) drop(c net.Conn) {
	h.mu.Lock()
	delete(h.conns, c)
	h.mu.Unlock()
	c.Close()
}

// any says whether a pane is connected.
func (h *panelHub) any() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns) > 0
}

// send writes the snapshot to every pane.
func (h *panelHub) send(s snapshotMsg) {
	h.mu.Lock()
	conns := make([]net.Conn, 0, len(h.conns))
	for c := range h.conns {
		conns = append(conns, c)
	}
	h.mu.Unlock()
	for _, c := range conns {
		if err := writeSnapshot(c, s); err != nil {
			h.drop(c)
		}
	}
}

func writeSnapshot(c net.Conn, s snapshotMsg) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	c.SetWriteDeadline(time.Now().Add(writeWait))
	_, err = c.Write(append(b, '\n'))
	return err
}

func (h *panelHub) close() {
	h.ln.Close()
	h.mu.Lock()
	for c := range h.conns {
		c.Close()
	}
	h.mu.Unlock()
}
