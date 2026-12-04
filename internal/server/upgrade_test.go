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

// A projects store that won't read is moved aside and the server starts
// with no projects, and an older build's colours in projects.json don't
// touch the store.
func TestLoadStateMovesUnreadableProjectsAside(t *testing.T) {
	dir := setup(t)
	if err := os.WriteFile(filepath.Join(dir, "projects.json"), []byte(`{"/x/repo": "#7dcfff"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ProjectsFile(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ws, _, err := loadState(time.Now())
	if err != nil {
		t.Fatalf("an empty projects store stopped the start: %v", err)
	}
	if got := ws.List(); len(got) != 0 {
		t.Fatalf("projects %+v, want none", got)
	}
	if _, err := os.Stat(paths.ProjectsFile() + ".unreadable"); err != nil {
		t.Fatalf("the store wasn't moved aside: %v", err)
	}
	if _, err := ws.Create("SD-616", "", time.Now()); err != nil {
		t.Fatal(err)
	}

	// An older build writes its colours to projects.json again; the next
	// start still has the project.
	if err := os.WriteFile(filepath.Join(dir, "projects.json"), []byte(`{"/y": "#fff"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ws, _, err = loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ws.Get("sd-616"); !ok {
		t.Fatalf("the project went after an older build wrote colours: %+v", ws.List())
	}
}

// The upgrade or the colours move failing is logged and the server starts
// with the tabs as saved; with no marker written, the upgrade runs on the
// next start.
func TestLoadStateCarriesOnWhenUpgradeFails(t *testing.T) {
	dir := setup(t)
	if err := store.Save(paths.Tabs(), []store.TabRecord{{ID: "a", Group: "Dev Env"}}); err != nil {
		t.Fatal(err)
	}
	// Neither a project's folder nor the old colours file can be read.
	if err := os.WriteFile(paths.Projects(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "projects.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatalf("a failed upgrade stopped the start: %v", err)
	}
	if len(records) != 1 || records[0].Group != "Dev Env" || records[0].ProjectID != "" {
		t.Fatalf("records %+v, want the tab as saved", records)
	}
	if _, err := os.Stat(upgradeMarker()); !os.IsNotExist(err) {
		t.Fatalf("the marker was written (stat err %v)", err)
	}

	if err := os.Remove(paths.Projects()); err != nil {
		t.Fatal(err)
	}
	_, records, err = loadState(time.Now())
	if err != nil || len(records) != 1 || records[0].ProjectID != "dev-env" {
		t.Fatalf("the next start's records %+v, %v", records, err)
	}
}
