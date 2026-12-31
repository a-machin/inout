package server

// This file keeps the history of everything that would have shown as a toast
// or note, from every tab, for the notification centre: needs you, done, a
// Claude's look line, a file offered and a plugin's toast. Entries are kept
// newest first, saved in the background, and sent to every window as they
// come.

import (
	"cmp"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/progstatus"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// historyKept is how many entries the history keeps; older ones are dropped.
const historyKept = 500

// history is the list, saved to path.
type history struct {
	*keptList[protocol.Notification]
}

// newHistory loads path. A missing file or one that isn't a history gives
// an empty one (see loadKept).
func newHistory(path string) *history {
	h := &history{loadKept[protocol.Notification](path, "notification history", historyKept)}
	for i, n := range h.entries {
		if strings.HasPrefix(n.Text, "approve ") && n.Kind == protocol.NotifyNeedsYou { // from before those were cut down
			h.entries[i].Text = cmp.Or(claude.AskShown(n.Text), wants[progstatus.Permission])
		}
	}
	return h
}

// add puts n first, stamping it with the time if it has none, and returns it.
func (h *history) add(n protocol.Notification) protocol.Notification {
	if n.At == 0 {
		n.At = time.Now().UnixMilli()
	}
	h.push(n)
	return n
}

// record adds an entry of kind about tab id (or about none, with id "") to
// the history, with the tab's name and emoji as they are now, and tells
// every window. A plugin's space is its tab's, and a scratch shell its own.
// The entry's project is the tab's, or for a shell with none its owner's.
func (s *Server) record(kind, id, text, plugin string) {
	s.recordIn("", kind, id, text, plugin)
}

// recordIn is record for an entry about project, when it is known without
// the tab ("" takes the tab's project, if there is a tab).
func (s *Server) recordIn(project, kind, id, text, plugin string) {
	n := protocol.Notification{Kind: kind, Text: claude.OneLine(text), Plugin: plugin, Project: project}
	if id != "" {
		if tab := s.tabs.Get(s.newsTab(id)); tab != nil {
			n.Tab, n.Name, n.Emoji = tab.Record.ID, claude.OneLine(tab.Record.Name), tab.Record.Emoji
			if n.Project == "" {
				n.Project = tab.Record.ProjectID
			}
			if owner := s.tabs.Get(tab.Record.FloatOf); owner != nil && n.Project == "" {
				n.Project = owner.Record.ProjectID
			}
		} else {
			n.Tab = id
		}
	}
	s.recordEntry(n)
}

// newsTab is the tab an entry about id is under: its tab for a plugin's
// space, else id itself.
func (s *Server) newsTab(id string) string {
	if s.isShell(id) {
		return id
	}
	return s.lookTab(id)
}

// harnessTitle is what the window calls tab id's session when it's a harness,
// open or closed, and "" for any other. An entry keeps it, as once the tab has
// closed nothing else says it was one.
func (s *Server) harnessTitle(id string) string {
	if id == "" {
		return ""
	}
	var r store.TabRecord
	if tab := s.tabs.Get(id); tab != nil {
		r = tab.Record
	} else {
		for _, c := range s.tabs.ClosedTabs() {
			if c.Record.ID == id {
				r = c.Record
				break
			}
		}
	}
	switch {
	case r.Role == roles.Harness:
		return "Main harness"
	case r.Key == "main" && r.ProjectID != "":
		return "Project harness"
	}
	return ""
}

// recordEntry adds n and sends it to every window. A harness's goes by
// harnessTitle, not its tab's name.
func (s *Server) recordEntry(n protocol.Notification) {
	if title := s.harnessTitle(n.Tab); title != "" {
		n.Name = title
	}
	n = s.history.add(n)
	msg := protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}}
	for _, w := range s.windows() {
		w.send(msg)
	}
}

// firstLineOf is text's first line that isn't blank.
func firstLineOf(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// offeredPath is path as an offer's entry shows it: relative to the tab's
// folder when it is inside it.
func offeredPath(cwd, path string) string {
	if cwd != "" {
		if rel, err := filepath.Rel(cwd, path); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return path
}
