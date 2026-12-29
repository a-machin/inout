package app

// This file is the forum row's "3 new" count clearing: the window tells
// the server when the forum is on show, and the server stops counting.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// forumAsk is what the window last told the server it had seen: the newest
// post there was then, by its forum's project. It's the post and not how many
// are new, as the server may drop the answer (0 new) for a newer tabs message
// with the same count.
type forumAsk map[string]string

// shownForums is the projects whose forums are on show: in the project's
// float, and in the main area and its panes, which a float doesn't hide. One
// still being brought back has nothing to see.
func (m *Model) shownForums() (projects []string) {
	on := []string{m.Selection().Tab}
	if f := m.openScope(); f != nil {
		on = []string{f.tab, on[0]}
	}
	for _, p := range m.panes() {
		on = append(on, p.Tab)
	}
	for _, id := range on {
		if t, ok := m.tabInfo(id); ok && t.Kind == "forum" && !t.Returning && !slices.Contains(projects, t.ProjectID) {
			projects = append(projects, t.ProjectID)
		}
	}
	return projects
}

// forumNews is how many posts of project's forum the server counts as new,
// and the id of its newest, "" for none.
func (m *Model) forumNews(project string) (n int, latest string) {
	for _, p := range m.projects {
		if p.ID == project {
			if p.ForumLatest != nil {
				latest = p.ForumLatest.ID
			}
			return p.ForumNew, latest
		}
	}
	return 0, ""
}

// tellForumSeen sends TypeForumSeen for project, and notes the newest post
// it was sent for so the same news isn't sent again while the server's
// answer (a tabs message, which has the count at 0) is on its way. With no
// link nothing is sent, so nothing is noted.
func (b *listBlock) tellForumSeen(m *Model, project string) {
	if m.link != linkUp {
		return
	}
	m.send(protocol.Message{Type: protocol.TypeForumSeen, Project: project})
	_, latest := m.forumNews(project)
	if b.forumAsked == nil {
		b.forumAsked = forumAsk{}
	}
	b.forumAsked[project] = latest
}

// reconnected is the window having a new server connection: what was asked
// on the old one may never have got there, so it's asked again, and no
// session waits for a project asked for on it.
func (b *listBlock) reconnected() { b.forumAsked, b.pendingMove = nil, nil }

// forumSelected is the selection moving: when it lands on a forum tab,
// that forum is seen, and so are those in the panes beside it.
func (b *listBlock) forumSelected(m *Model, prev, now Selection) {
	if now.Tab == prev.Tab {
		return
	}
	if t, _ := m.tabInfo(now.Tab); t.Kind == "forum" && !t.Returning {
		b.tellForumSeen(m, t.ProjectID)
	}
	if m.panes() != nil {
		b.forumTabs(m)
	}
}

// forumTabs is a tabs message arriving: while the forum is shown, posts
// that came in since the last ask are seen too. A count of 0 is the server
// having cleared it, so the next post is news again.
func (b *listBlock) forumTabs(m *Model) {
	for _, project := range m.shownForums() {
		n, latest := m.forumNews(project)
		seen, told := b.forumAsked[project]
		switch {
		case n == 0:
			delete(b.forumAsked, project)
		case !told || seen != latest:
			b.tellForumSeen(m, project)
		}
	}
}
