package app

// This file is what the palette opens on after RECENT: a few actions for the
// session, shell or project the user is on, each with its key.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/keys"
)

// paletteHere takes the rows for where the user is out of actions, as nothing
// is there twice.
func (m *Model) paletteHere(actions []palItem) (here, rest []palItem) {
	heading, wanted := m.hereActions()
	for _, a := range wanted {
		at := slices.IndexFunc(actions, func(it palItem) bool { return it.kind == palAction && it.action == a })
		if at < 0 {
			continue // it can't work here
		}
		it := actions[at]
		it.here = heading
		here = append(here, it)
	}
	return here, slices.DeleteFunc(slices.Clone(actions), func(it palItem) bool {
		return it.kind == palAction && slices.Contains(wanted, it.action)
	})
}

// hereActions is what the user is most likely to want where they are. There's
// none over another float, whose own keys are along the bottom.
func (m *Model) hereActions() (heading string, actions []keys.Action) {
	if len(m.shell.under) > 0 {
		return "", nil
	}
	t, at := m.focusedTab()
	which, fixed := m.fixedOf(t.ID)
	switch {
	case at < 0 || m.nothingOpen() || fixed:
		if m.viewed() == "" {
			return "THE TOP LEVEL", []keys.Action{keys.NewClaudeTab, keys.NewProject, keys.TopHarness, keys.Overview}
		}
		heading, actions = "THIS PROJECT", []keys.Action{keys.NewClaudeTab, keys.Harness, keys.Forum, keys.Board, keys.Changes, keys.ProjectSettings}
		own := map[string]keys.Action{"harness": keys.Harness, "forum": keys.Forum, "board": keys.Board}[which]
		return heading, slices.DeleteFunc(actions, func(a keys.Action) bool { return a == own })
	case hasClaude(t):
		heading, actions = "THIS SESSION", []keys.Action{keys.Changes, keys.Timeline}
	case otherAgent(t):
		heading, actions = "THIS SESSION", []keys.Action{keys.Changes, keys.CopyMode}
	default:
		heading, actions = "THIS SHELL", []keys.Action{keys.CopyMode, keys.Rewind}
	}
	if t.ProjectID == "" { // which has no changes of its own to show
		actions = slices.DeleteFunc(actions, func(a keys.Action) bool { return a == keys.Changes })
	}
	return heading, append(actions, keys.SplitPane, keys.RenameTab, keys.CloseTab)
}
