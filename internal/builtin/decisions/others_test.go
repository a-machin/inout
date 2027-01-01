package decisions

import (
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// What a strip has from the rest of the project is what waits in its other
// sessions whose tabs are open: none from a closed session, another project or
// one being checked.
func TestOthersAreTheProjectsOpenSessions(t *testing.T) {
	tab := func(id, session, project, key string, order int) tabRecord {
		return tabRecord{ID: id, Session: session, ProjectID: project, Key: key, Order: order, Name: "Tab " + id, Kind: "claude"}
	}
	asks := func(id, session string, over ...func(*store.Decision)) store.Located {
		d := &store.Decision{ID: id, Session: session, State: "open", Section: "needs-you", CreatedAt: "2020-01-01T00:00:00Z"}
		for _, f := range over {
			f(d)
		}
		return store.Located{Repo: "inout", Decision: d}
	}
	w := world{root: t.TempDir(), tabs: map[string]tabRecord{
		"m": tab("m", "sm", "p", "main", 1), "a": tab("a", "sa", "p", "1A1", 2), "b": tab("b", "sb", "p", "1B1", 3),
		"x": tab("x", "sx", "q", "main", 4), "top": tab("top", "st", "", "", 5), "sh": {ID: "sh", ProjectID: "p", Kind: "shell"},
	}, every: []store.Located{
		asks("d1", "sm"), asks("d2", "sa"), asks("d3", "sb"), asks("d4", "sx"), asks("d5", "closed"), asks("d6", ""), asks("d7", "st"),
		asks("d8", "sa", func(d *store.Decision) { d.Checking = true }),
		asks("d9", "sa", func(d *store.Decision) { d.State = "sent" }),
		asks("d10", "sb", func(d *store.Decision) { d.State = "parked" }),
	}}
	for _, c := range []struct {
		tab, want string
		main      bool
	}{{"m", "d2 from a, d3 from b, ", true}, {"a", "d1 from m, d3 from b, ", false}, {"x", "", true}, {"top", "", false}, {"sh", "", false}, {"gone", "", false}} {
		ds, isMain := othersFor(w, c.tab)
		got := ""
		for _, d := range ds {
			got += d.ID + " from " + d.From.Tab + ", "
		}
		if got != c.want || isMain != c.main {
			t.Errorf("under %s: %q, main %v; want %q, %v", c.tab, got, isMain, c.want, c.main)
		}
	}
	// One whose answer is on its way stays, so its countdown shows where it was given.
	w.every[1].Decision.State = "ready"
	w.held = map[string]bool{holdKey(w.root, w.every[1]): true}
	if ds, _ := othersFor(w, "m"); len(ds) != 2 || !ds[0].Holding || ds[0].From.Name != "Tab a" {
		t.Errorf("with an answer on its way: %+v", ds)
	}
}
