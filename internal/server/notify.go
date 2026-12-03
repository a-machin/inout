package server

// This file gets A to the tabs that need them from outside InOut: a macOS
// notification when a tab's Claude needs A, finishes or stops on its own,
// and the order the tabs waiting on A come in.

import (
	"log"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
)

// claudeNews is something a tab's Claude did that A hears about.
type claudeNews int

const (
	newsNeedsYou claudeNews = iota + 1 // it asked A something
	newsDone                           // it finished its turn
	newsStopped                        // it stopped without being ended
)

// notifyTitle is every notification's title.
const notifyTitle = "InOut"

// macNotify is the notify a server starts with: macOS's own notification,
// shown by osascript in its own goroutine. One that can't be shown is
// logged; nothing waits on it.
var macNotify = func(title, text string) {
	go func() {
		out, err := exec.Command("osascript", "-e", notifyScript(title, text)).CombinedOutput()
		if err != nil {
			log.Printf("server: couldn't show a notification: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}()
}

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

// claudeNews tells A, with a notification, what tab id's Claude did (rec
// is the tab's record just after), unless notify is off or a window is on
// the tab, where A can see it already.
func (s *Server) claudeNews(id string, news claudeNews, rec store.TabRecord) {
	set := s.tabs.settings
	if !set.Notify || len(s.windowsOn(s.lookTab(id))) > 0 {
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
	ts.mu.Unlock()
	if !quiet {
		listen(id, news, rec)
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
		if c := r.Claude; c != nil && (c.State == claude.NeedsYou || c.Look != "") {
			id := r.ID
			if r.FloatOf != "" {
				id = r.FloatOf
			}
			all = append(all, waiting{id, c.Since})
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

// needsYou is the tab waiting longest on A, or "".
func (ts *Tabs) needsYou() string {
	if order := ts.waitingOrder(); len(order) > 0 {
		return order[0]
	}
	return ""
}
