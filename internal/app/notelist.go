package app

// This file builds the rows of the notifications list: which entries show,
// in what order, with what symbol, and whether each is read. It draws nothing.

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// noteRow is one row of the list. A heading row has only Heading set.
type noteRow struct {
	Heading                         string
	Glyph, Kind, Who, What, Project string
	At                              int64  // unix milliseconds
	Relative, Unread                bool   // Relative: show the time as "2m" rather than a clock time
	Tab                             string // what to go to: a session, or a scratch shell
	ForumProject                    string // set on a folded forum row
	Count                           int    // entries a folded forum row stands for
	Closed                          bool   // its session has closed
	Together                        cause  // what stopped the sessions a row for all of them is about
}

// noteInput is what the rows are built from.
type noteInput struct {
	History  []protocol.Notification
	Tabs     []protocol.TabInfo
	Floats   []protocol.TabInfo // the shells and plugins' spaces, when Tabs hasn't them
	Projects []protocol.ProjectInfo
	Reads    noteReads
	Open     []string // the sessions A is looking at, which count as visited at Now
	Now      time.Time
	// Count is set when the rows are only for noteUnread to count: entries
	// that are read are left out, and those that aren't have no words and
	// are in no order. The count is drawn after every message, and the words
	// of a day's entries take most of the time.
	Count bool
}

// noteGlyph is the symbol for an entry.
func noteGlyph(n protocol.Notification) string {
	switch n.Kind {
	case protocol.NotifyNeedsYou:
		return "●"
	case protocol.NotifyLook:
		return "✦"
	case protocol.NotifyDone:
		return "✓"
	case protocol.NotifyStarted:
		return "◌"
	case protocol.NotifySignedOut, protocol.NotifyLimit:
		return "✗"
	case protocol.NotifyForum:
		return "#"
	case protocol.NotifyPlugin:
		// Entries carry the plugin's display name ("Decisions"), not its id.
		if strings.EqualFold(n.Plugin, decisionsPlugin) {
			return "◆"
		}
	}
	return "·"
}

// tabWho is who a session is in the list: its key and name, the key not
// said twice when the name already starts with it, or what a harness is.
func tabWho(projects []protocol.ProjectInfo, t protocol.TabInfo) string {
	if h := harnessWord(projects, t); h != "" {
		return h
	}
	key, name := cleanLine(t.Key), cleanLine(t.Name)
	switch {
	case key == "":
		return name
	case name == "":
		return key
	case strings.HasPrefix(strings.ToLower(name), strings.ToLower(key)):
		return name
	}
	return key + " " + name
}

// tabShort is who a session is where the row says what it wants or that it
// started: its key alone, or its name when it has none.
func tabShort(projects []protocol.ProjectInfo, t protocol.TabInfo) string {
	if key := cleanLine(t.Key); key != "" && harnessWord(projects, t) == "" {
		return key
	}
	return tabWho(projects, t)
}

