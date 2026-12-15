package server

// This file is plugins' space tabs: a plugin's own kind of floating
// terminal in a tab's floating space, running the space's program, one per
// tab and space.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// spaceOf is a space tab's Space: "<plugin id>/<space id>".
func spaceOf(pluginID, space string) string { return pluginID + "/" + space }

// OpenSpace returns owner's space tab of plugin pluginID's space sp,
// starting one when there is none: a float of owner, named sp.Title,
// running sp.Command in dir (the plugin's folder) with env added to its
// environment, and INOUT_SPACE_OWNER, INOUT_SPACE_ID and INOUT_SPACE_DIR
// (owner's folder now, where its floating terminal starts) after it. Asks for
// one owner are taken one at a time with NewFloat's and OpenPin's, so two
// asks make one space tab. A popover is a space here too: one per owner and
// space, kept running while the window hides it. The project's notes are one
// per project (notestab.go), so they may be another tab's.
func (ts *Tabs) OpenSpace(owner, pluginID, dir string, sp plugin.Space, env []string) (*Tab, error) {
	if len(sp.Command) == 0 {
		return nil, errors.New("a space tab needs a program to run")
	}
	space := spaceOf(pluginID, sp.ID)
	unlock := ts.lockFloat(owner)
	defer unlock()
	if space == projectNotesSpace {
		// One for the project, not one for each of its tabs.
		ts.notesMu.Lock()
		defer ts.notesMu.Unlock()
		if o := ts.Get(owner); o != nil && o.Record.FloatOf == "" {
			if tab, err := ts.projectNotes(o.Record.ProjectID); tab != nil || err != nil {
				return tab, err
			}
		}
	}
	ts.mu.Lock()
	o := ts.tabs[owner]
	if o == nil || o.tab.Record.FloatOf != "" {
		ts.mu.Unlock()
		return nil, errors.New("no such tab for a floating terminal")
	}
	ownerTab := o.tab
	for _, e := range ts.tabs {
		if e.tab.Record.FloatOf == owner && e.tab.Record.Space == space {
			tab := e.tab
			ts.mu.Unlock()
			return &tab, nil
		}
	}
	for _, r := range ts.pending {
		if r.FloatOf == owner && r.Space == space {
			ts.mu.Unlock()
			return nil, errors.New("that space tab is still being brought back")
		}
	}
	for _, r := range ts.heldAside {
		if r.FloatOf == owner && r.Space == space {
			ts.mu.Unlock()
			return nil, errors.New("that space tab is running but can't be reached")
		}
	}
	ts.mu.Unlock()
	env = append(slices.Clone(env), "INOUT_SPACE_OWNER="+owner, "INOUT_SPACE_ID="+sp.ID,
		"INOUT_SPACE_DIR="+liveCwd(&ownerTab))
	rec := store.TabRecord{ID: newID(), Kind: "command", Cwd: usableDir(dir), Name: sp.Title, Renamed: true,
		Argv: slices.Clone(sp.Command), Env: env, FloatOf: owner, Space: space}
	tab, err := ts.add(rec, "", false)
	if err == nil && ts.Get(owner) == nil {
		ts.Close(tab.Record.ID) // the owner closed while it started
	}
	return tab, err
}

// spaceTab is owner's space tab of space ("<plugin id>/<space id>"), or nil.
func (ts *Tabs) spaceTab(owner, space string) *Tab {
	for _, tab := range ts.List() {
		if tab.Record.FloatOf == owner && tab.Record.Space == space {
			return tab
		}
	}
	return nil
}

// openSpace opens owner's space tab of space id, whichever plugin has it.
func (s *Server) openSpace(owner, id string) (*Tab, error) {
	p, sp, ok := s.host.Catalogue().Space(id)
	if !ok {
		return nil, fmt.Errorf("no plugin has the space %q", id)
	}
	env, err := pluginEnv(p.Manifest)
	if err != nil {
		return nil, err
	}
	sp.Title, sp.Command = pluginText(sp.Title), p.Manifest.Argv(sp.Command)
	return s.tabs.OpenSpace(owner, p.Manifest.ID, p.Manifest.Dir, sp, env)
}

// closeStraySpaces closes every space tab whose plugin isn't in the
// catalogue (removed, turned off or refused), or no longer declares that
// space, once the host has built its catalogue.
func (s *Server) closeStraySpaces() {
	if !s.catalogueLoaded.Load() {
		return
	}
	cat := s.host.Catalogue()
	for _, tab := range s.tabs.List() {
		space := tab.Record.Space
		if space == "" {
			continue
		}
		id, sp, _ := strings.Cut(space, "/")
		if p := cat.Find(id); p != nil && slices.ContainsFunc(p.Spaces, func(x plugin.Space) bool { return x.ID == sp }) {
			continue
		}
		go s.tabs.Close(tab.Record.ID) // Close writes to the holder, which a stuck program may not read
	}
}

// spaceParams are the params of space/open, space/close and space/hide.
type spaceParams struct {
	Tab   string `json:"tab"`
	Space string `json:"space"`
}

// registerSpaceMethods adds space/open, space/close and space/hide. The host has
// already checked the space is the caller's own.
func (s *Server) registerSpaceMethods() {
	m := s.pluginMethods
	m["space/open"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p spaceParams
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		owner, _, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		if pl, _, ok := s.host.Catalogue().Space(p.Space); !ok || pl.Manifest.ID != c.Plugin {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no space %q", p.Space)}
		}
		tab, err := s.openSpace(owner.Record.ID, p.Space)
		if err != nil {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		}
		// The window A last typed in shows it, when that window is on the tab.
		if w := s.lastUsed(); w != nil && w.onNow() == owner.Record.ID {
			s.sendTabsTo([]*client{w}) // it learns of the space tab before showing it
			w.send(protocol.Message{Type: protocol.TypeSpace, Tab: tab.Record.ID})
		}
		return nil, nil
	}
	m["space/close"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p spaceParams
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		owner, _, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		if tab := s.tabs.spaceTab(owner.Record.ID, spaceOf(c.Plugin, p.Space)); tab != nil {
			s.tabs.Close(tab.Record.ID)
		}
		return nil, nil
	}
	m["space/hide"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p spaceParams
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		owner, _, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		noSpace := &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no popover %q open", p.Space)}
		pl, sp, ok := s.host.Catalogue().Space(p.Space)
		if !ok || pl.Manifest.ID != c.Plugin || sp.Kind != plugin.SpaceKindPopover {
			return nil, noSpace
		}
		tab := s.tabs.spaceTab(owner.Record.ID, spaceOf(c.Plugin, p.Space))
		if tab == nil {
			return nil, noSpace
		}
		for _, w := range s.windows() {
			w.send(protocol.Message{Type: protocol.TypeSpaceHide, Tab: tab.Record.ID})
		}
		return nil, nil
	}
}
