package decisions

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// What each window's pane is sent: the decisions of the tab that window is
// on, and what waits in every session.

// world is what every pane's snapshot is made from, read once for each
// round of snapshots.
type world struct {
	root       string // ~/.claude/decisions
	tabs       map[string]tabRecord
	every      []store.Located
	unreadable int
	looked     time.Time                           // when the user last looked at Claude's calls
	step       func(tab, project string) int       // a session's step, or its project's with no tab
	ownStep    func(tab string) bool               // whether a session has its own
	title      func(folder, session string) string // a session's title from its record, or ""
	held       map[string]bool                     // the decisions in a running hold, by holdKey
	// lookedAt is when the user last looked at each session, from looked.json;
	// nil draws no since lines.
	lookedAt map[string]time.Time
	// off is why the decisions of some sessions don't count as waiting, by
	// session (sessionBook.Off).
	off map[string]string
	// now is the time since lines count to, the zero time for now.
	now time.Time
	// failed is set when the store couldn't be read: every says nothing
	// about what is waiting then.
	failed bool
}

// toPane is a stored decision as the pane draws it, with its store folder.
func toPane(root string, l store.Located) pane.Decision {
	var d pane.Decision
	if b, err := json.Marshal(l.Decision); err == nil {
		json.Unmarshal(b, &d)
	}
	d.Folder = filepath.Join(root, l.Repo)
	// Serve alone says what is held or drafted: a stored key never does.
	d.Holding, d.From = false, nil
	_, err := os.Stat(filepath.Join(d.Folder, d.ID+".draft.json"))
	d.Drafted = err == nil || d.TakenBack != nil && pane.Waiting(d)
	return d
}

// paneOf is toPane with Holding set from the world's running holds.
func paneOf(w world, l store.Located) pane.Decision {
	d := toPane(w.root, l)
	d.Holding = w.held[holdKey(w.root, l)]
	return d
}

// holdKey is how a hold names a decision: its store folder and id, as
// claim does.
func holdKey(root string, l store.Located) string {
	return filepath.Join(root, l.Repo) + "/" + l.Decision.ID
}

// heldKeys is every decision in the holds, by holdKey.
func heldKeys(holds []deliver.Hold) map[string]bool {
	out := map[string]bool{}
	for _, hd := range holds {
		for _, k := range hd.Keys {
			out[k] = true
		}
	}
	return out
}

// runningHolds is holds.Running, none when there is no hold.
func runningHolds(holds *deliver.Holds) []deliver.Hold {
	if holds == nil {
		return nil
	}
	return holds.Running()
}

// bySession is the tab each Claude session is open in. A session open in
// two tabs (a resume) belongs to the one earlier in the bar, as the badges
// have it.
func bySession(tabs map[string]tabRecord) map[string]tabRecord {
	out := map[string]tabRecord{}
	for _, t := range tabs {
		if t.Session == "" {
			continue
		}
		if cur, ok := out[t.Session]; ok && !lowerTab(t, cur) {
			continue
		}
		out[t.Session] = t
	}
	return out
}

// readyToSend is pane.ReadyToSend for a stored decision.
func readyToSend(d *store.Decision) bool {
	return pane.ReadyToSend(d.State, d.HeldFor != nil, d.ToldAt != "")
}

// waitsForUser is whether a decision waits for the user: what the every-session view
// lists, and the start of what the top bar and badges count (countsForUser).
func waitsForUser(d *store.Decision) bool {
	return (d.State == "open" || d.State == "live") && d.Section == "needs-you"
}

// countsFor is how long a waiting decision from a session with no tab open
// counts in the top bar and badges.
const countsFor = 7 * 24 * time.Hour

// countsForUser is the one rule the top bar and the tab badges count by:
// a decision that waits for the user and isn't being checked, from a session
// with a tab open (tabOpen) or added in the last week. One whose time can't be read counts, as it may
// be new. The every-session view still lists every one that waits, and p
// parks one the user doesn't need. off is why its session's don't count, "" when
// they do (sessionBook.Off).
func countsForUser(d *store.Decision, tabOpen bool, off string, now time.Time) bool {
	if !waitsForUser(d) || d.Checking || off != "" {
		return false
	}
	if tabOpen {
		return true
	}
	created, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
	return err != nil || now.Sub(created) < countsFor
}

