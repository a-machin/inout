package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
)

func TestMayTouch(t *testing.T) {
	caller := store.TabRecord{ID: "me", Repo: "/work/app", Claude: &claude.Session{ID: "s2"}}
	noSession := store.TabRecord{ID: "me", Repo: "/work/app"}
	float := store.TabRecord{ID: "fl", FloatOf: "me", Repo: "/work/app", Claude: &claude.Session{ID: "s3"}}
	opened := func(tab, session string) store.TabRecord {
		return store.TabRecord{ID: "t", Repo: "/work/app", OpenedBy: &store.Opener{Tab: tab, Session: session}}
	}
	for _, tc := range []struct {
		name           string
		op             string
		caller, target store.TabRecord
		want           error
	}{
		{"read in the same repo", "read-tab", caller, store.TabRecord{ID: "t", Repo: "/work/app"}, nil},
		{"read in another repo", "read-tab", caller, store.TabRecord{ID: "t", Repo: "/work/other"}, errOtherRepo},
		{"read a tab whose repo isn't known", "read-tab", caller, store.TabRecord{ID: "t"}, errRepoUnknown},
		{"read from a tab whose repo isn't known", "read-tab", store.TabRecord{ID: "me"}, store.TabRecord{ID: "t"}, errRepoUnknown},
		{"send to a tab this session opened", "send-tab", caller, opened("me", "s2"), nil},
		{"send to a tab another tab's session opened", "send-tab", caller, opened("other", "s9"), errNotOpenedHere},
		{"send to a tab this tab's earlier session opened", "send-tab", caller, opened("me", "s1"), errNotOpenedHere},
		{"send to a tab nobody opened", "send-tab", caller, store.TabRecord{ID: "t", Repo: "/work/app"}, errNotOpenedHere},
		{"send with no Claude session", "send-tab", noSession, opened("me", ""), errNotOpenedHere},
		{"close a tab this session opened", "close-tab", caller, opened("me", "s2"), nil},
		{"close a tab another session opened", "close-tab", caller, opened("other", "s9"), errNotOpenedHere},
		{"update the caller itself", "update-tab", caller, store.TabRecord{ID: "me"}, nil},
		{"update the caller itself with no Claude session", "update-tab", noSession, store.TabRecord{ID: "me"}, nil},
		{"update from a float the tab it floats over", "update-tab", float, store.TabRecord{ID: "me"}, errNotOpenedHere},
		{"update from a float the float itself", "update-tab", float, store.TabRecord{ID: "fl", FloatOf: "me"}, nil},
		{"update a tab this session opened", "update-tab", caller, opened("me", "s2"), nil},
		{"update a tab another session opened", "update-tab", caller, opened("other", "s9"), errNotOpenedHere},
		{"update a tab with no Claude session", "update-tab", noSession, opened("me", ""), errNotOpenedHere},
		{"send from a float to a tab its session opened", "send-tab", float, opened("fl", "s3"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mayTouch(tc.op, tc.caller, tc.target, nil); got != tc.want {
				t.Fatalf("mayTouch(%s) = %v, want %v", tc.op, got, tc.want)
			}
		})
	}
	if err := mayTouch("dance", caller, caller, nil); err == nil {
		t.Fatal("an op mayTouch doesn't know was allowed")
	}
}

func TestMayTouchReadByProject(t *testing.T) {
	rec := func(id, repo, project, role string) store.TabRecord {
		return store.TabRecord{ID: id, Repo: repo, ProjectID: project, Role: role}
	}
	mainOf := func(p string) string {
		if p == "sd-616" {
			return "main"
		}
		return ""
	}
	for _, tc := range []struct {
		name           string
		caller, target store.TabRecord
		want           error
	}{
		{"same repo, other project", rec("me", "/r/a", "p1", ""), rec("t", "/r/a", "p2", ""), nil},
		{"same project, other repo", rec("me", "/r/a", "p1", ""), rec("t", "/r/b", "p1", ""), nil},
		{"neither", rec("me", "/r/a", "p1", ""), rec("t", "/r/b", "p2", ""), errOtherProjectAndRepo},
		{"harness reads anything", rec("h", "/r/h", "", "harness"), rec("t", "/r/b", "p2", ""), nil},
		{"main agent reads its project's tab in another repo", rec("main", "/r/a", "sd-616", ""), rec("t", "/r/b", "sd-616", ""), nil},
		{"top-level tab, other repo", rec("me", "/r/a", "", ""), rec("t", "/r/b", "", ""), errOtherRepo},
		{"two top-level tabs are not one project", rec("me", "/r/a", "", ""), rec("t", "/r/b", "", ""), errOtherRepo},
		{"project tab reading a top-level tab elsewhere", rec("me", "/r/a", "p1", ""), rec("t", "/r/b", "", ""), errOtherProjectAndRepo},
		{"repo not known and no project", rec("me", "", "", ""), rec("t", "/r/b", "", ""), errRepoUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mayTouch("read-tab", tc.caller, tc.target, mainOf); got != tc.want {
				t.Fatalf("mayTouch(read-tab) = %v, want %v", got, tc.want)
			}
		})
	}
}
