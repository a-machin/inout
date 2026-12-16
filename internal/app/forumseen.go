package app

// This file is the forum row's "3 new" count clearing: the window tells
// the server when the forum is on show, and the server stops counting.

import (
	"github.com/AaronMachin/inout/internal/protocol"
)

// forumAsk is what the window last told the server it had seen: the
// project, and the id of its forum's newest post then. It's the post and
// not how many are new, as the server may drop the answer (0 new) for a
// newer tabs message with the same count.
type forumAsk struct {
	project string
	post    string
}

// shownForum is the project whose forum is the shown tab, in the project's
// float or else in the main area, ok false when another tab is.
func (m *Model) shownForum() (project string, ok bool) {
	if f := m.openScope(); f != nil && f.tab != "" {
		if t, _ := m.tabInfo(f.tab); t.Kind == "forum" {
			return t.ProjectID, true
		}
	}
	t, known := m.tabInfo(m.Selection().Tab)
	if !known || t.Kind != "forum" {
		return "", false
	}
	return t.ProjectID, true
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
	b.forumAsked = forumAsk{project, latest}
}

// reconnected is the window having a new server connection: what was asked
// on the old one may never have got there, so it's asked again, and no
// session waits for a project asked for on it.
func (b *listBlock) reconnected() { b.forumAsked, b.pendingMove = forumAsk{}, nil }

// forumSelected is the selection moving: when it lands on a forum tab,
// that forum is seen.
func (b *listBlock) forumSelected(m *Model, prev, now Selection) {
	if now.Tab == prev.Tab {
		return
	}
	if project, ok := m.shownForum(); ok {
		b.tellForumSeen(m, project)
	}
}

// forumTabs is a tabs message arriving: while the forum is shown, posts
// that came in since the last ask are seen too. A count of 0 is the server
// having cleared it, so the next post is news again.
func (b *listBlock) forumTabs(m *Model) {
	project, ok := m.shownForum()
	if !ok {
		return
	}
	n, latest := m.forumNews(project)
	switch {
	case n == 0:
		b.forumAsked = forumAsk{}
	case b.forumAsked != forumAsk{project, latest}:
		b.tellForumSeen(m, project)
	}
}
