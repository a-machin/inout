package server

// This file gets A to the tabs that need them from outside InOut: a macOS
// notification when a tab's Claude needs A, finishes or stops on its own,
// and the order the tabs waiting on A come in.

import (
	"context"
	"log"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

// claudeNews is something a tab's Claude did that A hears about.
type claudeNews int

const (
	newsNeedsYou claudeNews = iota + 1 // it asked A something
	newsDone                           // it finished its turn
	newsStopped                        // it stopped without being ended
	newsGoesOn                         // it was given a new prompt, which isn't told
	newsFailed                         // its turn stopped without finishing
)

// notifyTitle is every notification's title.
const notifyTitle = "InOut"

// macNotify is the notify a server starts with: macOS's own notification,
// shown by osascript in its own goroutine. One that can't be shown is
// logged; nothing waits on it.
var macNotify = func(title, text, sound string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), notifyWait)
		defer cancel()
		defer perflog.Ran("osascript")()
		out, err := exec.CommandContext(ctx, "osascript", "-e", notifyScript(title, text, sound)).CombinedOutput()
		if err != nil {
			log.Printf("server: couldn't show a notification: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}()
}

// notifyWait is the longest osascript gets to show a notification (it can
// hang on macOS's first-run permission prompt).
const notifyWait = 10 * time.Second

// notifyScript is the AppleScript that shows text with title, with the sound
// called sound unless that's "".
func notifyScript(title, text, sound string) string {
	script := "display notification " + appleString(text) + " with title " + appleString(title)
	if sound != "" {
		script += " sound name " + appleString(sound)
	}
	return script
}

// appleString is s as an AppleScript string: quoted, with " and \ escaped.
func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// newsText is what a notification says about tab r: "<emoji> <name>", then
// what happened. icons is false when tabs have no emoji (tabIcons "off").
func newsText(r store.TabRecord, news claudeNews, icons bool) string {
	who := newsWho(r, icons)
	switch news {
	case newsNeedsYou:
		ask := ""
		if c := doing(r); c != nil {
			ask = claude.OneLine(c.NeedsYou)
		}
		if ask == "" {
			ask = agentName(r) + " is waiting"
		}
		return who + " needs you: " + ask
	case newsDone:
		return who + " has finished"
	case newsFailed:
		return who + " stopped: " + stoppedWhy(r)
	}
	return who + ": Claude stopped unexpectedly"
}

// newsWho is how a notification names tab r.
func newsWho(r store.TabRecord, icons bool) string {
	who := claude.OneLine(r.Name)
	if r.Emoji != "" && icons {
		who = r.Emoji + " " + who
	}
	return who
}

// oneWait is how long after A is told a session waits (it flagged its tab, or
// a plugin called for A) its other such calls, and that it finished, count as
// the same thing. A question is never one of them: it's always told, as
// missing one leaves the session stuck.
const oneWait = 10 * time.Second

// toldTabs is what A was last told of each tab that waits.
type toldTabs struct {
	mu sync.Mutex
	at map[string]*toldOf
}

// toldOf is the last call A was told of (whose it was and why) and when, zero
// once that no longer counts. left is the calls left out for one, by whose
// they are, for when it ends and they haven't.
type toldOf struct {
	at      time.Time
	by, why string
	left    map[string]string
}

// again reports whether by's call on tab id at now is part of what A has just
// been told, keeping it, and if not notes that A is told it.
func (t *toldTabs) again(id, by, why string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.at == nil {
		t.at = map[string]*toldOf{}
	}
	was := t.at[id]
	if was == nil {
		was = &toldOf{left: map[string]string{}}
		t.at[id] = was
	}
	if now.Sub(was.at) < oneWait {
		if by != was.by || why != was.why {
			was.left[by] = why
		}
		return true
	}
	was.at, was.by, was.why = now, by, why
	delete(was.left, by)
	return false
}

// just reports whether A was told within oneWait of now that tab id waits.
func (t *toldTabs) just(id string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.at[id]
	return was != nil && now.Sub(was.at) < oneWait
}

// owed reports whether by's call on tab id was left out for one that has
// ended since, so A hasn't been told of it.
func (t *toldTabs) owed(id, by string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.at[id]
	if was == nil || !was.at.IsZero() {
		return false
	}
	_, out := was.left[by]
	return out
}

// goesOn has tab id's next news told whatever was said before.
func (t *toldTabs) goesOn(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if was := t.at[id]; was != nil {
		was.at = time.Time{}
	}
}

// over is by's call on tab id having ended. It gives the calls left out, if
// that one was what A was told of instead.
func (t *toldTabs) over(id, by string) map[string]string {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.at[id]
	if was == nil || was.by != by {
		return nil
	}
	was.at = time.Time{}
	return maps.Clone(was.left)
}

// forget is for a tab A has been to, or that has gone.
func (t *toldTabs) forget(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.at, id)
}

