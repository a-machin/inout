package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
)

// deliverMax is how many deliveries one tab may have waiting, and
// deliverBytes how much text between them.
const (
	deliverMax   = 64
	deliverBytes = 64 << 10
)

// delivery is text a plugin has left for a tab's Claude. Session, when set,
// says it is for that Claude session and no other.
type delivery struct {
	Plugin, ID, Text, Session string
	At                        time.Time
}

// deliveries are the deliveries waiting for each tab, oldest first. They
// are kept in memory only: a restart of InOut forgets them.
type deliveries struct {
	mu    sync.Mutex
	byTab map[string][]delivery
}

// add queues x for tab. The same plugin queuing the same id again replaces
// the first. It fails when that would leave the tab over either cap.
func (d *deliveries) add(tab string, x delivery) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(d.byTab[tab]), func(o delivery) bool {
		return o.Plugin == x.Plugin && o.ID == x.ID
	})
	list = append(list, x)
	size := 0
	for _, o := range list {
		size += len(o.Text)
	}
	if len(list) > deliverMax || size > deliverBytes {
		return fmt.Errorf("%s's queue is full", tab)
	}
	if d.byTab == nil {
		d.byTab = map[string][]delivery{}
	}
	d.byTab[tab] = list
	return nil
}

// take empties tab's queue. now is what is for session; back is what is
// for another session, which stays queued for it.
func (d *deliveries) take(tab, session string) (now, back []delivery) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, x := range d.byTab[tab] {
		if x.Session != "" && x.Session != session {
			back = append(back, x)
		} else {
			now = append(now, x)
		}
	}
	if len(back) == 0 {
		delete(d.byTab, tab)
	} else {
		d.byTab[tab] = slices.Clone(back)
	}
	return now, back
}

// drop is everything waiting for a tab that has closed.
func (d *deliveries) drop(tab string) []delivery {
	d.mu.Lock()
	defer d.mu.Unlock()
	gone := d.byTab[tab]
	delete(d.byTab, tab)
	return gone
}

// undeliver tells each plugin which of its deliveries for tab came to
// nothing, and why ("closed" or "session").
func (s *Server) undeliver(tab string, list []delivery, reason string) {
	var order []string
	ids := map[string][]string{}
	for _, x := range list {
		if _, seen := ids[x.Plugin]; !seen {
			order = append(order, x.Plugin)
		}
		ids[x.Plugin] = append(ids[x.Plugin], x.ID)
	}
	for _, p := range order {
		// A plugin that has stopped has nobody to tell.
		_ = s.host.Send(p, "claude/undelivered", map[string]any{"tab": tab, "ids": ids[p], "reason": reason})
	}
}

// registerDeliverMethods adds claude/deliver.
func (s *Server) registerDeliverMethods() {
	s.pluginMethods["claude/deliver"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab     string `json:"tab"`
			ID      string `json:"id"`
			Text    string `json:"text"`
			Session string `json:"session"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		switch {
		case p.ID == "":
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "give an id"}
		case p.Text == "":
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "give some text"}
		}
		// Plugins know a float as its tab, so a float's id means its tab.
		tab := p.Tab
		if t := s.tabs.Get(tab); t != nil && t.Record.FloatOf != "" {
			tab = t.Record.FloatOf
		}
		if _, _, err := s.barTab(tab); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: "no tab " + p.Tab}
		}
		x := delivery{Plugin: c.Plugin, ID: p.ID, Text: p.Text, Session: p.Session, At: time.Now()}
		if err := s.deliveries.add(tab, x); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		}
		return map[string]bool{"queued": true}, nil
	}
}
