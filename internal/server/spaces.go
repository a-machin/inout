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

	"github.com/AaronMachin/inout/internal/paths"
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
// (owner's folder now) after it. Asks for one owner are taken one at a time
// with OpenPin's, so two asks make one space tab. A popover is a space here
// too: one per owner and space, kept running while the window hides it.
func (ts *Tabs) OpenSpace(owner, pluginID, dir string, sp plugin.Space, env []string) (*Tab, error) {
	if len(sp.Command) == 0 {
		return nil, errors.New("a space tab needs a program to run")
	}
	space := spaceOf(pluginID, sp.ID)
	unlock := ts.lockFloat(owner)
	defer unlock()
	ts.mu.Lock()
	o := ts.tabs[owner]
	if o == nil || o.tab.Record.InFloat() {
		ts.mu.Unlock()
		return nil, errors.New("no such tab for a floating terminal")
	}
	ownerTab := o.tab
	for _, e := range ts.tabs {
		if e.tab.Record.FloatOf == owner && e.tab.Record.Space == space && !e.closing() {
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
// One that has been closed and is going doesn't count.
func (ts *Tabs) spaceTab(owner, space string) *Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, e := range ts.ordered() {
		if e.tab.Record.FloatOf == owner && e.tab.Record.Space == space && !e.closing() {
			tab := e.tab
			return &tab
		}
	}
	return nil
}

// closing says the tab has been closed and its program is going: hung up
// with no restart to follow. A tab being reloaded is hung up too, but it
// starts again, so it isn't closing. ts.mu must be held.
func (e *entry) closing() bool {
	return e.hungUp && (e.restart == nil || e.restart.closed)
}

// openSpace opens owner's space tab of space id, whichever plugin has it.
func (s *Server) openSpace(owner, id string) (*Tab, error) {
	p, sp, ok := s.host.Catalogue().Space(id)
	if !ok {
		return nil, fmt.Errorf("no plugin has the space %q", id)
	}
	if sp.Tab() {
		return nil, fmt.Errorf("%s is a tab of a float, not a tab's own space", pluginText(sp.Title))
	}
	env, err := pluginEnv(p.Manifest)
	if err != nil {
		return nil, err
	}
	sp.Title, sp.Command = pluginText(sp.Title), p.Manifest.Argv(sp.Command)
	return s.tabs.OpenSpace(owner, p.Manifest.ID, p.Manifest.Dir, sp, env)
}

// OpenSpaceTab returns the tab of plugin pluginID's space sp, which is a
// permanent tab of project's float, or of the global one with project "",
// starting it when there is none. It's like OpenSpace's, but belongs to no
// tab: it has INOUT_SPACE_SCOPE and, in a project, INOUT_SPACE_PROJECT in
// place of INOUT_SPACE_OWNER, and INOUT_SPACE_DIR is the project's folder, or
// the plugin's for a global one.
func (ts *Tabs) OpenSpaceTab(project, pluginID, dir string, sp plugin.Space, env []string) (*Tab, error) {
	if len(sp.Command) == 0 {
		return nil, errors.New("a space tab needs a program to run")
	}
	space := spaceOf(pluginID, sp.ID)
	unlock := ts.lockFloat(space + "@" + project)
	defer unlock()
	is := func(r store.TabRecord) bool { return r.SpaceTab() && r.Space == space && r.ProjectID == project }
	ts.mu.Lock()
	for _, e := range ts.tabs {
		if is(e.tab.Record) && !e.closing() {
			tab := e.tab
			ts.mu.Unlock()
			return &tab, nil
		}
	}
	for _, r := range ts.pending {
		if is(r) {
			ts.mu.Unlock()
			return nil, fmt.Errorf("%s is still being brought back", sp.Title)
		}
	}
	for _, r := range ts.heldAside {
		if is(r) {
			ts.mu.Unlock()
			return nil, fmt.Errorf("%s is running but can't be reached", sp.Title)
		}
	}
	ts.mu.Unlock()
	where := dir
	env = append(slices.Clone(env), "INOUT_SPACE_ID="+sp.ID, "INOUT_SPACE_SCOPE="+sp.Scope)
	if project != "" {
		where = paths.ProjectDir(project)
		env = append(env, "INOUT_SPACE_PROJECT="+project)
	}
	env = append(env, "INOUT_SPACE_DIR="+where)
	tab, err := ts.add(store.TabRecord{ID: newID(), Kind: "command", Cwd: usableDir(dir), Name: sp.Title, Renamed: true,
		Argv: slices.Clone(sp.Command), Env: env, ProjectID: project, Space: space}, "", false)
	if err == nil && project != "" && ts.inArchived(project) {
		ts.Close(tab.Record.ID) // archived while it started, so nothing else closes it
		return nil, errors.New("that project is archived")
	}
	return tab, err
}

// openSpaceTab opens the tab of space id, whichever plugin has it, in
// project's float, or the global one for a space that's there.
func (s *Server) openSpaceTab(project, id string) (*Tab, error) {
	p, sp, ok := s.host.Catalogue().Space(id)
	if !ok || !sp.Tab() {
		return nil, fmt.Errorf("no plugin has the tab %q", id)
	}
	if sp.Scope == plugin.ScopeGlobal {
		project = ""
	} else {
		pr, err := s.project(project)
		if err != nil {
			return nil, err
		}
		if pr.Archived {
			return nil, fmt.Errorf("%s is archived", pr.Name)
		}
	}
	env, err := pluginEnv(p.Manifest)
	if err != nil {
		return nil, err
	}
	sp.Title, sp.Command = pluginText(sp.Title), p.Manifest.Argv(sp.Command)
	return s.tabs.OpenSpaceTab(project, p.Manifest.ID, p.Manifest.Dir, sp, env)
}

// closeOldSpaceTabs closes the permanent tabs of the plugins ids, which have
// just been installed or updated: one runs on for as long as InOut does, and
// would go on being the old program. A window showing one asks for it again.
func (s *Server) closeOldSpaceTabs(ids []string) {
	for _, tab := range s.tabs.List() {
		of, _, _ := strings.Cut(tab.Record.Space, "/")
		if tab.Record.SpaceTab() && slices.Contains(ids, of) {
			go s.tabs.Close(tab.Record.ID)
		}
	}
}

// closeStraySpaces closes every space tab whose plugin isn't in the
// catalogue (removed, turned off or refused), or no longer declares that
// space, or declares it as a tab of a float and this one is a tab's own, or
// the other way round, once the host has built its catalogue. So is a tab of
// a float that runs another program than its plugin's: the plugin has become a
// built-in, or its folder has moved. A tab's own space is left on it, as an
// editor may be open there.
func (s *Server) closeStraySpaces() {
	if !s.catalogueLoaded.Load() {
		return
	}
	cat := s.host.Catalogue()
	for _, tab := range s.tabs.List() {
		space := tab.Record.Space
		if space == "" || runsNotes(tab.Record) {
			continue // the notes are no plugin's: restore ends any there shouldn't be
		}
		id, sp, _ := strings.Cut(space, "/")
		if p := cat.Find(id); p != nil && slices.ContainsFunc(p.Spaces, func(x plugin.Space) bool {
			return x.ID == sp && x.Tab() == tab.Record.SpaceTab() && (!x.Tab() ||
				(x.Scope == plugin.ScopeProject) == (tab.Record.ProjectID != "") && slices.Equal(tab.Record.Argv, p.Manifest.Argv(x.Command)))
		}) {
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

// ownSpace refuses space when it's a permanent tab of a float: A opens and
// leaves those, and no tab of the bar has one.
func (s *Server) ownSpace(space string) error {
	if _, sp, ok := s.host.Catalogue().Space(space); ok && sp.Tab() {
		return &plugin.Error{Code: plugin.CodeRefused, Message: fmt.Sprintf("%q is a tab of a float, not a tab's own space: use its command", space)}
	}
	return nil
}

// under reports whether the window is on tab id with a float or a page over it.
func (c *client) under(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed && c.base == id && (c.focused != id || c.covered)
}

// searchedFrom reports whether the window's search was opened from tab id and
// previews another, so A is still to go back to id.
func (c *client) searchedFrom(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return id != "" && c.greeted && !c.closed && c.searchFrom == id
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
		if err := s.ownSpace(p.Space); err != nil {
			return nil, err
		}
		if pl, _, ok := s.host.Catalogue().Space(p.Space); !ok || pl.Manifest.ID != c.Plugin {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no space %q", p.Space)}
		}
		tab, err := s.openSpace(owner.Record.ID, p.Space)
		if err != nil {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		}
		// The window A last typed in shows it, when that window is on the tab,
		// or once it's back there from a search.
		if w := s.lastUsed(); w != nil && (w.onNow() == owner.Record.ID || w.searchedFrom(owner.Record.ID)) {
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
		if err := s.ownSpace(p.Space); err != nil {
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
		if err := s.ownSpace(p.Space); err != nil {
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