// mayTell is whether the desktop is told of anything in project, "" for
// none, now.
func (s *Server) mayTell(project string, set settings.Settings) bool {
	return s.notifies(project, set) && !set.Notifications.QuietAt(s.clock())
}

// tellDesktop shows text as a notification about tab id in project, each "" for
// none, with the sound A chose, if notifications are on and it isn't quiet
// time. Clicking it goes to the tab, if A turned that on and this computer can.
func (s *Server) tellDesktop(id, project, text string) {
	text = unseen.Said(text)
	set := s.tabs.cfg()
	if !s.mayTell(project, set) {
		return
	}
	sound := set.Notifications.Sound
	if sound == "off" {
		sound = ""
	}
	title := notifyTitle
	if name := claude.OneLine(s.projectName(project)); name != "" {
		title += " · " + name
	}
	if id != "" && set.Notifications.Click && s.clickable(note{title, text, sound, id}) {
		return
	}
	s.notify(title, text, sound)
}

// tellOf is tellDesktop for news of tab id in project, if A wants that kind
// and hasn't just been told the session waits when all it did was finish.
func (s *Server) tellOf(id, project string, news claudeNews, text string) {
	set := s.tabs.cfg()
	wanted := set.Notifications.NeedsYou
	switch news {
	case newsDone:
		wanted = set.Notifications.Finished && !s.told.just(id, s.clock())
	case newsStopped, newsFailed:
		wanted = set.Notifications.Stopped
	}
	if news != newsDone {
		s.told.goesOn(id)
	}
	if wanted && !s.outOfFocus(project) {
		s.tellDesktop(id, project, text)
	}
}

// agentFlag is whose call a flag is, in waitsNews; a plugin's is its id.
const agentFlag = "agent"

// waitsNews tells A that tab id, which A is not looking at, is waiting on A, as
// by called for A on it with why, unless A can see it in another pane. Just
// after another such call it's left out.
func (s *Server) waitsNews(id, by, why string) {
	tab, set := s.tabs.Get(id), s.tabs.cfg()
	if tab == nil || s.paneSeen(id) {
		return
	}
	r := tab.Record
	if owner := s.tabs.Get(r.FloatOf); owner != nil && r.ProjectID == "" {
		r.ProjectID = owner.Record.ProjectID
	}
	if !set.Notifications.NeedsYou || s.outOfFocus(r.ProjectID) || !s.mayTell(r.ProjectID, set) || s.told.again(id, by, why, s.clock()) {
		return
	}
	s.tellDesktop(id, r.ProjectID, newsWho(r, set.TabIcons != "off")+" needs you: "+claude.OneLine(why))
}

// waitOver is by's call on tab id having ended: a plugin cleared its own, the
// session was given a prompt after a flag, or a session cleared the flag. A is told of one left out for
// it that's still there, a plugin's before a flag.
func (s *Server) waitOver(id, by string) {
	left := s.told.over(id, by)
	if len(left) == 0 || len(lookedAt(s.windowsOn(id))) > 0 {
		return
	}
	s.plugMu.Lock()
	for _, plugin := range slices.Sorted(maps.Keys(s.attention[id])) {
		if _, out := left[plugin]; out {
			why := s.attention[id][plugin].text
			s.plugMu.Unlock()
			s.waitsNews(id, plugin, why)
			return
		}
	}
	s.plugMu.Unlock()
	if tab := s.tabs.Get(id); tab != nil && tab.Record.Claude != nil {
		// The tab may have a main agent's flag beside the session's own.
		own, told := tab.Record.Claude.Flags()
		if line := left[agentFlag]; line != "" && (line == own || line == told) {
			s.waitsNews(id, agentFlag, line)
		} else if line := left[chatAsk]; line != "" && line == tab.Record.Claude.InChat() {
			s.waitsNews(id, chatAsk, line)
		}
	}
}

