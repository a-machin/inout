package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/AaronMachin/inout/internal/store"
)

// Pins for agents: the same pins the user's list has, by the pins call. Nothing
// here moves the window or brings a float up.

// maxPinRead is how much of a pin's text list gives, in characters.
const maxPinRead = 20_000

// maxUnpinned is how many pins an agent removed can be put back.
const maxUnpinned = 20

// unpinned is a pin an agent removed, and the tab it was on.
type unpinned struct {
	tab string
	pin store.Pin
}

// pinShown is a pin as an answer gives it. Open is the tab showing it.
type pinShown struct {
	ID    string `json:"id"`
	First string `json:"first"`
	Lines int    `json:"lines"`
	At    int64  `json:"at"`
	Open  string `json:"open,omitempty"`
}

func shownPin(p store.Pin) *pinShown {
	info := pinInfos([]store.Pin{p})[0]
	return &pinShown{ID: info.ID, First: info.First, Lines: info.Lines, At: info.At}
}

var (
	errNotItsPins = errors.New("only the harness and a project's main agent may use another tab's pins: leave tab out for this one's")
	errNotRemoved = errors.New("no pin removed from there has that id: the last 20 that sessions removed are kept, until InOut restarts, and none that the user deleted")
	errNoSuchPin  = errors.New("no pin there has that id: list gives them")
)

// takePin removes pin id from tab, as RemovePin does, and keeps it so that
// putPinBack can bring it back.
func (ts *Tabs) takePin(tab, id string) (store.Pin, error) {
	var pin store.Pin
	found := false
	ts.update(tab, func(r *store.TabRecord) bool {
		i := slices.IndexFunc(r.Pins, func(p store.Pin) bool { return p.ID == id })
		if i < 0 {
			return false
		}
		pin, found = r.Pins[i], true
		ts.unpinned = append(ts.unpinned, unpinned{tab, pin}) // update holds ts.mu
		ts.unpinned = ts.unpinned[max(len(ts.unpinned)-maxUnpinned, 0):]
		r.Pins = slices.Delete(slices.Clone(r.Pins), i, i+1)
		return true
	})
	if !found {
		return pin, errNoSuchPin
	}
	return pin, nil
}

// putPinBack puts pin id back on tab, in its place by when it was made. The
// tab it was on may have been closed and reopened since, with another id.
func (ts *Tabs) putPinBack(tab, id string) (store.Pin, error) {
	was := ""
	ts.mu.Lock()
	for _, u := range ts.unpinned {
		if u.pin.ID == id {
			was = u.tab
		}
	}
	ts.mu.Unlock()
	if was == "" || was != tab && ts.record.Now(was) != tab {
		return store.Pin{}, errNotRemoved
	}
	var pin store.Pin
	err := errNotRemoved
	ts.update(tab, func(r *store.TabRecord) bool {
		i := slices.IndexFunc(ts.unpinned, func(u unpinned) bool { return u.pin.ID == id })
		switch {
		case i < 0:
			return false
		case len(r.Pins) >= maxPins:
			err = errTooManyPins
			return false
		}
		pin, err = ts.unpinned[i].pin, nil
		at := slices.IndexFunc(r.Pins, func(p store.Pin) bool { return p.At > pin.At })
		if at < 0 {
			at = len(r.Pins)
		}
		r.Pins = slices.Insert(slices.Clone(r.Pins), at, pin)
		ts.unpinned = slices.Delete(ts.unpinned, i, i+1)
		return true
	})
	return pin, err
}

// pinTab is the tab whose pins an op from tab caller is on: named, or its own
// when that's "". A float's own are those of the tab it's over.
func (s *Server) pinTab(op, caller, named string) (store.TabRecord, error) {
	r, err := s.callerRecord(op, caller)
	if err != nil {
		return r, err
	}
	own := s.tabs.pinOwner(caller)
	if named != "" && named != own && named != caller {
		if !mainAgent(r, s.mainOf) {
			return r, errNotItsPins
		}
		if s.tabs.Get(named) == nil {
			return r, fmt.Errorf("no tab has the id %s", named)
		}
		own = s.tabs.pinOwner(named)
	}
	tab := s.tabs.Get(own)
	if own == "" || tab == nil || tab.Record.PanelOf != "" {
		return r, errors.New("that tab can't have pins")
	}
	return tab.Record, nil
}

