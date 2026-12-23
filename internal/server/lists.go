package server

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"slices"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// This file is plugins' lists: the rows each list shows, kept here as
// decorations are and sent to every window, which drops the list from them
// with no round trip, and the row A picks, told to the list's plugin.

// listRowsMax is the most rows a list holds.
const listRowsMax = 500

// listRows is the rows plugin set in one of its lists.
type listRows struct {
	plugin string
	rows   []protocol.ListRow
	note   string // after the list's title
}

// listNoteMax is the most characters of a list's note.
const listNoteMax = 30

// listMarkWidth is the most cells of a row's mark.
const listMarkWidth = 2

// rowsMessage is the list-rows message for list id.
func rowsMessage(id string, rows []protocol.ListRow, note string) protocol.Message {
	return protocol.Message{Type: protocol.TypeListRows, List: id, ListRows: slices.Clone(rows), ListNote: note}
}

// ownList checks that list id is one plugin c declares.
func (s *Server) ownList(c plugin.Caller, id string) error {
	if p, _, ok := s.host.Catalogue().List(id); !ok || p.Manifest.ID != c.Plugin {
		return &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("the plugin has no list %q", id)}
	}
	return nil
}

// cleanRows is rows made safe to show, or why they are refused. A row's
// when comes in unix seconds and goes to windows in unix milliseconds.
func cleanRows(rows []protocol.ListRow, groups []plugin.ListGroup) ([]protocol.ListRow, error) {
	if len(rows) > listRowsMax {
		return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("a list has at most %d rows", listRowsMax)}
	}
	seen := map[string]bool{}
	out := make([]protocol.ListRow, 0, len(rows))
	for _, r := range rows {
		if r.ID == "" || seen[r.ID] {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("row id %q: each row needs an id of its own", r.ID)}
		}
		seen[r.ID] = true
		if r.Style != "" && !slices.Contains(decorationStyles, r.Style) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("style %q: want muted, accent, needs-you, working, done or running", r.Style)}
		}
		if r.MarkStyle != "" && !slices.Contains(decorationStyles, r.MarkStyle) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("markStyle %q: want muted, accent, needs-you, working, done or running", r.MarkStyle)}
		}
		if r.Group != "" && !slices.ContainsFunc(groups, func(g plugin.ListGroup) bool { return g.ID == r.Group }) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("group %q: not one of the list's groups", r.Group)}
		}
		when := r.When // unix seconds from the plugin, as every time in the API
		if when <= 0 || when > math.MaxInt64/1000 {
			when = 0
		}
		out = append(out, protocol.ListRow{ID: r.ID, Text: pluginText(r.Text), Detail: pluginText(r.Detail),
			When: when * 1000, Style: r.Style, Project: r.Project, New: r.New,
			Tab: r.Tab, Mark: ansi.Truncate(pluginText(r.Mark), listMarkWidth, ""), MarkStyle: r.MarkStyle, Group: r.Group})
	}
	return out, nil
}

// registerListMethods adds list/set and list/close.
func (s *Server) registerListMethods() {
	m := s.pluginMethods
	m["list/set"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			List string             `json:"list"`
			Rows []protocol.ListRow `json:"rows"`
			Note string             `json:"note"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if err := s.ownList(c, p.List); err != nil {
			return nil, err
		}
		var groups []plugin.ListGroup
		if _, l, ok := s.host.Catalogue().List(p.List); ok {
			groups = l.Groups
		}
		rows, err := cleanRows(p.Rows, groups)
		if err != nil {
			return nil, err
		}
		s.plugMu.Lock()
		defer s.plugMu.Unlock()
		// Checked under plugMu, as the plugin going clears under it.
		if !s.running(c.Plugin) {
			return nil, notRunning(c.Plugin)
		}
		note := pluginText(p.Note)
		if r := []rune(note); len(r) > listNoteMax {
			note = string(r[:listNoteMax])
		}
		s.lists[p.List] = &listRows{plugin: c.Plugin, rows: rows, note: note}
		msg := rowsMessage(p.List, rows, note)
		for _, w := range s.windows() {
			w.send(msg)
		}
		return nil, nil
	}
	m["list/close"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			List string `json:"list"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if err := s.ownList(c, p.List); err != nil {
			return nil, err
		}
		s.plugMu.Lock()
		defer s.plugMu.Unlock()
		if !s.running(c.Plugin) {
			return nil, notRunning(c.Plugin)
		}
		for _, w := range s.windows() {
			w.send(protocol.Message{Type: protocol.TypeListClose, List: p.List})
		}
		return nil, nil
	}
}

