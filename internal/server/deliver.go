package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/unseen"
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
// queued again. MayHave says that watcher doesn't claim (see watcher), so
// Claude may have been given it.
type delivery struct {
	Plugin, ID, Text, Session string
	Visible, PutBack, MayHave bool
	// AfterRestart says it was queued before the watchers were back from a
	// restart of InOut, which forgot what they had given Claude by then.
	AfterRestart bool
	SentTo       string
	At           time.Time
	Own          []string // what the user typed in the plugin's box, where Text has it
}

// same says o is x queued again: what it is, who it is for and what it says.
func (x delivery) same(o delivery) bool {
	return o.Plugin == x.Plugin && o.ID == x.ID && o.Session == x.Session && o.Text == x.Text
}

// givenMax is how many deliveries are remembered for each tab once Claude has
// been given them.
const givenMax = 256

// claimWait is how long after a watcher claimed a delivery its plugin is told it
// went, when the watcher hasn't said: it was claimed to be given to Claude at
// once, or at the end of the turn that had just begun.
var claimWait = 10 * time.Minute

// given is a delivery Claude was given, or is being given: a watcher claimed it,
// under token, and until settled hasn't said what came of it. It never goes back
// in the queue. to is the session it went to, and text a digest of its text.
type given struct {
	plugin, id, session, token, to string
	text                           [sha256.Size]byte
	settled                        bool
}

// is reports whether g is x, as same does.
func (g given) is(x delivery) bool {
	return g.plugin == x.Plugin && g.id == x.ID && g.session == x.Session && g.text == sha256.Sum256([]byte(x.Text))
}

// deliveries are the deliveries waiting for each tab, and those its Claude was
// given, oldest first. They are kept in memory only: a restart of InOut
// forgets them.
type deliveries struct {
	mu    sync.Mutex
	byTab map[string][]delivery
	given map[string][]given
}

// add queues x for tab. The same plugin queuing the same id again replaces
// the first. It fails when that would leave the tab over either cap.
func (d *deliveries) add(tab string, x delivery) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.addLocked(tab, x)
}

