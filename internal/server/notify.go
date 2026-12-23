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
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// claudeNews is something a tab's Claude did that A hears about.
type claudeNews int

const (
	newsNeedsYou claudeNews = iota + 1 // it asked A something
	newsDone                           // it finished its turn
	newsStopped                        // it stopped without being ended
	newsFailed                         // its turn stopped without finishing
)

// notifyTitle is every notification's title.
const notifyTitle = "InOut"

// macNotify is the notify a server starts with: macOS's own notification,
// shown by osascript in its own goroutine. One that can't be shown is
// logged; nothing waits on it.
var macNotify = func(title, text string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), notifyWait)
		defer cancel()
		out, err := exec.CommandContext(ctx, "osascript", "-e", notifyScript(title, text)).CombinedOutput()
		if err != nil {
			log.Printf("server: couldn't show a notification: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}()
}

// notifyWait is the longest osascript gets to show a notification (it can
// hang on macOS's first-run permission prompt).
const notifyWait = 10 * time.Second

// notifyScript is the AppleScript that shows text with title.
func notifyScript(title, text string) string {
	return "display notification " + appleString(text) + " with title " + appleString(title)
}

// appleString is s as an AppleScript string: quoted, with " and \ escaped.
func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// newsText is what a notification says about tab r: "<emoji> <name>", then
// what happened. icons is false when tabs have no emoji (tabIcons "off").
func newsText(r store.TabRecord, news claudeNews, icons bool) string {
	who := claude.OneLine(r.Name)
	if r.Emoji != "" && icons {
		who = r.Emoji + " " + who
	}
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

// claudeNews tells A, with a notification, what tab id's Claude did (rec
// is the tab's record just after), unless notify is off or a window is on
// the tab or on the float it's in, where A can see it already.
func (s *Server) claudeNews(id string, news claudeNews, rec store.TabRecord) {
	set := s.tabs.cfg()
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
	s.recordNews(about, news, rec)
	seen := len(s.windowsOn(tab)) > 0 || s.paneSeen(tab) ||
		slices.ContainsFunc(s.windows(), func(c *client) bool { return c.focusedNow() == id })
	if news == newsStopped && rec.InBar() && startedAsClaude(rec.Argv) {
		seen = false // the tab closes with its Claude, so there's nothing left to see
	}
	if !set.Notify || seen {
		return
	}
	s.notify(notifyTitle, newsText(rec, news, set.TabIcons != "off"))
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

// waitsOnA reports whether c needs A: it asked something, stopped on an error
// or lit the tab up.
func waitsOnA(c *claude.Session) bool {
	return c != nil && (c.State == claude.NeedsYou || c.State == claude.Error || c.Look != "")
}

// waitingOrder is the tabs waiting on A (waitsOnA), oldest first (by when they went into their state). A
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
		if c := doing(r); waitsOnA(c) {
			id := r.ID
			if r.FloatOf != "" {
				id = r.FloatOf
			}
			all = append(all, waiting{id, waitingSince(c)})
		}
	}
	ts.mu.Unlock()
	slices.SortStableFunc(all, func(a, b waiting) int {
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
	switch {
	case c.State != claude.NeedsYou && c.State != claude.Error:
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