// waitingForUser is the number on the top bar's ◆, for the decisions tab.
func waitingForUser(w world) int {
	open, now := bySession(w.tabs), w.now
	if now.IsZero() {
		now = time.Now()
	}
	n := 0
	for _, l := range w.every {
		_, tabOpen := open[l.Decision.Session]
		if countsForUser(l.Decision, tabOpen && l.Decision.Session != "", w.off[l.Decision.Session], now) {
			n++
		}
	}
	return n
}

// everyFor is what waits for the user in every session: by project, then by tab,
// with sessions that have no tab open under closed. A decision's project is
// its tab's InOut project, else the one stored on it, else (from before the
// plugin) its repository's name, which has no step.
func everyFor(w world) []pane.Project {
	open := bySession(w.tabs)
	type entry struct {
		tab       pane.EveryTab
		order     int // the tab's place in the whole bar (barOrder), for the order
		firstSeen int
		first     *pane.Decision // a closed session's first decision, which names it
	}
	type project struct {
		name    string
		hasStep bool
		entries map[string]*entry // by tab id, or session for a closed one
		lowest  int               // its earliest tab's barOrder, 0 with none
		seen    int
	}
	projects := map[string]*project{}
	var order int
	// Each tab, or closed session, is under one project: the one its first
	// decision gives, so it never shows twice.
	type decided struct {
		name    string
		hasStep bool
	}
	under := map[string]decided{}
	place := func(l store.Located) *entry {
		d := l.Decision
		t, isOpen := open[d.Session]
		key := "s:" + d.Session
		if isOpen {
			key = "t:" + t.ID
		}
		u, ok := under[key]
		if !ok {
			u = decided{name: store.RepoName(l.Repo)}
			switch {
			case isOpen && t.Project != "":
				u = decided{t.Project, true}
			case d.Project != "":
				u = decided{d.Project, true}
			case isOpen:
				u.hasStep = true // its folder is in no repository
			}
			under[key] = u
		}
		name, hasStep := u.name, u.hasStep
		p := projects[name]
		if p == nil {
			order++
			p = &project{name: name, entries: map[string]*entry{}, seen: order}
			projects[name] = p
		}
		p.hasStep = p.hasStep || hasStep
		e := p.entries[key]
		if e == nil {
			order++
			e = &entry{firstSeen: order}
			if isOpen {
				e.tab = pane.EveryTab{ID: t.ID, Number: t.Number, ProjectName: t.ProjectName, ProjectID: t.ProjectID, Name: t.Name, Session: t.Session}
				e.order = barOrder(t)
				if e.order > 0 && (p.lowest == 0 || e.order < p.lowest) {
					p.lowest = e.order
				}
			} else {
				e.tab = pane.EveryTab{ProjectID: d.ProjectID, Session: d.Session, Closed: true}
			}
			p.entries[key] = e
		}
		if e.first == nil {
			d := paneOf(w, l)
			e.first = &d
		}
		return e
	}
	sorted := append([]store.Located(nil), w.every...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Decision.Number < sorted[j].Decision.Number })
	for _, l := range sorted {
		if waitsForUser(l.Decision) && w.off[l.Decision.Session] == "" {
			e := place(l)
			e.tab.Decisions = append(e.tab.Decisions, paneOf(w, l))
		}
	}
	// Each session's ready answers, which s sends: to its tab, or by
	// reopening it when it is closed.
	for _, l := range sorted {
		d := l.Decision
		if d.Session == "" {
			continue
		}
		if readyToSend(d) {
			place(l).tab.Ready++
		}
	}
	for _, l := range calls.Since(w.every, w.looked, "") {
		// A closed session's calls are in Claude's calls list, not here.
		if _, ok := open[l.Decision.Session]; ok && l.Decision.Session != "" {
			place(l).tab.Calls++
		}
	}
	// A closed session is named by its session record, else the group of
	// its first decision.
	for _, p := range projects {
		for _, e := range p.entries {
			if !e.tab.Closed {
				continue
			}
			first := e.first
			if title := w.title(first.Folder, e.tab.Session); title != "" {
				e.tab.Name = title
			} else if first.Group != "" {
				e.tab.Name = first.Group
			} else {
				e.tab.Name = "session " + cut(e.tab.Session, 8)
			}
		}
	}
	var ps []*project
	for _, p := range projects {
		ps = append(ps, p)
	}
	// Projects with a tab open come first, in the order of their tabs.
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		if (a.lowest > 0) != (b.lowest > 0) {
			return a.lowest > 0
		}
		if a.lowest != b.lowest {
			return a.lowest < b.lowest
		}
		return a.seen < b.seen
	})
	var out []pane.Project
	for _, p := range ps {
		var es []*entry
		for _, e := range p.entries {
			es = append(es, e)
		}
		// Tabs in bar order, then the closed sessions.
		sort.SliceStable(es, func(i, j int) bool {
			a, b := es[i], es[j]
			if a.tab.Closed != b.tab.Closed {
				return !a.tab.Closed
			}
			if (a.order > 0) != (b.order > 0) {
				return a.order > 0
			}
			if a.order != b.order {
				return a.order < b.order
			}
			return a.firstSeen < b.firstSeen
		})
		pr := pane.Project{Name: p.name}
		// The step of the InOut project they are in. A session in another, or
		// with a step of its own, says so on its line.
		if p.hasStep {
			pr.Step = w.step("", es[0].tab.ProjectID)
			pr.Decides = threshold.Decides(threshold.Step(pr.Step))
			for _, e := range es {
				if step := w.step(e.tab.ID, e.tab.ProjectID); step != pr.Step {
					e.tab.Step, e.tab.Decides = step, threshold.Decides(threshold.Step(step))
				}
			}
		}
		// The InOut project is named when every open tab here is in the one.
		inOut, mixed := "", false
		for _, e := range es {
			pr.Tabs = append(pr.Tabs, e.tab)
			if !e.tab.Closed {
				mixed = mixed || inOut != "" && inOut != e.tab.ProjectName
				inOut = e.tab.ProjectName
			}
		}
		label := repoLabel(p.name)
		if inOut != "" && !mixed && inOut != label {
			label += " · " + inOut
		}
		if label != p.name {
			pr.Label = label
		}
		out = append(out, pr)
	}
	return out
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// everyOlder is how many the every-session view lists that the top bar
// doesn't count (countsForUser), so its heading can count as the top bar does.
func everyOlder(w world) int {
	open := bySession(w.tabs)
	now := time.Now()
	n := 0
	for _, l := range w.every {
		d := l.Decision
		_, hasTab := open[d.Session]
		if waitsForUser(d) && !d.Checking && w.off[d.Session] == "" && !countsForUser(d, hasTab && d.Session != "", "", now) {
			n++
		}
	}
	return n
}

