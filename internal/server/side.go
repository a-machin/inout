package server

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/store"
)

// This file keeps what each session shows A beside it (its side view), and
// sends it to the windows on its tab.

// sides is each tab's side view, in memory and in a file per tab.
type sides struct {
	mu    sync.Mutex // never held while writing or sending
	views map[string]side.View
	last  int64 // the highest revision given out

	// saving is held while a file is brought up to date with views, and is
	// taken before mu. Whoever has it last reads views last, so a file never
	// ends up older than views.
	saving sync.Mutex
}

// get is tab id's side view.
func (ss *sides) get(id string) (side.View, bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	v, ok := ss.views[id]
	return v, ok
}

// infos is each side view's title and revision, by tab.
func (ss *sides) infos() map[string]*protocol.SideInfo {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	out := make(map[string]*protocol.SideInfo, len(ss.views))
	for id, v := range ss.views {
		out[id] = &protocol.SideInfo{Title: v.Title, Rev: v.Rev}
	}
	return out
}

// set gives tab id the side view v, and returns the one it had and v as it
// is kept. v's revision is raised if need be to be higher than every one
// before it, as two can be set at the same moment and a clock can go back.
func (ss *sides) set(id string, v side.View) (was, now side.View) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	v.Rev = max(v.Rev, ss.last+1)
	was = ss.views[id]
	ss.putLocked(id, v)
	return was, v
}

// putLocked gives tab id the side view v as it is. ss.mu must be held.
func (ss *sides) putLocked(id string, v side.View) {
	ss.last = max(ss.last, v.Rev)
	if ss.views == nil {
		ss.views = map[string]side.View{}
	}
	ss.views[id] = v
}

// remove takes away tab id's side view, if it has one and match (when not
// nil) says yes to it, and returns it.
func (ss *sides) remove(id string, match func(side.View) bool) (side.View, bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	v, ok := ss.views[id]
	if !ok || match != nil && !match(v) {
		return side.View{}, false
	}
	delete(ss.views, id)
	return v, true
}

// sidesDir is the folder of side views, a file for each tab with one.
func sidesDir() string { return filepath.Join(paths.StateDir(), "side") }

// save brings tab id's file up to date with its side view. When that fails
// the file goes, so an older view doesn't come back after a restart.
func (ss *sides) save(id string) {
	if !validPinID(id) { // a tab's id is made as a pin's is, and only such an id may name a file
		log.Printf("server: the side view of tab %q isn't saved, as that isn't an id InOut made", id)
		return
	}
	ss.saving.Lock()
	defer ss.saving.Unlock()
	file := filepath.Join(sidesDir(), id+".json")
	v, ok := ss.get(id)
	if ok {
		b, err := json.Marshal(v)
		if err == nil {
			err = os.MkdirAll(sidesDir(), 0o700)
		}
		if err == nil {
			err = store.WriteFile(file, b)
		}
		if err == nil {
			return
		}
		log.Printf("server: can't save the side view of tab %s: %v", id, err)
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("server: can't remove the side view of tab %s: %v", id, err)
	}
}

// loadSides reads the side views the last server kept. A file that can't be
// read, or is for a tab that has gone, is removed.
func (s *Server) loadSides() {
	entries, err := os.ReadDir(sidesDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("server: can't read the side views: %v", err)
	}
	for _, e := range entries {
		file := filepath.Join(sidesDir(), e.Name())
		id, isView := strings.CutSuffix(e.Name(), ".json")
		if !isView || !validPinID(id) {
			os.Remove(file) // a write that was cut short
			continue
		}
		v, err := readSide(file)
		if err != nil {
			log.Printf("server: a side view can't be read, so it was removed: %v", err)
			os.Remove(file)
			continue
		}
		s.sides.mu.Lock()
		s.sides.putLocked(id, v)
		s.sides.mu.Unlock()
		// Asked once the view is in, so a tab ending meanwhile takes it.
		if s.tabs.ended(id) {
			s.sideTabEnded(id)
		}
	}
}

// readSide is the side view in file.
func readSide(file string) (side.View, error) {
	var v side.View
	b, err := os.ReadFile(file)
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, errors.New(file + ": " + err.Error())
	}
	if v.Title == "" || v.Rev <= 0 {
		return v, errors.New(file + ": it has no title or revision")
	}
	return v, nil
}

// sideOpenArgs is what the side-open op is given, and sideOpened what it
// answers: whether a window is on the tab, and the title of the view that
// was there ("" for none).
type sideOpenArgs struct {
	Title  string      `json:"title"`
	Text   string      `json:"text"`
	Format side.Format `json:"format"`
}

type sideOpened struct {
	OnScreen bool   `json:"onScreen"`
	Replaced string `json:"replaced"`
}

// sideClosed is what side-close answers: the title of the view it closed,
// "" for none.
type sideClosed struct {
	Closed string `json:"closed"`
}

// registerSideCalls adds the ops a session opens and closes its side view
// with. Both are about the caller's own tab only.
func (s *Server) registerSideCalls() {
	s.calls["side-open"] = func(caller string, raw json.RawMessage) (any, error) {
		var a sideOpenArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if err := s.sideCaller(caller); err != nil {
			return nil, err
		}
		v, err := side.New(a.Title, a.Text, a.Format, s.clock())
		if err != nil {
			return nil, err
		}
		return s.setSide(caller, v)
	}
	s.calls["side-close"] = func(caller string, _ json.RawMessage) (any, error) {
		if err := s.sideCaller(caller); err != nil {
			return nil, err
		}
		v, _ := s.removeSide(caller, nil)
		return sideClosed{v.Title}, nil
	}
}

