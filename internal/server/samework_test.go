package server

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/work"
)

func TestSameWork(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	days := func(n int) int64 { return now.AddDate(0, 0, -n).Unix() }
	live := work.Project{ID: "inout-redesign-what-s-going-on-at-a-glance", Name: "InOut redesign: what's going on at a glance"}
	for _, tc := range []struct {
		desc, name, ticket string
		list               []work.Project
		want               string
	}{
		{"same first two words", "InOut redesign implementation", "", []work.Project{live}, live.ID},
		{"different second word", "InOut plugins", "", []work.Project{live}, ""},
		{"same ticket, any case", "sd-616", "sd-616", []work.Project{{ID: "a", Name: "SD-616 Session policy", Ticket: "SD-616"}}, "a"},
		{"archived 10 days ago", "InOut redesign implementation", "", []work.Project{{ID: "b", Name: live.Name, Archived: true, ArchivedAt: days(10)}}, "b"},
		{"archived 40 days ago", "InOut redesign implementation", "", []work.Project{{ID: "b", Name: live.Name, Archived: true, ArchivedAt: days(40)}}, ""},
		{"archived with no date", "InOut redesign implementation", "", []work.Project{{ID: "b", Name: live.Name, Archived: true}}, ""},
		{"one word against two", "General", "", []work.Project{{ID: "c", Name: "General notes"}}, ""},
		{"one word against one", "General", "", []work.Project{{ID: "c", Name: "General"}}, "c"},
		{"no ticket matches no ticket", "Fix typo", "", []work.Project{{ID: "d", Name: "Other thing"}}, ""},
	} {
		got, ok := sameWork(tc.name, tc.ticket, tc.list, now)
		if ok != (tc.want != "") || got.ID != tc.want {
			t.Errorf("%s: sameWork = %q, %v, want %q", tc.desc, got.ID, ok, tc.want)
		}
	}
}

// project-create refuses a likely duplicate unless it is told which project
// to carry on in or that the work is separate.
func TestProjectCreateRefusesSameWork(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	args := func(extra map[string]any) map[string]any {
		a := map[string]any{"name": "InOut redesign implementation", "shape": "single", "role": "builder", "prompt": "Build it."}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	var first projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"name": "InOut redesign: glance",
		"shape": "single", "role": "builder", "prompt": "Draw it."}, &first)
	want := `InOut redesign: glance (inout-redesign-glance) looks like the same work: pass project "inout-redesign-glance" to carry on in it, or new: true to make a separate project`
	if _, fail := opCall(t, srv, "project-create", ids["harness"], args(nil)); fail != want {
		t.Fatalf("refused with %q, want %q", fail, want)
	}
	if n := len(srv.work.List()); n != 1 {
		t.Fatalf("the refusal made a project: %d projects", n)
	}
	var made projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], args(map[string]any{"new": true}), &made)
	if n := len(srv.work.List()); n != 2 || made.Project == "inout-redesign-glance" {
		t.Fatalf("new: true gave %d projects, made %q", n, made.Project)
	}
}
