package server

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// The program of a forum, board or notes tab moves to a new build by itself
// (tabprog.Swap). One started by a build from before it could goes on with
// the old one for as long as its tab is open, so the server starts it again,
// once. It can't ask such a program whether the user has something half written in
// it, so it goes by the keys the program last said work, and by its screen,
// and leaves it alone unless both say there's nothing. Notes save what's typed
// in them as they end, and open where the cursor was, so they're free at any
// time.

// oldViewsEvery is how often the server looks at them. One that is on its plain
// list or board has to be so for restLooks looks in a row: a post that was on
// its way comes back to be written again if it didn't go. One that is scrolled,
// or has a post or card open, loses that place, so it has to be out of sight
// for placeLooks of them, ten minutes.
const (
	oldViewsEvery = 30 * time.Second
	restLooks     = 2
	placeLooks    = 20
)

// renewOldViews renews every such tab, each as soon as it may be, and the
// permanent tabs of plugins whose program has been built again.
func (s *Server) renewOldViews() {
	tick := time.NewTicker(oldViewsEvery)
	defer tick.Stop()
	looks, changed, told := map[string]int{}, map[string]int{}, map[string]bool{}
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
		}
		changed = s.renewPluginTabs(changed)
		old := s.tabs.oldViews()
		for _, r := range old {
			if r.Kind != "notes" && len(r.Hints) == 0 && !told[r.ID] {
				told[r.ID] = true
				log.Printf("server: tab %s (%s) runs an older build, and doesn't say whether anything is half written in it, so it's left as it is", r.ID, r.Name)
			}
		}
		looks = s.renewRested(old, looks)
	}
}

// renewRested renews those of old that have had nothing begun in them for long
// enough. looks is how many looks in a row that was so of each, and it gives
// the same for the next.
func (s *Server) renewRested(old []store.TabRecord, looks map[string]int) map[string]int {
	next := map[string]int{}
	for _, r := range old {
		tab := s.tabs.Get(r.ID)
		if tab == nil || s.shownInWindow(r.ID) || begunIn(tab) {
			continue
		}
		n, enough := looks[r.ID]+1, restLooks
		if viewAt(r) == viewPlace {
			enough = placeLooks
		}
		if n < enough {
			next[r.ID] = n
			continue
		}
		if err := s.renewView(r.ID); err != nil {
			log.Printf("server: tab %s (%s) stays on an older build for now: %v", r.ID, r.Name, err)
		}
	}
	return next
}

// isView reports whether r is a tab of a view InOut has itself, whose
// program can be started again with nothing lost: a forum, a board or notes.
func isView(r store.TabRecord) bool {
	return r.Kind == "forum" || r.Kind == "board" || r.Kind == "notes"
}

// oldViews is the views' tabs whose programs don't move to a new
// build by themselves, those still to be brought back too.
func (ts *Tabs) oldViews() []store.TabRecord {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []store.TabRecord
	is := func(r store.TabRecord) bool { return isView(r) && !r.MovesItself }
	for _, e := range ts.tabs {
		if is(e.tab.Record) && !e.hungUp {
			out = append(out, cloneRecord(e.tab.Record))
		}
	}
	for id, r := range ts.pending {
		if ts.tabs[id] == nil && is(r) {
			out = append(out, cloneRecord(r))
		}
	}
	return out
}

// renewView starts tab id's program again as this build's. What is typed
// there meanwhile waits for it.
func (s *Server) renewView(id string) error {
	defer s.holdInput(id)()
	tab := s.tabs.Get(id)
	if tab == nil || s.shownInWindow(id) || begunIn(tab) {
		return errors.New("it's being used")
	}
	was := tab.Record.Hints
	return s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord {
		if !slices.Equal(r.Hints, was) || r.MovesItself {
			return store.TabRecord{} // something was begun in it meanwhile
		}
		return restartRecord(r)
	})
}

// begunIn reports whether something is, or may be, half written in tab, one of
// a view (isView), so that ending its program would lose it. A draft left in a
// forum's box isn't in its keys, but shows as its last row, where the list
// has a rule and an open post its text. The box stays up once a post has gone:
// it's then the last row, with nothing in it, under a rule that says nothing.
func begunIn(tab *Tab) bool {
	r := tab.Record
	switch at := viewAt(r); {
	case r.Kind == "notes":
		return false
	case at == viewBegun && r.Kind == "forum" && tab.Term != nil && hinted(r, "esc", "back to posts"):
		return !forumBoxEmpty(tab.Term.SolidLines())
	case at == viewBegun:
		return true
	case r.Kind == "board":
		return false // it keeps its drafts in files, or an older one had none
	case tab.Term == nil:
		return true
	}
	last := ""
	if rows := tab.Term.SolidLines(); len(rows) > 0 {
		last = strings.TrimSpace(rows[len(rows)-1])
	}
	if hinted(r, "type", "to reply") {
		return strings.HasPrefix(last, "draft ›")
	}
	return !strings.HasPrefix(last, "──") || !strings.HasSuffix(last, "─")
}

