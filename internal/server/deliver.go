package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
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

// take empties tab's queue. now is what is for session; back is what was
// queued for a different session, which is handed back and dropped, so it
// is not handed back again by the next hook.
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
	delete(d.byTab, tab)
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
		// The tab may have closed since the check above, after its queue was
		// handed back: look again, and hand back what this left behind.
		if _, _, err := s.barTab(tab); err != nil {
			var rest []delivery
			for _, o := range s.deliveries.drop(tab) {
				if o.Plugin != x.Plugin || o.ID != x.ID {
					rest = append(rest, o)
				}
			}
			s.undeliver(tab, rest, "closed")
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: "no tab " + p.Tab}
		}
		return map[string]bool{"queued": true}, nil
	}
}

// handOver takes what is queued for the tab that ran hook e, for the hooks
// that can carry it: PostToolUse, UserPromptSubmit and SessionStart add it
// to Claude's context, Stop keeps Claude going with it as the reason. Text
// for another session goes back to its plugin. Each plugin whose text went
// is told after the answer is built. A hook from inside a subagent gets
// nothing: the text is for the main conversation's Claude, and a subagent
// would take it and leave the main Claude never told.
func (s *Server) handOver(caller string, e claude.Event) hookAnswer {
	ans := hookAnswer{Taken: true}
	if e.AgentID != "" {
		return ans
	}
	switch e.Name {
	case "PostToolUse", "UserPromptSubmit", "SessionStart", "Stop":
	default:
		return ans
	}
	tab, session := caller, e.SessionID
	if t := s.tabs.Get(caller); t != nil {
		if t.Record.FloatOf != "" {
			tab = t.Record.FloatOf
		}
		if session == "" && t.Record.Claude != nil {
			session = t.Record.Claude.ID
		}
		if session == "" {
			session = t.Record.ClaudeSession
		}
	}
	now, back := s.deliveries.take(tab, session)
	var texts []string
	for _, x := range now {
		texts = append(texts, x.Text)
	}
	if e.Name == "Stop" {
		ans.Block = strings.Join(texts, "\n\n")
	} else {
		// A session starting is told the plugins' instructions first, less
		// the blank lines above the first heading.
		if e.Name == "SessionStart" {
			if rules := strings.TrimLeft(s.pluginInstructions(), "\n"); rules != "" {
				texts = append([]string{rules}, texts...)
			}
		}
		ans.Context = strings.Join(texts, "\n\n")
	}
	var order []string
	ids := map[string][]string{}
	for _, x := range now {
		if _, seen := ids[x.Plugin]; !seen {
			order = append(order, x.Plugin)
		}
		ids[x.Plugin] = append(ids[x.Plugin], x.ID)
	}
	event := strings.TrimPrefix(hookEvent(e.Name), "claude/")
	for _, p := range order {
		_ = s.host.Send(p, "claude/delivered", map[string]any{"tab": tab, "session": session, "ids": ids[p], "event": event})
	}
	s.undeliver(tab, back, "session")
	return ans
}