// noteRows builds the list: tabs waiting on A pinned oldest first, then
// today's entries newest first.
func noteRows(in noteInput) []noteRow {
	reads := in.Reads
	if len(in.Open) > 0 {
		reads.Visited = make(map[string]int64, len(in.Reads.Visited)+len(in.Open))
		for k, v := range in.Reads.Visited {
			reads.Visited[k] = v
		}
		for _, id := range in.Open {
			reads.visit(id, in.Now.UnixMilli())
		}
	}
	every := tabRefs(in.Tabs, in.Floats)
	byID := make(map[string]*protocol.TabInfo, len(every))
	for _, t := range every {
		byID[t.ID] = t
	}
	names := make(map[string]string, len(in.Projects))
	for _, p := range in.Projects {
		names[p.ID] = projectLabel(in.Projects, p)
	}
	projectName := func(id string) string { return names[id] }
	// session is the tab an entry belongs to: a plugin's space stands for its
	// tab, and a scratch shell is its own.
	session := func(n protocol.Notification) string {
		if t, ok := byID[n.Tab]; ok {
			return standsFor(t)
		}
		return n.Tab
	}
	// tabProject is tab id's project: a scratch shell with none of its own,
	// such as a pin's, has its owner's.
	tabProject := func(id string) string {
		t := byID[id]
		if t == nil {
			return ""
		}
		if owner := byID[t.FloatOf]; t.ProjectID == "" && owner != nil {
			return owner.ProjectID
		}
		return t.ProjectID
	}
	// projectOf is the project an entry is about: its own Project, or for
	// entries written before that field existed, its session's project.
	projectOf := func(n protocol.Notification) string {
		if n.Project != "" {
			return n.Project
		}
		return tabProject(session(n))
	}
	// closed says an entry's session has gone. With no tabs at all (the list
	// hasn't arrived yet) none is taken to have closed.
	closed := func(tab string) bool {
		_, open := byID[tab]
		return tab != "" && len(every) > 0 && !open
	}
	forumNew := func(id string) int {
		for _, p := range in.Projects {
			if p.ID == id {
				return p.ForumNew
			}
		}
		return 0
	}

	var spaces []*protocol.TabInfo
	tabs := make([]*protocol.TabInfo, 0, len(every))
	for _, t := range every {
		if standsFor(t) != t.ID {
			spaces = append(spaces, t)
		} else {
			tabs = append(tabs, t)
		}
	}
	pinned := waitingIDs(tabs, spaces)

	// Each pinned session's newest entry in the history. A forum post carries
	// its poster's tab but isn't the session asking again.
	newest := make(map[string]int, len(pinned))
	for i := 0; i < len(in.History) && len(newest) < len(pinned); i++ {
		if in.History[i].Kind == protocol.NotifyForum {
			continue
		}
		id := session(in.History[i])
		if _, found := newest[id]; !found && slices.Contains(pinned, id) {
			newest[id] = i
		}
	}

	var rows []noteRow
	if len(pinned) > 0 {
		rows = append(rows, noteRow{Heading: "NEEDS YOU"})
	}
	// Sessions that one thing stopped are one row, where the first of them is.
	type together struct {
		row, n int
		first  *protocol.TabInfo
	}
	stopped := map[cause]*together{}
	for _, id := range pinned {
		t := byID[id]
		// A plugin space's own state counts when it is what is waiting.
		for _, f := range spaces {
			if f.FloatOf == id && f.NeedsAttention() && !t.NeedsAttention() {
				t = f
			}
		}
		if stopsAll(*t) {
			g := stopped[causeOf(*t)]
			if g == nil {
				g = &together{row: len(rows), first: t}
				stopped[causeOf(*t)] = g
				kind := protocol.NotifyLimit
				if signedOut(*t) {
					kind = protocol.NotifySignedOut
				}
				i := slices.IndexFunc(in.History, func(n protocol.Notification) bool { return n.Kind == kind && causeOfNote(n) == causeOf(*t) })
				rows = append(rows, noteRow{Glyph: "✗", Kind: kind, Together: causeOf(*t), Relative: true, Unread: i >= 0 && !reads.read(in.History[i], id)})
			}
			g.n++
			if r := &rows[g.row]; r.Tab == "" || t.Since < g.first.Since {
				g.first, r.At, r.Tab = t, t.Since*1000, id
			}
			if _, called := pluginCall(*t); t.Look == "" && called == "" {
				continue
			}
			also := *t // it waits for something else too, on a row of its own
			also.State, t = "", &also
		}
		row := noteRow{Who: tabShort(in.Projects, *byID[id]), Project: projectName(tabProject(id)), At: waitingSince(*t) * 1000, Relative: true, Tab: id}
		mark, called := pluginCall(*t)
		switch {
		case t.State == "needs_you":
			row.Glyph, row.Kind, row.What = "●", protocol.NotifyNeedsYou, t.NeedsYou
		case t.State == "error":
			row.Glyph, row.Kind, row.What = "✗", protocol.NotifyStopped, cmp.Or(t.Stopped, "error")
		case t.Look == "" && called != "":
			row.Glyph, row.Kind, row.What = mark, protocol.NotifyNeedsYou, called
		default:
			row.Glyph, row.Kind, row.What = "✦", protocol.NotifyLook, "flagged you: "+t.Look
		}
		// Bold if the newest entry for this session is unread. A full history
		// may have dropped the entry: then it goes by when the
		// session started waiting.
		i, found := newest[id]
		switch {
		case found:
			row.Unread = !reads.read(in.History[i], id)
		case len(in.History) >= notesKept:
			row.Unread = !reads.read(protocol.Notification{At: row.At}, id)
		}
		rows = append(rows, row)
	}

	for _, g := range stopped {
		rows[g.row].What = togetherText(*g.first, g.n, in.Now)
	}

	rows = append(rows, noteRow{Heading: "SINCE YOU LOOKED"})
	midnight := time.Date(in.Now.Year(), in.Now.Month(), in.Now.Day(), 0, 0, 0, 0, in.Now.Location()).UnixMilli()

	type fold struct{ read []protocol.Notification }
	forum := map[string]*fold{}
	var forumOrder []string
	var body []noteRow
	for _, n := range in.History {
		if n.At < midnight {
			continue
		}
		tab := session(n)
		if tab != "" && slices.Contains(pinned, tab) && (n.Kind == protocol.NotifyNeedsYou || n.Kind == protocol.NotifyLook) {
			continue
		}
		if (n.Kind == protocol.NotifySignedOut || n.Kind == protocol.NotifyLimit) && stopped[causeOfNote(n)] != nil {
			continue
		}
		if n.Kind == protocol.NotifyForum {
			p := projectOf(n)
			if p == "" {
				continue
			}
			if in.Count && n.At <= reads.Seen {
				continue
			}
			f := forum[p]
			if f == nil {
				f = &fold{}
				forum[p] = f
				forumOrder = append(forumOrder, p)
			}
			f.read = append(f.read, n) // split below, newest first
			continue
		}
		unread := !reads.read(n, tab)
		if in.Count {
			if unread && closed(tab) {
				unread = !reads.read(n, "")
			}
			if unread {
				body = append(body, noteRow{Kind: n.Kind, At: n.At, Tab: tab, Unread: true})
			}
			continue
		}
		who := n.Name
		if who == "" {
			who = n.Plugin
		}
		if t, ok := byID[tab]; ok {
			who = tabWho(in.Projects, *t)
			if n.Kind == protocol.NotifyStarted {
				who = tabShort(in.Projects, *t)
			}
		}
		row := noteRow{
			Glyph: noteGlyph(n), Kind: n.Kind, Who: who, What: n.Text,
			Project: projectName(projectOf(n)), At: n.At, Tab: tab,
			Unread: unread,
		}
		if closed(tab) {
			// Nothing will visit it now: without a visit from before it
			// closed, it reads once shown, as one with no session.
			row.Closed = true
			row.Unread = row.Unread && !reads.read(n, "")
		}
		body = append(body, row)
	}
	for _, p := range forumOrder {
		all := slices.Clone(forum[p].read)
		slices.SortStableFunc(all, func(a, b protocol.Notification) int { return int(b.At - a.At) })
		unread := 0
		for _, n := range all {
			if n.At > reads.Seen {
				unread++
			}
		}
		unread = min(unread, forumNew(p))
		groups := []struct {
			entries []protocol.Notification
			unread  bool
		}{{all[:unread], true}, {all[unread:], false}}
		for _, grp := range groups {
			g := grp.entries
			if len(g) == 0 {
				continue
			}
			body = append(body, noteRow{
				Glyph: "#", Kind: protocol.NotifyForum, Project: projectName(p), At: g[0].At,
				Unread: grp.unread, ForumProject: p, Count: len(g),
			})
		}
	}
	if in.Count {
		return append(rows, body...)
	}
	slices.SortStableFunc(body, func(a, b noteRow) int { return int(b.At - a.At) })
	return append(rows, body...)
}

// noteUnread is how many unread entry rows there are.
func noteUnread(rows []noteRow) int {
	n := 0
	for _, r := range rows {
		if r.Heading == "" && r.Unread {
			n++
		}
	}
	return n
}

func (m *Model) noteInput() noteInput {
	return noteInput{
		History:  m.focusNotes(m.notesAll),
		Tabs:     m.focusTabs(m.allTabs),
		Floats:   m.focusTabs(m.openFloats()),
		Projects: m.projects,
		Reads:    m.reads,
		Open:     m.looking(),
		Now:      m.now(),
	}
}

// whoOf is who a session is in a list of every project's tabs: tabWho, and a
// harness by what it is and whose.
func (m *Model) whoOf(t protocol.TabInfo) string {
	if harnessWord(m.projects, t) != "" {
		return m.harnessName(t)
	}
	return tabWho(m.projects, t)
}