// snapshotFor is the snapshot for a window on tab (or "" before InOut has
// said which).
func snapshotFor(w world, tab string, every []pane.Project) pane.Snapshot {
	s := pane.Snapshot{Decisions: []pane.Decision{}, Every: every, Unreadable: w.unreadable, EveryOlder: everyOlder(w)}
	if s.Every == nil {
		s.Every = []pane.Project{}
	}
	t, ok := w.tabs[tab]
	if !ok || tab == "" {
		return s
	}
	s.Tab = paneTab(t)
	s.Session, s.Project = t.Session, t.Project
	if t.Project != "" || t.ProjectID != "" || w.ownStep != nil && w.ownStep(t.ID) {
		s.Step = w.step(t.ID, t.ProjectID)
		s.Decides = threshold.Decides(threshold.Step(s.Step))
	}
	if t.Session == "" {
		return s
	}
	for _, l := range w.every {
		if l.Decision.Session == t.Session {
			s.Decisions = append(s.Decisions, paneOf(w, l))
		}
	}
	return s
}

// othersFor is what waits for the user from the other sessions of tab's project,
// with each one's asker, and whether tab is the project's main agent. An answer
// on its way is among them, as its countdown shows where it was given. Only
// sessions with a tab open count: a closed one's are in the decisions tab.
func othersFor(w world, tab string) (others []pane.Decision, isMain bool) {
	t, ok := w.tabs[tab]
	if !ok || t.ProjectID == "" || t.Session == "" && !paneTab(t).Claude {
		return nil, false
	}
	open := bySession(w.tabs)
	for _, l := range w.every {
		d := l.Decision
		from, isOpen := open[d.Session]
		if !isOpen || d.Session == t.Session || from.ID == tab || from.ProjectID != t.ProjectID {
			continue
		}
		if !w.held[holdKey(w.root, l)] && !countsForUser(d, true, w.off[d.Session], w.now) {
			continue
		}
		x := paneOf(w, l)
		x.From = &pane.Asker{Tab: from.ID, Name: from.Name, Order: barOrder(from)}
		others = append(others, x)
	}
	return others, t.Key == "main"
}

