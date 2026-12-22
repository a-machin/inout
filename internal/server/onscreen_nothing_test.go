package server

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// gates hold what goes between the window and the server, each way, until a
// test lets it through.
type gates struct {
	mu       sync.Mutex
	open     bool
	out      [][]byte // window to server, held
	to       io.Writer
	in       chan struct{} // one let through to the window
	held     *protocol.Message
	released chan struct{} // closed when open
}

func gate(j *joined) *gates {
	g := &gates{in: make(chan struct{}), released: make(chan struct{})}
	c := j.conn.Load()
	g.to = c.nc
	c.send.Lock()
	c.enc = protocol.NewEncoder(g)
	c.send.Unlock()
	hear := func(m protocol.Message) {
		g.mu.Lock()
		if g.open {
			g.mu.Unlock()
			return
		}
		g.held = &m
		g.mu.Unlock()
		select {
		case <-g.in:
		case <-g.released:
		}
		g.mu.Lock()
		g.held = nil
		g.mu.Unlock()
	}
	j.heard.Store(&hear)
	return g
}

func (g *gates) Write(b []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open {
		return g.to.Write(b)
	}
	g.out = append(g.out, append([]byte(nil), b...))
	return len(b), nil
}

// letOut lets the window's oldest held message through to the server.
func (g *gates) letOut() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.out) == 0 {
		return ""
	}
	b := g.out[0]
	g.out = g.out[1:]
	g.to.Write(b)
	return strings.TrimSpace(string(b))
}

// letIn lets the server's oldest held message through to the window.
func (g *gates) letIn() string {
	g.mu.Lock()
	h := g.held
	g.mu.Unlock()
	if h == nil {
		return ""
	}
	select {
	case g.in <- struct{}{}:
	case <-time.After(time.Second):
		return ""
	}
	return fmt.Sprintf("%s tab=%s focused=%s project=%s", h.Type, h.Tab, h.Focused, h.Project)
}

func (g *gates) openAll() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, b := range g.out {
		g.to.Write(b)
	}
	g.out, g.open = nil, true
	close(g.released)
}

func (g *gates) waitingOut() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.out) }

// letAllOut lets what the window has said so far through, and waits for the
// server to be at want.
func (g *gates) letAllOut(j *joined, want standing) {
	j.t.Helper()
	j.window() // a key given just before has been taken
	for g.letOut() != "" {
	}
	eventually(j.t, 5*time.Second, fmt.Sprintf("the server to be at %+v", want), func() bool { return j.server() == want })
}

// letInTo lets messages through to the window until it's in project.
func (g *gates) letInTo(j *joined, project string) {
	j.t.Helper()
	eventually(j.t, 5*time.Second, "the window to be in "+project, func() bool {
		if j.window().project == project {
			return true
		}
		g.letIn()
		return false
	})
}

// Ash picks the empty project pc, goes straight back to a2 and opens the global
// float, all before the window hears the server's answer to the pick. Every message is let
// through by hand, so the order is always the same.
func TestGoingBackFromAnEmptyProjectAsAFloatOpens(t *testing.T) {
	j := join(t, false)
	defer j.notePrograms()
	j.put(false)
	a2 := standing{tab: j.ids["a2"], project: "pa"}
	j.shells() // a shell in the global float, which then opens on it at once
	h := j.opened()
	j.ctrl('|')
	j.still(a2)

	g := gate(j)
	j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
	g.letAllOut(j, standing{project: "pc"}) // answered with the list for pc
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) })
	g.letAllOut(j, a2) // answered with the list for pa
	j.ctrl('|')
	g.letAllOut(j, standing{tab: a2.tab, project: "pa", float: h})
	g.letInTo(j, "pc")
	g.openAll()

	w, s := j.agree()
	if w != a2 || s != a2 {
		t.Errorf("A went to a2 last, and the window is at %+v, the server at %+v, want both at %+v (float %s)", w, s, a2, h)
	}
	if d := j.drawn(); strings.Contains(d, "Nothing open") {
		t.Error("the window says Nothing open, in a project with a session")
	}
}
