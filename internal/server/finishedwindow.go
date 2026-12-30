package server

// This file is a window's side of finished.go: the sessions it can offer to
// close, and closing the ones the user picked from them.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	// listWait is how long finding what is left may take for a window, which shows the rest meanwhile.
	listWait = 30 * time.Second
	// offerAfter is how long a session has said nothing to be offered in a
	// window: one that has only just finished may be about to get more.
	offerAfter = 30 * time.Minute
	// backWait is how long an answer waits for tabs still coming back. After a
	// reboot each Claude is started again, a second or so apart.
	backWait = time.Minute
)

// finished answers a window's finished message m.
func (c *client) finished(m protocol.Message) {
	c.srv.tabsBack()
	text := ""
	if len(m.Finished) > 0 {
		text = c.closeFinished(m.Finished)
	}
	c.send(protocol.Message{Type: protocol.TypeFinished, ID: m.ID, Finished: c.srv.finishedNow(), Text: text})
}

// tabsBack waits for the tabs still coming back after a start, for backWait at
// most. One that isn't back can't be told from one that has gone.
func (s *Server) tabsBack() {
	for end := time.Now().Add(backWait); s.tabs.someReturning() && time.Now().Before(end); {
		select {
		case <-s.done:
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// finishedNow is the sessions a window can offer to close: those with nothing
// left to do first, and in each part the ones that take most.
func (s *Server) finishedNow() []protocol.FinishedSession {
	ctx, cancel := context.WithTimeout(context.Background(), listWait)
	defer cancel()
	var ids []string
	for _, t := range s.tabs.List() {
		ids = append(ids, t.Record.ID)
	}
	var out []protocol.FinishedSession
	for id, l := range s.leftovers(ctx, ids, false) {
		if len(l.Holds) == 0 && !slices.Contains(l.Unsure, noTime) && !l.Last.IsZero() && time.Since(l.Last) >= offerAfter {
			out = append(out, protocol.FinishedSession{Tab: id, Memory: l.Memory, Last: l.Last.Unix(), Unsure: strings.Join(l.Unsure, ", ")})
		}
	}
	slices.SortFunc(out, func(a, b protocol.FinishedSession) int {
		if (a.Unsure == "") != (b.Unsure == "") {
			return strings.Compare(a.Unsure, b.Unsure)
		}
		return cmp.Or(cmp.Compare(b.Memory, a.Memory), strings.Compare(a.Tab, b.Tab))
	})
	return out
}

// closeFinished closes the sessions the user picked, as they were shown,
// leaving any that has something left to do which they weren't told of. It
// says how that went.
func (c *client) closeFinished(picked []protocol.FinishedSession) string {
	s := c.srv
	ctx, cancel := context.WithTimeout(context.Background(), listWait)
	defer cancel()
	var ids []string
	for _, p := range picked {
		ids = append(ids, p.Tab)
	}
	left := s.leftovers(ctx, ids, true)
	closed, freed, kept, why := 0, uint64(0), 0, ""
	var going sync.WaitGroup
	for _, p := range picked {
		l, ok := left[p.Tab]
		if !ok {
			continue // it has gone, or it's a main agent
		}
		if unsure := strings.Join(l.Unsure, ", "); len(l.Holds) > 0 || unsure != "" && unsure != p.Unsure {
			kept++
			why = cmp.Or(why, append(l.Holds, unsure)[0])
			continue
		}
		if t := s.tabs.Get(p.Tab); t == nil {
			continue
		} else if holds, _ := s.leftInTab(t); len(holds) > 0 { // closing the others took a moment
			kept++
			why = cmp.Or(why, holds[0])
			continue
		}
		if l.Last.Unix() != p.Last {
			kept++
			why = cmp.Or(why, "it has done something since it was listed")
			continue
		}
		closed, freed = closed+1, freed+l.Memory
		c.settledIn(p.Tab)
		going.Go(func() {
			s.tabs.CloseFor(p.Tab, whyWindow)
			for range 50 { // so it isn't in the list that follows
				if s.tabs.Get(p.Tab) == nil {
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
		})
	}
	going.Wait()
	return closedWords(closed, freed, kept, why)
}

// closedWords says how closing went: how many closed and the bytes they held,
// and how many were left, the first for why.
func closedWords(closed int, freed uint64, kept int, why string) string {
	text := "Nothing was closed"
	if closed > 0 {
		held := fmt.Sprintf("%.1f GB", float64(freed)/1e9)
		if freed < 100e6 { // as the window has it
			held = fmt.Sprintf("%d MB", freed/1e6)
		}
		text = fmt.Sprintf("Closed %s, which held %s", counted(closed, "session"), held)
	}
	switch {
	case kept == 1:
		text += ". One was left: " + why
	case kept > 1:
		text += fmt.Sprintf(". %d were left, the first as %s", kept, why)
	}
	return text
}
