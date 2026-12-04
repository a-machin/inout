package server

import (
	"os"
	"path/filepath"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// upgradeGroups makes each group the tabs name into a project (its id the
// slug of the group's name, its folder made through ws), puts the group's
// tabs in it with no main agent, and clears their group. Tabs with no group
// stay at the top level. Groups already cleared make nothing, so a second
// run changes nothing.
func upgradeGroups(tabs []store.TabRecord, ws *work.Store, now time.Time) ([]store.TabRecord, error) {
	out := append([]store.TabRecord(nil), tabs...)
	ids := map[string]string{} // group name -> project id
	for i, r := range out {
		if r.Group == "" || r.ProjectID != "" {
			continue
		}
		id, ok := ids[r.Group]
		if !ok {
			id = work.Slug(r.Group)
			if _, exists := ws.Get(id); !exists {
				p, err := ws.Create(r.Group, "", now)
				if err != nil {
					return nil, err
				}
				id = p.ID
			}
			ids[r.Group] = id
		}
		out[i].ProjectID = id
		out[i].Group = ""
	}
	return out, nil
}

// upgradeMarker is the file whose presence says groups have already become
// projects, so a group made later is only a label.
func upgradeMarker() string { return filepath.Join(paths.StateDir(), "projects.upgraded") }

// upgradeOnce runs upgradeGroups on the first start after the upgrade and
// leaves the marker; after that it returns tabs as they are.
func upgradeOnce(tabs []store.TabRecord, ws *work.Store, now time.Time) ([]store.TabRecord, error) {
	if _, err := os.Stat(upgradeMarker()); err == nil {
		return tabs, nil
	}
	out, err := upgradeGroups(tabs, ws, now)
	if err != nil {
		return nil, err
	}
	// Saved before the marker, so a stop between the two reruns the upgrade
	// over records that are already upgraded.
	if err := store.Save(paths.Tabs(), out); err != nil {
		return nil, err
	}
	return out, os.WriteFile(upgradeMarker(), nil, 0o600)
}