// tabLabel is how a notice names a tab: "tab 3 in decisions-revamp", "tab
// 3" at the top level, or "" when its number isn't known.
func tabLabel(t tabRecord) string {
	return pane.TabLabel(t.Number, t.ProjectName)
}

// paneTab is t as the pane is told it.
func paneTab(t tabRecord) pane.Tab {
	return pane.Tab{ID: t.ID, Number: t.Number, Name: t.Name, ProjectName: t.ProjectName, Key: t.Key, Claude: t.Kind == "claude" || t.State != ""}
}

// tabKey and tabBoardKey are what the connections of the decisions tab's two
// lists, what waits and the big picture, are kept under in place of a window:
// the tab is one for all of InOut and in none. h.windows has the session tab
// the user came to it from (Shown).
const (
	tabKey      = "tab:waiting"
	tabBoardKey = "tab:board"
)

// isTab is whether a connection's key is the decisions tab's.
func isTab(key string) bool { return key == tabKey || key == tabBoardKey }

// beingChecked is pane.BeingChecked for a stored decision.
func beingChecked(d *store.Decision) bool { return pane.IsBeingChecked(d.State, d.Checking) }

// inOverlay is whether the decisions tab lists a decision: one waiting for the user,
// one being checked, and an answer not yet sent or told. One in a hold of
// any kind isn't listed: the countdown line is where it is.
func inOverlay(d *store.Decision, held bool) bool {
	if held {
		return false
	}
	return beingChecked(d) || waitsForUser(d) || readyToSend(d)
}

// sessionNow is what a session record says the session is doing now: its
// now, or else its active plan step (that step's active sub-step when it
// has one), as a decision's context copy takes it.
func sessionNow(r *store.SessionRecord) string {
	if r.Now != nil && strings.TrimSpace(r.Now.Text) != "" {
		return strings.TrimSpace(r.Now.Text)
	}
	for _, item := range r.Plan {
		if item.Status != "active" {
			continue
		}
		for _, s := range item.Steps {
			if s.Status == "active" {
				return strings.TrimSpace(s.Text)
			}
		}
		return strings.TrimSpace(item.Text)
	}
	return ""
}

// overlayFor is what the decisions tab lists with the user on the tab owner: the
// sessions with an open blocked decision first (the owner's first among
// them), then the owner's session, then sessions with a tab open, then
// closed ones (which stay last), each newest first, with the holds
// running.
func overlayFor(w world, owner string, holds []deliver.Hold) *pane.Overlay {
	return overlayForRound(w, owner, holds, newOverlayMemo())
}

// The two lists and all their windows share these reads for one round.
type overlayMemo struct {
	sessions map[string]overlayNames
	projects map[string]*pane.ProjectSummary
}

func newOverlayMemo() overlayMemo {
	return overlayMemo{sessions: map[string]overlayNames{}, projects: map[string]*pane.ProjectSummary{}}
}

type overlayNames struct {
	summary, now, closed string
	done, total          int
}

