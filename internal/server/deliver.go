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
	"github.com/AaronMachin/inout/internal/roles"
)

// deliverMax is how many deliveries one tab may have waiting, and
// deliverBytes how much text between them.
const (
	deliverMax   = 64
	deliverBytes = 64 << 10
)

// delivery is text a plugin has left for a tab's Claude. Session, when set,
// says it is for that Claude session and no other. Visible is text meant to
// reach Claude as a prompt A can see, through the session's watcher, rather
// than by the next hook. SentTo is the session of the watcher it was last
// sent to, and PutBack says that watcher went before acking it, so it was
// queued again.
type delivery struct {
	Plugin, ID, Text, Session string
	Visible, PutBack          bool
	SentTo                    string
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
// is not handed back again by the next hook. With keepVisible the visible
// ones stay queued.
func (d *deliveries) take(tab, session string, keepVisible bool) (now, back []delivery) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var kept []delivery
	for _, x := range d.byTab[tab] {
		switch {
		case x.Session != "" && x.Session != session:
			back = append(back, x)
		case keepVisible && x.Visible:
			kept = append(kept, x)
		default:
			now = append(now, x)
		}
	}
	delete(d.byTab, tab)
	if len(kept) > 0 {
		d.byTab[tab] = kept
	}
	return now, back
}

// hasVisible reports whether a visible delivery waits for tab.
func (d *deliveries) hasVisible(tab string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.ContainsFunc(d.byTab[tab], func(x delivery) bool { return x.Visible })
}

// takeVisible takes what is queued for tab to go to session's watcher: the
// visible deliveries for session or for any session, oldest first.
func (d *deliveries) takeVisible(tab, session string) []delivery {
	d.mu.Lock()
	defer d.mu.Unlock()
	var took, kept []delivery
	for _, x := range d.byTab[tab] {
		if x.Visible && (x.Session == "" || x.Session == session) {
			took = append(took, x)
		} else {
			kept = append(kept, x)
		}
	}
	if len(kept) == 0 {
		delete(d.byTab, tab)
	} else if len(took) > 0 {
		d.byTab[tab] = kept
	}
	return took
}

// putBack queues list ahead of what is waiting for tab, as it was older. A
// delivery the plugin has since replaced stays replaced. It ignores the
// caps: what comes back was within them when it was queued.
func (d *deliveries) putBack(tab string, list []delivery) {
	if len(list) == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	waiting := d.byTab[tab]
	back := slices.DeleteFunc(slices.Clone(list), func(x delivery) bool {
		return slices.ContainsFunc(waiting, func(o delivery) bool { return o.Plugin == x.Plugin && o.ID == x.ID })
	})
	if d.byTab == nil {
		d.byTab = map[string][]delivery{}
	}
	d.byTab[tab] = append(back, waiting...)
}

// removePutBack takes plugin's delivery id out of tab's queue, if it is
// there because a watcher went before acking it.
func (d *deliveries) removePutBack(tab, plugin, id string) (delivery, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := d.byTab[tab]
	i := slices.IndexFunc(list, func(o delivery) bool { return o.Plugin == plugin && o.ID == id && o.Visible && o.PutBack })
	if i < 0 {
		return delivery{}, false
	}
	x := list[i]
	d.byTab[tab] = slices.Delete(slices.Clone(list), i, i+1)
	if len(d.byTab[tab]) == 0 {
		delete(d.byTab, tab)
	}
	return x, true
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
// nothing, and why ("closed", "session" or "dropped").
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

// registerDeliverMethods adds claude/deliver, and the deliveries-ack call
// a watcher makes (see watch.go).
func (s *Server) registerDeliverMethods() {
	s.pluginMethods["claude/deliver"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab     string `json:"tab"`
			ID      string `json:"id"`
			Text    string `json:"text"`
			Session string `json:"session"`
			Visible bool   `json:"visible"`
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
		// Plugins know a float as its tab, so a float's id means its tab. A
		// float's own shell belongs to no tab, so nothing can be left for it,
		// and it mustn't go to its main agent instead.
		tab := s.lookTab(p.Tab)
		if _, _, err := s.barTab(tab); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: "no tab " + p.Tab}
		}
		x := delivery{Plugin: c.Plugin, ID: p.ID, Text: p.Text, Session: p.Session, Visible: p.Visible, At: time.Now()}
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
		// Visible text goes straight to the session's watcher when it has one;
		// otherwise it waits for a hook like the rest.
		watching := false
		if p.Visible {
			// Another feed may have taken it first, so look at where it is.
			s.feed(tab)
			watching = s.watchers.holds(tab, x)
			s.wakeAsleep(tab)
		}
		return map[string]bool{"queued": true, "watching": watching}, nil
	}
	s.calls["deliveries-ack"] = s.deliveriesAck
}

