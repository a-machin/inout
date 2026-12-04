package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
)

// The events serve asks for in initialize.
var subscriptions = []string{"claude/stop", "tab/closed", "window/focus", "popup/answered", "panel/opened"}

const (
	turnsForToast = 20
	apiLevel      = 1
	codeNoMethod  = -32601
)

// queue runs jobs one after another, so events are handled in the order they
// arrived while the reading loop never waits on the host.
type queue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	jobs   []func()
	closed bool
}

func newQueue() *queue {
	q := &queue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue) push(f func()) {
	q.mu.Lock()
	q.jobs = append(q.jobs, f)
	q.mu.Unlock()
	q.cond.Signal()
}

func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.cond.Broadcast()
}

// work runs jobs until the queue is closed and empty.
func (q *queue) work() {
	for {
		q.mu.Lock()
		for len(q.jobs) == 0 && !q.closed {
			q.cond.Wait()
		}
		if len(q.jobs) == 0 {
			q.mu.Unlock()
			return
		}
		f := q.jobs[0]
		q.jobs = q.jobs[1:]
		q.mu.Unlock()
		f()
	}
}

// server is `tally serve`.
type server struct {
	peer     *peer
	dir      string
	jobs     *queue
	hub      *panelHub
	stop     chan struct{}
	stopOnce sync.Once

	mu      sync.Mutex // counts, focused and popups
	counts  *counts
	focused string
	popups  map[string]string // popup id -> the tab it asks about
}

// run is `tally serve` over in and out, with dir as its data folder. It
// returns when the host asks it to shut down or closes its input.
func run(in io.Reader, out io.Writer, dir string) error {
	s := &server{
		peer:   newPeer(out),
		dir:    dir,
		jobs:   newQueue(),
		stop:   make(chan struct{}),
		counts: loadCounts(dir),
		popups: map[string]string{},
	}
	if hub, err := listenPanel(dir, s.paneConnected); err != nil {
		log.Printf("no panel socket, so the panel will wait: %v", err)
	} else {
		s.hub = hub
		defer hub.close()
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.jobs.work()
	}()
	readErr := make(chan error, 1)
	go func() { readErr <- s.peer.read(in, s.handle) }()
	var err error
	select {
	case err = <-readErr:
	case <-s.stop:
	}
	s.jobs.close()
	wg.Wait()
	return err
}

// handle takes one request or notification from the host. It never waits on
// the host: anything that talks to it goes through the queue or a goroutine.
func (s *server) handle(m message) {
	isRequest := len(m.ID) > 0
	switch m.Method {
	case "initialize":
		s.peer.reply(m.ID, map[string]any{"api": apiLevel, "subscribe": subscriptions})
		s.jobs.push(s.putBackBadges)
	case "shutdown":
		s.peer.reply(m.ID, nil)
		s.stopOnce.Do(func() { close(s.stop) })
	case "mcp/call":
		go s.toolCall(m)
	case "claude/stop":
		var p struct{ Tab string }
		json.Unmarshal(m.Params, &p)
		s.jobs.push(func() { s.turnEnded(p.Tab) })
	case "tab/closed":
		var p struct{ ID string }
		json.Unmarshal(m.Params, &p)
		s.jobs.push(func() { s.tabClosed(p.ID) })
	case "window/focus":
		var p struct{ Tab string }
		json.Unmarshal(m.Params, &p)
		s.jobs.push(func() {
			s.mu.Lock()
			s.focused = p.Tab
			s.mu.Unlock()
			s.broadcast()
		})
	case "panel/opened":
		// Carries the tab A is on, so the pane can mark it before any
		// window/focus has happened.
		var p struct{ Tab string }
		json.Unmarshal(m.Params, &p)
		s.jobs.push(func() {
			if p.Tab != "" {
				s.mu.Lock()
				s.focused = p.Tab
				s.mu.Unlock()
			}
			s.broadcast()
		})
	case "command/run":
		var p struct{ Command, Tab string }
		json.Unmarshal(m.Params, &p)
		s.jobs.push(func() { s.commandRun(p.Command, p.Tab) })
	case "popup/answered":
		var p struct{ Popup, Choice string }
		json.Unmarshal(m.Params, &p)
		s.jobs.push(func() { s.popupAnswered(p.Popup, p.Choice) })
	default:
		if isRequest {
			s.peer.replyError(m.ID, codeNoMethod, "no method "+m.Method)
		}
	}
}

// decorate sets both of a tab's slots to show n turns, or clears them at 0.
func (s *server) decorate(tab string, n int) {
	badge, strip, style := "", "", ""
	if n > 0 {
		badge = fmt.Sprintf("#%d", n)
		strip = fmt.Sprintf("%s · prefix T resets", turns(n))
		style = "muted"
	}
	for _, d := range []struct{ slot, text string }{{"tab.badge", badge}, {"strip", strip}} {
		err := s.peer.call("tab/decorate", map[string]any{"tab": tab, "slot": d.slot, "text": d.text, "style": style}, nil)
		if err != nil {
			log.Printf("decorating %s of %s: %v", d.slot, tab, err)
		}
	}
}

// turns is "1 turn" or "N turns".
func turns(n int) string {
	if n == 1 {
		return "1 turn"
	}
	return fmt.Sprintf("%d turns", n)
}

