package server

// This file is the tour of a finished change: the user asks for one, the session
// that made the change writes it with inout tour set, and it's read against the
// code each time it's opened.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/tour"
)

func (s *Server) registerTourCalls() {
	s.calls["tour-set"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Stops []tour.Stop `json:"stops"`
			Cwd   string      `json:"cwd"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		return s.setTour(caller, a.Stops, a.Cwd)
	}
}

// tourHeld is r's tour when it's from the conversation it's in, else nil.
func tourHeld(r store.TabRecord) *store.Tour {
	if t := r.Tour; t != nil && t.Session == currentSession(r) {
		return t
	}
	return nil
}

// tourOf is what the windows show of r's tour, nil for nothing. One that was
// asked for is being written until the turn ends, a question about running the
// command included, or the user says something else.
func tourOf(r store.TabRecord) *protocol.Tour {
	t := tourHeld(r)
	if t == nil {
		return nil
	}
	c := r.Claude
	out := protocol.Tour{At: t.At, Stops: len(t.Stops),
		Writing: t.Asked != 0 && c != nil && (c.State == claude.Working || c.State == claude.NeedsYou) && c.PromptAt.Unix() <= t.Asked}
	if out.Stops == 0 && !out.Writing {
		return nil
	}
	return &out
}

// writesTour reports whether tab's session is in the turn that writes a tour,
// which nothing that waits for it interrupts: it's told to change nothing.
func (s *Server) writesTour(tab string) bool {
	t := s.tabs.Get(tab)
	if t == nil || t.Record.Claude == nil {
		return false
	}
	c := t.Record.Claude
	return !c.TourFrom.IsZero() && (c.State == claude.Working || c.State == claude.NeedsYou)
}

// tourRoot is the folder the files of r's tour are in: its own checkout, or
// another working tree of that repo when the command ran there. One that
// started outside git has the checkout the command ran in, or else its own
// folder. It's never the home folder, unless that's the session's checkout.
func tourRoot(r store.TabRecord, cwd string) (string, error) {
	own, ownRepo := sameplace.Find(r.Cwd)
	root, repo := sameplace.Find(cwd)
	switch {
	case own != "" && repo == ownRepo:
		return root, nil
	case own != "":
		return own, nil
	case root == "":
		root = sameplace.Real(r.Cwd)
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(r.Cwd) {
		return "", errors.New("the folder it ran in isn't known")
	}
	if rel, err := filepath.Rel(root, sameplace.Real(home)); err != nil || filepath.IsLocal(rel) {
		return "", errors.New("a tour is of one checkout, and this is the home folder or one over it: run it in the checkout you changed")
	}
	return root, nil
}

// setTour keeps stops as the tour of tab caller's change. cwd is where the
// command ran.
func (s *Server) setTour(caller string, stops []tour.Stop, cwd string) (string, error) {
	r, err := s.callerRecord("tour-set", caller)
	if err != nil {
		return "", err
	}
	if r.Kind != "claude" || !r.InBar() || currentSession(r) == "" {
		return "", errors.New("only a Claude session with its own row in InOut has a tour")
	}
	root, err := tourRoot(r, cwd)
	if err != nil {
		return "", err
	}
	if stops, err = tour.Checked(root, stops); err != nil {
		return "", fmt.Errorf("%w. Nothing was kept: give the whole tour again", err)
	}
	for i := range stops {
		p := &stops[i]
		if cleanSecrets(p.Code) != p.Code {
			return "", fmt.Errorf("stop %d's line has something in it that looks like a secret: pick another line. Nothing was kept", i+1)
		}
		for name, text := range map[string]string{"title": p.Title, "why": p.Why, "check": p.Check} {
			if cleanSecrets(text) != text { // cutting it out would leave half a sentence
				return "", fmt.Errorf("stop %d's %s has something in it that looks like a secret, which \"password is\" does too: say it another way. Nothing was kept", i+1, name)
			}
		}
	}
	at := s.now().Unix()
	s.tabs.update(caller, func(r *store.TabRecord) bool {
		r.Tour = &store.Tour{Session: currentSession(*r), At: at, Root: root, Stops: stops}
		return true
	})
	return "The user can open the tour now: " + counted(len(stops), "stop") + ", checked in " + root + ".", nil
}

// partWay reports whether r's Claude stopped before its work was finished.
func partWay(r store.TabRecord) bool {
	return r.Claude != nil && (r.Claude.State == claude.Paused || r.Claude.State == claude.Error)
}

// tourRefused is why tab's session can't be asked for a tour, to follow "it", as
// far as its record says.
func (s *Server) tourRefused(t *Tab) error {
	if t == nil {
		return errors.New("has closed")
	}
	if err := s.closingRefused(t, byUser); err != nil {
		return err
	}
	if partWay(t.Record) {
		return errors.New("stopped part way through its work: it can write one once it has finished")
	}
	return nil
}

// tourWouldFail is tourRefused and what typeResting would find, so that the user
// isn't asked to say yes to what can't be done. typeResting still looks again.
func (s *Server) tourWouldFail(tab string) error {
	t := s.tabs.Get(tab)
	if err := s.tourRefused(t); err != nil {
		return err
	}
	switch {
	case s.up(tab) && mayBeBusy(t.Record):
		return errNotKnownIdle
	case !s.up(tab) || !claudeAtPrompt(t):
		return errNoPrompt
	case s.wakeFactsOf(tab).Draft:
		return errHeldDraft
	}
	return nil
}

// askTour asks tab's session for a tour, as the user did. An error is why not,
// to follow "it".
func (s *Server) askTour(tab string) error {
	t := s.tabs.Get(tab)
	if err := s.tourRefused(t); err != nil {
		return err
	}
	permit, err := s.spend.Asked(context.Background(), spend.Tour)
	if err != nil {
		return err
	}
	defer permit.Done()
	was := t.Record.Claude.Since
	if err := s.typeResting(t, claude.TourAsk(acts.Quote(inoutBin())), func(r store.TabRecord) bool { return !s.isClosing(tab) && closingRests(r) && !partWay(r) }); err != nil {
		return err
	}
	s.tabs.update(tab, func(r *store.TabRecord) bool {
		next := store.Tour{Session: currentSession(*r)}
		if old := tourHeld(*r); old != nil {
			next = *old
		}
		next.Asked = s.now().Unix()
		r.Tour = &next
		if c := r.Claude; c != nil && c.State != claude.Working && !c.TourOver && c.Since.Equal(was) {
			now := claude.StartTour(*c, s.now()) // here too, in case its hook is lost
			r.Claude = &now
		}
		return true
	})
	return nil
}

// noTour is what the user is told of err, after what.
func (s *Server) noTour(tab, what string, err error) string {
	if t := s.tabs.Get(tab); t != nil && t.Record.Asleep {
		return what + ": it's asleep. Open it, then ask again"
	}
	return what + ": it " + strings.TrimSuffix(err.Error(), ".")
}

// tour answers a window: with Tab's stops and the code as it is now, or, for
// TourAsk, by asking its session for a tour, or for TourCan, with whether that
// would work. It reads files, so never on the window's reader.
func (c *client) tour(m protocol.Message) {
	if m.Name == protocol.TourAsk {
		if err := c.srv.askTour(m.Tab); err != nil {
			c.send(protocol.Message{Type: protocol.TypeInfo, Text: c.srv.noTour(m.Tab, "No tour was asked for", err)})
		}
		return
	}
	if m.Name == protocol.TourCan {
		reply := protocol.Message{Type: protocol.TypeTour, ID: m.ID, Tab: m.Tab, Name: m.Name}
		if err := c.srv.tourWouldFail(m.Tab); err != nil {
			reply.Text = c.srv.noTour(m.Tab, "It can't be asked for a tour now", err)
		}
		c.send(reply)
		return
	}
	reply := protocol.Message{Type: protocol.TypeTour, ID: m.ID, Tab: m.Tab}
	if r, ok := c.srv.tabs.listedRecord(m.Tab); ok {
		if t := tourHeld(r); t != nil {
			reply.Tour = tour.Look(t.Root, t.Stops)
		}
	}
	c.send(reply)
}
