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
	newsGoesOn                         // it was given a new prompt, which isn't told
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

// oneWait is how long after A is told a session waits (it flagged its tab, or
// a plugin called for A) its other such calls, and that it finished, count as
// the same thing. A question is never one of them: it's always told, as
// missing one leaves the session stuck.
const oneWait = 10 * time.Second

// toldTabs is when A was last told that each tab waits.
type toldTabs struct {
	mu sync.Mutex
	at map[string]toldOf
}

// toldOf is when A was told, zero once that no longer counts, and the last
// call that was left out for it: whose it was and why.
type toldOf struct {
	at       time.Time
	by, kept string
}

// again reports whether by's call on tab id at now is part of what A has just
// been told, keeping why, and if not notes that A is told it.
func (t *toldTabs) again(id, by, why string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.at == nil {
		t.at = map[string]toldOf{}
	}
	was := t.at[id]
	if same := now.Sub(was.at) < oneWait; same {
		t.at[id] = toldOf{was.at, by, why}
		return true
	}
	t.at[id] = toldOf{at: now}
	return false
}

// just reports whether A was told within oneWait of now that tab id waits.
func (t *toldTabs) just(id string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return now.Sub(t.at[id].at) < oneWait
}

// goesOn has tab id's next news told whatever was said before. A call that
// was left out is still kept, as it may still be there.
func (t *toldTabs) goesOn(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if was, had := t.at[id]; had {
		was.at = time.Time{}
		t.at[id] = was
	}
}

// over is goesOn for by's call on tab id having ended. It gives another's
// call that was left out for it, which A hasn't been told of.
func (t *toldTabs) over(id, by string) (other, why string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.at[id]
	delete(t.at, id)
	if was.by == by {
		return "", ""
	}
	return was.by, was.kept
}

// forget is for a tab A has been to, or that has gone.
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
// and hasn't just been told the session waits when all it did was finish.
func (s *Server) tellOf(id, project string, news claudeNews, text string) {
	set := s.tabs.cfg()
	wanted := set.Notifications.NeedsYou
	switch news {
	case newsDone:
		wanted = set.Notifications.Finished && !s.told.just(id, s.clock())
	case newsStopped:
		wanted = set.Notifications.Stopped
	}
	if news != newsDone {
		s.told.goesOn(id)
	}
	if wanted {
		s.tellDesktop(project, text)
	}
}

// agentFlag is whose call a flag is, in waitsNews; a plugin's is its id.
const agentFlag = "agent"

// waitsNews tells A that tab id, which no window is on, is waiting on A, as
// by called for A on it with why. Just after another such call it's left out.
func (s *Server) waitsNews(id, by, why string) {
	tab, set := s.tabs.Get(id), s.tabs.cfg()
	if tab == nil {
		return
	}
	r := tab.Record
	if owner := s.tabs.Get(r.FloatOf); owner != nil && r.ProjectID == "" {
		r.ProjectID = owner.Record.ProjectID
	}
	if !set.Notifications.NeedsYou || !s.mayTell(r.ProjectID, set) || s.told.again(id, by, why, s.clock()) {
		return
	}
	s.tellDesktop(r.ProjectID, newsWho(r, set.TabIcons != "off")+" needs you: "+claude.OneLine(why))
}

// waitOver is plugin's call on tab id having ended. A flag left out for it is
// still lit, so A is told of that now.
func (s *Server) waitOver(id, plugin string) {
	if by, why := s.told.over(id, plugin); why != "" && len(s.windowsOn(id)) == 0 {
		s.waitsNews(id, by, why)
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
