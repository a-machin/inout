package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// The window is told which tabs an agent opened: not those from the user's own
// shell or window, and not a closed one that was reopened.
func TestTheWindowIsToldWhatAnAgentOpened(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller", "plain", "hookless")
	withSession(ts, ids["caller"], "sess-1")
	said := func(id string) bool {
		t.Helper()
		for _, info := range srv.tabsMessage(ts.List()).Tabs {
			if info.ID == id {
				return info.ByAgent
			}
		}
		t.Fatalf("no tab %s in the list", id)
		return false
	}
	open := func(caller string) string {
		t.Helper()
		id, fail := opCall(t, srv, "new-tab", caller, map[string]any{"kind": "shell"})
		if fail != "" {
			t.Fatal(fail)
		}
		return id
	}
	agents := open(ids["caller"])
	if !said(agents) {
		t.Error("a tab an agent opened isn't said to be")
	}
	ts.update(ids["hookless"], func(r *store.TabRecord) bool { r.Kind = "claude"; return true })
	if !said(open(ids["hookless"])) {
		t.Error("a tab opened by a Claude whose hooks say nothing isn't said to be an agent's")
	}
	if said(open(ids["plain"])) {
		t.Error("a tab opened from the user's own shell is said to be an agent's")
	}
	if own := mustNew(t, ts, "shell", dir, ""); said(own) {
		t.Error("a tab the user opened is said to be an agent's")
	}
	closeAndWait(t, ts, agents)
	again, err := ts.Reopen("", 0, "")
	must(t, err)
	if said(again.Tab.Record.ID) {
		t.Error("a tab the user reopened is said to be an agent's")
	}
}

// A project's main agent counts, though no session is said to have opened the
// one put above another.
func TestAProjectAnAgentStartsIsSaidToBe(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "claude", false)
	writeRole(t, "plain", "", "Dig.")
	inProject(ts, ids["caller"], "", roles.Harness, "", "")
	withSession(ts, ids["caller"], "sess-1")
	made, err := srv.makeProject(ids["caller"], projectCreateArgs{Name: "Recipe app", Shape: "single", Role: "plain"})
	must(t, err)
	if !ts.Get(made.Tab).Record.ByAgent {
		t.Error("the new project's session isn't said to be an agent's")
	}
	tab, err := ts.Open(ids["caller"], Opening{Kind: "shell", Unowned: true})
	must(t, err)
	if tab.Record.OpenedBy != nil || !tab.Record.ByAgent {
		t.Errorf("one no session may close: opened by %+v, by an agent %v", tab.Record.OpenedBy, tab.Record.ByAgent)
	}
}