// putBackBadges runs at start: the tabs the host still has get their
// counts from counts.json back on the bar.
func (s *server) putBackBadges() {
	tabs, err := s.listTabs()
	if err != nil {
		log.Printf("listing tabs at start: %v", err)
		return
	}
	here := map[string]bool{}
	for _, t := range tabs {
		here[t.ID] = true
		s.mu.Lock()
		n := s.counts.get(t.ID)
		s.mu.Unlock()
		if n > 0 {
			s.decorate(t.ID, n)
		}
	}
	// Tabs closed while the server was down never sent tab/closed.
	s.mu.Lock()
	pruned := false
	for id := range s.counts.byID {
		if !here[id] {
			s.counts.forget(id)
			pruned = true
		}
	}
	if pruned {
		if err := s.counts.save(); err != nil {
			log.Printf("saving counts: %v", err)
		}
	}
	s.mu.Unlock()
}

func (s *server) turnEnded(tab string) {
	if tab == "" {
		return
	}
	s.mu.Lock()
	n := s.counts.add(tab)
	err := s.counts.save()
	s.mu.Unlock()
	if err != nil {
		log.Printf("saving counts: %v", err)
	}
	s.decorate(tab, n)
	if n == turnsForToast {
		name := tab
		var t hostTab
		if s.peer.call("tab/get", map[string]any{"tab": tab}, &t) == nil && t.Name != "" {
			name = t.Name
		}
		s.peer.call("toast/show", map[string]any{"tab": tab, "text": name + " has had 20 turns"}, nil)
	}
	s.broadcast()
}

func (s *server) tabClosed(tab string) {
	s.mu.Lock()
	s.counts.forget(tab)
	err := s.counts.save()
	s.mu.Unlock()
	if err != nil {
		log.Printf("saving counts: %v", err)
	}
	s.broadcast()
}

func (s *server) commandRun(command, tab string) {
	if command != "tally.reset" || tab == "" {
		return
	}
	var res struct{ Popup string }
	err := s.peer.call("popup/show", map[string]any{
		"tab":   tab,
		"title": "Tally",
		"body":  "Reset the count for this tab?",
		"choices": []map[string]string{
			{"key": "y", "label": "Yes"},
			{"key": "n", "label": "No"},
		},
	}, &res)
	if err != nil {
		log.Printf("asking about a reset: %v", err)
		return
	}
	s.mu.Lock()
	s.popups[res.Popup] = tab
	s.mu.Unlock()
}

func (s *server) popupAnswered(popup, choice string) {
	s.mu.Lock()
	tab, ok := s.popups[popup]
	delete(s.popups, popup)
	if ok && choice == "y" {
		s.counts.reset(tab)
		if err := s.counts.save(); err != nil {
			log.Printf("saving counts: %v", err)
		}
	}
	s.mu.Unlock()
	if !ok || choice != "y" {
		return
	}
	s.decorate(tab, 0)
	s.broadcast()
}

// toolCall answers one of Claude's calls. It runs on its own goroutine, as
// tally_send waits on the host.
func (s *server) toolCall(m message) {
	var p struct {
		Tool string
		Args struct{ Tab string }
		Tab  string
	}
	json.Unmarshal(m.Params, &p)
	s.mu.Lock()
	n := s.counts.get(p.Tab)
	s.mu.Unlock()
	answer := func(text string, isError bool) {
		s.peer.reply(m.ID, map[string]any{
			"content": []map[string]string{{"type": "text", "text": text}},
			"isError": isError,
		})
	}
	switch p.Tool {
	case "tally_get":
		answer(turns(n), false)
	case "tally_send":
		if p.Args.Tab == "" {
			answer("give the id of the tab to type into, as tab", true)
			return
		}
		err := s.peer.call("tab/send", map[string]any{
			"tab":  p.Args.Tab,
			"text": fmt.Sprintf("%d turns so far", n),
			"call": m.ID, // the id of this very request, which it is still answering
		}, nil)
		if err != nil {
			answer(err.Error(), true)
			return
		}
		answer(fmt.Sprintf("Typed %d turns so far into tab %s", n, p.Args.Tab), false)
	default:
		answer("tally has no tool "+p.Tool, true)
	}
}

// hostTab is the part of a tab record tally reads.
type hostTab struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	State  string `json:"state"`
}

func (s *server) listTabs() ([]hostTab, error) {
	var tabs []hostTab
	err := s.peer.call("tabs/list", nil, &tabs)
	return tabs, err
}

// snapshot is every Claude tab the host has, with its count.
func (s *server) snapshot() (snapshotMsg, error) {
	tabs, err := s.listTabs()
	if err != nil {
		return snapshotMsg{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := snapshotMsg{Tabs: []paneTab{}, Focused: s.focused}
	for _, t := range tabs {
		n := s.counts.get(t.ID)
		// A Claude tab: a Claude is running (state), or it is a claude tab,
		// or it has turns on record (a Claude that has since exited).
		if t.Kind == "claude" || t.State != "" || n > 0 {
			snap.Tabs = append(snap.Tabs, paneTab{ID: t.ID, Number: t.Number, Name: t.Name, Count: n})
		}
	}
	return snap, nil
}

// broadcast sends every connected pane the latest snapshot.
func (s *server) broadcast() {
	if s.hub == nil || !s.hub.any() {
		return
	}
	snap, err := s.snapshot()
	if err != nil {
		log.Printf("listing tabs for the panel: %v", err)
		return
	}
	s.hub.send(snap)
}

// paneConnected gives a new pane its first snapshot, then keeps it up to
// date. It goes through the queue so the snapshot is in step with events.
func (s *server) paneConnected(c net.Conn) {
	s.jobs.push(func() {
		snap, err := s.snapshot()
		if err != nil {
			log.Printf("listing tabs for the panel: %v", err)
			snap = snapshotMsg{Tabs: []paneTab{}}
		}
		if writeSnapshot(c, snap) != nil {
			c.Close()
			return
		}
		s.hub.add(c)
	})
}