// pinArgs are what the pins call takes. Action is list, add, open, remove or
// restore; "" is list.
type pinArgs struct {
	Action string `json:"action"`
	Tab    string `json:"tab"`
	ID     string `json:"id"`
	Text   string `json:"text"`
}

// pinsAnswer is its answer: Pins for a list, Text for a list with an id, and
// Pin for the one made, opened, removed or put back.
type pinsAnswer struct {
	Tab  string      `json:"tab"`
	Pins *[]pinShown `json:"pins,omitempty"`
	Pin  *pinShown   `json:"pin,omitempty"`
	Text string      `json:"text,omitempty"`
	Cut  bool        `json:"cut,omitempty"`
	Undo string      `json:"undo,omitempty"`
}

func (s *Server) registerPinCalls() {
	s.calls["pins"] = func(caller string, raw json.RawMessage) (any, error) {
		var a pinArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		tab, err := s.pinTab("pins", caller, a.Tab)
		if err != nil {
			return nil, err
		}
		if a.Text != "" && a.Action != "add" {
			return nil, errors.New("text is only for add")
		}
		out := pinsAnswer{Tab: tab.ID}
		switch a.Action {
		case "", "list":
			err = s.listPins(tab, a.ID, &out)
		case "add":
			if a.ID != "" {
				return nil, errors.New("add makes a new pin, so it takes no id: restore puts one back")
			}
			var pin store.Pin
			pin, err = s.tabs.addPin(tab.ID, a.Text)
			out.Pin = shownPin(pin)
		case "open":
			var float *Tab
			if out.Pin, err = pinIn(tab, a.ID); err == nil {
				if float, err = s.tabs.OpenPin(tab.ID, a.ID); err == nil {
					out.Pin.Open = float.Record.ID
				}
			}
		case "remove":
			var pin store.Pin
			pin, err = s.tabs.takePin(tab.ID, a.ID)
			out.Pin, out.Undo = shownPin(pin), "restore with this id puts it back, until InOut restarts or 20 more are removed"
		case "restore":
			var pin store.Pin
			pin, err = s.tabs.putPinBack(tab.ID, a.ID)
			out.Pin = shownPin(pin)
		default:
			err = fmt.Errorf("there's no action %q: it's list, add, open, remove or restore", a.Action)
		}
		if err == errTooManyPins {
			err = fmt.Errorf("that tab has %d pins already, so remove one first", maxPins)
		}
		if err != nil {
			return nil, err
		}
		return out, nil
	}
}

// pinIn is tab's pin id.
func pinIn(tab store.TabRecord, id string) (*pinShown, error) {
	i := slices.IndexFunc(tab.Pins, func(p store.Pin) bool { return p.ID == id })
	if i < 0 {
		return nil, errNoSuchPin
	}
	return shownPin(tab.Pins[i]), nil
}

// listPins puts tab's pins in out, newest first as in the user's list, or with id
// that one and its text.
func (s *Server) listPins(tab store.TabRecord, id string, out *pinsAnswer) error {
	open := map[string]string{}
	for _, t := range s.tabs.List() {
		if t.Record.FloatOf == tab.ID && t.Record.Pin != "" {
			open[t.Record.Pin] = t.Record.ID
		}
	}
	pins := []pinShown{}
	for _, p := range slices.Backward(tab.Pins) {
		shown := shownPin(p)
		shown.Open = open[p.ID]
		if p.ID == id {
			out.Pin, out.Text = shown, truncateRunes(p.Text, maxPinRead)
			out.Cut = len(out.Text) < len(p.Text)
			return nil
		}
		pins = append(pins, *shown)
	}
	if id != "" {
		return errNoSuchPin
	}
	out.Pins = &pins
	return nil
}
