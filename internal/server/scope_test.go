package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
)

func TestMayTouch(t *testing.T) {
	caller := store.TabRecord{ID: "me", Project: "/work/app", Claude: &claude.Session{ID: "s2"}}
	noSession := store.TabRecord{ID: "me", Project: "/work/app"}
	float := store.TabRecord{ID: "fl", FloatOf: "me", Project: "/work/app", Claude: &claude.Session{ID: "s3"}}
	opened := func(tab, session string) store.TabRecord {
		return store.TabRecord{ID: "t", Project: "/work/app", OpenedBy: &store.Opener{Tab: tab, Session: session}}
	}
	for _, tc := range []struct {
		name           string
		op             string
		caller, target store.TabRecord
		want           error
	}{
		{"read in the same project", "read-tab", caller, store.TabRecord{ID: "t", Project: "/work/app"}, nil},
		{"read in another project", "read-tab", caller, store.TabRecord{ID: "t", Project: "/work/other"}, errOtherProject},
		{"read a tab whose project isn't known", "read-tab", caller, store.TabRecord{ID: "t"}, errProjectUnknown},
		{"read from a tab whose project isn't known", "read-tab", store.TabRecord{ID: "me"}, store.TabRecord{ID: "t"}, errProjectUnknown},
		{"send to a tab this session opened", "send-tab", caller, opened("me", "s2"), nil},
		{"send to a tab another tab's session opened", "send-tab", caller, opened("other", "s9"), errNotOpenedHere},
		{"send to a tab this tab's earlier session opened", "send-tab", caller, opened("me", "s1"), errNotOpenedHere},
		{"send to a tab nobody opened", "send-tab", caller, store.TabRecord{ID: "t", Project: "/work/app"}, errNotOpenedHere},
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
			if got := mayTouch(tc.op, tc.caller, tc.target); got != tc.want {
				t.Fatalf("mayTouch(%s) = %v, want %v", tc.op, got, tc.want)
			}
		})
	}
	if err := mayTouch("dance", caller, caller); err == nil {
		t.Fatal("an op mayTouch doesn't know was allowed")
	}
}