// sendListsTo sends window c the rows of every list the plugins declare,
// none for a list with no rows set, so a window that connects again drops
// rows it had from before.
func (s *Server) sendListsTo(c *client) {
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	for _, p := range s.host.Catalogue().Plugins {
		for _, l := range p.Lists {
			var rows []protocol.ListRow
			note := ""
			if kept := s.lists[l.ID]; kept != nil {
				rows, note = kept.rows, kept.note
			}
			c.send(rowsMessage(l.ID, rows, note))
		}
	}
}

// listsGone drops plugin id's rows, as its process has gone, and tells
// every window its lists are empty.
func (s *Server) listsGone(id string) {
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	for list, kept := range s.lists {
		if kept.plugin != id {
			continue
		}
		delete(s.lists, list)
		for _, w := range s.windows() {
			w.send(rowsMessage(list, nil, ""))
		}
	}
}

// listChosen is A picking a row of a plugin's list in window c, with Enter
// (or a click) or one of the list's keys: the list's plugin is told. A row
// the list no longer has, or a key it hasn't, is ignored. With an ID the window
// waits for the tab the plugin goes to: it's told when there's none to come.
func (c *client) listChosen(m protocol.Message) {
	s := c.srv
	_, list, ok := s.host.Catalogue().List(m.List)
	if !ok || m.ListKey != "enter" && !slices.ContainsFunc(list.Keys, func(k plugin.ListKey) bool { return k.Key == m.ListKey }) {
		c.noneChosen(m.ID)
		return
	}
	s.plugMu.Lock()
	kept := s.lists[m.List]
	has := kept != nil && slices.ContainsFunc(kept.rows, func(r protocol.ListRow) bool { return r.ID == m.Row })
	s.plugMu.Unlock()
	if !has {
		c.noneChosen(m.ID)
		return
	}
	s.used(c) // A picked here
	told := map[string]string{
		"list": m.List, "row": m.Row, "key": m.ListKey, "tab": s.toldTab(m.Tab), "window": c.name,
	}
	if m.ID != "" {
		told["ask"] = c.askFor(m.ID)
	}
	// Plugins know a float as its tab.
	if err := s.host.Send(kept.plugin, "list/chosen", told); err != nil {
		if m.ID != "" {
			c.fail(m.ID, noAnswer(kept.plugin))
		}
		log.Printf("server: plugin %s wasn't told row %s of %s was chosen: %v", kept.plugin, m.Row, m.List, err)
	}
}

// askFor is the window's ask as a plugin gets it, to give back in tab/goto
// (see goToFor); "" for none.
func (c *client) askFor(ask string) string {
	if ask == "" {
		return ""
	}
	return c.name + "/" + ask
}

// noAnswer is what a window waiting for plugin id's tab is told when it can't
// be asked.
func noAnswer(id string) string { return "The " + id + " plugin didn't answer" }

// noneChosen answers ask, a row picked that no tab will come of.
func (c *client) noneChosen(ask string) {
	if ask != "" {
		c.fail(ask, "That's not in the list any more")
	}
}

// listOpened is A dropping a plugin's list in window c: the list's plugin
// is told, so it can bring the rows for that tab up to date. A list nobody
// declares is ignored.
func (c *client) listOpened(m protocol.Message) {
	s := c.srv
	p, _, ok := s.host.Catalogue().List(m.List)
	if !ok {
		return
	}
	// Plugins know a float as its tab.
	if err := s.host.Send(p.Manifest.ID, "list/opened", map[string]string{
		"list": m.List, "tab": s.toldTab(m.Tab), "window": c.name,
	}); err != nil {
		log.Printf("server: plugin %s wasn't told list %s was opened: %v", p.Manifest.ID, m.List, err)
	}
}