// mainAgentNote is what a main agent is told as it starts, after a compact
// included. What every session is told, by the MCP server and the note this
// follows, is the rule for the others. It goes with the hook, so only main
// agents pay for it, and Claude Code can't cut it as it can the MCP server's
// instructions.
const mainAgentNote = `You're a main agent, so send_to_tab, close_tab, update_tab, move_tab and flag work on any tab in any project, whoever opened it (list_tabs with all true gives them). This takes the place of "a tab this session opened" and "Never change or close a tab you didn't open" in what InOut told you, but only for what the user asks: still never rearrange their tabs unasked. You can also make a project (project_create, after projects_list to see whether one covers the work already), archive one (project_close) and restore one (project_restore) yourself when the user asks, so don't pass that on to the harness. Archive your own once it's finished: just closing its main agent leaves it open.

Close a session you started, or one in your project, once it has finished: its work is merged or handed on, and nothing in it is running, half typed, uncommitted or waiting on the user. Read its tab first, as InOut doesn't check that for one you started. The user wants this without being asked, as each open session takes memory, and it can be reopened from the tab history. It takes the place of any instruction to leave finished sessions open. Leave the ones the user started: list_tabs gives each tab's parent, and yours are under you.`

// directNote is what a main agent that directs is told after mainAgentNote.
// It's here as well as in the built-in roles because A's own role files are
// never rewritten, and may be older than the rule.
const directNote = `You direct the work and never do it, however small. You start sessions, brief them, answer them, check what they bring back and report to the user, and you can read anything. Editing code, docs or config, committing, merging, pushing, and running builds or tests are for a session under you (start_session), not for you or a subagent of yours. Several small jobs can go to one session. Your own bookkeeping stays yours: notes, memory, plans, briefs, the forum, the board, decisions, and starting, messaging and closing sessions. This takes the place of anything in your role about doing small things yourself.`

// directs reports whether a main agent in role only directs. The rest are
// one-session projects' sessions, which are there to do the work.
func directs(role string) bool {
	switch role {
	case roles.Harness, plannerRole, repoRole, standingRole:
		return true
	}
	return false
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
	// A session just woken from sleep for a visible delivery is given it by
	// its watcher, as a prompt: in this hook's context it would start nothing.
	now, back := s.deliveries.take(tab, session, e.Name == "SessionStart" && !s.up(tab))
	var texts []string
	for _, x := range now {
		texts = append(texts, x.Text)
	}
	if e.Name == "Stop" {
		ans.Block = strings.Join(texts, "\n\n")
	} else {
		// A session starting is told the plugins' instructions first, less
		// the blank lines above the first heading, and a main agent before
		// that what it may do that other sessions may not. A session in a
		// project is told what the project is about.
		if e.Name == "SessionStart" {
			if rules := strings.TrimLeft(s.pluginInstructions(), "\n"); rules != "" {
				texts = append([]string{rules}, texts...)
			}
			if t := s.tabs.Get(caller); t != nil {
				var notes []string
				if mainAgent(t.Record, s.mainOf) {
					notes = append(notes, mainAgentNote)
					if directs(t.Record.Role) {
						notes = append(notes, directNote)
					}
				}
				if about := s.aboutNote(t.Record); about != "" {
					notes = append(notes, about)
				}
				texts = append(notes, texts...)
			}
		}
		if t := s.tabs.Get(caller); t != nil && e.Name == "UserPromptSubmit" {
			if ask := s.aboutAsk(t.Record); ask != "" {
				texts = append(texts, ask)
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
