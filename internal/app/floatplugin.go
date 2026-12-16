package app

// This file is the plugins' permanent tabs in the two floats (floatscope.go):
// a space whose manifest gives it the kind "tab" comes after InOut's own tabs
// in the float its scope names. Its program is the plugin's, and the server
// opens it as it does the notes.

import (
	"regexp"
	"slices"
	"strconv"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// scopeOf is the float that plugin space sp is a permanent tab of, ok being
// whether it's one at all.
func scopeOf(sp protocol.PluginSpace) (scope FloatScope, ok bool) {
	if sp.Scope == "project" {
		return ProjectFloat, sp.Kind == "tab"
	}
	return GlobalFloat, sp.Kind == "tab"
}

// spaceScope is scopeOf for the space with id, not ok for none.
func (m *Model) spaceScope(id string) (scope FloatScope, ok bool) {
	i := slices.IndexFunc(m.plugins.Spaces, func(sp protocol.PluginSpace) bool { return sp.ID == id })
	if i < 0 {
		return 0, false
	}
	return scopeOf(m.plugins.Spaces[i])
}

// pluginFloatTabs is the plugins' permanent tabs of scope's float.
func (m *Model) pluginFloatTabs(scope FloatScope) []FloatTab {
	var out []FloatTab
	for _, sp := range m.plugins.Spaces {
		if s, ok := scopeOf(sp); !ok || s != scope {
			continue
		}
		id, _ := m.spaceCommand(sp.ID)
		out = append(out, FloatTab{Name: sp.ID, Mark: sp.Icon, Title: sp.Title, Key: keys.Action(id), plugin: sp.Plugin,
			Find: func(m *Model, project string) string {
				i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool {
					return isSpaceTab(t) && t.Space == sp.Plugin+"/"+sp.ID && t.ProjectID == project
				})
				if i < 0 {
					return ""
				}
				return m.floats[i].ID
			},
			Ask: func(m *Model, project, id string) {
				m.send(protocol.Message{Type: protocol.TypeSpaceTab, ID: id, Project: project, Space: sp.ID})
			}})
	}
	return out
}

// isSpaceTab reports whether t is a plugin's permanent tab of a float.
func isSpaceTab(t protocol.TabInfo) bool {
	return t.Space != "" && t.FloatOf == "" && t.Kind != "notes"
}

// pluginTabsGone closes a float on a plugin's tab that no plugin has now,
// titles being what each was called (shownPluginTabs).
func (m *Model) pluginTabsGone(titles map[*scopeFloat]string) {
	m.takeDownFloats(func(x Float) bool {
		f, _ := x.(*scopeFloat)
		title, was := titles[f]
		if !was {
			return false
		}
		if _, still := f.named(m, f.on); still {
			return false
		}
		m.notice = title + " closed, as its plugin has gone"
		return true
	})
}

// shownPluginTabs is each float on a plugin's tab, with what that's called.
func (m *Model) shownPluginTabs() map[*scopeFloat]string {
	out := map[*scopeFloat]string{}
	for _, f := range m.scopesUp() {
		if t, _ := f.named(m, f.on); t.plugin != "" {
			out[f] = t.Title
		}
	}
	return out
}

// waitingCount finds how many things wait on A in what a plugin has in the
// top bar ("◆3 ◇2"), after the icon of its tab.
func waitingCount(icon, topbar string) int {
	found := regexp.MustCompile(regexp.QuoteMeta(icon) + `\s*(\d+)`).FindStringSubmatch(topbar)
	if found == nil {
		return 0
	}
	n, _ := strconv.Atoi(found[1])
	return n
}

// countTitle is a tab's title with how many wait in it, when any do.
func countTitle(title string, n int) string {
	if n == 0 {
		return title
	}
	return title + " " + strconv.Itoa(n)
}