// claudeNews tells A, with a notification, what tab id's Claude did (rec
// is the tab's record just after), unless the settings say not to or a window
// is on the tab or on the float it's in, where A can see it already.
func (s *Server) claudeNews(id string, news claudeNews, rec store.TabRecord) {
	// A float's tab is in rec: a float that died has already gone, so
	// lookTab couldn't map it. tab says when A can see it already, and about
	// whose news it is: a scratch shell's is its own, and a plugin's space's
	// is its tab's, which it's named by, as the toast names it.
	tab, about := s.lookTab(id), id
	if rec.FloatOf != "" {
		tab = rec.FloatOf
	}
	if rec.FloatOf != "" {
		owner := s.tabs.Get(tab)
		if owner != nil && rec.ProjectID == "" {
			rec.ProjectID = owner.Record.ProjectID
		}
		if rec.Space != "" {
			about = tab
			if owner != nil {
				rec.Name, rec.Emoji = owner.Record.Name, owner.Record.Emoji
			}
		}
	}
	if news == newsGoesOn {
		s.told.goesOn(about)
		if rec.Claude == nil || rec.Claude.InChat() == "" {
			s.waitOver(about, chatAsk)
		}
		s.waitOver(about, agentFlag)
		return
	}
	if news == newsDone && rec.Claude != nil && rec.Claude.InChat() != "" {
		s.askedNews(id, rec)
		return
	}
	if news == newsDone && s.waits.any(id) {
		s.told.goesOn(about) // it ended its turn to wait, and isn't finished
		return
	}
	if o := s.causeOf(rec); news == newsFailed && o != nil {
		s.told.goesOn(about)
		s.stoppedForAll(o, rec)
		return
	}
	s.recordNews(about, news, rec)
	seen := len(lookedAt(s.windowsOn(tab))) > 0 || s.paneSeen(tab) ||
		len(lookedAt(s.windowsIn(id))) > 0
	if news == newsStopped && rec.InBar() && startedAsClaude(rec.Argv) {
		seen = false // the tab closes with its Claude, so there's nothing left to see
	}
	if !seen {
		s.tellOf(about, rec.ProjectID, news, newsText(rec, news, s.tabs.cfg().TabIcons != "off"))
	}
}

// tell passes news of tab id's Claude to whoever listens, unless the tab or
// every tab is closing (its Claude stopping is then no surprise).
func (ts *Tabs) tell(id string, news claudeNews, rec store.TabRecord) {
	ts.mu.Lock()
	e := ts.tabs[id]
	listen := ts.news
	quiet := ts.closed || e == nil || e.hungUp || listen == nil
	if !quiet && news == newsStopped && e.claudeEnd != nil {
		quiet = e.claudeEnd.told
		e.claudeEnd.told = true
	}
	ts.mu.Unlock()
	if !quiet {
		listen(id, news, rec)
	}
}

// dropped tells the listener that tab e's Claude stopped unexpectedly, when
// the tab went because its program exited (not closed by A, not while every
// tab is closing) with a Claude in it that A didn't end. A Claude whose hook
// said so first has gone from the record already: claudeEnd says how, and
// whether tell got to say it before the tab went.
func (ts *Tabs) dropped(e *entry) {
	ts.mu.Lock()
	rec := cloneRecord(e.tab.Record)
	listen := ts.news
	end := e.claudeEnd
	stopped := !neverBegan(rec) || end != nil && !end.byUser && !end.told
	quiet := ts.closed || e.hungUp || !stopped || listen == nil
	if !quiet && end != nil {
		end.told = true
	}
	ts.mu.Unlock()
	if !quiet {
		listen(rec.ID, newsStopped, rec)
	}
}

