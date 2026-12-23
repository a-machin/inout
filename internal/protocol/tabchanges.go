package protocol

import (
	"bytes"
	"encoding/json"
	"slices"
)

// TabChanges makes each tab list for one window into what differs from the
// last it was sent. The zero value has sent nothing. Not safe for concurrent
// use: only what writes to the window uses it.
type TabChanges struct {
	ids              []string // in order; nil before the first list
	tabs             map[string][]byte
	projects, topbar []byte
}

// Next is what to send for the whole list m: m itself, or with Changes set
// only the tabs that changed, and Projects and Topbar only if they did. It
// compares what is encoded, so it doesn't matter what m shares with the last.
func (c *TabChanges) Next(m Message) Message {
	ids := make([]string, len(m.Tabs))
	tabs := make(map[string][]byte, len(m.Tabs))
	var changed []TabInfo
	for i, t := range m.Tabs {
		b, err := json.Marshal(t)
		if err != nil {
			c.Forget()
			return m
		}
		ids[i], tabs[t.ID] = t.ID, b
		if !bytes.Equal(b, c.tabs[t.ID]) {
			changed = append(changed, t)
		}
	}
	projects, err1 := json.Marshal(m.Projects)
	topbar, err2 := json.Marshal(m.Topbar)
	if err1 != nil || err2 != nil {
		c.Forget()
		return m
	}
	last := *c
	*c = TabChanges{ids: ids, tabs: tabs, projects: projects, topbar: topbar}
	sameProjects, sameTopbar := bytes.Equal(projects, last.projects), bytes.Equal(topbar, last.topbar)
	// None is left out of the JSON, as unchanged is, so going to none is told
	// with a whole list.
	if last.ids == nil || !slices.Equal(ids, last.ids) ||
		!sameProjects && len(m.Projects) == 0 || !sameTopbar && len(m.Topbar) == 0 {
		return m
	}
	m.Changes, m.Tabs = true, changed
	if sameProjects {
		m.Projects = nil
	}
	if sameTopbar {
		m.Topbar = nil
	}
	return m
}

// Forget has the next list sent whole, for when the last one didn't go.
func (c *TabChanges) Forget() { *c = TabChanges{} }

// TabLists is the window's end of TabChanges: it puts the whole list back
// together. The zero value has been sent nothing.
type TabLists struct {
	tabs     []TabInfo
	projects []ProjectInfo
	topbar   []Decoration
}

// Whole is m with the whole list in it when it is a tabs message, and m as it
// is when it isn't. The slices it gives are the caller's own.
func (l *TabLists) Whole(m Message) Message {
	if m.Type != TypeTabs {
		return m
	}
	if !m.Changes {
		l.tabs, l.projects, l.topbar = m.Tabs, m.Projects, m.Topbar
	} else {
		at := make(map[string]int, len(l.tabs))
		for i, t := range l.tabs {
			at[t.ID] = i
		}
		for _, t := range m.Tabs {
			if i, ok := at[t.ID]; ok {
				l.tabs[i] = t
			}
		}
		if len(m.Projects) > 0 {
			l.projects = m.Projects
		}
		if len(m.Topbar) > 0 {
			l.topbar = m.Topbar
		}
	}
	m.Changes = false
	m.Tabs, m.Projects, m.Topbar = slices.Clone(l.tabs), slices.Clone(l.projects), slices.Clone(l.topbar)
	return m
}