// forumPrompt is the row of a forum's box with nothing typed in it: what kind
// of post it is, and to whom, and the cursor.
var forumPrompt = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^(note|decision|contract|status|question|challenge|reply)( → [^›]*)? ›\s*[▏█]?$`)
})

// forumBoxEmpty reports whether a forum's screen ends in its box, one row with
// nothing typed in it, under a rule with nothing said on it: a post that
// didn't go says so there.
func forumBoxEmpty(rows []string) bool {
	n := len(rows)
	return n > 1 && forumPrompt().MatchString(strings.TrimSpace(rows[n-1])) && strings.Trim(rows[n-2], "─ ") == "" && strings.Contains(rows[n-2], "──")
}

// hinted reports whether r's program last said that key does label.
func hinted(r store.TabRecord, key, label string) bool {
	return slices.ContainsFunc(r.Hints, func(h protocol.TabHint) bool { return h.Key == key && h.Label == label })
}

// What the keys a forum or board last sent say of it.
type viewState int

const (
	viewBegun viewState = iota // something may be half written, or it can't be told
	viewPlace                  // only a place to lose: scrolled, searched, or a post or card open
	viewPlain                  // the plain list or board
)

// viewAt is how r's program is by the keys it last sent. Every build that sends
// them sends others while a box, an editor or a question is up.
func viewAt(r store.TabRecord) viewState {
	has := func(key, label string) bool { return hinted(r, key, label) }
	switch r.Kind {
	case "notes":
		return viewPlain
	case "forum":
		switch {
		case has("type", "to reply"):
			return viewPlace
		case !has("type", "to post"):
			return viewBegun
		case has("home", "newest") || has("end", "newest"):
			return viewPlace
		}
		return viewPlain
	case "board":
		switch {
		case has("e", "edit") && has("d", "delete") && has("esc", "back"):
			return viewPlace // a card is open
		case !has("a", "add") || !has("/", "search"):
			return viewBegun
		case has("esc", "clear search") || has("v", "hide archived"):
			return viewPlace
		}
		return viewPlain
	}
	return viewBegun
}

// pluginTabQuiet is how long nothing must have been typed in a plugin's tab.
const pluginTabQuiet = time.Minute

// renewPluginTabs starts the permanent tabs of plugins again whose program's file is
// newer than the program: a plugin's own service starts again with InOut, and
// after an update these are closed (closeOldSpaceTabs), but one built again in
// its folder would go on as it was. Such a tab is one a plugin has to be ready
// to lose, so it keeps what's typed in it itself. InOut can't see that it does,
// so after a key that no Enter followed it waits until the tab has been out of
// sight for as long as a scrolled forum. A plugin's other tabs, a space of a
// tab's or a panel, are left: an editor may be open in one. looks is as
// renewRested's.
func (s *Server) renewPluginTabs(looks map[string]int) map[string]int {
	next := map[string]int{}
	for _, tab := range s.tabs.List() {
		r := tab.Record
		if !r.SpaceTab() || tab.Term == nil || !programChanged(tab) || s.shownInWindow(r.ID) || time.Since(tab.Typed) < pluginTabQuiet {
			continue
		}
		n, enough := looks[r.ID]+1, restLooks
		if r.Draft {
			enough = placeLooks
		}
		if n < enough {
			next[r.ID] = n
			continue
		}
		if err := s.renewPluginTab(r.ID, r.Draft); err != nil {
			log.Printf("server: tab %s (%s) stays on the program it started with for now: %v", r.ID, r.Name, err)
		}
	}
	return next
}

// renewPluginTab starts tab id's program again, a plugin's. drafted is whether a
// key with no Enter after it was there already. What is typed there meanwhile
// waits for the new one.
func (s *Server) renewPluginTab(id string, drafted bool) error {
	defer s.holdInput(id)()
	if tab := s.tabs.Get(id); tab == nil || s.shownInWindow(id) || time.Since(tab.Typed) < pluginTabQuiet {
		return errors.New("it's being used")
	}
	return s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord {
		if r.Draft && !drafted {
			return store.TabRecord{}
		}
		return restartRecord(r)
	})
}

// interpreters are programs whose first argument is the program they run.
var interpreters = []string{"sh", "bash", "zsh", "node", "deno", "bun", "python", "python3", "ruby", "perl"}

// programChanged reports whether the file of tab's program, or the script an
// interpreter was given, has changed since it started. Any other file in its
// command may be one it works on. One changed in the last few seconds may
// still be being written.
func programChanged(tab *Tab) bool {
	started := proc.Started(tab.Term.ProgramPID())
	if started.IsZero() || len(tab.Record.Argv) == 0 {
		return false
	}
	argv, files := tab.Record.Argv, []string(nil)
	if bin := argv[0]; strings.Contains(bin, "/") {
		files = append(files, bin)
	} else if found, err := exec.LookPath(bin); err == nil {
		files = append(files, found)
	}
	if slices.Contains(interpreters, filepath.Base(argv[0])) {
		if i := slices.IndexFunc(argv[1:], func(arg string) bool { return !strings.HasPrefix(arg, "-") }); i >= 0 {
			files = append(files, argv[1+i])
		}
	}
	return slices.ContainsFunc(files, func(file string) bool {
		if !filepath.IsAbs(file) {
			file = filepath.Join(tab.Record.Cwd, file)
		}
		st, err := os.Stat(file)
		return err == nil && st.Mode().IsRegular() && st.ModTime().After(started) && time.Since(st.ModTime()) > 5*time.Second
	})
}
