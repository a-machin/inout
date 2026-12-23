package server

// This file gets A to the tabs that need them from outside InOut: a macOS
// notification when a tab's Claude needs A, finishes or stops on its own,
// and the order the tabs waiting on A come in.

import (
	"context"
	"log"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// claudeNews is something a tab's Claude did that A hears about.
type claudeNews int

const (
	newsNeedsYou claudeNews = iota + 1 // it asked A something
	newsDone                           // it finished its turn
	newsStopped                        // it stopped without being ended
	newsWaits                          // it flagged its tab, or a plugin called for A on it
	newsGoesOn                         // what it waited for has been answered, so it isn't told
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
		if r.Claude != nil {
			ask = claude.OneLine(r.Claude.NeedsYou)
		}
		if ask == "" {
			ask = "Claude is waiting"
		}
		return who + " needs you: " + ask
	case newsDone:
		return who + " has finished"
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

// oneWait is how long after being told a session needs A its other ways of
// saying so, and that it finished, count as the same thing.
const oneWait = 10 * time.Second

// toldTabs is when A was last told that each tab needs A, and by what.
type toldTabs struct {
	mu sync.Mutex
	at map[string]toldOf
}

type toldOf struct {
	at   time.Time
	news claudeNews
}

// again reports whether news of tab id at now is of what A has just been
// told, and if not notes that A is told it. A question after a question is
// always another, and so is finishing after one.
func (t *toldTabs) again(id string, news claudeNews, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was, had := t.at[id]
	same := had && now.Sub(was.at) < oneWait && news != newsStopped && (was.news == newsWaits || news == newsWaits)
	switch {
	case news == newsStopped || news == newsDone && !same:
		delete(t.at, id)
	case !same:
		if t.at == nil {
			t.at = map[string]toldOf{}
		}
		t.at[id] = toldOf{now, news}
	}
	return same
}

// forget has the next news of tab id told whatever was said before: A has
// been to it, or its wait is over.
func (t *toldTabs) forget(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.at, id)
}

// notifies is whether news of a session in project id, "" for none, is shown
// on the desktop.
func (s *Server) notifies(id string, set settings.Settings) bool { return set.Notify }

// mayTell is whether the desktop is told of anything in project, "" for
// none, now.
func (s *Server) mayTell(project string, set settings.Settings) bool {
	return s.notifies(project, set) && !set.Notifications.QuietAt(s.clock())
}

// tellDesktop shows text as a notification about project, "" for none, with
// the sound A chose, if notifications are on and it isn't quiet time.
func (s *Server) tellDesktop(project, text string) {
	set := s.tabs.cfg()
	if !s.mayTell(project, set) {
		return
	}
	sound := set.Notifications.Sound
	if sound == "off" {
		sound = ""
	}
	s.notify(notifyTitle, text, sound)
}

// tellOf is tellDesktop for news of tab id in project, if A wants that kind
// and hasn't just been told the same.
func (s *Server) tellOf(id, project string, news claudeNews, text string) {
	set := s.tabs.cfg()
	wanted := set.Notifications.NeedsYou
	switch news {
	case newsDone:
		wanted = set.Notifications.Finished
	case newsStopped:
		wanted = set.Notifications.Stopped
	}
	if wanted && s.mayTell(project, set) && !s.told.again(id, news, s.clock()) {
		s.tellDesktop(project, text)
	}
}

// waitsNews tells A that tab id, which no window is on, is waiting on A: it
// was flagged with why, or a plugin called for A on it.
func (s *Server) waitsNews(id, why string) {
	tab := s.tabs.Get(id)
	if tab == nil {
		return
	}
	r := tab.Record
	if owner := s.tabs.Get(r.FloatOf); owner != nil && r.ProjectID == "" {
		r.ProjectID = owner.Record.ProjectID
	}
	s.tellOf(id, r.ProjectID, newsWaits, newsWho(r, s.tabs.cfg().TabIcons != "off")+" needs you: "+claude.OneLine(why))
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
		s.told.forget(about)
		return
	}
	s.recordNews(about, news, rec)
	seen := len(s.windowsOn(tab)) > 0 ||
		slices.ContainsFunc(s.windows(), func(c *client) bool { return c.focusedNow() == id })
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
	stopped := rec.Claude != nil || end != nil && !end.byUser && !end.told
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

// waitingOrder is the tabs waiting on A, their Claude needing A or having
// flagged the tab, oldest first (by when they went into their state). A
// float stands for its tab, which is listed once.
func (ts *Tabs) waitingOrder() []string {
	type waiting struct {
		id    string
		since time.Time
	}
	ts.mu.Lock()
	var all []waiting
	for _, e := range ts.ordered() {
		r := e.tab.Record
		if r.PanelOf != "" {
			continue // a panel isn't in the bar to go to
		}
		if c := r.Claude; c != nil && (c.State == claude.NeedsYou || c.Look != "") {
			id := r.ID
			if r.FloatOf != "" {
				id = r.FloatOf
			}
			all = append(all, waiting{id, waitingSince(c)})
		}
	}
	ts.mu.Unlock()
	slices.SortStableFunc(all, func(a, b waiting) int { return a.since.Compare(b.since) })
	var out []string
	for _, w := range all {
		if !slices.Contains(out, w.id) {
			out = append(out, w.id)
		}
	}
	return out
}

// waitingSince is when c started waiting on A: when it asked, or when it
// lit the tab up, whichever came first.
func waitingSince(c *claude.Session) time.Time {
	switch {
	case c.State != claude.NeedsYou:
		return c.LookAt
	case c.Look != "" && c.LookAt.Before(c.Since):
		return c.LookAt
	}
	return c.Since
}

// needsYou is the tab waiting longest on A, or "".
func (ts *Tabs) needsYou() string {
	if order := ts.waitingOrder(); len(order) > 0 {
		return order[0]
	}
	return ""
}

// recordNews puts what tab id's Claude did in the notification history, as
// a toast would say it, and a Claude that stopped unexpectedly.
func (s *Server) recordNews(id string, news claudeNews, rec store.TabRecord) {
	n := protocol.Notification{Tab: id, Name: claude.OneLine(rec.Name), Emoji: rec.Emoji, Project: rec.ProjectID}
	switch news {
	case newsNeedsYou:
		n.Kind, n.Text = protocol.NotifyNeedsYou, "Claude is waiting"
		if rec.Claude != nil {
			if ask := claude.OneLine(rec.Claude.NeedsYou); ask != "" {
				n.Text = ask
			}
		}
	case newsDone:
		n.Kind, n.Text = protocol.NotifyDone, "Claude has finished"
		if rec.Claude != nil {
			if p := claude.OneLine(rec.Claude.LastPrompt); p != "" {
				n.Text = p
			}
		}
	case newsStopped:
		n.Kind, n.Text = protocol.NotifyStopped, "its program exited"
	default:
		return
	}
	s.recordEntry(n)
}
