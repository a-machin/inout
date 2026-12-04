package server

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

func TestUpgradeGroupsToProjects(t *testing.T) {
	dir := setup(t)
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	tabs := []store.TabRecord{
		{ID: "a", Group: "InOut", Repo: "/r/inout", Order: 0},
		{ID: "b", Order: 1, Repo: "/r/other"},
		{ID: "c", Group: "InOut", Order: 2},
		{ID: "d", Order: 3},
		{ID: "e", Order: 4},
	}
	out, err := upgradeGroups(tabs, ws, now)
	if err != nil {
		t.Fatal(err)
	}
	var in, top []string
	for _, r := range out {
		if r.Group != "" {
			t.Errorf("tab %s kept group %q", r.ID, r.Group)
		}
		if r.ProjectID == "inout" {
			in = append(in, r.ID)
		} else if r.ProjectID == "" {
			top = append(top, r.ID)
		}
	}
	if !reflect.DeepEqual(in, []string{"a", "c"}) || !reflect.DeepEqual(top, []string{"b", "d", "e"}) {
		t.Fatalf("project holds %v, top level %v", in, top)
	}
	if out[0].Repo != "/r/inout" || out[1].Repo != "/r/other" {
		t.Fatalf("repo changed: %+v", out)
	}
	if p, ok := ws.Get("inout"); !ok || p.Name != "InOut" {
		t.Fatalf("project = %+v, %v", p, ok)
	}
	if fi, err := os.Stat(filepath.Join(dir, "projects", "inout", "briefs")); err != nil || !fi.IsDir() {
		t.Fatalf("project folder missing: %v", err)
	}
	again, err := upgradeGroups(out, ws, now)
	if err != nil || !reflect.DeepEqual(again, out) || len(ws.List()) != 1 {
		t.Fatalf("second run changed things: %v %+v", err, again)
	}
}

func TestUpgradeOnceMarker(t *testing.T) {
	dir := setup(t)
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	recs := []store.TabRecord{{ID: "a", Group: "Dev Env"}}
	out, err := upgradeOnce(recs, ws, time.Now())
	if err != nil || out[0].ProjectID != "dev-env" || out[0].Group != "" {
		t.Fatalf("got %+v, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "projects.upgraded")); err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	// A group made after the upgrade is only a label, never a project.
	later := []store.TabRecord{{ID: "b", Group: "Later"}}
	out, err = upgradeOnce(later, ws, time.Now())
	if err != nil || out[0].ProjectID != "" || out[0].Group != "Later" {
		t.Fatalf("second run changed %+v, %v", out, err)
	}
}