// overlayForRound is overlayFor with the round's memo.
func overlayForRound(w world, owner string, holds []deliver.Hold, memo overlayMemo) *pane.Overlay {
	held := heldKeys(holds)
	open := bySession(w.tabs)
	ownerTab := w.tabs[owner]
	type group struct {
		g      pane.OverlayGroup
		ls     []store.Located
		owner  bool
		none   bool // decisions with no session, listed last
		hold   bool // holds up work: an open blocked decision the user has to answer
		newest time.Time
	}
	groups := map[string]*group{}
	var gs []*group
	for _, l := range w.every {
		d := l.Decision
		if !inOverlay(d, held[holdKey(w.root, l)]) {
			continue
		}
		// Only what waits is folded away: an answer not sent yet stays.
		off := ""
		if waitsForUser(d) {
			off = w.off[d.Session]
		}
		key := d.Session + "|" + off
		g := groups[key]
		if g == nil {
			g = &group{g: pane.OverlayGroup{Session: d.Session, Off: off}}
			t, isOpen := open[d.Session]
			switch {
			case d.Session != "" && d.Session == ownerTab.Session:
				g.owner, t, isOpen = true, ownerTab, true
			case d.Session == "":
				// Nowhere to send them or go: one group of their own.
				g.none, isOpen = true, false
				g.g.Name = "no session"
			}
			switch {
			case g.none:
			case isOpen:
				g.g.Tab = paneTab(t)
				g.g.Name = t.Name
			default:
				g.g.Closed = true
			}
			groups[key] = g
			gs = append(gs, g)
		}
		g.ls = append(g.ls, l)
		if holdsUpWork(d) {
			g.hold = true
		}
		if at := calls.CreatedAt(d); at.After(g.newest) {
			g.newest = at
		}
	}
	since := sinceLines(w)
	for _, g := range gs {
		g.g.Since = since(g.g.Session)
		sort.SliceStable(g.ls, func(i, j int) bool { return newerFirst(g.ls[i].Decision, g.ls[j].Decision) })
		sort.SliceStable(g.ls, func(i, j int) bool {
			return holdsUpWork(g.ls[i].Decision) && !holdsUpWork(g.ls[j].Decision)
		})
		for _, l := range g.ls {
			// A held decision isn't listed, so none here is holding.
			g.g.Decisions = append(g.g.Decisions, toPane(w.root, l))
		}
		names, ok := memo.sessions[g.g.Session]
		if !ok {
			// Blocked decisions lead g.ls, so find the newest by date.
			newest := g.ls[0]
			for _, l := range g.ls[1:] {
				if newerFirst(l.Decision, newest.Decision) {
					newest = l
				}
			}
			folder := filepath.Join(w.root, newest.Repo)
			if g.g.Session != "" {
				if r, err := store.ReadSession(folder, g.g.Session); err == nil && r != nil {
					names.summary = strings.TrimSpace(r.Summary)
					names.now = sessionNow(r)
					names.total = len(r.Plan)
					for _, item := range r.Plan {
						if item.Status == "done" {
							names.done++
						}
					}
				}
			}
			if names.summary == "" && newest.Decision.Context != nil {
				names.summary = newest.Decision.Context.Summary
			}
			// Whether a session is closed is the same for every owner.
			if g.g.Closed {
				names.closed = closedName(w, folder, g.g.Session, g.ls)
			}
			memo.sessions[g.g.Session] = names
		}
		g.g.Project = memo.project(w, w.tabs[g.g.Tab.ID], open, held)
		g.g.Summary = names.summary
		g.g.Now = names.now
		g.g.PlanDone, g.g.PlanTotal = names.done, names.total
		if !g.g.Closed {
			t := w.tabs[g.g.Tab.ID]
			g.g.Role, g.g.State, g.g.StateSince = t.Role, t.State, t.Since
		}
		if g.g.Closed {
			g.g.Name = names.closed
		}
	}
	sort.SliceStable(gs, func(i, j int) bool {
		a, b := gs[i], gs[j]
		if a.g.Off != b.g.Off {
			return a.g.Off < b.g.Off // "" first
		}
		if a.none != b.none {
			return b.none
		}
		if a.g.Closed != b.g.Closed {
			return !a.g.Closed
		}
		if a.hold != b.hold {
			return a.hold
		}
		if a.owner != b.owner {
			return a.owner
		}
		if !a.newest.Equal(b.newest) {
			return a.newest.After(b.newest)
		}
		return a.g.Session < b.g.Session
	})
	o := &pane.Overlay{Groups: []pane.OverlayGroup{}}
	for session, t := range open {
		if o.Open == nil {
			o.Open = map[string]pane.Tab{}
		}
		o.Open[session] = paneTab(t)
	}
	for _, g := range gs {
		o.Groups = append(o.Groups, g.g)
	}
	for _, hd := range holds {
		h := pane.Hold{ID: hd.ID, Owner: hd.Owner, Session: hd.Session, Decisions: slices.Clone(hd.IDs), Keys: slices.Clone(hd.Keys), Until: hd.Until, Kind: hd.Kind}
		if hd.Tab != "" {
			t := w.tabs[hd.Tab]
			h.Tab = paneTab(t)
			h.Tab.ID = hd.Tab
		}
		o.Holds = append(o.Holds, h)
	}
	return o
}