// sideCaller is why tab caller can't have a side view, nil when it can.
func (s *Server) sideCaller(caller string) error {
	if caller == "" {
		return errors.New("a side view has to come from an InOut tab")
	}
	tab := s.tabs.Get(caller)
	if tab == nil {
		return errors.New("no such tab")
	}
	return sideRefused(tab.Record)
}

// sideRefused is why a tab with record r can't have a side view, nil when it
// can: only a tab in the bar has room for one beside it.
func sideRefused(r store.TabRecord) error {
	switch {
	case r.InBar():
		return nil
	case r.PanelOf != "" || r.Space != "":
		return errors.New("a plugin's tab can't have a side view")
	}
	return errors.New("a shell in a float can't have a side view")
}

// setSide gives tab id the side view v, and sends it to the windows on the
// tab before saving it, so a slow disk doesn't hold it up.
func (s *Server) setSide(id string, v side.View) (sideOpened, error) {
	was, _ := s.sides.set(id, v)
	// Asked once the view is in: a tab that ends after this takes it along.
	if s.tabs.ended(id) {
		s.removeSide(id, nil)
		return sideOpened{}, errors.New("no such tab")
	}
	// A window that goes to the tab from here on finds the view itself.
	on := s.windowsOn(id)
	s.sendSideTo(on, id)
	s.resendTabs()
	s.sides.save(id)
	// A float draws no side view, so one that shows the tab over another
	// (base is the tab under it) doesn't have it on screen.
	seen := slices.ContainsFunc(on, func(c *client) bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.base == id
	})
	return sideOpened{OnScreen: seen, Replaced: was.Title}, nil
}

// removeSide takes away tab id's side view as sides.remove does, with its
// file. The windows learn from the tab list.
func (s *Server) removeSide(id string, match func(side.View) bool) (side.View, bool) {
	v, ok := s.sides.remove(id, match)
	if ok {
		s.resendTabs()
		s.sides.save(id)
	}
	return v, ok
}

// sideTabEnded takes tab id's side view with it. It sends no tab list: the
// tab leaving does, and this can run before the server is ready to make one.
func (s *Server) sideTabEnded(id string) {
	if _, ok := s.sides.remove(id, nil); ok {
		s.sides.save(id)
	}
}

// sideSessionEnded takes away tab id's side view when hook e says A ended the
// session there. /clear keeps it, as A may clear and then work from what it
// shows, and so does any other end, as InOut may resume that session.
func (s *Server) sideSessionEnded(id string, e claude.Event) {
	if e.Name == "SessionEnd" && (e.Reason == "prompt_input_exit" || e.Reason == "logout") {
		s.removeSide(id, nil)
	}
}

// sendSideTo sends clients tab id's side view as it is now, if it has one.
// s.tabsMu is held from reading it until it is queued, as it is for a tab
// list, so a list queued after the view was made after it was set, and one
// that says it closed comes after it. No client's mu may be held.
func (s *Server) sendSideTo(clients []*client, id string) {
	s.tabsMu.Lock()
	defer s.tabsMu.Unlock()
	if _, listed := s.tabs.listedRecord(id); !listed {
		return // it has gone, and its view is about to
	}
	if v, ok := s.sides.get(id); ok {
		for _, c := range clients {
			c.sendSide(id, v)
		}
	}
}

// sideFor sends the window tab id's side view, if it has one the window
// hasn't been sent.
func (c *client) sideFor(id string) { c.srv.sendSideTo([]*client{c}, id) }

// dropClosedSides drops the side views still waiting for the window whose
// tabs have none in list, which is about to be queued: it may take the place
// of a list ahead of them, and they would then come after it.
func (c *client) dropClosedSides(list []protocol.TabInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queue = slices.DeleteFunc(c.queue, func(m protocol.Message) bool {
		return m.Type == protocol.TypeSide &&
			!slices.ContainsFunc(list, func(tab protocol.TabInfo) bool { return tab.ID == m.Tab && tab.Side != nil })
	})
}

// sendSide queues tab id's side view v, unless the window has been sent that
// revision or a newer one. It takes the place of an older one still waiting.
// s.tabsMu must be held (see sendSideTo).
func (c *client) sendSide(id string, v side.View) {
	c.mu.Lock()
	if c.closed || c.sentSide[id] >= v.Rev {
		c.mu.Unlock()
		return
	}
	c.sentSide[id] = v.Rev
	c.queue = slices.DeleteFunc(c.queue, func(m protocol.Message) bool { return m.Type == protocol.TypeSide && m.Tab == id })
	c.queue = append(c.queue, protocol.Message{Type: protocol.TypeSide, Tab: id, Side: &v})
	c.mu.Unlock()
	c.poke()
}

// closeSide is A closing the side view titled m.Title in this window. One the
// agent has put there since, with another title, stays.
func (c *client) closeSide(m protocol.Message) {
	if !c.srv.begin() {
		return
	}
	go func() { // it waits on the disk: never on the reader
		defer c.srv.wg.Done()
		c.srv.removeSide(m.Tab, func(v side.View) bool { return v.Title == m.Title })
	}()
}