// listen has f told the news of every tab's Claude.
func (ts *Tabs) listen(f func(id string, news claudeNews, rec store.TabRecord)) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.news = f
}

// waitsOnA reports whether c needs A: it asked something, stopped on an error
// or lit the tab up.
func waitsOnA(c *claude.Session) bool {
	return c != nil && (c.State == claude.NeedsYou || c.State == claude.Error || c.Look != "" || c.InChat() != "")
}

// waitingOrder is the tabs waiting on A (waitsOnA), oldest first (by when they went into their state),
// then those only waiting on a flag they've been to and left. A float stands for
// its tab, which is listed once.
func (ts *Tabs) waitingOrder() []string {
	type waiting struct {
		id    string
		since time.Time
		seen  bool
	}
	ts.mu.Lock()
	var all []waiting
	for _, e := range ts.ordered() {
		r := e.tab.Record
		if r.PanelOf != "" {
			continue // a panel isn't in the bar to go to
		}
		if c := doing(r); waitsOnA(c) {
			id := r.ID
			if r.FloatOf != "" {
				id = r.FloatOf
			}
			all = append(all, waiting{id, waitingSince(c), c.LookSeen && c.State != claude.NeedsYou && c.State != claude.Error && c.InChat() == ""})
		}
	}
	ts.mu.Unlock()
	slices.SortStableFunc(all, func(a, b waiting) int {
		if a.seen != b.seen {
			if b.seen {
				return -1
			}
			return 1
		}
		if a.since.IsZero() != b.since.IsZero() { // from before a restart, so nobody knows
			if b.since.IsZero() {
				return -1
			}
			return 1
		}
		return a.since.Compare(b.since)
	})
	var out []string
	for _, w := range all {
		if !slices.Contains(out, w.id) {
			out = append(out, w.id)
		}
	}
	return out
}

// waitingSince is when c started waiting on A: when it asked or stopped, or when it
// lit the tab up, whichever came first.
func waitingSince(c *claude.Session) time.Time {
	var first time.Time
	for _, w := range []struct {
		waits bool
		since time.Time
	}{{c.State == claude.NeedsYou || c.State == claude.Error, c.Since}, {c.Look != "", c.LookAt}, {c.InChat() != "", c.AskedAt}} {
		if w.waits && (first.IsZero() || w.since.Before(first)) {
			first = w.since
		}
	}
	return first
}

// needsYou is the tab waiting longest on A, or "", leaving out those of a
// project hidden reports, as focus mode has them; nil leaves out none.
func (ts *Tabs) needsYou(hidden func(project string) bool) string {
	for _, id := range ts.waitingOrder() {
		if tab := ts.Get(id); hidden == nil || tab != nil && !hidden(tab.Record.ProjectID) {
			return id
		}
	}
	return ""
}

// recordNews puts what tab id's Claude did in the notification history, as
// a toast would say it, and a Claude whose program stopped unexpectedly.
func (s *Server) recordNews(id string, news claudeNews, rec store.TabRecord) {
	n := protocol.Notification{Tab: id, Name: claude.OneLine(rec.Name), Emoji: rec.Emoji, Project: rec.ProjectID}
	switch news {
	case newsNeedsYou:
		n.Kind, n.Text = protocol.NotifyNeedsYou, agentName(rec)+" is waiting"
		if c := doing(rec); c != nil {
			if ask := claude.OneLine(c.NeedsYou); ask != "" {
				n.Text = ask
			}
		}
	case newsDone:
		n.Kind, n.Text = protocol.NotifyDone, agentName(rec)+" has finished"
		if rec.Claude != nil {
			if p := claude.OneLine(rec.Claude.LastPrompt); p != "" {
				n.Text = p
			}
		}
	case newsStopped:
		n.Kind, n.Text = protocol.NotifyStopped, "its program exited"
	case newsFailed:
		n.Kind, n.Text = protocol.NotifyStopped, stoppedWhy(rec)
	default:
		return
	}
	s.recordEntry(n)
}
