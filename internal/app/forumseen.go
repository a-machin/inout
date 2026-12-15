package app

// This file is the forum row's "3 new" count clearing: the window tells
// the server when the forum is on show, and the server stops counting.

import (
	"github.com/AaronMachin/inout/internal/protocol"
)

// forumAsk is what the window last told the server it had seen: the
// project, and how many posts the server counted as new then.
type forumAsk struct {
	project string
	new     int
}

// shownForum is the project whose forum is the shown tab, ok false when
// another tab is.
func (m *Model) shownForum() (project string, ok bool) {
	t, known := m.tabInfo(m.Selection().Tab)
	if !known || t.Kind != "forum" {
		return "", false
	}
	return t.ProjectID, true
}

// forumNew is how many posts of project's forum the server counts as new.
func (m *Model) forumNew(project string) int {
	for _, p := range m.projects {
		if p.ID == project {
			return p.ForumNew
		}
	}
	return 0
}

// tellForumSeen sends TypeForumSeen for project, and notes the count it
// was sent for so the same news isn't sent again while the server's answer
// (a tabs message, which has the count at 0) is on its way.
func (b *listBlock) tellForumSeen(m *Model, project string) {
	m.send(protocol.Message{Type: protocol.TypeForumSeen, Project: project})
	b.forumAsked = forumAsk{project, m.forumNew(project)}
}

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
	b.pickersTabs(m) // the other thing column 2 does on one (movepicker.go)
	project, ok := m.shownForum()
	if !ok {
		return
	}
	n := m.forumNew(project)
	switch {
	case n == 0:
		b.forumAsked = forumAsk{}
	case b.forumAsked != forumAsk{project, n}:
		b.tellForumSeen(m, project)
	}
}