// sinceLines is each session's since line (SinceLine) for its heading,
// counted from every decision of the session, waiting or not, with what
// replaced them looked for in the session's own store folder.
func sinceLines(w world) func(session string) string {
	if len(w.lookedAt) == 0 {
		return func(string) string { return "" }
	}
	now := w.now
	if now.IsZero() {
		now = time.Now()
	}
	bySession := map[string][]*store.Decision{}
	byRepo := map[string][]*store.Decision{}
	repoOf := map[string]string{}
	for _, l := range w.every {
		d := l.Decision
		byRepo[l.Repo] = append(byRepo[l.Repo], d)
		if d.Session == "" || w.lookedAt[d.Session].IsZero() {
			continue
		}
		bySession[d.Session] = append(bySession[d.Session], d)
		if _, ok := repoOf[d.Session]; !ok {
			repoOf[d.Session] = l.Repo
		}
	}
	return func(session string) string {
		at := w.lookedAt[session]
		if session == "" || at.IsZero() {
			return ""
		}
		return SinceLine(bySession[session], byRepo[repoOf[session]], at, now)
	}
}

// holdsUpWork is whether a decision is one the user has to answer that Claude
// has said is blocking its work (the rule is pane's, shared with the rows).
func holdsUpWork(d *store.Decision) bool {
	return pane.HoldsUpWork(d.Waiting, d.Section, d.State)
}

// newerFirst orders decisions newest first, by when they were added, then
// by number.
func newerFirst(a, b *store.Decision) bool {
	ta, tb := calls.CreatedAt(a), calls.CreatedAt(b)
	if !ta.Equal(tb) {
		return ta.After(tb)
	}
	return a.Number > b.Number
}

// closedName names a session with no tab open as everyFor does: its
// session record's title, else the group of its first decision, else its
// id. A name from the group gets the session's first 8 characters too, as
// several sessions can share a group.
func closedName(w world, folder, session string, ls []store.Located) string {
	if w.title != nil {
		if title := w.title(folder, session); title != "" {
			return title
		}
	}
	first := ls[0].Decision
	for _, l := range ls[1:] {
		if l.Decision.Number < first.Number {
			first = l.Decision
		}
	}
	if first.Group != "" {
		return first.Group + " · " + cut(session, 8)
	}
	return "session " + cut(session, 8)
}

// cachedFile is one decision file as the cache last read it: its size and
// time then, and the decision, nil when it never parsed.
type cachedFile struct {
	size  int64
	mtime time.Time
	d     *store.Decision
}

// everyCache is store.Every that remembers each file it read and reads one
// again only when its size or time changed, so a pick re-reads one file
// rather than every decision. Safe to call from more than one goroutine: a
// call waits for one already running.
type everyCache struct {
	mu    sync.Mutex
	files map[string]cachedFile // by path
	// read reads one decision. A field so a test can count the reads.
	read func(dir, id string) (*store.Decision, error)
}

func newEveryCache() *everyCache {
	return &everyCache{
		files: map[string]cachedFile{},
		read:  func(dir, id string) (*store.Decision, error) { return store.Open(dir).Read(id) },
	}
}

// decisionFile is a decision's file name, as store lists them.
var decisionFile = onuse.Pattern(`^d(\d+)\.json$`)