// addLocked is add with mu held.
func (d *deliveries) addLocked(tab string, x delivery) error {
	list := slices.DeleteFunc(slices.Clone(d.byTab[tab]), func(o delivery) bool {
		if o.Plugin != x.Plugin || o.ID != x.ID {
			return false
		}
		if o.same(x) { // its watcher's late ack is still about this one
			x.PutBack, x.SentTo, x.MayHave = o.PutBack, o.SentTo, o.MayHave
			x.AfterRestart = x.AfterRestart || o.AfterRestart
		}
		return true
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

// lastGiven is the last delivery with x's id that tab's Claude was given, if that
// is x itself. mu is held.
func (d *deliveries) lastGiven(tab string, x delivery) (given, bool) {
	list := d.given[tab]
	for i := len(list) - 1; i >= 0; i-- {
		if g := list[i]; g.plugin == x.Plugin && g.id == x.ID {
			return g, g.is(x)
		}
	}
	return given{}, false
}

// give notes that session is given x, claimed under token, or handed over for
// good when that is "". What was settled before under its id is forgotten: a
// plugin may set an entry back to what it said before. mu is held.
func (d *deliveries) give(tab string, x delivery, session, token string) {
	list := slices.DeleteFunc(slices.Clone(d.given[tab]), func(g given) bool {
		return g.settled && g.plugin == x.Plugin && g.id == x.ID
	})
	list = append(list, given{x.Plugin, x.ID, x.Session, token, session, sha256.Sum256([]byte(x.Text)), token == ""})
	if len(list) > givenMax {
		if i := slices.IndexFunc(list, func(g given) bool { return g.settled }); i >= 0 {
			list = slices.Delete(list, i, i+1)
		}
	}
	if d.given == nil {
		d.given = map[string][]given{}
	}
	d.given[tab] = list
}

// settle ends the claim made under token: went says Claude was given it. It
// reports false when there is no such claim, or it has ended.
func (d *deliveries) settle(tab, token string, went bool) (given, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := slices.IndexFunc(d.given[tab], func(g given) bool { return !g.settled && g.token == token })
	if i < 0 {
		return given{}, false
	}
	list := slices.Clone(d.given[tab])
	g := list[i]
	if went {
		list[i].settled = true
	} else {
		list = slices.Delete(list, i, i+1)
	}
	d.given[tab] = list
	return g, true
}

// wentAs tells g's plugin that Claude was given it.
func (s *Server) wentAs(tab string, g given, event string) {
	_ = s.host.Send(g.plugin, "claude/delivered", map[string]any{"tab": tab, "session": g.to, "ids": []string{g.id}, "event": event})
}

// queued is what came of queuing a delivery.
type queued int

const (
	queuedNow   queued = iota // it waits, in place of any other with its id
	withWatcher               // a watcher has it already, and will say what comes of it
	wentAlready               // Claude was given it already
)

// queueDelivery queues x for tab, in place of another with its id that waits,
// with the watcher too. If x itself is with the watcher, or is the last with its
// id that Claude was given, it isn't queued: a plugin that restarted, or missed
// being told, queues what it had again. All of that is looked at under both
// locks, which whatever gives Claude a delivery needs one of, so x is never given
// and queued too. g is the one given when it went already.
func (s *Server) queueDelivery(tab string, x delivery) (how queued, g given, err error) {
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	if slices.ContainsFunc(s.watchers.sent[tab], x.same) {
		return withWatcher, given{}, nil
	}
	d := &s.deliveries
	d.mu.Lock()
	defer d.mu.Unlock()
	if g, ok := d.lastGiven(tab, x); ok {
		s.recallLocked(tab, x.Plugin, x.ID)
		if g.settled {
			return wentAlready, g, nil
		}
		return withWatcher, g, nil
	}
	x.AfterRestart = x.Visible && time.Now().Before(s.watchersBack)
	if err := d.addLocked(tab, x); err != nil {
		return queuedNow, given{}, err
	}
	s.recallSentLocked(tab, x.Plugin, x.ID)
	return queuedNow, given{}, nil
}

// recallSentLocked takes plugin's delivery id back from tab's watcher, and says
// if it had it and Claude can't have been given it. watchers.mu is held.
func (s *Server) recallSentLocked(tab, plugin, id string) bool {
	sent := s.watchers.sent[tab]
	left := slices.DeleteFunc(slices.Clone(sent), func(o delivery) bool {
		return o.Plugin == plugin && o.ID == id && !o.MayHave
	})
	if len(left) == len(sent) {
		return false
	}
	s.watchers.sent[tab] = left
	return true
}

// recallLocked is recallSentLocked, and out of tab's queue too. Both locks are held.
func (s *Server) recallLocked(tab, plugin, id string) bool {
	taken := s.recallSentLocked(tab, plugin, id)
	d := &s.deliveries
	left := slices.DeleteFunc(slices.Clone(d.byTab[tab]), func(o delivery) bool {
		return o.Plugin == plugin && o.ID == id && !o.MayHave
	})
	taken = taken || len(left) < len(d.byTab[tab])
	if len(left) > 0 {
		d.byTab[tab] = left
	} else {
		delete(d.byTab, tab)
	}
	return taken
}

// takeBack takes plugin's delivery id for tab back, so that it is never given to
// Claude. taken says it was waiting and no longer is. had says Claude was, or may
// have been, given one with that id. Neither means InOut knows of none, as after
// it restarted.
func (s *Server) takeBack(tab, plugin, id string) (taken, had bool) {
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	d := &s.deliveries
	d.mu.Lock()
	defer d.mu.Unlock()
	is := func(o delivery) bool { return o.Plugin == plugin && o.ID == id }
	unsure := func(o delivery) bool { return is(o) && o.AfterRestart }
	if slices.ContainsFunc(s.watchers.sent[tab], unsure) || slices.ContainsFunc(d.byTab[tab], unsure) {
		return false, true // left to go, so that it's true either way
	}
	taken = s.recallLocked(tab, plugin, id)
	had = slices.ContainsFunc(s.watchers.sent[tab], is) || slices.ContainsFunc(d.byTab[tab], is) ||
		slices.ContainsFunc(d.given[tab], func(g given) bool { return g.plugin == plugin && g.id == id })
	return taken, had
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
			d.give(tab, x, session, "")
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

// drop is everything waiting for a tab that has closed. What a watcher had
// claimed for it counts as gone to Claude, and its plugins are told.
func (s *Server) drop(tab string) []delivery {
	s.watchers.mu.Lock()
	maps.DeleteFunc(s.watchers.claims, func(_ string, c claim) bool { return c.tab == tab })
	s.watchers.mu.Unlock()
	d := &s.deliveries
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, g := range d.given[tab] {
		if !g.settled {
			s.wentAs(tab, g, "prompt")
		}
	}
	gone := d.byTab[tab]
	delete(d.byTab, tab)
	delete(d.given, tab)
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

// registerDeliverMethods adds claude/deliver and claude/takeBack, and the calls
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
		typed := s.lastTyped(c.Plugin)
		if _, err := saidPrompt(p.Text, typed...); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: err.Error()}
		}
		// Plugins know a float as its tab, so a float's id means its tab. A
		// float's own shell belongs to no tab, so nothing can be left for it,
		// and it mustn't go to its main agent instead.
		tab := s.lookTab(p.Tab)
		if _, _, err := s.barTab(tab); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: "no tab " + p.Tab}
		}
		x := delivery{Plugin: c.Plugin, ID: p.ID, Text: p.Text, Session: p.Session, Visible: p.Visible, At: time.Now(),
			Own: slices.DeleteFunc(typed, func(w string) bool { return !strings.Contains(p.Text, w) })}
		how, g, err := s.queueDelivery(tab, x)
		switch {
		case err != nil:
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		case how == withWatcher: // the plugin is told once it says what came of it
			return map[string]bool{"queued": true, "watching": true}, nil
		case how == wentAlready:
			// Not an error: a plugin would take that to mean Claude hasn't got it.
			// It asks because it doesn't know, so it is told again.
			s.wentAs(tab, g, "again")
			return map[string]bool{"queued": false, "watching": false}, nil
		}
		// The tab may have closed since the check above, after its queue was
		// handed back: look again, and hand back what this left behind.
		if _, _, err := s.barTab(tab); err != nil {
			var rest []delivery
			for _, o := range s.drop(tab) {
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
	s.pluginMethods["claude/takeBack"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab string `json:"tab"`
			ID  string `json:"id"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if p.ID == "" {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "give an id"}
		}
		tab := s.lookTab(p.Tab)
		if _, _, err := s.barTab(tab); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: "no tab " + p.Tab}
		}
		taken, had := s.takeBack(tab, c.Plugin, p.ID)
		return map[string]bool{"takenBack": taken, "given": had}, nil
	}
	s.calls["deliveries-claim"] = s.deliveriesClaim
	s.calls["deliveries-ack"] = s.deliveriesAck
}

// mainAgentNote is what a main agent is told as it starts, after a compact
// included. What every session is told, by the MCP server and the note this
// follows, is the rule for the others. It goes with the hook, so only main
// agents pay for it, and Claude Code can't cut it as it can the MCP server's
// instructions.
const mainAgentNote = `You're a main agent, so send_to_tab, close_tab, update_tab, move_tab and flag work on any tab in any project, whoever opened it (list_tabs with all true gives them). This takes the place of "Leave alone tabs you didn't open" in what InOut told you, but only for what the user asks: still never rearrange their tabs unasked. You can also make a project (project_create, after projects_list to see whether one covers the work already), archive one (project_close) and restore one (project_restore) yourself when the user asks, so don't pass that on to the harness. Archive your own once it's finished: just closing its main agent leaves it open.

Close a session you started, or one in your project, once it has finished: its work is merged or handed on, and nothing in it is running, half typed, uncommitted or waiting on the user. Read its tab first, as InOut doesn't check that for one you started. The user wants this without being asked, as each open session takes memory, and it can be reopened from Closed tabs. It takes the place of any instruction to leave finished sessions open. Leave the ones the user started: list_tabs gives each tab's parent, and yours are under you.`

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
func (s *Server) handOver(caller string, e claude.Event) (ans hookAnswer) {
	ans.Taken = true
	defer func() { s.finishMoved(caller, e, ans.Block != "") }()
	// The closing questions' turn is for them alone, and a tour's for it: what waits goes after it.
	if e.AgentID != "" || e.Name == "UserPromptSubmit" && (claude.IsClosingAsk(e.Prompt) || claude.IsTourAsk(e.Prompt)) {
		return ans
	}
	if e.Name == "PostToolUse" && s.writesTour(caller) {
		return ans
	}
	if f := s.wakeFactsOf(caller); !f.GoesOn.IsZero() && !(e.Name == "Stop" && time.Since(f.KeptAt) < sameStop) {
		s.setWakeFact(caller, func(f *wakeFacts) { f.GoesOn = time.Time{} })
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
	// So is one queued again as InOut restarted: a watcher may be giving it to
	// Claude already, and says so once it is back.
	var now, back []delivery
	if e.Name != "SessionStart" || !s.writesTour(caller) { // compacted part way through one
		now, back = s.deliveries.take(tab, session, e.Name == "SessionStart" && !s.up(tab) || time.Now().Before(s.watchersBack))
	}
	var texts []string
	if e.Name != "SessionStart" {
		// One typed there started this turn. Any of its hooks says so, as the
		// prompt's own can be missed on a busy Mac.
		s.typedGiven(caller, time.Now())
	}
	// Not as a session starts: that starts no turn, so it would sit with it.
	if e.Name != "SessionStart" {
		texts, ans.Waits = s.withEnded(texts, caller)
	}
	for _, x := range now {
		// By itself: a code with no end takes all after it.
		texts, ans.Own = append(texts, unseen.SaidBut(x.Text, x.Own...)), append(ans.Own, x.Own...)
	}
	texts, ans.Finish = s.withFinish(texts, caller, session, e.Name)
	if e.Name == "Stop" {
		ans.Block = strings.Join(texts, "\n\n")
		if ans.Block != "" {
			s.setWakeFact(caller, func(f *wakeFacts) { f.GoesOn = time.Now().Add(goesOnFor) })
		}
	} else {
		// A session starting is told the plugins' instructions first, less
		// the blank lines above the first heading, and a main agent before
		// that what it may do that other sessions may not. A session in a
		// project is told what the project is about.
		if rules := s.rulesFor(caller, e); rules != "" {
			texts, ans.Rules = append([]string{unseen.Said(rules)}, texts...), true
		}
		if e.Name == "SessionStart" {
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
				if dev := s.devNote(t.Record); dev != "" {
					notes = append(notes, dev)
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