// Every is store.Every, in the same order and with the same count of files
// that couldn't be read. A file that fails to parse after it read well
// (half-written) keeps its last good copy and is tried again next call; one
// that never parsed counts as unreadable until it changes. Each call hands
// out its own copy of each decision, so a caller changing one can't change
// the cache.
func (c *everyCache) Every(home string) ([]store.Located, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	root := store.Root(home)
	folders, err := store.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		clear(c.files)
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var out []store.Located
	unreadable := 0
	present := map[string]bool{}
	for _, f := range folders {
		name := f.Name()
		if !f.IsDir() || strings.HasPrefix(name, "tmp-") || strings.HasPrefix(name, "replay-") {
			continue
		}
		dir := filepath.Join(root, name)
		entries, err := store.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		var ds []*store.Decision
		for _, e := range entries {
			if !decisionFile().MatchString(e.Name()) {
				continue
			}
			path := filepath.Join(dir, e.Name())
			info, err := os.Lstat(path)
			if err != nil {
				// Gone since the folder was listed.
				continue
			}
			present[path] = true
			hit, known := c.files[path]
			if !known || hit.size != info.Size() || !hit.mtime.Equal(info.ModTime()) {
				d, err := c.read(dir, strings.TrimSuffix(e.Name(), ".json"))
				switch {
				case err == nil:
					hit = cachedFile{size: info.Size(), mtime: info.ModTime(), d: d}
				case known && hit.d != nil:
					// Half-written: keep the last good copy and its old size
					// and time, so the next call reads it again.
				default:
					hit = cachedFile{size: info.Size(), mtime: info.ModTime()}
				}
				c.files[path] = hit
			}
			if hit.d == nil {
				unreadable++
				continue
			}
			d := *hit.d
			ds = append(ds, &d)
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i].Number < ds[j].Number })
		for _, d := range ds {
			out = append(out, store.Located{Repo: name, Decision: d})
		}
	}
	for path := range c.files {
		if !present[path] {
			delete(c.files, path)
		}
	}
	return out, unreadable, nil
}

// openOf is the decision a "decision:<folder>/<id>" view names, sent with
// it so the pane can open it whatever its own lists carry; nil for any
// other view or one that isn't there.
func openOf(w world, view string) *pane.Decision {
	ref, ok := strings.CutPrefix(view, "decision:")
	if !ok {
		return nil
	}
	cut := strings.LastIndex(ref, "/")
	if cut < 0 {
		return nil
	}
	folder, id := ref[:cut], ref[cut+1:]
	for _, l := range w.every {
		if l.Decision.ID == id && filepath.Join(w.root, l.Repo) == folder {
			d := paneOf(w, l)
			return &d
		}
	}
	return nil
}

// boardFor is what the big picture lists: Waiting's groups with no
// owner first, kept together by project in the order each project first
// comes, each with its place, and Claude's calls with theirs.
func boardFor(w world, holds []deliver.Hold, memo overlayMemo, calls []pane.Call) *pane.Overlay {
	o := overlayForRound(w, "", holds, memo)
	open := bySession(w.tabs)
	first := map[string]int{}
	for i := range o.Groups {
		g := &o.Groups[i]
		d := g.Decisions[0]
		p := placeOf(open, g.Session, d.Project, d.Folder)
		g.Place = &p
		if _, ok := first[p.Project]; !ok {
			first[p.Project] = len(first)
		}
	}
	sort.SliceStable(o.Groups, func(i, j int) bool {
		return first[o.Groups[i].Place.Project] < first[o.Groups[j].Place.Project]
	})
	o.Calls = make([]pane.Call, len(calls))
	for i, c := range calls {
		p := placeOf(open, c.Session, c.Project, c.Folder)
		c.Place = &p
		o.Calls[i] = c
	}
	return o
}

// placeOf is where a session is for the big picture: its tab's InOut
// project and key, else the project stored on its decision, else the
// tab's repository, else the repository of the store folder it was read
// from.
func placeOf(open map[string]tabRecord, session, project, folder string) pane.Place {
	if t, ok := open[session]; ok && session != "" {
		switch {
		case t.ProjectName != "":
			return pane.Place{Project: t.ProjectName, Key: t.Key}
		case project != "":
			return pane.Place{Project: repoLabel(project), Key: t.Key}
		case t.Project != "":
			return pane.Place{Project: repoLabel(t.Project), Key: t.Key}
		}
		return pane.Place{Project: store.RepoName(filepath.Base(folder)), Key: t.Key}
	}
	if project != "" {
		return pane.Place{Project: repoLabel(project)}
	}
	return pane.Place{Project: store.RepoName(filepath.Base(folder))}
}

// repoLabel is how a heading says project: a repository's folder by its
// name, any other folder from ~, and a name that isn't a folder as it is.
func repoLabel(project string) string {
	if !filepath.IsAbs(project) {
		return project
	}
	if _, err := os.Stat(filepath.Join(project, ".git")); err == nil {
		return filepath.Base(project)
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(project, home+string(filepath.Separator)); ok {
			return "~" + string(filepath.Separator) + rest
		}
	}
	return project
}
